package document

import (
	"reflect"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, body := range []string{"\r\nПривет!\r\n\r\n", "---\n# test\n", "no newline", ""} {
		a := Document{Metadata: Metadata{Title: "Deploy: #3", Description: "Миграция", Tags: []string{"k8s", "c++", "базы"}}, Body: body}
		raw, e := a.Export()
		if e != nil {
			t.Fatal(e)
		}
		b, e := Parse(string(raw))
		if e != nil || !reflect.DeepEqual(a, b) {
			t.Fatalf("roundtrip: %#v %v", b, e)
		}
	}
}
func TestMarkdown(t *testing.T) {
	key := strings.Repeat("a", 64)
	html, e := Render("## Example\n\n<script>alert(1)</script>\n\n[bad](javascript:alert)\n\n![bad](https://tracker.test/pixel)\n\n![ok](/media/" + key + ")\n\n```go\nfunc main(){}\n```")
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []string{"<script", "javascript:", "tracker.test"} {
		if strings.Contains(html, x) {
			t.Fatal(html)
		}
	}
	for _, x := range []string{"<h2", "<pre", "/media/" + key, "<span"} {
		if !strings.Contains(html, x) {
			t.Fatal(html)
		}
	}
}
func TestImport(t *testing.T) {
	for _, bad := range []string{"---\ntitle: oops", "---\nother: field\n---\nx", "---\ntags: [a b]\n---\nx", strings.Repeat("x", MaxBody+1)} {
		if _, e := Parse(bad); e == nil {
			t.Fatal("accepted invalid import")
		}
	}
	d, e := Parse("---\r\ntitle: Test\r\ntags: [Go, go]\r\n---\r\ntext\r\n")
	if e != nil || d.Body != "text\r\n" || len(d.Tags) != 1 || d.Tags[0] != "go" {
		t.Fatal(d, e)
	}
}

func TestTranslationHeadingLinks(t *testing.T) {
	html, err := RenderTranslation("## Setup\n\n## Setup\n\n[link](#setup-1)", "## Начало\n\n## Начало\n\n[ссылка](#setup-1)")
	if err != nil || !strings.Contains(html, `id="setup"`) || !strings.Contains(html, `id="setup-1"`) || !strings.Contains(html, `href="#setup-1"`) {
		t.Fatal(html, err)
	}
}
