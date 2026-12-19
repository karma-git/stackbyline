package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/karma-git/stackbyline/internal/articlecache"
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
	cache       *articlecache.Cache
}

func (c *Config) loadGit() error {
	raw := os.Getenv("GIT_CONNECTIONS")
	if raw == "" {
		return nil
	}
	var entries []gitpublish.Config
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&entries) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid GIT_CONNECTIONS")
	}
	g := &gitPublishing{connections: map[string]*gitConnection{}}
	for _, cfg := range entries {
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
		return nil
	}
	if c.Demo {
		return errors.New("Git publishing is disabled in passwordless demo mode")
	}
	cache := articlecache.Config{Provider: os.Getenv("GIT_CACHE_PROVIDER"), RedisURL: os.Getenv("GIT_CACHE_REDIS_URL"), Namespace: c.Origin}
	var err error
	if ttl := os.Getenv("GIT_CACHE_TTL"); ttl != "" {
		cache.TTL, err = time.ParseDuration(ttl)
		if err != nil || cache.TTL < time.Second {
			return errors.New("invalid GIT_CACHE_TTL")
		}
	}
	if budget := os.Getenv("GIT_CACHE_BYTES"); budget != "" {
		cache.MaxBytes, err = strconv.Atoi(budget)
		if err != nil || cache.MaxBytes < 1 {
			return errors.New("invalid GIT_CACHE_BYTES")
		}
	}
	g.cache, err = articlecache.New(cache)
	if err == nil {
		c.git = g
	}
	return err
}

func (c Config) Close() {
	if c.git != nil {
		_ = c.git.cache.Close()
	}
}

type gitRef struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Path     string `json:"path"`
	SHA      string `json:"sha"`
	Language string `json:"language"`
	Length   int    `json:"length"`
	Hash     string `json:"hash"`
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
	d, err := gitpublish.Parse(raw)
	if err != nil || docHash(d) != ref.Hash {
		return "", gitUnavailable
	}
	return d.Body, nil
}

func docHash(d document.Document) string {
	data, _ := json.Marshal(d)
	return digest(string(data))
}

func (s *server) gitHTML(ctx context.Context, ref *gitRef) (string, error) {
	if s.connection(ref) == nil {
		return "", gitUnavailable
	}
	src := articlecache.Source{Repository: ref.Source, Path: ref.Path, Commit: ref.SHA, Language: ref.Language}
	return s.git.cache.HTML(ctx, src, func(ctx context.Context, _ articlecache.Source) (string, error) {
		return s.gitBody(ctx, ref)
	})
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
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err = s.importMerge(ctx, w, conn, n); err != nil {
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
	Path    string `json:"path"`
	Status  string `json:"status"`
	Slug    string `json:"slug,omitempty"`
	Version int    `json:"version,omitempty"`
}

func (s *server) importMerge(ctx context.Context, w http.ResponseWriter, conn *gitConnection, n int64) error {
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
			result.Status = "manual review required for deletion or rename"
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
		results = append(results, result)
	}
	if retry {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	return reply(w, object{"sha": merge.SHA, "files": results})
}
