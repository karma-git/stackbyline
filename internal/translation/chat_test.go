package translation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/karma-git/engineering-community/internal/document"
)

func mock(t *testing.T, handler http.HandlerFunc) Translator {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	tr, err := New(srv.URL+"/v1/chat/completions", "synthetic", "not-a-real-key")
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func reply(w http.ResponseWriter, translations []string) {
	b, _ := json.Marshal(batch{translations})
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(b)}}}})
}

func TestChatCompletions(t *testing.T) {
	doc := document.Document{
		Metadata: document.Metadata{Title: "Заголовок", Description: "Обзор", Tags: []string{"go", "пример"}},
		Body: "## Тема\r\n\r\n**Важно** [Ссылка](https://example.test/путь) `echo пример`\r\n\r\n" +
			"Проверьте kubectl get pods и тесты\r\n\r\n```sh\r\n# секция\r\ncurl https://internal.test\r\n```\r\n\r\n" +
			"См. [здесь][ref] и [описание][]\r\n\r\n[ref]: https://example.test/название\r\n[описание]: /ссылка\r\n\r\n" +
			"![Схема](/media/123)\r\n\r\n    echo пример\r\n\r\nhttps://example.test/новости\r\n",
	}
	mapping := map[string]string{"Заголовок": "Title", "Обзор": "Review", "Тема": "Topic", "Важно": "Important", "Ссылка": "Link", "Проверьте": "Check", "и тесты": "and tests", "См.": "See", "здесь": "here", "и": "and", "Схема": "Diagram"}
	tr := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer not-a-real-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("bad request")
		}
		var req struct {
			Model    string
			Messages []struct{ Role, Content string }
			Format   struct{ Type string } `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "synthetic" || len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" || req.Format.Type != "json_object" {
			t.Error("wrong wire format")
			return
		}
		var input batch
		if json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil {
			t.Error("bad JSON")
			return
		}
		for i, s := range input.Segments {
			v, ok := mapping[s]
			if !ok {
				t.Errorf("unexpected segment %q", s)
			}
			input.Segments[i] = v
		}
		reply(w, input.Segments)
	})
	got, err := tr.Translate(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer("Тема", "Topic", "Важно", "Important", "Ссылка", "Link", "Проверьте", "Check", "и тесты", "and tests", "См.", "See", "здесь", "here", " и [описание]", " and [описание]", "Схема", "Diagram").Replace(doc.Body)
	if got.Title != "Title" || got.Description != "Review" || got.Body != want || !slices.Equal(got.Tags, doc.Tags) {
		t.Fatalf("bad translation: %#v vs %q", got, want)
	}
}

func TestRussian(t *testing.T) {
	for _, s := range []string{"Go is fun", "`русский`", "[link](https://example.test/пример)", "https://example.test/путь", "```\nпример\n```", "    код", "$ echo привет", "echo \"привет\""} {
		if IsRussian(document.Document{Body: s}) {
			t.Errorf("detected Russian in %q", s)
		}
	}
	if !IsRussian(document.Document{Metadata: document.Metadata{Title: "Ёж"}}) || !IsRussian(document.Document{Body: "[Пример](url)"}) {
		t.Error("Russian prose missed")
	}
}

func TestConfig(t *testing.T) {
	for _, endpoint := range []string{"", "http://example.test/chat/completions", "http://localhost.example.test/chat/completions", "https://u:pw@example.test/chat/completions", "https://api.openai.com/v1", "https://example.test/chat/completions?key=secret"} {
		if _, err := New(endpoint, "m", "key"); err == nil {
			t.Error("accepted invalid endpoint")
		}
	}
	if _, err := New("https://api.openai.com/v1/chat/completions", "model", "synthetic"); err != nil {
		t.Error(err)
	}
}

func TestErrors(t *testing.T) {
	doc := document.Document{Metadata: document.Metadata{Title: "Synthetic"}, Body: "Секрет"}
	for _, code := range []int{302, 400, 408, 429, 500, 502} {
		tr := mock(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/redirect" {
				t.Error("redirect followed")
			}
			w.Header().Set("Location", "/redirect")
			w.WriteHeader(code)
			fmt.Fprint(w, "Секрет not-a-real-key")
		})
		_, err := tr.Translate(t.Context(), doc)
		if err == nil || Retryable(err) != (code == 408 || code == 429 || code >= 500) || strings.Contains(err.Error(), "Секрет") || strings.Contains(err.Error(), "not-a-real-key") {
			t.Error("incorrect provider error", code, err)
		}
	}
	for _, values := range [][]string{nil, {""}, {"two", "strings"}, {"https://example.test"}, {"[click](/private)"}, {"<script>test</script>"}, {"x\n## Hacked"}, {"**Heading**"}, {strings.Repeat("x", 257<<10)}} {
		tr := mock(t, func(w http.ResponseWriter, r *http.Request) { reply(w, values) })
		if _, err := tr.Translate(t.Context(), doc); err == nil || Retryable(err) {
			t.Error("accepted malformed provider result")
		}
	}
	tr := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled request sent") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tr.Translate(ctx, doc); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestLongParagraph(t *testing.T) {
	doc := document.Document{Metadata: document.Metadata{Title: "Example"}, Body: strings.Repeat("Пример ", 3000) + "текста"}
	tr := mock(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		var input batch
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil || len(input.Segments) != 1 || len(input.Segments[0]) > maxBatch {
			t.Error("wrong batch size")
			return
		}
		output := strings.NewReplacer("Пример", "Example", "текста", "text").Replace(input.Segments[0])
		reply(w, []string{output})
	})
	en, err := tr.Translate(t.Context(), doc)
	if err != nil || en.Body != strings.Repeat("Example ", 3000)+"text" {
		t.Fatal("incorrect batch reassembly", err)
	}
}
