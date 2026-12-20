package main

import (
	"errors"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/karma-git/stackbyline/internal/document"
)

func render(out io.Writer, d document.Document, check bool) error {
	if check {
		if err := d.Normalize(true); err != nil {
			return err
		}
	}
	body, err := document.Render(d.Body)
	if err != nil {
		return err
	}
	if check {
		if strings.TrimSpace(body) == "" {
			return errors.New("Markdown produced no publishable HTML")
		}
		_, err = fmt.Fprintln(out, "Markdown and metadata are valid.")
		return err
	}
	return preview.Execute(out, struct {
		document.Metadata
		HTML template.HTML
	}{d.Metadata, template.HTML(body)}) // document.Render sanitizes the body. Metadata stays escaped.
}

var preview = template.Must(template.New("article").Parse(`<!doctype html>
<html><head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · Stackbyline</title>
<style>
:root {color-scheme:light dark;--accent:#a33818;--key:#166289;--literal:#426a32}
body {max-width:740px;margin:2rem auto;font:17px/1.65 system-ui;padding:0 1.25rem 3rem;overflow-wrap:anywhere}
h1,h2,h3 {line-height:1.25;letter-spacing:-.025em}
header {border-bottom:1px solid #8796ad66;padding-bottom:1rem}
header b {color:var(--accent);font-size:.8rem;letter-spacing:.08em;text-transform:uppercase}
header p {font-size:1.15rem}
small,footer {font-size:.875rem;opacity:.85}
small,pre,code {font-family:ui-monospace,monospace}
small,pre {background:#8796ad24;border-radius:.4rem;padding:.2rem .55rem}
pre {overflow:auto;padding:1rem}
pre code,footer code {color:inherit;background:transparent}
.chroma :is(.nt,.na,.nf,.nc) {color:var(--key)}
.chroma :is(.k,.kd,.kn,.kt) {color:var(--accent)}
.chroma :is(.l,.s,.s1,.s2,.mi,.mf) {color:var(--literal)}
blockquote {margin:1rem 0;padding-left:1rem;border-left:3px solid #ef805a}
table {display:block;overflow:auto;border-collapse:collapse}
th,td {border:1px solid #8796ad66;padding:.3rem .6rem}
footer {margin-top:2rem;border-top:1px solid #8796ad66;padding-top:1rem}
@media (prefers-color-scheme:dark) {:root {--accent:#ffa88d;--key:#94d4ff;--literal:#a7d790}}
.vscode-dark {--accent:#ffa88d;--key:#94d4ff;--literal:#a7d790}
.vscode-light {--accent:#a33818;--key:#166289;--literal:#426a32}
</style></head>
<body><header><b>Stackbyline · Local preview</b>
<h1>{{.Title}}</h1>{{with .Description}}<p>{{.}}</p>{{end}}
{{range .Tags}}<small>{{.}}</small> {{end}}</header>
<main>{{.HTML}}</main>
{{with .Related}}<footer><strong>Related code</strong>
{{range .}}<div><code>{{.Repository}} / {{.Path}}{{with .Symbol}} · {{.}}{{end}}</code></div>{{end}}</footer>{{end}}
</body></html>`))
