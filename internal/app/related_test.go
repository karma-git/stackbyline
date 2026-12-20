package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

func TestRelatedArticles(t *testing.T) {
	h, err := New(t.Context(), Config{Demo: true, MCP: true, Origin: "http://localhost:3000", Media: t.TempDir()}, testPool(t))
	if err != nil {
		t.Fatal(err)
	}
	anon := client{h: h}
	author, reader := anon.login(t, "maya"), anon.login(t, "sam")
	writer := issueMCPToken(t, author, "draft")
	searcher := issueMCPToken(t, reader, "read")
	const feed = "/api/articles"
	sample := reader.send("GET", feed+"?repository=company%2Finfrastructure&path=kubernetes%2Fkarpenter%2Fnodepool.yaml&symbol=consolidateAfter", nil)
	if sample.Header().Get("X-Stackbyline-Related") != "1" || !strings.Contains(sample.Body.String(), "Running Karpenter in production") {
		t.Fatal("demo IDE search failed", sample.Body.String())
	}
	if reader.send("GET", feed, nil).Header().Get("X-Stackbyline-Related") != "" {
		t.Fatal("unfiltered responses must not claim to have applied a code filter")
	}
	const file = feed + "?repository=org%2Finfra&path=config%2Fnodes.yaml"
	const symbol = file + "&symbol=consolidateAfter"
	const next = file + "&symbol=workers"
	const body = "A note for our oncall"
	ref := document.CodeRef{Repository: "org/infra", Path: "config/nodes.yaml", Symbol: "consolidateAfter"}
	other := document.CodeRef{Repository: "org/service", Path: "config/nodes.yaml", Symbol: "workers"}
	refs := []document.CodeRef{ref, other}
	makePost := func(status string, version int) object {
		return object{"title": "Pool settings", "tags": []string{"infra"}, "body": body, "related": refs, "status": status, "version": version}
	}
	anon.call(t, "GET", symbol, nil, 401)
	for _, q := range []string{"?symbol=a", "?path=a", "?repository=org/repo", "?repository=org/repo&path=../notes"} {
		reader.call(t, "GET", feed+q, nil, 422)
	}
	author.call(t, "POST", feed, object{"title": "x", "body": "x", "related": []object{{"repository": "org/bad", "path": "../outside"}}, "status": "draft"}, 422)
	var receipt draftReceipt
	writer.call(t, "create_draft", object{"title": "Pool settings", "body": body, "related": refs}, 0, &receipt)
	path := feed + "/" + receipt.Slug
	check := func(c client, query string, want bool) {
		t.Helper()
		raw := c.call(t, "GET", query, nil, 200)
		var posts []resultSummary
		if err := json.Unmarshal([]byte(raw), &posts); err != nil || (want && (len(posts) != 1 || posts[0].Slug != receipt.Slug)) || (!want && len(posts) != 0) {
			t.Fatalf("search %s, expected match %t, got %s (%v)", query, want, raw, err)
		}
	}
	check(reader, symbol, false)
	check(reader, symbol+"&view=drafts", false)
	check(author, symbol+"&view=drafts", true)
	var doc articleDocument
	writer.call(t, "get_article", object{"slug": receipt.Slug}, 0, &doc)
	if len(doc.Related) != 2 || doc.Related[0] != ref {
		t.Fatalf("lost MCP refs: %+v", doc)
	}
	author.call(t, "PUT", path, makePost("published", 1), 200)
	check(reader, file, true)
	check(reader, symbol+"&tag=infra&q=oncall", true)
	check(reader, symbol+"&tag=go", false)
	check(reader, symbol+"&q=unrelated", false)
	check(reader, next, false) // never combine a repository and symbol from different entries
	check(reader, file+"&symbol=consolidateafter", false)
	check(reader, strings.Replace(file, "nodes", "Nodes", 1), false)
	check(reader, strings.Replace(file, "org", "other", 1), false)
	var result searchResults
	searcher.call(t, "search_articles", object{"repository": ref.Repository, "path": ref.Path, "symbol": ref.Symbol}, 0, &result)
	if len(result.Articles) != 1 || result.Articles[0].Slug != receipt.Slug {
		t.Fatalf("MCP search: %+v", result)
	}
	mustContain(t, reader.call(t, "GET", path+"/export", nil, 200), "consolidateAfter", true)
	mustContain(t, reader.call(t, "GET", path, nil, 200), "consolidateAfter", true)
	ref.Symbol = "workers"
	refs = []document.CodeRef{ref}
	author.call(t, "PUT", path, makePost("revision", 2), 200)
	check(reader, symbol, true)
	check(reader, next, false)
	mustContain(t, author.call(t, "GET", path+"/export?edit=1", nil, 200), "consolidateAfter", false)
	author.call(t, "PUT", path, makePost("published", 2), 409)
	check(reader, next, false)
	author.call(t, "PUT", path, makePost("published", 3), 200)
	check(reader, symbol, false)
	check(reader, next, true)
	refs = nil
	author.call(t, "PUT", path, makePost("published", 4), 200)
	check(reader, file, false)
}
