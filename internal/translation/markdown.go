package translation

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/karma-git/stackbyline/internal/document"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

var (
	parser  = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	russian = regexp.MustCompile(`[А-Яа-яЁё]`)
	english = regexp.MustCompile(`[A-Za-z]`)
	address = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|www\.|mailto:)[^\s<>\]\)]+`)
	// Common shell prompts and bare command lines. Commands in backticks or
	// fenced blocks are excluded structurally, regardless of shell or language.
	command = regexp.MustCompile(`(?:^|\s)(?:[$%#>]\s+[^\r\n]+|(?:\./|/)[a-zA-Z0-9_.-]+|(?:sudo|kubectl|docker|git|go|npm|npx|pip|cargo|curl|helm|make|ssh|bash|sh|python3?|echo|export|terraform)\s+|[a-z][a-z0-9_-]*\s+--?\w)[^А-Яа-яЁё\n]*`)
)

const maxBatch = 16 << 10

type span struct{ start, end int }
type element struct {
	kind   ast.NodeKind
	target string
	end    bool
}

// Keep source offsets rather than reserializing the AST. This also preserves
// spacing, fence syntax, link definitions and line endings byte for byte.
func parse(src string) ([]span, []element) {
	b := []byte(src)
	root := parser.Parse(text.NewReader(b))
	var plain []span
	var structure []element
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if n.HasChildren() {
				structure = append(structure, element{kind: n.Kind(), end: true})
			}
			return ast.WalkContinue, nil
		}
		e := element{kind: n.Kind()}
		var ref *ast.ReferenceLink
		switch v := n.(type) {
		case *ast.Text:
			if !v.IsRaw() {
				start, end := v.Segment.Start, v.Segment.Stop
				// GFM linkification may split one line across adjacent text nodes.
				if n := len(plain); n > 0 && plain[n-1].end == start {
					plain[n-1].end = end
				} else {
					plain = append(plain, span{start, end})
				}
			}
			return ast.WalkContinue, nil
		case *ast.Link:
			e.target, ref = string(v.Destination), v.Reference
		case *ast.Image:
			e.target, ref = string(v.Destination), v.Reference
		case *ast.AutoLink:
			e.target = string(v.URL(b))
		case *ast.Heading:
			e.target = strconv.Itoa(v.Level)
		case *ast.Emphasis:
			e.target = strconv.Itoa(v.Level)
		case *ast.CodeSpan:
			e.target = string(v.Text(b))
		case *ast.CodeBlock:
			e.target = string(v.Lines().Value(b))
		case *ast.FencedCodeBlock:
			if v.Info != nil {
				e.target = string(v.Info.Segment.Value(b))
			}
			e.target += "\x00" + string(v.Lines().Value(b))
		case *ast.HTMLBlock:
			e.target = string(v.Text(b))
		case *ast.RawHTML:
			e.target = string(v.Segments.Value(b))
		case *ast.List:
			e.target = string(v.Marker) + strconv.Itoa(v.Start)
		}
		structure = append(structure, e)
		// A shortcut or collapsed label also identifies its definition.
		if n.Kind() == ast.KindCodeSpan || ref != nil && ref.Type != ast.ReferenceLinkFull {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	// GFM can split an autolink before the first non-ASCII path
	// character. Find the complete original URLs before processing spans.
	urls := address.FindAllStringIndex(src, -1)
	var spans []span
	for _, p := range plain {
		for len(urls) > 0 && urls[0][0] < p.end {
			url := urls[0]
			if url[0] > p.start {
				spans = addText(spans, src, p.start, url[0])
			}
			p.start = max(p.start, url[1])
			if url[1] > p.end {
				break
			}
			urls = urls[1:]
		}
		if p.start < p.end {
			spans = addText(spans, src, p.start, p.end)
		}
	}
	return spans, structure
}

func addText(spans []span, src string, start, end int) []span {
	base := start
	for _, cmd := range command.FindAllStringIndex(src[start:end], -1) {
		spans = addProse(spans, src, start, base+cmd[0])
		// Keep arguments (including quoted Cyrillic) of standalone commands.
		if cmd[0] == 0 {
			return spans
		}
		start = base + cmd[1]
	}
	return addProse(spans, src, start, end)
}

func addProse(spans []span, src string, start, end int) []span {
	for start < end {
		stop := min(start+maxBatch, end)
		if stop < end {
			for !utf8.RuneStart(src[stop]) {
				stop--
			}
			if idx := strings.LastIndexAny(src[start:stop], " \t"); idx > 0 {
				stop = start + idx
			}
		}
		s := src[start:stop]
		if russian.MatchString(s) || english.MatchString(s) {
			left := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
			right := len(strings.TrimRightFunc(s, unicode.IsSpace))
			spans = append(spans, span{start + left, start + right})
		}
		start = stop
	}
	return spans
}

// Language gives explicit metadata priority. Preserve Russian detection for
// mixed technical prose. Tags, descriptions, URLs and examples do not opt in.
func Language(doc document.Document) string {
	if doc.Language != "" {
		return doc.Language
	}
	lang := "und"
	for _, s := range []string{doc.Title, doc.Body} {
		spans, _ := parse(s)
		for _, p := range spans {
			if russian.MatchString(s[p.start:p.end]) {
				return "ru"
			}
			lang = "en"
		}
	}
	return lang
}

func IsRussian(doc document.Document) bool { return Language(doc) == "ru" }

func Target(source string) string {
	switch source {
	case "ru":
		return "en"
	case "en":
		return "ru"
	}
	return ""
}

// Validate compares a complete candidate with the source, including protected
// code and link destinations that never pass through the model. Both model
// output and externally supplied Markdown must pass this same check.
func Validate(source, candidate document.Document) error {
	if candidate.Normalize(true) != nil {
		return errOutput
	}
	for _, pair := range [][2]string{{source.Title, candidate.Title}, {source.Description, candidate.Description}, {source.Body, candidate.Body}} {
		a, b := pair[0], pair[1]
		if a == b {
			continue
		}
		// A description may be added or omitted if it contains only prose.
		if a == "" {
			a = "text"
		}
		if b == "" {
			b = "text"
		}
		_, expected := parse(a)
		_, actual := parse(b)
		if !slices.Equal(expected, actual) || !slices.Equal(address.FindAllString(a, -1), address.FindAllString(b, -1)) {
			return errOutput
		}
	}
	return nil
}

func (c *chat) Translate(ctx context.Context, doc document.Document) (document.Document, error) {
	if err := doc.Normalize(true); err != nil {
		return document.Document{}, errRejected
	}
	original, source := doc, Language(doc)
	if Target(source) == "" {
		return document.Document{}, errRejected
	}
	letters := russian
	if source == "en" {
		letters = english
	}
	fields := []*string{&doc.Title, &doc.Description, &doc.Body}
	var input []string
	spans := make([][]span, len(fields))
	for i, f := range fields {
		plain, _ := parse(*f)
		for _, p := range plain {
			if !letters.MatchString((*f)[p.start:p.end]) {
				continue
			}
			spans[i] = append(spans[i], p)
			input = append(input, (*f)[p.start:p.end])
		}
	}
	if len(input) == 0 {
		return document.Document{}, errRejected
	}

	var output []string
	remaining := document.MaxBody + 4*1024 // Include title and description.
	for len(input) > 0 {
		n, size := 0, 0
		for n < len(input) && n < 64 && size+len(input[n]) <= maxBatch {
			size += len(input[n])
			n++
		}
		answers, err := c.complete(ctx, input[:n], source)
		if err != nil {
			return document.Document{}, err
		}
		for _, a := range answers {
			a = strings.TrimSpace(a)
			remaining -= len(a)
			if remaining < 0 || a == "" || strings.IndexFunc(a, unicode.IsControl) >= 0 || address.MatchString(a) {
				return document.Document{}, errOutput
			}
			output = append(output, a)
		}
		input = input[n:]
	}

	for i, f := range fields {
		var b strings.Builder
		last := 0
		for _, p := range spans[i] {
			b.WriteString((*f)[last:p.start])
			b.WriteString(output[0])
			output = output[1:]
			last = p.end
		}
		b.WriteString((*f)[last:])
		*f = b.String()
	}
	doc.Language = Target(source)
	if err := Validate(original, doc); err != nil {
		return document.Document{}, errOutput
	}
	return doc, nil
}
