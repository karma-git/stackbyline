// Command community reads Markdown from files or stdin and speaks Stackbyline's REST API.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
)

const usage = `community add [--publish | --export] [--title TITLE] [--description TEXT] [--language ru|en] [--tags go,db] [FILE.md | - | --body TEXT]
community find [--repository team/project --path FILE [--symbol NAME]] [--query TEXT] [--lang ru|en] [--json]
community note [--repository team/project --path FILE [--symbol NAME]] [--language LANG] < selection > note.md
community check FILE.md
community check --git [--json] FILE.md|DIRECTORY
community check --git [--json] --path articles/FILE.md -
community preview FILE.md > preview.html
community zed file|symbol|search|note|check|preview|draft
community pull [--edit | --lang ru|en] SLUG > FILE.md
community translation pull --slug SLUG [--source] > FILE.md
community translation --slug SLUG --version N --language ru|en FILE.md
community revision -slug SLUG -version N FILE.md
community draft [-slug SLUG -version N] FILE.md
community publish [-slug SLUG -version N] FILE.md

add creates a new draft by default. Use --publish to put it in the feed.
Use - to read Markdown from stdin. Run community add --help for examples.
Remote operations require COMMUNITY_URL and COMMUNITY_TOKEN.
Set COMMUNITY_REPOSITORY to supply a default repository for --path.`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		if !errors.Is(err, errCheck) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, err := fmt.Fprintln(out, usage)
		return err
	case "translation":
		return translationCommand(args[1:], in, out)
	case "add":
		return add(args[1:], in, out)
	case "find", "note":
		return codeCommand(args, in, out)
	case "zed":
		return zed(args[1:], in, out)
	case "check":
		return check(args[1:], in, out)
	case "pull", "preview", "draft", "publish", "revision":
	default:
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("community "+args[0], flag.ContinueOnError)
	var slug, language string
	var version int
	var editing bool
	if args[0] == "pull" {
		flags.StringVar(&language, "lang", "", "published language (ru or en)")
		flags.BoolVar(&editing, "edit", false, "pull latest private working copy as the author")
	}
	if args[0] == "draft" || args[0] == "publish" || args[0] == "revision" {
		flags.StringVar(&slug, "slug", "", "article slug to update")
		flags.IntVar(&version, "version", 0, "expected article version")
	}
	flags.Usage = func() { fmt.Fprintln(flags.Output(), usage) }
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 || flags.Arg(0) == "" {
		return errors.New(usage)
	}
	if args[0] == "pull" {
		query := ""
		if editing {
			if language != "" {
				return errors.New("choose --edit or --lang")
			}
			query = "?edit=1"
		} else if language != "" {
			if !articleLanguage(language) {
				return errors.New("--lang must be ru or en")
			}
			query = "?lang=" + language
		}
		return request(out, "GET", flags.Arg(0), nil, query)
	}
	if (flags.NFlag() > 0 || args[0] == "revision") && (slug == "" || version <= 0) {
		return errors.New("updates require both -slug and a positive -version")
	}
	d, err := readDocument(flags.Arg(0), in)
	if err != nil {
		return err
	}
	if args[0] == "preview" {
		return render(out, d, false)
	}
	status := args[0]
	if status == "publish" {
		status = "published"
	}
	return save(out, d, slug, version, status)
}

func save(out io.Writer, d document.Document, slug string, version int, status string) error {
	if err := d.Normalize(status == "published"); err != nil {
		return err
	}
	method := "POST"
	if slug != "" {
		method = "PUT"
	}
	payload := struct {
		document.Document
		Version int    `json:"version"`
		Status  string `json:"status"`
	}{d, version, status}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return request(out, method, slug, b, "")
}

func request(out io.Writer, method, slug string, b []byte, query string) error {
	path := "/api/articles"
	if slug != "" {
		if strings.ContainsAny(slug, "/.") {
			return errors.New("invalid slug")
		}
		path += "/" + url.PathEscape(slug)
	}
	if method == "GET" {
		path += "/export" + query
	}
	res, err := remote(method, path, b)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if version := res.Header.Get("X-Article-Version"); version != "" {
		fmt.Fprintln(os.Stderr, "Version", version)
	}
	if method != http.MethodGet {
		_, err = io.Copy(out, io.LimitReader(res.Body, 4096))
		return err
	}
	_, err = io.Copy(out, res.Body)
	return err
}

func origin() (string, error) {
	base := strings.TrimSuffix(os.Getenv("COMMUNITY_URL"), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(base, "?#") ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return "", errors.New("set COMMUNITY_URL to an HTTPS origin (HTTP for localhost)")
	}
	return base, nil
}

func remote(method, path string, b []byte) (*http.Response, error) {
	base, err := origin()
	if err != nil {
		return nil, err
	}
	token := os.Getenv("COMMUNITY_TOKEN")
	if token == "" {
		return nil, errors.New("set COMMUNITY_TOKEN to a Stackbyline API token from Account > API tokens")
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Community", "1")
	req.Header.Set("Content-Type", "application/json")
	c := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden && method != http.MethodGet {
		return nil, errors.New("403 Forbidden: use a Draft token for private drafts or Publish to publish (author or admin)")
	}
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
	return nil, fmt.Errorf("%s %s", res.Status, singleLine(strings.ReplaceAll(string(msg), token, "[redacted]")))
}
