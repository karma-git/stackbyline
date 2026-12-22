package app

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

type translationInput struct {
	Version     int    `json:"version"`
	Language    string `json:"language"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Body        string `json:"body_md"`
}

type translationReceipt struct {
	Slug      string `json:"slug"`
	Version   int    `json:"version"`
	Language  string `json:"language"`
	DraftID   int64  `json:"draft_id"`
	Status    string `json:"status"`
	ReviewURL string `json:"review_url"`
}

type original struct {
	articleDocument
	id, owner int64
}

// Only the author sees a working copy. Even an administrator translating a
// publication must not get a pending revision or a private Git reference.
func (s *server) translationSource(ctx context.Context, c credential, slug string, uploadVersion int) (original, error) {
	var src original
	var rev revision
	var pending bool
	u := c.user
	src.Slug = slug
	err := s.pool.QueryRow(ctx, `SELECT a.id,a.author_id,a.pending_version IS NOT NULL,r.version,r.document,
 CASE WHEN r.version<>a.version THEN 'revision' ELSE a.status END,
 CASE WHEN r.version=a.version THEN a.language ELSE '' END
 FROM `+s.articleSource()+` a JOIN article_revisions r ON r.article_id=a.id
 AND r.version=CASE WHEN a.author_id=$1 THEN coalesce(a.pending_version,a.version) ELSE a.version END
 WHERE a.slug=$2 AND (a.status='published' OR (a.status='draft' AND a.author_id=$1))`, u.ID, slug).
		Scan(&src.id, &src.owner, &pending, &src.Version, &rev, &src.Status, &src.SourceLanguage)
	if err != nil {
		return src, err
	}
	// Reject unauthorized or stale uploads before contacting a Git provider.
	if uploadVersion != 0 {
		if src.owner != u.ID && (u.Role != "admin" || c.scope == "draft") {
			return src, forbidden
		}
		if src.Version != uploadVersion || (src.owner != u.ID && pending) {
			return src, conflict
		}
	}
	src.Document = rev.Document
	if rev.Git != nil {
		src.Body, err = s.gitBody(ctx, rev.Git)
	}
	if src.SourceLanguage == "" {
		src.SourceLanguage = translation.Language(src.Document)
	}
	if src.SourceLanguage != "und" {
		src.Language = src.SourceLanguage
	}
	return src, err
}

func (s *server) uploadTranslation(w http.ResponseWriter, r *http.Request, u db.User) error {
	var in translationInput
	if err := decode(r, &in); err != nil {
		return err
	}
	c, _ := r.Context().Value(tokenKey{}).(credential)
	receipt, err := s.saveTranslation(r.Context(), credential{u, c.scope}, r.PathValue("slug"), in)
	if err != nil {
		return err
	}
	return reply(w, receipt)
}

func (s *server) saveTranslation(ctx context.Context, c credential, slug string, in translationInput) (translationReceipt, error) {
	var out translationReceipt
	u := c.user
	if u.ID == 0 || u.Role == "member" || (c.scope != "" && c.scope != "draft" && c.scope != "publish") {
		return out, forbidden
	}
	if in.Version <= 0 || slug == "" {
		return out, bad
	}
	d := document.Document{Metadata: document.Metadata{Title: in.Title, Description: in.Description, Language: in.Language}, Body: in.Body}
	if err := d.Normalize(true); err != nil {
		return out, problem{422, err.Error()}
	}
	// Read the immutable source (possibly from Git) before opening a transaction.
	src, err := s.translationSource(ctx, c, slug, in.Version)
	if err != nil {
		return out, err
	}
	if in.Language == "" || translation.Target(src.SourceLanguage) != in.Language {
		return out, problem{422, "Choose the opposite language of the English or Russian original"}
	}
	if err = src.Normalize(true); err != nil {
		return out, problem{422, err.Error()}
	}
	if err = translation.Validate(src.Document, d); err != nil {
		return out, problem{422, "Keep the original Markdown structure, code and link destinations"}
	}
	html, err := document.RenderTranslation(src.Body, d.Body)
	if err != nil {
		return out, err
	}
	out = translationReceipt{Slug: slug, Version: src.Version, Language: in.Language, Status: "ready", ReviewURL: s.Origin + "/translations/" + slug}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT a.id FROM `+s.articleSource()+` a
 WHERE a.id=$1 AND a.author_id=$2 AND a.status<>'archived' AND coalesce(a.pending_version,a.version)=$3
 AND (a.author_id=$4 OR (a.status='published' AND a.pending_version IS NULL
 AND EXISTS(SELECT FROM users WHERE id=$4 AND role='admin'))) FOR UPDATE OF a`, src.id, src.owner, in.Version, u.ID).Scan(&id)
		if err == pgx.ErrNoRows {
			return conflict
		}
		if err != nil {
			return err
		}
		// Serialize against finishJob before looking up the latest draft. A
		// worker already in a provider call can no longer commit its result.
		_, err = tx.Exec(ctx, `UPDATE editorial_jobs SET state='cancelled',lease_id=lease_id+1,lease_until=NULL,error=''
 WHERE article_id=$1 AND version=$2 AND kind='translation' AND lang=$3 AND state IN ('queued','failed')`, id, in.Version, in.Language)
		if err != nil {
			return err
		}
		var same, published bool
		err = tx.QueryRow(ctx, `SELECT e.id,e.title=$4 AND e.description=$5 AND e.body_md=$6,tp.translation_id IS NOT NULL
 FROM translations e LEFT JOIN translation_publications tp ON tp.article_id=e.article_id AND tp.translation_id=e.id
 WHERE e.article_id=$1 AND e.version=$2 AND e.language=$3 ORDER BY e.id DESC LIMIT 1`,
			id, in.Version, in.Language, d.Title, d.Description, d.Body).Scan(&out.DraftID, &same, &published)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if same {
			if published {
				out.Status = "published"
			}
			return nil
		}
		return tx.QueryRow(ctx, `INSERT INTO translations(article_id,version,language,title,description,body_md,body_html,editor_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, id, in.Version, in.Language, d.Title, d.Description, d.Body, html, u.ID).Scan(&out.DraftID)
	})
	return out, err
}
