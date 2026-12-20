package document

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRelatedRoundTrip(t *testing.T) {
	const input = "---\ntitle: Nodes\nrelated:\n  - repository: org/team/infra\n    path: nodes/pool 1.yaml\n    symbol: consolidateAfter\n  - repository: org/service\n    path: cmd/старт.go\n---\nBody"
	d, err := Parse(input)
	if err != nil || len(d.Related) != 2 || d.Related[0].Symbol != "consolidateAfter" {
		t.Fatal(d, err)
	}
	out, err := d.Export()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(string(out))
	if err != nil || !reflect.DeepEqual(d, got) {
		t.Fatalf("roundtrip: %v %v", got, err)
	}
	// The digest of a pre-existing Git document must remain stable.
	plain, _ := Parse("body")
	b, _ := json.Marshal(plain)
	if string(b) != "{\"title\":\"\",\"description\":\"\",\"tags\":[],\"body\":\"body\"}" {
		t.Fatalf("legacy JSON changed: %s", b)
	}
}

func TestInvalidReferences(t *testing.T) {
	for _, ref := range []CodeRef{
		{}, {"org", "a", ""}, {"https://host/project", "a", ""}, {"user@org/repo", "a", ""},
		{"org/repo", "", ""}, {"org/repo", ".", ""}, {"org/repo", "a/../b", ""},
		{"org/repo", "/private", ""}, {"org/repo", "C:\\file", ""}, {"org/repo", "a\nb", ""},
		{"org/repo", "x", "line of code"}, {"org/repo", "x", strings.Repeat("x", 129)},
		{"org/repo", strings.Repeat("x", 513), ""},
	} {
		if ref.Validate() == nil {
			t.Errorf("accepted %+v", ref)
		}
	}
	ref := CodeRef{"org/repo", "a", ""}
	d := Document{Metadata: Metadata{Related: []CodeRef{ref, ref}}}
	if d.Normalize(false) == nil {
		t.Fatal("duplicate reference")
	}
	d.Related = make([]CodeRef, 9)
	if d.Normalize(false) == nil {
		t.Fatal("too many references")
	}
	if _, err := Parse("---\nrelated: [{repository: org/repo, path: file, url: external}]\n---\n"); err == nil {
		t.Fatal("unknown reference field accepted")
	}
}
