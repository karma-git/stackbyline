package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/articlecache"
	"github.com/karma-git/stackbyline/internal/gitpublish"
)

type fakeGit struct {
	merge   gitpublish.Merge
	files   map[string]string
	base    string
	offline bool
}

func (g *fakeGit) Event(http.Header, []byte) (int64, error)                { return 12, nil }
func (g *fakeGit) Merged(context.Context, int64) (gitpublish.Merge, error) { return g.merge, nil }
func (g *fakeGit) Read(_ context.Context, sha, file string) ([]byte, error) {
	if g.offline {
		return nil, errors.New("offline")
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
	t.Run("memory", func(t *testing.T) { exerciseGitPublication(t, "memory") })
	t.Run("redis", func(t *testing.T) {
		if os.Getenv("TEST_REDIS_URL") == "" {
			t.Skip("set TEST_REDIS_URL for Redis integration")
		}
		exerciseGitPublication(t, "redis")
	})
}
func exerciseGitPublication(t *testing.T, provider string) {
	ctx := t.Context()
	pool := testPool(t)
	tr := &fakeTranslator{}
	cache, err := articlecache.New(articlecache.Config{Provider: provider, Namespace: token(), RedisURL: os.Getenv("TEST_REDIS_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	sha := strings.Repeat("a", 40)
	path := "articles/pools.md"
	other := "articles/second.md"
	doc := "---\ntitle: Пулы\ntags: [go]\n---\nПроверка **pooltuning**"
	g := &fakeGit{merge: gitpublish.Merge{SHA: sha, Files: []gitpublish.File{{Path: path}, {Path: other}, {Path: "other/ignored.md"}, {Path: "articles/moved.md", Previous: "articles/old.md"}, {Path: "articles/deleted.md", Removed: true}}}, files: map[string]string{sha + path: doc, sha + other: "---\ntitle: Second\n---\nEnglish"}}
	conn := &gitConnection{gitpublish.Config{ID: "blog", Project: 42, Provider: "github", Directory: "articles", Author: 2}, g}
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Translator: tr, git: &gitPublishing{map[string]*gitConnection{"blog": conn}, cache}}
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
	var a saved
	if json.Unmarshal([]byte(detail), &a) != nil || a.ID == 0 {
		t.Fatal(detail)
	}
	comments := fmt.Sprintf("/api/articles/%d/comments", a.ID)
	reader.call(t, "POST", comments, object{"body": "still here"}, 200)
	owner.call(t, "PUT", api, object{"title": "attempt", "body": "attempt", "status": "published", "version": 1}, 409)
	owner.call(t, "PUT", api, object{"title": "attempt", "body": "attempt", "status": "revision", "version": 1}, 409)
	owner.call(t, "GET", api+"?edit=1", nil, 404)
	mustContain(t, reader.call(t, "GET", api+"/export", nil, 200), "**pooltuning**", true)
	g.offline = true
	reader.call(t, "GET", api, nil, 200)
	reader.call(t, "GET", api+"/export", nil, 503)
	reader.call(t, "GET", "/api/articles/second", nil, 503)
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
	runTwice(t, s, nextJob(t, s))
	if tr.calls != 1 {
		t.Fatal(tr.calls)
	}
	owner.call(t, "GET", api+"/translation", nil, 200)
	owner.call(t, "POST", api+"/translation/approve", object{"version": 1}, 200)
	mustContain(t, reader.call(t, "GET", api+"/export?lang=en", nil, 200), "Translated", true)
	var copies int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM articles a JOIN article_revisions r ON r.article_id=a.id WHERE a.git_source IS NOT NULL AND (a.body_md<>'' OR a.body_html<>'' OR r.document?'body')`).Scan(&copies)
	if err != nil || copies != 0 {
		t.Fatal(copies, err)
	}

	next := strings.Repeat("b", 40)
	g.merge = gitpublish.Merge{SHA: next, Files: []gitpublish.File{{Path: path}}}
	g.files[next+path] = doc
	mustContain(t, hook(), "unchanged", true)
	g.merge.SHA = strings.Repeat("c", 40)
	g.files[g.merge.SHA+path] = strings.Replace(doc, "pooltuning", "newmarker", 1)
	g.base = g.merge.SHA
	mustContain(t, hook(), "outdated", true)
	g.base = sha
	mustContain(t, hook(), "divergent", true)
	g.base = ""
	mustContain(t, hook(), `"version":2`, true)
	detail = reader.call(t, "GET", api, nil, 200)
	for _, want := range []string{"newmarker", "still here", `"stale":true`} {
		mustContain(t, detail, want, true)
	}
	mustContain(t, reader.call(t, "GET", "/api/articles?q=pooltuning", nil, 200), "pools", false)
	runTwice(t, s, nextJob(t, s))
	if tr.calls != 2 {
		t.Fatal("expected one translation per version", tr.calls)
	}
	g.merge.SHA = strings.Repeat("d", 40)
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

func TestGitConfig(t *testing.T) {
	cfg := Config{Origin: "https://site.test"}
	t.Setenv("GIT_CONNECTIONS", "")
	t.Setenv("GIT_CACHE_PROVIDER", "unknown")
	if err := cfg.loadGit(); err != nil || cfg.git != nil {
		t.Fatal("Git must be optional")
	}
	setting := `{"id":"test","provider":"gitlab","project":42,"branch":"main","directory":"articles","author":2,"token":"test","secret":"synthetic-test-secret"}`
	t.Setenv("GIT_CONNECTIONS", "["+setting+"]")
	if cfg.loadGit() == nil {
		t.Fatal("unknown provider")
	}
	t.Setenv("GIT_CACHE_PROVIDER", "memory")
	t.Setenv("GIT_CACHE_BYTES", "1024")
	t.Setenv("GIT_CACHE_TTL", "2m")
	if err := cfg.loadGit(); err != nil {
		t.Fatal(err)
	}
	defer cfg.Close()
	if cfg.git.connections["test"] == nil {
		t.Fatal("missing connection")
	}
	t.Setenv("GIT_CONNECTIONS", "["+setting+","+setting+"]")
	if cfg.loadGit() == nil {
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
	c := &gitConnection{gitpublish.Config{ID: "test", Provider: "gitlab", Project: 42, Directory: "articles", Author: uid}, g}
	s := &server{pool: pool}
	results := make(chan error, 8)
	for range cap(results) {
		go func() { results <- s.importFile(ctx, c, 9, sha, &importResult{Path: file}) }()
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
