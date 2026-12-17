package app

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/karma-git/engineering-community/internal/document"
	"github.com/karma-git/engineering-community/internal/store/db"
)

func ok(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	return reply(w, object{"ok": true})
}

func validDisplayName(name string) bool {
	if utf8.RuneCountInString(name) > 40 || strings.ContainsAny(name, "@＠") {
		return false
	}
	visible := false
	for _, r := range name {
		if !unicode.IsPrint(r) {
			return false
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			visible = true
		}
	}
	return visible
}

func (s *server) editProfile(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in struct{ Name, Bio *string }
	if decode(r, &in) != nil || (in.Name == nil && in.Bio == nil) {
		return bad
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if !validDisplayName(*in.Name) {
			return problem{400, "Use up to 40 characters with a letter or number and no @ sign."}
		}
	}
	if in.Bio != nil {
		*in.Bio = strings.TrimSpace(*in.Bio)
		if utf8.RuneCountInString(*in.Bio) > 180 {
			return bad
		}
	}
	_, err := s.pool.Exec(r.Context(), `UPDATE users SET name=COALESCE($2,name), bio=COALESCE($3,bio) WHERE id=$1`, u.ID, in.Name, in.Bio)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_display_name_key" {
		return problem{http.StatusConflict, "That display name is taken. Choose a different one."}
	}
	return ok(w, err)
}

func (s *server) topics(w http.ResponseWriter, r *http.Request, u db.User) error {
	data, err := s.list(r, `SELECT tag,count(*) articles, EXISTS(SELECT FROM tag_follows f WHERE f.follower=$1 AND f.tag=t.tag) following
 FROM articles a CROSS JOIN unnest(a.tags) AS t(tag) WHERE status='published' GROUP BY t.tag ORDER BY articles DESC,tag`, u.ID)
	if err != nil {
		return err
	}
	return reply(w, data)
}

const authors = `SELECT u.id,u.name,u.bio,(SELECT path FROM avatars WHERE user_id=u.id) avatar, count(a.id) articles,
 (SELECT count(*) FROM author_follows WHERE author=u.id) followers,
 EXISTS(SELECT FROM author_follows WHERE follower=$1 AND author=u.id) following,
 CASE WHEN $2::boolean THEN COALESCE(sum((SELECT sum(delta) FROM reputation_events WHERE article_id=a.id)),0) END karma
 FROM users u LEFT JOIN articles a ON a.author_id=u.id AND a.status='published' `

func (s *server) people(w http.ResponseWriter, r *http.Request, u db.User) error {
	q := r.URL.Query()
	data, err := s.list(r, authors+`WHERE ($3::text='' OR u.name ILIKE '%'||$3||'%' OR u.bio ILIKE '%'||$3||'%' OR EXISTS
 (SELECT 1 FROM articles p,unnest(p.tags) t WHERE p.author_id=u.id AND p.status='published' AND t ILIKE '%'||$3||'%'))
 AND ($4::text='' OR EXISTS(SELECT FROM articles p WHERE p.author_id=u.id AND p.status='published' AND p.tags @> ARRAY[$4]))
 GROUP BY u.id ORDER BY karma DESC,articles DESC,u.id LIMIT 100 OFFSET $5`, u.ID, s.Ranking, q.Get("q"), q.Get("tag"), max(0, number(q.Get("offset"))))
	if err != nil {
		return err
	}
	return reply(w, data)
}
func (s *server) profile(w http.ResponseWriter, r *http.Request, u db.User) error {
	person, err := s.list(r, authors+" WHERE u.id=$3 GROUP BY u.id", u.ID, s.Ranking, id(r))
	if err != nil {
		return err
	}
	if len(person) == 0 {
		return missing
	}
	skills, err := s.list(r, `SELECT t.tag,count(*) articles,
 (SELECT count(*) FROM endorsements e WHERE e.recipient=$2 AND e.tag=t.tag) endorsements,
 EXISTS(SELECT FROM endorsements e WHERE e.endorser=$1 AND e.recipient=$2 AND e.tag=t.tag) endorsed
 FROM articles a CROSS JOIN unnest(a.tags) t(tag) WHERE a.status='published' AND a.author_id=$2
 GROUP BY t.tag ORDER BY articles DESC,endorsements DESC,t.tag`, u.ID, id(r))
	if err != nil {
		return err
	}
	return reply(w, object{"person": person[0], "skills": skills})
}

type switchInput struct {
	Author int64
	Tag    string
	Active bool
}

func (s *server) follow(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in switchInput
	if decode(r, &in) != nil || in.Author == u.ID {
		return bad
	}
	var target any
	var stmt string
	if in.Author > 0 && in.Tag == "" {
		target = in.Author
		stmt = "DELETE FROM author_follows WHERE follower=$1 AND author=$2"
		if in.Active {
			stmt = "INSERT INTO author_follows SELECT $1,id FROM users WHERE id=$2 ON CONFLICT DO NOTHING"
		}
	} else if in.Author == 0 && document.Tag.MatchString(in.Tag) {
		target = in.Tag
		stmt = "DELETE FROM tag_follows WHERE follower=$1 AND tag=$2"
		if in.Active {
			stmt = "INSERT INTO tag_follows VALUES($1,$2) ON CONFLICT DO NOTHING"
		}
	} else {
		return bad
	}
	_, err := s.pool.Exec(r.Context(), stmt, u.ID, target)
	return ok(w, err)
}
func (s *server) endorse(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in switchInput
	if decode(r, &in) != nil || in.Author == u.ID || !document.Tag.MatchString(in.Tag) {
		return bad
	}
	stmt := "DELETE FROM endorsements WHERE endorser=$1 AND recipient=$2 AND tag=$3"
	if in.Active {
		stmt = `INSERT INTO endorsements SELECT $1,$2::bigint,$3::text WHERE EXISTS(
 SELECT FROM articles WHERE status='published' AND author_id=$2 AND tags @> ARRAY[$3]) ON CONFLICT DO NOTHING`
	}
	_, err := s.pool.Exec(r.Context(), stmt, u.ID, in.Author, in.Tag)
	return ok(w, err)
}
func (s *server) react(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in struct{ Active bool }
	if decode(r, &in) != nil {
		return bad
	}
	ctx := r.Context()
	vote := strings.HasSuffix(r.URL.Path, "/vote")
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var author int64
		if e := tx.QueryRow(ctx, "SELECT author_id FROM articles WHERE status='published' AND id=$1 FOR SHARE", id(r)).Scan(&author); e != nil {
			return e
		}
		table := "bookmarks"
		if vote {
			if author == u.ID {
				return forbidden
			}
			table = "votes"
		}
		stmt := "DELETE FROM " + table + " WHERE article_id=$1 AND user_id=$2"
		delta := -1
		if in.Active {
			stmt = "INSERT INTO " + table + " VALUES($1,$2) ON CONFLICT DO NOTHING"
			delta = 1
		}
		result, e := tx.Exec(ctx, stmt, id(r), u.ID)
		if e != nil {
			return e
		}
		if vote && result.RowsAffected() == 1 {
			_, e = tx.Exec(ctx, "INSERT INTO reputation_events(voter,article_id,delta) VALUES($1,$2,$3)", u.ID, id(r), delta)
		}
		return e
	})
	return ok(w, err)
}
func (s *server) comment(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in struct{ Body string }
	if decode(r, &in) != nil || strings.TrimSpace(in.Body) == "" || utf8.RuneCountInString(in.Body) > 4000 {
		return bad
	}
	result, err := s.pool.Exec(r.Context(), `INSERT INTO comments(article_id,author_id,body) SELECT id,$2,$3 FROM articles WHERE id=$1 AND status='published'`, id(r), u.ID, strings.TrimSpace(in.Body))
	if err == nil && result.RowsAffected() == 0 {
		return missing
	}
	return ok(w, err)
}

func (s *server) moderate(w http.ResponseWriter, r *http.Request, u db.User, action, sql string, args ...any) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		result, e := tx.Exec(ctx, sql, args...)
		if e != nil {
			return e
		}
		if result.RowsAffected() == 0 {
			return missing
		}
		return s.q.WithTx(tx).Audit(ctx, db.AuditParams{Actor: u.ID, Action: action, Target: id(r)})
	})
	return ok(w, err)
}
func (s *server) removeComment(w http.ResponseWriter, r *http.Request, u db.User) error {
	return s.moderate(w, r, u, "hide_comment", `UPDATE comments SET hidden=true WHERE id=$1 AND NOT hidden AND (author_id=$2 OR $3)`, id(r), u.ID, u.Role == "admin")
}
func (s *server) archive(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	return s.moderate(w, r, u, "archive_article", `UPDATE articles SET status='archived',updated_at=now() WHERE id=$1 AND status='published'`, id(r))
}
func (s *server) audit(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	data, err := s.list(r, `SELECT m.*,u.name FROM moderation_actions m JOIN users u ON u.id=m.actor ORDER BY m.id DESC LIMIT 100`)
	if err != nil {
		return err
	}
	return reply(w, data)
}
