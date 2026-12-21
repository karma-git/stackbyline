package app

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type environment map[string]string

func (e environment) lookup(k string) (string, bool) { v, ok := e[k]; return v, ok }

func settingsFile(t *testing.T, data string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "stackbyline.yaml")
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

// Fail if a new setting silently disappears at a deployment boundary.
func TestStartupInventory(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile("../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var compose struct {
		Services map[string]struct{ Environment map[string]any }
	}
	var helm struct{ Features map[string]*bool }
	var schema struct {
		Properties map[string]struct{ Properties map[string]any }
	}
	for path, dst := range map[string]any{
		"compose.yaml": &compose, "deploy/helm/values.yaml": &helm, "deploy/helm/values.schema.json": &schema,
	} {
		if err := yaml.Unmarshal(read(path), dst); err != nil {
			t.Fatal(path, err)
		}
	}
	docs := string(read("docs/operations.md"))
	example, demo := string(read(".env.example")), string(read("demo.env"))
	defaults := Config{}.features()
	for key := range settings {
		if _, ok := compose.Services["app"].Environment[key]; !ok {
			t.Errorf("missing %s in Compose", key)
		}
		if !booleanSetting(key) {
			continue
		}
		feature := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(key, "ENABLE_"), "BEHIND_"))
		if enabled, ok := defaults[feature]; !ok || enabled {
			t.Errorf("missing or enabled by default in /api/me: %s", feature)
		}
		if !strings.Contains(docs, "| `"+key+"` |") {
			t.Errorf("missing %s in operations table", key)
		}
		if !strings.Contains(example, "\n"+key+"=false\n") || !strings.Contains(demo, "\n"+key+"=") {
			t.Errorf("check %s in .env.example and demo.env", key)
		}
		if key != "DEMO" {
			if val, ok := helm.Features[key]; !ok || val != nil || schema.Properties["features"].Properties[key] == nil {
				t.Errorf("missing %s or unsafe default in Helm", key)
			}
		}
	}
}

func TestStartupSources(t *testing.T) {
	env := environment{
		"BASE_URL": "https://engineering.example", "DATABASE_URL": "postgres://db/example",
		"LISTEN": "127.0.0.1:3300", "MEDIA_DIR": "/var/tmp/media", "MEDIA_QUOTA_BYTES": "50000",
		"ENABLE_COMMENTS": "true", "ENABLE_SOCIAL": "true", "ENABLE_ENDORSEMENTS": "true",
		"ENABLE_READER": "true", "ENABLE_GRAVATAR": "true", "ENABLE_MCP": "true",
		"ENABLE_RANKING": "true", "BEHIND_CLOUDFLARE_TUNNEL": "true",
		"ENABLE_OIDC": "true", "OIDC_ISSUER": "https://id.example", "OIDC_CLIENT_ID": "test",
		"OIDC_CLIENT_SECRET": "example-only", "BRAND_NAME": "Engineering notes",
		"BRAND_ACCENT": "#334455", "RELAY_PROCESS": "web",
	}
	cli := []string{"--listen", "127.0.0.1:3300", "--base-url=https://engineering.example/",
		"--database-url=postgres://db/example", "--media-dir=/var/tmp/media", "--media-quota-bytes=50000",
		"--enable-comments", "--enable-social", "--enable-endorsements", "--enable-reader", "--enable-gravatar",
		"--enable-mcp", "--enable-ranking", "--behind-cloudflare-tunnel",
		"--enable-oidc", "--oidc-issuer=https://id.example", "--oidc-client-id=test", "--oidc-client-secret=example-only",
		"--brand-name=Engineering notes", "--brand-accent=#334455", "--relay-process=web"}
	file := settingsFile(t, `base_url: https://engineering.example
database_url: postgres://db/example
listen: 127.0.0.1:3300
media_dir: /var/tmp/media
media_quota_bytes: 50000
enable_comments: true
enable_social: true
enable_endorsements: true
enable_reader: true
enable_gravatar: true
enable_mcp: true
enable_ranking: true
behind_cloudflare_tunnel: true
enable_oidc: true
oidc_issuer: https://id.example
oidc_client_id: test
oidc_client_secret: example-only
brand_name: Engineering notes
brand_accent: "#334455"
relay_process: web
`)
	expected, err := ParseStartup(nil, env.lookup, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := expected.Config
	if !c.Social || !c.Endorsements || !c.Reader || !c.Gravatar || !c.Comments || !c.MCP || !c.Ranking || !c.BehindTunnel ||
		c.Issuer == "" || c.Secret == "" || c.Addr != "127.0.0.1:3300" || c.MediaQuota != 50000 || expected.DatabaseURL != env["DATABASE_URL"] {
		t.Fatal("missing startup settings")
	}
	for source, args := range map[string][]string{"flags": cli, "file": {"--config", file}} {
		got, err := ParseStartup(args, environment{}.lookup, io.Discard)
		if err != nil || !reflect.DeepEqual(expected, got) {
			t.Fatalf("different settings from %s: %v", source, err)
		}
	}
}

func TestStartupOverrides(t *testing.T) {
	file := settingsFile(t, "base_url: https://example.test\nbrand_name: Old\nenable_reader: true\nenable_social: true\nenable_mcp: true\n")
	env := environment{"STACKBYLINE_CONFIG": file, "ENABLE_READER": "false", "ENABLE_SOCIAL": "true", "BRAND_NAME": "New", "DATABASE_URL": "postgres://db/test"}
	opt, err := ParseStartup([]string{"--enable-social=false", "--enable-reader", "--brand-name=", "--check-config"}, env.lookup, io.Discard)
	if err != nil || opt.Config.Social || !opt.Config.Reader || !opt.Config.MCP || opt.Config.Brand.Name != "" || !opt.CheckConfig || opt.DatabaseURL != env["DATABASE_URL"] {
		t.Fatal("explicit CLI false or empty did not override lower layers", err)
	}
	opt, err = ParseStartup(nil, env.lookup, io.Discard)
	if err != nil || opt.Config.Reader || !opt.Config.Social || opt.Config.Brand.Name != "New" {
		t.Fatal("environment precedence or leaked flags", err)
	}
	env["STACKBYLINE_CONFIG"] = "missing"
	if _, err = ParseStartup([]string{"--config=" + file}, env.lookup, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestStartupRejectsMistakes(t *testing.T) {
	env := environment{"BASE_URL": "https://example.test"}
	for _, data := range []string{
		"", "# comment", "[]", "foo: true", "base_url: 12", "enable_comments: yes", "enable_comments: \"true\"",
		"enable_comments: 1", "enable_comments: null", "enable_comments: true\nenable_comments: false",
		"enable_social: true\n---\nenable_social: false", "enable_mcp: true\n---\n", "enable_mcp: [true]",
		"<<: {enable_mcp: true}", "enable_git: true\ngit_connections: []", "media_quota_bytes: -42",
		"enable_mcp: &enabled true\nenable_reader: *enabled", "!!str {enable_comments: true}",
		"git_connections: [{<<: {disabled: true}}]", "git_connections: [{id: foo, id: bar}]",
		"instance_audience: corporate\npublic_read: true", "instance_audience: invalid", "instance_audience: public\ndemo: true",
		"enable_git: true\ngit_connections: [{unexpected: do-not-print}]", "enable_speech: true",
		"enable_translation: true\ntranslation_api_key: do-not-print", "oidc_client_secret: [do-not-print",
	} {
		_, err := ParseStartup([]string{"--config", settingsFile(t, data)}, env.lookup, io.Discard)
		if err == nil || strings.Contains(err.Error(), "do-not-print") {
			t.Errorf("invalid file accepted or leaked credentials: %q", data)
		}
	}
	for _, args := range [][]string{
		{"--config", "missing.yaml"}, {"--config="}, {"--backfill-git-html"}, {"--enable-commets"},
		{"--enable-social=maybe"}, {"--enable-git"}, {"--enable-oidc"}, {"--demo"}, {"unexpected"},
		{"--listen=localhost"}, {"--listen=:"}, {"--listen=:65536"}, {"--base-url=https://:8000"},
	} {
		if _, err := ParseStartup(args, env.lookup, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	for key := range settings {
		if !booleanSetting(key) {
			continue
		}
		env[key] = "ture"
		if _, err := ParseStartup(nil, env.lookup, io.Discard); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("missing boolean validation: %s", key)
		}
		delete(env, key)
	}
}

func TestStartupProvidersAndSecrets(t *testing.T) {
	file := settingsFile(t, `base_url: https://team.example
enable_translation: true
translation_url: https://translation.example/v1/chat/completions
translation_model: local
enable_speech: true
speech_provider: elevenlabs
speech_voice_ru: voice1
speech_voice_en: voice2
enable_git: true
git_connections:
  - id: ops
    provider: gitlab
    project: 42
    directory: articles
    branch: main
    validation: v1
    author: 2
    token: sample-only
    secret: example-for-testing-only
r2_account_id: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
r2_private_bucket: test-private
`)
	env := environment{"STACKBYLINE_CONFIG": file, "TRANSLATION_API_KEY": "do-not-print", "ELEVENLABS_API_KEY": "do-not-print", "R2_ACCESS_KEY_ID": "sample", "R2_SECRET_ACCESS_KEY": "do-not-print"}
	var output bytes.Buffer
	if _, err := ParseStartup([]string{"--help"}, env.lookup, &output); !errors.Is(err, flag.ErrHelp) || strings.Contains(output.String(), "do-not-print") {
		t.Fatal("unexpected help", err)
	}
	for key := range settings {
		if !strings.Contains(output.String(), key) {
			t.Errorf("%s missing from help", key)
		}
	}
	if _, err := ParseStartup(nil, env.lookup, io.Discard); err == nil || !strings.Contains(err.Error(), "NATS_URL") {
		t.Fatal("missing broker check", err)
	}
	opt, err := ParseStartup([]string{"--nats-url=nats://nats:4222", "-backfill-git-html"}, env.lookup, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c := opt.Config
	if !opt.BackfillGitHTML || c.git == nil || c.git.connections["ops"].Validation != "v1" || c.store == nil || c.Translator == nil || c.Speech == nil || c.NATS == "" {
		t.Fatal("missing provider settings")
	}
	env["GIT_CONNECTIONS"] = "do-not-print"
	opt, err = ParseStartup([]string{"--enable-git=false", "--enable-speech=false", "--enable-translation=false"}, env.lookup, io.Discard)
	if err != nil || opt.Config.NATS != "" || opt.Config.git != nil || opt.Config.Speech != nil || opt.Config.Translator != nil {
		t.Fatal("disabled providers still active", err)
	}
}
