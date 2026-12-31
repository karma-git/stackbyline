package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/karma-git/appkit-go/appkit/config/layers"
	"go.yaml.in/yaml/v3"
)

// One inventory drives CLI help, the environment allowlist and the YAML keys.
// Keep credentials out of flag defaults, diagnostics and the HTTP config.
var settings = map[string]string{
	"ENABLE_MANUAL_TRANSLATION": "allow translation uploads, review and reading without a model",

	"BASE_URL":                 "external HTTPS origin (loopback HTTP for demo)",
	"DATABASE_URL":             "PostgreSQL connection string",
	"LISTEN":                   "HTTP listen address (default :3000)",
	"MEDIA_DIR":                "local media directory (default data)",
	"MEDIA_QUOTA_BYTES":        "total upload quota",
	"AUTHOR_QUOTA_BYTES":       "per-author upload quota",
	"PRIVACY_POLICY_FILE":      "trusted local HTML file for /privacy",
	"INSTANCE_AUDIENCE":        "pin corporate or public database audience",
	"DEFAULT_ROLE":             "role for new accounts, member or author",
	"DEMO":                     "local passwordless demo only",
	"PUBLIC_READ":              "guest article pages, RSS and published media",
	"ENABLE_GRAVATAR":          "allow user-initiated Gravatar imports",
	"ENABLE_SOCIAL":            "subscriptions, votes and social feed filters",
	"ENABLE_ENDORSEMENTS":      "skill endorsements",
	"ENABLE_COMMENTS":          "article discussions and comment moderation",
	"ENABLE_READER":            "mobile Reader API",
	"ENABLE_RANKING":           "rank authors by reputation",
	"ENABLE_MCP":               "MCP article tools",
	"ENABLE_GIT":               "Git publishing and import history",
	"GIT_CONNECTIONS":          "Git publishing connections (JSON array)",
	"BEHIND_CLOUDFLARE_TUNNEL": "trust CF-Connecting-IP and apply tunnel limits",
	"ENABLE_OIDC":              "corporate OpenID Connect login",
	"OIDC_ISSUER":              "OIDC issuer URL",
	"OIDC_CLIENT_ID":           "OIDC client ID",
	"OIDC_CLIENT_SECRET":       "OIDC client secret",
	"OIDC_GROUP":               "required OIDC group",
	"ADMIN_SUBJECT":            "OIDC bootstrap administrator subject",
	"ENABLE_OKTA":              "Okta login",
	"OKTA_ISSUER":              "Okta issuer URL",
	"OKTA_CLIENT_ID":           "Okta client ID",
	"OKTA_CLIENT_SECRET":       "Okta client secret",
	"OKTA_GROUP":               "required Okta group",
	"OKTA_ADMIN_SUBJECT":       "Okta bootstrap administrator subject",
	"ENABLE_GOOGLE":            "Google login",
	"GOOGLE_CLIENT_ID":         "Google client ID",
	"GOOGLE_CLIENT_SECRET":     "Google client secret",
	"ENABLE_GITHUB":            "GitHub login",
	"GITHUB_CLIENT_ID":         "GitHub client ID",
	"GITHUB_CLIENT_SECRET":     "GitHub client secret",
	"DEX_MIGRATION_ISSUER":     "previous Dex issuer for identity migration",
	"ENABLE_TELEGRAM":          "Telegram login",
	"TELEGRAM_CLIENT_ID":       "Telegram client ID",
	"TELEGRAM_CLIENT_SECRET":   "Telegram client secret",
	"ENABLE_TRANSLATION":       "automatic Russian and English translation jobs, review and reading",
	"TRANSLATION_URL":          "translation provider endpoint",
	"TRANSLATION_MODEL":        "translation model",
	"TRANSLATION_API_KEY":      "translation provider API key",
	"ENABLE_SPEECH":            "speech synthesis and audio",
	"SPEECH_PROVIDER":          "speech provider (elevenlabs)",
	"SPEECH_VOICE_RU":          "Russian voice ID",
	"SPEECH_VOICE_EN":          "English voice ID",
	"ELEVENLABS_API_KEY":       "ElevenLabs API key",
	"QUEUE_DRIVER":             "postgres, nats (default with NATS_URL) or kafka",
	"NATS_URL":                 "NATS JetStream URL for editorial jobs",
	"KAFKA_BROKERS":            "comma-separated Kafka host:port addresses",
	"KAFKA_TOPIC":              "dedicated Kafka topic",
	"KAFKA_CONSUMER_GROUP":     "dedicated Kafka consumer group",
	"KAFKA_TLS_CA_FILE":        "additional trusted Kafka CA certificates (PEM)",
	"KAFKA_SASL_MECHANISM":     "SCRAM-SHA-256 or SCRAM-SHA-512",
	"KAFKA_SASL_USERNAME":      "Kafka SCRAM username",
	"KAFKA_SASL_PASSWORD_FILE": "path to the Kafka SCRAM password",
	"RELAY_PROCESS":            "all, web or worker",
	"BRAND_NAME":               "instance display name",
	"BRAND_THEME":              "local YAML file with light and dark palettes and optional fonts",
	"BRAND_ACCENT":             "accent color (#rrggbb)",
	"BRAND_LOGO":               "local logo file",
	"BRAND_FAVICON":            "local favicon file",
	"ASSET_ORIGIN":             "trusted HTTPS origin for static assets",
	"R2_ACCOUNT_ID":            "Cloudflare R2 account ID",
	"R2_PRIVATE_BUCKET":        "private R2 bucket",
	"R2_ACCESS_KEY_ID":         "R2 access key ID",
	"R2_SECRET_ACCESS_KEY":     "R2 secret access key",
}

func booleanSetting(key string) bool {
	return strings.HasPrefix(key, "ENABLE_") || key == "PUBLIC_READ" || key == "BEHIND_CLOUDFLARE_TUNNEL" || key == "DEMO"
}

type Startup struct {
	Config                       Config
	DatabaseURL                  string
	BackfillGitHTML, CheckConfig bool
}

func ConfigFromEnv() (Config, error) {
	opts, err := ParseStartup(nil, os.LookupEnv, io.Discard)
	return opts.Config, err
}

// Keep bare boolean flags while resolving raw strings. AppKit's Bool accepts
// additional spellings such as 1 and t that Stackbyline has always rejected.
type rawBoolFlag struct{ flag.Value }

func (rawBoolFlag) IsBoolFlag() bool { return true }
func (rawBoolFlag) String() string   { return "" }

// ParseStartup resolves explicit flags over environment over the selected file.
// No global flag state, environment mutation, implicit file lookup or network I/O.
func ParseStartup(args []string, lookup func(string) (string, bool), output io.Writer) (Startup, error) {
	var opt Startup
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	file, _ := lookup("STACKBYLINE_CONFIG")
	fs.Func("config", "static YAML file (STACKBYLINE_CONFIG)", func(path string) error {
		if path == "" {
			return errors.New("expected a file path")
		}
		file = path
		return nil
	})
	fs.BoolVar(&opt.CheckConfig, "check-config", false, "validate startup settings and exit before connecting")
	fs.BoolVar(&opt.BackfillGitHTML, "backfill-git-html", false, "restore missing published Git HTML from pinned commits and exit")
	fields := make([]layers.Field, 0, len(settings))
	for key := range settings {
		name := strings.ReplaceAll(strings.ToLower(key), "_", "-")
		fields = append(fields, layers.Field{Key: key, Env: key, Flag: name})
	}
	resolver := layers.Resolver{Fields: fields, LookupEnv: lookup}
	resolve, err := resolver.Bind(fs)
	if err != nil {
		return opt, err
	}
	for _, field := range fields {
		f := fs.Lookup(field.Flag)
		f.Usage = settings[field.Key] + " (" + field.Key + ")"
		if booleanSetting(field.Key) {
			f.Value = rawBoolFlag{f.Value}
		}
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(output, "Usage: server [--config FILE] [options]")
			fmt.Fprintln(output, "Precedence: explicit flags > environment > YAML > defaults.")
			fmt.Fprintln(output, "Example: --enable-comments=false overrides ENABLE_COMMENTS and enable_comments in YAML.")
			fmt.Fprintln(output, "Keep secrets in the environment or a protected file. Command-line values are visible in process listings.")
			fs.SetOutput(output)
			fs.PrintDefaults()
		}
		return opt, err
	}
	if fs.NArg() != 0 {
		return opt, errors.New("unexpected positional argument, use --help for server options")
	}
	// The selected file supplies the lowest explicit layer. Keep our file
	// diagnostics and validate the whole document, including overridden keys.
	if file != "" {
		data := make(map[string]string)
		if err := readSettings(file, data); err != nil {
			return opt, err
		}
		for i, field := range fields {
			if v, ok := data[field.Key]; ok {
				fields[i].Default = &v
			}
		}
	}
	values, err := resolve()
	if err != nil {
		return opt, err
	}
	for key, v := range values {
		if v.Present && booleanSetting(key) && v.Raw != "true" && v.Raw != "false" {
			return opt, fmt.Errorf("%s must be true or false", key)
		}
	}
	if !values["QUEUE_DRIVER"].Present {
		if values["KAFKA_BROKERS"].Raw != "" {
			return opt, errors.New("KAFKA_BROKERS requires explicit QUEUE_DRIVER=kafka")
		}
		driver := "postgres"
		if values["NATS_URL"].Raw != "" {
			driver = "nats"
		}
		values["QUEUE_DRIVER"] = layers.Value{Raw: driver, Source: layers.Default, Present: true}
	}
	cfg, err := resolveConfig(func(key string) string { return values[key].Raw })
	if err != nil {
		return opt, err
	}
	if opt.BackfillGitHTML && !cfg.importsEnabled() {
		return opt, errors.New("--backfill-git-html requires ENABLE_GIT and GIT_CONNECTIONS")
	}
	opt.Config, opt.DatabaseURL = cfg, values["DATABASE_URL"].Raw
	return opt, nil
}

func readConfigMapping(path string) (*yaml.Node, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()
	const maxConfig = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxConfig+1))
	if err != nil || len(raw) > maxConfig {
		return nil, errors.New("cannot read config or file exceeds 1 MiB")
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, errors.New("config must be one YAML mapping")
	}
	root := doc.Content[0]
	return root, checkConfigNode(root)
}

func readSettings(path string, values map[string]string) error {
	root, err := readConfigMapping(path)
	if err != nil {
		return err
	}
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		key := strings.ToUpper(k.Value)
		if _, ok := settings[key]; !ok || k.Tag != "!!str" || k.Value != strings.ToLower(key) {
			return fmt.Errorf("config line %d: unknown setting %q", k.Line, k.Value)
		}
		if _, ok := values[key]; ok {
			return fmt.Errorf("config line %d: duplicate %s", k.Line, key)
		}
		switch {
		case key == "KAFKA_BROKERS":
			if v.Kind != yaml.SequenceNode {
				return fmt.Errorf("config line %d: KAFKA_BROKERS must be a list", v.Line)
			}
			var brokers []string
			for _, entry := range v.Content {
				if entry.Tag != "!!str" || entry.Value == "" || strings.Contains(entry.Value, ",") {
					return fmt.Errorf("config line %d: expected one Kafka host:port", entry.Line)
				}
				brokers = append(brokers, entry.Value)
			}
			values[key] = strings.Join(brokers, ",")
		case key == "GIT_CONNECTIONS" && v.Kind == yaml.SequenceNode:
			// Use the same strict JSON decoder as CLI/env, including nested keys.
			var entries []map[string]any
			if v.Decode(&entries) != nil {
				return fmt.Errorf("config line %d: invalid GIT_CONNECTIONS", v.Line)
			}
			data, err := json.Marshal(entries)
			if err != nil {
				return fmt.Errorf("config line %d: invalid GIT_CONNECTIONS", v.Line)
			}
			values[key] = string(data)
		case booleanSetting(key):
			if v.Tag != "!!bool" || (v.Value != "true" && v.Value != "false") {
				return fmt.Errorf("config line %d: %s must be true or false", v.Line, key)
			}
			values[key] = v.Value
		case v.Kind == yaml.ScalarNode && (v.Tag == "!!str" || (v.Tag == "!!int" && strings.HasSuffix(key, "_QUOTA_BYTES"))):
			values[key] = v.Value
		default:
			return fmt.Errorf("config line %d: invalid type for %s", v.Line, key)
		}
	}
	return nil
}

// Keep the file a literal list of settings, including nested Git entries.
// In particular, YAML merges can otherwise bypass duplicate-key checks.
func checkConfigNode(n *yaml.Node) error {
	if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Tag == "!!merge" || n.Style&yaml.TaggedStyle != 0 {
		return fmt.Errorf("config line %d: use literal YAML without anchors, merges or explicit tags", n.Line)
	}
	for _, child := range n.Content {
		if err := checkConfigNode(child); err != nil {
			return err
		}
	}
	return nil
}
