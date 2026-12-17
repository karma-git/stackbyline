// Package speech prepares a published document for narration in its own language.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type SpeechSynthesizer interface {
	Synthesize(ctx context.Context, text, language, voice string) ([]byte, error)
}

const (
	Model         = "eleven_multilingual_v2"
	Format        = "mp3_44100_128"
	MaxCharacters = 10000
	MaxAudioBytes = 16 << 20
	endpoint      = "https://api.elevenlabs.io/v1/text-to-speech/"
)

var (
	voiceID      = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
	errTemporary = errors.New("speech service temporarily unavailable")
	errInput     = errors.New("invalid text, language or voice")
	errRejected  = errors.New("speech request rejected")
	errAudio     = errors.New("invalid or oversized MP3 response")
)

func ValidVoice(id string) bool { return voiceID.MatchString(id) }
func Retryable(err error) bool {
	return errors.Is(err, errTemporary) || errors.Is(err, context.DeadlineExceeded)
}

type elevenLabs struct {
	key    string
	client *http.Client
}

func NewElevenLabs(key string) (SpeechSynthesizer, error) {
	if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("invalid ElevenLabs configuration")
	}
	return &elevenLabs{key: key, client: &http.Client{
		Timeout:       80 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (e *elevenLabs) Synthesize(ctx context.Context, text, language, voice string) ([]byte, error) {
	if (language != "ru" && language != "en") || !ValidVoice(voice) || strings.TrimSpace(text) == "" ||
		!utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxCharacters {
		return nil, errInput
	}
	// Multilingual v2 detects the language from text and does not accept
	// language_code. The caller selects the configured voice for this language.
	payload, err := json.Marshal(map[string]string{"text": text, "model_id": Model})
	if err != nil {
		return nil, errInput
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+voice+"?output_format="+Format, bytes.NewReader(payload))
	if err != nil {
		return nil, errInput
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/mpeg")
	req.Header.Set("xi-api-key", e.key)
	res, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errTemporary
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 || res.StatusCode == 408 || res.StatusCode == 429 {
		return nil, errTemporary
	}
	if res.StatusCode != http.StatusOK {
		return nil, errRejected
	}
	mediaType, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || (mediaType != "audio/mpeg" && mediaType != "audio/mp3") || res.ContentLength > MaxAudioBytes {
		return nil, errAudio
	}
	audio, err := io.ReadAll(io.LimitReader(res.Body, MaxAudioBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errTemporary
	}
	if len(audio) > MaxAudioBytes || !isMP3(audio) {
		return nil, errAudio
	}
	return audio, nil
}

// Reject error pages returned as HTTP 200. Skip any leading ID3v2 tag
// and check for the requested MPEG-1 Layer III (128 kbps, 44.1 kHz) frame.
func isMP3(b []byte) bool {
	if len(b) >= 10 && string(b[:3]) == "ID3" {
		size := 0
		for _, v := range b[6:10] {
			if v >= 128 {
				return false
			}
			size = size<<7 | int(v)
		}
		if size > len(b)-10 {
			return false
		}
		b = b[10+size:]
	}
	return len(b) >= 417 && b[0] == 0xff && b[1]&0xfe == 0xfa && b[2]&0xfc == 0x90
}
