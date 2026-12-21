package app

import (
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/karma-git/stackbyline/internal/store/db"
)

//go:embed swagger.html swagger.js swagger.css
var docsUI embed.FS

var docsPage = template.Must(template.ParseFS(docsUI, "swagger.html"))

func (s *server) registerDocs(mux *http.ServeMux, files fs.FS) error {
	source, err := fs.ReadFile(files, "docs/openapi.yaml")
	if err != nil {
		return errors.New("missing OpenAPI spec, run npm --prefix web run build first")
	}
	spec, err := s.openAPI(mux, source)
	if err != nil {
		return err
	}
	// Keep private installations behind their existing session check.
	private := !s.Public && !s.Demo
	mux.HandleFunc("GET /docs", s.handle(func(w http.ResponseWriter, r *http.Request, _ db.User) error {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		return docsPage.Execute(w, s.brand)
	}, private))
	mux.Handle("GET /docs/{$}", http.RedirectHandler("/docs", http.StatusPermanentRedirect))
	mux.Handle("GET /docs/", http.NotFoundHandler())
	serve := func(route string, src fs.FS, name, mime string) {
		mux.HandleFunc("GET "+route, s.handle(func(w http.ResponseWriter, r *http.Request, _ db.User) error {
			w.Header().Set("Content-Type", mime)
			http.ServeFileFS(w, r, src, name)
			return nil
		}, private))
	}
	mux.HandleFunc("GET /openapi.yaml", s.handle(func(w http.ResponseWriter, _ *http.Request, _ db.User) error {
		w.Header().Set("Content-Type", "application/yaml")
		_, err := w.Write(spec)
		return err
	}, private))
	serve("/docs/swagger.js", docsUI, "swagger.js", "text/javascript; charset=utf-8")
	serve("/docs/swagger.css", docsUI, "swagger.css", "text/css; charset=utf-8")
	serve("/docs/swagger-ui-bundle.js", files, "docs/swagger-ui-bundle.js", "text/javascript; charset=utf-8")
	serve("/docs/swagger-ui.css", files, "docs/swagger-ui.css", "text/css; charset=utf-8")
	for _, file := range []string{"LICENSE", "NOTICE", "swagger-ui-bundle.js.LICENSE.txt"} {
		serve("/docs/"+file, files, "docs/"+file, "text/plain; charset=utf-8")
	}
	return nil
}

// Match the actual method and path in the startup mux. A path parameter's
// OpenAPI name need not match Go's (e.g. {articleId} and {id}).
func (c Config) openAPI(mux *http.ServeMux, source []byte) ([]byte, error) {
	var doc object
	if err := yaml.Unmarshal(source, &doc); err != nil {
		return nil, err
	}
	paths, ok := doc["paths"].(object)
	if !ok {
		return nil, errors.New("invalid OpenAPI paths")
	}
	for path, item := range paths {
		methods, ok := item.(object)
		if !ok {
			return nil, errors.New("invalid OpenAPI path item")
		}
		enabled := false
		for method, operation := range methods {
			if method == "parameters" {
				continue
			}
			req := &http.Request{Method: strings.ToUpper(method), URL: &url.URL{Path: path}}
			if _, pattern := mux.Handler(req); pattern == "" {
				delete(methods, method)
				continue
			}
			enabled = true
			op, _ := operation.(object)
			if path == "/media/{asset}" || path == "/audio/{asset}" || strings.HasPrefix(path, "/api/reader") {
				access := []object{{"session": []string{}}}
				if c.Reader && path != "/media/{asset}" {
					access = append(access, object{"token": []string{}})
				}
				if c.Public {
					access = append(access, object{})
				}
				op["security"] = access
			}
			params, _ := op["parameters"].([]any)
			for _, p := range params {
				param, _ := p.(object)
				schema, _ := param["schema"].(object)
				if schema != nil && param["name"] == "view" {
					schema["enum"] = c.articleViews()
				}
			}
		}
		if !enabled {
			delete(paths, path)
		}
	}
	filterSchemaFields(doc, c.features())
	return yaml.Marshal(doc)
}

// Extensions on fields and components also keep disabled data out of
// generated examples for routes shared by several features.
func filterSchemaFields(node any, features map[string]bool) {
	switch n := node.(type) {
	case object:
		for name, value := range n {
			child, _ := value.(object)
			if name == "ArticleLanguage" && child != nil && !features["translation"] {
				child["enum"] = []string{"ru"}
			}
			if feature, ok := child["x-feature"].(string); ok && !features[feature] {
				delete(n, name)
				continue
			}
			filterSchemaFields(value, features)
		}
	case []any:
		for _, value := range n {
			filterSchemaFields(value, features)
		}
	}
}
