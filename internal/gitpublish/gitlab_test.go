package gitpublish

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSelfManagedGitLab(t *testing.T) {
	cfg := config("gitlab")
	cfg.Author = MergeRequestAuthor
	cfg.IdentityIssuer = "https://id.example.org/gitlab"
	const file = "articles/notes.md"
	sha, blob := strings.Repeat("a", 40), strings.Repeat("b", 40)
	installation := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Private-Token") != cfg.Token {
			t.Errorf("unexpected GitLab request %s %s", r.Method, r.URL)
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/engineering/api/v4/projects/42/merge_requests/9":
			fmt.Fprintf(w, `{"iid":9,"target_project_id":42,"state":"merged","target_branch":"main",
 "changes_count":"1","merge_commit_sha":%q,"author":{"id":123},"merge_user":{"id":456}}`, sha)
		case "/engineering/api/v4/projects/42/merge_requests/9/diffs":
			fmt.Fprintf(w, `[{"new_path":%q}]`, file)
		case "/engineering/api/v4/projects/42/repository/tree":
			if r.URL.Query().Get("ref") != sha || r.URL.Query().Get("path") != "articles" {
				t.Errorf("unexpected tree query %s", r.URL)
			}
			fmt.Fprintf(w, `[{"id":%q,"path":%q,"type":"blob","mode":"100644"}]`, blob, file)
		case "/engineering/api/v4/projects/42/repository/blobs/" + blob + "/raw":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "published body")
		default:
			t.Errorf("unexpected URL %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer installation.Close()
	cfg.BaseURL = GitLabURL(installation.URL + "/engineering/")
	p, err := newLab(cfg, installation.Client())
	if err != nil {
		t.Fatal(err)
	}
	headers := make(http.Header)
	headers.Set("X-Gitlab-Token", cfg.Secret)
	headers.Set("X-Gitlab-Event", "Merge Request Hook")
	// The user who merged is not the author. Even a signed event's author
	// field must not override the value retrieved from the MR API.
	iid, err := p.Event(headers, []byte(`{"object_kind":"merge_request","user":{"id":456},"project":{"id":42},
 "object_attributes":{"target_project_id":42,"iid":9,"author_id":789,"action":"merge","state":"merged","target_branch":"main"}}`))
	if err != nil || iid != 9 {
		t.Fatal(iid, err)
	}
	merge, err := p.Merged(t.Context(), iid)
	if err != nil || merge.SHA != sha || merge.AuthorID != 123 || len(merge.Files) != 1 || merge.Files[0].Path != file {
		t.Fatal(merge, err)
	}
	data, err := p.Read(t.Context(), merge.SHA, merge.Files[0].Path)
	if err != nil || string(data) != "published body" {
		t.Fatal(string(data), err)
	}
}

func TestGitLabSourceAndEndpoint(t *testing.T) {
	for _, test := range []struct{ base, want string }{
		{"", "https://gitlab.com"},
		{"https://gitlab.com/", "https://gitlab.com"},
		{"https://GITLAB.com:443", "https://gitlab.com"},
		{"https://gitlab.example.org", "https://gitlab.example.org"},
		{"https://gitlab.example.org:8443/gitlab/", "https://gitlab.example.org:8443/gitlab"},
		{"https://[::1]:8443/gitlab/", "https://[::1]:8443/gitlab"},
		{"https://gitlab.example.org/api/v4", "https://gitlab.example.org"},
	} {
		cfg := config("gitlab")
		cfg.BaseURL = GitLabURL(test.base)
		p, err := New(cfg)
		if err != nil {
			t.Fatal(test.base, err)
		}
		if url := p.(*lab).client.BaseURL().String(); url != test.want+"/api/v4/" {
			t.Errorf("wrong endpoint %s for %s", url, test.base)
		}
		source := "blog:gitlab:42"
		if test.want != "https://gitlab.com" {
			source += ":" + test.want
		}
		if cfg.Source() != source {
			t.Errorf("got %q, want %q", cfg.Source(), source)
		}
	}
}
