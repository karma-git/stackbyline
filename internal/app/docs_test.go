package app

import (
	"bytes"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/web"
	"go.yaml.in/yaml/v3"
)

func TestOpenAPIFeatures(t *testing.T) {
	pool := testPool(t)
	cfg := Config{Demo: true, Media: t.TempDir(), Speech: &fakeSpeech{}}
	for _, all := range []bool{false, true} {
		if all {
			cfg.Reader, cfg.Social, cfg.Comments, cfg.Endorsements = true, true, true, true
			cfg.Translator = &fakeTranslator{}
		}
		h, err := New(t.Context(), cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		raw := (client{h: h}).call(t, "GET", "/openapi.yaml", nil, 200)
		var doc struct {
			Components struct {
				Schemas map[string]struct{ Enum []string }
			}
			Paths map[string]struct {
				Get struct {
					Security   []map[string]any
					Parameters []struct {
						Name   string
						Schema struct{ Enum []string }
					}
				}
			}
		}
		if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		if languages := doc.Components.Schemas["ArticleLanguage"].Enum; !slices.Contains(languages, "ru") || !slices.Contains(languages, "en") {
			t.Fatalf("wrong language list %v", languages)
		}
		var views []string
		for _, p := range doc.Paths["/api/articles"].Get.Parameters {
			if p.Name == "view" {
				views = p.Schema.Enum
			}
		}
		if !slices.Equal(views, cfg.articleViews()) {
			t.Fatalf("wrong views %v", views)
		}
		security := doc.Paths["/audio/{asset}"].Get.Security
		if len(security) == 0 || security[0]["session"] == nil || (len(security) > 1) != all || (all && security[1]["token"] == nil) {
			t.Fatalf("wrong audio permissions %v", security)
		}
	}
}

func TestAPIDocs(t *testing.T) {
	source, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := fs.ReadFile(web.Files(), "docs/openapi.yaml")
	if err != nil || !bytes.Equal(embedded, source) {
		t.Fatal("rebuild the web bundle to update OpenAPI")
	}
	for _, mode := range []string{"public", "demo", "private"} {
		t.Run(mode, func(t *testing.T) {
			cfg := Config{Public: mode == "public", Demo: mode == "demo", Origin: "https://example.test", Media: t.TempDir(), Brand: BrandConfig{Name: "Team & Co"}}
			h, err := New(t.Context(), cfg, testPool(t))
			if err != nil {
				t.Fatal(err)
			}
			guest := client{h: h}
			for path, mime := range map[string]string{
				"/docs": "text/html", "/openapi.yaml": "application/yaml",
				"/docs/swagger.js": "text/javascript", "/docs/swagger-ui-bundle.js": "text/javascript",
				"/docs/swagger.css": "text/css", "/docs/swagger-ui.css": "text/css",
			} {
				w := guest.send("GET", path, nil)
				if w.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatalf("%s: missing cache policy", path)
				}
				if mode == "private" {
					if w.Code != 401 {
						t.Fatalf("private %s: %d", path, w.Code)
					}
					continue
				}
				if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) || w.Body.Len() == 0 {
					t.Fatalf("%s: %d %q", path, w.Code, w.Header().Get("Content-Type"))
				}
				if path == "/openapi.yaml" {
					var spec struct{ Paths map[string]any }
					if err := yaml.Unmarshal(w.Body.Bytes(), &spec); err != nil {
						t.Fatal(err)
					}
					for route, want := range map[string]bool{"/api/me": true, "/api/articles": true, "/api/demo": cfg.Demo, "/api/reader": false, "/api/git/imports": false, "/api/follow": false, "/api/articles/{articleId}/comments": false, "/privacy": false, "/api/translations": false, "/audio/{asset}": false} {
						if _, ok := spec.Paths[route]; ok != want {
							t.Errorf("documentation %s present=%t, want %t", route, ok, want)
						}
					}
				}
				if path == "/docs" && (!strings.Contains(w.Body.String(), "Team &amp; Co") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "connect-src 'self'")) {
					t.Fatal("wrong brand or CSP")
				}
			}
			guest.call(t, "GET", "/docs/", nil, 308)
			guest.call(t, "GET", "/docs/unlisted.js", nil, 404)
		})
	}
}

func TestTranslationDocs(t *testing.T) {
	pool := testPool(t)
	for _, mode := range []string{"off", "manual", "model"} {
		cfg := Config{Demo: true, Media: t.TempDir(), ManualTranslation: mode == "manual"}
		if mode == "model" {
			cfg.Translator = &fakeTranslator{}
		}
		h, err := New(t.Context(), cfg, pool)
		if err != nil {
			t.Fatal(err)
		}
		var spec struct {
			Paths      map[string]map[string]any
			Components struct {
				Schemas       map[string]any
				RequestBodies map[string]any `yaml:"requestBodies"`
			}
		}
		raw := (client{h: h}).call(t, "GET", "/openapi.yaml", nil, 200)
		if err := yaml.Unmarshal([]byte(raw), &spec); err != nil {
			t.Fatal(err)
		}
		path := "/api/articles/{slug}/translation"
		visible := mode != "off"
		for method, want := range map[string]bool{"get": visible, "put": visible, "post": mode == "model"} {
			if (spec.Paths[path][method] != nil) != want {
				t.Errorf("%s unexpected %s", mode, method)
			}
		}
		if (spec.Paths[path+"/approve"]["post"] != nil) != visible ||
			(spec.Components.Schemas["TranslationDraft"] != nil) != visible ||
			(spec.Components.RequestBodies["Revision"] != nil) != (mode == "model") {
			t.Error("wrong translation routes or schemas", mode)
		}
	}
}
