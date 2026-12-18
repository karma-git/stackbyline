package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestBranding(t *testing.T) {
	pool := testPool(t)
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), Secret: "must-stay-private"}
	icon := t.TempDir() + "/test.png"
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	b.WriteString("discard-me")
	if err := os.WriteFile(icon, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		config BrandConfig
		name   string
		custom bool
	}{
		{BrandConfig{}, "Stackbyline", false},
		{BrandConfig{Name: "Team & Co", Accent: "#003399", Logo: icon, Favicon: icon}, "Team &amp; Co", true},
		{BrandConfig{Name: strings.Repeat("x", 61), Accent: "red;}body{", Logo: "https://invalid.example", Favicon: icon + ".missing"}, "Stackbyline", false},
	} {
		cfg.Brand = test.config
		h, err := New(t.Context(), cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		c := client{h, nil}
		index := c.call(t, "GET", "/", nil, 200)
		if !strings.Contains(index, "<title>"+test.name) || !strings.Contains(index, "/brand/theme.js") || strings.Index(index, "/brand/theme.js") > strings.Index(index, "<body>") {
			t.Fatal("missing pre-paint theme or title", index)
		}
		me := c.call(t, "GET", "/api/me", nil, 200)
		if strings.Contains(me, icon) || strings.Contains(me, cfg.Secret) || strings.Contains(me, "/brand/logo") != test.custom {
			t.Fatal("incorrect public brand")
		}
		css := c.call(t, "GET", "/brand/theme.css", nil, 200)
		if strings.Contains(css, "red;}body") || strings.Contains(css, "#003399") != test.custom {
			t.Fatal("accent validation")
		}
		res := c.send("GET", "/brand/favicon", nil)
		if res.Code != 200 || (res.Header().Get("Content-Type") == "image/png") != test.custom || strings.Contains(res.Body.String(), "discard-me") {
			t.Fatal("unexpected favicon")
		}
		if test.custom {
			c.call(t, "GET", "/brand/logo", nil, 200)
		} else {
			c.call(t, "GET", "/brand/logo", nil, 404)
		}
	}
	if themeStyles("#777777") != themeCSS || !strings.Contains(themeStyles("#ffffff"), `[data-theme="dark"]{--accent:#ffffff`) {
		t.Fatal("contrast fallback")
	}
	if strings.Contains(string((publicBrand{Name: "</title><script>"}).index([]byte("<title>Stackbyline"))), "<script>") {
		t.Fatal("unsafe title")
	}
}
