package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/translation"
	"golang.org/x/net/html"
)

// Migration 018 leaves only legacy rows unset. Reuse the Markdown detector
// in bounded, restartable batches. Never contact Git or enqueue paid work.
func backfillLanguages(ctx context.Context, p *pgxpool.Pool) error {
	type row struct {
		ID                     int64
		Title, Body, Git, HTML string
	}
	for {
		rows, err := p.Query(ctx, `SELECT id,title,body_md,coalesce(git_source->>'language',''),
   CASE WHEN git_source IS NOT NULL THEN body_html ELSE '' END
   FROM articles WHERE language IS NULL ORDER BY id LIMIT 32`)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
		if err != nil || len(items) == 0 {
			return err
		}
		var batch pgx.Batch
		for _, item := range items {
			d := document.Document{Metadata: document.Metadata{Title: item.Title}, Body: item.Body}
			if item.Git == "ru" || item.Git == "en" {
				d.Language = item.Git
			} else if item.HTML != "" {
				d.Body = gitProse(item.HTML)
			}
			batch.Queue("UPDATE articles SET language=$2 WHERE id=$1 AND language IS NULL", item.ID, translation.Language(d))
		}
		if err = p.SendBatch(ctx, &batch).Close(); err != nil {
			return err
		}
	}
}

// Earlier Git imports stored sanitized HTML instead of the original Markdown.
func gitProse(body string) string {
	z := html.NewTokenizer(strings.NewReader(body))
	var out strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out.String()
		case html.StartTagToken:
			if name, _ := z.TagName(); string(name) == "code" || string(name) == "pre" {
				skip++
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "code" || string(name) == "pre" {
				skip--
			}
		case html.TextToken:
			if skip == 0 {
				out.Write(z.Text())
				out.WriteByte('\n')
			}
		}
	}
}
