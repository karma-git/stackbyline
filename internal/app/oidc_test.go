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
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

// A local provider signs real ID tokens and validates the PKCE verifier.
func TestLogin(t *testing.T) {
	for _, public := range []bool{false, true} {
		t.Run(map[bool]string{true: "public", false: "private"}[public], func(t *testing.T) { checkLogin(t, public, false) })
	}
}
func TestOktaLogin(t *testing.T) { checkLogin(t, false, true) }
func checkLogin(t *testing.T, public, okta bool) {
	pool := testPool(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var requests sync.Map
	router := http.NewServeMux()
	idp := httptest.NewServer(router)
	defer idp.Close()
	router.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		reply(w, object{"issuer": idp.URL, "authorization_endpoint": idp.URL + "/authorize", "token_endpoint": idp.URL + "/token", "jwks_uri": idp.URL + "/keys", "userinfo_endpoint": idp.URL + "/userinfo"})
	})
	router.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		sub := "42"
		switch r.Header.Get("Authorization") {
		case "Bearer git-info":
		case "Bearer git-other-info":
			sub = "43"
		default:
			t.Error("unexpected profile lookup")
			w.WriteHeader(403)
			return
		}
		reply(w, object{"sub": sub, "preferred_username": "sso-login", "email": "sso@example.org", "email_verified": true})
	})
	router.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		reply(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Use: "sig", Algorithm: "RS256"}}})
	})
	router.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		code := r.FormValue("code")
		raw, ok := requests.LoadAndDelete(code)
		if !ok {
			w.WriteHeader(400)
			return
		}
		q := raw.(url.Values)
		if verifier := r.FormValue("code_verifier"); verifier == "" || oauth2.S256ChallengeFromVerifier(verifier) != q.Get("code_challenge") {
			w.WriteHeader(400)
			return
		}
		claims := object{"iss": idp.URL, "sub": "42", "aud": "relay", "exp": time.Now().Add(time.Hour).Unix(), "name": "Real Name", "email": "private@example.org", "nonce": q.Get("nonce"), "groups": []string{"team"}}
		access := "test"
		switch code {
		case "git-info", "git-other-info":
			delete(claims, "email")
			access = code
		case "git-verified", "git-unknown", "git-unverified":
			claims["preferred_username"] = "engineer"
			claims["email_verified"] = code != "git-unverified"
			claims["commit_email"] = "alias@example.org"
			claims["commit_email_verified"] = code != "git-unverified"
			if code == "git-unknown" {
				claims["sub"] = "unlinked"
			}
		case "new-while-paused":
			claims["sub"] = "99"
		case "wrong-nonce":
			claims["nonce"] = "wrong"
		case "wrong-group":
			claims["groups"] = []string{"other"}
		case "wrong-aud":
			claims["aud"] = "other"
		case "expired":
			claims["exp"] = time.Now().Add(-time.Hour).Unix()
		}
		signed, e := jwt.Signed(signer).Claims(claims).Serialize()
		if e != nil {
			t.Error(e)
		}
		reply(w, object{"id_token": signed, "access_token": access, "token_type": "Bearer"})
	})
	cfg := Config{Public: public, Media: t.TempDir(), Origin: "https://community.example", DefaultRole: "author"}
	if !public {
		cfg.Translator = &fakeTranslator{}
	}
	prefix := "/auth"
	if okta {
		prefix = "/auth/okta"
		cfg.OktaIssuer, cfg.OktaClientID, cfg.OktaSecret, cfg.OktaGroup, cfg.OktaAdminSubject = idp.URL, "relay", "test", "team", "42"
	} else {
		cfg.Issuer, cfg.ClientID, cfg.Secret, cfg.Group, cfg.AdminSubject = idp.URL, "relay", "test", "team", "42"
	}
	h, err := New(context.Background(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	browser := client{h, nil}
	browser.call(t, "POST", "/api/demo", nil, 404)
	var article saved
	codes := []string{"wrong-nonce", "wrong-group", "wrong-aud", "expired", "good", "again"}
	if public {
		codes = append(codes, "new-while-paused", "known-while-paused")
	}
	for _, code := range codes {
		if code == "new-while-paused" {
			cfg.Public, cfg.PublicAudience, cfg.DefaultRole = false, true, "member"
			browser.h, err = New(t.Context(), cfg, pool)
			if err != nil {
				t.Fatal(err)
			}
		}
		targetPath := "/translations/test-123"
		if code == "again" {
			targetPath = "//other.invalid"
		}
		login := browser.send("GET", prefix+"/login?return_to="+targetPath, nil).Result()
		target, e := login.Location()
		if e != nil {
			t.Fatal(e)
		}
		query := target.Query()
		if strings.Contains(query.Get("scope"), "email") {
			t.Fatal("normal login requested email")
		}
		if query.Get("redirect_uri") != cfg.Origin+prefix+"/callback" {
			t.Fatal(query)
		}
		if okta && query.Get("scope") != "openid profile groups" {
			t.Fatal(query)
		}
		if public && query.Get("scope") != "openid groups" {
			t.Fatal("Public login with a group gate should only request openid and groups")
		}
		if query.Get("code_challenge_method") != "S256" || query.Get("nonce") == "" || query.Get("state") == "" {
			t.Fatal(query)
		}
		requests.Store(code, query)
		browser.cookie = login.Cookies()[0]
		browser.call(t, "GET", prefix+"/callback?state=bad", nil, 403)
		callback := prefix + "/callback?state=" + query.Get("state") + "&code=" + code
		req := httptest.NewRequest("GET", callback, nil)
		req.AddCookie(browser.cookie)
		req.AddCookie(login.Cookies()[1])
		recorder := httptest.NewRecorder()
		browser.h.ServeHTTP(recorder, req)
		response := recorder.Result()
		browser.call(t, "GET", callback, nil, 403)
		if code != "good" && code != "again" && code != "known-while-paused" {
			if response.StatusCode != 403 {
				t.Fatalf("%s got %d", code, response.StatusCode)
			}
			continue
		}
		if response.StatusCode != 303 {
			t.Fatal(response.StatusCode)
		}
		if code == "again" || cfg.Translator == nil {
			targetPath = "/"
		}
		if response.Header.Get("Location") != targetPath {
			t.Fatal("unexpected post-login destination", response.Header.Get("Location"))
		}
		session := response.Cookies()[1]
		if !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
			t.Fatal("session cookie flags")
		}
		browser.cookie = session
		var me struct {
			User struct {
				ID   int
				Role string
				Name string
			}
		}
		if e = json.Unmarshal([]byte(browser.call(t, "GET", "/api/me", nil, 200)), &me); e != nil || me.User.ID != 1 || me.User.Role != "admin" {
			t.Fatal(e, me)
		}

		if code == "good" {
			if public && !strings.HasPrefix(me.User.Name, "Engineer-") {
				t.Fatal("public name imported from login")
			}
			if !public && me.User.Name != "Real Name" {
				t.Fatal("missing corporate display name")
			}
			if public {
				post := object{"title": "Public test", "body": "Hello", "tags": []string{"test"}, "status": "published"}
				if err := json.Unmarshal([]byte(browser.call(t, "POST", "/api/articles", post, 200)), &article); err != nil {
					t.Fatal(err)
				}
				guest := client{h, nil}
				if !strings.Contains(guest.call(t, "GET", "/article/"+article.Slug, nil, 200), me.User.Name) {
					t.Fatal("missing random byline")
				}
			}
			browser.call(t, "PUT", "/api/me", object{"name": "  New Alias  "}, 200)
		} else if me.User.Name != "New Alias" {
			t.Fatal("login replaced the user's chosen name")
		}
		if public {
			guest := client{h, nil}
			for _, path := range []string{"/", "/article/" + article.Slug, "/feed.xml"} {
				data := guest.call(t, "GET", path, nil, 200)
				if strings.Contains(data, "private@example.org") || strings.Contains(data, "Real Name") || (path != "/feed.xml" && !strings.Contains(data, "New Alias")) {
					t.Fatal("wrong public byline", path)
				}
			}
			for _, path := range []string{"/api/me", "/api/people", "/api/people/1"} {
				data := browser.call(t, "GET", path, nil, 200)
				if strings.Contains(data, "private@example.org") || strings.Contains(data, "Real Name") {
					t.Fatal("provider data exposed", path)
				}
			}
		}
	}
	if !public {
		dest := stubMirror(t, confirmMirror)
		dest.IdentityIssuer = idp.URL
		cfg.git = &gitPublishing{mirrors: map[string]*mirrorConnection{mirrorTarget(dest.Config): dest}}
		browser.h, err = New(t.Context(), cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		client{browser.h, nil}.call(t, "GET", prefix+"/login?intent=git", nil, 403)
		connect := func(code string, status int) {
			t.Helper()
			login := browser.send("GET", prefix+"/login?intent=git", nil).Result()
			location, err := login.Location()
			if err != nil {
				t.Fatal(err)
			}
			query := location.Query()
			if query.Get("scope") != "openid profile groups email" {
				t.Fatal(query)
			}
			requests.Store(code, query)
			callback := prefix + "/callback?state=" + query.Get("state") + "&code=" + code
			run := func(session bool) *httptest.ResponseRecorder {
				req := httptest.NewRequest("GET", callback, nil)
				req.AddCookie(login.Cookies()[0])
				if session {
					req.AddCookie(browser.cookie)
				}
				rec := httptest.NewRecorder()
				browser.h.ServeHTTP(rec, req)
				return rec
			}
			if run(false).Code != 403 {
				t.Fatal("unbound Git callback")
			}
			resp := run(true)
			if resp.Code != status || status == 303 && resp.Header().Get("Location") != "/git-imports?view=mirrors" {
				t.Fatal(resp.Code, resp.Body)
			}
			if run(true).Code != 403 {
				t.Fatal("Git callback replayed")
			}
		}
		connect("git-unknown", 403)
		connect("git-other-info", 403)
		connect("git-info", 303)
		suggested := browser.call(t, "GET", profilesURL, nil, 200)
		for _, want := range []string{"sso@example.org", "sso-login", `"email":""`} {
			mustContain(t, suggested, want, true)
		}
		connect("git-verified", 303)
		raw := browser.call(t, "GET", profilesURL, nil, 200)
		for _, want := range []string{"private@example.org", "alias@example.org", "engineer", `"email":""`, prefix + "/login?intent=git"} {
			mustContain(t, raw, want, true)
		}
		browser.call(t, "PUT", profilesURL, object{"issuer": idp.URL, "login": "engineer", "email": "alias@example.org"}, 200)
		for _, path := range []string{mirrorsURL, "/api/people", "/api/me"} {
			mustContain(t, browser.call(t, "GET", path, nil, 200), "@example.org", false)
		}
		connect("git-unverified", 303)
		mustContain(t, browser.call(t, "GET", profilesURL, nil, 200), "@example.org", false)
		browser.call(t, "PUT", profilesURL, object{"issuer": idp.URL, "login": "engineer", "email": "alias@example.org"}, 422)
	}
}

func TestTelegramConfig(t *testing.T) {
	for _, c := range []Config{
		{TelegramClientID: "123", TelegramSecret: "secret"},
		{Public: true, TelegramClientID: "123"},
		{Public: true, TelegramSecret: "secret"},
		{Public: true, TelegramClientID: "123", TelegramSecret: "secret", Group: "staff"},
		{Public: true, TelegramClientID: "123", TelegramSecret: "secret", Issuer: telegramIssuer},
		{Issuer: telegramIssuer},
	} {
		if c.validateProviders() == nil {
			t.Fatalf("accepted invalid Telegram configuration: %+v", c)
		}
	}
}

type providerTransport func(*http.Request) (*http.Response, error)

func (f providerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramLogin(t *testing.T) {
	pool := testPool(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, object{"issuer": "http://" + r.Host})
	}))
	defer primary.Close()
	var challenge string
	transport := providerTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch r.URL.String() {
		case telegramIssuer + "/.well-known/jwks.json":
			reply(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Use: "sig", Algorithm: "RS256"}}})
		case telegramIssuer + "/token":
			id, secret, ok := r.BasicAuth()
			if !ok || id != "123" || secret != "secret" || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != challenge {
				t.Error("wrong Telegram credentials or PKCE")
			}
			claims := object{"iss": telegramIssuer, "aud": "123", "sub": "42", "name": "Real Name", "exp": time.Now().Add(time.Hour).Unix()}
			switch r.FormValue("code") {
			case "wrong-aud":
				claims["aud"] = "other"
			case "wrong-nonce":
				claims["nonce"] = "wrong"
			}
			signed, e := jwt.Signed(signer).Claims(claims).Serialize()
			if e != nil {
				t.Error(e)
			}
			reply(w, object{"id_token": signed, "access_token": "test", "token_type": "Bearer"})
		default:
			return http.DefaultTransport.RoundTrip(r)
		}
		return w.Result(), nil
	})
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: transport})
	cfg := Config{Public: true, Media: t.TempDir(), Origin: "https://community.example", Issuer: primary.URL, ClientID: "relay", Secret: "test", TelegramClientID: "123", TelegramSecret: "secret", DefaultRole: "member", AdminSubject: "42"}
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	browser := client{h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r.WithContext(ctx)) })}
	for _, path := range []string{"/sign-in", "/sign-up", "/api/me"} {
		body := browser.call(t, "GET", path, nil, 200)
		if !strings.Contains(body, "/auth/telegram/login") || !strings.Contains(body, "/auth/login") || strings.Contains(body, "secret") {
			t.Fatal("unexpected login options", path)
		}
	}
	for _, code := range []string{"wrong-aud", "wrong-nonce", "first", "again"} {
		path := "/auth/telegram/login"
		if code == "first" {
			path += "?intent=signup"
		}
		login := browser.send("GET", path, nil).Result()
		target, e := login.Location()
		if e != nil {
			t.Fatal(e)
		}
		q := target.Query()
		challenge = q.Get("code_challenge")
		if target.Scheme+"://"+target.Host+target.Path != telegramIssuer+"/auth" || q.Get("client_id") != "123" || q.Get("scope") != "openid" || q.Get("redirect_uri") != cfg.Origin+"/auth/telegram/callback" || q.Get("code_challenge_method") != "S256" {
			t.Fatal(target)
		}
		browser.cookie = login.Cookies()[0]
		params := "?state=" + q.Get("state") + "&code=" + code
		browser.call(t, "GET", "/auth/callback"+params, nil, 403)
		callback := "/auth/telegram/callback" + params
		response := browser.send("GET", callback, nil).Result()
		browser.call(t, "GET", callback, nil, 403)
		if strings.HasPrefix(code, "wrong") {
			if response.StatusCode != 403 {
				t.Fatal(code, response.StatusCode)
			}
			continue
		}
		if response.StatusCode != 303 {
			t.Fatal(response.StatusCode)
		}
		browser.cookie = response.Cookies()[1]
		var me struct {
			User struct {
				ID         int
				Role, Name string
			}
		}
		if err := json.Unmarshal([]byte(browser.call(t, "GET", "/api/me", nil, 200)), &me); err != nil || me.User.ID != 1 || me.User.Role != "member" || !strings.HasPrefix(me.User.Name, "Engineer-") {
			t.Fatal(me, err)
		}
	}
}

func TestTelegramPrimary(t *testing.T) {
	s := server{Config: Config{Public: true, Issuer: telegramIssuer, ClientID: "123", Secret: "secret"}}
	if err := s.setupOIDC(t.Context(), http.NewServeMux()); err != nil || len(s.logins) != 1 || s.logins[0].Path != "/auth/login" || !strings.Contains(s.logins[0].Label, "Telegram") {
		t.Fatal(s.logins, err)
	}
}

func TestProviderFlags(t *testing.T) {
	t.Setenv("BASE_URL", "https://community.example")
	t.Setenv("PUBLIC_READ", "true")
	t.Setenv("DEMO", "false")
	for _, prefix := range []string{"OKTA", "OIDC", "TELEGRAM", "GOOGLE", "GITHUB"} {
		t.Setenv("ENABLE_"+prefix, "false")
		t.Setenv(prefix+"_CLIENT_ID", "client")
		t.Setenv(prefix+"_CLIENT_SECRET", "secret")
		t.Setenv(prefix+"_GROUP", "")
	}
	t.Setenv("OIDC_ISSUER", "https://id.example")
	t.Setenv("OKTA_ISSUER", "https://org.okta.com/oauth2/default")
	c, err := ConfigFromEnv()
	if err != nil || c.Issuer != "" || c.OktaIssuer != "" || c.TelegramClientID != "" || c.GoogleClientID != "" || c.GitHubClientID != "" {
		t.Fatal("disabled providers should ignore credentials", err)
	}
	for _, prefix := range []string{"OKTA", "OIDC", "TELEGRAM", "GOOGLE", "GITHUB"} {
		t.Setenv("ENABLE_"+prefix, "true")
		t.Setenv(prefix+"_CLIENT_SECRET", "")
		if _, err := ConfigFromEnv(); err == nil {
			t.Fatal("missing secret accepted", prefix)
		}
		t.Setenv(prefix+"_CLIENT_SECRET", "secret")
	}
	c, err = ConfigFromEnv()
	if err != nil || c.Issuer == "" || c.OktaIssuer == "" || c.TelegramClientID == "" || c.GoogleClientID == "" || c.GitHubClientID == "" {
		t.Fatal("expected all providers", err)
	}
	t.Setenv("OKTA_GROUP", "staff")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("Telegram bypasses Okta group")
	}
	t.Setenv("ENABLE_TELEGRAM", "false")
	t.Setenv("OKTA_ISSUER", "http://org.okta.com")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("insecure Okta issuer")
	}
}

func TestProvidersDisabled(t *testing.T) {
	pool := testPool(t)
	cfg := Config{Media: t.TempDir(), Origin: "https://community.example", Public: true}
	ctx := t.Context()
	h, err := New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h: h}
	if !strings.Contains(guest.call(t, "GET", "/api/me", nil, 200), `"logins":[]`) || strings.Contains(guest.call(t, "GET", "/", nil, 200), "/auth/") {
		t.Fatal("disabled login advertised")
	}
	for _, prefix := range []string{"/auth", "/auth/okta", "/auth/telegram", "/auth/google", "/auth/github"} {
		for _, path := range []string{"/login", "/callback"} {
			guest.call(t, "GET", prefix+path, nil, 404)
		}
	}
	guest.call(t, "GET", "/api/articles", nil, 401)
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reply(w, object{"issuer": "http://" + r.Host}) }))
	defer idp.Close()
	cfg.OktaIssuer, cfg.OktaClientID, cfg.OktaSecret = idp.URL, "client", "secret"
	h, err = New(ctx, cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest.h = h
	if body := guest.call(t, "GET", "/sign-in", nil, 200); !strings.Contains(body, `href="/auth/okta/login"`) || strings.Contains(body, `href="/auth/login"`) {
		t.Fatal("wrong providers")
	}
	cfg.OktaIssuer = ""
	if _, err = New(ctx, cfg, pool); err != nil {
		t.Fatal(err)
	}
	cfg.OktaIssuer = idp.URL
	if _, err = New(ctx, cfg, pool); err != nil {
		t.Fatal(err)
	}
	cfg.OktaIssuer = "https://another.example"
	if err := (&server{Config: cfg, pool: pool}).bind(ctx); err == nil {
		t.Fatal("lost Okta issuer binding")
	}
}

func TestLegacyTelegramOptIn(t *testing.T) {
	env := map[string]string{"OIDC_ISSUER": telegramIssuer, "OIDC_CLIENT_ID": "123", "OIDC_CLIENT_SECRET": "secret"}
	get := func(key string) string { return env[key] }
	cfg := Config{Public: true}
	if err := cfg.loadProviders(get); err != nil || cfg.Issuer != "" {
		t.Fatal("credentials enabled Telegram", err)
	}
	env["ENABLE_OIDC"] = "true"
	if err := cfg.loadProviders(get); err == nil {
		t.Fatal("generic flag enabled Telegram")
	}
	delete(env, "ENABLE_OIDC")
	env["ENABLE_TELEGRAM"] = "true"
	if err := cfg.loadProviders(get); err != nil || cfg.Issuer != telegramIssuer || cfg.ClientID != "123" {
		t.Fatal("legacy Telegram unavailable", err)
	}
}
