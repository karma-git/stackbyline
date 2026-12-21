package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrictExamples(t *testing.T) {
	b, err := os.ReadFile("../../internal/articlecheck/testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, YAML, Body, Error string }
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMUNITY_URL", "invalid")
	t.Setenv("COMMUNITY_TOKEN", "")
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			source := "---\r\n" + tc.YAML + "\r\n---\r\n" + tc.Body
			var out bytes.Buffer
			err := run([]string{"check", "--git", "--json", "--path", "articles/example.md", "-"}, strings.NewReader(source), &out)
			var report checkReport
			if json.Unmarshal(out.Bytes(), &report) != nil || report.Version != "v1" || report.Scope != "file" || report.Diagnostics == nil {
				t.Fatalf("invalid report (%v): %s", err, out.String())
			}
			if tc.Error == "" {
				if err != nil || len(report.Diagnostics) != 0 {
					t.Fatalf("%v: %s", err, out.String())
				}
			} else if !errors.Is(err, errCheck) || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != tc.Error || report.Diagnostics[0].Path != "articles/example.md" {
				t.Fatalf("%v: %s", err, out.String())
			}
		})
	}
}

func TestRepositoryPath(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{".git", "checkout/articles/go"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "checkout")
	name := "articles/go/пулы.md"
	abs := filepath.Join(root, name)
	t.Chdir(root)
	if got := repositoryPath(abs); got != name {
		t.Fatalf("empty .git outside checkout: %q", got)
	}
	t.Chdir(filepath.Dir(abs))
	marker := filepath.Join(root, ".git")
	if err := os.WriteFile(marker, []byte("gitdir: /example/worktrees/checkout"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := repositoryPath("пулы.md"); got != name {
		t.Fatalf("gitfile: %q", got)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marker, "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := repositoryPath("пулы.md"); got != name {
		t.Fatalf("checkout: %q", got)
	}
}

func TestCheckGitDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, sub := range []string{".git", "articles/go", "articles/db"} {
		if err := os.MkdirAll(sub, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte("---\ntitle: T\n---\n"+body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("articles/go/Pools!.md", "## Pool")
	write("articles/refs.md", "[other](/article/other#anchor) [p](/article/pools#pool)")
	write("articles/ignored.md.bak", "![x](./image.png)")
	write(".git/ignored.md", "![x](./image.png)")
	var out bytes.Buffer
	test := func(fail bool, expected ...string) {
		t.Helper()
		out.Reset()
		err := run([]string{"check", "--git", "--json", filepath.Join(dir, "articles")}, nil, &out)
		if fail != errors.Is(err, errCheck) || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"scope":"directory"`) {
			t.Fatalf("check %v: %s", err, out.String())
		}
		for _, expected := range expected {
			if !strings.Contains(out.String(), expected) {
				t.Fatalf("%q missing in %s", expected, out.String())
			}
		}
	}
	test(false, "warning", "link.unknown", "articles/refs.md")
	write("articles/db/pools.md", "DB")
	write("articles/bad.md", "[p](/article/pools#missing)\n![bad](./diagram.png)")
	test(true, "file.collision", "articles/go/Pools!.md", "articles/db/pools.md", "/article/pools", "image.source", "link.anchor")
	if err := os.Symlink("../private.md", "articles/linked.md"); err == nil {
		test(true, "file.read", "articles/linked.md")
	}
}

func TestZedGitAndLegacyCheck(t *testing.T) {
	source := "---\ntitle: 42\n---\nText"
	t.Setenv("ZED_RELATIVE_FILE", "posts/test.md")
	file := filepath.Join(t.TempDir(), "test.md")
	t.Setenv("ZED_FILE", file)
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	t.Setenv("COMMUNITY_GIT_DIRECTORY", "articles")
	for _, args := range [][]string{{"check", "-"}, {"zed", "check"}} {
		if err := run(args, strings.NewReader(source), &out); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMUNITY_GIT_DIRECTORY", "posts/")
	out.Reset()
	err := run([]string{"zed", "check"}, nil, &out)
	if !errors.Is(err, errCheck) || !strings.Contains(out.String(), "posts/test.md:2:8: error [metadata.type]") {
		t.Fatalf("%v: %s", err, out.String())
	}
	for _, args := range [][]string{{"check", "--git", "-"}, {"check", "--git", "--path=../test.md", "-"}, {"check", "--json", file}, {"check", "--git", "--path=test.md", file}, {"check", "--git", file + ".missing"}} {
		if err := run(args, strings.NewReader(source), &out); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
}
