package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReaderPublic(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	h, err := New(ctx, Config{Reader: true, Public: true, Media: t.TempDir(), Brand: BrandConfig{Name: "Engineering"}}, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h: h}
	if _, err := pool.Exec(ctx, `
 INSERT INTO users (name,role,bio) VALUES('Author','author','private biography');
 INSERT INTO articles (author_id,slug,title,description,tags,body_md,body_html,status,published_at)
 SELECT 1,'post-'||i,'Post '||i,'A summary','{testing}','private source','<p>Text</p>',
 CASE WHEN i=22 THEN 'draft' WHEN i=23 THEN 'archived' ELSE 'published' END, now()
 FROM generate_series(1,23) i`); err != nil {
		t.Fatal(err)
	}
	type page struct {
		Version int
		Title   string
		Items   []readerArticle
		Next    int
	}
	read := func(path string) page {
		t.Helper()
		var p page
		raw := guest.call(t, "GET", path, nil, 200)
		if strings.Contains(raw, "private") || strings.Contains(raw, "html") || json.Unmarshal([]byte(raw), &p) != nil {
			t.Fatal(raw)
		}
		return p
	}
	first := read("/api/reader")
	if first.Version != 1 || first.Title != "Engineering" || first.Next != 20 || len(first.Items) != 20 || first.Items[0].ID != "post-21" {
		t.Fatal(first)
	}
	last := read("/api/reader?offset=20")
	if last.Next != 0 || len(last.Items) != 1 || last.Items[0].ID != "post-1" {
		t.Fatal(last)
	}
	if len(read("/api/reader?offset=40").Items) != 0 {
		t.Fatal("expected empty page")
	}
	for _, slug := range []string{"post-22", "post-23", "missing"} {
		guest.call(t, "GET", "/api/reader/"+slug, nil, 404)
	}
	for _, path := range []string{"?offset=-1", "?offset=s", "?offset=100001", "/post-1?offset=20"} {
		guest.call(t, "GET", "/api/reader"+path, nil, 400)
	}
	detail := guest.call(t, "GET", "/api/reader/post-1", nil, 200)
	var item readerArticle
	if strings.Contains(detail, "private") || json.Unmarshal([]byte(detail), &item) != nil || item.HTML != "<p>Text</p>" || item.Audio != nil || item.Revision != "1" {
		t.Fatal(detail)
	}
	guest.call(t, "GET", "/api/articles", nil, 401)
}

func TestReaderAccessAndAudio(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	synth := &fakeSpeech{}
	cfg := Config{Reader: true, Demo: true, Media: t.TempDir(), Speech: synth, Voices: map[string]string{"ru": "voice1"}}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h: h}
	author := guest.login(t, "maya")
	member := guest.login(t, "sam")
	d := object{"title": "Статья", "body": "Материал о работе с базой", "status": "published"}
	a := saveDoc(t, author, "", d)
	detail := "/api/reader/" + a.Slug
	guest.call(t, "GET", "/api/reader", nil, 401)
	guest.call(t, "GET", detail, nil, 401)
	member.call(t, "GET", detail, nil, 200)
	author.call(t, "POST", "/api/articles/"+a.Slug+"/speech", object{"lang": "ru", "version": 1}, 200)
	mustContain(t, member.call(t, "GET", detail, nil, 200), "audio", false)
	s := &server{Config: cfg, pool: pool}
	runTwice(t, s, nextJob(t, s))
	type issued struct {
		Token string
		ID    int64
	}
	issue := func(c client, scope string) issued {
		t.Helper()
		var token issued
		if err := json.Unmarshal([]byte(c.call(t, "POST", "/api/tokens", object{"scope": scope}, 200)), &token); err != nil {
			t.Fatal(err)
		}
		return token
	}
	call := func(token issued, path string, expected int) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+token.Token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != expected {
			t.Fatalf("%s got %d: %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	read := issue(member, "read")
	var item readerArticle
	if err := json.Unmarshal([]byte(call(read, detail, 200)), &item); err != nil || item.Audio == nil || item.Audio.Language != "ru" {
		t.Fatal(err, item)
	}
	url := item.Audio.URL
	mustContain(t, call(read, "/api/reader", 200), url, true)
	if call(read, url, 200) != "synthetic bytes ru" {
		t.Fatal("wrong audio")
	}
	guest.call(t, "GET", url, nil, 401)
	call(read, "/api/tokens", 403)
	publish := issue(author, "publish")
	call(publish, detail, 403)
	call(publish, url, 403)
	withReader := h
	withoutReader := cfg
	withoutReader.Reader = false
	h, err = New(ctx, withoutReader, pool)
	if err != nil {
		t.Fatal(err)
	}
	call(read, detail, 404)
	call(read, url, 404)
	call(read, "/api/articles/"+a.Slug, 200)
	web := client{h, member.cookie}
	web.call(t, "GET", url, nil, 200)
	h = withReader
	call(read, url, 200)
	cfg.Voices["ru"] = "changed"
	mustContain(t, call(read, detail, 200), "audio", false)
	call(read, url, 404)
	cfg.Voices["ru"] = "voice1"
	d["version"], d["body"] = 1, "Новая редакция"
	saveDoc(t, author, a.Slug, d)
	mustContain(t, call(read, detail, 200), "audio", false)
	call(read, url, 404)
	member.call(t, "DELETE", fmt.Sprintf("/api/tokens/%d", read.ID), nil, 200)
	call(read, "/api/reader", 403)
	call(read, detail, 403)
	call(read, url, 403)
	if synth.calls != 1 {
		t.Fatal("reader requested synthesis")
	}
}
