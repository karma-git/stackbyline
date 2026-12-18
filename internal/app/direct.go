package app

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

const (
	googleIssuer = "https://accounts.google.com"
	githubIssuer = "https://github.com"
)

func (s *server) registerDirect(ctx context.Context, mux *http.ServeMux) {
	if s.GoogleClientID != "" {
		keys := oidc.NewRemoteKeySet(ctx, "https://www.googleapis.com/oauth2/v3/certs")
		p := loginProvider{server: s, connector: "google",
			oauth: oauth2.Config{
				Endpoint: oauth2.Endpoint{AuthURL: googleIssuer + "/o/oauth2/v2/auth", TokenURL: endpoints.Google.TokenURL, AuthStyle: oauth2.AuthStyleInParams},
				ClientID: s.GoogleClientID, ClientSecret: s.GoogleSecret, Scopes: []string{oidc.ScopeOpenID},
			},
			verifier: oidc.NewVerifier(googleIssuer, keys, &oidc.Config{ClientID: s.GoogleClientID}),
		}
		p.register(mux, "/auth/google", "Continue with Google")
	}
	if s.GitHubClientID != "" {
		endpoint := endpoints.GitHub
		endpoint.AuthStyle = oauth2.AuthStyleInParams
		p := loginProvider{server: s, connector: "github",
			oauth: oauth2.Config{Endpoint: endpoint, ClientID: s.GitHubClientID, ClientSecret: s.GitHubSecret},
		}
		p.register(mux, "/auth/github", "Continue with GitHub")
	}
}

// GitHub OAuth Apps do not issue OIDC ID tokens. Fetch the authenticated
// user's immutable numeric ID on every login without requesting extra scopes.
func githubIdentity(ctx context.Context, tok *oauth2.Token) (identity, error) {
	client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(tok))
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		return identity{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return identity{}, err
	}
	defer resp.Body.Close()
	var user struct {
		ID int64 `json:"id"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&user) != nil || user.ID <= 0 {
		return identity{}, forbidden
	}
	return identity{Issuer: githubIssuer, Subject: strconv.FormatInt(user.ID, 10)}, nil
}

// Dex v2.46.1 server/tokens.GenSubject encodes IDTokenSubject as two
// length-delimited protobuf fields followed by unpadded URL-safe base64.
func dexSubject(subject, connector string) string {
	b := binary.AppendUvarint([]byte{0x0a}, uint64(len(subject)))
	b = append(b, subject...)
	b = binary.AppendUvarint(append(b, 0x12), uint64(len(connector)))
	return base64.RawURLEncoding.EncodeToString(append(b, connector...))
}
