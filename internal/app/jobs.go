package app

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

type job struct {
	Article             int64
	Version             int
	Kind, Lang, Profile string
	TranslationID       int64 // only narration of an approved translation
}

type claim struct {
	job
	id, lease int64
	attempts  int
}

const reopenSend = ` ON CONFLICT(job_id) DO UPDATE SET
 sent_at=NULL,publishing_until=NULL,send_epoch=job_outbox.send_epoch+1`

// Creating a job and making it visible to the dispatcher share the caller's transaction.
func enqueue(ctx context.Context, tx pgx.Tx, j job) error {
	// Only manual retries of a committed failure need an update.
	var active bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM editorial_jobs
 WHERE article_id=$1 AND version=$2 AND kind=$3 AND lang=$4 AND profile=$5
 AND translation_id IS NOT DISTINCT FROM nullif($6::bigint,0) AND state<>'failed')`,
		j.Article, j.Version, j.Kind, j.Lang, j.Profile, j.TranslationID).Scan(&active)
	if err != nil || active {
		return err
	}
	_, err = tx.Exec(ctx, `WITH pending AS (
 INSERT INTO editorial_jobs(article_id,version,kind,lang,profile,translation_id) VALUES ($1,$2,$3,$4,$5,nullif($6::bigint,0))
 ON CONFLICT(article_id,version,kind,lang,profile,translation_id) WHERE kind<>'mirror' DO UPDATE SET
 state='queued',attempts=0,error='',queued_at=now(),next_attempt_at=now(),lease_until=NULL
 WHERE editorial_jobs.state='failed' RETURNING id)
 INSERT INTO job_outbox(job_id) SELECT id FROM pending`+reopenSend,
		j.Article, j.Version, j.Kind, j.Lang, j.Profile, j.TranslationID)
	return err
}

// Use the same feature and source gates for delivery, claims and monitoring.
const runnableJobs = ` FROM editorial_jobs j JOIN articles a ON a.id=j.article_id
 WHERE j.state='queued' AND (a.git_source IS NULL OR a.git_source->>'source'=ANY(@sources::text[]))
 AND ((j.kind='translation' AND @translation)
   OR (j.kind='speech' AND @speech AND (j.translation_id IS NULL OR @translated_audio))
   OR (j.kind='mirror' AND ` + runnableMirror + `)) `

const available = ` (j.lease_until IS NULL OR j.lease_until<=now()) `
const dueJobs = runnableJobs + ` AND j.next_attempt_at<=now() AND ` + available

func (c Config) jobOptions() pgx.NamedArgs {
	var sources []string
	if c.git != nil {
		for _, connection := range c.git.connections {
			sources = append(sources, connection.Source())
		}
	}
	return pgx.NamedArgs{"sources": sources, "translation": c.Translator != nil, "translated_audio": c.translationsEnabled(),
		"speech": c.Speech != nil, "mirrors": c.mirrorIssuers()}
}

const rearm = `INSERT INTO job_outbox(job_id) SELECT j.id FROM editorial_jobs j
 WHERE j.id=$1 AND j.state='queued' AND ` + available + reopenSend
const leaseDuration = 30 * time.Second

// With a broker we must inspect the requested ID, even if another transaction
// is changing it. PostgreSQL workers can skip locked rows and take any due ID.
func (s *server) claimJob(ctx context.Context, id int64) (claim, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	opts := s.jobOptions()
	opts["duration"] = leaseDuration
	pick := ` ORDER BY j.next_attempt_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED`
	if id != 0 {
		opts["id"] = id
		pick = ` AND j.id=@id FOR UPDATE OF j`
	}
	var c claim
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var expired bool
		err := tx.QueryRow(ctx, `WITH picked AS (SELECT j.id,j.lease_until IS NOT NULL AS expired`+dueJobs+pick+`)
 UPDATE editorial_jobs j SET lease_id=j.lease_id+1,lease_until=clock_timestamp()+@duration::interval
 FROM picked p WHERE j.id=p.id
 RETURNING j.id,j.lease_id,j.article_id,j.version,j.kind,j.lang,j.profile,coalesce(j.translation_id,0),j.attempts,p.expired`, opts).
			Scan(&c.id, &c.lease, &c.Article, &c.Version, &c.Kind, &c.Lang, &c.Profile, &c.TranslationID, &c.attempts, &expired)
		if err == pgx.ErrNoRows {
			if id == 0 {
				return nil
			}
			// A paused or early delivery must stay recoverable before we ack.
			// Active leases already have a recovery deadline.
			_, err = tx.Exec(ctx, rearm, id)
			return err
		}
		if err == nil && expired {
			_, err = tx.Exec(ctx, `UPDATE job_queue_stats SET expired_leases=expired_leases+1`)
		}
		return err
	})
	return c, err
}

var errLeaseLost = errors.New("job lease lost")

const ownedLease = ` WHERE id=$1 AND lease_id=$2 AND state='queued' AND lease_until>clock_timestamp()`

func (s *server) renewLease(ctx context.Context, c claim) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `UPDATE editorial_jobs SET lease_until=clock_timestamp()+$3::interval`+ownedLease, c.id, c.lease, leaseDuration)
	if err == nil && tag.RowsAffected() == 0 {
		return errLeaseLost
	}
	return err
}

// Providers return a short database write to be fenced by the lease. No
// transaction or pool connection is held across Git, model or storage I/O.
type jobResult struct {
	failure string
	retry   bool
	save    func(context.Context, pgx.Tx) error
}

func (s *server) finishJob(ctx context.Context, c claim, result jobResult) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, failure := "ready", result.failure
	delay := 3 * time.Second
	if failure != "" {
		state = "failed"
		if c.Kind == "mirror" && result.retry && c.attempts+1 < 6 {
			// Keep the safe reason visible while waiting. Independent jitter
			// prevents a whole installation retrying at the same instant.
			state = "queued"
			delay <<= c.attempts
			delay += rand.N(delay / 2)
		} else if c.Kind != "mirror" && result.retry && c.attempts+1 < 3 {
			state, failure = "queued", ""
		}
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var elapsed float64
		err := tx.QueryRow(ctx, `UPDATE editorial_jobs SET state=$3,attempts=attempts+1,error=$4,lease_until=NULL,
 next_attempt_at=CASE WHEN $3='queued' THEN clock_timestamp()+$5::interval ELSE next_attempt_at END`+ownedLease+`
 RETURNING extract(epoch FROM clock_timestamp()-queued_at)`, c.id, c.lease, state, failure, delay).Scan(&elapsed)
		if err == pgx.ErrNoRows {
			return errLeaseLost
		}
		if err != nil {
			return err
		}
		switch state {
		case "queued":
			_, err = tx.Exec(ctx, rearm, c.id)
		case "ready":
			if err = result.save(ctx, tx); err == nil {
				_, err = tx.Exec(ctx, `UPDATE job_queue_stats SET completed_jobs=completed_jobs+1,
 completion_seconds=completion_seconds+$1`, elapsed)
			}
		}
		return err
	})
}

func (s *server) translate(ctx context.Context, j job) (jobResult, error) {
	var rev revision
	if err := s.pool.QueryRow(ctx, "SELECT document FROM article_revisions WHERE article_id=$1 AND version=$2", j.Article, j.Version).Scan(&rev); err != nil {
		return jobResult{}, err
	}
	d := rev.Document
	if rev.Git != nil {
		body, err := s.gitBody(ctx, rev.Git)
		if err != nil {
			return jobResult{failure: "Git source unavailable.", retry: true}, nil
		}
		d.Body = body
	}
	// The persisted target fixes the direction, including for jobs queued
	// before a software upgrade or a change to the original.
	d.Language = translation.Target(j.Lang)
	if d.Language == "" {
		return jobResult{failure: "Unsupported translation language."}, nil
	}
	request, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	result, err := s.Translator.Translate(request, d)
	if err != nil {
		return jobResult{failure: "Translation provider failed. Check the configuration or retry.",
			retry: translation.Retryable(err) || errors.Is(err, context.DeadlineExceeded)}, nil
	}
	if result.Normalize(true) != nil {
		return jobResult{failure: "Invalid translated document. Check the source and retry."}, nil
	}
	html, err := document.RenderTranslation(d.Body, result.Body)
	if err != nil {
		return jobResult{failure: "Could not render translation."}, nil
	}
	return jobResult{save: func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO translations(article_id,version,language,title,description,body_md,body_html)
 SELECT $1,$2,$3,$4,$5,$6,$7 WHERE NOT EXISTS (
 SELECT FROM translations WHERE article_id=$1 AND version=$2 AND language=$3)`,
			j.Article, j.Version, j.Lang, result.Title, result.Description, result.Body, html)
		return err
	}}, nil
}

func (s *server) jobMetrics(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	var metrics object
	err := s.pool.QueryRow(r.Context(), `WITH pending AS (
 SELECT coalesce(extract(epoch FROM now()-min(j.queued_at)),0) AS oldest_pending_seconds,
 count(*) FILTER (WHERE j.next_attempt_at<=now() AND `+available+`) AS due_jobs,
 count(*) FILTER (WHERE j.next_attempt_at<=now()-interval '5 minutes' AND `+available+`) AS overdue_jobs,
 count(*) FILTER (WHERE j.lease_until>now()) AS running_jobs`+runnableJobs+`)
 SELECT to_jsonb(pending) || jsonb_build_object('expired_leases_total',expired_leases,
 'delivery_errors_total',delivery_errors,'completed_jobs_total',completed_jobs,
 'completion_seconds_total',completion_seconds) FROM pending CROSS JOIN job_queue_stats`, s.jobOptions()).Scan(&metrics)
	if err != nil {
		return err
	}
	return reply(w, metrics)
}
