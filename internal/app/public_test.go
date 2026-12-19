package app

import (
	"context"
	"github.com/karma-git/stackbyline/internal/document"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublic(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reply(w, object{"issuer": "http://" + r.Host}) }))
	defer idp.Close()
	issuer := idp.URL
	policy := filepath.Join(t.TempDir(), "privacy.html")
	if err := os.WriteFile(policy, []byte("<h1>Privacy</h1>"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{PrivacyFile: policy, Public: true, Issuer: issuer, Origin: "https://example.test", Media: t.TempDir()}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Public = false
	if _, e := New(ctx, cfg, pool); e == nil {
		t.Fatal("unsafe mode change")
	}
	if _, err = pool.Exec(ctx, "INSERT INTO users (name,role) VALUES('Author','author')"); err != nil {
		t.Fatal(err)
	}
	s := server{pool: pool}
	write := func(title, status string) saved {
		t.Helper()
		a, e := s.persist(ctx, 1, "", submission{Status: status, Document: document.Document{Metadata: document.Metadata{Title: title}, Body: "**Read**"}})
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	draft := write("draft-private", "draft")
	pub := write("public-story <script>", "published")
	anon := client{h, nil}
	w := anon.send("GET", "/privacy", nil)
	if w.Code != 200 || w.Body.String() != "<h1>Privacy</h1>" || w.Header().Get("X-Robots-Tag") != "" {
		t.Fatal("missing public policy")
	}
	if !strings.Contains(anon.call(t, "GET", "/", nil, 200), `href="/privacy"`) || !strings.Contains(anon.call(t, "GET", "/api/me", nil, 200), `"privacy":true`) {
		t.Fatal("missing privacy link")
	}
	for _, path := range []string{"/", "/feed.xml", "/article/" + pub.Slug, "/?q=story"} {
		w := anon.send("GET", path, nil)
		if path != "/feed.xml" && (!strings.Contains(w.Body.String(), `href="/sign-in"`) ||
			!strings.Contains(w.Body.String(), `href="/sign-up"`) || strings.Contains(w.Body.String(), "/auth/login")) {
			t.Fatalf("wrong guest header on %s", path)
		}
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "" || !strings.Contains(w.Body.String(), "public-story") || strings.Contains(w.Body.String(), "draft-private") || strings.Contains(w.Body.String(), "<script>") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	anon.call(t, "GET", "/article/"+draft.Slug, nil, 404)
	anon.call(t, "GET", "/api/articles", nil, 401)
	anon.call(t, "GET", "/api/people", nil, 401)
}

func TestPublicAccessPages(t *testing.T) {
	cfg := Config{Public: true, DefaultRole: "member", Origin: "https://example.test", Media: t.TempDir()}
	pool := testPool(t)
	makeClient := func() client {
		t.Helper()
		h, err := New(t.Context(), cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		return client{h, nil}
	}
	guest := makeClient()
	if body := guest.call(t, "GET", "/", nil, 200); strings.Contains(body, "/sign-") {
		t.Fatal("advertised sign-in without providers")
	}
	for _, path := range []string{"/sign-in", "/sign-up"} {
		guest.call(t, "GET", path, nil, 303)
	}
	cfg.GitHubClientID, cfg.GitHubSecret = "fixture", "fixture"
	guest = makeClient()
	home := guest.call(t, "GET", "/", nil, 200)
	if !strings.Contains(home, `href="/sign-in"`) || !strings.Contains(home, `href="/sign-up"`) ||
		strings.Contains(home, "/auth/github") || strings.Contains(home, `href="/privacy"`) {
		t.Fatal("incorrect public navigation")
	}
	in := guest.send("GET", "/sign-in?return_to=https://outside.example", nil)
	if in.Code != 200 || !strings.Contains(in.Header().Get("X-Robots-Tag"), "noindex") ||
		!strings.Contains(in.Body.String(), `href="/auth/github/login"`) || strings.Contains(in.Body.String(), "outside.example") {
		t.Fatal("unexpected sign-in response")
	}
	up := guest.call(t, "GET", "/sign-up?return_to=/edit/draft", nil, 200)
	if !strings.Contains(up, `href="/auth/github/login?intent=signup&amp;return_to=%2Fedit%2Fdraft"`) ||
		!strings.Contains(up, `href="/sign-in?return_to=%2Fedit%2Fdraft"`) || strings.Contains(up, "Continue with Google") {
		t.Fatal("wrong sign-up links")
	}
}
