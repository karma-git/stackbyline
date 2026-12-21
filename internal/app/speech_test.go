package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type fakeSpeech struct {
	calls             int
	text, lang, voice string
	fail              bool
}

func (f *fakeSpeech) Synthesize(ctx context.Context, text, lang, voice string) ([]byte, error) {
	f.calls++
	f.text, f.lang, f.voice = text, lang, voice
	if f.fail {
		return nil, errors.New("private provider details")
	}
	return []byte("synthetic bytes " + lang), nil
}
func TestSpeechLifecycle(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	synth := &fakeSpeech{}
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Speech: synth, Voices: map[string]string{"ru": "voice1", "en": "voice2"}}
	s := &server{Config: cfg, pool: pool}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	reader := anon.login(t, "sam")
	other := anon.login(t, "alex")
	d := object{"title": "Первая статья", "body": "Тест [ссылки](https://example.test)\n\n```go\nsecretCode\n```", "status": "draft"}
	a := saveDoc(t, owner, "", d)
	path := "/api/articles/" + a.Slug
	endpoint := path + "/speech"
	ru := object{"version": 2, "lang": "ru"}
	en := object{"version": 2, "lang": "en"}
	owner.call(t, "POST", endpoint, ru, 404)
	d["version"], d["status"] = 1, "published"
	saveDoc(t, owner, a.Slug, d)
	reader.call(t, "POST", endpoint, ru, 403)
	other.call(t, "POST", endpoint, ru, 404)
	owner.call(t, "POST", endpoint, en, 422)
	owner.call(t, "POST", endpoint, ru, 200)
	owner.call(t, "POST", endpoint, ru, 200)
	jobID := nextJob(t, s)
	off := cfg
	off.Speech = nil
	disabled, err := New(ctx, off, pool)
	if err != nil {
		t.Fatal(err)
	}
	paused := client{disabled, owner.cookie}
	paused.call(t, "GET", endpoint, nil, 404)
	paused.call(t, "POST", endpoint, ru, 404)
	worker := &server{Config: off, pool: pool}
	if worker.processJob(ctx, jobID) != nil || synth.calls != 0 {
		t.Fatal("disabled worker synthesized")
	}
	if id := nextJob(t, s); id != jobID {
		t.Fatal("paused job was lost")
	}
	runTwice(t, s, jobID)
	if synth.calls != 1 || synth.lang != "ru" || synth.voice != "voice1" || strings.Contains(synth.text, "https") || strings.Contains(synth.text, "secretCode") {
		t.Fatal("incorrect speech input")
	}
	get := func(n int) []track {
		t.Helper()
		var tracks []track
		raw := reader.call(t, "GET", endpoint, nil, 200)
		if json.Unmarshal([]byte(raw), &tracks) != nil || len(tracks) != n {
			t.Fatal(raw)
		}
		return tracks
	}
	url := get(1)[0].URL
	anon.call(t, "GET", url, nil, 401)
	paused.call(t, "GET", url, nil, 404)
	if got := reader.call(t, "GET", url, nil, 200); got != "synthetic bytes ru" {
		t.Fatal(got)
	}
	s.Voices["ru"] = "different"
	reader.call(t, "GET", url, nil, 404)
	s.Voices["ru"] = "voice1"
	// Enable translation later on the same installation.
	cfg.Translator = &fakeTranslator{}
	s.Translator = cfg.Translator
	h, err = New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	translationOff := reader
	owner.h, reader.h = h, h
	v := object{"version": 2}
	owner.call(t, "POST", path+"/translation", v, 200)
	runTwice(t, s, nextJob(t, s))
	owner.call(t, "POST", endpoint, en, 422)
	owner.call(t, "POST", path+"/translation/approve", v, 200)
	synth.fail = true
	owner.call(t, "POST", endpoint, en, 200)
	runTwice(t, s, nextJob(t, s))
	status := owner.call(t, "GET", endpoint, nil, 200)
	mustContain(t, status, "failed", true)
	mustContain(t, status, "private provider details", false)
	get(1)
	reader.call(t, "GET", path, nil, 200)
	synth.fail = false
	owner.call(t, "POST", endpoint, en, 200)
	runTwice(t, s, nextJob(t, s))
	tracks := get(2)
	translationOff.call(t, "GET", tracks[1].URL, nil, 404)
	mustContain(t, translationOff.call(t, "GET", endpoint, nil, 200), tracks[1].URL, false)
	if tracks[0].URL != url || synth.calls != 3 || synth.lang != "en" || synth.voice != "voice2" || !strings.Contains(synth.text, "SyntheticEnglish") {
		t.Fatal("wrong language or duplicate track")
	}
	if files, err := os.ReadDir(cfg.Media); err != nil || len(files) != 2 {
		t.Fatal("duplicate media", files, err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/article/"+a.Slug, nil)
	req.SetPathValue("slug", a.Slug)
	s.handle(s.publicView(nil), false).ServeHTTP(w, req)
	if strings.Count(w.Body.String(), "<audio ") != 1 || !strings.Contains(w.Body.String(), tracks[1].URL) {
		t.Fatal("missing guest player", w.Body)
	}
	d["version"], d["body"] = 2, "Текст второй версии"
	saveDoc(t, owner, a.Slug, d)
	for _, item := range tracks {
		reader.call(t, "GET", item.URL, nil, 404)
	}
	get(0)
	runTwice(t, s, nextJob(t, s))
	owner.call(t, "POST", endpoint, ru, 409)
	ru["version"] = 3
	owner.call(t, "POST", endpoint, ru, 200)
	runTwice(t, s, nextJob(t, s))
	latest := get(1)[0].URL
	d["version"], d["status"] = 3, "draft"
	saveDoc(t, owner, a.Slug, d)
	owner.call(t, "GET", latest, nil, 404)
	reader.call(t, "GET", latest, nil, 404)
}
