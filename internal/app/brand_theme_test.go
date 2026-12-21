package app

import (
	"bytes"
	"encoding/binary"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exampleTheme(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../theme.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestThemeSources(t *testing.T) {
	path := settingsFile(t, exampleTheme(t))
	cfg := settingsFile(t, "brand_theme: "+path+"\n")
	for _, tc := range []struct {
		name string
		args []string
		env  environment
	}{
		{"YAML", []string{"--config", cfg}, environment{}},
		{"env", []string{"--config", settingsFile(t, "brand_theme: missing")}, environment{"BRAND_THEME": path}},
		{"flag", []string{"--brand-theme", path}, environment{"BRAND_THEME": "missing"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.env["BRAND_ACCENT"] = "#003399"
			var warnings bytes.Buffer
			prev := log.Writer()
			log.SetOutput(&warnings)
			defer log.SetOutput(prev)
			args := append([]string{"--check-config", "--demo", "--base-url=http://localhost"}, tc.args...)
			opt, err := ParseStartup(args, tc.env.lookup, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			b := opt.Config.Brand
			if !opt.CheckConfig || b.Theme != path || b.assets == nil {
				t.Fatal("theme was not checked")
			}
			mux := http.NewServeMux()
			registerBrand(mux, b)
			c := client{h: mux}
			css := c.send("GET", "/brand/theme.css", nil).Body.String()
			for _, want := range []string{`[data-theme="light"]{--bg:#f8f9f9`, `[data-theme="dark"]{--bg:#070a0c`,
				"--link:#1172cc", "--link:#ffde02", "--accent:#ffde02", "--on-accent:#000000", "--line:#ffffff1f", `--brand-font:"Inter", system-ui, sans-serif`} {
				if !strings.Contains(css, want) {
					t.Errorf("missing %s", want)
				}
			}
			if strings.Contains(css, "#003399") || !strings.Contains(warnings.String(), "BRAND_THEME overrides BRAND_ACCENT") {
				t.Error("theme must supersede the shorthand and warn")
			}
		})
	}
}

func TestThemeInvalid(t *testing.T) {
	src := exampleTheme(t)
	lightOnly, _, _ := strings.Cut(src, "dark:")
	for _, tc := range []struct{ name, from, to, want string }{
		{"missing dark", src, lightOnly, "dark: expected a mapping"},
		{"unknown key", "focus:", "hover:", "unknown field"},
		{"duplicate key", "light:", "light: {}\nlight:", "duplicate field"},
		{"missing ink", `ink: "#141d22"`, "", "light: ink/bg"},
		{"invalid value", "#141d22a3", "red", "light: muted"},
		{"unquoted", `"#f8f9f9"`, "#f8f9f9", "light: bg"},
		{"injection", "#1172cc", "#1172cc;}body{", "light: link"},
		{"transparent surface", "#ffffff", "#ffffff80", "light: link/surface"},
		{"ink", "#edf0f2", "#070a0c", "dark: ink/bg"},
		{"link", "#1172cc", "#777777", "light: link/surface"},
		{"alpha", "#1172cc", "#00000088", "light: link/surface"},
		{"button", "#000000", "#ffde02", "light: on-accent/accent"},
		{"anchor", "light:", "light: &palette", "anchors"},
		{"multiple documents", "light:", "---\n{}\n---\nlight:", "one YAML mapping"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := settingsFile(t, strings.Replace(src, tc.from, tc.to, 1))
			env := environment{"DEMO": "true", "BASE_URL": "http://localhost", "BRAND_THEME": path}
			for _, args := range [][]string{nil, {"--check-config"}} {
				_, err := ParseStartup(args, env.lookup, io.Discard)
				if err == nil || !strings.Contains(err.Error(), "BRAND_THEME") || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("%v: expected %q, got %v", args, tc.want, err)
				}
			}
		})
	}
	for _, color := range []string{"#767676", "#00000089"} {
		if _, err := loadTheme(settingsFile(t, strings.Replace(src, "#1172cc", color, 1))); err != nil {
			t.Errorf("%s should pass on white: %v", color, err)
		}
	}
	if _, err := New(t.Context(), Config{Brand: BrandConfig{Theme: "missing.yaml"}}, nil); err == nil || !strings.Contains(err.Error(), "BRAND_THEME") {
		t.Fatalf("direct construction bypassed theme validation: %v", err)
	}
}

func TestThemeMinimal(t *testing.T) {
	const theme = `
light: {bg: "#FFFFFF", surface: "#FFFFFF", ink: "#000000", link: "#003399", accent: "#FFDE02", on-accent: "#000000"}
dark: {bg: "#000000", surface: "#000000", ink: "#ffffff", link: "#ffffff", accent: "#ffde02", on-accent: "#000000"}
`
	assets, err := loadTheme(settingsFile(t, theme))
	if err != nil {
		t.Fatal(err)
	}
	if len(assets.fonts) != 0 || !bytes.HasPrefix(assets.css, []byte(themeCSS)) || bytes.Contains(assets.css, []byte("--brand-font")) {
		t.Fatal("theme should retain defaults for optional settings")
	}
}

func TestThemeFonts(t *testing.T) {
	palettes, _, _ := strings.Cut(exampleTheme(t), "font:")
	const family = `font:
  family: "Company Sans, system-ui, sans-serif"
  files:
`
	path := settingsFile(t, palettes+family+`    - company.woff2
    - {path: italic.woff2, style: italic, weight: 600}
`)
	// Only the fixed header is read by the server. The browser test renders
	// the real Inter variable font bundled with the web client.
	header := make([]byte, 64)
	copy(header, "wOF2")
	binary.BigEndian.PutUint32(header[8:], uint32(len(header)))
	binary.BigEndian.PutUint16(header[12:], 1)
	binary.BigEndian.PutUint32(header[20:], 8)
	for _, file := range []string{"company.woff2", "italic.woff2"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), file), header, 0600); err != nil {
			t.Fatal(err)
		}
	}
	b := BrandConfig{Theme: path}
	if err := b.prepareTheme(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(path), "company.woff2")); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerBrand(mux, b)
	c := client{h: mux}
	css := c.send("GET", "/brand/theme.css", nil).Body.String()
	if !strings.Contains(css, `url("/brand/fonts/0.woff2")`) || !strings.Contains(css, "font-style:italic;font-weight:600") ||
		strings.Contains(css, "company.woff2") || strings.Contains(css, "://") {
		t.Fatal("unexpected stylesheet for local fonts")
	}
	res := c.send("GET", "/brand/fonts/0.woff2", nil)
	if res.Code != 200 || res.Header().Get("Content-Type") != "font/woff2" || !bytes.Equal(res.Body.Bytes(), header) {
		t.Fatal("font snapshot missing")
	}
	for _, path := range []string{"/brand/fonts/company.woff2", "/brand/fonts/2.woff2"} {
		if c.send("GET", path, nil).Code != 404 {
			t.Errorf("unexpected font at %s", path)
		}
	}
}

func TestThemeInvalidFonts(t *testing.T) {
	palettes, _, _ := strings.Cut(exampleTheme(t), "font:")
	for _, font := range []string{
		`{family: "Acme; } @import url(bad)"}`,
		`{family: "Acme,,serif"}`,
		`{family: "Acme", files: ["https://bad.example/x.woff2"]}`,
		`{family: "Acme", files: ["//bad.example/x.woff2"]}`,
		`{family: "Acme", files: ["missing.woff2"]}`,
		`{family: "Acme", files: ["invalid.woff2"]}`,
		`{family: "Acme", files: ["x.ttf"]}`,
		`{family: "Acme", files: [{path: x.woff2, weight: 1001}]}`,
		`{family: "Acme", files: [{path: x.woff2, style: "italic;"}]}`,
		`{family: "system-ui", files: [x.woff2]}`,
	} {
		path := settingsFile(t, palettes+"font: "+font)
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), "invalid.woff2"), []byte("wOF2 garbage"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadTheme(path); err == nil || !strings.Contains(err.Error(), "font:") {
			t.Errorf("expected a font error for %s, got %v", font, err)
		}
	}
}
