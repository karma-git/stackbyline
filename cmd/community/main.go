// Command community reads Markdown from files or stdin and speaks Relay's REST API.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/karma-git/engineering-community/internal/document"
)

const usage = `community add [--publish | --export] [--title TITLE] [--description TEXT] [--tags go,db] [FILE.md | - | --body TEXT]
community preview FILE.md > preview.html
community pull [--edit] SLUG > FILE.md
community revision -slug SLUG -version N FILE.md
community draft [-slug SLUG -version N] FILE.md
community publish [-slug SLUG -version N] FILE.md

add creates a new draft by default. Use --publish to put it in the feed.
Use - to read Markdown from stdin. Run community add --help for examples.
Remote operations require COMMUNITY_URL and COMMUNITY_TOKEN.`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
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
	case "add":
		return add(args[1:], in, out)
	case "pull", "preview", "draft", "publish", "revision":
	default:
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("community "+args[0], flag.ContinueOnError)
	var slug string
	var version int
	var editing bool
	if args[0] == "pull" {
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
		return request(out, "GET", flags.Arg(0), nil, editing)
	}
	if (flags.NFlag() > 0 || args[0] == "revision") && (slug == "" || version <= 0) {
		return errors.New("updates require both -slug and a positive -version")
	}
	d, err := readDocument(flags.Arg(0), in)
	if err != nil {
		return err
	}
	if args[0] == "preview" {
		body, err := document.Render(d.Body)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><style>body{max-width:740px;margin:40px auto;font:18px/1.65 system-ui;padding:20px}pre{background:#eee;overflow:auto;padding:16px}</style><h1>%s</h1><p>%s</p>%s`, html.EscapeString(d.Title), html.EscapeString(d.Description), body)
		return err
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
	return request(out, method, slug, b, false)
}

func request(out io.Writer, method, slug string, b []byte, editing bool) error {
	origin, token := strings.TrimSuffix(os.Getenv("COMMUNITY_URL"), "/"), os.Getenv("COMMUNITY_TOKEN")
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || token == "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return errors.New("set COMMUNITY_URL to an HTTPS origin (HTTP for localhost) and set COMMUNITY_TOKEN")
	}
	path := "/api/articles"
	if slug != "" {
		if strings.ContainsAny(slug, "/.") {
			return errors.New("invalid slug")
		}
		path += "/" + url.PathEscape(slug)
	}
	if method == "GET" {
		path += "/export"
		if editing {
			path += "?edit=1"
		}
	}
	req, err := http.NewRequest(method, origin+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Community", "1")
	req.Header.Set("Content-Type", "application/json")
	c := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden && method != http.MethodGet {
		return errors.New("403 Forbidden: use an active Publish token from Account > API tokens (author or admin)")
	}
	if res.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("%s %s", res.Status, msg)
	}
	if version := res.Header.Get("X-Article-Version"); version != "" {
		fmt.Fprintln(os.Stderr, "Version", version)
	}
	// Save receipts include optional links back to the web editor.
	if method != http.MethodGet {
		_, err = io.Copy(out, io.LimitReader(res.Body, 4096))
		return err
	}
	_, err = io.Copy(out, res.Body)
	return err
}
