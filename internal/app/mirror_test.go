package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/karma-git/stackbyline/internal/gitpublish"
	"github.com/pressly/goose/v3"
)

const mirrorSetting = `{"mode":"mirror","id":"portal","provider":"gitlab","base_url":"https://Lab.example.org:443/team/","project":42,"branch":"main","directory":"portal","identity_issuer":"https://login.example.org/gitlab","token":"sensitive-placeholder"}`

func TestMirrorSettings(t *testing.T) {
	raw := "[" + mirrorSetting + "]"
	env := environment{"BASE_URL": "https://portal.example.org", "ENABLE_GIT": "true", "GIT_CONNECTIONS": raw, "RELAY_PROCESS": "worker"}
	for _, args := range [][]string{nil, {"--check-config", "--git-connections=" + raw}, {"--config", settingsFile(t, "git_connections: "+raw+"\n")}} {
		opt, err := ParseStartup(args, env.lookup, io.Discard)
		if err != nil || !opt.Config.JobsEnabled() || opt.Config.QueueDriver != "postgres" || opt.Config.importsEnabled() {
			t.Fatal(opt.Config.JobsEnabled(), err)
		}
		delete(env, "GIT_CONNECTIONS")
	}
	const incoming = `{"mode":"import","id":"team","provider":"gitlab","base_url":"https://lab.example.org/team/api/v4","project":42,"branch":"other","directory":"articles","author":2,"token":"read","secret":"webhook-secret-fixture"}`
	var cfg Config
	if err := cfg.loadGit("[" + strings.TrimSuffix(mirrorSetting, "}") + `,"disabled":true}]`); err != nil || cfg.git != nil || cfg.JobsEnabled() {
		t.Fatal("paused connection still active", err)
	}
	pair := func(a, b string) error { return cfg.loadGit("[" + a + "," + b + "]") }
	for _, dir := range []string{"articles", "portal-old", "portal2"} {
		if err := pair(mirrorSetting, strings.Replace(incoming, "articles", dir, 1)); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"portal", "portal/notes"} {
		if pair(mirrorSetting, strings.Replace(incoming, "articles", dir, 1)) == nil {
			t.Fatal("overlap accepted", dir)
		}
	}
	second := strings.Replace(mirrorSetting, `"id":"portal"`, `"id":"two"`, 1)
	if pair(strings.Replace(mirrorSetting, `"directory":"portal"`, `"directory":"portal/team"`, 1), second) == nil || pair(mirrorSetting, mirrorSetting) == nil {
		t.Fatal("duplicate/overlapping mirrors")
	}
	if pair(mirrorSetting, strings.Replace(second, "/team/", "/other/", 1)) != nil {
		t.Fatal("separate installation prefixes")
	}
	if pair(strings.Replace(mirrorSetting, `"base_url":"https://Lab.example.org:443/team/",`, "", 1), strings.Replace(second, "https://Lab.example.org:443/team/", "https://GITLAB.COM:443/", 1)) == nil {
		t.Fatal("default GitLab.com collision")
	}
	for _, hosts := range [][2]string{{"lab.example.org", "lab.example.org:0443"}, {"[2001:db8::1]:8443", "[2001:db8:0:0::1]:08443"}} {
		if pair(strings.Replace(mirrorSetting, "Lab.example.org:443", hosts[0], 1), strings.Replace(second, "Lab.example.org:443", hosts[1], 1)) == nil {
			t.Fatal("equivalent installation addresses bypassed directory reservation")
		}
	}
	decoded, err := gitpublish.DecodeConnections(raw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(decoded)
	if err != nil || cfg.loadGit(string(encoded)) != nil {
		t.Fatal("a serialized mirror must not include import-only fields")
	}
	for _, field := range []string{`"secret":""`, `"author":1`, `"validation":null`, `"provider":"github"`, `"identity_issuer":""`, `"mode":"both"`, `"mode":null`, `"directory":"folder/.git/data"`, `"branch":"main:other"`, `"directory":"../docs"`, `"token":""`} {
		if err := cfg.loadGit("[" + strings.TrimSuffix(mirrorSetting, "}") + "," + field + "}]"); err == nil || strings.Contains(err.Error(), "sensitive-placeholder") {
			t.Errorf("accepted or exposed secret for %s", field)
		}
	}
	cfg.Demo = true
	if cfg.loadGit(raw) == nil {
		t.Fatal("mirror enabled in demo")
	}
}

type mirrorFunc func(context.Context, gitpublish.Change, func(string) error) (gitpublish.Receipt, error)

func (f mirrorFunc) Deliver(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
	return f(ctx, c, guard)
}
func stubMirror(t *testing.T, writer mirrorFunc) *mirrorConnection {
	t.Helper()
	var cfg gitpublish.Config
	if err := json.Unmarshal([]byte(mirrorSetting), &cfg); err != nil {
		t.Fatal(err)
	}
	return &mirrorConnection{cfg, writer}
}

var testMirrorSHA = strings.Repeat("c", 40)

func confirmMirror(_ context.Context, _ gitpublish.Change, reserve func(string) error) (gitpublish.Receipt, error) {
	return gitpublish.Receipt{SHA: testMirrorSHA, Owned: true}, reserve(testMirrorSHA)
}

func TestMirrorProfileAndOrdering(t *testing.T) {
	var changes []gitpublish.Change
	dest := stubMirror(t, func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		changes = append(changes, c)
		return confirmMirror(ctx, c, guard)
	})
	s, anon := mirrorServer(t, dest)
	owner, other, admin, member := anon.login(t, "maya"), anon.login(t, "noah"), anon.login(t, "alex"), anon.login(t, "sam")
	spec := owner.call(t, "GET", "/openapi.yaml", nil, 200)
	for _, name := range []string{mirrorsURL, profilesURL, "/api/admin/mirrors/{connection}/reconcile", "/api/admin/mirrors/{id}/retry", "MirrorBatch:"} {
		mustContain(t, spec, name, true)
	}
	for _, name := range []string{"/api/git/imports", "/hooks/git", "GitResults:"} {
		mustContain(t, spec, name, false)
	}
	anon.call(t, "GET", mirrorsURL, nil, 401)
	anon.call(t, "POST", "/hooks/git/portal", nil, 404)
	admin.call(t, "POST", "/api/admin/git/portal/retry/1", nil, 404)
	member.call(t, "GET", mirrorsURL, nil, 403)
	member.call(t, "GET", profilesURL, nil, 403)
	post := object{"status": "draft", "title": "My draft", "body": "Private"}
	a := saveDoc(t, owner, "", post)
	checkJobs(t, s, "SELECT NOT EXISTS(SELECT FROM editorial_jobs)")
	post["status"], post["version"], post["body"] = "published", a.Version, "Original"
	a = saveDoc(t, owner, a.Slug, post)
	first := mirrorID(t, s, a, 1)
	post["status"], post["version"], post["body"] = "revision", a.Version, "Private revision"
	a = saveDoc(t, owner, a.Slug, post)
	checkJobs(t, s, "SELECT count(*)=1 FROM editorial_jobs")
	post["status"], post["version"], post["body"] = "published", a.Version, "New release"
	a = saveDoc(t, owner, a.Slug, post)
	second := mirrorID(t, s, a, 2)
	runTwice(t, s, first)
	checkJobs(t, s, "SELECT sum(attempts)=0 FROM editorial_jobs")
	mustContain(t, owner.call(t, "GET", mirrorsURL, nil, 200), "needs_identity", true)
	mustContain(t, other.call(t, "GET", mirrorsURL, nil, 200), a.Slug, false)
	mustContain(t, other.call(t, "GET", profilesURL, nil, 200), "maya@example.org", false)
	mustContain(t, owner.call(t, "GET", profilesURL, nil, 200), "maya@example.org", true)
	for _, login := range []string{".", "..", ".GIT", "maya/name", "maya\\name", "maya\nname", "maya\x00"} {
		owner.call(t, "PUT", profilesURL, object{"issuer": gitLabIssuer, "login": login, "email": "maya@example.org"}, 422)
	}
	owner.call(t, "PUT", profilesURL, object{"issuer": gitLabIssuer, "login": "maya", "email": "fake@example.org"}, 422)
	chooseEmail(t, owner, "maya", "maya@example.org")
	other.call(t, "PUT", profilesURL, object{"issuer": gitLabIssuer, "login": "Maya", "email": "noah@example.org"}, 409)
	runTwice(t, s, second)
	if len(changes) != 0 {
		t.Fatal("earlier event bypassed")
	}
	paused := *s
	paused.git = nil
	runTwice(t, &paused, first)
	rotated := *dest
	rotated.Token = "new-credential"
	if mirrorTarget(rotated.Config) != mirrorTarget(dest.Config) {
		t.Fatal("token changed destination")
	}
	for _, field := range []string{"project", "branch", "directory", "base", "id"} {
		moved := *dest
		switch field {
		case "project":
			moved.Project++
		case "branch":
			moved.Branch = "other"
		case "directory":
			moved.Directory = "other"
		case "base":
			moved.BaseURL = "https://elsewhere.test"
		case "id":
			moved.ID = "other"
		}
		paused.git = &gitPublishing{mirrors: map[string]*mirrorConnection{mirrorTarget(moved.Config): &moved}}
		runTwice(t, &paused, first)
	}
	if len(changes) != 0 {
		t.Fatal("paused job redirected")
	}
	if nextJob(t, s) != first {
		t.Fatal("wrong outbox order")
	}
	runTwice(t, s, first)
	chooseEmail(t, owner, "newlogin", "maya@example.org")
	s.QueueDriver = "nats"
	runTwice(t, s, second)
	runTwice(t, s, first)
	if len(changes) != 2 || changes[0].Path != changes[1].Path || changes[0].Operation != "Publish" || changes[1].Operation != "Update" ||
		!strings.HasSuffix(string(changes[0].Data), "Original") || !strings.HasSuffix(string(changes[1].Data), "New release") {
		t.Fatal(changes)
	}
	for _, viewer := range []client{owner, admin} {
		raw := viewer.call(t, "GET", mirrorsURL, nil, 200)
		mustContain(t, raw, a.Slug, true)
		mustContain(t, raw, testMirrorSHA, true)
		for _, hidden := range []string{"@", "New release", "Private", "sensitive-placeholder", "Original"} {
			mustContain(t, raw, hidden, false)
		}
	}
	admin.call(t, "GET", mirrorsURL+"?before=bad", nil, 400)
}

func TestMirrorRetryAndCancellation(t *testing.T) {
	calls := 0
	dest := stubMirror(t, func(ctx context.Context, c gitpublish.Change, reserve func(string) error) (gitpublish.Receipt, error) {
		calls++
		if calls == 1 {
			return gitpublish.Receipt{}, gitpublish.ErrAccess
		}
		return confirmMirror(ctx, c, reserve)
	})
	s, anon := mirrorServer(t, dest)
	owner, admin := anon.login(t, "maya"), anon.login(t, "alex")
	chooseEmail(t, owner, "maya", "maya@example.org")
	post := object{"title": "Post", "body": "public", "status": "published"}
	a := saveDoc(t, owner, "", post)
	first := mirrorID(t, s, a, 1)
	runTwice(t, s, first)
	checkJobs(t, s, "SELECT state='failed' AND error<>'' FROM editorial_jobs WHERE id=$1", first)
	retry := fmt.Sprintf("/api/admin/mirrors/%d/retry", first)
	owner.call(t, "POST", retry, nil, 403)
	admin.call(t, "POST", retry, nil, 200)
	admin.call(t, "POST", retry, nil, 409)
	runTwice(t, s, first)
	admin.call(t, "POST", retry, nil, 409)
	if calls != 2 {
		t.Fatal("manual retry did not reuse job")
	}
	post["version"] = 1
	a = saveDoc(t, owner, a.Slug, post)
	id := mirrorID(t, s, a, 2)
	claim, err := s.claimJob(t.Context(), id)
	if err != nil || claim.id == 0 {
		t.Fatal(err)
	}
	dest.mirrorWriter = mirrorFunc(func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		saveDoc(t, owner, a.Slug, object{"version": a.Version, "status": "draft", "title": "Private", "body": "Secret"})
		return confirmMirror(ctx, c, guard)
	})
	if err = s.executeJob(t.Context(), claim); !errors.Is(err, errLeaseLost) {
		t.Fatal("stale worker could write", err)
	}
	checkJobs(t, s, "SELECT state='cancelled' AND attempts=0 FROM editorial_jobs WHERE id=$1", id)
	admin.call(t, "POST", fmt.Sprintf("/api/admin/mirrors/%d/retry", id), nil, 409)
	dest.mirrorWriter = mirrorFunc(confirmMirror)
	runTwice(t, s, mirrorID(t, s, a, 3))
	checkJobs(t, s, "SELECT count(*)=2 FROM editorial_jobs WHERE state='ready'")
}

func TestMirrorReconcile(t *testing.T) {
	dest := stubMirror(t, confirmMirror)
	s, anon := mirrorServer(t, dest)
	owner, admin := anon.login(t, "maya"), anon.login(t, "alex")
	chooseEmail(t, owner, "maya", "maya@example.org")
	const path = "/api/admin/mirrors/portal/reconcile"
	owner.call(t, "GET", path, nil, 403)
	owner.call(t, "POST", path, object{}, 403)
	admin.call(t, "GET", "/api/admin/mirrors/gone/reconcile", nil, 404)
	admin.call(t, "POST", path, object{}, 400)
	preview := func() string {
		var result struct {
			Preview string
			Items   []reconcileItem
		}
		data := admin.call(t, "GET", path, nil, 200)
		if json.Unmarshal([]byte(data), &result) != nil || result.Preview == "" {
			t.Fatal(data)
		}
		return result.Preview
	}
	old := preview()
	checkJobs(t, s, "SELECT NOT EXISTS(SELECT FROM editorial_jobs)")
	a := saveDoc(t, owner, "", object{"title": "Live", "body": "First", "status": "published"})
	runTwice(t, s, mirrorID(t, s, a, 1))
	admin.call(t, "POST", path, object{"preview": old}, 409)
	confirm := object{"preview": preview()}
	admin.call(t, "POST", path, confirm, 200)
	admin.call(t, "POST", path, confirm, 409)
	checkJobs(t, s, "SELECT count(*)=7 FROM editorial_jobs WHERE state='queued'")
	runTwice(t, s, mirrorID(t, s, a, 2))
	saveDoc(t, owner, a.Slug, object{"version": 1, "title": "Hidden", "status": "draft"})
	runTwice(t, s, mirrorID(t, s, a, 3))
	out := admin.call(t, "GET", path, nil, 200)
	mustContain(t, out, "Unpublish", true)
	mustContain(t, out, "Hidden", false)
	admin.call(t, "POST", path, object{"preview": preview()}, 200)
	checkJobs(t, s, "SELECT mirror_action='Unpublish' AND version=1 FROM editorial_jobs WHERE article_id=$1 AND mirror_event=4", a.ID)
}

func TestMirrorPublicationSources(t *testing.T) {
	dest := stubMirror(t, confirmMirror)
	s, anon := mirrorServer(t, dest)
	s.MCP = true
	s.Translator = &fakeTranslator{}
	const source = "articles/imported.md"
	sha := strings.Repeat("b", 40)
	git := &fakeGit{merge: gitpublish.Merge{SHA: sha, Files: []gitpublish.File{{Path: source}, {Path: "portal/maya/existing.md"}}},
		files: map[string]string{sha + source: "---\ntitle: Git original\n---\nBody"}}
	imported := gitpublish.Config{ID: "team", Provider: "gitlab", Project: 42, Branch: "main", Directory: "articles", Author: 2, BaseURL: dest.BaseURL}
	s.git.connections = map[string]*gitConnection{"team": {imported, git}}
	h, err := New(t.Context(), s.Config, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	anon.h = h
	owner, admin := anon.login(t, "maya"), anon.login(t, "alex")
	chooseEmail(t, owner, "maya", "maya@example.org")
	anon.call(t, "POST", "/hooks/git/portal", nil, 404)
	admin.call(t, "POST", "/api/admin/git/portal/retry/1", nil, 404)
	result := anon.call(t, "POST", "/hooks/git/team", nil, 200)
	mustContain(t, result, "published", true)
	mustContain(t, result, "existing.md", false)
	mustContain(t, admin.call(t, "GET", "/api/admin/mirrors/portal/reconcile", nil, 200), "imported", false)
	// The imported English original queues only a Russian translation.
	checkJobs(t, s, `SELECT count(*)=1 FROM editorial_jobs WHERE kind='translation' AND lang='ru'`)
	runTwice(t, s, nextJob(t, s))
	var draft draftReceipt
	issueMCPToken(t, owner, "draft").call(t, "create_draft", object{"title": "Статья", "body": "Черновик"}, 0, &draft)
	checkJobs(t, s, "SELECT NOT EXISTS(SELECT FROM editorial_jobs WHERE kind='mirror')")
	path := "/api/articles/" + draft.Slug + "/translation"
	approve := func(v int) {
		t.Helper()
		owner.call(t, "POST", path, object{"version": v}, 200)
		runTwice(t, s, nextJob(t, s))
		owner.call(t, "POST", path+"/approve", object{"version": v}, 200)
	}
	approve(1)
	runTwice(t, s, nextJob(t, s))
	checkJobs(t, s, "SELECT count(*)=1 FROM editorial_jobs WHERE kind='mirror'")
	a := saveDoc(t, owner, draft.Slug, object{"title": "Обновление", "body": "Редакция", "version": 1, "status": "revision"})
	approve(2)
	runTwice(t, s, nextJob(t, s))
	a = saveDoc(t, owner, a.Slug, object{"title": "Изменено", "body": "Опубликовано", "version": a.Version, "status": "published"})
	runTwice(t, s, mirrorID(t, s, a, 3))
	// Only the translation changes on this approval.
	approve(a.Version)
	checkJobs(t, s, `SELECT count(*)=3 AND count(*) FILTER(WHERE mirror_action='Update')=2
 FROM editorial_jobs WHERE kind='mirror' AND state='ready'`)
}

func TestMirrorAtomicityAndLease(t *testing.T) {
	dest := stubMirror(t, confirmMirror)
	s, anon := mirrorServer(t, dest)
	owner := anon.login(t, "maya")
	chooseEmail(t, owner, "maya", "maya@example.org")
	post := object{"status": "published", "title": "Transaction", "body": "Markdown"}
	jobSQL(t, s, "ALTER TABLE job_outbox ADD CONSTRAINT unavailable CHECK (false)")
	owner.call(t, "POST", "/api/articles", post, 500)
	checkJobs(t, s, `SELECT NOT EXISTS(SELECT FROM articles WHERE title='Transaction')
 AND NOT EXISTS(SELECT FROM editorial_jobs) AND NOT EXISTS(SELECT FROM git_mirror_bindings)`)
	jobSQL(t, s, "ALTER TABLE job_outbox DROP CONSTRAINT unavailable")
	a := saveDoc(t, owner, "", post)
	id := mirrorID(t, s, a, 1)
	stale, err := s.claimJob(t.Context(), id)
	if err != nil || stale.id == 0 {
		t.Fatal(err)
	}
	dest.mirrorWriter = mirrorFunc(func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		jobSQL(t, s, "UPDATE editorial_jobs SET lease_until=now()-interval '1 second' WHERE id=$1", id)
		return confirmMirror(ctx, c, guard)
	})
	if err = s.executeJob(t.Context(), stale); !errors.Is(err, errLeaseLost) {
		t.Fatal(err)
	}
	checkJobs(t, s, "SELECT expected_sha='' AND NOT owned FROM git_mirror_bindings")
	dest.mirrorWriter = mirrorFunc(confirmMirror)
	runTwice(t, s, id)
	checkJobs(t, s, "SELECT attempts=1 AND state='ready' FROM editorial_jobs WHERE id=$1", id)
}

func TestMirrorArchiveDuringFirstPush(t *testing.T) {
	l := newMirrorLab(t)
	dest := l.destination(t)
	writer := dest.mirrorWriter
	s, anon := mirrorServer(t, dest)
	owner, admin := anon.login(t, "maya"), anon.login(t, "alex")
	chooseEmail(t, owner, "maya", "maya@example.org")
	a := saveDoc(t, owner, "", object{"status": "published", "title": "In flight", "body": "Markdown"})
	dest.mirrorWriter = mirrorFunc(func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		return writer.Deliver(ctx, c, func(sha string) error {
			if err := guard(sha); err != nil {
				return err
			}
			admin.call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 200)
			if other, err := s.claimJob(ctx, 0); err != nil || other.id != 0 {
				t.Fatal("overtook in-flight push", err)
			}
			return nil
		})
	})
	if err := s.processJob(t.Context(), mirrorID(t, s, a, 1)); !errors.Is(err, errLeaseLost) {
		t.Fatal(err)
	}
	dest.mirrorWriter = writer
	jobSQL(t, s, "UPDATE git_mirror_bindings SET push_until=now()-interval '1 second'")
	runTwice(t, s, mirrorID(t, s, a, 2))
	if l.pushes.Load() != 2 || l.git(t, l.repo, "ls-tree", "-r", "main", "portal") != "" {
		t.Fatal("did not compensate after archive")
	}
	checkJobs(t, s, `SELECT state='ready' AND mirror_actor=1 AND version=1 FROM editorial_jobs WHERE mirror_event=2`)
}

func TestMirrorConcurrentPreview(t *testing.T) {
	s, anon := mirrorServer(t, stubMirror(t, confirmMirror))
	admin := anon.login(t, "alex")
	const path = "/api/admin/mirrors/portal/reconcile"
	var preview struct{ Preview string }
	if err := json.Unmarshal([]byte(admin.call(t, "GET", path, nil, 200)), &preview); err != nil {
		t.Fatal(err)
	}
	// Hold the first article so both confirmations can read the original page.
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err = tx.Exec(t.Context(), "SELECT id FROM articles ORDER BY id LIMIT 1 FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	result := make(chan int, 2)
	for range 2 {
		go func() { result <- admin.send("POST", path, preview).Code }()
	}
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	a, b := <-result, <-result
	if (a != 200 || b != 409) && (a != 409 || b != 200) {
		t.Fatal(a, b)
	}
	checkJobs(t, s, "SELECT count(*)=6 AND max(mirror_event)=1 FROM editorial_jobs")
}

func TestMirrorWithdrawWhileDisabled(t *testing.T) {
	dest := stubMirror(t, confirmMirror)
	s, anon := mirrorServer(t, dest)
	owner := anon.login(t, "maya")
	chooseEmail(t, owner, "maya", "maya@example.org")
	a := saveDoc(t, owner, "", object{"title": "Approved", "body": "First", "status": "published"})
	runTwice(t, s, mirrorID(t, s, a, 1))
	paused := s.Config
	paused.git = nil
	h, err := New(t.Context(), paused, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	owner.h = h
	a = saveDoc(t, owner, a.Slug, object{"title": "Internal only", "body": "Second", "version": a.Version, "status": "published"})
	saveDoc(t, owner, a.Slug, object{"title": "Private", "version": a.Version, "status": "draft"})
	deletion := mirrorID(t, s, a, 2)
	off := &server{Config: paused, pool: s.pool}
	runTwice(t, off, deletion)
	checkJobs(t, s, "SELECT attempts=0 AND version=1 FROM editorial_jobs WHERE id=$1", deletion)
	dest.mirrorWriter = mirrorFunc(func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		if len(c.Data) != 0 || c.Title != "Approved" || c.Operation != "Unpublish" {
			t.Fatal(c)
		}
		return confirmMirror(ctx, c, guard)
	})
	runTwice(t, s, deletion)
	checkJobs(t, s, "SELECT state='ready' FROM editorial_jobs WHERE id=$1", deletion)
}

func TestMirrorMigration(t *testing.T) {
	s := jobServer(t)
	sql := stdlib.OpenDBFromPool(s.pool)
	defer sql.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sql, os.DirFS("../store/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the real pre-upgrade unique constraint, job IDs and outbox.
	if _, err = provider.ApplyVersion(t.Context(), 18, false); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.ApplyVersion(t.Context(), 17, false); err != nil {
		t.Fatal(err)
	}
	jobSQL(t, s, `INSERT INTO articles(slug,author_id,title,description,tags,body_md,body_html,status,published_at)
 VALUES('old',1,'Published','','{}','Text','Text','published',now());
 INSERT INTO article_revisions(article_id,version,editor_id,document) VALUES(1,1,1,'{"title":"Published","body":"Text"}');
 INSERT INTO editorial_jobs(article_id,version,kind,lang,state,attempts) VALUES
 (1,1,'translation','en','queued',1),(1,1,'speech','ru','ready',2);
 INSERT INTO job_outbox(job_id,send_epoch) SELECT id,5 FROM editorial_jobs;
 INSERT INTO speech_tracks VALUES(2,repeat('b',64))`)
	if _, err = provider.ApplyVersion(t.Context(), 17, true); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.ApplyVersion(t.Context(), 18, true); err != nil {
		t.Fatal(err)
	}
	checkJobs(t, s, "SELECT count(*)=2 AND sum(attempts)=3 AND sum(send_epoch)=10 FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id")
	runTwice(t, s, 1)
	checkJobs(t, s, "SELECT count(*)=1 FROM translations")
	checkJobs(t, s, "SELECT count(*)=1 FROM speech_tracks WHERE job_id=2")
}

func TestMirrorRetryLimit(t *testing.T) {
	dest := stubMirror(t, func(ctx context.Context, c gitpublish.Change, guard func(string) error) (gitpublish.Receipt, error) {
		if c.Title == "Offline" {
			return gitpublish.Receipt{}, gitpublish.ErrTemporary
		}
		return confirmMirror(ctx, c, guard)
	})
	s, anon := mirrorServer(t, dest)
	owner := anon.login(t, "maya")
	chooseEmail(t, owner, "maya", "maya@example.org")
	publish := func(title string) saved {
		return saveDoc(t, owner, "", object{"status": "published", "title": title, "body": "Article"})
	}
	a := publish("Offline")
	id := mirrorID(t, s, a, 1)
	for attempt := 1; attempt <= 6; attempt++ {
		jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", id)
		runTwice(t, s, id)
		if attempt < 6 {
			checkJobs(t, s, `SELECT state='queued' AND attempts=$2 AND next_attempt_at>=now()+$3::interval
 FROM editorial_jobs WHERE id=$1`, id, attempt, fmt.Sprintf("%d seconds", (3<<(attempt-1))-1))
		}
	}
	checkJobs(t, s, `SELECT state='failed' AND attempts=6 AND error<>'' FROM editorial_jobs WHERE id=$1`, id)
	saveDoc(t, owner, a.Slug, object{"status": "published", "version": 1, "title": "New", "body": "Still blocked"})
	other := publish("Available")
	runTwice(t, s, mirrorID(t, s, other, 1))
	checkJobs(t, s, `SELECT state='ready' FROM editorial_jobs WHERE article_id=$1`, other.ID)
	checkJobs(t, s, `SELECT attempts=0 FROM editorial_jobs WHERE article_id=$1 AND mirror_event=2`, a.ID)
}
