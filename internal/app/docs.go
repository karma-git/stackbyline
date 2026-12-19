package app

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"

	"github.com/karma-git/stackbyline/internal/store/db"
)

//go:embed swagger.html swagger.js swagger.css
var docsUI embed.FS

var docsPage = template.Must(template.ParseFS(docsUI, "swagger.html"))

func (s *server) registerDocs(mux *http.ServeMux, files fs.FS) {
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
	serve("/openapi.yaml", files, "docs/openapi.yaml", "application/yaml")
	serve("/docs/swagger.js", docsUI, "swagger.js", "text/javascript; charset=utf-8")
	serve("/docs/swagger.css", docsUI, "swagger.css", "text/css; charset=utf-8")
	serve("/docs/swagger-ui-bundle.js", files, "docs/swagger-ui-bundle.js", "text/javascript; charset=utf-8")
	serve("/docs/swagger-ui.css", files, "docs/swagger-ui.css", "text/css; charset=utf-8")
	for _, file := range []string{"LICENSE", "NOTICE", "swagger-ui-bundle.js.LICENSE.txt"} {
		serve("/docs/"+file, files, "docs/"+file, "text/plain; charset=utf-8")
	}
}
