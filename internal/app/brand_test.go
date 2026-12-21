package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestBrandSVG(t *testing.T) {
	const svg = `<?xml version="1.0"?>
<?xml-stylesheet href="https://blocked.example/theme.css"?>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"
  viewBox="0 0 32 32" onload="unsafe()">
  <title>R&amp;D</title>
  <defs><linearGradient id="brand"><stop offset="0" stop-color="#ffde02"/></linearGradient></defs>
  <path d="M1 1L4 6Z" fill="url(#brand)" stroke="url(https://blocked.example)" onclick="unsafe()" />
  <script>unsafe()</script>
  <style>@import "https://blocked.example";</style>
  <foreignObject><p>unsafe</p></foreignObject>
  <image href="https://blocked.example"/>
  <use xlink:href="javascript:unsafe()"/>
  <a href="https://blocked.example"><rect width="100"/></a>
  <circle r="1" style="fill:url(https://blocked.example)" fill="url(&#x2f;&#x2f;blocked.example)"/>
  <animate attributeName="href" values="javascript:unsafe()"/>
  <path xmlns="urn:other" d="unsafe"/>
</svg>`
	path := settingsFile(t, svg)
	mux := http.NewServeMux()
	brand := registerBrand(mux, BrandConfig{Logo: path, Favicon: path})
	c := client{h: mux}
	for _, path := range []string{brand.Logo, "/brand/favicon"} {
		res := c.send("GET", path, nil)
		csp := res.Header().Get("Content-Security-Policy")
		if res.Code != 200 || res.Header().Get("Content-Type") != "image/svg+xml" ||
			!strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") {
			t.Fatalf("%s: wrong headers %v", path, res.Header())
		}
		body := res.Body.String()
		for _, bad := range []string{"script", "unsafe", "foreignObject", "href", "style", "blocked", "onload", "onclick", "<image", "<rect", "<animate"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s preserved %q: %s", path, bad, body)
			}
		}
		for _, want := range []string{`viewBox="0 0 32 32"`, "R&amp;D", `<linearGradient id="brand">`, `fill="url(#brand)"`, `d="M1 1L4 6Z"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lost %q: %s", path, want, body)
			}
		}
	}
}

func TestInvalidBrandSVG(t *testing.T) {
	for _, svg := range []string{
		`<html><svg/></html>`, `<svg xmlns="urn:other"/>`, `<svg><path></svg>`,
		`<svg/><svg/>`, `<svg/>trailing`, `<svg id="a" id="b"/>`,
		`<!DOCTYPE svg SYSTEM "https://blocked.example"><svg/>`,
		"<svg>" + strings.Repeat("<g>", 64) + strings.Repeat("</g>", 64) + "</svg>",
	} {
		if _, err := sanitizeSVG([]byte(svg)); err == nil {
			t.Errorf("accepted invalid SVG %q", svg)
		}
	}
}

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
