package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/karma-git/stackbyline/internal/document"
)

func articleLanguage(lang string) bool { return lang == "ru" || lang == "en" }

func translationCommand(args []string, in io.Reader, out io.Writer) error {
	pull := len(args) > 0 && args[0] == "pull"
	fs := flag.NewFlagSet("community translation", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), usage) }
	slug := fs.String("slug", "", "article slug")
	var source bool
	var version int
	var lang string
	if pull {
		args = args[1:]
		fs.BoolVar(&source, "source", false, "read the original instead of the latest translation")
	} else {
		fs.IntVar(&version, "version", 0, "expected original revision")
		fs.StringVar(&lang, "language", "", "target language (ru or en)")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !validSlug.MatchString(*slug) {
		return errors.New("provide a valid article --slug")
	}
	path := "/api/articles/" + *slug + "/translation"
	if pull {
		if fs.NArg() != 0 {
			return errors.New(usage)
		}
		return pullTranslation(out, path, source)
	}
	if fs.NArg() != 1 || version < 1 || !articleLanguage(lang) {
		return errors.New("provide --version N, --language ru or en, and a Markdown file")
	}
	d, err := readDocument(fs.Arg(0), in)
	if err != nil {
		return err
	}
	if d.Language != "" && d.Language != lang {
		return errors.New("frontmatter language must match --language")
	}
	if err = d.Normalize(true); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"version": version, "language": lang, "title": d.Title, "description": d.Description, "body_md": d.Body})
	if err != nil {
		return err
	}
	res, err := remote(http.MethodPut, path, data)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(out, io.LimitReader(res.Body, 4096))
	return err
}

func pullTranslation(out io.Writer, path string, source bool) error {
	if source {
		path += "?source=1"
	}
	res, err := remote(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var result struct {
		document.Document
		Version     int `json:"version"`
		Translation *struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Body        string `json:"body_md"`
		} `json:"translation"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&result); err != nil || result.Version < 1 {
		return errors.New("invalid translation response from Stackbyline")
	}
	d := result.Document
	if !source {
		t := result.Translation
		if t == nil || !articleLanguage(d.Language) {
			return errors.New("no translation for this version yet. Use --source to start from the original")
		}
		d.Title, d.Description, d.Body = t.Title, t.Description, t.Body
	}
	if err = d.Normalize(!source); err != nil {
		return err
	}
	data, err := d.Export()
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Version", result.Version)
	_, err = out.Write(data)
	return err
}
