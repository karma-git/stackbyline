package app

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
)

const svgNamespace = "http://www.w3.org/2000/svg"

// Rebuild a static subset of SVG. An unsupported element loses its entire
// subtree. No CSS, links, event handlers, animation or foreign namespaces are
// copied to the output, including when a logo is opened as its own document.
func sanitizeSVG(data []byte) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	var out bytes.Buffer
	enc := xml.NewEncoder(&out)
	var stack []xml.StartElement
	var root bool
	invalid := errors.New("invalid SVG")
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(stack) >= 64 {
				return nil, invalid
			}
			name := t.Name.Local
			el := xml.StartElement{Name: xml.Name{Local: name}}
			svg := t.Name.Space == "" || t.Name.Space == svgNamespace
			if len(stack) == 0 {
				if root || !svg || name != "svg" {
					return nil, invalid
				}
				root = true
				el.Attr = append(el.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: svgNamespace})
			} else if !svg || !staticSVGElement(name) {
				if err := dec.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			seen := map[string]bool{}
			for _, a := range t.Attr {
				key := a.Name.Local
				if a.Name.Space != "" || !staticSVGAttribute(key, a.Value) {
					continue
				}
				if seen[key] {
					return nil, invalid
				}
				seen[key] = true
				el.Attr = append(el.Attr, a)
			}
			stack = append(stack, el)
			token = el
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, invalid
			}
			token = stack[len(stack)-1].End()
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(t)) != 0 {
				return nil, invalid
			}
			if len(stack) == 0 || (stack[len(stack)-1].Name.Local != "title" && stack[len(stack)-1].Name.Local != "desc") {
				continue
			}
		case xml.Directive:
			return nil, invalid
		default:
			continue
		}
		if err := enc.EncodeToken(token); err != nil {
			return nil, err
		}
	}
	if !root || len(stack) != 0 || enc.Close() != nil {
		return nil, invalid
	}
	return out.Bytes(), nil
}

func staticSVGElement(name string) bool {
	switch name {
	case "g", "path", "rect", "circle", "ellipse", "line", "polygon", "polyline",
		"title", "desc", "defs", "linearGradient", "radialGradient", "stop", "clipPath", "mask":
		return true
	}
	return false
}

var (
	svgID       = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9._-]*$`)
	svgLocal    = regexp.MustCompile(`^url\(#[a-zA-Z_][a-zA-Z0-9._-]*\)$`)
	svgGeometry = regexp.MustCompile(`^[a-zA-Z0-9+.%(), \t\r\n-]+$`)
	svgPaint    = regexp.MustCompile(`^(#[a-fA-F0-9]{3,8}|[a-zA-Z]+|(rgba?|hsla?)\([0-9.,% +/\-]+\))$`)
)

func staticSVGAttribute(key, value string) bool {
	switch key {
	case "id":
		return svgID.MatchString(value)
	case "fill", "stroke":
		return svgPaint.MatchString(value) || svgLocal.MatchString(value)
	case "color", "stop-color":
		return svgPaint.MatchString(value)
	case "clip-path", "mask":
		return svgLocal.MatchString(value)
	case "viewBox", "preserveAspectRatio", "width", "height", "x", "y", "x1", "x2", "y1", "y2",
		"rx", "ry", "cx", "cy", "r", "fx", "fy", "fr", "d", "points", "pathLength", "transform",
		"fill-rule", "clip-rule", "opacity", "fill-opacity", "stroke-opacity", "stroke-width",
		"stroke-linecap", "stroke-linejoin", "stroke-miterlimit", "stroke-dasharray", "stroke-dashoffset",
		"gradientUnits", "gradientTransform", "spreadMethod", "offset", "stop-opacity",
		"clipPathUnits", "maskUnits", "maskContentUnits", "vector-effect":
		return svgGeometry.MatchString(value)
	}
	return false
}
