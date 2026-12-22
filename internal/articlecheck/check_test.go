package articlecheck

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

func TestExamples(t *testing.T) {
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, YAML, Body, Error string }
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := Check("articles/example.md", []byte("---\n"+tc.YAML+"\n---\n"+tc.Body))
			if tc.Error == "" {
				if len(got.Diagnostics) != 0 || got.Document.Title == "" || got.HTML == "" {
					t.Fatalf("unexpected result %+v", got)
				}
			} else if len(got.Diagnostics) != 1 || got.Diagnostics[0].Code != tc.Error {
				t.Fatalf("want %q, got %+v", tc.Error, got.Diagnostics)
			}
		})
	}
}

func TestMetadata(t *testing.T) {
	for _, tc := range []struct{ yaml, code string }{
		{"title: &name Topic\ndescription: *name", "metadata.yaml"},
		{"title: !!str 42", "metadata.yaml"},
		{"title: *missing", "metadata.yaml"},
		{"title: true", "metadata.type"},
		{"title: 2020-12-30", "metadata.type"},
		{"title: null", "metadata.type"},
		{"title: \"\\u3000\"", "metadata.value"},
		{"title: [Topic]", "metadata.type"},
		{"title: Topic\nslug: example", "metadata.unknown"},
		{"title: Topic\nlanguage: en", ""},
		{"title: Topic\nlanguage: ru", ""},
		{"title: Topic\nlanguage: fr", "metadata.value"},
		{"title: Topic\nlanguage: 42", "metadata.type"},
		{"description: No title", "metadata.required"},
		{"title: Topic\ntags: go", "metadata.type"},
		{"title: Topic\ntags: [go, go]", "metadata.duplicate"},
		{"title: Topic\ntags: [a,b,c,d,e,f,g,h,i]", "metadata.limit"},
		{"title: Topic\ntags: [not valid]", "metadata.value"},
		{"title: Topic\nrelated: [{repository: team/app}]", "metadata.required"},
		{"title: Topic\nrelated: [{repository: team/app, path: file, path: other}]", "metadata.duplicateKey"},
		{"title: Topic\nrelated: [{repository: team/app, path: ../file}]", "metadata.value"},
		{"title: Topic\nrelated: [{repository: team/app, path: " + strings.Repeat("я", 257) + "}]", "metadata.reference"},
		{"title: Topic\nrelated: [{repository: team/app, path: " + strings.Repeat("я", 256) + "}]", ""},
		{"title: " + strings.Repeat("字", 181), "metadata.length"},
		{"title: " + strings.Repeat("字", 180), ""},
		{"title: A\n...\n--- # extra\ntitle: B", "metadata.yaml"},
		{strings.Repeat("#", document.MaxFrontmatter) + "\ntitle: A", "metadata.header"},
	} {
		_, got := ParseV1("articles/check.md", []byte("---\n"+tc.yaml+"\n---\nText"))
		if got == nil && tc.code != "" || got != nil && got.Code != tc.code {
			t.Errorf("header %.65q: expected %q, got %+v", tc.yaml, tc.code, got)
		}
	}
}

func TestPositions(t *testing.T) {
	for _, tc := range []struct {
		src        string
		start, end Position
	}{
		{"---\ntitle: 42\n---\nText", Position{2, 8}, Position{2, 10}},
		{"---\ntitle: Test\ntags: ['it''s bad', go]\n---\nText", Position{3, 8}, Position{3, 19}},
		{"---\ntitle: Test\ntags: [\"Я 🦊\", go]\n---\nText", Position{3, 8}, Position{3, 13}},
		{"\ufeff---\r\ntitle: Тест\r\ntags: [Я, 42]\r\n---\r\nText", Position{3, 11}, Position{3, 13}},
		{"---\r\ntitle: Тест\r\n---\r\n😀 Я [Go](#oops)", Position{4, 5}, Position{4, 6}},
		{"---\ntitle: Test\n---\n## First\n[Go](#first) 🐈 ![x](./image.png)", Position{5, 16}, Position{5, 18}},
	} {
		got := Check("articles/positions.md", []byte(tc.src)).Diagnostics
		if len(got) != 1 || got[0].Start != tc.start || got[0].End != tc.end {
			t.Errorf("source %q, want %v..%v, got %+v", tc.src, tc.start, tc.end, got)
		}
	}
}

func TestTypeGuidance(t *testing.T) {
	for _, tc := range []struct{ field, message string }{
		{"tags: 42", "list for tags"},
		{"language: fr", "ru or en"},
		{"related: [true]", "mapping"},
		{"description: 2026-03-19", "Quote"},
		{"draft: false", "unknown field"},
		{"tags: ['two words']", "without spaces"},
		{"related: [{repository: org/app, path: ../a}]", "relative"},
	} {
		_, d := ParseV1("articles/check.md", []byte("---\ntitle: T\n"+tc.field+"\n---\nBody"))
		if d == nil || !strings.Contains(d.Message, tc.message) {
			t.Errorf("%s: expected %q, got %+v", tc.field, tc.message, d)
		}
	}
}

func TestRender(t *testing.T) {
	media := "/media/" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		body  string
		count int
	}{
		{"![ok](" + media + ")\n\n![second](" + media + ")", 0},
		{"![bad](" + strings.ToUpper(media) + ")\n\n![](https://example.org/a)", 2},
		{"[![alt](./img.png)](#oops)", 2},
		{"[Go][link]\n\n[link]: #no-such-heading", 1},
		{"## Title\n## Title\n[Go](#title-1) [Go](#title)", 0},
		{"[Go](#%74itle)\n\n## Title", 0},
		{"[Go](/article/pools#missing)", 1},
		{"`![example](./not-a-file)`\n\n```md\n[Go](#missing)\n```", 0},
		{"[Go](https://elsewhere.test/article/pools#missing) [Go](//outside.test/article/pools#missing)", 0},
	} {
		got := Check("articles/pools.md", []byte("---\ntitle: Title\n---\n"+tc.body))
		if len(got.Diagnostics) != tc.count || len(Catalog([]Page{got.Page})) != 0 {
			t.Errorf("body %q: want %d issues, got %+v", tc.body, tc.count, got.Diagnostics)
		}
	}
}

func TestFileLimitsAndSlug(t *testing.T) {
	const file = "articles/пулы.md"
	if got := Slug(file); got != "article-3ce4ac1146e0" {
		t.Fatal(got)
	}
	const header = "---\ntitle: T\n---\n"
	for _, tc := range []struct{ file, body, code string }{
		{file, "[self](/article/article-3ce4ac1146e0#missing)", "link.anchor"},
		{file, strings.Repeat("x", document.MaxBody), ""},
		{file, strings.Repeat("x", document.MaxBody+1), "document.invalid"},
		{file, strings.Repeat("x", document.MaxFile), "file.invalid"},
		{file, "\xff", "file.invalid"},
		{file, "   \n", "document.invalid"},
		{strings.Repeat("z", 80) + ".md", "Body", ""},
		{strings.Repeat("z", 81) + ".md", "Body", "file.slug"},
	} {
		got := Check(tc.file, []byte(header+tc.body)).Diagnostics
		if len(got) == 0 && tc.code != "" || len(got) > 0 && got[0].Code != tc.code {
			t.Errorf("%s (%d bytes): want %q, got %+v", tc.file, len(tc.body), tc.code, got)
		}
	}
}

func TestCatalog(t *testing.T) {
	page := func(file, body string) Page {
		t.Helper()
		res := Check(file, []byte("---\ntitle: Title\n---\n"+body))
		if len(res.Diagnostics) != 0 {
			t.Fatalf("file %q: %+v", file, res.Diagnostics)
		}
		return res.Page
	}
	pools := page("articles/go/Pools!.md", "## Title\n## Title")
	conflict := page("articles/db/pools.md", "DB")
	got := Catalog([]Page{pools, conflict})
	if len(got) != 1 || got[0].Code != "file.collision" || !strings.Contains(got[0].Message, pools.path) || !strings.Contains(got[0].Message, conflict.path) || !strings.Contains(got[0].Message, "/article/pools") {
		t.Fatal(got)
	}
	links := page("articles/other.md", "[Go](/article/pools#title-1) [bad](/article/pools#oops) [outside](/article/external#unknown)")
	got = Catalog([]Page{links, pools})
	if len(got) != 2 || got[0].Code != "link.anchor" || got[0].Path != links.path || got[1].Severity != "warning" || got[1].Code != "link.unknown" {
		t.Fatal(got)
	}
}

func FuzzCheck(f *testing.F) {
	f.Add("title: Title\nrelated: [x]")
	f.Add("title: &x [*x]")
	f.Fuzz(func(t *testing.T, header string) {
		Check("articles/fuzz.md", []byte("---\n"+header+"\n---\nText"))
	})
}
