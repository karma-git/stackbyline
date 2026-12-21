package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/gitpublish"
	"github.com/karma-git/stackbyline/internal/store/db"
)

const saveImportResult = `INSERT INTO git_import_results
 (source,path,sha,request_number,author_id,status,code,line,col,receipt)
 VALUES($1,$2,$3,$4,NULLIF($5,0::bigint),$6,$7,$8,$9,$10)
 ON CONFLICT(source,path,sha) DO UPDATE SET
 request_number=excluded.request_number, author_id=excluded.author_id,
 status=excluded.status, code=excluded.code, line=excluded.line, col=excluded.col,
 receipt=excluded.receipt, updated_at=now()
 WHERE git_import_results.receipt IS NULL`

// Successful imports write inside the article transaction. Capture the
// remaining outcomes even when that transaction rolled back or the provider
// used the entire network deadline. A late failure cannot erase a success.
func (s *server) recordFailures(ctx context.Context, c *gitConnection, author, n int64, sha string, results []importResult) error {
	batch := &pgx.Batch{}
	for _, r := range results {
		if r.Version == 0 {
			batch.Queue(saveImportResult, c.Source(), r.Path, sha, n, author, r.Status, r.Code, r.Line, r.Column, nil)
		}
	}
	if batch.Len() == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return s.pool.SendBatch(ctx, batch).Close()
}

// The webhook's existing status text stays readable. Never include a provider
// response, another user's details or an excerpt from the private source.
func (r *importResult) guidance() {
	switch r.Status {
	case "published", "unchanged", "already imported":
		return
	case "manual review required for deletion or rename":
		r.Hint = "Restore the original path to keep the article, or ask an administrator to archive it."
	case "outdated":
		r.Hint = "A newer merge was imported. Make changes on the latest branch."
	case "article address already taken":
		r.Hint = "Use a different filename in a new merge. Subdirectories share article URLs."
	case "article archived or source changed":
		r.Hint = "Ask an administrator to check the publication status and Git connection."
	case "divergent history; manual review required":
		r.Hint = "Ask an administrator to check the branch history before retrying."
	case forbidden.message:
		r.Retryable = true
		r.Hint = "Ask an administrator to check the assigned author's publishing role and retry."
	case missingMRAuthor.message:
		r.Retryable = true
		r.Hint = "Check that the GitLab API returns the merge request author, then retry."
	case unknownMRAuthor.message:
		r.Retryable = true
		r.Hint = "Ask the MR author to sign in through the configured identity issuer, then retry the merge."
	case deniedMRAuthor.message:
		r.Retryable = true
		r.Hint = "Check the MR author's publishing role in Stackbyline before retrying."
	case foreignArticle.message:
		r.Hint = "Ask the article author or an administrator to submit a new merge request."
	case gitUnavailable.message:
		r.Retryable = true
		r.Hint = "Check repository access and confirm the path is a regular Markdown file within the size limit before retrying."
	case "import failed; retry this merge", "concurrent import; retry this merge":
		r.Retryable = true
		r.Hint = "Check access to the repository and ask an administrator to retry this merge."
	case "Upload attachments to your own account before embedding them":
		r.Hint = "Use the article author's /media/ link in Git and merge the change."
	default:
		r.Hint = "Correct the Markdown in Git and merge a new change."
	}
}

// A changed assignment cannot grant access to the previous author's attempts.
func (s *server) importConnections(ctx context.Context, u db.User) ([]*gitConnection, error) {
	if s.git == nil || (u.Role != "admin" && u.Role != "author") {
		return nil, nil
	}
	var allowed []*gitConnection
	var issuers []string
	for _, c := range s.git.connections {
		if c.Disabled {
			continue
		}
		if u.Role == "admin" || int64(c.Author) == u.ID {
			allowed = append(allowed, c)
			continue
		}
		if c.Author != gitpublish.MergeRequestAuthor {
			continue
		}
		if issuers == nil {
			err := s.pool.QueryRow(ctx, `SELECT ARRAY(SELECT issuer FROM identities
 WHERE user_id=$1 AND subject ~ '^[1-9][0-9]*$')`, u.ID).Scan(&issuers)
			if err != nil {
				return nil, err
			}
		}
		if slices.Contains(issuers, c.IdentityIssuer) {
			allowed = append(allowed, c)
		}
	}
	return allowed, nil
}

type gitHistoryItem struct {
	importResult
	Connection string     `json:"connection"`
	Provider   string     `json:"provider"`
	Request    int64      `json:"request_number"`
	SHA        string     `json:"sha"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

func (s *server) gitHistory(w http.ResponseWriter, r *http.Request, u db.User) error {
	allowed, err := s.importConnections(r.Context(), u)
	if err != nil {
		return err
	}
	if len(allowed) == 0 {
		return forbidden
	}
	var before int64
	if q := r.URL.Query(); q.Has("before") {
		var err error
		before, err = strconv.ParseInt(q.Get("before"), 10, 64)
		if err != nil || before <= 0 {
			return bad
		}
	}
	var sources, dirs []string
	var authors []*int64
	bySource := map[string]*gitConnection{}
	for _, c := range allowed {
		sources = append(sources, c.Source())
		// Only administrators can see attempts without a mapped local ID.
		author := int64(c.Author)
		if c.Author == gitpublish.MergeRequestAuthor && u.Role == "admin" {
			authors = append(authors, nil)
		} else {
			if c.Author == gitpublish.MergeRequestAuthor {
				author = u.ID
			}
			authors = append(authors, &author)
		}
		dirs = append(dirs, c.Directory+"/")
		bySource[c.Source()] = c
	}
	const limit = 50
	rows, err := s.pool.Query(r.Context(), `SELECT r.seq,r.source,r.path,r.sha,r.request_number,
 r.status,r.code,r.line,r.col,r.updated_at,coalesce(a.slug,''),coalesce(i.version,0)
 FROM git_import_results r
 JOIN unnest($1::text[],$2::bigint[],$3::text[]) AS cfg(source,author_id,dir)
 ON r.source=cfg.source AND (cfg.author_id IS NULL OR r.author_id=cfg.author_id) AND starts_with(r.path,cfg.dir)
 LEFT JOIN git_imports i ON i.seq=r.receipt
 LEFT JOIN articles a ON a.id=i.article_id
 WHERE ($4::bigint=0 OR r.seq<$4)
 ORDER BY r.seq DESC LIMIT $5`, sources, authors, dirs, before, limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []gitHistoryItem{}
	var last, next int64
	for rows.Next() {
		if len(items) == limit {
			next = last
			break
		}
		var item gitHistoryItem
		var source string
		if err := rows.Scan(&last, &source, &item.Path, &item.SHA, &item.Request, &item.Status, &item.Code, &item.Line, &item.Column, &item.UpdatedAt, &item.Slug, &item.Version); err != nil {
			return err
		}
		c := bySource[source]
		item.Connection, item.Provider = c.ID, c.Config.Provider
		item.guidance()
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return reply(w, object{"items": items, "before": next})
}
