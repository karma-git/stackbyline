package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/engineering-community/internal/document"
	"github.com/karma-git/engineering-community/internal/store/db"
)

type submission struct {
	document.Document
	Status  string `json:"status"`
	Version int    `json:"version"`
}
type saved struct {
	ID      int64  `json:"id"`
	Slug    string `json:"slug"`
	Version int    `json:"version"`
}

var words = regexp.MustCompile("[^a-z0-9]+")
var embedded = regexp.MustCompile(`<img [^>]*src="/media/([a-f0-9]{64})"`)

func slugify(title string) string {
	prefix := strings.Trim(words.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(prefix) > 64 {
		prefix = prefix[:64]
	}
	if prefix == "" {
		prefix = "article"
	}
	return prefix + "-" + token()[:12]
}
func (s *server) save(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role == "member" {
		return forbidden
	}
	var in submission
	if err := decode(r, &in); err != nil {
		return err
	}
	v, err := s.persist(r.Context(), u.ID, r.PathValue("slug"), in)
	if err != nil {
		return err
	}
	return reply(w, v)
}
func (s *server) persist(ctx context.Context, uid int64, slug string, in submission) (saved, error) {
	var out saved
	if in.Status != "draft" && in.Status != "published" {
		return out, bad
	}
	if err := in.Normalize(in.Status == "published"); err != nil {
		return out, problem{422, err.Error()}
	}
	html, err := document.Render(in.Body)
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		args := []any{uid, in.Title, in.Description, in.Tags, in.Body, html, in.Status}
		if slug == "" {
			if in.Version != 0 {
				return conflict
			}
			out.Slug = slugify(in.Title)
			err = tx.QueryRow(ctx, `INSERT INTO articles(author_id,title,description,tags,body_md,body_html,status,published_at,slug)
    VALUES($1,$2,$3,$4,$5,$6,$7,CASE WHEN $7='published' THEN now() END,$8) RETURNING id,version`, append(args, out.Slug)...).Scan(&out.ID, &out.Version)
		} else {
			out.Slug = slug
			err = tx.QueryRow(ctx, `UPDATE articles SET title=$2,description=$3,tags=$4,body_md=$5,body_html=$6,status=$7,
    published_at=CASE WHEN $7='published' THEN COALESCE(published_at,now()) END,updated_at=now(),version=version+1
    WHERE author_id=$1 AND slug=$8 AND version=$9 AND status<>'archived' RETURNING id,version`, append(args, slug, in.Version)...).Scan(&out.ID, &out.Version)
			if err == pgx.ErrNoRows {
				return conflict
			}
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM article_assets WHERE article_id=$1", out.ID); err != nil {
			return err
		}
		for _, m := range embedded.FindAllStringSubmatch(html, -1) {
			var owner int64
			if err = tx.QueryRow(ctx, "SELECT owner_id FROM assets WHERE id=$1", m[1]).Scan(&owner); err != nil || owner != uid {
				return problem{422, "Upload images to your own account before embedding them"}
			}
			if _, err = tx.Exec(ctx, "INSERT INTO article_assets VALUES ($1,$2) ON CONFLICT DO NOTHING", out.ID, m[1]); err != nil {
				return err
			}
		}
		in.Version = out.Version
		_, err = tx.Exec(ctx, "INSERT INTO article_revisions(article_id,version,editor_id,document) VALUES($1,$2,$3,$4)", out.ID, out.Version, uid, in)
		return err
	})
	return out, err
}

func (s *server) preview(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in struct{ Body string }
	if err := decode(r, &in); err != nil || len(in.Body) > document.MaxBody {
		return bad
	}
	html, err := document.Render(in.Body)
	if err != nil {
		return err
	}
	return reply(w, object{"html": html})
}
func (s *server) importMD(w http.ResponseWriter, r *http.Request, u db.User) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, document.MaxBody+(17<<10)))
	if err != nil {
		return bad
	}
	d, err := document.Parse(string(b))
	if err != nil {
		return problem{422, err.Error()}
	}
	return reply(w, d)
}
func (s *server) export(w http.ResponseWriter, r *http.Request, u db.User) error {
	var d document.Document
	var version int
	slug := r.PathValue("slug")
	err := s.pool.QueryRow(r.Context(), `SELECT title,description,tags,body_md,version FROM articles
 WHERE slug=$1 AND (status='published' OR (author_id=$2 AND status='draft'))`, slug, u.ID).Scan(&d.Title, &d.Description, &d.Tags, &d.Body, &version)
	if err != nil {
		return err
	}
	b, err := d.Export()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("X-Article-Version", strconv.Itoa(version))
	w.Header().Set("Content-Disposition", "attachment; filename="+slug+".md")
	_, err = w.Write(b)
	return err
}

const columns = `a.id,a.slug,a.title,a.description,a.tags,a.version,a.status,a.published_at,a.updated_at,
 a.author_id,u.name author,u.bio,(SELECT path FROM avatars WHERE user_id=u.id) avatar, greatest(1,ceil(length(a.body_md)/1100.0)) minutes,
 (SELECT count(*) FROM votes WHERE article_id=a.id) votes,
 (SELECT count(*) FROM comments WHERE article_id=a.id AND NOT hidden) comments,
 EXISTS(SELECT FROM votes WHERE article_id=a.id AND user_id=$1) voted,
 EXISTS(SELECT FROM bookmarks WHERE article_id=a.id AND user_id=$1) bookmarked`

// Serialize SQL projections without materializing the Markdown of every feed item.
func (s *server) list(r *http.Request, query string, args ...any) ([]json.RawMessage, error) {
	rows, err := s.pool.Query(r.Context(), "SELECT row_to_json(item) FROM ("+query+") item", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
func (s *server) feed(w http.ResponseWriter, r *http.Request, u db.User) error {
	q := r.URL.Query()
	filter := "a.status='published'"
	order := "a.published_at DESC,a.id DESC"
	switch q.Get("view") {
	case "drafts":
		filter = "a.status='draft' AND a.author_id=$1"
		order = "a.updated_at DESC,a.id DESC"
	case "following":
		filter += ` AND (a.author_id IN (SELECT author FROM author_follows WHERE follower=$1)
 OR a.tags && ARRAY(SELECT tag FROM tag_follows WHERE follower=$1))`
	case "saved":
		filter += " AND a.id IN (SELECT article_id FROM bookmarks WHERE user_id=$1)"
	case "popular":
		order = "votes DESC,comments DESC," + order
	}
	args := []any{u.ID, q.Get("tag"), number(q.Get("author")), strings.TrimSpace(q.Get("q")), max(0, min(number(q.Get("offset")), 100000))}
	if len(q.Get("q")) > 256 {
		return bad
	}
	if q.Get("q") != "" {
		order = "ts_rank(a.search,websearch_to_tsquery('simple',$4)) DESC," + order
	}
	data, err := s.list(r, `SELECT `+columns+` FROM articles a JOIN users u ON a.author_id=u.id WHERE `+filter+`
 AND ($2::text='' OR a.tags @> ARRAY[$2]) AND ($3::bigint=0 OR a.author_id=$3)
 AND ($4::text='' OR a.search @@ websearch_to_tsquery('simple',$4))
 ORDER BY `+order+` LIMIT 20 OFFSET $5`, args...)
	if err != nil {
		return err
	}
	return reply(w, data)
}
func (s *server) article(w http.ResponseWriter, r *http.Request, u db.User) error {
	var data json.RawMessage
	err := s.pool.QueryRow(r.Context(), `SELECT row_to_json(item) FROM (SELECT `+columns+`,
 a.body_html html,a.body_md body, EXISTS(SELECT FROM author_follows WHERE follower=$1 AND author=a.author_id) following,
 COALESCE((SELECT json_agg(json_build_object('id',c.id,'author_id',c.author_id,'name',p.name,
 'avatar',(SELECT path FROM avatars WHERE user_id=p.id),
 'body',c.body,'at',c.created_at) ORDER BY c.id) FROM comments c JOIN users p ON c.author_id=p.id
 WHERE c.article_id=a.id AND NOT hidden),'[]') discussion
 FROM articles a JOIN users u ON a.author_id=u.id WHERE a.slug=$2
 AND (a.status='published' OR (a.author_id=$1 AND a.status='draft'))) item`, u.ID, r.PathValue("slug")).Scan(&data)
	if err != nil {
		return err
	}
	return reply(w, data)
}
