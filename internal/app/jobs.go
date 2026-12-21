package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/delivery"
	"github.com/karma-git/stackbyline/internal/document"
	"github.com/karma-git/stackbyline/internal/store/db"
	"github.com/karma-git/stackbyline/internal/translation"
)

type job struct {
	Article             int64
	Version             int
	Kind, Lang, Profile string
}

// Creating a job and making it visible to the dispatcher share the caller's transaction.
func enqueue(ctx context.Context, tx pgx.Tx, j job) error {
	// Do not wait on a queued job locked by a slow model while holding the
	// article lock. Only retries of a committed failure need a write.
	var active bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM editorial_jobs
 WHERE article_id=$1 AND version=$2 AND kind=$3 AND lang=$4 AND profile=$5 AND state<>'failed')`,
		j.Article, j.Version, j.Kind, j.Lang, j.Profile).Scan(&active)
	if err != nil || active {
		return err
	}
	_, err = tx.Exec(ctx, `WITH pending AS (
 INSERT INTO editorial_jobs(article_id,version,kind,lang,profile) VALUES ($1,$2,$3,$4,$5)
 ON CONFLICT(article_id,version,kind,lang,profile) DO UPDATE SET
 state='queued',attempts=0,error='',queued_at=now() WHERE editorial_jobs.state='failed'
 RETURNING id)
 INSERT INTO job_outbox(job_id) SELECT id FROM pending
 ON CONFLICT(job_id) DO UPDATE SET sent_at=NULL`, j.Article, j.Version, j.Kind, j.Lang, j.Profile)
	return err
}

type publisher interface {
	Publish(context.Context, int64) error
}

// A disabled provider must not monopolize the front of the outbox or
// consume attempts. Jobs which need a disabled Git source also stay queued.
const runnableJobs = ` FROM editorial_jobs j JOIN articles a ON a.id=j.article_id
 WHERE j.state='queued' AND (a.git_source IS NULL OR a.git_source->>'source'=ANY(@sources::text[]))
 AND ((j.kind='translation' AND @translation)
   OR (j.kind='speech' AND @speech AND (j.lang='ru' OR @translation))) `

func (c Config) jobOptions() pgx.NamedArgs {
	var sources []string
	if c.git != nil {
		for _, connection := range c.git.connections {
			sources = append(sources, connection.Source())
		}
	}
	return pgx.NamedArgs{"sources": sources, "translation": c.Translator != nil, "speech": c.Speech != nil}
}

func (s *server) dispatch(ctx context.Context, b publisher) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var sent bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT job_id FROM job_outbox WHERE sent_at IS NULL
 AND job_id IN (SELECT j.id`+runnableJobs+`)
 ORDER BY job_id LIMIT 1 FOR UPDATE SKIP LOCKED`, s.jobOptions()).Scan(&id)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if err = b.Publish(ctx, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE job_outbox SET sent_at=now() WHERE job_id=$1", id)
		sent = err == nil
		return err
	})
	return sent, err
}

var errDeferred = errors.New("job deferred")

// Hold only the job lock across the bounded provider call. Readers never need
// this lock. A lost connection rolls back both the result and completion flag.
func (s *server) processJob(ctx context.Context, id int64) error {
	ctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	var retry bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var j job
		var attempts int
		opts := s.jobOptions()
		opts["id"] = id
		err := tx.QueryRow(ctx, `SELECT j.article_id,j.version,j.kind,j.lang,j.profile,j.attempts`+runnableJobs+`
 AND j.id=@id FOR UPDATE OF j`, opts).Scan(&j.Article, &j.Version, &j.Kind, &j.Lang, &j.Profile, &attempts)
		if err == pgx.ErrNoRows {
			// A delivery from before a restart can already be in JetStream.
			// Re-arm the durable outbox before acknowledging a paused job.
			// Completed duplicates and unknown IDs need no action.
			_, err = tx.Exec(ctx, `UPDATE job_outbox SET sent_at=NULL
 WHERE job_id=$1 AND EXISTS (SELECT FROM editorial_jobs WHERE id=$1 AND state='queued')`, id)
			return err
		}
		if err != nil {
			return err
		}
		var failure string
		switch j.Kind {
		case "speech":
			if s.Speech == nil {
				return errDeferred
			}
			failure, retry, err = s.synthesize(ctx, tx, id, j)
		case "translation":
			if s.Translator == nil {
				return errDeferred
			}
			failure, retry, err = s.translate(ctx, tx, j)
		default:
			return errDeferred
		}
		if err != nil {
			return err
		}
		state := "ready"
		if failure != "" {
			retry = retry && attempts+1 < 3
			state = "failed"
			if retry {
				state = "queued"
				failure = ""
			}
		}
		_, err = tx.Exec(ctx, `UPDATE editorial_jobs SET state=$2,attempts=attempts+1,error=$3 WHERE id=$1`, id, state, failure)
		return err
	})
	if err != nil {
		return err
	}
	if retry {
		return errDeferred
	}
	return nil
}

func (s *server) translate(ctx context.Context, tx pgx.Tx, j job) (string, bool, error) {
	var rev revision
	if err := tx.QueryRow(ctx, "SELECT document FROM article_revisions WHERE article_id=$1 AND version=$2", j.Article, j.Version).Scan(&rev); err != nil {
		return "", false, err
	}
	d := rev.Document
	if rev.Git != nil {
		body, err := s.gitBody(ctx, rev.Git)
		if err != nil {
			return "Git source unavailable.", true, nil
		}
		d.Body = body
	}
	request, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	en, err := s.Translator.Translate(request, d)
	if err != nil {
		return "Translation provider failed. Check the configuration or retry.", translation.Retryable(err) || errors.Is(err, context.DeadlineExceeded), nil
	}
	if en.Normalize(true) != nil {
		return "Invalid translated document. Check the source and retry.", false, nil
	}
	html, err := document.Render(en.Body)
	if err != nil {
		return "Could not render translation.", false, nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO translations(article_id,version,title,description,body_md,body_html)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, j.Article, j.Version, en.Title, en.Description, en.Body, html)
	return "", false, err
}

func (s *server) jobMetrics(w http.ResponseWriter, r *http.Request, u db.User) error {
	if u.Role != "admin" {
		return forbidden
	}
	var seconds float64
	if err := s.pool.QueryRow(r.Context(), `SELECT COALESCE(extract(epoch FROM now()-min(j.queued_at)),0)`+runnableJobs, s.jobOptions()).Scan(&seconds); err != nil {
		return err
	}
	return reply(w, object{"oldest_pending_seconds": seconds})
}

// The web process never waits for a broker connection.
func RunJobs(ctx context.Context, c Config, pool *pgxpool.Pool) {
	if c.Translator == nil && c.Speech == nil {
		return
	}
	s := server{Config: c, pool: pool}
	for ctx.Err() == nil {
		b, err := delivery.Connect(ctx, c.NATS)
		if err == nil {
			s.runConnected(ctx, b)
			b.Close()
		}
		if ctx.Err() == nil {
			log.Print("Job broker unavailable. Retrying in 5s.")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
func (s *server) runConnected(parent context.Context, b delivery.Broker) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			sent, err := s.dispatch(ctx, b)
			if err != nil {
				cancel()
				return
			}
			if !sent {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}
	}()
	_ = b.Consume(ctx, s.processJob)
	cancel()
	<-done
}
