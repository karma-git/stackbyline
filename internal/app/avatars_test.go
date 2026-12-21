package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestProfilePictures(t *testing.T) {
	pool := testPool(t)
	h, err := New(context.Background(), Config{Demo: true, Comments: true, Origin: "http://localhost:3000", Media: t.TempDir()}, pool)
	if err != nil {
		t.Fatal(err)
	}
	guest := client{h, nil}
	owner := guest.login(t, "maya")
	reader := guest.login(t, "sam")
	const path = "/api/me/avatar"
	picture := func(size int) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, size, size)), nil); err != nil {
			t.Fatal(err)
		}
		return append(buf.Bytes(), []byte("trailing-metadata")...)
	}
	current := func(c client) string {
		var me struct{ User struct{ Avatar string } }
		if err := json.Unmarshal([]byte(c.call(t, "GET", "/api/me", nil, 200)), &me); err != nil {
			t.Fatal(err)
		}
		return me.User.Avatar
	}
	guest.call(t, "PUT", path, nil, 401)
	guest.call(t, "DELETE", path, nil, 401)
	owner.call(t, "PUT", path, make([]byte, avatarLimit+1), 413)
	owner.call(t, "PUT", path, []byte("<svg/>"), 415)
	owner.call(t, "PUT", path, picture(1), 415)
	if current(owner) != "" {
		t.Fatal("bad uploads created a picture")
	}
	owner.call(t, "PUT", path, picture(avatarSize), 200)
	first := current(owner)
	if !strings.HasPrefix(first, "/api/avatars/") {
		t.Fatal("missing picture")
	}
	guest.call(t, "GET", first, nil, 401)
	reader.call(t, "GET", "/api/avatars/invalid", nil, 404)
	res := reader.send("GET", first, nil)
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/jpeg" || res.Header().Get("Cache-Control") != "private, no-store" || bytes.Contains(res.Body.Bytes(), []byte("trailing-metadata")) {
		t.Fatal("unexpected picture response")
	}
	if _, err = jpeg.Decode(res.Body); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{"/api/people", "/api/people/2", "/api/articles"} {
		if !strings.Contains(reader.call(t, "GET", url, nil, 200), first) {
			t.Fatalf("missing avatar in %s", url)
		}
	}
	var feed []saved
	if err = json.Unmarshal([]byte(reader.call(t, "GET", "/api/articles?author=2", nil, 200)), &feed); err != nil || len(feed) == 0 {
		t.Fatal("no articles")
	}
	reader.call(t, "POST", fmt.Sprintf("/api/articles/%d/comments", feed[0].ID), object{"body": "Looks good"}, 200)
	reader.call(t, "PUT", path, picture(avatarSize), 200)
	second := current(reader)
	article := owner.call(t, "GET", "/api/articles/"+feed[0].Slug, nil, 200)
	if second == "" || second == first || !strings.Contains(article, first) || !strings.Contains(article, second) {
		t.Fatal("article and comment must use the current pictures")
	}
	owner.call(t, "PUT", path, picture(avatarSize), 200)
	updated := current(owner)
	if updated == "" || updated == first {
		t.Fatal("missing picture replacement")
	}
	reader.call(t, "GET", first, nil, 404)
	owner.call(t, "DELETE", path, nil, 200)
	reader.call(t, "GET", updated, nil, 404)
	if current(owner) != "" || current(reader) != second {
		t.Fatal("removal affected another user")
	}
}
