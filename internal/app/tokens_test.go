package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTokens(t *testing.T) {
	pool := testPool(t)
	h, err := New(context.Background(), Config{Demo: true, Media: t.TempDir()}, pool)
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h, nil}
	owner := anon.login(t, "maya")
	reader := anon.login(t, "sam")
	reader.call(t, "POST", "/api/tokens", object{"scope": "publish"}, 403)
	for _, scope := range []string{"read", "publish"} {
		var issued struct {
			Token string
			ID    int64
		}
		raw := owner.call(t, "POST", "/api/tokens", object{"scope": scope}, 200)
		if e := json.Unmarshal([]byte(raw), &issued); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(owner.call(t, "GET", "/api/tokens", nil, 200), issued.Token) {
			t.Fatal("secret in listing")
		}
		call := func(method, path string, expected int) {
			t.Helper()
			r := httptest.NewRequest(method, path, strings.NewReader(`{"title":"Test","body":"Hi","status":"published"}`))
			r.Header.Set("X-Community", "1")
			r.Header.Set("Authorization", "Bearer "+issued.Token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != expected {
				t.Fatalf("%s got %d: %s", path, w.Code, w.Body)
			}
		}
		call("GET", "/api/tokens", 403)
		call("GET", "/api/articles/missing/export", 404)
		if scope == "read" {
			call("POST", "/api/articles", 403)
		} else {
			call("POST", "/api/articles", 200)
		}
		owner.call(t, "DELETE", fmt.Sprintf("/api/tokens/%d", issued.ID), nil, 200)
		call("GET", "/api/articles/missing/export", 403)
	}
}
