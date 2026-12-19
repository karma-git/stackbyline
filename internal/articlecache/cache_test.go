package articlecache

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
)

var original = Source{"github.com/org/blog", "articles/a.md", strings.Repeat("a", 40), "ru"}

func openCache(t *testing.T, cfg Config) *Cache {
	t.Helper()
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestProviders(t *testing.T) {
	for _, provider := range []string{"memory", "redis"} {
		t.Run(provider, func(t *testing.T) {
			cfg := Config{Provider: provider, Namespace: fmt.Sprintf("test-%d", time.Now().UnixNano()), RedisURL: os.Getenv("TEST_REDIS_URL"), TTL: time.Minute}
			if provider == "redis" && cfg.RedisURL == "" {
				t.Skip("set TEST_REDIS_URL for Redis integration")
			}
			c := openCache(t, cfg)
			ctx := t.Context()
			calls := 0
			load := func(_ context.Context, s Source) (string, error) {
				calls++
				return "# Title\n\n<script>bad()</script>", nil
			}
			first, err := c.HTML(ctx, original, load)
			if err != nil || !strings.Contains(first, "<h1") || strings.Contains(first, "<script") {
				t.Fatalf("render: %q %v", first, err)
			}
			if provider == "redis" {
				c = openCache(t, cfg)
			}
			second, err := c.HTML(ctx, original, load)
			if err != nil || second != first || calls != 1 {
				t.Fatalf("cache hit: %q %v calls=%d", second, err, calls)
			}
			for i := range 4 {
				s := original
				p := []*string{&s.Commit, &s.Repository, &s.Language, &s.Path}[i]
				*p = "2" + (*p)[1:]
				if _, err := c.HTML(ctx, s, load); err != nil || calls != i+2 {
					t.Fatalf("miss %d: calls=%d %v", i, calls, err)
				}
			}
			if provider == "redis" {
				cfg.Namespace += "-other"
				cfg.TTL = 100 * time.Millisecond
				other := openCache(t, cfg)
				if _, err := other.HTML(ctx, original, load); err != nil || calls != 6 {
					t.Fatal("namespace collision", err)
				}
				time.Sleep(200 * time.Millisecond)
				if _, err := other.HTML(ctx, original, load); err != nil || calls != 7 {
					t.Fatal("TTL", err)
				}
				other.Close()
				if _, err := other.HTML(ctx, original, load); err != nil || calls != 8 {
					t.Fatal("cache outage", err)
				}
			}
		})
	}
}

func TestFailures(t *testing.T) {
	c := openCache(t, Config{Namespace: "blog"})
	unavailable := errors.New("source unavailable")
	for _, test := range []struct {
		body string
		err  error
	}{
		{"", unavailable}, {strings.Repeat("x", document.MaxBody+1), nil},
	} {
		_, err := c.HTML(t.Context(), original, func(context.Context, Source) (string, error) { return test.body, test.err })
		if err == nil {
			t.Fatal("expected failure")
		}
	}
	load := func(context.Context, Source) (string, error) { return "recovered", nil }
	if html, err := c.HTML(t.Context(), original, load); err != nil || !strings.Contains(html, "recovered") {
		t.Fatal("did not recover", err)
	}
}

func TestMemoryBudgetAndExpiry(t *testing.T) {
	ctx := t.Context()
	m := newMemory(4)
	now := time.Now()
	m.now = func() time.Time { return now }
	for _, key := range []string{"a", "b"} {
		m.put(ctx, key, key, time.Minute)
	}
	m.get(ctx, "a")
	m.put(ctx, "c", "c", time.Minute)
	if _, ok := m.get(ctx, "b"); ok {
		t.Fatal("LRU")
	}
	m.put(ctx, "d", "large", time.Minute)
	if v, ok := m.get(ctx, "a"); !ok || v != "a" {
		t.Fatal("unexpected eviction")
	}
	now = now.Add(time.Minute)
	if _, ok := m.get(ctx, "a"); ok {
		t.Fatal("expired")
	}
}

func TestConcurrentMemory(t *testing.T) {
	c := openCache(t, Config{Namespace: "blog"})
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			_, err := c.HTML(t.Context(), original, func(context.Context, Source) (string, error) { return "content", nil })
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestMutableRefRejected(t *testing.T) {
	c := openCache(t, Config{Namespace: "blog"})
	s := original
	s.Commit = "main"
	_, err := c.HTML(t.Context(), s, func(context.Context, Source) (string, error) { t.Fatal("read mutable ref"); return "", nil })
	if err == nil {
		t.Fatal("accepted branch name")
	}
}
