package app

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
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
	cols := "tag,count(*) articles"
	if s.Social {
		cols += ", EXISTS(SELECT FROM tag_follows f WHERE f.follower=@me AND f.tag=t.tag) following"
	}
	data, err := s.list(r, `SELECT `+cols+`
 FROM `+s.articleSource()+` a CROSS JOIN unnest(a.tags) AS t(tag) WHERE status='published' GROUP BY t.tag ORDER BY articles DESC,tag`, pgx.NamedArgs{"me": u.ID})
	if err != nil {
		return err
	}
	return reply(w, data)
}

func (c Config) authors() string {
	cols := `SELECT u.id,u.name,u.bio,(SELECT path FROM avatars WHERE user_id=u.id) avatar, count(a.id) articles`
	if c.Social {
		cols += `,(SELECT count(*) FROM author_follows WHERE author=u.id) followers,
 EXISTS(SELECT FROM author_follows WHERE follower=@me AND author=u.id) following`
	}
	return cols + `,CASE WHEN @ranking::boolean THEN COALESCE(sum((SELECT sum(delta) FROM reputation_events WHERE article_id=a.id)),0) END karma
 FROM users u LEFT JOIN ` + c.articleSource() + ` a ON a.author_id=u.id AND a.status='published' `
}

func (s *server) people(w http.ResponseWriter, r *http.Request, u db.User) error {
	q := r.URL.Query()
	data, err := s.list(r, s.authors()+`WHERE (@q::text='' OR u.name ILIKE '%'||@q||'%' OR u.bio ILIKE '%'||@q||'%' OR EXISTS
 (SELECT 1 FROM `+s.articleSource()+` p,unnest(p.tags) t WHERE p.author_id=u.id AND p.status='published' AND t ILIKE '%'||@q||'%'))
 AND (@tag::text='' OR EXISTS(SELECT FROM `+s.articleSource()+` p WHERE p.author_id=u.id AND p.status='published' AND p.tags @> ARRAY[@tag]))
 GROUP BY u.id ORDER BY karma DESC,articles DESC,u.id LIMIT 100 OFFSET @offset`, pgx.NamedArgs{
		"me": u.ID, "ranking": s.Ranking, "q": q.Get("q"), "tag": q.Get("tag"), "offset": max(0, number(q.Get("offset"))),
	})
	if err != nil {
		return err
	}
	return reply(w, data)
}
func (s *server) profile(w http.ResponseWriter, r *http.Request, u db.User) error {
	args := pgx.NamedArgs{"me": u.ID, "ranking": s.Ranking, "user": id(r)}
	person, err := s.list(r, s.authors()+" WHERE u.id=@user GROUP BY u.id", args)
	if err != nil {
		return err
	}
	if len(person) == 0 {
		return missing
	}
	cols, order := "t.tag,count(*) articles", "articles DESC,t.tag"
	if s.Endorsements {
		cols += `,(SELECT count(*) FROM endorsements e WHERE e.recipient=@user AND e.tag=t.tag) endorsements,
 EXISTS(SELECT FROM endorsements e WHERE e.endorser=@me AND e.recipient=@user AND e.tag=t.tag) endorsed`
		order = "articles DESC,endorsements DESC,t.tag"
	}
	skills, err := s.list(r, `SELECT `+cols+`
 FROM `+s.articleSource()+` a CROSS JOIN unnest(a.tags) t(tag) WHERE a.status='published' AND a.author_id=@user
 GROUP BY t.tag ORDER BY `+order, args)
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
 SELECT FROM ` + s.articleSource() + ` a WHERE status='published' AND author_id=$2 AND tags @> ARRAY[$3]) ON CONFLICT DO NOTHING`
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
		if e := tx.QueryRow(ctx, "SELECT author_id FROM "+s.articleSource()+" a WHERE status='published' AND id=$1 FOR SHARE", id(r)).Scan(&author); e != nil {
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
	result, err := s.pool.Exec(r.Context(), `INSERT INTO comments(article_id,author_id,body) SELECT id,$2,$3 FROM `+s.articleSource()+` a WHERE id=$1 AND status='published'`, id(r), u.ID, strings.TrimSpace(in.Body))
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
	return s.moderate(w, r, u, "hide_comment", `UPDATE comments SET hidden=true
 WHERE id=$1 AND NOT hidden AND (author_id=$2 OR $3)
 AND EXISTS (SELECT FROM `+s.articleSource()+` a WHERE a.id=comments.article_id)`, id(r), u.ID, u.Role == "admin")
}
func (s *server) archive(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	ctx := r.Context()
	return ok(w, pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var local bool
		err := tx.QueryRow(ctx, `UPDATE articles SET status='archived',updated_at=now()
 WHERE id=$1 AND status='published' AND ($2 OR git_source IS NULL) RETURNING git_source IS NULL`, id(r), s.importsEnabled()).Scan(&local)
		if err != nil {
			return err
		}
		if local {
			if err = withdrawMirrors(ctx, tx, id(r), u.ID, "Archive"); err != nil {
				return err
			}
		}
		return s.q.WithTx(tx).Audit(ctx, db.AuditParams{Actor: u.ID, Action: "archive_article", Target: id(r)})
	}))
}
func (s *server) audit(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	data, err := s.list(r, `SELECT m.*,u.name FROM moderation_actions m JOIN users u ON u.id=m.actor WHERE ($1 OR m.action <> 'hide_comment') ORDER BY m.id DESC LIMIT 100`, s.Comments)
	if err != nil {
		return err
	}
	return reply(w, data)
}
