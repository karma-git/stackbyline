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
	"strings"
	"sync/atomic"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

func TestNotePreviewAndCheck(t *testing.T) {
	t.Setenv("COMMUNITY_TOKEN", "")
	t.Setenv("COMMUNITY_URL", "")
	t.Setenv("COMMUNITY_REPOSITORY", "team/app")
	const selected = "x: $(echo 'hello')\n````\n<script>bad()</script>\n````\n"
	var note, html bytes.Buffer
	if err := run([]string{"note", "--path=dir/a #2.yaml", "--language=YAML", "--symbol=foo"}, strings.NewReader(selected), &note); err != nil {
		t.Fatal(err)
	}
	d, err := document.Parse(note.String())
	if err != nil || len(d.Related) != 1 || d.Related[0].Symbol != "foo" || d.Related[0].Path != "dir/a #2.yaml" || !strings.Contains(d.Body, "`````yaml\n"+selected+"`````\n") {
		t.Fatalf("unexpected note: %s (%v)", note.String(), err)
	}
	if err = run([]string{"check", "-"}, strings.NewReader(note.String()), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err = run([]string{"preview", "-"}, strings.NewReader(note.String()), &html); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), "default-src 'none'") || strings.Contains(html.String(), "<script>") || !strings.Contains(html.String(), "team/app / dir/a #2.yaml") {
		t.Fatal(html.String())
	}
	for _, body := range []string{"No title", "---\ntitle: T\n---\n", "---\ntitle: T\n---\n<script>danger()</script>"} {
		if err = run([]string{"check", "-"}, strings.NewReader(body), io.Discard); err == nil {
			t.Errorf("check accepted %q", body)
		}
	}
	for _, snippet := range []string{" ", "a\x00", "\xff", strings.Repeat("x", document.MaxBody)} {
		if err := run([]string{"note"}, strings.NewReader(snippet), io.Discard); err == nil {
			t.Error("accepted invalid selection")
		}
	}
}

func TestFind(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/articles" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("X-Community") != "1" {
			t.Error("wrong endpoint or credentials")
		}
		q := r.URL.Query()
		switch q.Get("q") {
		case "words & more":
			if len(q) != 1 {
				t.Errorf("unexpected context: %v", q)
			}
			fmt.Fprintln(w, "[]")
			return
		case "obsolete":
			fmt.Fprintln(w, "[]")
			return
		case "redirect":
			http.Redirect(w, r, "/wrong", http.StatusFound)
			return
		}
		if q.Get("repository") != "company/project" || q.Get("path") != "src/file #2&.go" || q.Get("symbol") != "Run" || len(q) != 3 {
			t.Errorf("wrong query %v", q)
		}
		w.Header().Set("X-Stackbyline-Related", "1")
		fmt.Fprintln(w, `[{"slug":"pool-1","title":"Test\u001b\nNote","url":"https://other.invalid","en_match":true}]`)
	}))
	defer s.Close()
	t.Setenv("COMMUNITY_URL", s.URL+"/")
	t.Setenv("COMMUNITY_TOKEN", "test-token")
	t.Setenv("COMMUNITY_REPOSITORY", "company/project")
	var out bytes.Buffer
	if err := run([]string{"find", "--path=src/file #2&.go", "--symbol=Run", "--json"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	var items []match
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 1 || items[0].URL != s.URL+"/article/pool-1?lang=en" || items[0].Title != "Test Note" {
		t.Fatalf("unexpected result %s (%v)", out.String(), err)
	}
	out.Reset()
	if err := run([]string{"find", "--query=words & more"}, nil, &out); err != nil || !strings.Contains(out.String(), "No articles") {
		t.Fatal(out.String(), err)
	}
	for _, args := range [][]string{
		{"find", "--path=file", "--query=obsolete"},
		{"find", "--query=redirect"},
		{"find"}, {"find", "--symbol=Foo"}, {"find", "--path=../secret"},
		{"find", "--path=x", "--symbol=not a single symbol"},
	} {
		if err := run(args, nil, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if got := requests.Load(); got != 4 {
		t.Errorf("expected 4 requests, got %d", got)
	}
}

func TestZed(t *testing.T) {
	raw, err := os.ReadFile("../../editors/zed/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	var tasks []struct {
		Command, Save string
		Args          []string
	}
	if err = json.Unmarshal(raw, &tasks); err != nil || len(tasks) != 7 || bytes.ContainsRune(raw, '$') {
		t.Fatal("invalid Zed tasks", err)
	}
	commands := make(map[string][]string)
	for _, task := range tasks {
		if task.Command != "community" || len(task.Args) != 2 || task.Args[0] != "zed" {
			t.Fatal("Zed should only run static CLI commands", task)
		}
		action := task.Args[1]
		if (task.Save == "current") != (action == "draft" || action == "check" || action == "preview") {
			t.Fatal("unexpected buffer save behavior", task)
		}
		commands[action] = task.Args
	}
	var sent atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		switch r.Method {
		case "POST":
			var payload struct {
				document.Document
				Status string
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Status != "draft" || len(payload.Related) != 1 || !strings.Contains(payload.Body, "$(echo test)") {
				t.Error("expected private draft with the exact code", err)
			}
			fmt.Fprint(w, `{"id":2,"version":1,"slug":"new-note"}`)
		case "GET":
			q := r.URL.Query()
			if q.Get("q") == "some text" && len(q) == 1 {
				fmt.Fprint(w, "[]")
				return
			}
			if q.Get("repository") != "demo/infra" || q.Get("path") != "config/app.yaml" || (q.Get("symbol") != "" && q.Get("symbol") != "workers") || q.Get("q") != "" {
				t.Errorf("unexpected search data %v", q)
			}
			w.Header().Set("X-Stackbyline-Related", "1")
			fmt.Fprint(w, "[]")
		default:
			t.Error("unexpected request")
		}
	}))
	defer s.Close()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("PATH", dir) // exercise the manual fallback, never start an editor during tests
	t.Setenv("COMMUNITY_URL", s.URL)
	t.Setenv("COMMUNITY_TOKEN", "test-token")
	t.Setenv("COMMUNITY_REPOSITORY", "demo/infra")
	t.Setenv("ZED_RELATIVE_FILE", "config/app.yaml")
	t.Setenv("ZED_LANGUAGE", "YAML")
	t.Setenv("ZED_SELECTED_TEXT", "workers: $(echo test)\ncount: 1")
	t.Setenv("ZED_FILE", filepath.Join(dir, "note with spaces.md"))
	var out bytes.Buffer
	task := func(action, input string, ok bool) string {
		t.Helper()
		out.Reset()
		err := run(commands[action], strings.NewReader(input), &out)
		if (err == nil) != ok {
			t.Fatalf("zed %s: %v", action, err)
		}
		return out.String()
	}
	if !strings.Contains(task("note", "", true), "file://") {
		t.Fatal(out.String())
	}
	notes, _ := filepath.Glob(filepath.Join(dir, "stackbyline-*.md"))
	if len(notes) != 1 {
		t.Fatal("expected one Markdown note")
	}
	note, err := os.ReadFile(notes[0])
	if err != nil || bytes.Contains(note, []byte(dir)) || !bytes.Contains(note, []byte("config/app.yaml")) {
		t.Fatal("expected a relative reference", string(note), err)
	}
	if err := os.WriteFile(os.Getenv("ZED_FILE"), note, 0600); err != nil {
		t.Fatal(err)
	}
	task("check", "", true)
	if !strings.Contains(task("preview", "", true), "file://") {
		t.Fatal(out.String())
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "stackbyline-*.html")); len(files) != 1 {
		t.Fatal("expected one preview")
	} else if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Error("preview is not private")
	}
	task("symbol", "", false) // multi-line code must never be used as a query
	task("draft", "no\n", false)
	task("draft", "", false)
	if sent.Load() != 0 {
		t.Fatal("unexpected network operation")
	}
	task("file", "", true)
	task("search", "some text\n", true)
	t.Setenv("ZED_SELECTED_TEXT", "workers")
	task("symbol", "", true)
	if !strings.Contains(task("draft", "draft\n", true), s.URL+"/edit/new-note") || sent.Load() != 4 {
		t.Fatal(out.String(), sent.Load())
	}
}
