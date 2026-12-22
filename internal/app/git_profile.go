package app

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/karma-git/stackbyline/internal/gitpublish"
	"github.com/karma-git/stackbyline/internal/store/db"
	"golang.org/x/oauth2"
)

const gitProfilePrefix = "git."

func canMirror(u db.User) bool { return u.ID != 0 && (u.Role == "author" || u.Role == "admin") }

func (c Config) mirrorIssuer(issuer string) bool {
	if issuer != "" && c.mirrorsEnabled() {
		for _, dest := range c.git.mirrors {
			if dest.IdentityIssuer == issuer {
				return true
			}
		}
	}
	return false
}

type gitClaims struct {
	Login    string `json:"preferred_username"`
	Email    string `json:"email"`
	Verified bool   `json:"email_verified"`
	// An IdP can attest to an additional private commit alias. Never accept
	// an arbitrary address from the user or infer one from a username.
	Alias         string `json:"commit_email"`
	AliasVerified bool   `json:"commit_email_verified"`
}

// This callback cannot create an account, change the current session, grant
// a role or consent to publish an address. The subject must already be linked.
func (s *loginProvider) collectGitProfile(w http.ResponseWriter, r *http.Request, u db.User, t identity, tok *oauth2.Token) error {
	if !canMirror(u) || t.Issuer != s.issuer || !s.mirrorIssuer(t.Issuer) || t.idToken == nil {
		return forbidden
	}
	ctx := r.Context()
	var claims gitClaims
	if t.idToken.Claims(&claims) != nil {
		return forbidden
	}
	if claims.Email == "" || claims.Login == "" {
		// GitLab can provide the profile via UserInfo instead of the ID token.
		client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		info, err := s.provider.UserInfo(oidc.ClientContext(ctx, client), oauth2.StaticTokenSource(tok))
		if err == nil {
			var extra gitClaims
			if info.Subject != t.Subject || info.Claims(&extra) != nil {
				return forbidden
			}
			if claims.Login == "" {
				claims.Login = extra.Login
			}
			if claims.Email == "" {
				claims.Email, claims.Verified = extra.Email, extra.Verified
			}
			if claims.Alias == "" {
				claims.Alias, claims.AliasVerified = extra.Alias, extra.AliasVerified
			}
		}
	}
	emails := []string{}
	if claims.Verified && gitpublish.ValidEmail(claims.Email) {
		emails = append(emails, claims.Email)
	}
	if claims.AliasVerified && gitpublish.ValidEmail(claims.Alias) && !slices.Contains(emails, claims.Alias) {
		emails = append(emails, claims.Alias)
	}
	if !gitpublish.ValidLogin(claims.Login) {
		claims.Login = ""
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO git_profiles(user_id,issuer,preferred_login,verified_emails)
 SELECT user_id,issuer,$4,$5 FROM identities WHERE issuer=$1 AND subject=$2 AND user_id=$3
 ON CONFLICT(user_id,issuer) DO UPDATE SET preferred_login=excluded.preferred_login,
 verified_emails=excluded.verified_emails,
 email=CASE WHEN git_profiles.email=ANY(excluded.verified_emails) THEN git_profiles.email ELSE '' END`,
		t.Issuer, t.Subject, u.ID, claims.Login, emails)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return forbidden
	}
	http.Redirect(w, r, "/git-imports?view=mirrors", http.StatusSeeOther)
	return nil
}

func (s *server) gitProfiles(w http.ResponseWriter, r *http.Request, u db.User) error {
	if !canMirror(u) {
		return forbidden
	}
	var issuers []string
	for _, dest := range s.git.mirrors {
		issuers = append(issuers, dest.IdentityIssuer)
	}
	profiles, err := s.list(r, `SELECT DISTINCT i.issuer,
 CASE WHEN i.issuer=$3 THEN '/auth/login?intent=git' WHEN i.issuer=$4 THEN '/auth/okta/login?intent=git' ELSE '' END AS connect,
 coalesce(p.login,'') login,coalesce(p.preferred_login,'') preferred_login,
 coalesce(p.verified_emails,'{}') verified_emails,coalesce(p.email,'') email
 FROM identities i LEFT JOIN git_profiles p USING(user_id,issuer)
 WHERE i.user_id=$1 AND i.issuer=ANY($2) ORDER BY i.issuer`, u.ID, issuers, s.Issuer, s.OktaIssuer)
	if err != nil {
		return err
	}
	return reply(w, profiles)
}

func (s *server) saveGitProfile(w http.ResponseWriter, r *http.Request, u db.User) error {
	if !canMirror(u) {
		return forbidden
	}
	var in struct {
		Issuer, Login string
		Email         *string
	}
	if decode(r, &in) != nil || in.Email == nil || !s.mirrorIssuer(in.Issuer) {
		return bad
	}
	if *in.Email == "" {
		in.Login = ""
	} else if !gitpublish.ValidName(u.Name) || !gitpublish.ValidEmail(*in.Email) || !gitpublish.ValidLogin(in.Login) {
		return problem{422, "Check your display name, Git login and verified address."}
	}
	tag, err := s.pool.Exec(r.Context(), `UPDATE git_profiles p SET email=$3,
 login=CASE WHEN $3='' THEN p.login ELSE $4 END
 WHERE user_id=$1 AND issuer=$2 AND ($3='' OR $3=ANY(verified_emails))
 AND EXISTS(SELECT FROM identities i WHERE i.user_id=$1 AND i.issuer=$2)`, u.ID, in.Issuer, *in.Email, in.Login)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return problem{409, "That Git login is already reserved."}
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return problem{422, "Reconnect to verify your Git email."}
	}
	return ok(w, nil)
}
