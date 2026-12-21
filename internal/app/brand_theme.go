package app

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Keep the checked CSS and the matching font bytes together. Serving a request
// never opens an operator-supplied path, even if a ConfigMap is replaced.
type themeAssets struct {
	css   []byte
	fonts [][]byte
}

func (c *BrandConfig) prepareTheme() error {
	if c.Theme == "" || c.assets != nil {
		return nil
	}
	assets, err := loadTheme(c.Theme)
	if err != nil {
		return fmt.Errorf("BRAND_THEME: %w", err)
	}
	if c.Accent != "" {
		log.Print("BRAND_THEME overrides BRAND_ACCENT. Ignoring BRAND_ACCENT.")
	}
	c.assets = assets
	return nil
}

func loadTheme(path string) (*themeAssets, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a local YAML file")
	}
	root, err := readConfigMapping(path)
	if err != nil {
		return nil, err
	}
	sections, err := themeFields(root, "light", "dark", "font")
	if err != nil {
		return nil, err
	}
	var css bytes.Buffer
	css.WriteString(themeCSS)
	for _, mode := range []string{"light", "dark"} {
		if err := writePalette(&css, mode, sections[mode]); err != nil {
			return nil, fmt.Errorf("%s: %w", mode, err)
		}
	}
	var assets themeAssets
	if font := sections["font"]; font != nil {
		assets.fonts, err = writeFonts(&css, filepath.Dir(path), font)
		if err != nil {
			return nil, fmt.Errorf("font: %w", err)
		}
	}
	assets.css = css.Bytes()
	return &assets, nil
}

// Check the node kinds as well as the keys. YAML nulls, duplicate settings and
// implicit conversions must not silently restore a built-in value.
func themeFields(node *yaml.Node, allowed ...string) (map[string]*yaml.Node, error) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping")
	}
	fields := make(map[string]*yaml.Node)
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Tag != "!!str" || !slices.Contains(allowed, key.Value) {
			return nil, fmt.Errorf("line %d: unknown field %q", key.Line, key.Value)
		}
		if fields[key.Value] != nil {
			return nil, fmt.Errorf("line %d: duplicate field %q", key.Line, key.Value)
		}
		fields[key.Value] = node.Content[i+1]
	}
	return fields, nil
}

var themeColor = regexp.MustCompile(`^#[a-fA-F0-9]{6}([a-fA-F0-9]{2})?$`)

func writePalette(css *bytes.Buffer, mode string, node *yaml.Node) error {
	names := []string{"bg", "surface", "ink", "muted", "line", "accent", "on-accent", "link", "focus"}
	fields, err := themeFields(node, names...)
	if err != nil {
		return err
	}
	for _, name := range names {
		v := fields[name]
		if v == nil {
			continue
		}
		if v.Tag != "!!str" || !themeColor.MatchString(v.Value) {
			return fmt.Errorf("%s must be a quoted #RRGGBB or #RRGGBBAA color", name)
		}
	}
	for _, pair := range [][2]string{{"ink", "bg"}, {"link", "surface"}, {"on-accent", "accent"}} {
		fg, bg := fields[pair[0]], fields[pair[1]]
		if fg == nil || bg == nil {
			return fmt.Errorf("%s/%s: both colors are required", pair[0], pair[1])
		}
		if len(bg.Value) == 9 && !strings.EqualFold(bg.Value[7:], "ff") {
			return fmt.Errorf("%s/%s: %s must be opaque", pair[0], pair[1], pair[1])
		}
		a, b := foregroundLuminance(fg.Value, bg.Value), luminance(bg.Value)
		ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05)
		if ratio < 4.5 {
			// Don't round a failing value up to the passing threshold in the diagnostic.
			return fmt.Errorf("%s/%s: contrast %.2f:1 is below WCAG AA minimum 4.5:1", pair[0], pair[1], math.Floor(ratio*100)/100)
		}
	}
	if mode == "light" {
		css.WriteString(":root,")
	}
	fmt.Fprintf(css, `:root[data-theme="%s"]{`, mode)
	for _, name := range names {
		if v := fields[name]; v != nil {
			fmt.Fprintf(css, "--%s:%s;", name, v.Value)
		}
	}
	// Links that used to inherit the surrounding text keep that behavior
	// until the operator explicitly supplies a link color.
	css.WriteString("--brand-link:var(--link);--orange:var(--accent)}\n")
	return nil
}
