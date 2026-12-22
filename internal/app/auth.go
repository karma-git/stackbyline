package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/store/db"
	"golang.org/x/oauth2"
)

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func token() string          { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }
func (s *server) cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: seconds, HttpOnly: true, Secure: !s.Demo, SameSite: http.SameSiteLaxMode})
}

const telegramIssuer = "https://oauth.telegram.org"

// Do not read credentials or contact discovery endpoints for disabled providers.
func (c *Config) loadProviders(get func(string) string) error {
	if get("ENABLE_GOOGLE") == "true" {
		c.GoogleClientID, c.GoogleSecret = get("GOOGLE_CLIENT_ID"), get("GOOGLE_CLIENT_SECRET")
		if c.GoogleClientID == "" || c.GoogleSecret == "" {
			return errors.New("set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET")
		}
	}
	if get("ENABLE_GITHUB") == "true" {
		c.GitHubClientID, c.GitHubSecret = get("GITHUB_CLIENT_ID"), get("GITHUB_CLIENT_SECRET")
		if c.GitHubClientID == "" || c.GitHubSecret == "" {
			return errors.New("set GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET")
		}
	}
	if c.GoogleClientID != "" || c.GitHubClientID != "" {
		c.DexMigrationIssuer = get("DEX_MIGRATION_ISSUER")
	}
	telegram := get("ENABLE_TELEGRAM") == "true"
	legacyTelegram := get("OIDC_ISSUER") == telegramIssuer && get("TELEGRAM_CLIENT_ID") == "" && get("TELEGRAM_CLIENT_SECRET") == ""
	if get("ENABLE_OIDC") == "true" || (telegram && legacyTelegram) {
		if get("OIDC_ISSUER") == telegramIssuer && !telegram {
			return errors.New("Telegram requires ENABLE_TELEGRAM=true")
		}
		c.Issuer, c.ClientID, c.Secret = get("OIDC_ISSUER"), get("OIDC_CLIENT_ID"), get("OIDC_CLIENT_SECRET")
		c.Group, c.AdminSubject = get("OIDC_GROUP"), get("ADMIN_SUBJECT")
		if !validIssuer(c.Issuer) || c.ClientID == "" || c.Secret == "" {
			return errors.New("set HTTPS OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET")
		}
	}
	if get("ENABLE_OKTA") == "true" {
		c.OktaIssuer, c.OktaClientID, c.OktaSecret = get("OKTA_ISSUER"), get("OKTA_CLIENT_ID"), get("OKTA_CLIENT_SECRET")
		c.OktaGroup, c.OktaAdminSubject = get("OKTA_GROUP"), get("OKTA_ADMIN_SUBJECT")
		if !validIssuer(c.OktaIssuer) || c.OktaClientID == "" || c.OktaSecret == "" {
			return errors.New("set HTTPS OKTA_ISSUER, OKTA_CLIENT_ID and OKTA_CLIENT_SECRET")
		}
	}
	if telegram {
		c.TelegramClientID, c.TelegramSecret = get("TELEGRAM_CLIENT_ID"), get("TELEGRAM_CLIENT_SECRET")
		if !legacyTelegram && (c.TelegramClientID == "" || c.TelegramSecret == "") {
			return errors.New("set TELEGRAM_CLIENT_ID and TELEGRAM_CLIENT_SECRET")
		}
	}
	return nil
}

func validIssuer(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func (c Config) validateProviders() error {
	if c.GoogleClientID != "" || c.GitHubClientID != "" {
		if !c.Public || c.Demo || c.Group != "" || c.OktaGroup != "" {
			return errors.New("direct Google and GitHub login require PUBLIC_READ=true, no demo and no group restrictions")
		}
		if dex := c.DexMigrationIssuer; dex != "" && (!validIssuer(dex) ||
			(c.Issuer != "" && c.Issuer != dex) || dex == googleIssuer || dex == githubIssuer || dex == telegramIssuer) {
			return errors.New("DEX_MIGRATION_ISSUER must be the previous Dex issuer")
		}
	}
	if c.GoogleClientID != "" && (c.Issuer == googleIssuer || c.OktaIssuer == googleIssuer) {
		return errors.New("Google is already configured as an OIDC issuer")
	}
	if c.Demo && (c.Issuer != "" || c.OktaIssuer != "" || c.TelegramClientID != "") {
		return errors.New("demo requires all login providers disabled")
	}
	if c.OktaIssuer != "" && (c.OktaIssuer == c.Issuer || c.OktaIssuer == telegramIssuer) {
		return errors.New("Okta requires a distinct issuer")
	}

	if c.TelegramClientID == "" && c.TelegramSecret == "" && c.Issuer != telegramIssuer {
		return nil
	}
	if !c.Public || c.Demo || c.Group != "" || c.OktaGroup != "" {
		return errors.New("Telegram login requires PUBLIC_READ=true, no demo and no group restrictions")
	}
	if (c.TelegramClientID == "") != (c.TelegramSecret == "") {
		return errors.New("set both TELEGRAM_CLIENT_ID and TELEGRAM_CLIENT_SECRET")
	}
	if c.Issuer == telegramIssuer && c.TelegramClientID != "" {
		return errors.New("Telegram is already the primary OIDC provider")
	}
	return nil
}

type loginOption struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type loginProvider struct {
	*server
	issuer              string
	provider            *oidc.Provider
	oauth               oauth2.Config
	verifier            *oidc.IDTokenVerifier
	telegram            bool
	connector           string
	group, adminSubject string
}

func (s *server) setupOIDC(ctx context.Context, mux *http.ServeMux) error {
	for _, cfg := range []struct{ issuer, id, secret, group, admin, prefix, label string }{
		{s.Issuer, s.ClientID, s.Secret, s.Group, s.AdminSubject, "/auth", "Sign in with SSO"},
		{s.OktaIssuer, s.OktaClientID, s.OktaSecret, s.OktaGroup, s.OktaAdminSubject, "/auth/okta", "Sign in with Okta"},
	} {
		if cfg.issuer == "" || cfg.issuer == telegramIssuer {
			continue
		}
		discovery, cancel := context.WithTimeout(ctx, 15*time.Second)
		p, err := oidc.NewProvider(discovery, cfg.issuer)
		cancel()
		if err != nil {
			return err
		}
		scopes := []string{oidc.ScopeOpenID}
		if !s.publicInstance() {
			scopes = append(scopes, "profile")
		} else if cfg.prefix == "/auth" {
			cfg.label = "Continue with SSO"
		}
		if cfg.group != "" {
			scopes = append(scopes, "groups")
		}
		provider := loginProvider{
			server: s, group: cfg.group, adminSubject: cfg.admin, issuer: cfg.issuer, provider: p,
			oauth:    oauth2.Config{Endpoint: p.Endpoint(), ClientID: cfg.id, ClientSecret: cfg.secret, Scopes: scopes},
			verifier: p.Verifier(&oidc.Config{ClientID: cfg.id}),
		}
		provider.register(mux, cfg.prefix, cfg.label)
	}
	s.registerDirect(ctx, mux)
	prefix, id, secret := "/auth/telegram", s.TelegramClientID, s.TelegramSecret
	if s.Issuer == telegramIssuer {
		prefix, id, secret = "/auth", s.ClientID, s.Secret
	}
	if id != "" {
		// Fixed endpoints allow the primary provider to start even when Telegram is offline.
		keys := oidc.NewRemoteKeySet(ctx, telegramIssuer+"/.well-known/jwks.json")
		provider := loginProvider{
			server: s, telegram: true,
			oauth: oauth2.Config{
				Endpoint: oauth2.Endpoint{
					AuthURL:   telegramIssuer + "/auth",
					TokenURL:  telegramIssuer + "/token",
					AuthStyle: oauth2.AuthStyleInHeader,
				},
				ClientID: id, ClientSecret: secret, Scopes: []string{oidc.ScopeOpenID},
			},
			verifier: oidc.NewVerifier(telegramIssuer, keys, &oidc.Config{
				ClientID: id, SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256, oidc.EdDSA},
			}),
		}
		if s.Issuer == telegramIssuer {
			provider.adminSubject = s.AdminSubject
		}
		provider.register(mux, prefix, "Continue with Telegram")
	}
	return nil
}

func (s *loginProvider) register(mux *http.ServeMux, prefix, label string) {
	s.oauth.RedirectURL = s.Origin + prefix + "/callback"
	s.logins = append(s.logins, loginOption{Path: prefix + "/login", Label: label})
	mux.HandleFunc("GET "+prefix+"/login", s.handle(s.login, false))
	mux.HandleFunc("GET "+prefix+"/callback", s.handle(s.callback, false))
}

// Bind each one-time attempt to the provider that initiated it.
func (s *loginProvider) attemptHash(r *http.Request, state string) string {
	if strings.HasPrefix(state, gitProfilePrefix) {
		session, err := r.Cookie("session")
		if err != nil {
			return ""
		}
		state += "|" + session.Value
	}
	return digest(s.oauth.RedirectURL + "|" + state)
}

var authorDestination = regexp.MustCompile("^/(edit|translations)/[a-z0-9-]{1,90}$")
var errRegistrationRequired = errors.New("registration required")

func (c Config) allowAuthorDestination(path string) bool {
	return authorDestination.MatchString(path) && (c.Translator != nil || strings.HasPrefix(path, "/edit/"))
}

// The full state, including the intent, is hashed into the single-use
// login_attempts row. Never accept a change of intent on the callback.
const signupPrefix = "signup."

func (s *loginProvider) login(w http.ResponseWriter, r *http.Request, u db.User) error {
	state, nonce, verifier := token(), token(), oauth2.GenerateVerifier()
	config := s.oauth
	if r.URL.Query().Get("intent") == "git" {
		if !canMirror(u) || !s.mirrorIssuer(s.issuer) {
			return forbidden
		}
		state = gitProfilePrefix + state
		config.Scopes = slices.Clone(config.Scopes)
		if !slices.Contains(config.Scopes, "profile") {
			config.Scopes = append(config.Scopes, "profile")
		}
		config.Scopes = append(config.Scopes, "email")
	} else if s.Public && r.URL.Query().Get("intent") == "signup" {
		state = signupPrefix + state
	}
	if _, err := s.pool.Exec(r.Context(), "DELETE FROM login_attempts WHERE expires_at<=now()"); err != nil {
		return err
	}
	err := s.q.StartLogin(r.Context(), db.StartLoginParams{Hash: s.attemptHash(r, state), Verifier: verifier, Nonce: nonce})
	if err != nil {
		return err
	}
	s.cookie(w, "state", state, 600)
	target := r.URL.Query().Get("return_to")
	if s.allowAuthorDestination(target) {
		s.cookie(w, "author_path", target, 600)
	} else {
		s.cookie(w, "author_path", "", -1)
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
	if s.connector != "github" {
		opts = append(opts, oidc.Nonce(nonce))
	}
	http.Redirect(w, r, config.AuthCodeURL(state, opts...), http.StatusFound)
	return nil
}
func createAccount(ctx context.Context, tx pgx.Tx, name, role string) (int64, error) {
	var uid int64
	err := tx.QueryRow(ctx, "INSERT INTO users(name,role) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING id", name, role).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.New(tx).AddUser(ctx, db.AddUserParams{Name: "Engineer-" + token()[:12], Role: role})
	}
	return uid, err
}

type identity struct {
	Issuer, Subject, Name string
	idToken               *oidc.IDToken
}

func (s *loginProvider) identify(ctx context.Context, tok *oauth2.Token, nonce string) (identity, error) {
	if s.connector == "github" {
		return githubIdentity(ctx, tok)
	}
	raw, _ := tok.Extra("id_token").(string)
	t, err := s.verifier.Verify(ctx, raw)
	// Telegram may omit nonce in the code flow. State and S256 PKCE are
	// mandatory for all providers. Reject any mismatched nonce.
	if err != nil || t.Subject == "" || (t.Nonce != nonce && !(s.telegram && t.Nonce == "")) {
		return identity{}, forbidden
	}
	var claims struct {
		Name   string
		Groups []string
	}
	if t.Claims(&claims) != nil || s.group != "" && !slices.Contains(claims.Groups, s.group) {
		return identity{}, forbidden
	}
	issuer := t.Issuer
	if s.connector == "google" {
		issuer = googleIssuer
	}
	return identity{Issuer: issuer, Subject: t.Subject, Name: claims.Name, idToken: t}, nil
}

func (s *loginProvider) callback(w http.ResponseWriter, r *http.Request, u db.User) error {
	ctx := r.Context()
	state, err := r.Cookie("state")
	if err != nil || state.Value == "" || state.Value != r.URL.Query().Get("state") {
		return forbidden
	}
	s.cookie(w, "state", "", -1)
	a, err := s.q.FinishLogin(ctx, s.attemptHash(r, state.Value))
	if err != nil {
		return forbidden
	}
	tok, err := s.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return forbidden
	}
	t, err := s.identify(ctx, tok, a.Nonce)
	if err != nil {
		return forbidden
	}
	if strings.HasPrefix(state.Value, gitProfilePrefix) {
		return s.collectGitProfile(w, r, u, t, tok)
	}
	var uid int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		ids := []db.IdentityUserParams{{Issuer: t.Issuer, Subject: t.Subject}}
		if s.connector != "" && s.DexMigrationIssuer != "" {
			ids = append(ids, db.IdentityUserParams{Issuer: s.DexMigrationIssuer, Subject: dexSubject(t.Subject, s.connector)})
		}
		var missing []db.IdentityUserParams
		for _, id := range ids {
			if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", id.Issuer+id.Subject); e != nil {
				return e
			}
			existing, e := q.IdentityUser(ctx, id)
			if errors.Is(e, pgx.ErrNoRows) {
				// Keep the Dex route consistent during a phased cutover. Once Dex
				// is disabled, only look up old links, never create new ones.
				if id.Issuer == t.Issuer || id.Issuer == s.Issuer {
					missing = append(missing, id)
				}
				continue
			}
			if e != nil {
				return e
			}
			if uid != 0 && uid != existing {
				return forbidden
			}
			uid = existing
		}
		if uid == 0 {
			if s.publicInstance() && s.DefaultRole == "member" {
				// Closing the guest site also closes the signup page. Never
				// fall back to automatic corporate registration while paused.
				if !s.Public {
					return forbidden
				}
				if !strings.HasPrefix(state.Value, signupPrefix) {
					return errRegistrationRequired
				}
			}
			// A provider may supply a real name or an email as "name".
			// Never copy those claims to a public byline.
			name := strings.TrimSpace(t.Name)
			if s.publicInstance() || name == "" || strings.ContainsAny(name, "@＠") {
				name = "Engineer-" + token()[:12]
			}
			// Shared corporate names must never link two independent identities.
			var e error
			uid, e = createAccount(ctx, tx, name, s.DefaultRole)
			if e != nil {
				return e
			}
		}
		for _, id := range missing {
			if e := q.LinkIdentity(ctx, db.LinkIdentityParams{Issuer: id.Issuer, Subject: id.Subject, UserID: uid}); e != nil {
				return e
			}
		}
		if t.Subject == s.adminSubject {
			_, e := tx.Exec(ctx, "UPDATE users SET role='admin' WHERE id=$1", uid)
			return e
		}
		return nil
	})
	target := "/"
	if c, e := r.Cookie("author_path"); e == nil && s.allowAuthorDestination(c.Value) {
		target = c.Value
	}
	if errors.Is(err, errRegistrationRequired) {
		next := "/sign-up?new=1"
		if target != "/" {
			next += "&return_to=" + url.QueryEscape(target)
		}
		s.cookie(w, "author_path", "", -1)
		http.Redirect(w, r, next, http.StatusSeeOther)
		return nil
	}
	if err != nil {
		return err
	}
	if err = s.session(w, r, uid); err != nil {
		return err
	}
	s.cookie(w, "author_path", "", -1)
	http.Redirect(w, r, target, http.StatusSeeOther)
	return nil
}
func (s *server) session(w http.ResponseWriter, r *http.Request, uid int64) error {
	ctx := r.Context()
	if old, err := r.Cookie("session"); err == nil {
		if err = s.q.RevokeSession(ctx, digest(old.Value)); err != nil {
			return err
		}
	}
	if _, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at<=now()"); err != nil {
		return err
	}
	key := token()
	if err := s.q.StartSession(ctx, db.StartSessionParams{Hash: digest(key), UserID: uid}); err != nil {
		return err
	}
	s.cookie(w, "session", key, 604800)
	return nil
}
func (s *server) demo(w http.ResponseWriter, r *http.Request, _ db.User) error {
	var body struct{ Subject string }
	if err := decode(r, &body); err != nil {
		return err
	}
	uid, err := s.q.IdentityUser(r.Context(), db.IdentityUserParams{Issuer: "demo", Subject: body.Subject})
	if err != nil {
		return err
	}
	if err = s.session(w, r, uid); err != nil {
		return err
	}
	return reply(w, object{"ok": true})
}
func (s *server) logout(w http.ResponseWriter, r *http.Request, _ db.User) error {
	c, _ := r.Cookie("session")
	if err := s.q.RevokeSession(r.Context(), digest(c.Value)); err != nil {
		return err
	}
	s.cookie(w, "session", "", -1)
	return reply(w, object{"ok": true})
}
