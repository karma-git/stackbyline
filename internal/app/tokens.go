package app

import (
	"github.com/karma-git/engineering-community/internal/store/db"
	"net/http"
	"strings"
)

func (s *server) tokenUser(r *http.Request) (db.User, error) {
	var u db.User
	var scope string
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(value) != 64 {
		return u, forbidden
	}
	err := s.pool.QueryRow(r.Context(), `SELECT u.id,u.name,u.bio,u.role,t.scope FROM api_tokens t JOIN users u ON u.id=t.user_id
 WHERE t.hash=$1 AND t.expires_at>now()`, digest(value)).Scan(&u.ID, &u.Name, &u.Bio, &u.Role, &scope)
	if err != nil {
		return u, forbidden
	}
	// Only these article endpoints support token access. Management always requires a session.
	switch r.Pattern {
	case "GET /api/articles/{slug}", "GET /api/articles/{slug}/export":
		return u, nil
	case "POST /api/articles", "PUT /api/articles/{slug}":
		if scope == "publish" {
			return u, nil
		}
	}
	return u, forbidden
}
func (s *server) tokens(w http.ResponseWriter, r *http.Request, u db.User) error {
	switch r.Method {
	case "DELETE":
		_, err := s.pool.Exec(r.Context(), "DELETE FROM api_tokens WHERE user_id=$1 AND id=$2", u.ID, id(r))
		return ok(w, err)
	case "POST":
		var in struct{ Scope string }
		if decode(r, &in) != nil || (in.Scope != "read" && in.Scope != "publish") {
			return bad
		}
		if in.Scope == "publish" && u.Role == "member" {
			return forbidden
		}
		secret := token()
		var key int64
		err := s.pool.QueryRow(r.Context(), "INSERT INTO api_tokens(hash,user_id,scope) VALUES ($1,$2,$3) RETURNING id", digest(secret), u.ID, in.Scope).Scan(&key)
		if err != nil {
			return err
		}
		return reply(w, object{"token": secret, "id": key})
	default:
		items, err := s.list(r, "SELECT id,scope,expires_at FROM api_tokens WHERE user_id=$1 AND expires_at>now() ORDER BY id DESC", u.ID)
		if err != nil {
			return err
		}
		return reply(w, items)
	}
}
