// Command community reads portable documents from disk and speaks Relay's REST API.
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

const usage = `community preview FILE.md > preview.html
community pull SLUG > FILE.md
community draft [-slug SLUG -version N] FILE.md
community publish [-slug SLUG -version N] FILE.md

Remote operations require COMMUNITY_URL and COMMUNITY_TOKEN.`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("community", flag.ContinueOnError)
	slug := flags.String("slug", "", "article slug to update")
	version := flags.Int("version", 0, "expected article version")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New(usage)
	}
	target := flags.Arg(0)
	if args[0] == "pull" {
		return request(out, "GET", target, nil)
	}
	if args[0] != "draft" && args[0] != "publish" && args[0] != "preview" {
		return errors.New(usage)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	d, err := document.Parse(string(raw))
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
	if (*slug == "") != (*version == 0) || *version < 0 {
		return errors.New("updates require both -slug and a positive -version")
	}
	status, method := "draft", "POST"
	if args[0] == "publish" {
		status = "published"
	}
	if *slug != "" {
		method = "PUT"
	}
	payload := struct {
		document.Document
		Version int    `json:"version"`
		Status  string `json:"status"`
	}{d, *version, status}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return request(out, method, *slug, b)
}
func request(out io.Writer, method, slug string, b []byte) error {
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
	if res.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("%s %s", res.Status, msg)
	}
	if version := res.Header.Get("X-Article-Version"); version != "" {
		fmt.Fprintln(os.Stderr, "Version", version)
	}
	_, err = io.Copy(out, res.Body)
	return err
}
