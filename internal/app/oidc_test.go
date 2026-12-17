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
		t.Run(map[bool]string{true: "public", false: "private"}[public], func(t *testing.T) { checkLogin(t, public) })
	}
}
func checkLogin(t *testing.T, public bool) {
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
		reply(w, object{"issuer": idp.URL, "authorization_endpoint": idp.URL + "/authorize", "token_endpoint": idp.URL + "/token", "jwks_uri": idp.URL + "/keys"})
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
		switch code {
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
		reply(w, object{"id_token": signed, "access_token": "test", "token_type": "Bearer"})
	})
	h, err := New(context.Background(), Config{Public: public, Media: t.TempDir(), Origin: "https://community.example", Issuer: idp.URL, Group: "team", ClientID: "relay", Secret: "test", DefaultRole: "author", AdminSubject: "42"}, pool)
	if err != nil {
		t.Fatal(err)
	}
	browser := client{h, nil}
	browser.call(t, "POST", "/api/demo", nil, 405)
	var article saved
	for _, code := range []string{"wrong-nonce", "wrong-group", "wrong-aud", "expired", "good", "again"} {
		targetPath := "/translations/test-123"
		if code == "again" {
			targetPath = "//other.invalid"
		}
		login := browser.send("GET", "/auth/login?return_to="+targetPath, nil).Result()
		target, e := login.Location()
		if e != nil {
			t.Fatal(e)
		}
		query := target.Query()
		if public && query.Get("scope") != "openid groups" {
			t.Fatal("Public login with a group gate should only request openid and groups")
		}
		if query.Get("code_challenge_method") != "S256" || query.Get("nonce") == "" || query.Get("state") == "" {
			t.Fatal(query)
		}
		requests.Store(code, query)
		browser.cookie = login.Cookies()[0]
		browser.call(t, "GET", "/auth/callback?state=bad", nil, 403)
		callback := "/auth/callback?state=" + query.Get("state") + "&code=" + code
		req := httptest.NewRequest("GET", callback, nil)
		req.AddCookie(browser.cookie)
		req.AddCookie(login.Cookies()[1])
		recorder := httptest.NewRecorder()
		browser.h.ServeHTTP(recorder, req)
		response := recorder.Result()
		browser.call(t, "GET", callback, nil, 403)
		if code != "good" && code != "again" {
			if response.StatusCode != 403 {
				t.Fatalf("%s got %d", code, response.StatusCode)
			}
			continue
		}
		if response.StatusCode != 303 {
			t.Fatal(response.StatusCode)
		}
		if code == "again" {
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
}
