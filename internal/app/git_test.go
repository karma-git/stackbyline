package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/gitpublish"
)

type fakeGit struct {
	merge      gitpublish.Merge
	files      map[string]string
	base       string
	offline    bool
	beforeRead func()
}

func (g *fakeGit) Event(http.Header, []byte) (int64, error)                { return 12, nil }
func (g *fakeGit) Merged(context.Context, int64) (gitpublish.Merge, error) { return g.merge, nil }
func (g *fakeGit) Read(_ context.Context, sha, file string) ([]byte, error) {
	if g.offline {
		return nil, errors.New("offline")
	}
	if g.beforeRead != nil {
		g.beforeRead()
	}
	return []byte(g.files[sha+file]), nil
}
func (g *fakeGit) Base(_ context.Context, previous, _ string) (string, error) {
	if g.base != "" {
		return g.base, nil
	}
	return previous, nil
}

func TestGitPublication(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	tr := &fakeTranslator{}
	sha := strings.Repeat("a", 40)
	path := "articles/pools.md"
	other := "articles/second.md"
	doc := "---\ntitle: Пулы\ntags: [go]\nrelated: [{repository: team/app, path: db.go, symbol: SetPoolSize}]\n---\nПроверка **pooltuning**"
	g := &fakeGit{merge: gitpublish.Merge{SHA: sha, Files: []gitpublish.File{{Path: path}, {Path: other}, {Path: "other/ignored.md"}, {Path: "articles/moved.md", Previous: "articles/old.md"}, {Path: "articles/deleted.md", Removed: true}}}, files: map[string]string{sha + path: doc, sha + other: "---\ntitle: Second\n---\nEnglish"}}
	conn := &gitConnection{gitpublish.Config{ID: "blog", Project: 42, Provider: "github", Directory: "articles", Author: 2}, g}
	cfg := Config{Demo: true, Comments: true, Origin: "http://localhost:3000", Media: t.TempDir(), Translator: tr, git: &gitPublishing{connections: map[string]*gitConnection{"blog": conn}}}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{Config: cfg, pool: pool}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	admin := anon.login(t, "alex")
	reader := anon.login(t, "sam")
	hook := func() string { return anon.call(t, "POST", "/hooks/git/blog", nil, 200) }
	got := hook()
	if strings.Count(got, "published") != 2 || strings.Count(got, "manual review") != 2 || strings.Contains(got, "ignored") {
		t.Fatal(got)
	}
	const retry = "/api/admin/git/blog/retry/12"
	reader.call(t, "POST", retry, nil, 403)
	mustContain(t, admin.call(t, "POST", retry, nil, 200), "already imported", true)
	const api = "/api/articles/pools"
	mustContain(t, reader.call(t, "GET", "/api/articles?q=pooltuning", nil, 200), "pools", true)
	detail := reader.call(t, "GET", api, nil, 200)
	mustContain(t, detail, "pooltuning", true)
	mustContain(t, detail, `"git":true`, true)
	mustContain(t, detail, path, false)
	mustContain(t, detail, sha, false)
	var a saved
	if json.Unmarshal([]byte(detail), &a) != nil || a.ID == 0 {
		t.Fatal(detail)
	}
	comments := fmt.Sprintf("/api/articles/%d/comments", a.ID)
	reader.call(t, "POST", comments, object{"body": "still here"}, 200)
	owner.call(t, "PUT", api, object{"title": "attempt", "body": "attempt", "status": "published", "version": 1}, 409)
	admin.call(t, "PUT", api, object{"title": "attempt", "body": "attempt", "status": "published", "version": 1}, 409)
	owner.call(t, "PUT", api, object{"title": "attempt", "body": "attempt", "status": "revision", "version": 1}, 409)
	owner.call(t, "GET", api+"?edit=1", nil, 404)
	mustContain(t, reader.call(t, "GET", api+"/export", nil, 200), "**pooltuning**", true)
	mustContain(t, reader.call(t, "GET", api+"/export", nil, 200), "SetPoolSize", true)
	g.offline = true
	const linked = "/api/articles?repository=team%2Fapp&path=db.go&symbol=SetPoolSize"
	mustContain(t, reader.call(t, "GET", linked, nil, 200), "pools", true)
	reader.call(t, "GET", api, nil, 200)
	reader.call(t, "GET", api+"/export", nil, 503)
	mustContain(t, reader.call(t, "GET", "/api/articles/second", nil, 200), "English", true)
	req := httptest.NewRequest("GET", "/article/pools", nil)
	req.SetPathValue("slug", "pools")
	posts, err := s.published(req)
	if err != nil || len(posts) != 1 || !strings.Contains(string(posts[0].Body), "<strong>pooltuning</strong>") {
		t.Fatal(posts, err)
	}
	g.offline = false
	delete(cfg.git.connections, "blog")
	reader.call(t, "GET", api, nil, 503)
	anon.call(t, "POST", "/hooks/git/blog", nil, 404)
	cfg.git.connections["blog"] = conn
	// Disabling Git leaves the old job in the outbox even when the translation
	// worker itself is active. Neither Git nor the model should be contacted.
	pausedCfg := cfg
	pausedCfg.git = nil
	paused := server{Config: pausedCfg, pool: pool}
	if sent, err := paused.dispatch(ctx, &fakeBroker{}); err != nil || sent {
		t.Fatal("dispatched disabled Git job", err)
	}
	pausedHandler, err := New(ctx, pausedCfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	disabled := client{pausedHandler, owner.cookie}
	for _, url := range []string{api, api + "/export", api + "/translation", "/api/git/imports"} {
		disabled.call(t, "GET", url, nil, 404)
	}
	mustContain(t, disabled.call(t, "GET", linked, nil, 200), "pools", false)
	mustContain(t, disabled.call(t, "GET", "/api/translations", nil, 200), "pools", false)
	var commentID int64
	if err := pool.QueryRow(ctx, "SELECT id FROM comments WHERE article_id=$1", a.ID).Scan(&commentID); err != nil {
		t.Fatal(err)
	}
	pausedAdmin := client{pausedHandler, admin.cookie}
	pausedAdmin.call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 404)
	pausedAdmin.call(t, "DELETE", fmt.Sprintf("/api/comments/%d", commentID), nil, 404)
	mustContain(t, reader.call(t, "GET", api, nil, 200), "still here", true)
	// Both Git originals schedule a translation. Replacing just the English
	// article's pending job must leave the Russian article's delivery intact.
	const second = "/api/articles/second/translation"
	mustContain(t, owner.call(t, "GET", second+"?source=1", nil, 200), `"body":"English"`, true)
	checkJobs(t, s, `SELECT count(*)=2 AND count(*) FILTER(WHERE lang='ru')=1 FROM editorial_jobs WHERE kind='translation' AND state='queued'`)
	ru := object{"version": 1, "language": "ru", "title": "Вторая", "body_md": "Английский"}
	g.beforeRead = func() { t.Fatal("unauthorized or stale upload contacted Git") }
	anon.login(t, "noah").call(t, "PUT", second, ru, 403)
	ru["version"] = 2
	owner.call(t, "PUT", second, ru, 409)
	ru["version"] = 1
	g.beforeRead = nil
	g.offline = true
	owner.call(t, "PUT", second, ru, 503)
	g.offline = false
	owner.call(t, "PUT", second, ru, 200)
	g.offline = true
	owner.call(t, "POST", second+"/approve", object{"version": 1}, 200)
	mustContain(t, reader.call(t, "GET", "/api/articles/second/export?lang=ru", nil, 200), "Английский", true)
	g.offline = false
	runTwice(t, s, nextJob(t, s))
	if tr.calls != 1 {
		t.Fatal(tr.calls)
	}
	g.offline = true
	mustContain(t, owner.call(t, "GET", api+"/translation", nil, 200), "pooltuning", true)
	owner.call(t, "POST", api+"/translation/approve", object{"version": 1}, 200)
	mustContain(t, reader.call(t, "GET", api+"/export?lang=en", nil, 200), "Translated", true)
	g.offline = false
	var invalid int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM articles a JOIN article_revisions r ON r.article_id=a.id WHERE a.git_source IS NOT NULL AND (a.body_md<>'' OR a.body_html='' OR r.document?'body' OR r.document?'html')`).Scan(&invalid)
	if err != nil || invalid != 0 {
		t.Fatal(invalid, err)
	}

	next := strings.Repeat("b", 40)
	g.merge = gitpublish.Merge{SHA: next, Files: []gitpublish.File{{Path: path}}}
	g.files[next+path] = doc
	mustContain(t, hook(), "unchanged", true)
	g.merge.SHA = strings.Repeat("c", 40)
	g.files[g.merge.SHA+path] = strings.NewReplacer("pooltuning", "newmarker", "SetPoolSize", "ConfigurePool").Replace(doc)
	g.base = g.merge.SHA
	mustContain(t, hook(), "outdated", true)
	g.base = sha
	mustContain(t, hook(), "divergent", true)
	g.base = ""
	mustContain(t, hook(), `"version":2`, true)
	g.offline = true
	mustContain(t, reader.call(t, "GET", linked, nil, 200), "pools", false)
	mustContain(t, reader.call(t, "GET", strings.Replace(linked, "SetPoolSize", "ConfigurePool", 1), nil, 200), "pools", true)
	detail = reader.call(t, "GET", api, nil, 200)
	g.offline = false
	mustContain(t, detail, "pooltuning", false)
	for _, want := range []string{"newmarker", "still here", `"stale":true`} {
		mustContain(t, detail, want, true)
	}
	mustContain(t, reader.call(t, "GET", "/api/articles?q=pooltuning", nil, 200), "pools", false)
	runTwice(t, s, nextJob(t, s))
	if tr.calls != 2 {
		t.Fatal("expected one translation per version", tr.calls)
	}
	g.merge.SHA = strings.Repeat("d", 40)
	g.files[g.merge.SHA+path] = "---\ntitle: Empty\n---\n[ref]: https://example.test/"
	mustContain(t, hook(), "no publishable HTML", true)
	g.files[g.merge.SHA+path] = doc + " ![x](/media/" + strings.Repeat("a", 64) + ")"
	mustContain(t, hook(), "Upload attachments", true)
	// Even a failure after writing the new HTML must leave the published row intact.
	detail = reader.call(t, "GET", api, nil, 200)
	mustContain(t, detail, "newmarker", true)
	mustContain(t, reader.call(t, "GET", "/api/articles?q=newmarker", nil, 200), "pools", true)
	g.files[g.merge.SHA+path] = doc
	if _, err = pool.Exec(ctx, "UPDATE users SET role='member' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, hook(), "Access denied", true)
	if _, err = pool.Exec(ctx, "UPDATE users SET role='author' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	admin.call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 200)
	reader.call(t, "GET", api, nil, 404)
	mustContain(t, hook(), "archived", true)
	draft := saveDoc(t, owner, "", object{"title": "Local", "body": "local draft", "status": "draft"})
	draftPath := "articles/" + draft.Slug + ".md"
	g.merge.Files = []gitpublish.File{{Path: draftPath}, {Path: "articles/unowned.md"}, {Path: "articles/retry.md"}}
	g.files[g.merge.SHA+draftPath] = doc
	g.files[g.merge.SHA+"articles/unowned.md"] = doc + " ![x](/media/" + strings.Repeat("a", 64) + ")"
	g.files[g.merge.SHA+"articles/retry.md"] = doc
	g.offline = true
	mustContain(t, anon.call(t, "POST", "/hooks/git/blog", nil, 503), "temporarily unavailable", true)
	g.offline = false
	result := admin.call(t, "POST", retry, nil, 200)
	for _, want := range []string{"address already taken", "Upload attachments", `"slug":"retry"`} {
		mustContain(t, result, want, true)
	}
	owner.call(t, "GET", "/api/articles/"+draft.Slug+"?edit=1", nil, 200)
	reader.call(t, "GET", "/api/articles/unowned", nil, 404)
	reader.call(t, "GET", "/api/articles/retry", nil, 200)
}

func TestBackfillGitHTML(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	var uid int64
	if err := pool.QueryRow(ctx, "INSERT INTO users(name,role) VALUES('Writer','author') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	const file = "articles/legacy.md"
	sha, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	const doc = "---\ntitle: Legacy\n---\n**original**"
	g := &fakeGit{files: map[string]string{sha + file: doc, next + file: strings.Replace(doc, "original", "updated", 1)}}
	c := &gitConnection{gitpublish.Config{ID: "blog", Project: 42, Provider: "gitlab", Directory: "articles", Author: gitpublish.Author(uid)}, g}
	cfg := Config{Public: true, DefaultRole: "member", Origin: "https://site.test", Media: t.TempDir(), git: &gitPublishing{connections: map[string]*gitConnection{"blog": c}}}
	s := &server{Config: cfg, pool: pool}
	if err := s.importFile(ctx, c, importActor{id: uid}, 1, sha, &importResult{Path: file}); err != nil {
		t.Fatal(err)
	}
	// Simulate data written with 011, before HTML was persisted.
	clearHTML := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE articles SET body_html='',language='und' WHERE slug='legacy'"); err != nil {
			t.Fatal(err)
		}
	}
	clearHTML()
	g.beforeRead = func() { t.Fatal("unexpected Git read") }
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h, nil}
	guest.call(t, "GET", "/article/legacy", nil, 503)
	g.beforeRead = nil
	g.files[sha+file] = doc + " tampered"
	if err := BackfillGitHTML(ctx, cfg, pool); err == nil {
		t.Fatal("expected document hash mismatch")
	}
	guest.call(t, "GET", "/article/legacy", nil, 503)
	g.files[sha+file] = doc
	backfill := func() {
		t.Helper()
		if err := BackfillGitHTML(ctx, cfg, pool); err != nil {
			t.Fatal(err)
		}
	}
	backfill()
	checkJobs(t, s, `SELECT language='en' FROM articles WHERE slug='legacy'`)
	g.beforeRead = func() { t.Fatal("unexpected Git read on repeat") }
	backfill()
	mustContain(t, guest.call(t, "GET", "/article/legacy", nil, 200), "<strong>original</strong>", true)

	// Deliver a second merge while the command is still fetching version 1.
	clearHTML()
	g.beforeRead = func() {
		g.beforeRead = nil
		if pool.Stat().AcquiredConns() != 0 {
			t.Fatal("holding a DB connection during a Git read")
		}
		if err := s.importFile(ctx, c, importActor{id: uid}, 2, next, &importResult{Path: file}); err != nil {
			t.Fatal(err)
		}
	}
	backfill()
	mustContain(t, guest.call(t, "GET", "/article/legacy", nil, 200), "<strong>updated</strong>", true)
	var version, revisions int
	if err := pool.QueryRow(ctx, "SELECT version,(SELECT count(*) FROM article_revisions) FROM articles WHERE slug='legacy'").Scan(&version, &revisions); err != nil || version != 2 || revisions != 2 {
		t.Fatal(version, revisions, err)
	}
}

func TestGitConfig(t *testing.T) {
	t.Setenv("BASE_URL", "https://site.test")
	t.Setenv("ENABLE_GIT", "false")
	t.Setenv("GIT_CONNECTIONS", "unused")
	if cfg, err := ConfigFromEnv(); err != nil || cfg.git != nil {
		t.Fatal("credentials must not enable Git", err)
	}
	t.Setenv("ENABLE_GIT", "true")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("invalid connections accepted")
	}
	setting := `{"id":"test","provider":"gitlab","project":42,"branch":"main","directory":"articles","author":2,"token":"test","secret":"synthetic-test-secret"}`
	t.Setenv("GIT_CONNECTIONS", "["+setting+"]")
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.git.connections["test"] == nil {
		t.Fatal("missing connection")
	}
	t.Setenv("GIT_CONNECTIONS", "["+strings.TrimSuffix(setting, "}")+`,"validation":"v1"}]`)
	if cfg, err := ConfigFromEnv(); err != nil || cfg.git.connections["test"].Validation != "v1" {
		t.Fatal("v1 connection", err)
	}
	t.Setenv("GIT_CONNECTIONS", "["+strings.TrimSuffix(setting, "}")+`,"validation":"v2"}]`)
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("unknown validation version")
	}
	t.Setenv("GIT_CONNECTIONS", "["+setting+","+setting+"]")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("duplicate id")
	}
}

func TestConcurrentGitDeliveries(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	var uid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users(name,role) VALUES('Writer','author') RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	file := "articles/concurrent.md"
	g := &fakeGit{merge: gitpublish.Merge{SHA: sha, Files: []gitpublish.File{{Path: file}}}, files: map[string]string{sha + file: "---\ntitle: Проверка\n---\nРусский текст"}}
	c := &gitConnection{gitpublish.Config{ID: "test", Provider: "gitlab", Project: 42, Directory: "articles", Author: gitpublish.Author(uid)}, g}
	s := &server{pool: pool}
	results := make(chan error, 8)
	for range cap(results) {
		go func() { results <- s.importFile(ctx, c, importActor{id: uid}, 9, sha, &importResult{Path: file}) }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var imports, revisions, jobs int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM git_imports),(SELECT count(*) FROM article_revisions),(SELECT count(*) FROM editorial_jobs)`).Scan(&imports, &revisions, &jobs); err != nil {
		t.Fatal(err)
	}
	if imports != 1 || revisions != 1 || jobs != 0 {
		t.Fatal(imports, revisions, jobs)
	}
}
