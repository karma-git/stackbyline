package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/karma-git/stackbyline/internal/document"
)

func codeCommand(args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("community "+args[0], flag.ContinueOnError)
	var ref document.CodeRef
	var language, query string
	var asJSON bool
	flags.StringVar(&ref.Repository, "repository", "", "logical repository name (default COMMUNITY_REPOSITORY)")
	flags.StringVar(&ref.Path, "path", "", "repository-relative file path")
	flags.StringVar(&ref.Symbol, "symbol", "", "one exact symbol")
	if args[0] == "find" {
		flags.StringVar(&language, "lang", "", "prefer ru or en when available")
		flags.StringVar(&query, "query", "", "words to search for in articles")
		flags.BoolVar(&asJSON, "json", false, "return JSON instead of terminal links")
	} else {
		flags.StringVar(&language, "language", "", "language of the code on stdin")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(usage)
	}
	if ref.Path != "" && ref.Repository == "" {
		ref.Repository = os.Getenv("COMMUNITY_REPOSITORY")
	}
	if ref != (document.CodeRef{}) {
		if err := ref.Validate(); err != nil {
			return err
		}
	}
	if args[0] == "find" {
		return find(out, ref, query, language, asJSON)
	}
	return note(out, in, ref, language)
}

type match struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	Slug           string `json:"slug"`
	URL            string `json:"url"`
	English        bool   `json:"en_match,omitempty"`
	Language       string `json:"language,omitempty"`
	SourceLanguage string `json:"source_language,omitempty"`
}

var validSlug = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func singleLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }), " ")
}

func find(out io.Writer, ref document.CodeRef, query, language string, asJSON bool) error {
	query = strings.TrimSpace(query)
	if (query == "" && ref.Path == "") || len(query) > 256 {
		return errors.New("provide --path and a repository, or a search query of up to 256 bytes")
	}
	q := url.Values{}
	if language != "" {
		if !articleLanguage(language) {
			return errors.New("--lang must be ru or en")
		}
		q.Set("lang", language)
	}
	if query != "" {
		q.Set("q", query)
	}
	if ref.Path != "" {
		q.Set("repository", ref.Repository)
		q.Set("path", ref.Path)
		if ref.Symbol != "" {
			q.Set("symbol", ref.Symbol)
		}
	}
	res, err := remote(http.MethodGet, "/api/articles?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if ref.Path != "" && res.Header.Get("X-Stackbyline-Related") != "1" {
		return errors.New("server did not confirm code search support. Update Stackbyline or use text search")
	}
	var items []match
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || json.Unmarshal(data, &items) != nil || items == nil {
		return errors.New("invalid search results from Stackbyline. Check COMMUNITY_URL")
	}
	for i := range items {
		m := &items[i]
		if !validSlug.MatchString(m.Slug) {
			return errors.New("invalid article slug in search results")
		}
		m.Title, m.Description = singleLine(m.Title), singleLine(m.Description)
		m.URL = res.Request.URL.ResolveReference(&url.URL{Path: "/article/" + m.Slug}).String()
		if articleLanguage(m.Language) && m.Language != m.SourceLanguage {
			m.URL += "?lang=" + m.Language
		} else if m.English {
			m.URL += "?lang=en"
		}
	}
	if asJSON {
		return json.NewEncoder(out).Encode(items)
	}
	if len(items) == 0 {
		_, err = fmt.Fprintln(out, "No articles found. Try a file search without a symbol or a different text query.")
	}
	for _, m := range items {
		if _, err = fmt.Fprintf(out, "%s\n  %s\n", m.Title, m.URL); err != nil {
			break
		}
	}
	return err
}

var fenceLanguage = regexp.MustCompile(`^[a-zA-Z0-9_+#.-]{1,40}$`)

func note(out io.Writer, in io.Reader, ref document.CodeRef, language string) error {
	code, err := io.ReadAll(io.LimitReader(in, document.MaxBody+1))
	if err != nil {
		return err
	}
	selected := string(code)
	if len(code) > document.MaxBody || strings.TrimSpace(selected) == "" || !utf8.Valid(code) {
		return errors.New("select a non-empty UTF-8 code snippet up to 256 KiB")
	}
	if !fenceLanguage.MatchString(language) {
		language = ""
	}
	d := document.Document{}
	d.Title = "Decision record"
	if ref.Path != "" {
		// Prefer a single selected identifier or the key of one YAML setting.
		// Arbitrary code blocks only link to the file.
		if text := strings.TrimSpace(selected); ref.Symbol == "" && !strings.ContainsAny(text, "\r\n") {
			if strings.EqualFold(language, "yaml") {
				text, _, _ = strings.Cut(text, ":")
			}
			ref.Symbol = text
			if ref.Validate() != nil {
				ref.Symbol = ""
			}
		}
		d.Related = []document.CodeRef{ref}
		name := ref.Symbol
		if name == "" {
			name = path.Base(ref.Path)
		}
		if utf8.RuneCountInString(name) < 160 {
			d.Title = "Decision for " + name
		}
	}
	// A selection from Markdown can itself contain a fenced block.
	longest, run := 2, 0
	for _, c := range code {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if !strings.HasSuffix(selected, "\n") {
		selected += "\n"
	}
	d.Body = "## Context\n\nWhat problem did we encounter?\n\n" + fence + strings.ToLower(language) + "\n" +
		selected + fence + "\n\n## Decision\n\nWhat did we choose and why?\n\n## Verification\n\nHow did we check the result?\n"
	if err := d.Normalize(false); err != nil {
		return err
	}
	data, err := d.Export()
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}
