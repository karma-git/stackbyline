package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/karma-git/stackbyline/internal/document"
)

func readDocument(path string, in io.Reader) (document.Document, error) {
	if path == "" {
		// With no explicit source, accept a pipeline but never hang at a terminal.
		if f, ok := in.(*os.File); ok {
			if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				return document.Document{}, errors.New("provide a Markdown file, --body TEXT or pipe Markdown to stdin (community add --help)")
			}
		}
	} else if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return document.Document{}, err
		}
		defer f.Close()
		in = f
	}
	// Match the server's import limit, including room for YAML frontmatter.
	const maxInput = document.MaxFile
	raw, err := io.ReadAll(io.LimitReader(in, maxInput+1))
	if err != nil {
		return document.Document{}, err
	}
	if len(raw) > maxInput {
		return document.Document{}, errors.New("document exceeds 256 KiB of Markdown plus frontmatter")
	}
	return document.Parse(string(raw))
}

func add(args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("community add", flag.ContinueOnError)
	publish := flags.Bool("publish", false, "publish immediately instead of creating a private draft")
	export := flags.Bool("export", false, "write portable Markdown to stdout without contacting Stackbyline")
	title := flags.String("title", "", "article title (overrides YAML)")
	description := flags.String("description", "", "short summary (overrides YAML)")
	language := flags.String("language", "", "original language (ru or en), default auto-detect")
	tags := flags.String("tags", "", "comma-separated tags (replace YAML tags)")
	body := flags.String("body", "", "inline Markdown body instead of a file or stdin")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), `Create a new Stackbyline article. The default is a private draft.

  community add article.md
  community add --title "First post" --body "Hello, Stackbyline!"
  community add --publish --title "Deploy notes" --tags go,infra notes.md
  git log -5 --oneline | community add --title "Recent changes" -
  community add --export --title "Deploy notes" notes.md > article.md

Use a Draft token for drafts or Publish for publishing. Set COMMUNITY_TOKEN and COMMUNITY_URL.
Each remote call creates a new article. Use community publish -slug SLUG -version N FILE.md to update it.`)
		flags.PrintDefaults()
	}
	// Accept both "add post.md --publish" and "add --publish post.md".
	var path string
	if len(args) > 0 && (args[0] == "-" || !strings.HasPrefix(args[0], "-")) {
		path, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *publish && *export {
		return errors.New("choose either --publish or --export")
	}
	if flags.NArg() > 1 || (flags.NArg() == 1 && path != "") {
		return errors.New("provide only one Markdown file")
	}
	if flags.NArg() == 1 {
		path = flags.Arg(0)
	}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	var d document.Document
	if set["body"] {
		if path != "" {
			return errors.New("choose either --body, a file or stdin")
		}
		d.Body = *body
	} else {
		var err error
		d, err = readDocument(path, in)
		if err != nil {
			return err
		}
	}
	if set["title"] {
		d.Title = *title
	}
	if set["description"] {
		d.Description = *description
	}
	if set["language"] {
		d.Language = *language
	}
	if set["tags"] {
		d.Tags = nil
		if *tags != "" {
			d.Tags = strings.Split(*tags, ",")
		}
	}
	if strings.TrimSpace(d.Body) == "" {
		return errors.New("provide a non-empty Markdown body")
	}
	if *export {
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
	saved, err := createArticle(d, *publish)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(saved)
}

type receipt struct {
	TranslationURL string `json:"translation_url,omitempty"`
	ID             int64  `json:"id"`
	Slug           string `json:"slug"`
	Version        int    `json:"version"`
	Status         string `json:"status"`
	URL            string `json:"url"`
}

func createArticle(d document.Document, publish bool) (receipt, error) {
	var result bytes.Buffer
	status := "draft"
	if publish {
		status = "published"
	}
	if err := save(&result, d, "", 0, status); err != nil {
		return receipt{}, err
	}
	var saved receipt
	if err := json.Unmarshal(result.Bytes(), &saved); err != nil || saved.ID <= 0 || !validSlug.MatchString(saved.Slug) || saved.Version < 1 {
		return receipt{}, errors.New("unexpected response from Stackbyline. Check COMMUNITY_URL and your articles before retrying")
	}
	path := "/edit/"
	saved.Status = status
	if publish {
		path = "/article/"
	}
	saved.URL = strings.TrimSuffix(os.Getenv("COMMUNITY_URL"), "/") + path + url.PathEscape(saved.Slug)
	return saved, nil
}
