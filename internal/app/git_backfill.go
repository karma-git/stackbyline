package app

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/translation"
)

// BackfillGitHTML upgrades articles imported by the original 011 pilot.
// Normal startup and page views never contact the provider to fill gaps.
func BackfillGitHTML(ctx context.Context, cfg Config, pool *pgxpool.Pool) error {
	s := &server{Config: cfg, pool: pool}
	var lastID int64
	var failed int
	for {
		var id int64
		var version int
		var ref gitRef
		var title string
		err := pool.QueryRow(ctx, `SELECT id,version,git_source,title FROM articles
 WHERE id>$1 AND status='published' AND git_source IS NOT NULL AND body_html=''
 ORDER BY id LIMIT 1`, lastID).Scan(&id, &version, &ref, &title)
		if err == pgx.ErrNoRows {
			break
		}
		if err != nil {
			return err
		}
		lastID = id
		// QueryRow.Scan has released the pool connection before any Git I/O.
		request, cancel := context.WithTimeout(ctx, 20*time.Second)
		body, err := s.gitBody(request, &ref)
		cancel()
		var html string
		if err == nil {
			html, err = renderGitHTML(body)
		}
		if err != nil {
			log.Printf("cannot restore Git HTML for article %d version %d: %v", id, version, err)
			failed++
			continue
		}
		// Legacy snapshots without prose may not have had enough information to detect a language.
		lang := translation.Language(document.Document{Metadata: document.Metadata{Title: title}, Body: body})
		// Never overwrite a concurrent publication or restore an archived article.
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var uid int64
			err := tx.QueryRow(ctx, `UPDATE articles SET body_html=$4,language=CASE WHEN language='und' THEN $5 ELSE language END
 WHERE id=$1 AND version=$2 AND git_source=$3 AND body_html='' AND status='published'
 RETURNING author_id`, id, version, ref, html, lang).Scan(&uid)
			if err == pgx.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			return linkPublishedAssets(ctx, tx, id, uid, html)
		})
		if err != nil {
			return fmt.Errorf("restore Git HTML for article %d: %w", id, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("failed to restore %d Git article(s), fix the sources and rerun -backfill-git-html", failed)
	}
	return nil
}
