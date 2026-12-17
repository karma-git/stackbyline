package app

import (
	"context"
	"github.com/karma-git/engineering-community/internal/document"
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
		if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "" || !strings.Contains(w.Body.String(), "public-story") || strings.Contains(w.Body.String(), "draft-private") || strings.Contains(w.Body.String(), "<script>") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	anon.call(t, "GET", "/article/"+draft.Slug, nil, 404)
	anon.call(t, "GET", "/api/articles", nil, 401)
	anon.call(t, "GET", "/api/people", nil, 401)
}
