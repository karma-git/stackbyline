package app

import (
	"bytes"
	_ "embed"
	"fmt"
	"html"
	"image"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed theme.js
var themeScript []byte

//go:embed public.css
var publicCSS []byte

//go:embed theme.css
var themeCSS string

const defaultIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><path fill="#ff572c" d="M1 12 13 2h10L11 12zM1 24 24 5h7v5L8 29H1zM15 29l16-13v8l-6 5z"/></svg>`
const themeHead = `<script src="/brand/theme.js"></script><link rel="stylesheet" href="/brand/theme.css"><link rel="icon" href="/brand/favicon">`

type BrandConfig struct {
	Name, Logo, Favicon, Accent, Theme string
	assets                             *themeAssets
}
type publicBrand struct {
	Name string `json:"name"`
	Logo string `json:"logo,omitempty"`
}

func (b publicBrand) index(src []byte) []byte {
	return bytes.Replace(src, []byte("<title>Stackbyline"), []byte(themeHead+"<title>"+html.EscapeString(b.Name)), 1)
}

func readBrandAsset(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected a local file up to %d bytes", limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, fmt.Errorf("could not read file within %d bytes", limit)
	}
	return b, nil
}

// Only serve reconstructed images, never the original file.
func brandImage(path string) ([]byte, string) {
	if path == "" {
		return nil, ""
	}
	warn := func() ([]byte, string) {
		log.Print("Invalid branding image: expected a local SVG, PNG or JPEG up to 1 MiB. Using Stackbyline default.")
		return nil, ""
	}
	b, err := readBrandAsset(path, 1<<20)
	if err != nil {
		return warn()
	}
	if bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))), []byte("<")) {
		if clean, err := sanitizeSVG(b); err == nil {
			return clean, "image/svg+xml"
		}
		return warn()
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width > 1024 || cfg.Height > 1024 {
		return warn()
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	var out bytes.Buffer
	if err != nil || png.Encode(&out, img) != nil {
		return warn()
	}
	return out.Bytes(), "image/png"
}

var hexColor = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func luminance(hex string) float64 { return foregroundLuminance(hex, "#000000") }

// Alpha blending takes place in sRGB before conversion to linear light.
func foregroundLuminance(hex, background string) float64 {
	alpha := 1.0
	if len(hex) == 9 {
		a, _ := strconv.ParseUint(hex[7:], 16, 8)
		alpha = float64(a) / 255
	}
	var total float64
	for i, w := range []float64{.2126, .7152, .0722} {
		n, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		bg, _ := strconv.ParseUint(background[1+2*i:3+2*i], 16, 8)
		v := (float64(n)*alpha + float64(bg)*(1-alpha)) / 255
		if v <= .04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+.055)/1.055, 2.4)
		}
		total += w * v
	}
	return total
}
func themeStyles(accent string) string {
	if accent == "" {
		return themeCSS
	}
	if hexColor.MatchString(accent) {
		v := luminance(accent) + .05
		// Allow a margin for the 8% accent tint on selected items.
		mode := ""
		if (luminance("#f7f8fa")+.05)/v >= 5.2 {
			mode = "light"
		}
		if v/(luminance("#19212d")+.05) >= 5.2 {
			mode = "dark"
		}
		if mode != "" {
			return themeCSS + fmt.Sprintf(`:root[data-theme="%s"]{--accent:%s;--orange:%s}`, mode, accent, accent)
		}
	}
	log.Print("Invalid or low contrast BRAND_ACCENT. Using Stackbyline defaults.")
	return themeCSS
}
func registerBrand(mux *http.ServeMux, c BrandConfig) publicBrand {
	brand := publicBrand{Name: "Stackbyline"}
	if name := strings.TrimSpace(c.Name); name != "" {
		if utf8.ValidString(name) && utf8.RuneCountInString(name) <= 60 && strings.IndexFunc(name, unicode.IsControl) < 0 {
			brand.Name = name
		} else {
			log.Print("Invalid BRAND_NAME. Using Stackbyline.")
		}
	}
	serve := func(path, mime string, b []byte) {
		mux.HandleFunc("GET /brand/"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			if mime == "image/svg+xml" {
				w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; sandbox")
			}
			w.Write(b)
		})
	}
	serve("public.css", "text/css; charset=utf-8", publicCSS)
	serve("theme.js", "text/javascript; charset=utf-8", themeScript)
	if c.assets != nil {
		serve("theme.css", "text/css; charset=utf-8", c.assets.css)
		for i, data := range c.assets.fonts {
			serve(fontRoute(i), "font/woff2", data)
		}
	} else {
		serve("theme.css", "text/css; charset=utf-8", []byte(themeStyles(c.Accent)))
	}
	if b, mime := brandImage(c.Logo); b != nil {
		serve("logo", mime, b)
		brand.Logo = "/brand/logo"
	}
	if b, mime := brandImage(c.Favicon); b != nil {
		serve("favicon", mime, b)
	} else {
		serve("favicon", "image/svg+xml", []byte(defaultIcon))
	}
	mux.HandleFunc("GET /brand/", http.NotFound)
	return brand
}
