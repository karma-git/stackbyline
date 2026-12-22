// Package gitpublish keeps read-only merge providers separate from GitLab mirrors.
package gitpublish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
)

// Author is either a positive Stackbyline user ID or the explicit GitLab
// selector. A negative number in configuration must never select MR authors.
type Author int64

const MergeRequestAuthor Author = -1

func (a *Author) UnmarshalJSON(raw []byte) error {
	if string(raw) == `"merge_request"` {
		*a = MergeRequestAuthor
		return nil
	}
	var id int64
	if err := json.Unmarshal(raw, &id); err != nil || id <= 0 {
		return errors.New("expected a positive author ID or merge_request")
	}
	*a = Author(id)
	return nil
}

func (a Author) MarshalJSON() ([]byte, error) {
	if a == MergeRequestAuthor {
		return json.Marshal("merge_request")
	}
	return json.Marshal(int64(a))
}

type Config struct {
	ID             string    `json:"id"`
	Mode           string    `json:"mode,omitempty"`
	Provider       string    `json:"provider"`
	Project        int64     `json:"project"`
	Repository     string    `json:"repository,omitempty"` // GitHub owner/name
	Branch         string    `json:"branch"`
	Directory      string    `json:"directory"`
	Author         Author    `json:"author,omitempty"`
	BaseURL        GitLabURL `json:"base_url,omitempty"`
	IdentityIssuer string    `json:"identity_issuer,omitempty"`
	Secret         string    `json:"secret,omitempty"`
	Token          string    `json:"token"`
	Disabled       bool      `json:"disabled"`
	Validation     string    `json:"validation,omitempty"`
}

type File struct {
	Path, Previous string
	Removed        bool
}
type Merge struct {
	SHA      string
	Files    []File
	AuthorID int64 // Provider user ID from the verified merge, never the webhook actor.
}
type Provider interface {
	// Event verifies the delivery. Zero means an authenticated but irrelevant event.
	Event(http.Header, []byte) (int64, error)
	Merged(context.Context, int64) (Merge, error)
	Read(context.Context, string, string) ([]byte, error)
	// Base returns the common ancestor for ordering two committed revisions.
	Base(context.Context, string, string) (string, error)
}

var (
	ErrEvent  = errors.New("invalid Git delivery")
	ErrMerge  = errors.New("cannot verify merged changes")
	ErrFile   = errors.New("expected a regular Markdown file")
	validID   = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	validRepo = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)
	validSHA  = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
)

func (c Config) Source() string {
	key := fmt.Sprintf("%s:%s:%d", c.ID, c.Provider, c.Project)
	// Preserve existing GitLab.com references. Project IDs on other
	// installations belong to independent namespaces.
	if base := c.BaseURL.endpoint(); base != "" && base != "https://gitlab.com" {
		key += ":" + base
	}
	return key
}
func (c Config) Includes(path string) bool {
	return fs.ValidPath(path) && strings.HasPrefix(path, c.Directory+"/") && strings.HasSuffix(path, ".md") && !strings.ContainsAny(path, "\\\x00")
}
func New(c Config) (Provider, error) {
	if (c.Mode != "" && c.Mode != "import") || !validID.MatchString(c.ID) || c.Project <= 0 || len(c.Secret) < 16 || c.Token == "" || c.Branch == "" || !fs.ValidPath(c.Directory) || c.Directory == "." {
		return nil, errors.New("invalid Git publishing connection")
	}
	if c.BaseURL != "" && (c.Provider != "gitlab" || !validHTTPSURL(string(c.BaseURL))) {
		return nil, ErrGitLabURL
	}
	if c.Author == MergeRequestAuthor {
		if c.Provider != "gitlab" || !validHTTPSURL(c.IdentityIssuer) {
			return nil, errors.New("author merge_request requires GitLab and an explicit HTTPS identity_issuer")
		}
	} else if c.Author <= 0 || c.IdentityIssuer != "" {
		return nil, errors.New("expected a positive Git author ID without identity_issuer")
	}
	client := &http.Client{Timeout: 8 * time.Second, Transport: bounded{http.DefaultTransport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	switch c.Provider {
	case "github":
		if validRepo.MatchString(c.Repository) && !strings.HasSuffix(c.Repository, "/.") && !strings.HasSuffix(c.Repository, "/..") {
			return newHub(c, client)
		}
	case "gitlab":
		return newLab(c, client)
	}
	return nil, errors.New("invalid Git provider or repository")
}

// Bound SDK responses, including diff pages and raw blob requests.
type bounded struct{ http.RoundTripper }
type limitedBody struct {
	io.Reader
	io.Closer
}

func (t bounded) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(r)
	if err == nil {
		resp.Body = limitedBody{io.LimitReader(resp.Body, 8<<20), resp.Body}
	}
	return resp, err
}

func checked(sha string, files []File, count int) (Merge, error) {
	if !validSHA.MatchString(sha) || len(files) != count || count < 1 {
		return Merge{}, ErrMerge
	}
	seen := map[string]bool{}
	for _, f := range files {
		if !fs.ValidPath(f.Path) || seen[f.Path] {
			return Merge{}, ErrMerge
		}
		seen[f.Path] = true
	}
	return Merge{SHA: sha, Files: files}, nil
}

const maxFile = document.MaxFile

func Parse(raw []byte) (document.Document, error) {
	if len(raw) > maxFile {
		return document.Document{}, ErrFile
	}
	d, err := document.Parse(string(raw))
	if err == nil {
		err = d.Normalize(true)
	}
	return d, err
}
