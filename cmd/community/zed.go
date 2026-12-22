package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/karma-git/stackbyline/internal/document"
)

// Zed exports task variables to the environment. Never interpolate a selection
// or a filename into a shell command, even inside quotes.
func zed(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	action := args[0]
	switch action {
	case "search":
		fmt.Fprint(out, "Search Stackbyline: ")
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil {
			return err
		}
		return find(out, document.CodeRef{}, line, "", false)
	case "file", "symbol", "note":
		ref := document.CodeRef{
			Repository: os.Getenv("COMMUNITY_REPOSITORY"),
			Path:       filepath.ToSlash(os.Getenv("ZED_RELATIVE_FILE")),
		}
		if action == "note" && (ref.Repository == "" || ref.Path == "") {
			ref = document.CodeRef{} // local notes also work outside a configured worktree
		} else {
			if ref.Repository == "" {
				return errors.New("set COMMUNITY_REPOSITORY to a name such as team/project")
			}
			if action == "symbol" {
				ref.Symbol = strings.TrimSpace(os.Getenv("ZED_SELECTED_TEXT"))
				if ref.Symbol == "" {
					return errors.New("select an identifier or use the file search")
				}
			}
			if err := ref.Validate(); err != nil {
				return err
			}
		}
		if action == "note" {
			var data bytes.Buffer
			if err := note(&data, strings.NewReader(os.Getenv("ZED_SELECTED_TEXT")), ref, os.Getenv("ZED_LANGUAGE")); err != nil {
				return err
			}
			return zedFile(out, ".md", &data)
		}
		return find(out, ref, "", "", false)
	case "check", "preview", "draft":
		file := os.Getenv("ZED_FILE")
		ext := strings.ToLower(filepath.Ext(file))
		if !filepath.IsAbs(file) || (ext != ".md" && ext != ".markdown") {
			return errors.New("save the current buffer as a Markdown file first")
		}
		if action == "check" {
			dir := strings.TrimSuffix(filepath.ToSlash(os.Getenv("COMMUNITY_GIT_DIRECTORY")), "/")
			name := filepath.ToSlash(os.Getenv("ZED_RELATIVE_FILE"))
			if dir != "" && strings.HasPrefix(name, dir+"/") && gitFileName(name) {
				return checkGit(file, name, in, out, false)
			}
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			return errors.New("open a regular Markdown file first")
		}
		d, err := readDocument(file, in)
		if err != nil {
			return err
		}
		switch action {
		case "check":
			return render(out, d, true)
		case "preview":
			var data bytes.Buffer
			if err := render(&data, d, false); err != nil {
				return err
			}
			return zedFile(out, ".html", &data)
		}
		base, err := origin()
		if err != nil {
			return err
		}
		if strings.TrimSpace(d.Body) == "" {
			return errors.New("provide a non-empty Markdown body")
		}
		fmt.Fprintf(out, "Send the entire saved file %q to %s as a new private draft?\nReview the Markdown and any code for secrets. Type draft to confirm: ", file, base)
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil || strings.TrimSpace(line) != "draft" {
			return errors.New("cancelled. No draft was sent")
		}
		saved, err := createArticle(d, false)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Open private draft:", saved.URL)
		return err
	default:
		return errors.New(usage)
	}
}

// Zed opens stdin as an extensionless file. A private .md lets the editor
// activate Markdown snippets, check the note and preview it immediately.
func zedFile(out io.Writer, ext string, data io.Reader) error {
	f, err := os.CreateTemp("", "stackbyline-*"+ext)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	name, err := filepath.Abs(f.Name())
	if err != nil {
		return err
	}
	path := filepath.ToSlash(name)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // Windows drive letter
	}
	link := url.URL{Scheme: "file", Path: path}
	if ext == ".md" {
		// Remote worktrees may not have the Zed CLI. Keep the note accessible.
		if err := exec.Command("zed", "--add", name).Run(); err != nil {
			fmt.Fprintln(out, "Could not open Zed automatically. Open the file manually.")
		}
		_, err = fmt.Fprintln(out, "Local note (save a copy to keep it):", link.String())
		return err
	}
	_, err = fmt.Fprintln(out, "Open local preview (delete after reading):", link.String())
	return err
}
