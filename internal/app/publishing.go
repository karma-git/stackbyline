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
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

type submission struct {
	document.Document
	Status  string `json:"status"`
	Version int    `json:"version"`
}
type saved struct {
	TranslationURL string `json:"translation_url,omitempty"`
	ID             int64  `json:"id"`
	Slug           string `json:"slug"`
	Version        int    `json:"version"`
}

var words = regexp.MustCompile("[^a-z0-9]+")
var embedded = regexp.MustCompile(`(?:<img [^>]*src|<a [^>]*href)="/media/([a-f0-9]{64})"`)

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
	var in struct {
		submission
		RequireDraft bool `json:"require_draft"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	c, _ := r.Context().Value(tokenKey{}).(credential)
	v, err := s.writeArticle(r.Context(), u, r.PathValue("slug"), in.submission, c.scope == "draft" || in.RequireDraft, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	return reply(w, v)
}
func (s *server) persist(ctx context.Context, uid int64, slug string, in submission) (saved, error) {
	return s.storeArticle(ctx, uid, slug, in, false, "")
}

func (s *server) writeArticle(ctx context.Context, u db.User, slug string, in submission, draftOnly bool, key string) (saved, error) {
	if u.ID == 0 || u.Role == "member" || (draftOnly && in.Status != "draft") {
		return saved{}, forbidden
	}
	if key != "" && (slug != "" || in.Status != "draft" || len(key) > 128 || strings.TrimSpace(key) == "") {
		return saved{}, bad
	}
	return s.storeArticle(ctx, u.ID, slug, in, draftOnly, key)
}

func (s *server) storeArticle(ctx context.Context, uid int64, slug string, in submission, draftOnly bool, key string) (saved, error) {
	var out saved
	pending := in.Status == "revision" && slug != ""
	if in.Status != "draft" && in.Status != "published" && !pending {
		return out, bad
	}
	if err := in.Normalize(in.Status == "published"); err != nil {
		return out, problem{422, err.Error()}
	}
	html, err := document.Render(in.Body)
	if err != nil {
		return out, err
	}
	lang := translation.Language(in.Document)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var previous string
		owner := uid
		args := []any{uid, in.Title, in.Description, in.Tags, in.Body, html, in.Status, in.Related}
		if slug == "" {
			if in.Version != 0 {
				return conflict
			}
			if key != "" {
				// INSERT waits for a concurrent creator to commit or roll back.
				b, e := json.Marshal(in)
				if e != nil {
					return e
				}
				fingerprint := digest(string(b))
				tag, e := tx.Exec(ctx, "INSERT INTO draft_requests(author_id,key_hash,fingerprint) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", uid, digest(key), fingerprint)
				if e != nil {
					return e
				}
				if tag.RowsAffected() == 0 {
					var previous string
					e = tx.QueryRow(ctx, `SELECT a.id,a.slug,d.fingerprint FROM draft_requests d JOIN articles a ON a.id=d.article_id WHERE d.author_id=$1 AND d.key_hash=$2`, uid, digest(key)).Scan(&out.ID, &out.Slug, &previous)
					if e != nil {
						return e
					}
					if previous != fingerprint {
						return problem{409, "Idempotency key already used with different content"}
					}
					out.Version = 1
					return nil
				}
			}
			out.Slug = slugify(in.Title)
			err = tx.QueryRow(ctx, `INSERT INTO articles(author_id,title,description,tags,body_md,body_html,status,related,published_at,slug,language)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,CASE WHEN $7='published' THEN now() END,$9,$10) RETURNING id,version`, append(args, out.Slug, lang)...).Scan(&out.ID, &out.Version)
		} else if pending {
			out.Slug = slug
			err = tx.QueryRow(ctx, `UPDATE articles SET pending_version=coalesce(pending_version,version)+1
 WHERE git_source IS NULL AND author_id=$1 AND slug=$2 AND status='published' AND coalesce(pending_version,version)=$3
 RETURNING id,pending_version`, uid, slug, in.Version).Scan(&out.ID, &out.Version)
			if err == pgx.ErrNoRows {
				return conflict
			}
		} else {
			out.Slug = slug
			// A publishing administrator may replace the live local version.
			// Even a guessed version must never discard someone's working copy.
			err = tx.QueryRow(ctx, `UPDATE articles SET title=$2,description=$3,tags=$4,body_md=$5,body_html=$6,status=$7,related=$8,language=$12,
    published_at=CASE WHEN $7='published' THEN COALESCE(published_at,now()) END,updated_at=now(),version=coalesce(pending_version,version)+1,pending_version=NULL
    WHERE git_source IS NULL AND slug=$9 AND coalesce(pending_version,version)=$10 AND status<>'archived' AND (NOT $11::boolean OR status='draft')
    AND (author_id=$1 OR ($7='published' AND status='published' AND pending_version IS NULL
      AND EXISTS(SELECT FROM users WHERE id=$1 AND role='admin')))
    RETURNING id,version,old.status,author_id`, append(args, slug, in.Version, draftOnly, lang)...).Scan(&out.ID, &out.Version, &previous, &owner)
			if err == pgx.ErrNoRows {
				return conflict
			}
		}
		if err != nil {
			return err
		}
		if key != "" {
			if _, err = tx.Exec(ctx, "UPDATE draft_requests SET article_id=$3 WHERE author_id=$1 AND key_hash=$2", uid, digest(key), out.ID); err != nil {
				return err
			}
		}
		if owner != uid {
			// Editing a publication grants no access to the owner's other uploads.
			for _, m := range embedded.FindAllStringSubmatch(html, -1) {
				var linked bool
				if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM article_assets WHERE article_id=$1 AND asset_id=$2)", out.ID, m[1]).Scan(&linked); err != nil {
					return err
				}
				if !linked {
					return problem{422, "Admin edits can only reuse attachments already linked to this article"}
				}
			}
			if err = s.q.WithTx(tx).Audit(ctx, db.AuditParams{Actor: uid, Action: "edit_article", Target: out.ID}); err != nil {
				return err
			}
		}
		if !pending && in.Status == "published" {
			err = linkPublishedAssets(ctx, tx, out.ID, owner, html)
		} else {
			err = linkAssets(ctx, tx, out.ID, uid, html, !pending)
		}
		if err != nil {
			return err
		}
		in.Version = out.Version
		_, err = tx.Exec(ctx, "INSERT INTO article_revisions(article_id,version,editor_id,document) VALUES($1,$2,$3,$4)", out.ID, out.Version, uid, in)
		if err != nil {
			return err
		}
		if previous == "published" && in.Status == "draft" {
			return withdrawMirrors(ctx, tx, out.ID, uid, "Unpublish")
		}
		if in.Status == "published" {
			if err = s.publishMirrors(ctx, tx, out.ID, out.Version, uid); err != nil {
				return err
			}
		}
		if target := translation.Target(lang); s.translationsEnabled() && in.Status == "published" && target != "" {
			if owner == uid {
				out.TranslationURL = s.Origin + "/translations/" + out.Slug
			}
			if s.Translator != nil {
				return enqueue(ctx, tx, translationJob(out.ID, out.Version, target))
			}
		}
		return err
	})
	return out, err
}

// An earlier approved translation may still reference missing source assets.
func linkPublishedAssets(ctx context.Context, tx pgx.Tx, id, uid int64, html string) error {
	var translated string
	if err := tx.QueryRow(ctx, `SELECT coalesce(e.body_html,'') FROM articles a `+translationJoin+` WHERE a.id=$1`, id).Scan(&translated); err != nil {
		return err
	}
	return linkAssets(ctx, tx, id, uid, html+translated, true)
}

func linkAssets(ctx context.Context, tx pgx.Tx, id, uid int64, html string, live bool) error {
	if live {
		if _, err := tx.Exec(ctx, "DELETE FROM article_assets WHERE article_id=$1", id); err != nil {
			return err
		}
	}
	for _, m := range embedded.FindAllStringSubmatch(html, -1) {
		var owner int64
		if err := tx.QueryRow(ctx, "SELECT owner_id FROM assets WHERE id=$1", m[1]).Scan(&owner); err != nil || owner != uid {
			return problem{422, "Upload attachments to your own account before embedding them"}
		}
		if live {
			if _, err := tx.Exec(ctx, "INSERT INTO article_assets VALUES ($1,$2) ON CONFLICT DO NOTHING", id, m[1]); err != nil {
				return err
			}
		}
	}
	return nil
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

type articleDocument struct {
	document.Document
	Slug           string `json:"slug"`
	Version        int    `json:"version"`
	Status         string `json:"status"`
	SourceLanguage string `json:"source_language,omitempty"`
	Stale          bool   `json:"stale,omitempty"`
}

func validLanguage(lang string) bool { return lang == "" || lang == "ru" || lang == "en" }

func (s *server) readArticle(ctx context.Context, uid int64, slug, lang string) (articleDocument, error) {
	d := articleDocument{Slug: slug}
	var ref *gitRef
	if !validLanguage(lang) {
		return d, bad
	}
	err := s.pool.QueryRow(ctx, `SELECT coalesce(e.title,a.title),coalesce(e.description,a.description),a.tags,a.related,
 coalesce(e.body_md,a.body_md),coalesce(e.version,a.version),a.status,CASE WHEN e.id IS NULL THEN a.git_source END,
 coalesce(e.language,(SELECT document->>'language' FROM article_revisions WHERE article_id=a.id AND version=a.version),''),
 a.language,coalesce(e.version<>a.version,false) FROM `+s.articleSource()+` a `+s.publishedTranslation()+` AND e.language=$3
 WHERE a.slug=$1 AND (a.status='published' OR (a.author_id=$2 AND a.status='draft'))
 AND ($3='' OR a.language=$3 OR e.id IS NOT NULL)`, slug, uid, lang).Scan(&d.Title, &d.Description, &d.Tags, &d.Related, &d.Body, &d.Version, &d.Status, &ref, &d.Language, &d.SourceLanguage, &d.Stale)
	if err == nil && ref != nil {
		d.Body, err = s.gitBody(ctx, ref)
	}
	return d, err
}
func (s *server) workingCopy(r *http.Request, u db.User) (document.Document, string, saved, error) {
	var d document.Document
	var status string
	var v saved
	v.Slug = r.PathValue("slug")
	err := s.pool.QueryRow(r.Context(), `SELECT a.id,a.status,r.version,r.document FROM articles a JOIN article_revisions r
 ON r.article_id=a.id AND r.version=coalesce(a.pending_version,a.version)
 WHERE a.git_source IS NULL AND a.author_id=$1 AND a.slug=$2 AND a.status<>'archived'`, u.ID, v.Slug).Scan(&v.ID, &status, &v.Version, &d)
	return d, status, v, err
}
func (s *server) export(w http.ResponseWriter, r *http.Request, u db.User) error {
	slug := r.PathValue("slug")
	var d articleDocument
	var err error
	if r.URL.Query().Get("edit") == "1" {
		var v saved
		d.Document, d.Status, v, err = s.workingCopy(r, u)
		d.Version = v.Version
	} else {
		d, err = s.readArticle(r.Context(), u.ID, slug, r.URL.Query().Get("lang"))
	}
	if err != nil {
		return err
	}
	b, err := d.Export()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("X-Article-Version", strconv.Itoa(d.Version))
	w.Header().Set("Content-Disposition", "attachment; filename="+slug+".md")
	_, err = w.Write(b)
	return err
}

// Only an explicit publication points from the live article to a candidate.
// Older versions can remain readable until the author approves a replacement.
const translationJoin = ` LEFT JOIN (translation_publications tp JOIN translations e ON e.id=tp.translation_id)
 ON a.status='published' AND tp.article_id=a.id AND a.language IN ('ru','en') AND tp.language<>a.language `

// Only server-owned SQL fragments are composed here. Filtering before joins,
// counts and pagination also hides disabled Git originals from search and RSS.
func (c Config) articleSource() string {
	if !c.importsEnabled() {
		return "(SELECT * FROM articles WHERE git_source IS NULL)"
	}
	return "articles"
}

// Keep approved versions and their asset links intact across restarts.
func (c Config) publishedTranslation() string {
	if !c.translationsEnabled() {
		return translationJoin + " AND false "
	}
	return translationJoin
}

func (c Config) articleColumns(detail bool) string {
	cols := `a.id,a.slug,a.tags,a.version,a.language source_language,a.status,a.published_at,a.updated_at,
 a.author_id,u.name author,u.bio,(SELECT path FROM avatars WHERE user_id=u.id) avatar,
 greatest(1,ceil(coalesce((a.git_source->>'length')::int,length(a.body_md))/1100.0)) minutes,
 EXISTS(SELECT FROM bookmarks WHERE article_id=a.id AND user_id=$1) bookmarked`
	if c.Social {
		cols += `,(SELECT count(*) FROM votes WHERE article_id=a.id) votes,
 EXISTS(SELECT FROM votes WHERE article_id=a.id AND user_id=$1) voted`
		if detail {
			cols += `,EXISTS(SELECT FROM author_follows WHERE follower=$1 AND author=a.author_id) following`
		}
	}
	if c.Comments {
		cols += `,(SELECT count(*) FROM comments WHERE article_id=a.id AND NOT hidden) comments`
		if detail {
			cols += `,COALESCE((SELECT json_agg(json_build_object('id',c.id,'author_id',c.author_id,'name',p.name,
 'avatar',(SELECT path FROM avatars WHERE user_id=p.id),
 'body',c.body,'at',c.created_at) ORDER BY c.id) FROM comments c JOIN users p ON c.author_id=p.id
 WHERE c.article_id=a.id AND NOT hidden),'[]') discussion`
		}
	}
	if detail && c.importsEnabled() {
		cols += ",a.git_source IS NOT NULL git"
	}
	if detail && c.translationsEnabled() {
		const text = `json_build_object('language',e.language,'version',e.version,'stale',e.version<>a.version,
 'title',e.title,'description',e.description,'html',e.body_html)`
		cols += `,CASE WHEN e.version IS NOT NULL THEN ` + text + ` END translation,
 CASE WHEN e.language='en' THEN ` + text + ` END english`
	}
	return cols
}

// Serialize SQL projections without materializing the Markdown of every feed item.
func (s *server) list(r *http.Request, query string, args ...any) ([]json.RawMessage, error) {
	return s.listContext(r.Context(), query, args...)
}
func (s *server) listContext(ctx context.Context, query string, args ...any) ([]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, "SELECT row_to_json(item) FROM ("+query+") item", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
func (s *server) feed(w http.ResponseWriter, r *http.Request, u db.User) error {
	q := r.URL.Query()
	data, err := s.searchArticles(r.Context(), u, articleFilter{
		Language: q.Get("lang"),
		Q:        q.Get("q"), Tag: q.Get("tag"), Author: number(q.Get("author")), Offset: number(q.Get("offset")), View: q.Get("view"),
		Repository: q.Get("repository"), Path: q.Get("path"), Symbol: q.Get("symbol"),
	})
	if err != nil {
		return err
	}
	if q.Get("repository") != "" {
		// Older servers ignore unknown parameters and would return the entire feed.
		w.Header().Set("X-Stackbyline-Related", "1")
	}
	return reply(w, data)
}

type articleFilter struct {
	Language   string `json:"language,omitempty"`
	Q          string `json:"q,omitempty"`
	Tag        string `json:"tag,omitempty"`
	View       string `json:"view,omitempty"`
	Author     int64  `json:"author,omitempty"`
	Offset     int64  `json:"offset,omitempty"`
	Repository string `json:"repository,omitempty" jsonschema:"Exact repository name such as team/project. Requires path."`
	Path       string `json:"path,omitempty" jsonschema:"Exact repository-relative path. Requires repository."`
	Symbol     string `json:"symbol,omitempty" jsonschema:"Optional exact symbol within the specified repository and path."`
}

func (s *server) searchArticles(ctx context.Context, u db.User, f articleFilter) ([]json.RawMessage, error) {
	if !validLanguage(f.Language) {
		return nil, bad
	}
	filter := "a.status='published'"
	order := "a.published_at DESC,a.id DESC"
	if !s.Social && (f.View == "following" || f.View == "popular") {
		return nil, missing
	}
	switch f.View {
	case "drafts":
		filter = "a.status='draft' AND a.author_id=$1"
		order = "a.updated_at DESC,a.id DESC"
	case "following":
		filter += ` AND (a.author_id IN (SELECT author FROM author_follows WHERE follower=$1)
 OR a.tags && ARRAY(SELECT tag FROM tag_follows WHERE follower=$1))`
	case "saved":
		filter += " AND a.id IN (SELECT article_id FROM bookmarks WHERE user_id=$1)"
	case "popular":
		if s.Comments {
			order = "comments DESC," + order
		}
		order = "votes DESC," + order
	}
	args := []any{u.ID, f.Tag, f.Author, strings.TrimSpace(f.Q), max(0, min(f.Offset, 100000)), f.Language}
	if f.Repository != "" || f.Path != "" || f.Symbol != "" {
		ref := document.CodeRef{Repository: f.Repository, Path: f.Path, Symbol: f.Symbol}
		if err := ref.Validate(); err != nil {
			return nil, problem{422, err.Error()}
		}
		// One object must contain all requested fields. Omitting symbol matches
		// both file-level notes and notes about a particular symbol in that file.
		filter += " AND a.related @> $7::jsonb"
		args = append(args, []document.CodeRef{ref})
	}
	if len(f.Q) > 256 {
		return nil, bad
	}
	if f.Q != "" {
		order = "greatest(ts_rank(a.search,websearch_to_tsquery('simple',$4)),ts_rank(e.search,websearch_to_tsquery('simple',$4))) DESC," + order
	}
	return s.listContext(ctx, `SELECT `+s.articleColumns(false)+`,show_translated AND e.language='en' en_match,
 CASE WHEN show_translated THEN e.language ELSE a.language END language,
 CASE WHEN show_translated THEN e.title ELSE a.title END title,
 CASE WHEN show_translated THEN e.description ELSE a.description END description,
 CASE WHEN show_translated THEN e.version<>a.version ELSE false END stale
 FROM `+s.articleSource()+` a JOIN users u ON a.author_id=u.id `+s.publishedTranslation()+`
 CROSS JOIN LATERAL (SELECT e.id IS NOT NULL AND
   (($6=e.language AND ($4='' OR e.search @@ websearch_to_tsquery('simple',$4))) OR
    ($4<>'' AND NOT a.search @@ websearch_to_tsquery('simple',$4))) show_translated) choice
 WHERE `+filter+`
 AND ($2::text='' OR a.tags @> ARRAY[$2]) AND ($3::bigint=0 OR a.author_id=$3)
 AND ($4::text='' OR a.search @@ websearch_to_tsquery('simple',$4) OR e.search @@ websearch_to_tsquery('simple',$4))
 ORDER BY `+order+` LIMIT 20 OFFSET $5`, args...)
}
func (s *server) article(w http.ResponseWriter, r *http.Request, u db.User) error {
	if r.URL.Query().Get("edit") == "1" {
		d, status, v, err := s.workingCopy(r, u)
		if err != nil {
			return err
		}
		return reply(w, struct {
			saved
			document.Document
			Status string `json:"status"`
			Author int64  `json:"author_id"`
		}{v, d, status, u.ID})
	}
	var data json.RawMessage
	var ref *gitRef
	var ready bool
	err := s.pool.QueryRow(r.Context(), `SELECT row_to_json(item),a.git_source,octet_length(a.body_html)>0
 FROM `+s.articleSource()+` a JOIN users u ON a.author_id=u.id `+s.publishedTranslation()+`
 CROSS JOIN LATERAL (SELECT `+s.articleColumns(true)+`,a.language,a.title,a.description,coalesce(a.related,'[]'::jsonb) related,
 a.body_html html,a.body_md body) item
 WHERE a.slug=$2 AND (a.status='published' OR (a.author_id=$1 AND a.status='draft'))`, u.ID, r.PathValue("slug")).Scan(&data, &ref, &ready)
	if err != nil {
		return err
	}
	if err := s.checkGitHTML(ref, ready); err != nil {
		return err
	}
	return reply(w, data)
}
