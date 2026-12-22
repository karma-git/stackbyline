package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/gitpublish"
)

// Only tests use the system Git. The worker talks real smart HTTPS to
// git-http-backend, with a small GitLab API fixture on the same origin.
type mirrorLab struct {
	root, repo, work       string
	endpoint               *httptest.Server
	offline, lose, advance atomic.Bool
	pushes                 atomic.Int32
}

func (l *mirrorLab) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Someone", "GIT_AUTHOR_EMAIL=other@example.org", "GIT_COMMITTER_NAME=Someone", "GIT_COMMITTER_EMAIL=other@example.org")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s (%v)", args, data, err)
	}
	return strings.TrimSpace(string(data))
}
func (l *mirrorLab) edit(t *testing.T, path, data string) {
	t.Helper()
	l.git(t, l.work, "pull", "--ff-only", "origin", "main")
	file := filepath.Join(l.work, path)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	l.git(t, l.work, "add", path)
	l.git(t, l.work, "commit", "-m", "Other work")
	l.git(t, l.work, "push", "origin", "main")
}

func newMirrorLab(t *testing.T) *mirrorLab {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("requires git http-backend")
	}
	root := t.TempDir()
	l := &mirrorLab{root: root, repo: filepath.Join(root, "team", "blog.git"), work: filepath.Join(root, "work")}
	l.git(t, root, "init", "-b", "main", l.work)
	l.git(t, l.work, "commit", "--allow-empty", "-m", "Initial")
	l.git(t, root, "clone", "--bare", l.work, l.repo)
	l.git(t, l.repo, "config", "http.receivepack", "true")
	l.git(t, l.repo, "config", "uploadpack.allowFilter", "true")
	l.git(t, l.work, "remote", "add", "origin", l.repo)
	l.edit(t, "articles/other.md", "Existing")
	backend := &cgi.Handler{Path: bin, Args: []string{"http-backend"}, Root: "/lab", Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=bot", "GIT_CONFIG_GLOBAL=/dev/null"}}
	l.endpoint = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.offline.Load() {
			http.Error(w, "private details", 503)
			return
		}
		if strings.Contains(r.URL.String(), "project-secret") {
			t.Error("credential in Git URL")
		}
		if strings.HasPrefix(r.URL.Path, "/lab/api/v4/") {
			if r.Header.Get("PRIVATE-TOKEN") != "project-secret" || r.Header.Get("Authorization") != "" {
				t.Error("wrong API auth")
			}
			switch r.URL.Path {
			case "/lab/api/v4/projects/42":
				reply(w, object{"id": 42, "path_with_namespace": "team/blog", "http_url_to_repo": "https://" + r.Host + "/lab/team/blog.git"})
			case "/lab/api/v4/user":
				reply(w, object{"id": 88, "name": "Project bot", "username": "project_42_bot_example", "bot": true, "email": "bot@example.org"})
			case "/lab/api/v4/projects/42/repository/merge_base":
				refs := r.URL.Query()["refs[]"]
				if len(refs) != 2 || len(refs[0]) != 40 || len(refs[1]) != 40 {
					http.Error(w, "missing refs", 400)
					return
				}
				cmd := exec.Command("git", "-C", l.repo, "merge-base", refs[0], refs[1])
				out, err := cmd.Output()
				if err != nil {
					http.NotFound(w, r)
					return
				}
				reply(w, object{"id": strings.TrimSpace(string(out))})
			default:
				http.NotFound(w, r)
			}
			return
		}
		_, password, ok := r.BasicAuth()
		if !ok || password != "project-secret" || r.Header.Get("PRIVATE-TOKEN") != "" || !strings.HasPrefix(r.URL.Path, "/lab/team/blog.git/") {
			t.Error("wrong smart HTTP auth or path")
			w.WriteHeader(403)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			l.pushes.Add(1)
			if l.advance.Swap(false) {
				l.edit(t, "concurrent.md", "Preserve")
			}
			if l.lose.Swap(false) {
				backend.ServeHTTP(httptest.NewRecorder(), r)
				http.Error(w, "private hook response", 502)
				return
			}
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(l.endpoint.Close)
	return l
}
func (l *mirrorLab) destination(t *testing.T) *mirrorConnection {
	t.Helper()
	cfg := gitpublish.Config{ID: "portal", Mode: "mirror", Provider: "gitlab", BaseURL: gitpublish.GitLabURL(l.endpoint.URL + "/lab/"), Project: 42, Branch: "main", Directory: "portal", IdentityIssuer: gitLabIssuer, Token: "project-secret"}
	writer, err := gitpublish.NewMirror(cfg, l.endpoint.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return &mirrorConnection{cfg, writer}
}
func mirrorServer(t *testing.T, dest *mirrorConnection) (*server, client) {
	t.Helper()
	pool := testPool(t)
	// Seed the normal test accounts before attaching any mirrors.
	cfg := Config{Demo: true, Origin: "http://localhost:3000", Media: t.TempDir(), QueueDriver: "postgres"}
	if _, err := New(t.Context(), cfg, pool); err != nil {
		t.Fatal(err)
	}
	cfg.git = &gitPublishing{mirrors: map[string]*mirrorConnection{mirrorTarget(dest.Config): dest}}
	h, err := New(t.Context(), cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{Config: cfg, pool: pool}
	jobSQL(t, s, `INSERT INTO identities(issuer,subject,user_id) VALUES ($1,'42',2),($1,'43',3)`, gitLabIssuer)
	jobSQL(t, s, `INSERT INTO git_profiles(user_id,issuer,preferred_login,verified_emails) VALUES
 (2,$1,'maya',ARRAY['maya@example.org']),(3,$1,'noah',ARRAY['noah@example.org'])`, gitLabIssuer)
	return s, client{h, nil}
}

const profilesURL = "/api/git/profiles"
const mirrorsURL = "/api/git/mirrors"

func chooseEmail(t *testing.T, c client, login, email string) {
	t.Helper()
	c.call(t, "PUT", profilesURL, object{"issuer": gitLabIssuer, "login": login, "email": email}, 200)
}
func mirrorID(t *testing.T, s *server, a saved, event int) int64 {
	t.Helper()
	var id int64
	if err := s.pool.QueryRow(t.Context(), "SELECT id FROM editorial_jobs WHERE article_id=$1 AND mirror_event=$2", a.ID, event).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMirrorSmartHTTP(t *testing.T) {
	l := newMirrorLab(t)
	s, anon := mirrorServer(t, l.destination(t))
	owner := anon.login(t, "maya")
	admin := anon.login(t, "alex")
	chooseEmail(t, owner, "maya", "maya@example.org")
	post := object{"title": "First\nline", "description": "Example", "tags": []string{"git"}, "body": "Example /media/123", "status": "published", "related": []object{{"repository": "team/blog", "path": "go.mod"}}}
	a := saveDoc(t, owner, "", post)
	path := "portal/maya/" + a.Slug + ".md"
	first := mirrorID(t, s, a, 1)
	l.lose.Store(true)
	runTwice(t, s, first)
	checkJobs(t, s, `SELECT state='queued' AND attempts=1 AND error<>'' AND next_attempt_at>now() FROM editorial_jobs WHERE id=$1`, first)
	head := l.git(t, l.repo, "rev-parse", "main")
	checkJobs(t, s, "SELECT expected_sha=$1 AND path=$2 AND NOT owned FROM git_mirror_bindings", head, path)
	if got := l.git(t, l.repo, "log", "-1", "--format=%an <%ae> %cn <%ce>%n%B"); got != "Maya Chen <maya@example.org> Project bot <bot@example.org>\nPublish: First line\n\n"+s.Origin+"/article/"+a.Slug {
		t.Fatal(got)
	}
	raw := l.git(t, l.repo, "show", "main:"+path)
	d, err := document.Parse(raw)
	if err != nil || len(d.Related) != 1 || d.Body != post["body"] || d.Title != post["title"] {
		t.Fatal(err, raw)
	}
	l.edit(t, "articles/other.md", "Preserved after lost acknowledgement")
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", first)
	runTwice(t, s, first)
	checkJobs(t, s, "SELECT state='ready' AND mirror_sha=$1 FROM editorial_jobs WHERE id=$2", head, first)
	if l.pushes.Load() != 1 {
		t.Fatal("redelivered successful push")
	}
	chooseEmail(t, owner, "changed", "maya@example.org")
	post["version"] = a.Version
	a = saveDoc(t, owner, a.Slug, post)
	runTwice(t, s, mirrorID(t, s, a, 2))
	if l.pushes.Load() != 1 {
		t.Fatal("empty commit")
	}
	l.edit(t, path, "External edit")
	post["version"], post["title"], post["body"] = a.Version, "Second", "Updated"
	a = saveDoc(t, owner, a.Slug, post)
	l.advance.Store(true)
	third := mirrorID(t, s, a, 3)
	runTwice(t, s, third)
	checkJobs(t, s, `SELECT state='queued' AND attempts=1 FROM editorial_jobs WHERE id=$1`, third)
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", third)
	runTwice(t, s, third)
	if l.git(t, l.repo, "log", "-1", "--format=%s") != "Update: Second" || l.git(t, l.repo, "show", "main:concurrent.md") != "Preserve" || !strings.Contains(l.git(t, l.repo, "show", "main:"+path), "Updated") {
		t.Fatal("failed to rebase the update")
	}
	chooseEmail(t, owner, "", "")
	admin.call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 200)
	runTwice(t, s, mirrorID(t, s, a, 4))
	if l.git(t, l.repo, "log", "-1", "--format=%s %ae") != "Archive: Second bot@example.org" || l.git(t, l.repo, "ls-tree", "-r", "--name-only", "main", "portal") != "" {
		t.Fatal("archive failed")
	}
	if l.git(t, l.repo, "show", "main:articles/other.md") != "Preserved after lost acknowledgement" {
		t.Fatal("lost unrelated file")
	}
	l.git(t, l.repo, "fsck", "--strict")
}

func publishAfterRecovery(t *testing.T, owner client) saved {
	t.Helper()
	cli := os.Getenv("STACKBYLINE_TEST_CLI")
	if cli == "" {
		return saveDoc(t, owner, "", object{"title": "After recovery", "body": "Public", "status": "published"})
	}
	site := httptest.NewServer(owner.h)
	defer site.Close()
	cmd := exec.CommandContext(t.Context(), cli, "add", "--publish", "--title", "After recovery", "--body", "Public")
	cmd.Env = append(os.Environ(), "COMMUNITY_URL="+site.URL, "COMMUNITY_TOKEN="+issueMCPToken(t, owner, "publish").Token)
	raw, err := cmd.Output()
	var article saved
	if err != nil || json.Unmarshal(raw, &article) != nil || article.ID == 0 {
		t.Fatal("CLI publication failed", err)
	}
	return article
}

func TestMirrorWorkers(t *testing.T) {
	for _, driver := range []string{"postgres", "nats", "kafka"} {
		t.Run(driver, func(t *testing.T) {
			cfg := Config{QueueDriver: driver}
			if driver == "kafka" {
				cfg.Kafka = testKafka(t, "mirror")
			}
			if driver == "nats" {
				cfg.NATS = os.Getenv("TEST_NATS_URL")
				if cfg.NATS == "" {
					t.Skip("set TEST_NATS_URL")
				}
			}
			l := newMirrorLab(t)
			s, anon := mirrorServer(t, l.destination(t))
			owner := anon.login(t, "maya")
			chooseEmail(t, owner, "maya", "maya@example.org")
			cfg.git, cfg.Process, cfg.Origin = s.git, "worker", s.Origin
			l.offline.Store(true)
			a := saveDoc(t, owner, "", object{"title": "Offline", "body": "First", "status": "published"})
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
			var wg sync.WaitGroup
			defer func() { cancel(); wg.Wait() }()
			for range 2 {
				wg.Go(func() { RunJobs(ctx, cfg, s.pool) })
			}
			wait := func(event int, state string) {
				t.Helper()
				for {
					var status, reason string
					var attempts int
					err := s.pool.QueryRow(ctx, `SELECT state,error,attempts FROM editorial_jobs WHERE article_id=$1 AND mirror_event=$2`, a.ID, event).Scan(&status, &reason, &attempts)
					if err != nil || status == "failed" {
						t.Fatalf("job %d %v %s", event, err, reason)
					}
					if status == state && attempts > 0 {
						return
					}
					time.Sleep(75 * time.Millisecond)
				}
			}
			wait(1, "queued")
			anon.login(t, "alex").call(t, "POST", fmt.Sprintf("/api/articles/%d/archive", a.ID), nil, 200)
			l.offline.Store(false)
			wait(2, "ready")
			checkJobs(t, s, `SELECT state='cancelled' FROM editorial_jobs WHERE article_id=$1 AND mirror_event=1`, a.ID)
			if l.pushes.Load() != 0 {
				t.Fatal("archived content sent")
			}
			l.lose.Store(true)
			a = publishAfterRecovery(t, owner)
			wait(1, "queued")
			l.edit(t, "unrelated.md", "Preserved")
			wait(1, "ready")
			if l.pushes.Load() != 1 {
				t.Fatal("lost push response caused duplicate")
			}
			saveDoc(t, owner, a.Slug, object{"title": "Private", "body": "Secret", "version": 1, "status": "draft"})
			wait(2, "ready")
			if l.git(t, l.repo, "log", "-1", "--format=%s") != "Unpublish: After recovery" || l.git(t, l.repo, "ls-tree", "-r", "main", "portal") != "" || l.git(t, l.repo, "show", "main:unrelated.md") != "Preserved" {
				t.Fatal("private text leaked or file retained")
			}
		})
	}
}

func TestMirrorConflictsAndBranchRules(t *testing.T) {
	l := newMirrorLab(t)
	dest := l.destination(t)
	l.git(t, l.repo, "config", "uploadpack.allowFilter", "false")
	l.edit(t, "portal/maya/existing.md", "same")
	l.edit(t, "portal/maya/directory.md/another", "keep")
	if err := os.Symlink("../articles", filepath.Join(l.work, "portal", "link")); err != nil {
		t.Fatal(err)
	}
	l.git(t, l.work, "add", "portal/link")
	l.git(t, l.work, "update-index", "--add", "--cacheinfo", "160000,"+l.git(t, l.repo, "rev-parse", "main")+",portal/maya/submodule.md")
	l.git(t, l.work, "commit", "-m", "Other file types")
	l.git(t, l.work, "push", "origin", "main")
	c := gitpublish.Change{Operation: "Publish", Title: "Test", Name: "Maya", Email: "maya@example.org", URL: "https://site.test/article/test", Data: []byte("same")}
	var reserved string
	deliver := func(path string, want error) {
		t.Helper()
		c.Path = path
		reserved = ""
		_, err := dest.Deliver(t.Context(), c, func(sha string) error { reserved = sha; return nil })
		if err != want {
			t.Fatalf("%s got %v want %v", path, err, want)
		}
	}
	deliver("portal/maya/existing.md", gitpublish.ErrOccupied)
	c.Owned = true
	for _, path := range []string{"portal/maya/directory.md", "portal/link/escape.md", "portal/maya/submodule.md", "portal/maya/existing.md/child.md"} {
		deliver(path, gitpublish.ErrPath)
	}
	c.Operation = "Archive"
	deliver("portal/maya/absent.md", nil)
	c.Owned = false
	deliver("portal/maya/existing.md", nil)
	if l.pushes.Load() != 0 || l.git(t, l.repo, "show", "main:portal/maya/existing.md") != "same" {
		t.Fatal("unowned file changed")
	}
	c.Operation = "Publish"
	if err := os.WriteFile(filepath.Join(l.repo, "hooks", "pre-receive"), []byte("#!/bin/sh\necho 'private hook output' >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	deliver("portal/maya/protected.md", gitpublish.ErrRejected)
	if len(reserved) != 40 || l.pushes.Load() != 1 {
		t.Fatal("missing durable push intent")
	}
	absent := dest.Config
	absent.Branch = "missing"
	writer, err := gitpublish.NewMirror(absent, l.endpoint.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	dest.mirrorWriter = writer
	deliver("portal/maya/other.md", gitpublish.ErrBranch)
}
