// Package gitpublish reads merged changes. Providers never write to repositories.
package gitpublish

import (
	"context"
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

type Config struct {
	ID         string `json:"id"`
	Provider   string `json:"provider"`
	Project    int64  `json:"project"`
	Repository string `json:"repository"` // GitHub owner/name
	Branch     string `json:"branch"`
	Directory  string `json:"directory"`
	Author     int64  `json:"author"`
	Secret     string `json:"secret"`
	Token      string `json:"token"`
	Disabled   bool   `json:"disabled"`
	Validation string `json:"validation,omitempty"`
}

type File struct {
	Path, Previous string
	Removed        bool
}
type Merge struct {
	SHA   string
	Files []File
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
	return fmt.Sprintf("%s:%s:%d", c.ID, c.Provider, c.Project)
}
func (c Config) Includes(path string) bool {
	return fs.ValidPath(path) && strings.HasPrefix(path, c.Directory+"/") && strings.HasSuffix(path, ".md") && !strings.ContainsAny(path, "\\\x00")
}
func New(c Config) (Provider, error) {
	if !validID.MatchString(c.ID) || c.Project <= 0 || c.Author <= 0 || len(c.Secret) < 16 || c.Token == "" || c.Branch == "" || !fs.ValidPath(c.Directory) || c.Directory == "." {
		return nil, errors.New("invalid Git publishing connection")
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
	return Merge{sha, files}, nil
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
