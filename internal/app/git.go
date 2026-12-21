package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/karma-git/stackbyline/internal/articlecheck"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/gitpublish"
	"github.com/karma-git/stackbyline/internal/store/db"
)

type gitConnection struct {
	gitpublish.Config
	gitpublish.Provider
}

type gitPublishing struct {
	connections map[string]*gitConnection
}

func (c *Config) loadGit(raw string) error {
	var entries []gitpublish.Config
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&entries) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid GIT_CONNECTIONS")
	}
	g := &gitPublishing{connections: map[string]*gitConnection{}}
	for _, cfg := range entries {
		if cfg.Validation != "" && cfg.Validation != articlecheck.Version {
			return errors.New("unknown Git article validation version")
		}
		if cfg.Disabled {
			continue
		}
		if g.connections[cfg.ID] != nil {
			return errors.New("duplicate Git connection ID")
		}
		provider, err := gitpublish.New(cfg)
		if err != nil {
			return err
		}
		g.connections[cfg.ID] = &gitConnection{cfg, provider}
	}
	if len(g.connections) == 0 {
		return errors.New("ENABLE_GIT requires an active connection in GIT_CONNECTIONS")
	}
	if c.Demo {
		return errors.New("Git publishing is disabled in passwordless demo mode")
	}
	c.git = g
	return nil
}

type gitRef struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Path       string `json:"path"`
	SHA        string `json:"sha"`
	Language   string `json:"language"`
	Length     int    `json:"length"`
	Hash       string `json:"hash"`
	Validation string `json:"validation,omitempty"`
}

type revision struct {
	document.Document
	Git *gitRef `json:"git,omitempty"`
}

var gitUnavailable = problem{503, "Git article temporarily unavailable"}

func (s *server) connection(ref *gitRef) *gitConnection {
	if s.git == nil {
		return nil
	}
	conn := s.git.connections[ref.ID]
	if conn == nil || conn.Source() != ref.Source || !conn.Includes(ref.Path) {
		return nil
	}
	return conn
}

func (s *server) gitBody(ctx context.Context, ref *gitRef) (string, error) {
	conn := s.connection(ref)
	if conn == nil {
		return "", gitUnavailable
	}
	raw, err := conn.Read(ctx, ref.SHA, ref.Path)
	if err != nil {
		return "", gitUnavailable
	}
	var d document.Document
	switch ref.Validation {
	case "":
		d, err = gitpublish.Parse(raw)
	case articlecheck.Version:
		var invalid *articlecheck.Diagnostic
		d, invalid = articlecheck.ParseV1(ref.Path, raw)
		if invalid != nil {
			return "", gitUnavailable
		}
	default:
		return "", gitUnavailable
	}
	if err != nil || docHash(d) != ref.Hash {
		return "", gitUnavailable
	}
	return d.Body, nil
}

func docHash(d document.Document) string {
	data, _ := json.Marshal(d)
	return digest(string(data))
}

// An explicitly disabled source stays inaccessible even when its HTML exists.
// Only the offline backfill may recover a missing pre-migration snapshot.
func (s *server) checkGitHTML(ref *gitRef, ready bool) error {
	if ref != nil && (!ready || s.connection(ref) == nil) {
		return gitUnavailable
	}
	return nil
}

func (s *server) gitHook(w http.ResponseWriter, r *http.Request) {
	conn := s.git.connections[r.PathValue("connection")]
	if conn == nil {
		fail(w, missing)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		fail(w, bad)
		return
	}
	n, err := conn.Event(r.Header, b)
	if err != nil {
		fail(w, forbidden)
		return
	}
	if n <= 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err = s.importMerge(r.Context(), w, conn, n); err != nil {
		fail(w, err)
	}
}

func (s *server) gitRetry(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	conn := s.git.connections[r.PathValue("connection")]
	n := number(r.PathValue("number"))
	if conn == nil || n < 1 {
		return missing
	}
	return s.importMerge(r.Context(), w, conn, n)
}

type importResult struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Slug      string `json:"slug,omitempty"`
	Version   int    `json:"version,omitempty"`
	Code      string `json:"code,omitempty"`
	Line      int    `json:"line,omitempty"`
	Column    int    `json:"column,omitempty"`
	Hint      string `json:"hint,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

func (s *server) importMerge(ctx context.Context, w http.ResponseWriter, conn *gitConnection, n int64) error {
	// Both entry points have authenticated the caller. A provider can close
	// its socket before the last file finishes. Keep a bounded synchronous job.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	merge, err := conn.Merged(ctx, n)
	if err != nil {
		return problem{502, "Could not verify merged request and complete file list"}
	}
	results := []importResult{}
	retry := false
	for _, f := range merge.Files {
		if !conn.Includes(f.Path) && !conn.Includes(f.Previous) {
			continue
		}
		result := importResult{Path: f.Path}
		if f.Removed || f.Previous != "" {
			if !conn.Includes(f.Path) {
				result.Path = f.Previous
			}
			result.Status = "manual review required for deletion or rename"
		} else if ctx.Err() != nil {
			result.Status = gitUnavailable.message
			retry = true
		} else if err = s.importFile(ctx, conn, n, merge.SHA, &result); err != nil {
			result.Status = "import failed; retry this merge"
			var p problem
			if errors.As(err, &p) {
				result.Status = p.message
				retry = retry || p.code >= 500
			} else {
				retry = true
			}
		}
		result.guidance()
		results = append(results, result)
	}
	if err := s.recordFailures(ctx, conn, n, merge.SHA, results); err != nil {
		log.Printf("could not save Git import failures for connection %q, request %d", conn.ID, n)
		retry = true
	}
	if retry {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	return reply(w, object{"sha": merge.SHA, "files": results})
}
