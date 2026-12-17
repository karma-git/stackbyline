package speech

import (
	"html"
	"regexp"
	"strings"

	"github.com/karma-git/engineering-community/internal/document"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	// Linkify can split non-ASCII URLs. Remove bare URLs from the joined text.
	parser  = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList)).Parser()
	address = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|www\.|mailto:)[^\s\pZ<>]+`)
	// A Markdown entity or inline span can contain literal speech control tags.
	markup = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
)

// Text keeps ordinary link labels and paragraph boundaries. Never include
// link destinations, block code, HTML markup or image paths in narration.
func Text(d document.Document) string {
	var out strings.Builder
	for _, part := range []string{d.Title, d.Body} {
		src := []byte(part)
		root := parser.Parse(text.NewReader(src))
		_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				if n.Type() == ast.TypeBlock {
					out.WriteByte('\n')
				}
				return ast.WalkContinue, nil
			}
			switch v := n.(type) {
			case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock, *ast.RawHTML, *ast.AutoLink:
				return ast.WalkSkipChildren, nil
			case *ast.Text:
				out.Write(util.UnescapePunctuations(v.Value(src)))
				if v.HardLineBreak() || v.SoftLineBreak() {
					out.WriteByte(' ')
				}
			case *ast.String:
				out.Write(v.Value)
			}
			return ast.WalkContinue, nil
		})
	}
	cleaned := markup.ReplaceAllString(html.UnescapeString(out.String()), " ")
	cleaned = address.ReplaceAllString(cleaned, " ")
	var lines []string
	for line := range strings.SplitSeq(cleaned, "\n") {
		if words := strings.Fields(line); len(words) > 0 {
			lines = append(lines, strings.Join(words, " "))
		}
	}
	return strings.Join(lines, "\n\n")
}
