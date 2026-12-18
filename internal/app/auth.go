package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/karma-git/engineering-community/internal/store/db"
	"golang.org/x/oauth2"
)

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func token() string          { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }
func (s *server) cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: seconds, HttpOnly: true, Secure: !s.Demo, SameSite: http.SameSiteLaxMode})
}

const telegramIssuer = "https://oauth.telegram.org"

func (c Config) validateTelegram() error {
	if c.TelegramClientID == "" && c.TelegramSecret == "" && c.Issuer != telegramIssuer {
		return nil
	}
	if !c.Public || c.Demo || c.Group != "" {
		return errors.New("Telegram login requires PUBLIC_READ=true, no demo and no OIDC_GROUP")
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
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	telegram bool
}

func (s *server) setupOIDC(ctx context.Context, mux *http.ServeMux) error {
	if s.Issuer != telegramIssuer {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		p, err := oidc.NewProvider(ctx, s.Issuer)
		if err != nil {
			return err
		}
		scopes := []string{oidc.ScopeOpenID}
		label := "Sign in"
		if !s.Public {
			scopes = append(scopes, "profile")
			label = "Sign in with SSO"
		}
		if s.Group != "" {
			scopes = append(scopes, "groups")
		}
		provider := loginProvider{
			server:   s,
			oauth:    oauth2.Config{Endpoint: p.Endpoint(), ClientID: s.ClientID, ClientSecret: s.Secret, Scopes: scopes},
			verifier: p.Verifier(&oidc.Config{ClientID: s.ClientID}),
		}
		provider.register(mux, "/auth", label)
	}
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
func (s *loginProvider) attemptHash(state string) string {
	return digest(s.oauth.RedirectURL + "|" + state)
}

var authorDestination = regexp.MustCompile("^/(edit|translations)/[a-z0-9-]{1,90}$")

func (s *loginProvider) login(w http.ResponseWriter, r *http.Request, _ db.User) error {
	state, nonce, verifier := token(), token(), oauth2.GenerateVerifier()
	if _, err := s.pool.Exec(r.Context(), "DELETE FROM login_attempts WHERE expires_at<=now()"); err != nil {
		return err
	}
	err := s.q.StartLogin(r.Context(), db.StartLoginParams{Hash: s.attemptHash(state), Verifier: verifier, Nonce: nonce})
	if err != nil {
		return err
	}
	s.cookie(w, "state", state, 600)
	target := r.URL.Query().Get("return_to")
	if authorDestination.MatchString(target) {
		s.cookie(w, "author_path", target, 600)
	} else {
		s.cookie(w, "author_path", "", -1)
	}
	http.Redirect(w, r, s.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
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

func (s *loginProvider) callback(w http.ResponseWriter, r *http.Request, _ db.User) error {
	ctx := r.Context()
	state, err := r.Cookie("state")
	if err != nil || state.Value == "" || state.Value != r.URL.Query().Get("state") {
		return forbidden
	}
	s.cookie(w, "state", "", -1)
	a, err := s.q.FinishLogin(ctx, s.attemptHash(state.Value))
	if err != nil {
		return forbidden
	}
	tok, err := s.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return forbidden
	}
	raw, _ := tok.Extra("id_token").(string)
	t, err := s.verifier.Verify(ctx, raw)
	// Telegram may omit nonce in the code flow. State and S256 PKCE are
	// mandatory for both providers. Reject any mismatched nonce.
	if err != nil || t.Subject == "" || (t.Nonce != a.Nonce && !(s.telegram && t.Nonce == "")) {
		return forbidden
	}
	var claims struct {
		Name   string
		Groups []string
	}
	if t.Claims(&claims) != nil || s.Group != "" && !slices.Contains(claims.Groups, s.Group) {
		return forbidden
	}
	var uid int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", t.Issuer+t.Subject); e != nil {
			return e
		}
		var e error
		uid, e = q.IdentityUser(ctx, db.IdentityUserParams{Issuer: t.Issuer, Subject: t.Subject})
		if errors.Is(e, pgx.ErrNoRows) {
			// A provider may supply a real name or an email as "name".
			// Never copy those claims to a public byline.
			name := strings.TrimSpace(claims.Name)
			if s.Public || name == "" || strings.ContainsAny(name, "@＠") {
				name = "Engineer-" + token()[:12]
			}
			// Shared corporate names must never link two independent identities.
			uid, e = createAccount(ctx, tx, name, s.DefaultRole)
			if e != nil {
				return e
			}
			e = q.LinkIdentity(ctx, db.LinkIdentityParams{Issuer: t.Issuer, Subject: t.Subject, UserID: uid})
		}
		if e != nil {
			return e
		}
		if t.Issuer == s.Issuer && t.Subject == s.AdminSubject {
			_, e = tx.Exec(ctx, "UPDATE users SET role='admin' WHERE id=$1", uid)
		}
		return e
	})
	if err != nil {
		return err
	}
	if err = s.session(w, r, uid); err != nil {
		return err
	}
	target := "/"
	if c, e := r.Cookie("author_path"); e == nil && authorDestination.MatchString(c.Value) {
		target = c.Value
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
