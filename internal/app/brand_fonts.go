package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var familyName = regexp.MustCompile(`^[\pL\pN_-]+( [\pL\pN_-]+)*$`)

// Only names can enter the stylesheet. File paths and arbitrary CSS never do.
func fontFamilies(family string) ([]string, error) {
	names := strings.Split(family, ",")
	generic := []string{"serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace", "ui-rounded", "emoji", "math", "fangsong"}
	for i, raw := range names {
		name := strings.TrimSpace(raw)
		if len(name) >= 2 && (name[0] == '"' || name[0] == '\'') && name[0] == name[len(name)-1] {
			name = name[1 : len(name)-1]
		}
		if !familyName.MatchString(name) {
			return nil, errors.New("family must be a comma-separated list of font names")
		}
		if slices.Contains(generic, strings.ToLower(name)) {
			names[i] = name
		} else {
			names[i] = `"` + name + `"`
		}
	}
	return names, nil
}

func fontRoute(i int) string { return fmt.Sprintf("fonts/%d.woff2", i) }

func writeFonts(css *bytes.Buffer, dir string, font *yaml.Node) ([][]byte, error) {
	fields, err := themeFields(font, "family", "files")
	if err != nil {
		return nil, err
	}
	family := fields["family"]
	if family == nil || family.Tag != "!!str" {
		return nil, errors.New("family is required")
	}
	names, err := fontFamilies(family.Value)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(css, ":root{--brand-font:%s}\n", strings.Join(names, ", "))
	files := fields["files"]
	if files == nil {
		return nil, nil
	}
	if files.Kind != yaml.SequenceNode || len(files.Content) > 8 {
		return nil, errors.New("files must be a list of up to 8 local WOFF2 files")
	}
	if len(files.Content) != 0 && !strings.HasPrefix(names[0], `"`) {
		return nil, errors.New("local files need a named first family, e.g. Company Sans, sans-serif")
	}
	seen := map[string]bool{}
	var fonts [][]byte
	for i, file := range files.Content {
		path, weight, style, err := fontSource(file)
		if err != nil {
			return nil, fmt.Errorf("files[%d]: %w", i, err)
		}
		if seen[weight+style] {
			return nil, fmt.Errorf("files[%d]: duplicate weight and style, set each face explicitly", i)
		}
		seen[weight+style] = true
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		data, err := readBrandAsset(path, 4<<20)
		if err != nil {
			return nil, fmt.Errorf("files[%d]: %w", i, err)
		}
		if !woff2Header(data) {
			return nil, fmt.Errorf("files[%d]: invalid WOFF2 header", i)
		}
		fonts = append(fonts, data)
		fmt.Fprintf(css, `@font-face{font-family:%s;src:url("/brand/%s") format("woff2");font-style:%s;font-weight:%s;font-display:swap}`+"\n", names[0], fontRoute(i), style, weight)
	}
	return fonts, nil
}

var fontWeight = regexp.MustCompile(`^([1-9][0-9]{0,2}|1000)$`)

// A plain path denotes a variable font. Static faces can specify their weight
// and style explicitly without relying on filename conventions.
func fontSource(file *yaml.Node) (path, weight, style string, err error) {
	weight, style = "100 900", "normal"
	if file.Kind == yaml.MappingNode {
		fields, e := themeFields(file, "path", "weight", "style")
		if e != nil {
			return "", "", "", e
		}
		file = fields["path"]
		if w := fields["weight"]; w != nil {
			if (w.Tag != "!!str" && w.Tag != "!!int") || !fontWeight.MatchString(w.Value) {
				return "", "", "", errors.New("weight must be an integer from 1 to 1000")
			}
			weight = w.Value
		}
		if s := fields["style"]; s != nil {
			if s.Tag != "!!str" || (s.Value != "normal" && s.Value != "italic") {
				return "", "", "", errors.New("style must be normal or italic")
			}
			style = s.Value
		}
	}
	if file == nil || file.Tag != "!!str" || strings.ContainsAny(file.Value, ":\\") ||
		strings.HasPrefix(file.Value, "//") || !strings.EqualFold(filepath.Ext(file.Value), ".woff2") {
		return "", "", "", errors.New("expected a local .woff2 path")
	}
	return file.Value, weight, style, nil
}

// Check the fixed WOFF2 header before publishing. The browser decodes the font.
func woff2Header(data []byte) bool {
	if len(data) < 48 || string(data[:4]) != "wOF2" {
		return false
	}
	compressed := binary.BigEndian.Uint32(data[20:])
	return binary.BigEndian.Uint32(data[8:]) == uint32(len(data)) &&
		binary.BigEndian.Uint16(data[12:]) > 0 && compressed > 0 && compressed < uint32(len(data)-48)
}
