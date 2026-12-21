// Package document defines the portable format shared by the editor and server.
package document

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	chroma "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"go.yaml.in/yaml/v3"
)

const MaxBody = 256 << 10
const MaxFrontmatter = 16 << 10
const MaxFile = MaxBody + MaxFrontmatter + (1 << 10) // includes BOM and delimiters

type Metadata struct {
	Title       string    `json:"title" yaml:"title"`
	Description string    `json:"description" yaml:"description"`
	Tags        []string  `json:"tags" yaml:"tags"`
	Related     []CodeRef `json:"related,omitempty" yaml:"related,omitempty"`
}
type Document struct {
	Metadata `yaml:",inline"`
	Body     string `json:"body" yaml:"-"`
}

var Tag = regexp.MustCompile(`^[\pL\pN][\pL\pN+#._-]{0,39}$`)

func (d *Document) Normalize(publish bool) error {
	d.Title = strings.TrimSpace(d.Title)
	d.Description = strings.TrimSpace(d.Description)
	if len(d.Body) > MaxBody || !utf8.ValidString(d.Body) || strings.ContainsRune(d.Body+d.Title+d.Description, 0) {
		return errors.New("Markdown must be UTF-8 text up to 256 KiB")
	}
	if utf8.RuneCountInString(d.Title) > 180 || utf8.RuneCountInString(d.Description) > 400 {
		return errors.New("Title or description too long")
	}
	if publish && (d.Title == "" || strings.TrimSpace(d.Body) == "") {
		return errors.New("Add a title and body to publish")
	}
	tags := []string{}
	for _, v := range d.Tags {
		t := strings.ToLower(strings.TrimSpace(v))
		if !Tag.MatchString(t) {
			return errors.New("Use short tags without spaces")
		}
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	if len(tags) > 8 {
		return errors.New("Use at most eight tags")
	}
	d.Tags = tags
	if len(d.Related) > 8 {
		return errors.New("Use at most eight code references")
	}
	for i, ref := range d.Related {
		if err := ref.Validate(); err != nil {
			return err
		}
		if slices.Contains(d.Related[:i], ref) {
			return errors.New("Duplicate code reference")
		}
	}
	return nil
}
func (d Document) Export() ([]byte, error) {
	b, err := yaml.Marshal(d.Metadata)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(b) + "---\n" + d.Body), nil
}

var errMetadata = errors.New("Expected YAML title, description, tags and optional related references")

// Split separates the optional YAML header without decoding or normalizing
// values. Keep the original line endings and byte lengths for both readers.
func Split(raw string) (header, body string, err error) {
	raw = strings.TrimPrefix(raw, "\ufeff")
	line, rest, _ := strings.Cut(raw, "\n")
	if strings.TrimSuffix(line, "\r") != "---" {
		return "", raw, nil
	}
	start := rest
	for rest != "" && len(start)-len(rest) <= MaxFrontmatter {
		size := len(start) - len(rest)
		line, rest, _ = strings.Cut(rest, "\n")
		if strings.TrimSuffix(line, "\r") == "---" {
			if size == 0 {
				return "", "", errMetadata
			}
			return start[:size], rest, nil
		}
	}
	return "", "", errors.New("Invalid frontmatter")
}

func Parse(raw string) (Document, error) {
	header, body, err := Split(raw)
	d := Document{Body: body}
	if err != nil {
		return d, err
	}
	if header != "" {
		dec := yaml.NewDecoder(strings.NewReader(header))
		dec.KnownFields(true)
		if err := dec.Decode(&d.Metadata); err != nil {
			return d, errMetadata
		}
	}
	return d, d.Normalize(false)
}

var md = goldmark.New(goldmark.WithExtensions(extension.GFM, highlighting.NewHighlighting(
	highlighting.WithFormatOptions(chroma.WithClasses(true)))),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()))
var sanitize = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("h1", "h2", "h3", "h4", "h5", "h6", "p", "blockquote", "pre", "code", "span", "del", "hr", "br", "ol", "ul", "li", "table", "thead", "tbody", "tr", "th", "td", "strong", "em")
	p.AllowAttrs("id").Matching(regexp.MustCompile("^[a-z0-9-]+$")).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("class").Matching(regexp.MustCompile("^[a-zA-Z0-9 _+-]+$")).OnElements("pre", "code", "span")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("src").Matching(regexp.MustCompile("^/media/[0-9a-f]{64}$")).OnElements("img")
	p.AllowAttrs("alt", "title").OnElements("img")
	p.AllowURLSchemes("https", "http", "mailto").AllowRelativeURLs(true)
	p.RequireNoFollowOnLinks(true)
	return p
}()

func Render(src string) (string, error) {
	html, _, err := RenderTree(src)
	return html, err
}

// RenderTree also returns the exact syntax tree used for the sanitized HTML.
func RenderTree(src string) (string, ast.Node, error) {
	var b bytes.Buffer
	if len(src) > MaxBody {
		return "", nil, errors.New("document too large")
	}
	raw := []byte(src)
	tree := md.Parser().Parse(text.NewReader(raw))
	if err := md.Renderer().Render(&b, raw, tree); err != nil {
		return "", nil, err
	}
	return sanitize.Sanitize(b.String()), tree, nil
}
