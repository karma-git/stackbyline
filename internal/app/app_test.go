package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/store"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + token()[:12]
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		pool.Close()
	})
	for i := 0; i < 2; i++ {
		if err = store.Migrate(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

type client struct {
	h      http.Handler
	cookie *http.Cookie
}

func (c client) send(method, path string, data any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	switch b := data.(type) {
	case []byte:
		buf.Write(b)
	case nil:
	default:
		json.NewEncoder(&buf).Encode(data)
	}
	r := httptest.NewRequest(method, path, &buf)
	r.Header.Set("X-Community", "1")
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	return w
}
func (c client) call(t *testing.T, method, path string, data any, expected int) string {
	t.Helper()
	w := c.send(method, path, data)
	if w.Code != expected {
		t.Fatalf("%s %s got %d expected %d: %s", method, path, w.Code, expected, w.Body)
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing cache policy")
	}
	return w.Body.String()
}
func (c client) login(t *testing.T, subject string) client {
	t.Helper()
	w := c.send("POST", "/api/demo", object{"subject": subject})
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	return client{c.h, w.Result().Cookies()[0]}
}
func TestCommunity(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	h, e := New(ctx, Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Ranking: true, Social: true, Comments: true, Endorsements: true}, pool)
	if e != nil {
		t.Fatal(e)
	}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	admin := anon.login(t, "alex")
	reader := anon.login(t, "sam")
	for _, path := range []string{"/api/articles", "/api/topics", "/api/people", "/media/abc", "/api/articles?q=secret", "/api/audit"} {
		anon.call(t, "GET", path, nil, 401)
	}
	for _, origin := range []string{"", "https://other.invalid"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/logout", nil)
		req.AddCookie(reader.cookie)
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("X-Community", "1")
		}
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("CSRF %d", w.Code)
		}
	}
	reader.call(t, "POST", "/api/articles", object{}, 403)
	owner.call(t, "POST", "/api/media", []byte("<svg/>"), 415)
	owner.call(t, "POST", "/api/media", make([]byte, imageLimit+1), 413)
	var img bytes.Buffer
	if e = png.Encode(&img, image.NewGray(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	var asset struct{ URL string }
	if e = json.Unmarshal([]byte(owner.call(t, "POST", "/api/media", img.Bytes(), 200)), &asset); e != nil {
		t.Fatal(e)
	}
	md := "---\ntitle: SecretDraft\ntags: [Infra]\n---\n**Hello**\n\n![chart](" + asset.URL + ")"
	var data object
	if e = json.Unmarshal([]byte(owner.call(t, "POST", "/api/import", []byte(md), 200)), &data); e != nil {
		t.Fatal(e)
	}
	data["status"] = "draft"
	var a saved
	if e = json.Unmarshal([]byte(owner.call(t, "POST", "/api/articles", data, 200)), &a); e != nil {
		t.Fatal(e)
	}
	path := "/api/articles/" + a.Slug
	action := fmt.Sprintf("/api/articles/%d/", a.ID)
	owner.call(t, "GET", asset.URL, nil, 200)
	for _, p := range []string{path, asset.URL, path + "/export"} {
		admin.call(t, "GET", p, nil, 404)
	}
	if got := reader.call(t, "GET", "/api/articles?q=SecretDraft", nil, 200); strings.TrimSpace(got) != "[]" {
		t.Fatal(got)
	}
	if !strings.Contains(owner.call(t, "GET", "/api/articles?view=drafts", nil, 200), "SecretDraft") {
		t.Fatal("missing draft")
	}
	data["status"] = "published"
	data["version"] = 1
	admin.call(t, "PUT", path, data, 409)
	owner.call(t, "PUT", path, data, 200)
	owner.call(t, "PUT", path, data, 409)
	if !strings.Contains(reader.call(t, "GET", "/api/articles?q=SecretDraft", nil, 200), a.Slug) {
		t.Fatal("missing search result")
	}
	if !strings.HasSuffix(reader.call(t, "GET", path+"/export", nil, 200), data["body"].(string)) {
		t.Fatal("export mismatch")
	}
	var preview, article struct{ HTML string }
	json.Unmarshal([]byte(reader.call(t, "POST", "/api/preview", object{"body": data["body"]}, 200)), &preview)
	json.Unmarshal([]byte(reader.call(t, "GET", path, nil, 200)), &article)
	if preview.HTML == "" || preview.HTML != article.HTML {
		t.Fatal("preview mismatch")
	}
	reader.call(t, "GET", asset.URL, nil, 200)
	on := object{"active": true}
	owner.call(t, "PUT", action+"vote", on, 403)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Go(func() {
			if w := reader.send("PUT", action+"vote", on); w.Code != 200 {
				t.Errorf("concurrent vote: %s", w.Body)
			}
		})
	}
	wg.Wait()
	var count, total int
	if e = pool.QueryRow(ctx, "SELECT count(*),sum(delta) FROM reputation_events WHERE article_id=$1", a.ID).Scan(&count, &total); e != nil || count != 1 || total != 1 {
		t.Fatal(count, total, e)
	}
	reader.call(t, "PUT", action+"vote", object{"active": false}, 200)
	reader.call(t, "PUT", action+"bookmark", on, 200)
	reader.call(t, "PUT", "/api/follow", object{"tag": "infra", "active": true}, 200)
	for _, view := range []string{"following", "saved", "popular"} {
		if !strings.Contains(reader.call(t, "GET", "/api/articles?view="+view, nil, 200), a.Slug) {
			t.Fatal(view)
		}
	}
	endorsement := object{"author": 2, "tag": "infra", "active": true}
	owner.call(t, "PUT", "/api/endorse", endorsement, 400)
	reader.call(t, "PUT", "/api/endorse", endorsement, 200)
	if !strings.Contains(reader.call(t, "GET", "/api/people/2", nil, 200), `"endorsed":true`) {
		t.Fatal("endorsement")
	}
	reader.call(t, "POST", action+"comments", object{"body": "Useful!"}, 200)
	if !strings.Contains(owner.call(t, "GET", path, nil, 200), "Useful!") {
		t.Fatal("comment")
	}
	var commentID int
	if err := pool.QueryRow(ctx, "SELECT id FROM comments WHERE article_id=$1", a.ID).Scan(&commentID); err != nil {
		t.Fatal(err)
	}
	admin.call(t, "DELETE", fmt.Sprintf("/api/comments/%d", commentID), nil, 200)
	if strings.Contains(owner.call(t, "GET", path, nil, 200), "Useful!") {
		t.Fatal("hidden comment")
	}
	data["version"] = 2
	data["status"] = "draft"
	owner.call(t, "PUT", path, data, 200)
	reader.call(t, "GET", asset.URL, nil, 404)
	data["version"] = 3
	data["status"] = "published"
	owner.call(t, "PUT", path, data, 200)
	reader.call(t, "POST", action+"archive", nil, 403)
	admin.call(t, "POST", action+"archive", nil, 200)
	if !strings.Contains(admin.call(t, "GET", "/api/audit", nil, 200), "archive_article") {
		t.Fatal("audit")
	}
	reader.call(t, "GET", path, nil, 404)
	reader.call(t, "GET", asset.URL, nil, 404)
	reader.call(t, "POST", "/api/logout", nil, 200)
	reader.call(t, "GET", "/api/articles", nil, 401)
}
func TestFailClosed(t *testing.T) {
	t.Setenv("BASE_URL", "https://community.example")
	t.Setenv("ENABLE_OIDC", "true")
	t.Setenv("OIDC_ISSUER", "")
	for _, value := range []string{"true", "false"} {
		t.Setenv("DEMO", value)
		if _, err := ConfigFromEnv(); err == nil {
			t.Fatal("unsafe config")
		}
	}
}

func TestDisplayName(t *testing.T) {
	pool := testPool(t)
	h, err := New(context.Background(), Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir()}, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h, nil}
	owner := guest.login(t, "maya")
	reader := guest.login(t, "sam")
	guest.call(t, "PUT", "/api/me", object{"name": "Guest"}, 401)
	for _, name := range []string{"", "  ", "abc@example.org", "a＠example.org", "A\nB", "A\u202eB", strings.Repeat("x", 41)} {
		owner.call(t, "PUT", "/api/me", object{"name": name}, 400)
	}
	owner.call(t, "PUT", "/api/me", object{"id": 6, "name": "Other"}, 400)
	owner.call(t, "PUT", "/api/me", object{"name": "  sAm TaYlOr  ", "bio": "lost"}, 409)
	owner.call(t, "PUT", "/api/me", object{"name": "Straße"}, 200)
	reader.call(t, "PUT", "/api/me", object{"name": "STRASSE"}, 409)
	owner.call(t, "PUT", "/api/me", object{"name": "МАЙЯ"}, 200)
	reader.call(t, "PUT", "/api/me", object{"name": "майя"}, 409)
	owner.call(t, "PUT", "/api/me", object{"name": "майя"}, 200)
	owner.call(t, "PUT", "/api/me", object{"name": "  Μάγια  "}, 200)
	data := owner.call(t, "GET", "/api/me", nil, 200)
	if !strings.Contains(data, "Μάγια") || !strings.Contains(data, "Infrastructure engineer") {
		t.Fatal(data)
	}
	owner.call(t, "PUT", "/api/me", object{"bio": "New bio"}, 200)
	for _, path := range []string{"/api/people/2", "/api/articles?author=2"} {
		data = reader.call(t, "GET", path, nil, 200)
		if !strings.Contains(data, "Μάγια") || strings.Contains(data, "Maya Chen") {
			t.Fatal(path)
		}
	}
	if !strings.Contains(reader.call(t, "GET", "/api/me", nil, 200), "Sam Taylor") {
		t.Fatal("other user changed")
	}
}
