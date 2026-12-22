package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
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
	mirrors     map[string]*mirrorConnection // keyed by the complete, immutable destination
}

func (c *Config) loadGit(raw string) error {
	entries, err := gitpublish.DecodeConnections(raw)
	if err != nil {
		return err
	}
	g := &gitPublishing{mirrors: map[string]*mirrorConnection{}}
	for _, cfg := range entries {
		if cfg.Validation != "" && cfg.Validation != articlecheck.Version {
			return errors.New("unknown Git article validation version")
		}
		if cfg.Disabled {
			continue
		}
		if cfg.Mode == "mirror" {
			client, err := gitpublish.NewMirror(cfg, http.DefaultTransport)
			if err != nil {
				return err
			}
			g.mirrors[mirrorTarget(cfg)] = &mirrorConnection{cfg, client}
			continue
		}
		provider, err := gitpublish.New(cfg)
		if err != nil {
			return err
		}
		if g.connections == nil {
			g.connections = map[string]*gitConnection{}
		}
		g.connections[cfg.ID] = &gitConnection{cfg, provider}
	}
	if c.Demo {
		return errors.New("Git publishing is disabled in passwordless demo mode")
	}
	if len(entries) == 0 {
		return errors.New("ENABLE_GIT requires connections in GIT_CONNECTIONS")
	}
	if len(g.connections)+len(g.mirrors) == 0 {
		// All configured destinations are paused.
		c.git = nil
		return nil
	}
	c.git = g
	return nil
}

func (c Config) importsEnabled() bool { return c.git != nil && c.git.connections != nil }
func (c Config) mirrorsEnabled() bool { return c.git != nil && len(c.git.mirrors) > 0 }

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

var (
	missingMRAuthor = problem{422, "GitLab did not return an MR author ID"}
	unknownMRAuthor = problem{422, "MR author has not signed in to Stackbyline"}
	deniedMRAuthor  = problem{403, "MR author needs the author or admin role"}
	foreignArticle  = problem{403, "Only the article author or an administrator can edit this article"}
)

// Keep the verified actor local to this delivery. Webhooks and retries share
// the same connection, but two simultaneous MRs can have different authors.
type importActor struct {
	id      int64
	subject string
}

func (s *server) mergeActor(ctx context.Context, c *gitConnection, merge gitpublish.Merge) (importActor, error) {
	if c.Author != gitpublish.MergeRequestAuthor {
		return importActor{id: int64(c.Author)}, nil
	}
	if merge.AuthorID <= 0 {
		return importActor{}, missingMRAuthor
	}
	actor := importActor{subject: strconv.FormatInt(merge.AuthorID, 10)}
	var role string
	err := s.pool.QueryRow(ctx, `SELECT u.id,u.role FROM identities i JOIN users u ON u.id=i.user_id
 WHERE i.issuer=$1 AND i.subject=$2`, c.IdentityIssuer, actor.subject).Scan(&actor.id, &role)
	if err == pgx.ErrNoRows {
		return actor, unknownMRAuthor
	}
	if err != nil {
		return actor, err
	}
	if role != "author" && role != "admin" {
		return actor, deniedMRAuthor
	}
	return actor, nil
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
	actor, actorErr := s.mergeActor(ctx, conn, merge)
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
		} else {
			err := actorErr
			if err == nil {
				err = s.importFile(ctx, conn, actor, n, merge.SHA, &result)
			}
			if err != nil {
				var p problem
				if errors.As(err, &p) {
					result.Status = p.message
					retry = retry || p.code >= 500
				} else {
					result.Status = "import failed; retry this merge"
					retry = true
				}
			}
		}
		result.guidance()
		results = append(results, result)
	}
	if err := s.recordFailures(ctx, conn, actor.id, n, merge.SHA, results); err != nil {
		log.Printf("could not save Git import failures for connection %q, request %d", conn.ID, n)
		retry = true
	}
	if retry {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	return reply(w, object{"sha": merge.SHA, "files": results})
}
