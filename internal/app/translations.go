package app

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

func translationJob(id int64, version int, target string) job {
	return job{Article: id, Version: version, Kind: "translation", Lang: target}
}

// A manual draft has no generation job. Its ID, not the source version,
// determines whether the author still has something to approve.
func (c Config) currentTranslation() string {
	return ` FROM ` + c.articleSource() + ` a
 JOIN article_revisions r ON r.article_id=a.id AND r.version=coalesce(a.pending_version,a.version)
 LEFT JOIN editorial_jobs j ON j.article_id=a.id AND j.version=r.version AND j.kind='translation'
 LEFT JOIN LATERAL (
   SELECT * FROM translations WHERE article_id=a.id AND version=r.version ORDER BY id DESC LIMIT 1
 ) e ON true
 LEFT JOIN translation_publications tp ON tp.article_id=a.id AND tp.translation_id=e.id
 WHERE a.author_id=$1 AND a.status<>'archived' `
}

const reviewState = `CASE WHEN tp.translation_id IS NOT NULL THEN 'published'
 WHEN e.id IS NOT NULL THEN 'ready' ELSE coalesce(j.state,'none') END`

func (s *server) reviews(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role == "member" {
		return forbidden
	}
	rows, err := s.list(r, `SELECT a.slug,r.document->>'title' title,r.version,coalesce(e.language,j.lang) language,`+reviewState+` state`+s.currentTranslation()+
		` AND (e.id IS NOT NULL OR j.id IS NOT NULL) AND tp.translation_id IS NULL ORDER BY coalesce(j.queued_at,a.updated_at) DESC,a.id DESC`, u.ID)
	if err != nil {
		return err
	}
	return reply(w, rows)
}

type reviewText struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	HTML        string `json:"html"`
	Body        string `json:"body_md,omitempty"`
}

func (s *server) review(w http.ResponseWriter, r *http.Request, u db.User) error {
	slug := r.PathValue("slug")
	if r.URL.Query().Get("source") == "1" {
		source, err := s.translationSource(r.Context(), credential{user: u}, slug, 0)
		if err != nil {
			return err
		}
		return reply(w, source.articleDocument)
	}
	if u.Role == "member" {
		return forbidden
	}
	var source revision
	var html, state, status, failure, lang string
	var id int64
	var version int
	var manual bool
	var candidate *reviewText
	err := s.pool.QueryRow(r.Context(), `SELECT r.version,CASE WHEN a.pending_version IS NULL THEN a.status ELSE 'revision' END,
 `+reviewState+`,coalesce(j.error,''),coalesce(e.id,0),e.editor_id IS NOT NULL,
 CASE WHEN e.id IS NOT NULL THEN json_build_object('title',e.title,'description',e.description,'html',e.body_html,'body_md',e.body_md) END,
 r.document,CASE WHEN a.git_source IS NOT NULL THEN a.body_html ELSE '' END,
 CASE WHEN a.pending_version IS NULL THEN a.language ELSE '' END`+s.currentTranslation()+` AND a.slug=$2`, u.ID, slug).
		Scan(&version, &status, &state, &failure, &id, &manual, &candidate, &source, &html, &lang)
	if err != nil {
		return err
	}
	if source.Git != nil {
		err = s.checkGitHTML(source.Git, html != "")
	} else {
		html, err = document.Render(source.Body)
	}
	if err != nil {
		return err
	}
	if lang == "" {
		lang = translation.Language(source.Document)
	}
	target := translation.Target(lang)
	result := object{"slug": slug, "version": version, "status": status, "state": state, "error": failure,
		"source_language": lang, "language": target, "draft_id": id, "manual": manual, "translation": candidate,
		"source": reviewText{source.Title, source.Description, html, source.Body}}
	if source.Git != nil {
		result["git"] = true
	}
	if target == "en" {
		result["english"] = candidate
	}
	return reply(w, result)
}

func (s *server) changeTranslation(approve bool) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u db.User) error {
		if u.Role == "member" {
			return forbidden
		}
		var in struct {
			Version int    `json:"version"`
			DraftID *int64 `json:"draft_id,omitempty"`
		}
		if decode(r, &in) != nil || in.Version <= 0 {
			return bad
		}
		ctx := r.Context()
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var id int64
			var version int
			var d revision
			var html, lang string
			var newOriginal bool
			err := tx.QueryRow(ctx, `SELECT a.id,r.version,r.document,
 a.status<>'published' OR a.version<>r.version,
 CASE WHEN a.git_source IS NOT NULL THEN a.body_html ELSE '' END,
 CASE WHEN a.pending_version IS NULL THEN a.language ELSE '' END FROM `+s.articleSource()+` a
 JOIN article_revisions r ON r.article_id=a.id AND r.version=coalesce(a.pending_version,a.version)
 WHERE a.author_id=$1 AND a.slug=$2 AND a.status<>'archived' FOR UPDATE OF a`, u.ID, r.PathValue("slug")).Scan(&id, &version, &d, &newOriginal, &html, &lang)
			if err != nil {
				return err
			}
			if version != in.Version {
				return conflict
			}
			if d.Git != nil {
				if err := s.checkGitHTML(d.Git, html != ""); err != nil {
					return err
				}
			} else if err = d.Normalize(true); err != nil {
				return problem{422, err.Error()}
			}
			if lang == "" {
				lang = translation.Language(d.Document)
			}
			target := translation.Target(lang)
			if target == "" {
				return problem{422, "Set the original language to English or Russian first"}
			}
			var candidate int64
			var translated string
			var multiple bool
			err = tx.QueryRow(ctx, `SELECT id,body_html,count(*) OVER ()>1 FROM translations
 WHERE article_id=$1 AND version=$2 AND language=$3 ORDER BY id DESC LIMIT 1`, id, version, target).Scan(&candidate, &translated, &multiple)
			if err == pgx.ErrNoRows {
				if approve {
					return problem{409, "Translation is not ready"}
				}
				return enqueue(ctx, tx, translationJob(id, version, target))
			}
			if err != nil || !approve {
				return err
			}
			// Old clients may approve by version only while it is unambiguous.
			if (in.DraftID == nil && multiple) || (in.DraftID != nil && *in.DraftID != candidate) {
				return problem{409, "Translation changed. Review the latest draft before publishing."}
			}
			if d.Git == nil {
				html, err = document.Render(d.Body)
				if err != nil {
					return err
				}
			}
			// The live original remains untouched on translation-only approvals.
			if newOriginal {
				_, err = tx.Exec(ctx, `UPDATE articles SET title=$2,description=$3,tags=$4,body_md=$5,body_html=$6,
 status='published',published_at=coalesce(published_at,now()),updated_at=now(),
 version=$7,language=$8,related=$9,pending_version=NULL WHERE id=$1`, id, d.Title, d.Description, d.Tags, d.Body, html, version, lang, d.Related)
				if err != nil {
					return err
				}
				if err = s.publishMirrors(ctx, tx, id, version, u.ID); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `INSERT INTO translation_publications(article_id,version,language,translation_id)
 VALUES ($1,$2,$3,$4) ON CONFLICT(article_id,language) DO UPDATE SET
 version=excluded.version,translation_id=excluded.translation_id`, id, version, target, candidate)
			if err != nil {
				return err
			}
			return linkAssets(ctx, tx, id, u.ID, html+translated, true)
		})
		return ok(w, err)
	}
}
