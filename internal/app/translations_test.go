package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
)

type fakeTranslator struct {
	calls   int
	failure error
}

func (f *fakeTranslator) Translate(ctx context.Context, d document.Document) (document.Document, error) {
	f.calls++
	d.Title = "SyntheticEnglish"
	d.Body = "Translated **text**. <script>alert(1)</script>"
	return d, f.failure
}

type fakeBroker struct {
	id      int64
	offline bool
}

func (b *fakeBroker) Publish(ctx context.Context, id int64) error {
	b.id = id
	if b.offline {
		return errors.New("offline")
	}
	return nil
}
func mustContain(t *testing.T, body, sub string, want bool) {
	t.Helper()
	if strings.Contains(body, sub) != want {
		t.Fatalf("expected contains(%q)=%t, got %s", sub, want, body)
	}
}
func nextJob(t *testing.T, s *server) int64 {
	t.Helper()
	b := &fakeBroker{offline: true}
	if sent, e := s.dispatch(t.Context(), b); sent || e == nil {
		t.Fatal("unconfirmed publish lost", sent, e)
	}
	id := b.id
	b.offline = false
	if sent, e := s.dispatch(t.Context(), b); !sent || e != nil || b.id != id || id <= 0 {
		t.Fatal("missing outbox redelivery", e)
	}
	if sent, e := s.dispatch(t.Context(), b); sent || e != nil {
		t.Fatal("duplicate outbox", e)
	}
	return id
}
func runTwice(t *testing.T, s *server, id int64) {
	t.Helper()
	for range 2 {
		if err := s.processJob(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
}
func saveDoc(t *testing.T, c client, slug string, d object) saved {
	t.Helper()
	method, path := "POST", "/api/articles"
	if slug != "" {
		method, path = "PUT", path+"/"+slug
	}
	var a saved
	if err := json.Unmarshal([]byte(c.call(t, method, path, d, 200)), &a); err != nil || a.ID == 0 {
		t.Fatal(err)
	}
	return a
}
func TestTranslationLifecycle(t *testing.T) {
	ctx := t.Context()
	tr := &fakeTranslator{}
	cfg := Config{Demo: true, Comments: true, Origin: "http://localhost:3000", Translator: tr, Media: t.TempDir()}
	pool := testPool(t)
	s := &server{Config: cfg, pool: pool}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	reader := anon.login(t, "sam")
	other := anon.login(t, "alex")
	d := object{"title": "Записки автора", "body": "Материал", "status": "published"}
	a := saveDoc(t, owner, "", d)
	path := "/api/articles/" + a.Slug
	review := path + "/translation"
	approve := review + "/approve"
	v := object{"version": 1}
	if a.TranslationURL != cfg.Origin+"/translations/"+a.Slug {
		t.Fatal(a)
	}
	mustContain(t, reader.call(t, "GET", path, nil, 200), "Материал", true)
	owner.call(t, "POST", review, v, 200)
	other.call(t, "GET", review, nil, 404)
	other.call(t, "POST", approve, v, 404)
	owner.call(t, "POST", approve, v, 409)
	id := nextJob(t, s)
	// A second click while the worker is in a provider call must not wait on it.
	locked, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer locked.Rollback(ctx)
	if _, e = locked.Exec(ctx, "SELECT id FROM editorial_jobs WHERE id=$1 FOR UPDATE", id); e != nil {
		t.Fatal(e)
	}
	req := httptest.NewRequest("POST", review, strings.NewReader(`{"version":1}`))
	req.Header.Set("X-Community", "1")
	req.AddCookie(owner.cookie)
	short, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	duplicate := httptest.NewRecorder()
	h.ServeHTTP(duplicate, req.WithContext(short))
	if duplicate.Code != 200 {
		t.Fatal("enqueue blocked by running job", duplicate.Code)
	}
	if e = locked.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	runTwice(t, s, id)
	if tr.calls != 1 {
		t.Fatal("duplicate provider call")
	}
	mustContain(t, owner.call(t, "GET", review, nil, 200), "SyntheticEnglish", true)
	mustContain(t, owner.call(t, "GET", "/api/translations", nil, 200), a.Slug, true)
	mustContain(t, other.call(t, "GET", "/api/translations", nil, 200), a.Slug, false)
	reader.call(t, "GET", path+"/export?lang=en", nil, 404)
	search := func(visible bool) {
		t.Helper()
		for _, q := range []string{"SyntheticEnglish", "Translated"} {
			mustContain(t, reader.call(t, "GET", "/api/articles?q="+q, nil, 200), a.Slug, visible)
		}
	}
	search(false)
	mustContain(t, reader.call(t, "GET", path, nil, 200), "SyntheticEnglish", false)
	owner.call(t, "POST", approve, v, 200)
	reader.call(t, "POST", fmt.Sprintf("/api/articles/%d/comments", a.ID), object{"body": "Same thread"}, 200)
	search(true)
	mustContain(t, reader.call(t, "GET", path+"/export?lang=en", nil, 200), "SyntheticEnglish", true)
	mustContain(t, owner.call(t, "GET", "/api/translations", nil, 200), a.Slug, false)
	original := reader.call(t, "GET", path, nil, 200)
	for _, val := range []string{"SyntheticEnglish", "Same thread", `"stale":false`} {
		mustContain(t, original, val, true)
	}
	// Simulate guest rendering against the same data without changing installation mode.
	public := client{s.handle(s.publicView(nil), false), nil}
	r := httptest.NewRequest("GET", "/article/"+a.Slug+"?lang=en", nil)
	r.SetPathValue("slug", a.Slug)
	w := httptest.NewRecorder()
	public.h.ServeHTTP(w, r)
	mustContain(t, w.Body.String(), "SyntheticEnglish", true)
	mustContain(t, w.Body.String(), "<script>alert", false)
	d["version"], d["body"], d["status"] = 1, "Новая редакция", "revision"
	saveDoc(t, owner, a.Slug, d)
	owner.call(t, "POST", approve, v, 409)
	reader.call(t, "GET", path+"?edit=1", nil, 404)
	mustContain(t, owner.call(t, "GET", path+"?edit=1", nil, 200), "Новая редакция", true)
	live := reader.call(t, "GET", path, nil, 200)
	mustContain(t, live, "Новая редакция", false)
	mustContain(t, live, `"stale":false`, true)
	d["version"], d["status"] = 2, "published"
	saveDoc(t, owner, a.Slug, d)
	live = reader.call(t, "GET", path, nil, 200)
	mustContain(t, live, `"stale":true`, true)
	mustContain(t, live, "SyntheticEnglish", true)
	owner.call(t, "POST", approve, v, 409)
	tr.failure = context.DeadlineExceeded
	id = nextJob(t, s)
	for attempt := 1; attempt <= 2; attempt++ {
		if err := s.processJob(ctx, id); err != nil {
			t.Fatal("committed retry should be acknowledged", err)
		}
		var deferred bool
		if err := pool.QueryRow(ctx, `SELECT j.state='queued' AND j.attempts=$2 AND j.next_attempt_at>now()
 AND j.lease_until IS NULL AND o.sent_at IS NULL FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id
 WHERE j.id=$1`, id, attempt).Scan(&deferred); err != nil || !deferred {
			t.Fatal("missing transient retry", err)
		}
		if sent, err := s.dispatch(ctx, &fakeBroker{}); sent || err != nil {
			t.Fatal("dispatched before retry deadline", err)
		}
		if _, err := pool.Exec(ctx, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		if nextJob(t, s) != id {
			t.Fatal("scheduled retry changed job ID")
		}
	}
	runTwice(t, s, id)
	mustContain(t, owner.call(t, "GET", review, nil, 200), "failed", true)
	mustContain(t, reader.call(t, "GET", path, nil, 200), "Новая редакция", true)
	tr.failure = nil
	v["version"] = 3
	owner.call(t, "POST", review, v, 200)
	if retry := nextJob(t, s); retry != id {
		t.Fatal("retry changed job ID")
	}
	runTwice(t, s, id)
	owner.call(t, "POST", approve, v, 200)
	mustContain(t, reader.call(t, "GET", path, nil, 200), `"stale":false`, true)
	d["version"], d["status"] = 3, "draft"
	saveDoc(t, owner, a.Slug, d)
	search(false)
	reader.call(t, "GET", path, nil, 404)
	owner.call(t, "GET", path+"/export?lang=en", nil, 404)
	v["version"] = 4
	owner.call(t, "POST", review, v, 200)
	runTwice(t, s, nextJob(t, s))
	owner.call(t, "POST", approve, v, 200)
	owner.call(t, "PUT", path, object{"status": "draft", "version": 4, "title": "Stale autosave", "body": "Outdated", "require_draft": true}, 409)
	search(true)
	other.call(t, "GET", "/api/jobs/metrics", nil, 200)
	reader.call(t, "GET", "/api/jobs/metrics", nil, 403)
}
