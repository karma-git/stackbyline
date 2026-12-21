package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/karma-git/stackbyline/internal/gitpublish"
)

type offlineGit struct {
	fakeGit
	reads atomic.Int32
}

func (g *offlineGit) Read(context.Context, string, string) ([]byte, error) {
	g.reads.Add(1)
	return nil, errors.New("offline")
}

func TestPublicGitAfterRestart(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	source := gitpublish.Config{ID: "blog", Project: 42, Provider: "github", Directory: "articles"}
	if err := pool.QueryRow(ctx, "INSERT INTO users(name,role) VALUES('Writer','author') RETURNING id").Scan(&source.Author); err != nil {
		t.Fatal(err)
	}
	start := func(provider gitpublish.Provider) client {
		t.Helper()
		cfg := Config{Reader: true, Public: true, DefaultRole: "member", Origin: "https://example.test", Media: t.TempDir()}
		if provider != nil {
			cfg.git = &gitPublishing{connections: map[string]*gitConnection{"blog": {source, provider}}}
		}
		h, err := New(ctx, cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		return client{h, nil}
	}
	sha := strings.Repeat("a", 40)
	const path = "articles/doc.md"
	publisher := start(&fakeGit{
		merge: gitpublish.Merge{SHA: sha, Files: []gitpublish.File{{Path: path}}},
		files: map[string]string{sha + path: "---\ntitle: Offline article\n---\n**pooltuning**\n\n<script>alert(42)</script>"},
	})
	mustContain(t, publisher.call(t, "POST", "/hooks/git/blog", nil, 200), "published", true)

	// No request, including the first after restart, should read the provider.
	offline := &offlineGit{}
	guest := start(offline)
	var readers sync.WaitGroup
	for range 8 {
		readers.Go(func() {
			w := guest.send("GET", "/article/doc", nil)
			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, "<strong>pooltuning</strong>") || strings.Contains(body, "alert(42)") {
				t.Errorf("expected sanitized Git article, got HTTP %d: %s", w.Code, body)
			}
		})
	}
	readers.Wait()
	for _, url := range []string{"/", "/?q=pooltuning", "/feed.xml", "/api/reader", "/api/reader/doc"} {
		mustContain(t, guest.call(t, "GET", url, nil, 200), "Offline article", true)
	}
	detail := guest.call(t, "GET", "/api/reader/doc", nil, 200)
	mustContain(t, detail, "pooltuning", true)
	mustContain(t, detail, sha, false)
	mustContain(t, detail, "alert(42)", false)
	if n := offline.reads.Load(); n != 0 {
		t.Fatalf("public pages made %d Git reads", n)
	}
	unconfigured := start(nil)
	unconfigured.call(t, "GET", "/article/doc", nil, 404)
	unconfigured.call(t, "GET", "/api/reader/doc", nil, 404)
	for _, url := range []string{"/", "/?q=pooltuning", "/feed.xml", "/api/reader"} {
		mustContain(t, unconfigured.call(t, "GET", url, nil, 200), "Offline article", false)
	}
	mustContain(t, start(offline).call(t, "GET", "/article/doc", nil, 200), "Offline article", true)
}
