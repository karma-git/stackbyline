package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/karma-git/engineering-community/internal/document"
)

// Exercise the actual stateless transport, including the authentication middleware.
type mcpTestClient struct {
	h     http.Handler
	Token string
	ID    int64
}

func issueMCPToken(t *testing.T, c client, scope string) mcpTestClient {
	t.Helper()
	m := mcpTestClient{h: c.h}
	if err := json.Unmarshal([]byte(c.call(t, "POST", "/api/tokens", object{"scope": scope}, 200)), &m); err != nil || m.Token == "" {
		t.Fatal("could not issue", scope, err)
	}
	return m
}

func (m mcpTestClient) request(t *testing.T, method string, params object, origin string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://localhost:3000/mcp", bytes.NewReader(body))
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Content-Type", "application/json")
	if m.Token != "" {
		r.Header.Set("Authorization", "Bearer "+m.Token)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	m.h.ServeHTTP(w, r)
	return w
}

func (m mcpTestClient) call(t *testing.T, name string, args object, wantError int, out any) {
	t.Helper()
	w := m.request(t, "tools/call", object{"name": name, "arguments": args}, "")
	var rpc struct {
		Result struct {
			IsError           bool
			Content           []struct{ Text string }
			StructuredContent json.RawMessage
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rpc) != nil || rpc.Result.IsError != (wantError != 0) {
		t.Fatalf("%s expected tool error %d, got HTTP %d: %s", name, wantError, w.Code, w.Body)
	}
	if wantError != 0 {
		if len(rpc.Result.Content) == 0 || !strings.Contains(rpc.Result.Content[0].Text, strconv.Itoa(wantError)) {
			t.Fatalf("%s expected tool error %d, got %s", name, wantError, w.Body)
		}
		return
	}
	if err := json.Unmarshal(rpc.Result.StructuredContent, out); err != nil {
		t.Fatalf("%s: %v: %s", name, err, w.Body)
	}
}

func TestMCPAccess(t *testing.T) {
	pool := testPool(t)
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir()}
	disabled, err := New(t.Context(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MCP = true
	h, err := New(t.Context(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	anon.login(t, "sam").call(t, "POST", "/api/tokens", object{"scope": "draft"}, 403)
	writer := issueMCPToken(t, owner, "draft")
	off := writer
	off.h = disabled
	if code := off.request(t, "tools/list", object{}, "").Code; code != 404 && code != 405 {
		t.Fatalf("disabled MCP returned %d", code)
	}
	if code := owner.send("POST", "/mcp", object{}).Code; code != 401 {
		t.Fatalf("session alone returned %d", code)
	}
	if code := writer.request(t, "tools/list", object{}, "https://other.invalid").Code; code != 403 {
		t.Fatalf("untrusted origin returned %d", code)
	}
	w := writer.request(t, "tools/list", object{}, cfg.Origin)
	var catalog struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil {
		t.Fatal(w.Code, err)
	}
	var names []string
	for _, tool := range catalog.Result.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"create_draft", "get_article", "search_articles", "update_draft"}) {
		t.Fatalf("unexpected tools: %v", names)
	}
	owner.call(t, "DELETE", fmt.Sprintf("/api/tokens/%d", writer.ID), nil, 200)
	if code := writer.request(t, "tools/list", object{}, "").Code; code != 401 {
		t.Fatalf("revoked token returned %d", code)
	}
}

func TestMCPArticleContract(t *testing.T) {
	cfg := Config{Demo: true, MCP: true, Origin: "http://localhost:3000", Media: t.TempDir()}
	h, err := New(t.Context(), cfg, testPool(t))
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	owner, other := anon.login(t, "maya"), anon.login(t, "alex")
	writer := issueMCPToken(t, owner, "draft")
	reader := issueMCPToken(t, owner, "read")
	admin := issueMCPToken(t, other, "publish")

	input := object{
		"title": "  SyntheticDraft  ", "description": "  Example  ",
		"tags": []string{"Go", "go", "TEST"}, "body": "## Пример\n\n`go test`\n",
		"idempotency_key": "synthetic-key-1",
	}
	reader.call(t, "create_draft", input, 403, nil)
	type receipt struct {
		Slug, Status string
		Version      int
		EditorURL    string `json:"editor_url"`
	}
	var created, retry receipt
	writer.call(t, "create_draft", input, 0, &created)
	writer.call(t, "create_draft", input, 0, &retry)
	if created != retry || created.Slug == "" || created.Status != "draft" || created.Version != 1 || created.EditorURL != cfg.Origin+"/edit/"+created.Slug {
		t.Fatalf("unexpected create results: %+v %+v", created, retry)
	}
	different := maps.Clone(input)
	different["body"] = "Different body"
	writer.call(t, "create_draft", different, 409, nil)

	slug := object{"slug": created.Slug}
	path := "/api/articles/" + created.Slug
	var article submission
	reader.call(t, "get_article", slug, 0, &article)
	exported := owner.send("GET", path+"/export", nil)
	doc, err := document.Parse(exported.Body.String())
	if err != nil || exported.Code != 200 || !reflect.DeepEqual(article.Document, doc) ||
		strconv.Itoa(article.Version) != exported.Header().Get("X-Article-Version") || article.Status != "draft" {
		t.Fatalf("MCP/CLI export mismatch: %+v vs %+v (%v)", article, doc, err)
	}
	if doc.Title != "SyntheticDraft" || doc.Description != "Example" || !slices.Equal(doc.Tags, []string{"go", "test"}) || doc.Body != input["body"] {
		t.Fatalf("unexpected normalization: %+v", doc)
	}
	// Retrying the same logical request through REST must also return the original draft.
	post := func(status, key string) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(submission{Document: doc, Status: status})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/articles", bytes.NewReader(data))
		r.Header.Set("X-Community", "1")
		r.Header.Set("Authorization", "Bearer "+writer.Token)
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := post("draft", input["idempotency_key"].(string))
	var same saved
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &same) != nil || same.Slug != created.Slug || same.Version != created.Version {
		t.Fatalf("REST retry returned %d %s", w.Code, w.Body)
	}
	if w := post("published", ""); w.Code != 403 {
		t.Fatalf("REST publish with draft token returned %d %s", w.Code, w.Body)
	}
	other.call(t, "GET", path+"/export", nil, 404)
	admin.call(t, "get_article", slug, 404, nil)

	type summary struct {
		Slug, Title, Description, Status string
		Version                          int
		Tags                             []string
	}
	var search struct{ Articles []summary }
	query := object{"q": "SyntheticDraft", "tag": "go", "view": "drafts", "offset": 0}
	reader.call(t, "search_articles", query, 0, &search)
	var feed []summary
	raw := owner.call(t, "GET", "/api/articles?q=SyntheticDraft&tag=go&view=drafts", nil, 200)
	if err := json.Unmarshal([]byte(raw), &feed); err != nil || len(feed) != 1 || !reflect.DeepEqual(feed, search.Articles) {
		t.Fatalf("MCP/REST search mismatch: %+v vs %+v (%v)", search, feed, err)
	}
	for _, view := range []string{"drafts", "popular"} {
		query["view"] = view
		admin.call(t, "search_articles", query, 0, &search)
		if len(search.Articles) != 0 {
			t.Fatal("private draft in search", view)
		}
	}

	update := maps.Clone(input)
	delete(update, "idempotency_key")
	update["slug"], update["version"], update["body"] = created.Slug, 1, "New text"
	reader.call(t, "update_draft", update, 403, nil)
	admin.call(t, "update_draft", update, 409, nil)
	rest := maps.Clone(update)
	delete(rest, "slug")
	rest["status"] = "draft"
	update["tags"], rest["tags"] = []string{"bad tag"}, []string{"bad tag"}
	writer.call(t, "update_draft", update, 422, nil)
	owner.call(t, "PUT", path, rest, 422)
	update["tags"], rest["tags"] = []string{"Go"}, []string{"Go"}
	var changed receipt
	writer.call(t, "update_draft", update, 0, &changed)
	if changed.Version != 2 || changed.Status != "draft" || changed.EditorURL != created.EditorURL || changed.Slug != created.Slug {
		t.Fatalf("unexpected update: %+v", changed)
	}
	update["body"] = "Must not overwrite"
	writer.call(t, "update_draft", update, 409, nil)
	owner.call(t, "PUT", path, rest, 409)
	reader.call(t, "get_article", slug, 0, &article)
	if article.Version != 2 || article.Body != "New text" {
		t.Fatalf("conflicting write persisted: %+v", article)
	}

	rest["version"], rest["status"] = 2, "published"
	owner.call(t, "PUT", path, rest, 200)
	update["version"] = 3
	writer.call(t, "update_draft", update, 409, nil)
	admin.call(t, "search_articles", query, 0, &search)
	if len(search.Articles) != 1 || search.Articles[0].Slug != created.Slug {
		t.Fatalf("published article not found: %+v", search)
	}
	admin.call(t, "get_article", slug, 0, &article)
	if article.Status != "published" || article.Version != 3 || article.Body != "New text" {
		t.Fatalf("unexpected publication: %+v", article)
	}
}
