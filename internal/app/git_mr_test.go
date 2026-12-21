package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/karma-git/stackbyline/internal/gitpublish"
)

const (
	gitLabIssuer = "https://login.example.org/gitlab"
	mrRetryURL   = "/api/admin/git/blog/retry/12"
)

func TestGitLabSettings(t *testing.T) {
	const base = `"id":"blog","provider":"gitlab","project":42,"branch":"main","directory":"articles","token":"token-fixture","secret":"webhook-secret-fixture"`
	const dynamic = `"author":"merge_request","identity_issuer":"https://login.example.org/gitlab"`
	const endpoint = `"base_url":"https://gitlab.example.org"`
	raw := "[{" + base + "," + dynamic + "," + endpoint + "}]"
	env := environment{"BASE_URL": "https://portal.example.org", "ENABLE_GIT": "true", "GIT_CONNECTIONS": raw}
	// No dependence on a particular SSO provider being enabled.
	for _, args := range [][]string{nil, {"--git-connections", raw, "--check-config"}} {
		opt, err := ParseStartup(args, env.lookup, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		c := opt.Config.git.connections["blog"]
		if c == nil || c.Author != gitpublish.MergeRequestAuthor || c.BaseURL != "https://gitlab.example.org" || c.IdentityIssuer != gitLabIssuer {
			t.Fatal("GitLab settings did not reach the connection")
		}
		delete(env, "GIT_CONNECTIONS")
	}
	yaml := settingsFile(t, `git_connections:
  - id: blog
    provider: gitlab
    project: 42
    branch: main
    directory: articles
    base_url: https://gitlab.example.org
    author: merge_request
    identity_issuer: https://login.example.org/gitlab
    token: token-fixture
    secret: webhook-secret-fixture
`)
	opt, err := ParseStartup([]string{"--config", yaml, "--check-config"}, env.lookup, io.Discard)
	if err != nil || opt.Config.git.connections["blog"].Author != gitpublish.MergeRequestAuthor {
		t.Fatal("static YAML", err)
	}
	for _, bad := range []string{
		`"author":"merge_request"`, `"author":"other"`, `"author":-1`, `"author":0`, `"author":null`, `"author":"2"`,
		`"author":2,"identity_issuer":"https://gitlab.example.org"`,
		`"author":"merge_request","identity_issuer":"http://gitlab.example.org"`,
		`"author":2,"typo":"secret-value"`,
		`"author":2,"base_url":null`, `"author":2,"base_url":""`,
		`"author":2,"base_url":"http://gitlab.example.org"`, `"author":2,"base_url":"gitlab.example.org"`,
		`"author":2,"base_url":"https:///no-host"`, `"author":2,"base_url":"https://gitlab.example.org:70000"`,
		`"author":2,"base_url":"https://gitlab.example.org:443:80"`, `"author":2,"base_url":"https://[bad]"`,
		`"author":2,"base_url":"https://secret-value@gitlab.example.org"`,
		`"author":2,"base_url":"https://gitlab.example.org/../other"`,
		`"author":2,"base_url":"https://gitlab.example.org/?token=secret-value"`,
		`"author":2,"base_url":"https://gitlab.example.org/#secret-value"`,
	} {
		env["GIT_CONNECTIONS"] = "[{" + base + "," + bad + "}]"
		for _, args := range [][]string{nil, {"--check-config"}} {
			_, err := ParseStartup(args, env.lookup, io.Discard)
			if err == nil || strings.Contains(err.Error(), "secret-value") || strings.Contains(err.Error(), "fixture") {
				t.Errorf("expected a safe configuration error for %s, got %v", bad, err)
			}
		}
	}
	for _, field := range []string{dynamic, `"author":2,` + endpoint} {
		env["GIT_CONNECTIONS"] = "[{" + strings.Replace(base, "gitlab", "github", 1) + `,"repository":"test/blog",` + field + "}]"
		if _, err := ParseStartup(nil, env.lookup, io.Discard); err == nil {
			t.Error("GitLab-only settings accepted on GitHub")
		}
	}
}

func mrServer(t *testing.T) (*server, *gitConnection, *fakeGit, client) {
	t.Helper()
	s, c, g, anon := strictServer(t)
	c.Config.Provider = "gitlab"
	c.BaseURL = "https://gitlab.example.org"
	c.IdentityIssuer = gitLabIssuer
	c.Author = gitpublish.MergeRequestAuthor
	g.merge.AuthorID = 123
	g.merge.Files = []gitpublish.File{{Path: "articles/shared.md"}}
	g.files[g.merge.SHA+"articles/shared.md"] = "---\ntitle: Shared\n---\nFirst version"
	return s, c, g, anon
}

func TestGitMRRetryAndVisibility(t *testing.T) {
	s, _, g, anon := mrServer(t)
	ctx := t.Context()
	admin, owner, other := anon.login(t, "alex"), anon.login(t, "maya"), anon.login(t, "noah")
	// Same subject at another issuer, same issuer with another subject.
	if _, err := s.pool.Exec(ctx, `INSERT INTO identities(issuer,subject,user_id) VALUES
 ('https://unrelated.example.org','123',2),($1,'456',3)`, gitLabIssuer); err != nil {
		t.Fatal(err)
	}
	hook := func() string { return anon.call(t, "POST", hookURL, nil, 200) }
	history := func(c client) string { return c.call(t, "GET", historyURL, nil, 200) }
	g.merge.AuthorID = 0
	mustContain(t, hook(), missingMRAuthor.message, true)
	g.merge.AuthorID = 123
	mustContain(t, hook(), unknownMRAuthor.message, true)
	owner.call(t, "GET", historyURL, nil, 403)
	mustContain(t, owner.call(t, "GET", "/api/me", nil, 200), `"git_imports":false`, true)
	mustContain(t, history(other), `"items":[]`, true)
	for _, want := range []string{unknownMRAuthor.message, `"retryable":true`, "sign in", "articles/shared.md"} {
		mustContain(t, history(admin), want, true)
	}
	other.call(t, "GET", "/api/articles/shared", nil, 404)
	other.call(t, "POST", mrRetryURL, nil, 403)
	if _, err := s.pool.Exec(ctx, "INSERT INTO identities(issuer,subject,user_id) VALUES($1,'123',2)", gitLabIssuer); err != nil {
		t.Fatal(err)
	}
	mustContain(t, owner.call(t, "GET", "/api/me", nil, 200), `"git_imports":true`, true)
	mustContain(t, history(owner), `"items":[]`, true)
	owner.call(t, "POST", mrRetryURL, nil, 403)
	retry := func() string { return admin.call(t, "POST", mrRetryURL, nil, 200) }
	if _, err := s.pool.Exec(ctx, "UPDATE users SET role='member' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, retry(), deniedMRAuthor.message, true)
	mustContain(t, history(admin), `"retryable":true`, true)
	owner.call(t, "GET", historyURL, nil, 403)
	if _, err := s.pool.Exec(ctx, "UPDATE users SET role='author' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	mustContain(t, retry(), `"version":1`, true)
	mustContain(t, retry(), "already imported", true)
	for _, c := range []client{owner, admin} {
		data := history(c)
		if strings.Count(data, "articles/shared.md") != 1 || !strings.Contains(data, `"version":1`) || strings.Contains(data, "author_id") || strings.Contains(data, gitLabIssuer) {
			t.Fatalf("unexpected result after retry: %s", data)
		}
	}
	mustContain(t, history(other), `"items":[]`, true)
	mustContain(t, other.call(t, "GET", "/api/articles/shared", nil, 200), "Maya Chen", true)
}

func TestGitMROwnership(t *testing.T) {
	s, conn, g, anon := mrServer(t)
	ctx := t.Context()
	if _, err := s.pool.Exec(ctx, `INSERT INTO identities(issuer,subject,user_id) VALUES
 ($1,'123',2),($1,'456',3),($1,'789',1)`, gitLabIssuer); err != nil {
		t.Fatal(err)
	}
	asset := strings.Repeat("c", 64)
	if _, err := s.pool.Exec(ctx, "INSERT INTO assets(id,owner_id,mime) VALUES($1,2,'image/png')", asset); err != nil {
		t.Fatal(err)
	}
	owner, other := anon.login(t, "maya"), anon.login(t, "noah")
	send := func(sha string, author int64, body string) string {
		g.merge.SHA, g.merge.AuthorID = strings.Repeat(sha, 40), author
		g.files[g.merge.SHA+"articles/shared.md"] = "---\ntitle: Shared\n---\n" + body + "\n\n![owned](/media/" + asset + ")"
		return anon.call(t, "POST", hookURL, nil, 200)
	}
	mustContain(t, send("a", 123, "By Maya"), `"version":1`, true)
	mustContain(t, send("b", 123, "Maya updated"), `"version":2`, true)
	mustContain(t, send("c", 456, "By Noah"), foreignArticle.message, true)
	mustContain(t, other.call(t, "GET", historyURL, nil, 200), foreignArticle.message, true)
	mustContain(t, owner.call(t, "GET", historyURL, nil, 200), foreignArticle.message, false)
	mustContain(t, owner.call(t, "GET", "/api/articles/shared", nil, 200), "Maya updated", true)
	// An admin may edit, including keeping the owner's existing media.
	mustContain(t, send("d", 789, "Admin updated"), `"version":3`, true)
	var author, editor int64
	err := s.pool.QueryRow(ctx, `SELECT a.author_id,r.editor_id FROM articles a
 JOIN article_revisions r ON r.article_id=a.id AND r.version=a.version WHERE a.slug='shared'`).Scan(&author, &editor)
	if err != nil || author != 2 || editor != 1 {
		t.Fatal(author, editor, err)
	}
	// A fixed author connection retains its original ownership rule.
	conn.Author, conn.IdentityIssuer = 1, ""
	mustContain(t, send("e", 789, "Fixed admin"), "article archived or source changed", true)
	conn.BaseURL = "https://another.gitlab.example.org"
	owner.call(t, "GET", "/api/articles/shared", nil, 503)
}

func TestGitMRRecheckBeforeWrite(t *testing.T) {
	s, _, g, anon := mrServer(t)
	ctx := t.Context()
	if _, err := s.pool.Exec(ctx, "INSERT INTO identities(issuer,subject,user_id) VALUES($1,'123',2)", gitLabIssuer); err != nil {
		t.Fatal(err)
	}
	g.beforeRead = func() {
		if _, err := s.pool.Exec(ctx, "UPDATE users SET role='member' WHERE id=2"); err != nil {
			t.Fatal(err)
		}
	}
	mustContain(t, anon.call(t, "POST", hookURL, nil, 200), deniedMRAuthor.message, true)
	if _, err := s.pool.Exec(ctx, "UPDATE users SET role='author' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	g.beforeRead = func() {
		if _, err := s.pool.Exec(ctx, "DELETE FROM identities WHERE issuer=$1 AND subject='123'", gitLabIssuer); err != nil {
			t.Fatal(err)
		}
	}
	mustContain(t, anon.call(t, "POST", hookURL, nil, 200), unknownMRAuthor.message, true)
	anon.login(t, "maya").call(t, "GET", "/api/articles/shared", nil, 404)
}

type concurrentMRs struct{ *fakeGit }

func (g concurrentMRs) Merged(_ context.Context, n int64) (gitpublish.Merge, error) {
	return gitpublish.Merge{SHA: fmt.Sprintf("%040x", n), AuthorID: n, Files: []gitpublish.File{{Path: fmt.Sprintf("articles/post-%d.md", n)}}}, nil
}

func TestGitMRConcurrentAuthors(t *testing.T) {
	s, c, g, anon := mrServer(t)
	ctx := t.Context()
	c.Provider = concurrentMRs{g}
	if _, err := s.pool.Exec(ctx, `INSERT INTO identities(issuer,subject,user_id) VALUES ($1,'123',2),($1,'456',3)`, gitLabIssuer); err != nil {
		t.Fatal(err)
	}
	admin := anon.login(t, "alex")
	for _, n := range []int{123, 456} {
		g.files[fmt.Sprintf("%040xarticles/post-%d.md", n, n)] = "---\ntitle: Concurrent articles\n---\nText"
	}
	var wg sync.WaitGroup
	for _, n := range []int{123, 456, 123, 456} {
		wg.Go(func() {
			w := admin.send("POST", fmt.Sprintf("/api/admin/git/blog/retry/%d", n), nil)
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"version":1`) {
				t.Errorf("MR %d: %s", n, w.Body)
			}
		})
	}
	wg.Wait()
	for who, n := range map[string]int{"maya": 123, "noah": 456} {
		var page struct{ Items []gitHistoryItem }
		raw := anon.login(t, who).call(t, "GET", historyURL, nil, 200)
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != 1 || page.Items[0].Slug != fmt.Sprintf("post-%d", n) {
			t.Fatal(who, raw, err)
		}
	}
}
