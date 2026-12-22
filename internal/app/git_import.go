package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/articlecheck"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/gitpublish"
	"github.com/karma-git/stackbyline/internal/translation"
)

const lastImport = `SELECT sha,article_id FROM git_imports WHERE source=$1 AND path=$2 ORDER BY seq DESC LIMIT 1`

func renderGitHTML(body string) (string, error) {
	html, err := document.Render(body)
	if err == nil && strings.TrimSpace(html) == "" {
		// Empty HTML is reserved for articles imported before migration 012.
		return "", problem{422, "Markdown produced no publishable HTML"}
	}
	return html, err
}

// Provider reads can take seconds. Recheck the actor and lock the identity
// and role in the same transaction that writes this file.
func (a importActor) lockRole(ctx context.Context, tx pgx.Tx, c *gitConnection) (string, error) {
	var role string
	var err error
	if c.Author == gitpublish.MergeRequestAuthor {
		err = tx.QueryRow(ctx, `SELECT u.role FROM users u JOIN identities i ON i.user_id=u.id
 WHERE u.id=$1 AND i.issuer=$2 AND i.subject=$3 FOR SHARE`, a.id, c.IdentityIssuer, a.subject).Scan(&role)
		if err == pgx.ErrNoRows {
			return "", unknownMRAuthor
		}
	} else {
		err = tx.QueryRow(ctx, "SELECT role FROM users WHERE id=$1 FOR SHARE", a.id).Scan(&role)
		if err == pgx.ErrNoRows {
			return "", forbidden
		}
	}
	if err != nil {
		return "", err
	}
	if role == "admin" || role == "author" {
		return role, nil
	}
	if c.Author == gitpublish.MergeRequestAuthor {
		return "", deniedMRAuthor
	}
	return "", forbidden
}

func (s *server) importFile(ctx context.Context, c *gitConnection, actor importActor, n int64, sha string, result *importResult) error {
	file := result.Path
	source := c.Source()
	const receipt = `SELECT a.slug,i.version FROM git_imports i JOIN articles a ON a.id=i.article_id
 WHERE i.source=$1 AND i.path=$2 AND i.sha=$3`
	err := s.pool.QueryRow(ctx, receipt, source, file, sha).Scan(&result.Slug, &result.Version)
	if err == nil {
		result.Status = "already imported"
		return nil
	}
	if err != pgx.ErrNoRows {
		return err
	}

	// No network access while holding the database write lock.
	var previous string
	var id int64
	err = s.pool.QueryRow(ctx, lastImport, source, file).Scan(&previous, &id)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	if previous == sha {
		// A concurrent delivery committed between the receipt and cursor queries.
		result.Status = "already imported"
		return s.pool.QueryRow(ctx, receipt, source, file, sha).Scan(&result.Slug, &result.Version)
	}
	if previous != "" {
		base, err := c.Base(ctx, previous, sha)
		if err != nil {
			return gitUnavailable
		}
		if base == sha {
			result.Status = "outdated"
			return nil
		}
		if base != previous {
			return problem{409, "divergent history; manual review required"}
		}
	}
	raw, err := c.Read(ctx, sha, file)
	if err != nil {
		return gitUnavailable
	}
	var d document.Document
	var html string
	switch c.Validation {
	case articlecheck.Version:
		checked := articlecheck.Check(file, raw)
		if len(checked.Diagnostics) > 0 {
			first := checked.Diagnostics[0]
			result.Code, result.Line, result.Column = first.Code, first.Start[0], first.Start[1]
			return problem{422, first.Message}
		}
		d, html = checked.Document, checked.HTML
	case "":
		d, err = gitpublish.Parse(raw)
		if err != nil {
			return problem{422, err.Error()}
		}
		html, err = renderGitHTML(d.Body)
		if err != nil {
			return err
		}
	default:
		return gitUnavailable
	}
	lang := translation.Language(d)
	ref := gitRef{ID: c.ID, Source: source, Path: file, SHA: sha, Language: lang, Length: utf8.RuneCountInString(d.Body), Hash: docHash(d), Validation: c.Validation}
	var out saved
	status := "published"
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, source+"/"+file); err != nil {
			return err
		}
		var current string
		var currentID int64
		err := tx.QueryRow(ctx, lastImport, source, file).Scan(&current, &currentID)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if current != previous {
			if current == sha {
				status = "already imported"
				return tx.QueryRow(ctx, `SELECT slug,version FROM articles WHERE id=$1`, currentID).Scan(&out.Slug, &out.Version)
			}
			return problem{409, "concurrent import; retry this merge"}
		}

		role, err := actor.lockRole(ctx, tx, c)
		if err != nil {
			return err
		}
		owner := actor.id
		var oldHash string
		if id != 0 {
			err = tx.QueryRow(ctx, `SELECT id,slug,version,git_source->>'hash',author_id FROM articles
    WHERE id=$1 AND status='published' AND git_source->>'source'=$2 AND git_source->>'path'=$3 FOR UPDATE`, id, source, file).Scan(&out.ID, &out.Slug, &out.Version, &oldHash, &owner)
			if err == pgx.ErrNoRows {
				return problem{409, "article archived or source changed"}
			}
			if err != nil {
				return err
			}
			if owner != actor.id {
				if c.Author != gitpublish.MergeRequestAuthor {
					return problem{409, "article archived or source changed"}
				}
				if role != "admin" {
					return foreignArticle
				}
			}
		}
		if ref.Hash == oldHash {
			status = "unchanged"
		} else if err = s.publishGit(ctx, tx, owner, actor.id, &out, ref, d, html); err != nil {
			return err
		}
		var receipt int64
		err = tx.QueryRow(ctx, `INSERT INTO git_imports(source,path,sha,request_number,article_id,version) VALUES($1,$2,$3,$4,$5,$6) RETURNING seq`, source, file, sha, n, out.ID, out.Version).Scan(&receipt)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, saveImportResult, source, file, sha, n, actor.id, status, "", 0, 0, receipt)
		return err
	})
	if err == nil {
		result.Slug = out.Slug
		result.Version = out.Version
		result.Status = status
	}
	return err
}

// Match index_article's weights without storing the original Markdown.
const gitIndex = `setweight(to_tsvector('simple',$2),'A') ||
 setweight(to_tsvector('simple',array_to_string($4::text[],' ')),'A') ||
 setweight(to_tsvector('simple',$3),'B') || setweight(to_tsvector('simple',$6),'C')`

func (s *server) publishGit(ctx context.Context, tx pgx.Tx, owner, editor int64, out *saved, ref gitRef, d document.Document, html string) error {
	var err error
	if out.ID == 0 {
		slug := articlecheck.Slug(ref.Path)
		if len(slug) > 80 {
			return problem{422, "filename produces a slug longer than 80 characters"}
		}
		err = tx.QueryRow(ctx, `INSERT INTO articles(author_id,title,description,tags,git_source,body_md,body_html,search,slug,related,status,published_at,language)
   VALUES($1,$2,$3,$4,$5,'',$7,`+gitIndex+`,$8,$9,'published',now(),$10) ON CONFLICT(slug) DO NOTHING RETURNING id,slug,version`,
			owner, d.Title, d.Description, d.Tags, ref, d.Body, html, slug, d.Related, ref.Language).Scan(&out.ID, &out.Slug, &out.Version)
		if err == pgx.ErrNoRows {
			return problem{409, "article address already taken"}
		}
	} else {
		err = tx.QueryRow(ctx, `UPDATE articles SET title=$2,description=$3,tags=$4,git_source=$5,body_html=$7,related=$8,search=`+gitIndex+`,
   version=version+1,updated_at=now(),language=$9 WHERE id=$1 RETURNING version`, out.ID, d.Title, d.Description, d.Tags, ref, d.Body, html, d.Related, ref.Language).Scan(&out.Version)
	}
	if err != nil {
		return err
	}
	if err = linkPublishedAssets(ctx, tx, out.ID, owner, html); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO article_revisions(article_id,version,editor_id,document) VALUES($1,$2,$3,$4)`, out.ID, out.Version, editor, struct {
		document.Metadata
		Git gitRef `json:"git"`
	}{d.Metadata, ref})
	if target := translation.Target(ref.Language); err == nil && s.Translator != nil && target != "" {
		return enqueue(ctx, tx, translationJob(out.ID, out.Version, target))
	}
	return err
}
