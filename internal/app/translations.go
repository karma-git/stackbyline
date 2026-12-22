package app

import (
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

func translationJob(id int64, version int) job {
	return job{Article: id, Version: version, Kind: "translation", Lang: "en"}
}

func (c Config) currentTranslation() string {
	return ` FROM ` + c.articleSource() + ` a
 JOIN article_revisions r ON r.article_id=a.id AND r.version=coalesce(a.pending_version,a.version)
 LEFT JOIN editorial_jobs j ON j.article_id=a.id AND j.version=r.version AND j.kind='translation' AND j.lang='en'
 LEFT JOIN translations e ON e.article_id=a.id AND e.version=r.version
 WHERE a.author_id=$1 AND a.status<>'archived' `
}

func (s *server) reviews(w http.ResponseWriter, r *http.Request, u db.User) error {
	if s.Translator == nil || u.Role == "member" {
		return forbidden
	}
	rows, err := s.list(r, `SELECT a.slug,r.document->>'title' title,r.version,j.state`+s.currentTranslation()+
		` AND j.id IS NOT NULL AND a.english_version IS DISTINCT FROM r.version ORDER BY j.queued_at DESC`, u.ID)
	if err != nil {
		return err
	}
	return reply(w, rows)
}
func (s *server) review(w http.ResponseWriter, r *http.Request, u db.User) error {
	if s.Translator == nil || u.Role == "member" {
		return forbidden
	}
	var raw json.RawMessage
	var source revision
	var html string
	err := s.pool.QueryRow(r.Context(), `SELECT json_build_object('slug',a.slug,'version',r.version,
 'status',CASE WHEN a.pending_version IS NULL THEN a.status ELSE 'revision' END,
 'state',CASE WHEN a.english_version=r.version THEN 'published' ELSE coalesce(j.state,'none') END,
 'error',j.error,'english',CASE WHEN e.version IS NOT NULL THEN json_build_object(
 'title',e.title,'description',e.description,'html',e.body_html) END),r.document,
 CASE WHEN a.git_source IS NOT NULL THEN a.body_html ELSE '' END`+s.currentTranslation()+` AND a.slug=$2`, u.ID, r.PathValue("slug")).Scan(&raw, &source, &html)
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
	var result object
	if err = json.Unmarshal(raw, &result); err != nil {
		return err
	}
	if source.Git != nil {
		result["git"] = true
	}
	result["source"] = object{"title": source.Title, "description": source.Description, "html": html}
	return reply(w, result)
}

func (s *server) changeTranslation(approve bool) endpoint {
	return func(w http.ResponseWriter, r *http.Request, u db.User) error {
		if s.Translator == nil || u.Role == "member" {
			return forbidden
		}
		var in struct{ Version int }
		if decode(r, &in) != nil || in.Version <= 0 {
			return bad
		}
		ctx := r.Context()
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var id int64
			var version int
			var d revision
			var html string
			var newOriginal bool
			err := tx.QueryRow(ctx, `SELECT a.id,r.version,r.document,
 a.status<>'published' OR a.version<>r.version,
 CASE WHEN a.git_source IS NOT NULL THEN a.body_html ELSE '' END FROM `+s.articleSource()+` a
 JOIN article_revisions r ON r.article_id=a.id AND r.version=coalesce(a.pending_version,a.version)
 WHERE a.author_id=$1 AND a.slug=$2 AND a.status<>'archived' FOR UPDATE OF a`, u.ID, r.PathValue("slug")).Scan(&id, &version, &d, &newOriginal, &html)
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
			if !approve {
				russian := translation.IsRussian(d.Document)
				if d.Git != nil {
					russian = d.Git.Language == "ru"
				}
				if !russian {
					return problem{422, "Only Russian sources can be translated to English"}
				}
				return enqueue(ctx, tx, translationJob(id, version))
			}
			// A single commit either promotes both reviewed versions or changes nothing.
			if d.Git == nil {
				html, err = document.Render(d.Body)
				if err != nil {
					return err
				}
			}
			var enHTML string
			err = tx.QueryRow(ctx, `SELECT body_html FROM translations WHERE article_id=$1 AND version=$2`, id, version).Scan(&enHTML)
			if err == pgx.ErrNoRows {
				return problem{409, "Translation is not ready"}
			}
			if err != nil {
				return err
			}
			if d.Git != nil {
				_, err = tx.Exec(ctx, `UPDATE articles SET english_version=$2,updated_at=now() WHERE id=$1`, id, version)
			} else {
				_, err = tx.Exec(ctx, `UPDATE articles SET title=$2,description=$3,tags=$4,body_md=$5,body_html=$6,
 status='published',published_at=coalesce(published_at,now()),updated_at=now(),
 version=$7,english_version=$7,pending_version=NULL WHERE id=$1`, id, d.Title, d.Description, d.Tags, d.Body, html, version)
			}
			if err != nil {
				return err
			}
			if d.Git == nil && newOriginal {
				if err = s.publishMirrors(ctx, tx, id, version, u.ID); err != nil {
					return err
				}
			}
			return linkAssets(ctx, tx, id, u.ID, html+enHTML, true)
		})
		return ok(w, err)
	}
}
