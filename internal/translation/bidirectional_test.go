package translation

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

func TestLanguage(t *testing.T) {
	for body, want := range map[string]string{
		"A document about queues": "en", "[Новый проект](https://example.test/a)": "ru",
		"Go и API": "ru", "`echo hello`": "und", "```sh\necho hi\n```": "und",
		"https://example.org/тест": "und", "$ git push": "und", "12345": "und",
		"English text [test](https://example.org/тест)": "en",
	} {
		if got := Language(document.Document{Body: body}); got != want {
			t.Errorf("%q got %q want %q", body, got, want)
		}
	}
	d, err := document.Parse("---\ntitle: Mixed\nlanguage: en\n---\nEnglish and Пример")
	if err != nil || Language(d) != "en" || Target(Language(d)) != "ru" {
		t.Fatal(d, err)
	}
	raw, err := d.Export()
	if err != nil || !strings.Contains(string(raw), "language: en") {
		t.Fatal(err)
	}
	if _, err = document.Parse("---\ntitle: Test\nlanguage: fr\n---\nTest"); err == nil {
		t.Fatal("unsupported language accepted")
	}
}

func TestEnglishToRussian(t *testing.T) {
	doc := document.Document{Metadata: document.Metadata{Title: "Queues", Description: "Overview"}, Body: "Read [the guide](https://example.test/guide) and `run()`.\n\n```go\nprintln(1)\n```"}
	tr := mock(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		var segments batch
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || !strings.Contains(req.Messages[0].Content, "English technical prose into Russian") || json.Unmarshal([]byte(req.Messages[1].Content), &segments) != nil {
			t.Error("wrong translation direction or request")
			return
		}
		if !slices.Equal(segments.Segments, []string{"Queues", "Overview", "Read", "the guide", "and"}) {
			t.Error(segments)
		}
		reply(w, []string{"Очереди", "Обзор", "Читайте", "руководство", "и"})
	})
	got, err := tr.Translate(t.Context(), doc)
	if err != nil || got.Language != "ru" || got.Title != "Очереди" || got.Description != "Обзор" || got.Body != "Читайте [руководство](https://example.test/guide) и `run()`.\n\n```go\nprintln(1)\n```" {
		t.Fatal(got, err)
	}
	for _, change := range [][2]string{{"example.test", "other.example"}, {"run()", "stop()"}, {"println(1)", "println(2)"}, {"```go", "```bash"}, {"Читайте", "**Читайте**"}, {"Читайте", "<div>Читайте</div>"}} {
		bad := got
		bad.Body = strings.Replace(bad.Body, change[0], change[1], 1)
		if Validate(doc, bad) == nil {
			t.Error("allowed change", change)
		}
	}
}

func TestTranslationStructure(t *testing.T) {
	a := document.Document{Metadata: document.Metadata{Title: "Guide"}, Body: "## Setup\n\n**Careful** [see below](#setup)"}
	b := document.Document{Metadata: document.Metadata{Title: "Руководство"}, Body: "## Установка\n\n**Осторожно** [см. ниже](#setup)"}
	if err := Validate(a, b); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"##", "###"}, {"**", "*"}, {"#setup", "#другое"}} {
		bad := b
		bad.Body = strings.ReplaceAll(b.Body, change[0], change[1])
		if Validate(a, bad) == nil {
			t.Error("allowed change", change)
		}
	}
}
