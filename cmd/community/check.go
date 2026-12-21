package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/karma-git/stackbyline/internal/articlecheck"
	"github.com/karma-git/stackbyline/internal/document"
)

// Diagnostics have already been written, including in machine-readable mode.
var errCheck = errors.New("article check failed")

type checkReport struct {
	Version     string                    `json:"version"`
	Scope       string                    `json:"scope"`
	Diagnostics []articlecheck.Diagnostic `json:"diagnostics"`
}

func check(args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("community check", flag.ContinueOnError)
	git := flags.Bool("git", false, "validate Git articles using v1 rules")
	asJSON := flags.Bool("json", false, "write diagnostics as JSON (requires --git)")
	name := flags.String("path", "", "repository-relative .md path for stdin")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || flags.Arg(0) == "" {
		return errors.New(usage)
	}
	file := flags.Arg(0)
	if !*git {
		if *asJSON || *name != "" {
			return errors.New("--json and --path require --git")
		}
		d, err := readDocument(file, in)
		if err != nil {
			return err
		}
		return render(out, d, true)
	}
	if file == "-" {
		if !gitFileName(*name) {
			return errors.New("stdin requires --path with a repository-relative .md filename")
		}
	} else {
		if *name != "" {
			return errors.New("use --path only with stdin")
		}
		file = filepath.Clean(file)
		*name = repositoryPath(file)
	}
	return checkGit(file, *name, in, out, *asJSON)
}

func gitFileName(name string) bool {
	return fs.ValidPath(name) && strings.HasSuffix(name, ".md") && !strings.ContainsAny(name, "\\\x00")
}

// Slugs for non-ASCII filenames depend on the whole path. Support absolute
// paths and subdirectories of a checkout. Outside Git, run from its root.
func repositoryPath(file string) string {
	abs, err := filepath.Abs(file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if isCheckout(dir) {
			rel, _ := filepath.Rel(dir, abs)
			return filepath.ToSlash(rel)
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, abs); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(file)
}

func isCheckout(dir string) bool {
	marker := filepath.Join(dir, ".git")
	info, err := os.Lstat(marker)
	if err != nil {
		return false
	}
	if info.IsDir() {
		head, err := os.Lstat(filepath.Join(marker, "HEAD"))
		return err == nil && head.Mode().IsRegular()
	}
	// Linked worktrees and submodules have a gitfile instead of a directory.
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return false
	}
	data, err := os.ReadFile(marker)
	return err == nil && strings.HasPrefix(string(data), "gitdir: ")
}

func checkGit(file, name string, in io.Reader, out io.Writer, asJSON bool) error {
	report := checkReport{articlecheck.Version, "file", []articlecheck.Diagnostic{}}
	var pages []articlecheck.Page
	fail := func(path, message string) {
		report.Diagnostics = append(report.Diagnostics, articlecheck.Diagnostic{
			Path: path, Code: "file.read", Severity: "error", Message: message,
		})
	}
	read := func(path string, r io.Reader) {
		raw, err := io.ReadAll(io.LimitReader(r, document.MaxFile+1))
		if err != nil {
			fail(path, "Could not read the file.")
			return
		}
		checked := articlecheck.Check(path, raw)
		report.Diagnostics = append(report.Diagnostics, checked.Diagnostics...)
		pages = append(pages, checked.Page)
	}
	if file == "-" {
		read(name, in)
	} else {
		// WalkDir never follows symlinks. Reject .md symlinks and special
		// files explicitly, including when given as the root argument.
		err := filepath.WalkDir(file, func(local string, entry fs.DirEntry, err error) error {
			rel, _ := filepath.Rel(file, local)
			path := filepath.ToSlash(filepath.Join(name, rel))
			if err != nil {
				fail(path, "Could not access this path. Check its name and permissions.")
				return nil
			}
			if entry.IsDir() {
				if entry.Name() == ".git" && local != file {
					return filepath.SkipDir
				}
				report.Scope = "directory"
				return nil
			}
			if local != file && !strings.HasSuffix(path, ".md") {
				return nil
			}
			if !gitFileName(path) || !entry.Type().IsRegular() {
				fail(path, "Use a regular .md file inside the repository.")
				return nil
			}
			f, err := os.Open(local)
			if err != nil {
				fail(path, "Could not open this file. Check its permissions.")
				return nil
			}
			defer f.Close()
			read(path, f)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if report.Scope == "directory" {
		report.Diagnostics = append(report.Diagnostics, articlecheck.Catalog(pages)...)
	}
	return report.write(out, asJSON)
}

func (r checkReport) write(out io.Writer, asJSON bool) error {
	if asJSON {
		if err := json.NewEncoder(out).Encode(r); err != nil {
			return err
		}
	}
	var result error
	for _, d := range r.Diagnostics {
		if d.Severity == "error" {
			result = errCheck
		}
		if !asJSON {
			location := singleLine(d.Path)
			if d.Start[0] != 0 {
				location += fmt.Sprintf(":%d:%d", d.Start[0], d.Start[1])
			}
			if _, err := fmt.Fprintf(out, "%s: %s [%s] %s\n", location, d.Severity, d.Code, singleLine(d.Message)); err != nil {
				return err
			}
		}
	}
	if !asJSON && result == nil {
		_, result = fmt.Fprintln(out, "Git article check passed ("+r.Version+").")
	}
	return result
}
