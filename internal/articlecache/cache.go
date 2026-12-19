// Package articlecache caches rendered Git documents, never access decisions.
// Callers must authorize each request and resolve the published revision first.
package articlecache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
	"github.com/redis/go-redis/v9"
)

// Source identifies an immutable file. Repository must include the provider
// and host, and Commit must be the full resolved SHA, never a branch name.
type Source struct {
	Repository, Path, Commit, Language string
}

type Config struct {
	Provider  string // empty or "memory", "redis"
	Namespace string // stable, unique per installation
	TTL       time.Duration
	MaxBytes  int // memory budget for keys and values
	RedisURL  string
}

type backend interface {
	get(context.Context, string) (string, bool)
	put(context.Context, string, string, time.Duration)
	close() error
}

type Cache struct {
	store     backend
	namespace string
	ttl       time.Duration
}

func New(cfg Config) (*Cache, error) {
	if cfg.Namespace == "" || cfg.TTL < 0 || cfg.MaxBytes < 0 {
		return nil, errors.New("invalid article cache configuration")
	}
	if cfg.TTL == 0 {
		cfg.TTL = time.Hour
	}
	c := &Cache{namespace: cfg.Namespace, ttl: cfg.TTL}
	switch cfg.Provider {
	case "", "memory":
		if cfg.MaxBytes == 0 {
			cfg.MaxBytes = 32 << 20
		}
		c.store = newMemory(cfg.MaxBytes)
	case "redis":
		opts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return nil, errors.New("invalid article cache Redis URL")
		}
		opts.MaxRetries = -1
		opts.ContextTimeoutEnabled = true
		opts.DialTimeout = 250 * time.Millisecond
		c.store = &redisStore{redis.NewClient(opts)}
	default:
		return nil, errors.New("unknown article cache provider")
	}
	return c, nil
}

func (c *Cache) Close() error { return c.store.close() }

// HTML loads the exact Markdown body on a miss. Cache outages must not
// prevent rendering. Errors and unrendered Markdown are never stored.
func (c *Cache) HTML(ctx context.Context, src Source, load func(context.Context, Source) (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(src.Commit) != 40 && len(src.Commit) != 64 {
		return "", errors.New("expected a full Git commit SHA")
	}
	if _, err := hex.DecodeString(src.Commit); err != nil {
		return "", errors.New("invalid Git commit SHA")
	}
	if src.Repository == "" || src.Path == "" || src.Language == "" || load == nil {
		return "", errors.New("incomplete Git article source")
	}
	data, err := json.Marshal([]string{c.namespace, src.Repository, src.Path, src.Commit, src.Language})
	if err != nil {
		return "", err
	}
	// Bump the key version when rendering or sanitization rules change.
	key := fmt.Sprintf("stackbyline:html:v1:%x", sha256.Sum256(data))
	if html, ok := c.store.get(ctx, key); ok {
		return html, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	body, err := load(ctx, src)
	if err != nil {
		return "", err
	}
	html, err := document.Render(body)
	if err != nil {
		return "", err
	}
	c.store.put(ctx, key, html, c.ttl)
	return html, nil
}

type redisStore struct{ client *redis.Client }

func (s *redisStore) get(ctx context.Context, k string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	v, err := s.client.Get(ctx, k).Result()
	return v, err == nil
}

func (s *redisStore) put(ctx context.Context, k, v string, ttl time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	_ = s.client.Set(ctx, k, v, ttl).Err()
}

func (s *redisStore) close() error { return s.client.Close() }
