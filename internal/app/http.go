package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/web"
)

type server struct {
	downloads chan struct{}
	uploads   chan struct{}
	brand     publicBrand
	Config
	pool   *pgxpool.Pool
	q      *db.Queries
	logins []loginOption
}
type object = map[string]any
type problem struct {
	code    int
	message string
}

func (p problem) Error() string { return p.message }

var (
	bad       = problem{400, "Invalid request"}
	forbidden = problem{403, "Access denied"}
	missing   = problem{404, "Not found"}
	conflict  = problem{409, "This version has changed. Export your work before reloading."}
)

type endpoint func(http.ResponseWriter, *http.Request, db.User) error

func reply(w http.ResponseWriter, data any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(data)
}
func decode(r *http.Request, out any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return bad
	}
	return nil
}
func number(s string) int64    { v, _ := strconv.ParseInt(s, 10, 64); return v }
func id(r *http.Request) int64 { return number(r.PathValue("id")) }
func (s *server) handle(fn endpoint, private bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		if r.Method != "GET" && r.Method != "HEAD" {
			// A custom header forces cross-origin requests through preflight. There is no CORS grant.
			if r.Header.Get("X-Community") != "1" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != s.Origin) {
				fail(w, forbidden)
				return
			}
		}
		var u db.User
		if r.Header.Get("Authorization") != "" {
			var e error
			u, e = s.tokenUser(r)
			if e != nil {
				fail(w, e)
				return
			}
		} else if c, e := r.Cookie("session"); e == nil {
			u, e = s.q.SessionUser(ctx, digest(c.Value))
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				fail(w, e)
				return
			}
		}
		if private && u.ID == 0 {
			fail(w, problem{401, "Sign in to continue"})
			return
		}
		if s.publicInstance() && u.ID != 0 && r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/logout" {
			if e := s.limit(ctx, u.ID); e != nil {
				fail(w, e)
				return
			}
		}
		if err := fn(w, r, u); err != nil {
			fail(w, err)
		}
	}
}
func fail(w http.ResponseWriter, err error) {
	var p problem
	if errors.Is(err, pgx.ErrNoRows) {
		p = missing
	} else if !errors.As(err, &p) {
		log.Printf("request failed: %v", err)
		p = problem{500, "Request failed"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(p.code)
	_ = reply(w, object{"error": p.message})
}

func New(ctx context.Context, c Config, pool *pgxpool.Pool) (http.Handler, error) {
	if err := c.Brand.prepareTheme(); err != nil {
		return nil, err
	}
	s := &server{downloads: make(chan struct{}, 3), uploads: make(chan struct{}, 1), Config: c, pool: pool, q: db.New(pool), logins: []loginOption{}}
	if err := c.validateProviders(); err != nil {
		return nil, err
	}
	if c.publicInstance() && c.Demo {
		return nil, errors.New("demo mode cannot be public")
	}
	if err := os.MkdirAll(c.Media, 0700); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	// Complete discovery before pinning new issuers in the database.
	if !c.Demo {
		if err := s.setupOIDC(ctx, mux); err != nil {
			return nil, err
		}
	}
	if err := s.bind(ctx); err != nil {
		return nil, err
	}
	if c.importsEnabled() {
		mux.HandleFunc("POST /hooks/git/{connection}", s.gitHook)
		mux.HandleFunc("GET /api/git/imports", s.handle(s.gitHistory, true))
		mux.HandleFunc("POST /api/admin/git/{connection}/retry/{number}", s.handle(s.gitRetry, true))
	}
	if c.mirrorsEnabled() {
		mux.HandleFunc("GET /api/git/profiles", s.handle(s.gitProfiles, true))
		mux.HandleFunc("PUT /api/git/profiles", s.handle(s.saveGitProfile, true))
		mux.HandleFunc("GET /api/git/mirrors", s.handle(s.mirrorHistory, true))
		mux.HandleFunc("POST /api/admin/mirrors/{id}/retry", s.handle(s.retryMirror, true))
		mux.HandleFunc("GET /api/admin/mirrors/{connection}/reconcile", s.handle(s.reconcileMirrors, true))
		mux.HandleFunc("POST /api/admin/mirrors/{connection}/reconcile", s.handle(s.reconcileMirrors, true))
	}
	s.brand = registerBrand(mux, c.Brand)
	if c.MCP {
		mux.Handle("POST /mcp", s.mcpHandler())
	}
	if c.Demo {
		if err := s.seed(ctx); err != nil {
			return nil, err
		}
		mux.HandleFunc("POST /api/demo", s.handle(s.demo, false))
	}
	if c.PrivacyFile != "" {
		policy, err := os.ReadFile(c.PrivacyFile)
		if err != nil {
			return nil, err
		}
		if len(policy) == 0 {
			return nil, errors.New("empty privacy policy")
		}
		mux.HandleFunc("GET /privacy", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Del("X-Robots-Tag")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(policy)
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if pool.Ping(ctx) != nil {
			w.WriteHeader(503)
		}
	})
	features := c.features()
	mux.HandleFunc("GET /api/me", s.handle(func(w http.ResponseWriter, r *http.Request, u db.User) error {
		var user struct {
			db.User
			Avatar *string `json:"avatar,omitempty"`
		}
		user.User = u
		if u.ID != 0 {
			if err := s.pool.QueryRow(r.Context(), "SELECT (SELECT path FROM avatars WHERE user_id=$1)", u.ID).Scan(&user.Avatar); err != nil {
				return err
			}
		}
		imports, err := s.importConnections(r.Context(), u)
		if err != nil {
			return err
		}
		return reply(w, object{
			"user": user, "logins": s.logins, "features": features,
			"brand": s.brand, "privacy": s.PrivacyFile != "",
			"git_imports": len(imports) != 0,
			// Preserve the original session keys for existing clients.
			"demo": features["demo"], "ranking": features["ranking"], "public": features["public_read"],
			"translation": features["translation"], "speech": features["speech"],
		})
	}, false))
	for pattern, fn := range map[string]endpoint{
		"POST /api/logout": s.logout, "PUT /api/me": s.editProfile,
		"PUT /api/me/avatar": s.editAvatar, "DELETE /api/me/avatar": s.editAvatar,
		"GET /api/avatars/{asset}": s.avatar,
		"GET /api/articles":        s.feed, "GET /api/articles/{slug}": s.article,
		"POST /api/articles": s.save, "PUT /api/articles/{slug}": s.save,
		"GET /api/articles/{slug}/export": s.export, "POST /api/import": s.importMD, "POST /api/preview": s.preview,
		"POST /api/media": s.upload,
		"GET /api/topics": s.topics, "GET /api/people": s.people, "GET /api/people/{id}": s.profile,
		"PUT /api/articles/{id}/bookmark": s.react, "POST /api/articles/{id}/archive": s.archive,
		"GET /api/audit":  s.audit,
		"GET /api/tokens": s.tokens, "POST /api/tokens": s.tokens, "DELETE /api/tokens/{id}": s.tokens,
	} {
		mux.HandleFunc(pattern, s.handle(fn, true))
	}
	mux.HandleFunc("GET /media/{asset}", s.handle(s.media, !c.Public))
	if c.Social {
		mux.HandleFunc("PUT /api/follow", s.handle(s.follow, true))
		mux.HandleFunc("PUT /api/articles/{id}/vote", s.handle(s.react, true))
	}
	if c.Endorsements {
		mux.HandleFunc("PUT /api/endorse", s.handle(s.endorse, true))
	}
	if c.Comments {
		mux.HandleFunc("POST /api/articles/{id}/comments", s.handle(s.comment, true))
		mux.HandleFunc("DELETE /api/comments/{id}", s.handle(s.removeComment, true))
	}
	if c.Reader {
		mux.HandleFunc("GET /api/reader", s.handle(s.reader, !c.Public))
		mux.HandleFunc("GET /api/reader/{slug}", s.handle(s.reader, !c.Public))
	}
	if c.Speech != nil {
		mux.HandleFunc("GET /api/articles/{slug}/speech", s.handle(s.listTracks, true))
		mux.HandleFunc("POST /api/articles/{slug}/speech", s.handle(s.queueSpeech, true))
		mux.HandleFunc("GET /audio/{asset}", s.handle(s.audio, !c.Public))
	}
	if c.translationsEnabled() {
		mux.HandleFunc("GET /api/translations", s.handle(s.reviews, true))
		mux.HandleFunc("GET /api/articles/{slug}/translation", s.handle(s.review, true))
		mux.HandleFunc("PUT /api/articles/{slug}/translation", s.handle(s.uploadTranslation, true))
		if c.Translator != nil {
			mux.HandleFunc("POST /api/articles/{slug}/translation", s.handle(s.changeTranslation(false), true))
		}
		mux.HandleFunc("POST /api/articles/{slug}/translation/approve", s.handle(s.changeTranslation(true), true))
	}
	if c.JobsEnabled() {
		mux.HandleFunc("GET /api/jobs/metrics", s.handle(s.jobMetrics, true))
	}
	files := web.Files()
	if err := s.registerDocs(mux, files); err != nil {
		return nil, err
	}
	assets := http.FileServerFS(files)
	mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public,max-age=31536000,immutable")
		assets.ServeHTTP(w, r)
	})
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, errors.New("missing React bundle, run npm --prefix web run build first")
	}
	if c.AssetOrigin != "" {
		index = bytes.ReplaceAll(index, []byte(`="/assets/`), []byte(`="`+c.AssetOrigin+"/assets/"))
	}
	index = s.brand.index(index)
	// Register only real SPA locations. A catch-all GET would turn a disabled
	// API into the React shell, or an incorrect 405 for a disabled write.
	spa := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	}
	for _, path := range []string{"/write", "/edit/{slug}", "/topics", "/topic/{tag}", "/people", "/people/{id}", "/search", "/drafts", "/saved", "/audit", "/tokens"} {
		mux.HandleFunc("GET "+path, spa)
	}
	if c.git != nil {
		mux.HandleFunc("GET /git-imports", spa)
	}
	if c.translationsEnabled() {
		mux.HandleFunc("GET /translations", spa)
		mux.HandleFunc("GET /translations/{slug}", spa)
	}
	if c.Public {
		mux.HandleFunc("GET /sign-in", s.handle(s.accessPage, false))
		mux.HandleFunc("GET /sign-up", s.handle(s.accessPage, false))
		mux.HandleFunc("GET /{$}", s.handle(s.publicView(index), false))
		mux.HandleFunc("GET /article/{slug}", s.handle(s.publicView(index), false))
		mux.HandleFunc("GET /feed.xml", s.handle(s.rss, false))
	} else {
		mux.HandleFunc("GET /{$}", spa)
		mux.HandleFunc("GET /article/{slug}", spa)
	}
	var gate *tunnelLimits
	if c.BehindTunnel {
		gate = newTunnelLimits()
	}
	policy := c.contentSecurityPolicy()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if gate != nil && !gate.allow(r) {
			w.Header().Set("Retry-After", "10")
			fail(w, problem{429, "Too many requests. Try again shortly."})
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", policy)
		mux.ServeHTTP(w, r)
	}), nil
}

func (c Config) contentSecurityPolicy() string {
	policy := "default-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"
	if c.Gravatar {
		policy = strings.Replace(policy, "connect-src 'self'", "connect-src 'self' https://gravatar.com/avatar/", 1)
	}
	if c.AssetOrigin != "" {
		policy = strings.Replace(policy, "style-src 'self'", "style-src 'self' "+c.AssetOrigin, 1)
		policy = strings.Replace(policy, "font-src 'self'", "font-src 'self' "+c.AssetOrigin, 1)
		policy += "; script-src 'self' " + c.AssetOrigin
	}
	return policy
}
