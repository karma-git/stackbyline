package app

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestAPIDocs(t *testing.T) {
	source, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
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
				if path == "/openapi.yaml" && !bytes.Equal(source, w.Body.Bytes()) {
					t.Fatal("rebuild the web bundle to update OpenAPI")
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
