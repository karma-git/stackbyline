package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/gitpublish"
)

const historyURL = "/api/git/imports"
const hookURL = "/hooks/git/blog"

func strictServer(t *testing.T) (*server, *gitConnection, *fakeGit, client) {
	t.Helper()
	pool := testPool(t)
	g := &fakeGit{merge: gitpublish.Merge{SHA: strings.Repeat("a", 40)}, files: map[string]string{}}
	conn := &gitConnection{gitpublish.Config{ID: "blog", Provider: "github", Project: 42, Directory: "articles", Author: 2, Validation: "v1"}, g}
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), git: &gitPublishing{connections: map[string]*gitConnection{"blog": conn}}}
	h, err := New(t.Context(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	return &server{Config: cfg, pool: pool}, conn, g, client{h, nil}
}

func TestGitValidationExamples(t *testing.T) {
	_, _, g, anon := strictServer(t)
	data, err := os.ReadFile("../articlecheck/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, YAML, Body, Error string }
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		path := "articles/strict-" + tc.Name + ".md"
		g.merge.Files = append(g.merge.Files, gitpublish.File{Path: path})
		g.files[g.merge.SHA+path] = "---\n" + tc.YAML + "\n---\n" + tc.Body
	}
	var result struct{ Files []importResult }
	raw := anon.call(t, "POST", hookURL, nil, 200)
	if err = json.Unmarshal([]byte(raw), &result); err != nil || len(result.Files) != len(cases) {
		t.Fatal(raw, err)
	}
	for i, tc := range cases {
		got := result.Files[i]
		if got.Code != tc.Error || (tc.Error == "") != (got.Version == 1) || (tc.Error != "" && got.Hint == "") {
			t.Errorf("%s: expected %q, got %+v", tc.Name, tc.Error, got)
		}
		if tc.Name == "number" && (got.Line != 2 || got.Column != 8) {
			t.Errorf("wrong position: %+v", got)
		}
	}
}

func TestGitResultAccessAndDisconnect(t *testing.T) {
	s, conn, g, anon := strictServer(t)
	owner, admin, other, reader := anon.login(t, "maya"), anon.login(t, "alex"), anon.login(t, "noah"), anon.login(t, "sam")
	anon.call(t, "GET", historyURL, nil, 401)
	for _, c := range []client{reader, other} {
		c.call(t, "GET", historyURL, nil, 403)
		mustContain(t, c.call(t, "GET", "/api/me", nil, 200), `"git_imports":false`, true)
	}
	for _, c := range []client{owner, admin} {
		mustContain(t, c.call(t, "GET", "/api/me", nil, 200), `"git_imports":true`, true)
		mustContain(t, c.call(t, "GET", historyURL, nil, 200), `"items":[]`, true)
	}
	token := issueMCPToken(t, owner, "read")
	req := httptest.NewRequest("GET", historyURL, nil)
	req.Header.Set("Authorization", "Bearer "+token.Token)
	w := httptest.NewRecorder()
	anon.h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("token access", w.Code)
	}
	admin.call(t, "GET", historyURL+"?before=bad", nil, 400)

	files := []string{"articles/go/pools.md", "articles/db/pools.md", "articles/diagrams.md", "articles/invalid-attachment.md"}
	for i, path := range files {
		g.merge.Files = append(g.merge.Files, gitpublish.File{Path: path})
		body := []string{"Go", "DB", "![private example](./internal-diagram.png)", "![upload](/media/" + strings.Repeat("a", 64) + ")"}[i]
		g.files[g.merge.SHA+path] = "---\ntitle: Secret title\n---\n" + body
	}
	// The provider disconnects in the middle of the first file.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.beforeRead = cancel
	w = httptest.NewRecorder()
	anon.h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "POST", hookURL, nil))
	if ctx.Err() == nil || w.Code != 200 {
		t.Fatal(ctx.Err(), w.Code, w.Body.String())
	}
	g.beforeRead = nil
	// A delayed failure must never replace a receipt from a parallel delivery.
	if err := s.recordFailures(t.Context(), conn, 2, 12, g.merge.SHA, []importResult{{Path: files[0], Status: "late failure"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []client{owner, admin} {
		history := c.call(t, "GET", historyURL, nil, 200)
		for _, want := range []string{`"request_number":12`, g.merge.SHA, `"slug":"pools"`, `"version":1`, "address already taken", "image.source", "Upload attachments", `"connection":"blog"`} {
			mustContain(t, history, want, true)
		}
		for _, secret := range []string{"private example", "internal-diagram", "Secret title", "late failure", "author_id"} {
			mustContain(t, history, secret, false)
		}
		if strings.Count(history, `"path":`) != 4 || strings.Count(history, `"hint":`) != 3 {
			t.Fatal(history)
		}
	}
	reader.call(t, "GET", "/api/articles/diagrams", nil, 404)
	reader.call(t, "GET", "/api/articles/invalid-attachment", nil, 404)
	// Fix local mistakes in a new merge. A missing upload still fails on the site.
	g.merge.SHA = strings.Repeat("b", 40)
	g.merge.Files[1].Path = "articles/db/db-pools.md"
	for i, file := range g.merge.Files {
		g.files[g.merge.SHA+file.Path] = strings.ReplaceAll(g.files[strings.Repeat("a", 40)+files[i]], "![private example](./internal-diagram.png)", "Diagram")
	}
	result := anon.call(t, "POST", hookURL, nil, 200)
	if strings.Count(result, `"version":1`) != 3 || !strings.Contains(result, "Upload attachments") {
		t.Fatal(result)
	}
	conn.Author = 3
	owner.call(t, "GET", historyURL, nil, 403)
	mustContain(t, other.call(t, "GET", historyURL, nil, 200), `"items":[]`, true)
	conn.Author = 2
	conn.Directory = "articles/db"
	scoped := owner.call(t, "GET", historyURL, nil, 200)
	mustContain(t, scoped, "articles/go/", false)
	mustContain(t, scoped, "articles/db/", true)
	conn.Disabled = true
	owner.call(t, "GET", historyURL, nil, 403)
}

func TestGitValidationHistory(t *testing.T) {
	s, conn, g, anon := strictServer(t)
	ctx := t.Context()
	owner, admin, reader := anon.login(t, "maya"), anon.login(t, "alex"), anon.login(t, "sam")
	const path = "articles/number.md"
	const url = "/api/articles/number"
	const retry = "/api/admin/git/blog/retry/12"
	g.merge.Files = []gitpublish.File{{Path: path}}
	conn.Validation = ""
	g.files[g.merge.SHA+path] = "---\ntitle: 42\n---\nOld body"
	mustContain(t, anon.call(t, "POST", hookURL, nil, 200), `"version":1`, true)
	conn.Validation = "v1"
	mustContain(t, reader.call(t, "GET", url+"/export", nil, 200), "Old body", true)
	g.merge.SHA = strings.Repeat("b", 40)
	g.files[g.merge.SHA+path] = "---\ntitle: 42\n---\nNew body"
	mustContain(t, anon.call(t, "POST", hookURL, nil, 200), "metadata.type", true)
	mustContain(t, reader.call(t, "GET", url, nil, 200), "Old body", true)
	saveDoc(t, owner, "", object{"body": "no title", "status": "draft"})
	g.merge.SHA = strings.Repeat("c", 40)
	g.files[g.merge.SHA+path] = "---\ntitle: \"42\"\n---\nNew body"
	if _, err := s.pool.Exec(ctx, "UPDATE users SET role='member' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, anon.call(t, "POST", hookURL, nil, 200), "Access denied", true)
	mustContain(t, admin.call(t, "GET", historyURL, nil, 200), "publishing role", true)
	owner.call(t, "GET", historyURL, nil, 403)
	mustContain(t, reader.call(t, "GET", url+"/export", nil, 200), "Old body", true)
	if _, err := s.pool.Exec(ctx, "UPDATE users SET role='author' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, admin.call(t, "POST", retry, nil, 200), `"version":2`, true)
	mustContain(t, admin.call(t, "POST", retry, nil, 200), "already imported", true)
	history := owner.call(t, "GET", historyURL, nil, 200)
	if strings.Count(history, g.merge.SHA) != 1 || strings.Contains(history, "Access denied") || strings.Count(history, `"version":2`) != 1 {
		t.Fatal(history)
	}
	conn.Validation = ""
	var versions int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM article_revisions r JOIN articles a ON r.article_id=a.id WHERE a.slug='number'`).Scan(&versions); err != nil || versions != 2 {
		t.Fatal(err, versions)
	}
	for i, expected := range []string{"", "v1"} {
		var ref gitRef
		err := s.pool.QueryRow(ctx, `SELECT r.document->'git' FROM article_revisions r JOIN articles a ON r.article_id=a.id WHERE a.slug='number' AND r.version=$1`, i+1).Scan(&ref)
		if err != nil || ref.Validation != expected {
			t.Fatal(err, ref)
		}
		if _, err = s.gitBody(ctx, &ref); err != nil {
			t.Fatal(err)
		}
		ref.Validation = "unknown"
		if _, err = s.gitBody(ctx, &ref); err == nil {
			t.Fatal("unknown rules accepted")
		}
	}
	mustContain(t, reader.call(t, "GET", url+"/export", nil, 200), "New body", true)
	// A numeric unquoted title normalizes to the same hash in legacy mode.
	// Reading this v1 revision must still apply the stored rules.
	g.files[g.merge.SHA+path] = "---\ntitle: 42\n---\nNew body"
	reader.call(t, "GET", url+"/export", nil, 503)
}

func TestGitHistoryPages(t *testing.T) {
	_, _, g, anon := strictServer(t)
	for i := range 52 {
		g.merge.Files = append(g.merge.Files, gitpublish.File{Path: fmt.Sprintf("articles/%d.md", i), Removed: true})
	}
	g.merge.Files = append(g.merge.Files, gitpublish.File{Path: "private/new.md", Previous: "articles/old.md"})
	anon.call(t, "POST", hookURL, nil, 200)
	owner := anon.login(t, "maya")
	var page struct {
		Items  []gitHistoryItem
		Before int64
	}
	for _, size := range []int{50, 3} {
		endpoint := historyURL
		if page.Before != 0 {
			endpoint += fmt.Sprintf("?before=%d", page.Before)
		}
		raw := owner.call(t, "GET", endpoint, nil, 200)
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != size || strings.Contains(raw, "private/") || strings.Count(raw, "manual review") != size {
			t.Fatal(size, err, raw)
		}
	}
	if page.Before != 0 {
		t.Fatal(page.Before)
	}
}
