package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/karma-git/stackbyline/internal/document"
)

func TestTranslationCLI(t *testing.T) {
	cli := os.Getenv("STACKBYLINE_TEST_CLI")
	if cli == "" {
		t.Skip("set STACKBYLINE_TEST_CLI to a built community executable")
	}
	s, anon := translationServer(t, Config{ManualTranslation: true})
	owner := anon.login(t, "maya")
	site := httptest.NewServer(anon.h)
	defer site.Close()
	key := issueMCPToken(t, owner, "draft").Token
	run := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), cli, args...)
		cmd.Env = append(os.Environ(), "COMMUNITY_URL="+site.URL, "COMMUNITY_TOKEN="+key)
		cmd.Stdin = strings.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		if err != nil {
			t.Fatalf("community %v: %v %s", args, err, stderr.String())
		}
		if (args[0] == "pull" || args[1] == "pull") && stderr.String() != "Version 1\n" {
			t.Fatal(stderr.String())
		}
		return string(stdout)
	}
	a := saveDoc(t, owner, "", object{"title": "Queues", "body": "Send `foo`.", "status": "published"})
	source := run("", "translation", "pull", "--source", "-slug", a.Slug)
	mustContain(t, source, "language: en", true)
	text := "---\ntitle: Очереди\nlanguage: ru\ndescription: Пример\n---\nОтправьте `foo`."
	var receipt translationReceipt
	raw := run(text, "translation", "-slug", a.Slug, "-version", "1", "--language", "ru", "-")
	if json.Unmarshal([]byte(raw), &receipt) != nil || receipt.DraftID == 0 {
		t.Fatal(raw)
	}
	draft := run("", "translation", "pull", "-slug", a.Slug)
	parsed, err := document.Parse(draft)
	if err != nil || parsed.Language != "ru" || parsed.Title != "Очереди" || parsed.Body != "Отправьте `foo`." {
		t.Fatal(draft, err)
	}
	owner.call(t, "POST", "/api/articles/"+a.Slug+"/translation/approve", object{"version": 1, "draft_id": receipt.DraftID}, 200)
	if run("", "pull", "--lang", "ru", a.Slug) != draft {
		t.Fatal("translation did not round-trip")
	}
	mustContain(t, run("", "find", "--query", "Очереди", "--lang", "ru"), "/article/"+a.Slug+"?lang=ru", true)
	checkJobs(t, s, `SELECT NOT EXISTS(SELECT FROM editorial_jobs)`)
}
