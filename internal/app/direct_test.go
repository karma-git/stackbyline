package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

func TestDirectFlags(t *testing.T) {
	for _, name := range []string{"GOOGLE", "GITHUB"} {
		env := map[string]string{"ENABLE_" + name: "true", name + "_CLIENT_ID": "id", name + "_CLIENT_SECRET": "secret"}
		var c Config
		if err := c.loadProviders(func(k string) string { return env[k] }); err != nil {
			t.Fatal(err)
		}
		if c.validateProviders() == nil {
			t.Fatal("unrestricted login on private instance")
		}
		c.Public = true
		if err := c.validateProviders(); err != nil {
			t.Fatal(err)
		}
		s := server{Config: c}
		if err := s.setupOIDC(t.Context(), http.NewServeMux()); err != nil || len(s.logins) != 1 || s.logins[0].Path != "/auth/"+strings.ToLower(name)+"/login" {
			t.Fatal(err, s.logins)
		}
		c.OktaGroup = "staff"
		if c.validateProviders() == nil {
			t.Fatal("group bypass")
		}
	}
	// Upstream Dex TestGenSubject fixture.
	if dexSubject("foo", "bar") != "CgNmb28SA2Jhcg" {
		t.Fatal("Dex encoding changed")
	}
}

func TestDirectLogin(t *testing.T) {
	pool := testPool(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var query url.Values
	var code string
	transport := providerTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch r.URL.String() {
		case "https://www.googleapis.com/oauth2/v3/certs":
			reply(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Use: "sig", Algorithm: "RS256"}}})
		case "https://api.github.com/user":
			if r.Header.Get("Authorization") != "Bearer test" {
				t.Error("wrong GitHub token")
			}
			if code == "invalid" {
				w.WriteHeader(401)
			} else {
				reply(w, object{"id": 42, "login": code, "email": "private@example.org"})
			}
		case "https://oauth2.googleapis.com/token", "https://github.com/login/oauth/access_token":
			if r.FormValue("client_id") != query.Get("client_id") || r.FormValue("client_secret") != "secret" || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != query.Get("code_challenge") || r.FormValue("redirect_uri") != query.Get("redirect_uri") {
				t.Error("invalid code exchange")
			}
			code = r.FormValue("code")
			out := object{"access_token": "test", "token_type": "Bearer"}
			if r.URL.Host == "oauth2.googleapis.com" {
				claims := object{"iss": googleIssuer, "aud": "google", "sub": "42", "nonce": query.Get("nonce"), "exp": time.Now().Add(time.Hour).Unix()}
				if code == "invalid" {
					claims["nonce"] = "wrong"
				}
				signed, e := jwt.Signed(signer).Claims(claims).Serialize()
				if e != nil {
					t.Error(e)
				}
				out["id_token"] = signed
			}
			reply(w, out)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
		}
		return w.Result(), nil
	})
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: transport})
	cfg := Config{Public: true, Origin: "https://community.example", Media: t.TempDir(), DefaultRole: "member", GoogleClientID: "google", GoogleSecret: "secret", GitHubClientID: "github", GitHubSecret: "secret", DexMigrationIssuer: "https://community.example/dex"}
	if _, err = New(ctx, cfg, pool); err == nil {
		t.Fatal("accepted unbound Dex issuer")
	}
	if _, err = pool.Exec(ctx, "INSERT INTO installation(mode,issuer) VALUES('public',$1)", cfg.DexMigrationIssuer); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO users(name,role) VALUES('Old alias','author')"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO identities(issuer,subject,user_id) VALUES($1,$2,1)", cfg.DexMigrationIssuer, dexSubject("42", "github")); err != nil {
		t.Fatal(err)
	}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	browser := client{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(ctx)) })}
	login := func(provider, attempt string, expected int) {
		t.Helper()
		prefix := "/auth/" + provider
		path := prefix + "/login"
		if attempt == "signup" {
			path += "?intent=signup"
		}
		start := browser.send("GET", path, nil).Result()
		target, e := start.Location()
		if e != nil {
			t.Fatal(e)
		}
		query = target.Query()
		if query.Get("redirect_uri") != cfg.Origin+prefix+"/callback" || query.Get("client_id") != provider || query.Get("code_challenge_method") != "S256" || query.Get("state") == "" {
			t.Fatal(target)
		}
		if provider == "github" && (target.Host != "github.com" || query.Has("scope")) {
			t.Fatal(target)
		}
		if provider == "google" && (target.Host != "accounts.google.com" || query.Get("scope") != "openid" || query.Get("nonce") == "") {
			t.Fatal(target)
		}
		browser.cookie = start.Cookies()[0]
		params := "?code=" + attempt + "&state=" + query.Get("state")
		if provider == "google" {
			browser.call(t, "GET", "/auth/github/callback"+params, nil, 403)
		}
		response := browser.send("GET", prefix+"/callback"+params+"&intent=signup", nil).Result()
		if response.StatusCode != expected {
			t.Fatal(provider, attempt, response.StatusCode)
		}
		browser.call(t, "GET", prefix+"/callback"+params, nil, 403)
		if expected != 303 {
			return
		}
		if attempt == "unknown" {
			if response.Header.Get("Location") != "/sign-up?new=1" {
				t.Fatal("expected explicit registration")
			}
			var count int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil || count != 1 {
				t.Fatal("unexpected registration", count, err)
			}
			for _, c := range response.Cookies() {
				if c.Name == "session" {
					t.Fatal("session issued before registration")
				}
			}
			return
		}
		browser.cookie = response.Cookies()[1]
		var me struct {
			User struct {
				ID         int
				Name, Role string
			}
		}
		if err := json.Unmarshal([]byte(browser.call(t, "GET", "/api/me", nil, 200)), &me); err != nil {
			t.Fatal(err)
		}
		if provider == "github" && (me.User.ID != 1 || me.User.Name != "Old alias" || me.User.Role != "author") {
			t.Fatal("lost Dex profile", me)
		}
		if provider == "google" && (me.User.ID != 2 || me.User.Role != "member" || !strings.HasPrefix(me.User.Name, "Engineer-")) {
			t.Fatal("wrong Google profile", me)
		}
	}
	for _, provider := range []string{"github", "google"} {
		login(provider, "invalid", 403)
		if provider == "google" {
			login(provider, "unknown", 303)
		} else {
			login(provider, "first", 303)
		}
		login(provider, "signup", 303)
		login(provider, "signup", 303)
		login(provider, "renamed", 303)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO identities(issuer,subject,user_id) VALUES($1,$2,1)", cfg.DexMigrationIssuer, dexSubject("42", "google")); err != nil {
		t.Fatal(err)
	}
	login("google", "conflict", 403)
}
