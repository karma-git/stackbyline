package gitpublish

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"net/url"
	"strings"
	"unicode"

	"github.com/go-git/go-git/v5/plumbing"
)

// DecodeConnections validates the complete set, including disabled reservations.
// An explicit import field on a mirror is an error even when it is empty.
func DecodeConnections(raw string) ([]Config, error) {
	var entries []json.RawMessage
	invalid := errors.New("invalid GIT_CONNECTIONS")
	if json.Unmarshal([]byte(raw), &entries) != nil {
		return nil, invalid
	}
	ids := map[string]bool{}
	var configs []Config
	for _, entry := range entries {
		var c Config
		dec := json.NewDecoder(bytes.NewReader(entry))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			if errors.Is(err, ErrGitLabURL) {
				return nil, err
			}
			return nil, invalid
		}
		if !validID.MatchString(c.ID) {
			return nil, invalid
		}
		if ids[c.ID] {
			return nil, errors.New("duplicate Git connection ID")
		}
		ids[c.ID] = true
		var fields map[string]json.RawMessage
		if json.Unmarshal(entry, &fields) != nil {
			return nil, invalid
		}
		for name, value := range fields {
			switch strings.ToLower(name) {
			case "mode":
				if string(value) == "null" || (c.Mode != "import" && c.Mode != "mirror") {
					return nil, errors.New("Git mode must be import or mirror")
				}
			case "author", "secret", "validation", "repository":
				if c.Mode == "mirror" {
					return nil, errors.New("GitLab mirrors do not accept import fields")
				}
			}
		}
		if c.Mode == "mirror" {
			if err := c.validateMirror(); err != nil {
				return nil, err
			}
		}
		for _, prev := range configs {
			if (prev.Mode == "mirror" || c.Mode == "mirror") && prev.Provider == c.Provider && prev.Project == c.Project && prev.Installation() == c.Installation() &&
				(strings.HasPrefix(c.Directory+"/", prev.Directory+"/") || strings.HasPrefix(prev.Directory+"/", c.Directory+"/")) {
				return nil, errors.New("GitLab mirror directories must not overlap any other connection in the project")
			}
		}
		configs = append(configs, c)
	}
	return configs, nil
}

// Compare equivalent port and IPv6 spellings without changing the source
// keys already stored for imported articles.
func gitAuthority(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		host = "[" + ip.String() + "]"
	}
	if port := strings.TrimLeft(u.Port(), "0"); port != "" && port != "443" {
		host += ":" + port
	}
	return host
}

func (c Config) Installation() string {
	if c.BaseURL == "" {
		return "https://gitlab.com"
	}
	u, err := url.Parse(c.BaseURL.endpoint())
	if err != nil {
		return string(c.BaseURL) // Rejected during validation.
	}
	u.Host = gitAuthority(u)
	return u.String()
}

func (c Config) validateMirror() error {
	if c.Provider != "gitlab" || c.Project <= 0 || !validID.MatchString(c.ID) || !validHTTPSURL(c.IdentityIssuer) ||
		(!c.Disabled && strings.TrimSpace(c.Token) == "") || strings.IndexFunc(c.Token, unicode.IsControl) != -1 ||
		c.Mode != "mirror" || c.Author != 0 || c.Validation != "" || c.Secret != "" || c.Repository != "" {
		return errors.New("mirror requires GitLab, a numeric project, an HTTPS identity_issuer and a project token")
	}
	if c.BaseURL != "" && !validHTTPSURL(string(c.BaseURL)) {
		return ErrGitLabURL
	}
	if c.Branch == "" || strings.HasPrefix(c.Branch, "-") || plumbing.NewBranchReferenceName(c.Branch).Validate() != nil ||
		!fs.ValidPath(c.Directory) || c.Directory == "." || len(c.Directory) > 1024 || strings.Contains(c.Directory, `\`) || strings.IndexFunc(c.Directory, unicode.IsControl) >= 0 {
		return errors.New("invalid GitLab mirror branch or directory")
	}
	for part := range strings.SplitSeq(c.Directory, "/") {
		if strings.EqualFold(part, ".git") || len(part) > 255 {
			return errors.New("invalid GitLab mirror directory")
		}
	}
	return nil
}
