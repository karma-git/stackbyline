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
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/karma-git/stackbyline/internal/speech"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
	"github.com/karma-git/stackbyline/web"
)

type Config struct {
	git                                                                             *gitPublishing
	store                                                                           objectStore
	MediaQuota, AuthorQuota                                                         int64
	AssetOrigin                                                                     string
	BehindTunnel                                                                    bool
	GoogleClientID, GoogleSecret, GitHubClientID, GitHubSecret, DexMigrationIssuer  string
	OktaIssuer, OktaClientID, OktaSecret, OktaGroup, OktaAdminSubject               string
	TelegramClientID, TelegramSecret                                                string
	Speech                                                                          speech.SpeechSynthesizer
	Voices                                                                          map[string]string
	Translator                                                                      translation.Translator
	NATS, Process                                                                   string
	Brand                                                                           BrandConfig
	PrivacyFile                                                                     string
	Addr, Origin, Media, Issuer, ClientID, Secret, Group, AdminSubject, DefaultRole string
	Demo, Ranking, Public, MCP                                                      bool
}

func ConfigFromEnv() (Config, error) {
	get := os.Getenv
	c := Config{
		Brand: BrandConfig{Name: get("BRAND_NAME"), Logo: get("BRAND_LOGO"), Favicon: get("BRAND_FAVICON"), Accent: get("BRAND_ACCENT")},
		MCP:   get("ENABLE_MCP") == "true", Addr: get("LISTEN"), Origin: strings.TrimSuffix(get("BASE_URL"), "/"),
		PrivacyFile: get("PRIVACY_POLICY_FILE"),
		Media:       get("MEDIA_DIR"), Public: get("PUBLIC_READ") == "true", Demo: get("DEMO") == "true",
		Ranking: get("ENABLE_RANKING") == "true", DefaultRole: get("DEFAULT_ROLE"),
	}
	var storageErr error
	c.store, storageErr = loadR2()
	if storageErr != nil {
		return c, storageErr
	}
	for name, ptr := range map[string]*int64{"MEDIA_QUOTA_BYTES": &c.MediaQuota, "AUTHOR_QUOTA_BYTES": &c.AuthorQuota} {
		if value := get(name); value != "" {
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 1 {
				return c, errors.New("invalid " + name)
			}
			*ptr = n
		}
	}
	c.BehindTunnel = get("BEHIND_CLOUDFLARE_TUNNEL") == "true"
	if origin := get("ASSET_ORIGIN"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || strings.ContainsAny(u.Host, ";'\" ") {
			return c, errors.New("invalid ASSET_ORIGIN")
		}
		c.AssetOrigin = origin
	}
	if err := c.loadProviders(get); err != nil {
		return c, err
	}
	c.Process = get("RELAY_PROCESS")
	if c.Process != "" && c.Process != "all" && c.Process != "worker" && c.Process != "web" {
		return c, errors.New("RELAY_PROCESS must be all, web or worker")
	}
	if get("ENABLE_TRANSLATION") == "true" {
		tr, e := translation.New(get("TRANSLATION_URL"), get("TRANSLATION_MODEL"), get("TRANSLATION_API_KEY"))
		if e != nil {
			return c, e
		}
		c.Translator = tr
	}
	if get("ENABLE_SPEECH") == "true" {
		if get("SPEECH_PROVIDER") != "elevenlabs" {
			return c, errors.New("set SPEECH_PROVIDER to elevenlabs")
		}
		c.Voices = map[string]string{"ru": get("SPEECH_VOICE_RU"), "en": get("SPEECH_VOICE_EN")}
		if !speech.ValidVoice(c.Voices["ru"]) || !speech.ValidVoice(c.Voices["en"]) {
			return c, errors.New("set valid SPEECH_VOICE_RU and SPEECH_VOICE_EN")
		}
		provider, e := speech.NewElevenLabs(get("ELEVENLABS_API_KEY"))
		if e != nil {
			return c, e
		}
		c.Speech = provider
	}
	if c.Translator != nil || c.Speech != nil {
		c.NATS = get("NATS_URL")
		if c.NATS == "" {
			return c, errors.New("configure NATS_URL for jobs")
		}
	} else if c.Process == "worker" {
		return c, errors.New("no providers configured for worker")
	}
	if c.Addr == "" {
		c.Addr = ":3000"
	}
	if c.Media == "" {
		c.Media = "data"
	}
	if c.DefaultRole == "" {
		c.DefaultRole = "author"
		if c.Public {
			c.DefaultRole = "member"
		}
	}
	if c.DefaultRole != "member" && c.DefaultRole != "author" {
		return c, errors.New("DEFAULT_ROLE must be author or member")
	}
	u, err := url.Parse(c.Origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return c, errors.New("BASE_URL must be an origin")
	}
	if c.Demo {
		if c.Public || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") || u.Scheme != "http" {
			return c, errors.New("demo requires a dedicated local HTTP origin and no OIDC")
		}
	} else if u.Scheme != "https" {
		return c, errors.New("set HTTPS BASE_URL")
	}
	if err := c.validateProviders(); err != nil {
		return c, err
	}
	if err = c.loadGit(); err != nil {
		return c, err
	}
	return c, nil
}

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
		if s.Public && u.ID != 0 && r.Method != "GET" && r.Method != "HEAD" && r.URL.Path != "/api/logout" {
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
	s := &server{downloads: make(chan struct{}, 3), uploads: make(chan struct{}, 1), Config: c, pool: pool, q: db.New(pool), logins: []loginOption{}}
	if err := c.validateProviders(); err != nil {
		return nil, err
	}
	if c.Public && c.Demo {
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
	if c.git != nil {
		mux.HandleFunc("POST /hooks/git/{connection}", s.gitHook)
		mux.HandleFunc("GET /api/git/imports", s.handle(s.gitHistory, true))
		mux.HandleFunc("POST /api/admin/git/{connection}/retry/{number}", s.handle(s.gitRetry, true))
	}
	s.brand = registerBrand(mux, c.Brand)
	mux.HandleFunc("GET /mcp", http.NotFound)
	if c.MCP {
		mux.Handle("POST /mcp", s.mcpHandler())
	} else {
		mux.HandleFunc("POST /mcp", http.NotFound)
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
		return reply(w, object{
			"user": user, "logins": s.logins, "demo": s.Demo, "ranking": s.Ranking, "public": s.Public,
			"brand": s.brand, "privacy": s.PrivacyFile != "",
			"translation": s.Translator != nil, "speech": s.Speech != nil,
			"git_imports": len(s.importConnections(u)) != 0,
		})
	}, false))
	for pattern, fn := range map[string]endpoint{
		"POST /api/logout": s.logout, "PUT /api/me": s.editProfile,
		"PUT /api/me/avatar": s.editAvatar, "DELETE /api/me/avatar": s.editAvatar,
		"GET /api/avatars/{asset}": s.avatar,
		"GET /api/articles":        s.feed, "GET /api/articles/{slug}": s.article,
		"POST /api/articles": s.save, "PUT /api/articles/{slug}": s.save,
		"GET /api/articles/{slug}/export": s.export, "POST /api/import": s.importMD, "POST /api/preview": s.preview,
		"POST /api/media": s.upload, "GET /media/{asset}": s.media,
		"GET /api/topics": s.topics, "GET /api/people": s.people, "GET /api/people/{id}": s.profile,
		"PUT /api/follow": s.follow, "PUT /api/endorse": s.endorse,
		"PUT /api/articles/{id}/vote": s.react, "PUT /api/articles/{id}/bookmark": s.react,
		"POST /api/articles/{id}/comments": s.comment,
		"DELETE /api/comments/{id}":        s.removeComment, "POST /api/articles/{id}/archive": s.archive,
		"GET /api/audit":                                s.audit,
		"GET /api/articles/{slug}/speech":               s.listTracks,
		"POST /api/articles/{slug}/speech":              s.queueSpeech,
		"GET /audio/{asset}":                            s.audio,
		"GET /api/jobs/metrics":                         s.jobMetrics,
		"GET /api/translations":                         s.reviews,
		"GET /api/articles/{slug}/translation":          s.review,
		"POST /api/articles/{slug}/translation":         s.changeTranslation(false),
		"POST /api/articles/{slug}/translation/approve": s.changeTranslation(true),
		"GET /api/tokens":                               s.tokens, "POST /api/tokens": s.tokens, "DELETE /api/tokens/{id}": s.tokens,
	} {
		mux.HandleFunc(pattern, s.handle(fn, !(c.Public && (pattern == "GET /media/{asset}" || pattern == "GET /audio/{asset}"))))
	}
	mux.HandleFunc("GET /auth/", http.NotFound)
	mux.HandleFunc("GET /api/reader", s.handle(s.reader, !c.Public))
	mux.HandleFunc("GET /api/reader/{slug}", s.handle(s.reader, !c.Public))
	mux.HandleFunc("GET /api/", http.NotFound)
	files := web.Files()
	s.registerDocs(mux, files)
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
	if c.Public {
		mux.HandleFunc("GET /sign-in", s.handle(s.accessPage, false))
		mux.HandleFunc("GET /sign-up", s.handle(s.accessPage, false))
		mux.HandleFunc("GET /{$}", s.handle(s.publicView(index), false))
		mux.HandleFunc("GET /article/{slug}", s.handle(s.publicView(index), false))
		mux.HandleFunc("GET /feed.xml", s.handle(s.rss, false))
	} else {
		mux.HandleFunc("GET /feed.xml", http.NotFound)
	}
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	})
	gate := newTunnelLimits()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if c.BehindTunnel && !gate.allow(r) {
			w.Header().Set("Retry-After", "10")
			fail(w, problem{429, "Too many requests. Try again shortly."})
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		policy := "default-src 'self'; connect-src 'self' https://gravatar.com/avatar/; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'"
		if c.AssetOrigin != "" {
			policy = strings.Replace(policy, "style-src 'self'", "style-src 'self' "+c.AssetOrigin, 1)
			policy = strings.Replace(policy, "font-src 'self'", "font-src 'self' "+c.AssetOrigin, 1)
			policy += "; script-src 'self' " + c.AssetOrigin
		}
		w.Header().Set("Content-Security-Policy", policy)
		mux.ServeHTTP(w, r)
	}), nil
}
