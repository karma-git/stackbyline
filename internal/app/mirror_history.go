package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/karma-git/stackbyline/internal/store/db"
)

func (s *server) mirrorHistory(w http.ResponseWriter, r *http.Request, u db.User) error {
	if !canMirror(u) {
		return forbidden
	}
	before := number(r.URL.Query().Get("before"))
	if r.URL.Query().Has("before") && before < 1 {
		return bad
	}
	ids := map[string]string{}
	var connections []string
	for target, m := range s.git.mirrors {
		ids[target] = m.ID
		connections = append(connections, m.ID)
	}
	slices.Sort(connections)
	// Keep this projection separate from private profile details and revision data.
	const page = 50
	items, err := s.list(r, `SELECT j.id,($1::jsonb->>j.mirror_target) AS connection,a.slug,j.version,b.path,
 j.mirror_action AS operation,j.mirror_event AS event,j.attempts,j.mirror_sha AS sha,j.error,j.queued_at,
 CASE WHEN j.state='queued' AND j.mirror_action IN ('Publish','Update') AND p.user_id IS NULL THEN 'needs_identity'
      WHEN j.lease_until>now() THEN 'running'
      WHEN j.state='queued' AND EXISTS(SELECT FROM editorial_jobs e WHERE e.kind='mirror'
       AND e.mirror_target=j.mirror_target AND e.article_id=j.article_id AND e.mirror_event<j.mirror_event
       AND e.state IN ('queued','failed')) THEN 'waiting'
      ELSE j.state END AS state,
 CASE WHEN j.state='queued' AND j.next_attempt_at>now() THEN j.next_attempt_at END AS next_attempt_at
 FROM editorial_jobs j JOIN articles a ON a.id=j.article_id
 JOIN git_mirror_bindings b ON b.article_id=j.article_id AND b.target=j.mirror_target
 LEFT JOIN git_mirror_authors p ON p.issuer=($2::jsonb->>j.mirror_target) AND p.user_id=j.mirror_actor
 WHERE j.kind='mirror' AND $1::jsonb ? j.mirror_target AND ($3 OR a.author_id=$4)
 AND ($5::bigint=0 OR j.id<$5) ORDER BY j.id DESC LIMIT $6`, ids, s.mirrorIssuers(), u.Role == "admin", u.ID, before, page+1)
	if err != nil {
		return err
	}
	var last struct{ ID int64 }
	if len(items) > page {
		items = items[:page]
		if err = json.Unmarshal(items[page-1], &last); err != nil {
			return err
		}
	}
	return reply(w, object{"items": items, "before": last.ID, "connections": connections})
}

func (s *server) retryMirror(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	if id(r) < 1 {
		return bad
	}
	tag, err := s.pool.Exec(r.Context(), `WITH pending AS (
 UPDATE editorial_jobs j SET state='queued',attempts=0,error='',queued_at=now(),next_attempt_at=now(),lease_until=NULL
 FROM articles a WHERE j.id=$1 AND j.kind='mirror' AND j.state='failed' AND j.article_id=a.id
 AND a.git_source IS NULL AND $2::jsonb ? j.mirror_target
 AND (j.mirror_action IN ('Archive','Unpublish') OR a.status='published') RETURNING j.id)
 INSERT INTO job_outbox(job_id) SELECT id FROM pending`+reopenSend, id(r), s.mirrorIssuers())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return conflict
	}
	return ok(w, nil)
}

type reconcileItem struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Version   int    `json:"version"`
	Actor     int64  `json:"actor"`
	Path      string `json:"path"`
	Operation string `json:"operation"`
	Event     int64  `json:"event"`
}

// Preview a bounded page of local publications and known bindings only.
// Confirm by rebuilding the same page under article locks and comparing the
// destination, revisions and event numbers. Never enumerate remote files.
func (s *server) reconcileMirrors(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	var target string
	for key, m := range s.git.mirrors {
		if m.ID == r.PathValue("connection") {
			target = key
		}
	}
	if target == "" {
		return missing
	}
	after := number(r.URL.Query().Get("after"))
	if r.URL.Query().Has("after") && after < 1 {
		return bad
	}
	var in struct{ Preview string }
	apply := r.Method == "POST"
	if apply && (decode(r, &in) != nil || in.Preview == "") {
		return bad
	}
	dest := s.git.mirrors[target]
	ctx := r.Context()
	var result object
	stale := problem{409, "The preview changed. Review it again before queueing."}
	// Serialize changes to the same binding even when two administrators
	// confirm identical previews before either transaction has committed.
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		const page = 50
		query := `SELECT a.id,a.slug,
 CASE WHEN a.status='published' THEN a.version ELSE b.published_version END,
 CASE WHEN a.status='published' THEN r.editor_id ELSE $3 END,
 coalesce(b.path,$4||'/'||p.login||'/'||a.slug||'.md',''),
 CASE WHEN a.status='archived' THEN 'Archive' WHEN a.status='draft' THEN 'Unpublish'
      WHEN b.target IS NULL THEN 'Publish' ELSE 'Update' END,coalesce(b.event,0)
 FROM articles a JOIN article_revisions r ON r.article_id=a.id AND r.version=a.version
 LEFT JOIN git_mirror_bindings b ON b.article_id=a.id AND b.target=$1
 LEFT JOIN git_mirror_authors p ON p.user_id=r.editor_id AND p.issuer=$5
 WHERE a.git_source IS NULL AND a.id>$2
 AND (a.status='published' OR (b.path IS NOT NULL AND (b.owned OR b.expected_sha<>'')))
 AND NOT EXISTS(SELECT FROM editorial_jobs j WHERE j.mirror_target=$1 AND j.article_id=a.id
  AND j.mirror_event=b.event AND j.state IN ('queued','failed')
  AND ((a.status='published' AND j.version=a.version AND j.mirror_action IN ('Publish','Update'))
       OR (a.status<>'published' AND j.mirror_action IN ('Archive','Unpublish'))))
 ORDER BY a.id LIMIT $6`
		if apply {
			query += " FOR UPDATE OF a"
		}
		rows, err := tx.Query(ctx, query, target, after, u.ID, dest.Directory, dest.IdentityIssuer, page+1)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[reconcileItem])
		if err != nil {
			return err
		}
		var next int64
		if len(items) > page {
			items = items[:page]
			next = items[page-1].ID
		}
		raw, _ := json.Marshal(items)
		preview := digest(target + ":" + strconv.FormatInt(after, 10) + ":" + string(raw))
		if apply {
			if in.Preview != preview {
				return stale
			}
			for _, item := range items {
				if err = enqueueMirror(ctx, tx, target, item.ID, item.Version, item.Actor, item.Operation); err != nil {
					return err
				}
			}
		}
		result = object{"preview": preview, "items": items, "after": next, "queued": apply}
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "40001" {
		return stale
	}
	if err != nil {
		return err
	}
	return reply(w, result)
}
