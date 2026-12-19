package gitpublish

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const secret = "local-test-secret-only"

func config(provider string) Config {
	return Config{ID: "blog", Provider: provider, Project: 42, Repository: "team/blog", Branch: "main", Directory: "articles", Author: 2, Secret: secret, Token: "test-key"}
}

func TestDelivery(t *testing.T) {
	for _, name := range []string{"github", "gitlab"} {
		t.Run(name, func(t *testing.T) {
			p, err := New(config(name))
			if err != nil {
				t.Fatal(err)
			}
			event := `{"number":9,"action":"closed","repository":{"id":42},"pull_request":{"merged":true,"base":{"ref":"main"}}}`
			if name == "gitlab" {
				event = `{"object_kind":"merge_request","project":{"id":42},"object_attributes":{"target_project_id":42,"iid":9,"action":"merge","state":"merged","target_branch":"main"}}`
			}
			signed := func(b string) http.Header {
				h := http.Header{}
				if name == "github" {
					mac := hmac.New(sha256.New, []byte(secret))
					mac.Write([]byte(b))
					h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
					h.Set("X-GitHub-Event", "pull_request")
				} else {
					h.Set("X-Gitlab-Token", secret)
					h.Set("X-Gitlab-Event", "Merge Request Hook")
				}
				return h
			}
			if _, err := p.Event(http.Header{}, []byte(event)); err == nil {
				t.Fatal("unsigned event")
			}
			if n, err := p.Event(signed(event), []byte(event)); n != 9 || err != nil {
				t.Fatal(n, err)
			}
			for _, bad := range []string{strings.ReplaceAll(event, "42", "43"), strings.ReplaceAll(event, "main", "dev"), strings.NewReplacer("true", "false", `"merged"`, `"closed"`).Replace(event)} {
				if n, err := p.Event(signed(bad), []byte(bad)); n != 0 || err != nil {
					t.Fatal(n, err)
				}
			}
		})
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProviderContract(t *testing.T) {
	ctx := t.Context()
	sha := strings.Repeat("a", 40)
	tree := strings.Repeat("b", 40)
	blob := strings.Repeat("c", 40)
	for _, provider := range []string{"github", "gitlab"} {
		t.Run(provider, func(t *testing.T) {
			cfg := config(provider)
			mode := "100644"
			branch := "main"
			count := 2
			method := "merge"
			h := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					t.Fatal(r.Method)
				}
				hdr := http.Header{}
				hdr.Set("Content-Type", "application/json")
				content := ""
				switch r.URL.Path {
				case "/repos/team/blog/pulls/9":
					if r.Header.Get("Authorization") == "" {
						t.Fatal("missing auth")
					}
					content = fmt.Sprintf(`{"number":9,"merged":true,"merge_commit_sha":"%s","changed_files":%d,"base":{"ref":"%s","repo":{"id":42}}}`, sha, count, branch)
				case "/api/v4/projects/42/merge_requests/9":
					if r.Header.Get("Private-Token") == "" {
						t.Fatal("missing token")
					}
					field := "merge_commit_sha"
					if method == "squash" {
						field = "squash_commit_sha"
					}
					if method == "ff" {
						field = "unused"
					}
					content = fmt.Sprintf(`{"iid":9,"target_project_id":42,"state":"merged","target_branch":"%s","changes_count":"%d","%s":"%s","diff_refs":{"head_sha":"%s"}}`, branch, count, field, sha, sha)
				case "/repos/team/blog/pulls/9/files", "/api/v4/projects/42/merge_requests/9/diffs":
					if r.URL.Query().Get("page") == "1" {
						hdr.Set("Link", `<https://`+r.URL.Host+r.URL.Path+`?page=2>; rel="next"`)
						hdr.Set("X-Next-Page", "2")
						content = `[{"filename":"articles/doc.md","status":"added","new_path":"articles/doc.md"}]`
					} else {
						content = `[{"filename":"articles/b.md","status":"renamed","previous_filename":"articles/a.md","new_path":"articles/b.md","renamed_file":true,"old_path":"articles/a.md"}]`
					}
				case "/repos/team/blog/git/commits/" + sha:
					content = `{"sha":"` + sha + `","tree":{"sha":"` + tree + `"}}`
				case "/repos/team/blog/git/trees/" + tree:
					content = `{"tree":[{"path":"articles","type":"tree","sha":"` + sha + `"}]}`
				case "/repos/team/blog/git/trees/" + sha:
					content = `{"tree":[{"path":"doc.md","mode":"` + mode + `","type":"blob","size":4,"sha":"` + blob + `"}]}`
				case "/api/v4/projects/42/repository/tree":
					if r.URL.Query().Get("ref") != sha || r.URL.Query().Get("path") != "articles" {
						t.Fatal(r.URL)
					}
					content = `[{"path":"articles/doc.md","type":"blob","mode":"` + mode + `","id":"` + blob + `"}]`
				case "/repos/team/blog/git/blobs/" + blob, "/api/v4/projects/42/repository/blobs/" + blob + "/raw":
					hdr.Set("Content-Type", "text/plain")
					content = "body"
				case "/repos/team/blog/compare/" + sha + "..." + tree:
					content = `{"merge_base_commit":{"sha":"` + sha + `"}}`
				case "/api/v4/projects/42/repository/merge_base":
					content = `{"id":"` + sha + `"}`
				default:
					t.Fatalf("unexpected request %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Header: hdr, Body: io.NopCloser(strings.NewReader(content)), Request: r}, nil
			})}
			var p Provider
			var err error
			if provider == "github" {
				p, err = newHub(cfg, h)
			} else {
				p, err = newLab(cfg, h)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range []string{"merge", "squash", "ff"} {
				method = m
				v, err := p.Merged(ctx, 9)
				if err != nil || v.SHA != sha || len(v.Files) != 2 || v.Files[1].Previous != "articles/a.md" {
					t.Fatal(m, v, err)
				}
			}
			if base, err := p.Base(ctx, sha, tree); err != nil || base != sha {
				t.Fatal(base, err)
			}
			b, err := p.Read(ctx, sha, "articles/doc.md")
			if err != nil || string(b) != "body" {
				t.Fatal(string(b), err)
			}
			mode = "120000"
			if _, err = p.Read(ctx, sha, "articles/doc.md"); err == nil {
				t.Fatal("symlink accepted")
			}
			if _, err = p.Read(ctx, sha, "articles/../private.md"); err == nil {
				t.Fatal("bad path")
			}
			count = 3
			if _, err = p.Merged(ctx, 9); err == nil {
				t.Fatal("incomplete diff")
			}
			count = 2
			branch = "unrelated"
			if _, err = p.Merged(ctx, 9); err == nil {
				t.Fatal("wrong branch")
			}
		})
	}
}
