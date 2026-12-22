// Package articlecheck validates Git articles without using a network or database.
package articlecheck

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/karma-git/stackbyline/internal/document"
	"go.yaml.in/yaml/v3"
)

const Version = "v1"

//go:embed article-frontmatter.v1.schema.json
var definition []byte

// The schema is a build input. No document can select a schema or fetch refs.
var spec, rules = func() (*jsonschema.Schema, *jsonschema.Resolved) {
	var s jsonschema.Schema
	if err := json.Unmarshal(definition, &s); err != nil {
		panic(err)
	}
	r, err := s.Resolve(nil)
	if err != nil {
		panic(err)
	}
	return &s, r
}()

// Position counts Unicode code points and lines from 1. End is exclusive.
type Position [2]int

type Diagnostic struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	Path     string   `json:"path"`
	Start    Position `json:"start,omitzero"`
	End      Position `json:"end,omitzero"`
	Message  string   `json:"message"`
}

func issue(path, code, message string) Diagnostic {
	return Diagnostic{Path: path, Code: code, Severity: "error", Message: message}
}

func (d Diagnostic) at(p Position, width int) Diagnostic {
	d.Start, d.End = p, Position{p[0], p[1] + max(1, width)}
	return d
}

type header struct {
	path  string
	lines []string
}

func (h header) problem(n *yaml.Node, code, msg string) *Diagnostic {
	d := issue(h.path, "metadata."+code, msg)
	if n != nil && n.Line > 0 && n.Line <= len(h.lines) && n.Column > 0 {
		line := []rune(strings.TrimSuffix(h.lines[n.Line-1], "\r"))
		start := min(n.Column-1, len(line))
		width := 1
		if n.Kind == yaml.ScalarNode {
			switch n.Style {
			case 0:
				width = min(utf8.RuneCountInString(n.Value), len(line)-start)
			case yaml.SingleQuotedStyle, yaml.DoubleQuotedStyle:
				width = quotedWidth(line[start:])
			}
		}
		d = d.at(Position{n.Line + 1, start + 1}, width)
	}
	return &d
}

// Node.Value contains decoded characters. Count the source quotes and escapes
// so an IDE never highlights just the opening quote or the following field.
func quotedWidth(src []rune) int {
	for i := 1; i < len(src); i++ {
		switch {
		case src[0] == '"' && src[i] == '\\':
			i++
		case src[0] == '\'' && src[i] == '\'' && i+1 < len(src) && src[i+1] == '\'':
			i++
		case src[i] == src[0]:
			return i + 1
		}
	}
	return len(src)
}

// Keep key locations and duplicate keys until checked. A Go map would lose
// duplicates, and decoding straight into Metadata coerces numbers to strings.
func (h header) inspect(n *yaml.Node) *Diagnostic {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 || n.ShortTag() == "!!merge" {
		return h.problem(n, "yaml", "Use plain YAML without anchors, aliases, merge keys or explicit types.")
	}
	var keys map[string]bool
	if n.Kind == yaml.MappingNode {
		keys = make(map[string]bool)
	}
	for i, child := range n.Content {
		if keys != nil && i%2 == 0 {
			if child.Kind != yaml.ScalarNode || child.ShortTag() != "!!str" {
				return h.problem(child, "key", "Use a string as the field name.")
			}
			if keys[child.Value] {
				return h.problem(child, "duplicateKey", "Remove the repeated YAML key.")
			}
			keys[child.Value] = true
		}
		if err := h.inspect(child); err != nil {
			return err
		}
	}
	return nil
}

func field(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// jsonschema-go returns an unstructured error that can quote private text.
// Locate the failing node from the embedded schema, never by parsing that error.
func (h header) explain(n *yaml.Node, s *jsonschema.Schema, data any, field string) *Diagnostic {
	if s.Ref != "" {
		s = spec.Defs[strings.TrimPrefix(s.Ref, "#/$defs/")]
	}
	switch v := data.(type) {
	case map[string]any:
		if s.Type != "object" {
			break
		}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			sub := s.Properties[k.Value]
			if sub == nil {
				return h.problem(k, "unknown", "Remove this unknown field or correct its name.")
			}
			if err := h.explain(n.Content[i+1], sub, v[k.Value], k.Value); err != nil {
				return err
			}
		}
		for _, k := range s.Required {
			if _, ok := v[k]; !ok {
				return h.problem(n, "required", "Add the required field "+k+".")
			}
		}
		return nil
	case []any:
		if s.Type != "array" {
			break
		}
		if s.MaxItems != nil && len(v) > *s.MaxItems {
			return h.problem(n.Content[*s.MaxItems], "limit", fmt.Sprintf("Use at most %d items.", *s.MaxItems))
		}
		for i, item := range v {
			if err := h.explain(n.Content[i], s.Items, item, field); err != nil {
				return err
			}
			for _, prev := range v[:i] {
				if s.UniqueItems && reflect.DeepEqual(prev, item) {
					return h.problem(n.Content[i], "duplicate", "Remove the duplicate item.")
				}
			}
		}
		return nil
	case string:
		if s.Type != "string" {
			break
		}
		r, err := s.Resolve(nil)
		if err != nil || r.Validate(v) != nil {
			if s.MaxLength != nil && utf8.RuneCountInString(v) > *s.MaxLength {
				return h.problem(n, "length", fmt.Sprintf("Use at most %d characters.", *s.MaxLength))
			}
			return h.problem(n, "value", valueHint[field])
		}
		return nil
	}
	switch s.Type {
	case "string":
		return h.problem(n, "type", "Expected a string. Quote numbers, dates and boolean values.")
	case "array":
		return h.problem(n, "type", "Use a YAML list for "+field+".")
	default:
		return h.problem(n, "type", "Expected a YAML mapping of field names to values.")
	}
}

var valueHint = map[string]string{
	"language":    "Choose ru or en, or omit language to detect it.",
	"title":       "Write a nonempty title without NUL characters.",
	"description": "Remove NUL characters from the description.",
	"tags":        "Start each tag with a letter or digit. Use letters, digits and + # . _ - without spaces.",
	"repository":  "Use a repository name such as team/project.",
	"path":        "Use a file path relative to the repository root with forward slashes and no . or .. segments.",
	"symbol":      "Use a single identifier such as DB.Query or omit symbol.",
}

var yamlLine = regexp.MustCompile(`line ([0-9]+):`)

func (h header) decode(source string, meta *document.Metadata) *Diagnostic {
	var tree yaml.Node
	dec := yaml.NewDecoder(strings.NewReader(source))
	if err := dec.Decode(&tree); err != nil {
		d := h.problem(nil, "yaml", "Check YAML syntax and indentation in the opening block.")
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ := strconv.Atoi(m[1])
			*d = d.at(Position{line + 1, 1}, 1)
		}
		return d
	}
	if len(tree.Content) != 1 || dec.Decode(new(yaml.Node)) != io.EOF {
		return h.problem(nil, "yaml", "Use exactly one YAML document.")
	}
	root := tree.Content[0]
	if err := h.inspect(root); err != nil {
		return err
	}
	var data any
	if err := root.Decode(&data); err != nil {
		return h.problem(root, "yaml", "Check YAML keys and values.")
	}
	if err := rules.Validate(data); err != nil {
		if found := h.explain(root, spec, data, ""); found != nil {
			return found
		}
		return h.problem(root, "value", "Check the frontmatter against the v1 schema.")
	}
	if err := root.Decode(meta); err != nil {
		return h.problem(root, "yaml", "Check the article metadata.")
	}
	seen := map[string]bool{}
	for i, tag := range meta.Tags {
		t := strings.ToLower(tag)
		if seen[t] {
			return h.problem(field(root, "tags").Content[i], "duplicate", "Remove the tag repeated with different capitalization.")
		}
		seen[t] = true
	}
	for i, ref := range meta.Related {
		if err := ref.Validate(); err != nil {
			node := field(root, "related").Content[i]
			key := "path"
			if len(ref.Symbol) > 128 {
				key = "symbol"
			}
			return h.problem(field(node, key), "reference", err.Error()+". Check the UTF-8 byte limit.")
		}
	}
	return nil
}

// ParseV1 is also used for reading historical v1 sources. It deliberately
// doesn't re-render them or run checks against today's catalog.
func ParseV1(path string, raw []byte) (document.Document, *Diagnostic) {
	var d document.Document
	fail := func(code, msg string) (document.Document, *Diagnostic) {
		e := issue(path, code, msg)
		return document.Document{}, &e
	}
	if len(raw) > document.MaxFile || !utf8.Valid(raw) {
		return fail("file.invalid", "Use a UTF-8 Markdown file up to 256 KiB plus frontmatter.")
	}
	front, body, err := document.Split(string(raw))
	if err != nil || front == "" {
		return fail("metadata.header", "Start with YAML between two --- lines, up to 16 KiB.")
	}
	h := header{path, strings.Split(front, "\n")}
	if err := h.decode(front, &d.Metadata); err != nil {
		return document.Document{}, err
	}
	d.Body = body
	if err := d.Normalize(true); err != nil {
		return fail("document.invalid", err.Error())
	}
	return d, nil
}
