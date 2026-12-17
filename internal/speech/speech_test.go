package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/karma-git/engineering-community/internal/document"
)

func TestText(t *testing.T) {
	d := document.Document{
		Metadata: document.Metadata{Title: "**Заголовок**"},
		Body: "## Раздел\n\nПрочитайте [этот **пример**](https://hidden.test/url) и &amp; другие.\nВторая строка.\n\n" +
			"~~~go\nsecret()\n~~~\n\n    indented\n\n<!-- invisible -->\n\n" +
			"Далее &lt;break time=&quot;2s&quot;/&gt; <https://hidden.test> https://hidden.test/путь www.example.com и `https://hidden.test` [документация][r].\n\n" +
			"[r]: https://hidden.test\n\n- **Item** one\n- Item two\n",
	}
	want := "Заголовок\n\nРаздел\n\nПрочитайте этот пример и & другие. Вторая строка.\n\nДалее и документация.\n\nItem one\n\nItem two"
	if got := Text(d); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// Preserve the production URL and redirect policy. Route only to this test's
// loopback server, including on an unexpected second request.
func local(t *testing.T, h http.HandlerFunc) SpeechSynthesizer {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewElevenLabs("synthetic-key")
	if err != nil {
		t.Fatal(err)
	}
	s.(*elevenLabs).client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.elevenlabs.io" {
			t.Error("wrong endpoint")
		}
		req := r.Clone(r.Context())
		req.URL.Scheme, req.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(req)
	})
	return s
}

func TestElevenLabs(t *testing.T) {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	for _, tt := range []struct {
		lang, voice, text string
		mp3               []byte
	}{
		{"ru", "voice_RU", "Привет", frame},
		{"en", "voice-EN", "Hello", append([]byte("ID3\x03\x00\x00\x00\x00\x00\x02ok"), frame...)},
	} {
		t.Run(tt.lang, func(t *testing.T) {
			s := local(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/v1/text-to-speech/"+tt.voice+"?output_format=mp3_44100_128" ||
					r.Header.Get("xi-api-key") != "synthetic-key" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "audio/mpeg" {
					t.Error("wrong request")
				}
				var body map[string]string
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["text"] != tt.text || body["model_id"] != "eleven_multilingual_v2" || len(body) != 2 {
					t.Error("wrong payload")
				}
				w.Header().Set("Content-Type", "audio/mpeg")
				w.Write(tt.mp3)
			})
			data, err := s.Synthesize(t.Context(), tt.text, tt.lang, tt.voice)
			if err != nil || !bytes.Equal(data, tt.mp3) {
				t.Fatal("unexpected response", err)
			}
		})
	}
}

func TestProviderErrors(t *testing.T) {
	for _, code := range []int{200, 307, 401, 408, 422, 429, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			s := local(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirect" {
					t.Error("secret forwarded")
					return
				}
				w.Header().Set("Content-Type", "audio/mpeg")
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(code)
				fmt.Fprintln(w, "synthetic-key, private content")
			})
			data, err := s.Synthesize(t.Context(), "private content", "ru", "test")
			if err == nil || data != nil || strings.Contains(err.Error(), "synthetic-key") || strings.Contains(err.Error(), "private content") {
				t.Fatal("invalid provider error")
			}
			if Retryable(err) != (code == 408 || code == 429 || code >= 500) {
				t.Fatal("wrong retry decision")
			}
		})
	}
}

func TestLimits(t *testing.T) {
	for _, key := range []string{"", "   ", "header\rinjection"} {
		if _, err := NewElevenLabs(key); err == nil {
			t.Error("bad key accepted")
		}
	}
	s := local(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", strconv.Itoa(MaxAudioBytes+1))
	})
	for _, tt := range [][3]string{{"text", "de", "voice"}, {"", "en", "voice"}, {"text", "ru", "../abc"}, {"text", "ru", "x?y"}, {"text", "ru", ""}, {strings.Repeat("ё", MaxCharacters+1), "ru", "voice"}} {
		if _, err := s.Synthesize(t.Context(), tt[0], tt[1], tt[2]); !errors.Is(err, errInput) || Retryable(err) {
			t.Error("invalid input accepted")
		}
	}
	if _, err := s.Synthesize(t.Context(), strings.Repeat("ё", MaxCharacters), "ru", "voice"); !errors.Is(err, errAudio) {
		t.Error("oversized response accepted", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Synthesize(ctx, "text", "en", "voice"); !errors.Is(err, context.Canceled) || Retryable(err) {
		t.Error("unexpected cancellation handling", err)
	}
}
