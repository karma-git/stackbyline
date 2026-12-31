package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/document"
	"go.yaml.in/yaml/v3"
)

// Exercise the documented private profile against a real PostgreSQL schema
// and a loopback TLS issuer. No broker or provider credentials are needed.
func TestMinimalInstance(t *testing.T) {
	var discovery atomic.Int32
	idp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			t.Errorf("unexpected discovery %s", r.URL.Path)
		}
		discovery.Add(1)
		issuer := "https://" + r.Host
		reply(w, object{"issuer": issuer, "authorization_endpoint": issuer + "/auth", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
	}))
	defer idp.Close()
	ctx := oidc.ClientContext(t.Context(), idp.Client())
	env := environment{
		"OIDC_ISSUER": idp.URL, "OIDC_CLIENT_SECRET": "example-only", "MEDIA_DIR": t.TempDir(),
		"GIT_CONNECTIONS": "invalid-unused-credentials", "GOOGLE_CLIENT_ID": "unused", "OKTA_ISSUER": "https://unused.invalid",
		"NATS_URL": "nats://unused.invalid", "TRANSLATION_URL": "https://unused.invalid", "ELEVENLABS_API_KEY": "unused",
	}
	opts, err := ParseStartup([]string{"--config", "../../stackbyline.example.yaml"}, env.lookup, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	cfg := opts.Config
	if cfg.NATS != "" || cfg.store != nil || cfg.git != nil || cfg.Translator != nil || cfg.Speech != nil {
		t.Fatal("unexpected external provider or broker")
	}
	pool := testPool(t)
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h: h}
	guest.call(t, "GET", "/readyz", nil, 200)
	guest.call(t, "GET", "/api/articles", nil, 401)
	for _, path := range []string{"/", "/api/me", "/article/private", "/healthz"} {
		res := guest.send("GET", path, nil)
		csp := res.Header().Get("Content-Security-Policy")
		if res.Code != 200 || !strings.Contains(csp, "connect-src 'self';") || strings.Contains(csp, "://") {
			t.Fatalf("private %s: %d %q", path, res.Code, csp)
		}
	}
	bootstrap := guest.call(t, "GET", "/api/me", nil, 200)
	var me struct {
		Logins   []loginOption
		Features map[string]bool
	}
	if json.Unmarshal([]byte(bootstrap), &me) != nil || len(me.Logins) != 1 || me.Logins[0].Path != "/auth/login" || !me.Features["mcp"] || !me.Features["oidc"] || strings.Contains(bootstrap, "example-only") {
		t.Fatal("wrong session bootstrap")
	}
	for key, enabled := range me.Features {
		if enabled && key != "mcp" && key != "oidc" {
			t.Errorf("unexpected capability %q", key)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users(name,role) VALUES('Engineer','admin')`); err != nil {
		t.Fatal(err)
	}
	session := token()
	if _, err := pool.Exec(ctx, `INSERT INTO sessions(hash,user_id) VALUES($1,1)`, digest(session)); err != nil {
		t.Fatal(err)
	}
	admin := client{h, &http.Cookie{Name: "session", Value: session}}
	for method, paths := range map[string][]string{
		"GET":    {"/feed.xml", "/sign-in", "/sign-up", "/privacy", "/api/reader", "/api/reader/a", "/api/git/imports", "/git-imports", "/api/articles/a/speech", "/audio/x", "/api/jobs/metrics", "/api/translations", "/translations", "/translations/a", "/api/articles/a/translation", "/auth/okta/login", "/auth/github/login", "/auth/telegram/login", "/auth/google/login"},
		"POST":   {"/api/demo", "/api/articles/1/comments", "/hooks/git/blog", "/api/admin/git/blog/retry/1", "/api/articles/a/speech", "/api/articles/a/translation", "/api/articles/a/translation/approve"},
		"PUT":    {"/api/endorse", "/api/follow", "/api/articles/1/vote"},
		"DELETE": {"/api/comments/1"},
	} {
		for _, path := range paths {
			guest.call(t, method, path, nil, 404)
			admin.call(t, method, path, nil, 404)
		}
	}
	a := saveDoc(t, admin, "", object{"title": "Connection pooling", "body": "Private text", "tags": []string{"postgres"}, "status": "published"})
	for path, snippet := range map[string]string{
		"/api/articles?q=pooling": a.Slug, "/api/articles/" + a.Slug: "Private text",
		"/api/people?tag=postgres": "Engineer", "/api/people?q=postgres": "Engineer", "/api/people/1": "postgres", "/api/topics": "postgres",
	} {
		mustContain(t, admin.call(t, "GET", path, nil, 200), snippet, true)
	}
	mustContain(t, guest.call(t, "GET", "/article/"+a.Slug, nil, 200), "Private text", false)
	m := issueMCPToken(t, admin, "read")
	list := m.request(t, "tools/list", object{}, "")
	if list.Code != 200 {
		t.Fatal(list.Code)
	}
	for _, name := range []string{"following", "popular", "comment", "endorse", "reader", "speech", "translation", "git_import"} {
		mustContain(t, list.Body.String(), name, false)
	}
	var search searchResults
	m.call(t, "search_articles", object{"tag": "postgres"}, 0, &search)
	if len(search.Articles) != 1 || search.Articles[0].Slug != a.Slug {
		t.Fatal("core MCP search unavailable")
	}
	for _, view := range []string{"following", "popular"} {
		admin.call(t, "GET", "/api/articles?view="+view, nil, 404)
		m.call(t, "search_articles", object{"view": view}, 404, nil)
	}
	var spec struct{ Paths map[string]any }
	raw := admin.call(t, "GET", "/openapi.yaml", nil, 200)
	if err := yaml.Unmarshal([]byte(raw), &spec); err != nil || spec.Paths["/api/people/{userId}"] == nil || spec.Paths["/api/articles/{articleId}/bookmark"] == nil {
		t.Fatal("core API missing", err)
	}
	for _, name := range []string{"/api/reader", "/api/endorse", "/api/comments/", "/api/git", "/hooks/git", "/speech", "/api/translations", "/api/follow", "/vote", "discussion:", "following:", "- popular", "- following"} {
		mustContain(t, raw, name, false)
	}
	if discovery.Load() != 1 {
		t.Fatal("unexpected issuer requests", discovery.Load())
	}
}

func TestFeatureRestarts(t *testing.T) {
	pool := testPool(t)
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Social: true, Comments: true, Endorsements: true, Reader: true, Gravatar: true}
	start := func(c Config) http.Handler {
		t.Helper()
		h, err := New(t.Context(), c, pool)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	guest := client{h: start(cfg)}
	member := guest.login(t, "sam")
	owner := guest.login(t, "maya")
	a := saveDoc(t, owner, "", object{"title": "An article", "body": "Text", "tags": []string{"test"}, "status": "published"})
	article := "/api/articles/" + a.Slug
	action := fmt.Sprintf("/api/articles/%d/", a.ID)
	member.call(t, "POST", action+"comments", object{"body": "preserved discussion"}, 200)
	member.call(t, "PUT", action+"vote", object{"active": true}, 200)
	member.call(t, "PUT", "/api/follow", object{"author": 2, "active": true}, 200)
	member.call(t, "PUT", "/api/endorse", object{"author": 2, "tag": "test", "active": true}, 200)
	checkEnabled := func() {
		t.Helper()
		detail := member.call(t, "GET", article, nil, 200)
		for _, term := range []string{"preserved discussion", `"voted":true`, `"following":true`} {
			mustContain(t, detail, term, true)
		}
		mustContain(t, member.call(t, "GET", "/api/people/2", nil, 200), `"endorsed":true`, true)
		member.call(t, "GET", "/api/reader/"+a.Slug, nil, 200)
		mustContain(t, member.send("GET", "/api/me", nil).Header().Get("Content-Security-Policy"), "https://gravatar.com/avatar/", true)
		spec := member.call(t, "GET", "/openapi.yaml", nil, 200)
		for _, route := range []string{"/api/endorse", "/api/follow", "/api/reader", "/api/articles/{articleId}/comments", "/api/articles/{articleId}/vote"} {
			mustContain(t, spec, route, true)
		}
	}
	checkEnabled()
	off := Config{Demo: true, Origin: cfg.Origin, Media: cfg.Media}
	member.h = start(off)
	for _, path := range []string{article, "/api/articles", "/api/people", "/api/people/2", "/api/topics"} {
		got := member.call(t, "GET", path, nil, 200)
		for _, term := range []string{"preserved discussion", `"comments":`, `"discussion":`, `"votes":`, `"voted":`, `"followers":`, `"following":`, `"endorsed":`, `"endorsements":`} {
			mustContain(t, got, term, false)
		}
	}
	member.call(t, "PUT", action+"bookmark", object{"active": true}, 200)
	member.call(t, "GET", "/api/reader/"+a.Slug, nil, 404)
	member.call(t, "PUT", "/api/endorse", nil, 404)
	member.call(t, "PUT", "/api/follow", nil, 404)
	member.call(t, "PUT", action+"vote", nil, 404)
	member.call(t, "POST", action+"comments", nil, 404)
	member.call(t, "DELETE", "/api/comments/1", nil, 404)
	mustContain(t, member.send("GET", "/api/me", nil).Header().Get("Content-Security-Policy"), "gravatar.com", false)
	// The feature switches are independent. Sorting still works without comments.
	off.Social = true
	member.h = start(off)
	member.call(t, "GET", "/api/articles?view=popular", nil, 200)
	mustContain(t, member.call(t, "GET", article, nil, 200), "preserved discussion", false)
	off.Social, off.Comments = false, true
	member.h = start(off)
	mustContain(t, member.call(t, "GET", article, nil, 200), "preserved discussion", true)
	member.call(t, "GET", "/api/articles?view=popular", nil, 404)
	off.Comments, off.Endorsements = false, true
	member.h = start(off)
	profile := member.call(t, "GET", "/api/people/2", nil, 200)
	mustContain(t, profile, `"endorsed":true`, true)
	mustContain(t, profile, `"following":`, false)
	member.call(t, "PUT", "/api/follow", nil, 404)
	off.BehindTunnel = true
	member.h = start(off)
	member.call(t, "GET", "/api/me", nil, 429)
	member.call(t, "GET", "/readyz", nil, 200)
	member.h = start(cfg)
	checkEnabled()
	mustContain(t, member.call(t, "GET", article, nil, 200), `"bookmarked":true`, true)
}

func TestSuspendGuestRead(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	env := environment{"BASE_URL": "https://blog.example", "MEDIA_DIR": t.TempDir(), "INSTANCE_AUDIENCE": "public", "ENABLE_READER": "true"}
	start := func(enabled string) client {
		t.Helper()
		env["PUBLIC_READ"] = enabled
		opt, err := ParseStartup(nil, env.lookup, io.Discard)
		if err != nil || opt.Config.DefaultRole != "member" {
			t.Fatal("incorrect public settings", err)
		}
		h, err := New(ctx, opt.Config, pool)
		if err != nil {
			t.Fatal(err)
		}
		return client{h: h}
	}
	guest := start("true")
	if _, err := pool.Exec(ctx, `INSERT INTO users(name,role) VALUES('Writer','author')`); err != nil {
		t.Fatal(err)
	}
	s := server{pool: pool}
	a, err := s.persist(ctx, 1, "", submission{Status: "published", Document: document.Document{Metadata: document.Metadata{Title: "Public example"}, Body: "Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, guest.call(t, "GET", "/feed.xml", nil, 200), "Public example", true)
	paused := start("false")
	for _, path := range []string{"/", "/article/" + a.Slug} {
		mustContain(t, paused.call(t, "GET", path, nil, 200), "Public example", false)
	}
	paused.call(t, "GET", "/feed.xml", nil, 404)
	for _, path := range []string{"/api/reader", "/api/reader/" + a.Slug, "/media/x", "/docs", "/openapi.yaml"} {
		paused.call(t, "GET", path, nil, 401)
	}
	mustContain(t, start("true").call(t, "GET", "/article/"+a.Slug, nil, 200), "Public example", true)
}

// A translation may be disabled while speech is still backed by the same
// broker. Do not lose the old job, block the next one or spend retry attempts.
func TestMixedJobsAfterRestart(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	tr, voice := &fakeTranslator{}, &fakeSpeech{}
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Translator: tr, Speech: voice, Voices: map[string]string{"ru": "voice1"}}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	owner := (client{h: h}).login(t, "maya")
	a := saveDoc(t, owner, "", object{"title": "Статья", "body": "Материал о работе с базой", "status": "published"})
	path := "/api/articles/" + a.Slug
	both := &server{Config: cfg, pool: pool}
	translation := nextJob(t, both)
	owner.call(t, "POST", path+"/speech", object{"lang": "ru", "version": 1}, 200)
	cfg.Translator = nil
	speechOnly := &server{Config: cfg, pool: pool}
	// Job already delivered to the previous configuration.
	if err := speechOnly.processJob(ctx, translation); err != nil {
		t.Fatal(err)
	}
	speechID := nextJob(t, speechOnly)
	if speechID == translation {
		t.Fatal("paused job was dispatched")
	}
	runTwice(t, speechOnly, speechID)
	var pending bool
	if err := pool.QueryRow(ctx, `SELECT state='queued' AND attempts=0 AND sent_at IS NULL
 FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id WHERE j.id=$1`, translation).Scan(&pending); err != nil || !pending || tr.calls != 0 || voice.calls != 1 {
		t.Fatal("wrong job after restart", err)
	}
	if got := nextJob(t, both); got != translation {
		t.Fatal("lost the original translation")
	}
	runTwice(t, both, translation)
	owner.call(t, "POST", path+"/translation/approve", object{"version": 1}, 200)
	mustContain(t, owner.call(t, "GET", path, nil, 200), "SyntheticEnglish", true)
	h, err = New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	paused := client{h, owner.cookie}
	paused.call(t, "GET", path+"/translation", nil, 404)
	paused.call(t, "GET", path+"/export?lang=en", nil, 404)
	mustContain(t, paused.call(t, "GET", path, nil, 200), "SyntheticEnglish", false)
	mustContain(t, paused.call(t, "GET", "/api/articles?q=SyntheticEnglish", nil, 200), a.Slug, false)
	if tr.calls != 1 {
		t.Fatal("duplicate provider call")
	}
	restored, err := New(ctx, both.Config, pool)
	if err != nil {
		t.Fatal(err)
	}
	owner.h = restored
	mustContain(t, owner.call(t, "GET", path, nil, 200), "SyntheticEnglish", true)
}

func TestDatabaseOutageProbes(t *testing.T) {
	// Disconnect only this handler's pool. Other tests can keep using PostgreSQL.
	cfg := testPool(t).Config()
	var offline atomic.Bool
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if offline.Load() {
			return nil, errors.New("database offline")
		}
		return dial(ctx, network, addr)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, err := New(t.Context(), Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir()}, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h: h}
	guest.call(t, "GET", "/readyz", nil, 200)
	offline.Store(true)
	pool.Reset()
	guest.call(t, "GET", "/healthz", nil, 200)
	guest.call(t, "GET", "/readyz", nil, 503)
	offline.Store(false)
	guest.call(t, "GET", "/readyz", nil, 200)
}
