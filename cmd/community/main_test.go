package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/karma-git/engineering-community/internal/document"
)

func TestAdd(t *testing.T) {
	file := filepath.Join(t.TempDir(), "post.md")
	const post = "---\ntitle: Original\ndescription: Summary\ntags: [rust]\n---\n## Пример\r\n"
	if err := os.WriteFile(file, []byte(post), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name                                    string
		args                                    []string
		input, title, desc, body, status, route string
		tags                                    []string
	}{
		{"file", []string{file}, "", "Original", "Summary", "## Пример\r\n", "draft", "/edit/", []string{"rust"}},
		{"override", []string{file, "--publish", "--title", " Другой ", "--tags", "Go,go, CLI"}, "", "Другой", "Summary", "## Пример\r\n", "published", "/article/", []string{"go", "cli"}},
		{"stdin", []string{"--description", "New", "--tags=", "-"}, post, "Original", "New", "## Пример\r\n", "draft", "/edit/", nil},
		{"pipe", []string{"--title", "Pipe", "--publish"}, "Text\n", "Pipe", "", "Text\n", "published", "/article/", nil},
		{"inline", []string{"--title", "Заголовок", "--body", "Привет!"}, "", "Заголовок", "", "Привет!", "draft", "/edit/", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/api/articles" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("X-Community") != "1" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("wrong request method, URL, or credentials")
				}
				var data struct {
					document.Document
					Status  string
					Version int
				}
				if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
					t.Error(err)
				}
				if data.Title != tt.title || data.Description != tt.desc || data.Status != tt.status || data.Version != 0 || data.Body != tt.body || !slices.Equal(data.Tags, tt.tags) {
					t.Errorf("wrong payload: %+v", data)
				}
				fmt.Fprintln(w, `{"id":7,"slug":"pilot","version":1}`)
			}))
			defer server.Close()
			t.Setenv("COMMUNITY_TOKEN", "test-token")
			t.Setenv("COMMUNITY_URL", server.URL+"/")
			var out bytes.Buffer
			if err := run(append([]string{"add"}, tt.args...), strings.NewReader(tt.input), &out); err != nil {
				t.Fatal(err)
			}
			var result struct {
				Status, URL, Slug string
				ID, Version       int
			}
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.URL != server.URL+tt.route+"pilot" || result.Status != tt.status || result.Slug != "pilot" || result.Version != 1 || result.ID != 7 {
				t.Fatal(out.String(), err)
			}
		})
	}
}

func TestOfflineExportAndValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected network operation")
	}))
	defer server.Close()
	t.Setenv("COMMUNITY_URL", server.URL)
	t.Setenv("COMMUNITY_TOKEN", "test-token")
	for _, tt := range []struct {
		args []string
		body string
	}{
		{[]string{"add", "--publish"}, "missing title"},
		{[]string{"add", "--title", "Title"}, " \n "},
		{[]string{"add", "--export", "--publish", "--title", "Title"}, "Text"},
		{[]string{"add", "--tags", "bad tag"}, "Text"},
		{[]string{"add", "--title", strings.Repeat("ж", 181)}, "Text"},
		{[]string{"add", "--body", "Inline", "-"}, "Text"},
		{[]string{"add", "-", "other.md"}, "Text"},
		{[]string{"add", "-"}, strings.Repeat("x", document.MaxBody+1)},
		{[]string{"add", "-"}, "---\nunknown: true\n---\nText"},
		{[]string{"draft", "--slug", "one", "-"}, "Text"},
		{[]string{"publish", "--version", "0", "-"}, "---\ntitle: Test\n---\nText"},
	} {
		if err := run(tt.args, strings.NewReader(tt.body), io.Discard); err == nil {
			t.Errorf("accepted %v", tt.args)
		}
	}
	t.Setenv("COMMUNITY_TOKEN", "")
	t.Setenv("COMMUNITY_URL", "")
	var portable, preview bytes.Buffer
	if err := run([]string{"add", "--export", "--title", "Сборка: #2", "--tags", "Go,go", "-"}, strings.NewReader("**OK**\n"), &portable); err != nil {
		t.Fatal(err)
	}
	d, err := document.Parse(portable.String())
	if err != nil || d.Title != "Сборка: #2" || d.Body != "**OK**\n" || !slices.Equal(d.Tags, []string{"go"}) {
		t.Fatal(d, err)
	}
	if err = run([]string{"preview", "-"}, &portable, &preview); err != nil || !strings.Contains(preview.String(), "<strong>OK</strong>") {
		t.Fatal(preview.String(), err)
	}
}

func TestAddFailure(t *testing.T) {
	t.Setenv("COMMUNITY_TOKEN", "test-token")
	for _, code := range []int{200, 403, 422} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			fmt.Fprint(w, "unexpected response")
		}))
		t.Setenv("COMMUNITY_URL", server.URL)
		var out bytes.Buffer
		err := run([]string{"add", "--body", "Text"}, strings.NewReader(""), &out)
		server.Close()
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "test-token") {
			t.Fatalf("status %d: %s, %v", code, out.String(), err)
		}
	}
}
