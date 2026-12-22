package app

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

// These fixtures only exist in the test binary. No external API receives text.
type localSpeech struct{}

func (localSpeech) Synthesize(ctx context.Context, text, lang, voice string) ([]byte, error) {
	a := exec.CommandContext(ctx, "espeak-ng", "--stdout", "-v", lang, "--stdin")
	a.Stdin = strings.NewReader(text)
	wav, err := a.Output()
	if err != nil {
		return nil, err
	}
	f := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", "pipe:0", "-b:a", "128k", "-ar", "44100", "-f", "mp3", "pipe:1")
	f.Stdin = bytes.NewReader(wav)
	return f.Output()
}

type localEnglish struct{}

func (localEnglish) Translate(_ context.Context, d document.Document) (document.Document, error) {
	if d.Language == "en" {
		d.Title = strings.Replace(d.Title, "TestEN", "Перевод", 1)
		d.Body = strings.Replace(d.Body, "An example with code", "Пример с кодом", 1)
		d.Language = "ru"
		return d, nil
	}
	d.Language = "en"
	d.Title = strings.Replace(d.Title, "Статья TestRU", "TestEnglish", 1)
	d.Body = strings.Replace(d.Body, "Пример с кодом", "An example with code", 1)
	return d, nil
}

func TestSpeechBrowser(t *testing.T) {
	if os.Getenv("RELAY_SPEECH_PILOT") != "true" || os.Getenv("TEST_NATS_URL") == "" {
		t.Skip("requires local speech tools and an isolated broker")
	}
	pool := testPool(t)
	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	cfg := Config{Demo: true, Comments: true, Social: true, Origin: "http://" + srv.Listener.Addr().String(), Media: t.TempDir(), Speech: localSpeech{}, Translator: localEnglish{}, Voices: map[string]string{"ru": "test-ru", "en": "test-en"}, NATS: os.Getenv("TEST_NATS_URL")}
	cfg.QueueDriver = "nats"
	h, err := New(t.Context(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = h
	srv.Start()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); RunJobs(ctx, cfg, pool) }()
	defer func() { stop(); <-done }()
	cmd := exec.CommandContext(t.Context(), "npm", "--prefix", "../../web", "test", "--", "translation.spec.ts")
	cmd.Env = append(os.Environ(), "TEST_ORIGIN="+srv.URL, "RELAY_LOCAL_PILOT=true")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
