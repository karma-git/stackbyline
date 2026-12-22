package gitpublish

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMirrorCredentialBoundary(t *testing.T) {
	for _, test := range []struct {
		name, repo string
		status     int
		want       error
	}{
		{"host", "https://other.invalid/root/team/blog.git", 200, ErrProject},
		{"port", "https://127.0.0.1:1/root/team/blog.git", 200, ErrProject},
		{"scheme", "http://gitlab.example.org/team/blog.git", 200, ErrProject},
		{"prefix", "/root-other/team/blog.git", 200, ErrProject},
		{"credentials", "https://user:password@gitlab.example.org/team/blog.git", 200, ErrProject},
		{"escape", "/root/../team/blog.git", 200, ErrProject},
		{"encoded", "/root/team/%2e%2e/blog.git", 200, ErrProject},
		{"query", "/root/team/blog.git?x=.git", 200, ErrProject},
		{"substitution", "/root/team/other.git", 200, ErrProject},
		{"project", "/root/team/blog.git", 200, ErrProject},
		{"human", "/root/team/blog.git", 200, ErrProject},
		{"wrong bot", "/root/team/blog.git", 200, ErrProject},
		{"redirect", "", 302, ErrProject},
		{"git redirect", "/root/team/blog.git", 200, ErrProject},
		{"denied", "", 403, ErrAccess},
		{"throttled", "", 429, ErrTemporary},
		{"offline", "", 503, ErrTemporary},
	} {
		t.Run(test.name, func(t *testing.T) {
			var leaks atomic.Int32
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.String(), "project-secret") {
					leaks.Add(1)
				}
				switch r.URL.Path {
				case "/root/api/v4/projects/42":
					if test.status != 200 {
						w.Header().Set("Location", "/do-not-follow")
						http.Error(w, "private error project-secret", test.status)
						return
					}
					id := 42
					if test.name == "project" {
						id++
					}
					repo := test.repo
					if strings.HasPrefix(repo, "/") {
						repo = "https://" + r.Host + repo
					}
					json.NewEncoder(w).Encode(map[string]any{"id": id, "http_url_to_repo": repo, "path_with_namespace": "team/blog"})
				case "/root/api/v4/user":
					username := "project_42_bot_example"
					if test.name == "wrong bot" {
						username = "project_421_bot_example"
					}
					json.NewEncoder(w).Encode(map[string]any{"id": 42, "username": username, "name": "Bot", "email": "bot@example.org", "bot": test.name != "human"})
				case "/root/team/blog.git/info/refs":
					if test.name != "git redirect" {
						leaks.Add(1)
					}
					http.Redirect(w, r, "/do-not-follow", 307)
				default:
					leaks.Add(1)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			m, err := NewMirror(Config{Mode: "mirror", ID: "test", Token: "project-secret", Branch: "main", Provider: "gitlab", Project: 42, BaseURL: GitLabURL(srv.URL + "/root"), IdentityIssuer: "https://id.example.org", Directory: "portal"}, srv.Client().Transport)
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.Deliver(context.Background(), Change{Operation: "Publish", Path: "portal/maya/file.md", Name: "Maya", Email: "maya@example.org"}, func(string) error { t.Fatal("unexpected push"); return nil })
			if err != test.want || leaks.Load() != 0 {
				t.Fatal(err, leaks.Load())
			}
		})
	}
}

func TestMirrorSignatureValidation(t *testing.T) {
	for _, s := range []string{"Someone <test@example.org>", "a@example.org\nx", "not-an-address", "a@b, b@c", "name\r\n<email>", ""} {
		if ValidEmail(s) {
			t.Errorf("accepted email %q", s)
		}
	}
	for _, s := range []string{"Someone <test@example.org>", "name\x00", "Leading ", "bad\ntrailer", ""} {
		if ValidName(s) {
			t.Errorf("accepted name %q", s)
		}
	}
}
