package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Opt-in benchmark. Uses its own temporary schema, 100 clients and a local HTTP server.
func TestReadLoad(t *testing.T) {
	raw := os.Getenv("LOAD_DURATION")
	if raw == "" {
		t.Skip("set LOAD_DURATION to opt in")
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration < time.Second {
		t.Fatal("invalid LOAD_DURATION")
	}
	pool := testPool(t)
	ctx := context.Background()
	h, err := New(ctx, Config{Demo: true, Media: t.TempDir()}, pool)
	if err != nil {
		t.Fatal(err)
	}
	// Start with the demo rows and bring the totals to 1,000 people and 10,000 articles.
	_, err = pool.Exec(ctx, `INSERT INTO users(name,role) SELECT 'Engineer '||i,'author' FROM generate_series(7,1000) i;
 INSERT INTO articles(slug,author_id,title,description,tags,body_md,body_html,status,published_at)
 SELECT 'load-'||i,1+i%1000,'Service '||i,'Capacity planning',ARRAY['go','platform'],
 repeat('Scale testing with a queue. ',80),repeat('<p>Scale testing with a queue.</p>',80),
 'published',now()-i*interval '1 minute' FROM generate_series(7,10000) i;
 ANALYZE articles; ANALYZE users;`)
	if err != nil {
		t.Fatal(err)
	}
	var size int64
	if err = pool.QueryRow(ctx, "SELECT pg_total_relation_size('articles')").Scan(&size); err != nil {
		t.Fatal(err)
	}
	t.Logf("article relation including indexes: %d bytes", size)
	srv := httptest.NewServer(h)
	defer srv.Close()
	transport := &http.Transport{MaxIdleConnsPerHost: 100}
	defer transport.CloseIdleConnections()
	c := http.Client{Transport: transport, Timeout: 10 * time.Second}
	var wg sync.WaitGroup
	var failures, requests atomic.Int64
	var mu sync.Mutex
	var samples [2][]int
	var cookies [100]*http.Cookie
	for i := range cookies {
		cookies[i] = client{h, nil}.login(t, "alex").cookie
	}
	deadline := time.Now().Add(duration)
	for i, cookie := range cookies {
		wg.Go(func() {
			var local [2][]int
			for n := 0; time.Now().Before(deadline); n++ {
				kind := 0
				path := "/api/articles"
				if n%4 != 0 {
					kind = 1
					path += fmt.Sprintf("/load-%d", 7+(i*101+n)%9994)
				}
				req, _ := http.NewRequest("GET", srv.URL+path, nil)
				req.AddCookie(cookie)
				start := time.Now()
				res, err := c.Do(req)
				if err == nil {
					_, err = io.Copy(io.Discard, res.Body)
					res.Body.Close()
				}
				if err != nil || res.StatusCode != 200 {
					failures.Add(1)
				}
				local[kind] = append(local[kind], int(time.Since(start).Microseconds()))
			}
			mu.Lock()
			defer mu.Unlock()
			for k, v := range local {
				requests.Add(int64(len(v)))
				samples[k] = append(samples[k], v...)
			}
		})
	}
	wg.Wait()
	for i, values := range samples {
		if len(values) == 0 {
			t.Fatal("no samples")
		}
		sort.Ints(values)
		t.Logf("%s n=%d p95=%.2f ms", []string{"feed", "article"}[i], len(values), float64(values[len(values)*95/100])/1000)
	}
	t.Logf("HTTP errors or timeouts: %d/%d", failures.Load(), requests.Load())
	if failures.Load()*100 >= requests.Load() {
		t.Fatal("error rate >= 1%")
	}
}
