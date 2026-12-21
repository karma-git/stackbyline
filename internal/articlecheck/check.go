package articlecheck

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/karma-git/stackbyline/internal/document"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
)

var separators = regexp.MustCompile("[^a-z0-9]+")

// Slug uses the repository-relative path, including the configured directory.
func Slug(file string) string {
	name := strings.ToLower(strings.TrimSuffix(path.Base(file), ".md"))
	slug := strings.Trim(separators.ReplaceAllString(name, "-"), "-")
	if slug == "" {
		sum := sha256.Sum256([]byte(file))
		slug = fmt.Sprintf("article-%x", sum[:6])
	}
	return slug
}

type Checked struct {
	Document    document.Document
	HTML        string
	Page        Page
	Diagnostics []Diagnostic
}

// Page is all the catalog retains after checking each article.
type Page struct {
	path, slug string
	headings   map[string]bool
	links      []link
}

type link struct {
	pos          Position
	slug, anchor string
}

// Use the actual IDs and surviving sources, including Goldmark's suffixes
// for repeated headings and the sanitizer's restrictions on attributes.
func attributes(rendered string) (map[string]bool, map[string]int) {
	headings, images := map[string]bool{}, map[string]int{}
	z := html.NewTokenizer(strings.NewReader(rendered))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return headings, images
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			for more {
				var key, value []byte
				key, value, more = z.TagAttr()
				if string(key) == "id" {
					headings[string(value)] = true
				}
				if string(name) == "img" && string(key) == "src" {
					images[string(value)]++
				}
			}
		}
	}
}

// Check validates and renders once for both the importer and local tools.
func Check(file string, raw []byte) Checked {
	result := Checked{Page: Page{path: file, slug: Slug(file)}}
	p := &result.Page
	add := func(d Diagnostic) {
		if len(result.Diagnostics) < 100 {
			result.Diagnostics = append(result.Diagnostics, d)
		}
	}
	if len(p.slug) > 80 {
		add(issue(file, "file.slug", "Shorten the filename to produce a URL slug of at most 80 characters."))
	}
	d, problem := ParseV1(file, raw)
	if problem != nil {
		add(*problem)
		return result
	}
	rendered, tree, err := document.RenderTree(d.Body)
	if err != nil || strings.TrimSpace(rendered) == "" {
		add(issue(file, "markdown.empty", "Add visible Markdown content. The sanitized preview is empty."))
		return result
	}
	result.Document, result.HTML = d, rendered
	headings, images := attributes(rendered)
	p.headings = headings
	base := &url.URL{Path: "/article/" + p.slug}
	pos := Position{1 + bytes.Count(raw[:len(raw)-len(d.Body)], []byte{'\n'}), 1}
	offset := 0
	// Links and images occur in source order. Count runes only once, including
	// when there are thousands of links on a single line.
	position := func(n ast.Node) Position {
		end := min(len(d.Body), max(offset, n.Pos()))
		for _, r := range d.Body[offset:end] {
			if r == '\n' {
				pos = Position{pos[0] + 1, 1}
			} else {
				pos[1]++
			}
		}
		offset = end
		return pos
	}
	_ = ast.Walk(tree, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Image:
			src := string(util.URLEscape(node.Destination, true))
			if images[src] == 0 {
				add(issue(file, "image.source", "Upload the image to Stackbyline as the assigned author and use its /media/ URL with 64 lowercase hex digits.").at(position(node), 2))
			} else {
				images[src]--
			}
			return ast.WalkSkipChildren, nil // alt text is not rendered as links
		case *ast.Link:
			href, err := url.Parse(string(util.URLEscape(node.Destination, true)))
			if err != nil || href.Scheme != "" || href.Host != "" {
				break
			}
			target := base.ResolveReference(href)
			slug, article := strings.CutPrefix(target.Path, "/article/")
			if !article || slug == "" || strings.Contains(slug, "/") {
				break
			}
			if slug == p.slug {
				if target.Fragment != "" && !headings[target.Fragment] {
					add(issue(file, "link.anchor", "Link to an existing heading ID in this article's preview.").at(position(node), 1))
				}
			} else {
				p.links = append(p.links, link{position(node), slug, target.Fragment})
			}
		}
		return ast.WalkContinue, nil
	})
	return result
}

// Catalog checks a proposed merge, including files untouched by the change.
// A remote article outside this catalog might exist on the site.
func Catalog(pages []Page) []Diagnostic {
	var issues []Diagnostic
	bySlug := make(map[string]Page, len(pages))
	for _, p := range pages {
		if other, ok := bySlug[p.slug]; ok {
			msg := fmt.Sprintf("Both %q and %q publish to /article/%s. Rename one file.", other.path, p.path, p.slug)
			issues = append(issues, issue(p.path, "file.collision", msg))
			continue
		}
		bySlug[p.slug] = p
	}
	for _, p := range pages {
		for _, l := range p.links {
			target, ok := bySlug[l.slug]
			if !ok {
				msg := fmt.Sprintf("Cannot verify /article/%s in this directory. Check its URL on the site.", l.slug)
				d := issue(p.path, "link.unknown", msg).at(l.pos, 1)
				d.Severity = "warning"
				issues = append(issues, d)
			} else if target.headings != nil && l.anchor != "" && !target.headings[l.anchor] {
				msg := fmt.Sprintf("Check the heading ID in %q's preview for /article/%s.", target.path, l.slug)
				issues = append(issues, issue(p.path, "link.anchor", msg).at(l.pos, 1))
			}
		}
	}
	return issues
}
