package app

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/karma-git/stackbyline/internal/delivery"
	"github.com/karma-git/stackbyline/internal/speech"
	"github.com/karma-git/stackbyline/internal/translation"
)

// Config is resolved once at startup. Disabled providers are never constructed.
type Config struct {
	Gravatar, Social, Endorsements, Comments, Reader                                bool
	PublicAudience                                                                  bool
	git                                                                             *gitPublishing
	store                                                                           objectStore
	MediaQuota, AuthorQuota                                                         int64
	AssetOrigin                                                                     string
	BehindTunnel                                                                    bool
	GoogleClientID, GoogleSecret, GitHubClientID, GitHubSecret, DexMigrationIssuer  string
	OktaIssuer, OktaClientID, OktaSecret, OktaGroup, OktaAdminSubject               string
	TelegramClientID, TelegramSecret                                                string
	Speech                                                                          speech.SpeechSynthesizer
	Voices                                                                          map[string]string
	Translator                                                                      translation.Translator
	ManualTranslation                                                               bool
	QueueDriver, NATS, Process                                                      string
	Kafka                                                                           delivery.KafkaConfig
	Brand                                                                           BrandConfig
	PrivacyFile                                                                     string
	Addr, Origin, Media, Issuer, ClientID, Secret, Group, AdminSubject, DefaultRole string
	Demo, Ranking, Public, MCP                                                      bool
}

// A public installation can suspend guest access without changing its
// permanently pinned audience or the rules for new accounts.
func (c Config) publicInstance() bool { return c.Public || c.PublicAudience }

func resolveConfig(get func(string) string) (Config, error) {
	c := Config{
		Gravatar: get("ENABLE_GRAVATAR") == "true", Social: get("ENABLE_SOCIAL") == "true",
		Endorsements: get("ENABLE_ENDORSEMENTS") == "true", Comments: get("ENABLE_COMMENTS") == "true",
		Reader: get("ENABLE_READER") == "true", PublicAudience: get("INSTANCE_AUDIENCE") == "public",
		Brand: BrandConfig{Name: get("BRAND_NAME"), Logo: get("BRAND_LOGO"), Favicon: get("BRAND_FAVICON"), Accent: get("BRAND_ACCENT"), Theme: get("BRAND_THEME")},
		MCP:   get("ENABLE_MCP") == "true", Addr: get("LISTEN"), Origin: strings.TrimSuffix(get("BASE_URL"), "/"),
		PrivacyFile: get("PRIVACY_POLICY_FILE"),
		Media:       get("MEDIA_DIR"), Public: get("PUBLIC_READ") == "true", Demo: get("DEMO") == "true",
		Ranking: get("ENABLE_RANKING") == "true", DefaultRole: get("DEFAULT_ROLE"),
	}
	switch get("INSTANCE_AUDIENCE") {
	case "":
	case "corporate":
		if c.Public || c.Demo {
			return c, errors.New("corporate INSTANCE_AUDIENCE requires PUBLIC_READ=false and DEMO=false")
		}
	case "public":
		if c.Demo {
			return c, errors.New("public INSTANCE_AUDIENCE requires DEMO=false")
		}
	default:
		return c, errors.New("INSTANCE_AUDIENCE must be corporate or public")
	}
	var storageErr error
	c.store, storageErr = loadR2(get)
	if storageErr != nil {
		return c, storageErr
	}
	for name, ptr := range map[string]*int64{"MEDIA_QUOTA_BYTES": &c.MediaQuota, "AUTHOR_QUOTA_BYTES": &c.AuthorQuota} {
		if value := get(name); value != "" {
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 1 {
				return c, errors.New("invalid " + name)
			}
			*ptr = n
		}
	}
	c.BehindTunnel = get("BEHIND_CLOUDFLARE_TUNNEL") == "true"
	if origin := get("ASSET_ORIGIN"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host || strings.ContainsAny(u.Host, ";'\" ") {
			return c, errors.New("invalid ASSET_ORIGIN")
		}
		c.AssetOrigin = origin
	}
	if err := c.loadProviders(get); err != nil {
		return c, err
	}
	c.Process = get("RELAY_PROCESS")
	if c.Process != "" && c.Process != "all" && c.Process != "worker" && c.Process != "web" {
		return c, errors.New("RELAY_PROCESS must be all, web or worker")
	}
	c.ManualTranslation = get("ENABLE_MANUAL_TRANSLATION") == "true"
	if get("ENABLE_TRANSLATION") == "true" {
		tr, e := translation.New(get("TRANSLATION_URL"), get("TRANSLATION_MODEL"), get("TRANSLATION_API_KEY"))
		if e != nil {
			return c, e
		}
		c.Translator = tr
	}
	if get("ENABLE_SPEECH") == "true" {
		if get("SPEECH_PROVIDER") != "elevenlabs" {
			return c, errors.New("set SPEECH_PROVIDER to elevenlabs")
		}
		c.Voices = map[string]string{"ru": get("SPEECH_VOICE_RU"), "en": get("SPEECH_VOICE_EN")}
		if !speech.ValidVoice(c.Voices["ru"]) || !speech.ValidVoice(c.Voices["en"]) {
			return c, errors.New("set valid SPEECH_VOICE_RU and SPEECH_VOICE_EN")
		}
		provider, e := speech.NewElevenLabs(get("ELEVENLABS_API_KEY"))
		if e != nil {
			return c, e
		}
		c.Speech = provider
	}
	if get("ENABLE_GIT") == "true" {
		if err := c.loadGit(get("GIT_CONNECTIONS")); err != nil {
			return c, err
		}
	}
	if !c.JobsEnabled() && c.Process == "worker" {
		return c, errors.New("no providers configured for worker")
	}
	if err := c.loadQueue(get); err != nil {
		return c, err
	}
	if c.Addr == "" {
		c.Addr = ":3000"
	}
	if _, port, err := net.SplitHostPort(c.Addr); err != nil || port == "" {
		return c, errors.New("LISTEN must be a host:port or :port")
	} else if _, err := net.LookupPort("tcp", port); err != nil {
		return c, errors.New("invalid LISTEN port")
	}
	if c.Media == "" {
		c.Media = "data"
	}
	if c.DefaultRole == "" {
		c.DefaultRole = "author"
		if c.publicInstance() {
			c.DefaultRole = "member"
		}
	}
	if c.DefaultRole != "member" && c.DefaultRole != "author" {
		return c, errors.New("DEFAULT_ROLE must be author or member")
	}
	u, err := url.Parse(c.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return c, errors.New("BASE_URL must be an origin")
	}
	if c.Demo {
		if c.Public || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") || u.Scheme != "http" {
			return c, errors.New("demo requires a dedicated local HTTP origin and no OIDC")
		}
	} else if u.Scheme != "https" {
		return c, errors.New("set HTTPS BASE_URL")
	}
	if err := c.validateProviders(); err != nil {
		return c, err
	}
	if err := c.Brand.prepareTheme(); err != nil {
		return c, err
	}
	return c, nil
}

func (c Config) JobsEnabled() bool {
	return c.Translator != nil || c.Speech != nil || c.mirrorsEnabled()
}

func (c Config) translationsEnabled() bool {
	return c.ManualTranslation || c.Translator != nil
}

func (c *Config) loadQueue(get func(string) string) error {
	c.QueueDriver = get("QUEUE_DRIVER")
	switch c.QueueDriver {
	case "postgres":
	case "nats":
		if err := delivery.ValidateNATS(get("NATS_URL")); err != nil {
			return err
		}
		if c.JobsEnabled() {
			c.NATS = get("NATS_URL")
		}
	case "kafka":
		cfg := delivery.KafkaConfig{
			Brokers: strings.Split(get("KAFKA_BROKERS"), ","), Topic: get("KAFKA_TOPIC"),
			ConsumerGroup: get("KAFKA_CONSUMER_GROUP"), TLSCAFile: get("KAFKA_TLS_CA_FILE"),
			SASLMechanism: get("KAFKA_SASL_MECHANISM"), SASLUsername: get("KAFKA_SASL_USERNAME"),
			SASLPasswordFile: get("KAFKA_SASL_PASSWORD_FILE"),
		}
		if err := cfg.Validate(); err != nil {
			return err
		}
		if c.JobsEnabled() {
			c.Kafka = cfg
		}
	default:
		return errors.New("QUEUE_DRIVER must be postgres, nats or kafka")
	}
	return nil
}

// features is an allowlist for the session bootstrap. Never serialize Config.
func (c Config) features() map[string]bool {
	return map[string]bool{
		"gravatar": c.Gravatar, "social": c.Social, "comments": c.Comments,
		"endorsements": c.Endorsements, "reader": c.Reader, "git": c.importsEnabled(), "git_mirror": c.mirrorsEnabled(),
		"demo": c.Demo, "public_read": c.Public, "cloudflare_tunnel": c.BehindTunnel,
		"ranking": c.Ranking, "mcp": c.MCP, "speech": c.Speech != nil, "translation": c.translationsEnabled(),
		"translation_generation": c.Translator != nil,
		"manual_translation":     c.translationsEnabled(),
		"oidc":                   c.Issuer != "" && c.Issuer != telegramIssuer, "okta": c.OktaIssuer != "",
		"github": c.GitHubClientID != "", "google": c.GoogleClientID != "",
		"telegram": c.TelegramClientID != "" || c.Issuer == telegramIssuer,
	}
}

func (c Config) articleViews() []string {
	views := []string{"latest", "saved", "drafts"}
	if c.Social {
		views = append(views, "popular", "following")
	}
	return views
}
