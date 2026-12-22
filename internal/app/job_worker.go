package app

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/karma-git/stackbyline/internal/delivery"
)

type publisher interface {
	Publish(context.Context, int64) error
}

// Reserve one send without holding a connection across the publish. Reconcile
// expired worker leases and receipts whose messages may have aged out. Compare
// sent_at to lease_until so an expired lease triggers only one immediate resend.
func (s *server) dispatch(ctx context.Context, b publisher) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var id, epoch int64
	err := s.pool.QueryRow(ctx, `WITH due AS (SELECT j.id,j.lease_until,j.next_attempt_at`+dueJobs+`),
 picked AS (SELECT o.job_id FROM job_outbox o JOIN due d ON d.id=o.job_id
 WHERE (o.publishing_until IS NULL OR o.publishing_until<=now())
 AND (o.sent_at IS NULL OR o.sent_at<=d.lease_until OR o.sent_at<=now()-interval '5 minutes')
 ORDER BY d.next_attempt_at,o.job_id LIMIT 1 FOR UPDATE OF o SKIP LOCKED)
 UPDATE job_outbox o SET send_epoch=send_epoch+1,sent_at=NULL,publishing_until=clock_timestamp()+interval '30 seconds'
 FROM picked p WHERE o.job_id=p.job_id RETURNING o.job_id,o.send_epoch`, s.jobOptions()).Scan(&id, &epoch)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A fast consumer can schedule a retry before Publish even returns. An
	// acknowledgement for an earlier epoch must never close that retry.
	publishErr := b.Publish(ctx, id)
	_, err = s.pool.Exec(ctx, `UPDATE job_outbox SET publishing_until=NULL,
 sent_at=CASE WHEN $3 THEN clock_timestamp() END WHERE job_id=$1 AND send_epoch=$2`,
		id, epoch, publishErr == nil)
	if publishErr != nil {
		return false, publishErr
	}
	return err == nil, err
}

func (s *server) processJob(ctx context.Context, id int64) error {
	if id < 1 {
		return errors.New("invalid job ID")
	}
	c, err := s.claimJob(ctx, id)
	if err != nil || c.id == 0 {
		return err
	}
	return s.executeJob(ctx, c)
}

func (s *server) executeJob(parent context.Context, c claim) error {
	ctx, timeout := context.WithTimeout(parent, 135*time.Second)
	defer timeout()
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(leaseDuration / 3)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				if err := s.renewLease(work, c); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()

	var result jobResult
	var err error
	switch c.Kind {
	case "mirror":
		result, err = s.mirrorJob(work, c)
	case "speech":
		result, err = s.synthesize(work, c.id, c.job)
	case "translation":
		result, err = s.translate(work, c.job)
	default:
		err = errors.New("unknown job kind")
	}
	close(stop)
	<-done
	if cause := context.Cause(work); cause != nil {
		return cause
	}
	if err != nil {
		return err
	}
	return s.finishJob(ctx, c, result)
}

// Poll the database directly for postgres, or the outbox for an external
// broker. Idle workers back off. A successful claim resets the delay.
func (s *server) poll(ctx context.Context, b publisher) error {
	const minimum = 100 * time.Millisecond
	delay := minimum
	for ctx.Err() == nil {
		var busy bool
		var err error
		if b != nil {
			busy, err = s.dispatch(ctx, b)
		} else {
			var c claim
			c, err = s.claimJob(ctx, 0)
			if err == nil && c.id != 0 {
				busy = true
				err = s.executeJob(ctx, c)
			}
		}
		if err != nil {
			return err
		}
		if busy {
			delay = minimum
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			delay = min(2*delay, time.Second)
		}
	}
	return ctx.Err()
}

// RunJobs only connects the selected driver. All HTTP writes end at the outbox.
func RunJobs(ctx context.Context, c Config, pool *pgxpool.Pool) {
	if !c.JobsEnabled() || c.Process == "web" {
		return
	}
	s := server{Config: c, pool: pool}
	for ctx.Err() == nil {
		var b delivery.Broker
		var err error
		switch c.QueueDriver {
		case "postgres":
			_ = s.poll(ctx, nil)
		case "nats":
			b, err = delivery.Connect(ctx, c.NATS)
		case "kafka":
			b, err = delivery.ConnectKafka(ctx, c.Kafka)
		default:
			log.Print("Invalid queue driver")
			return
		}
		if b != nil && err == nil {
			s.runConnected(ctx, b)
			b.Close()
		}
		s.deliveryBackoff(ctx, "worker")
	}
}

func (s *server) deliveryBackoff(ctx context.Context, stage string) {
	if ctx.Err() != nil {
		return
	}
	// Avoid printing raw broker or provider errors, including credentials.
	log.Printf("Job %s interrupted (%s). Retrying in 5s.", stage, s.QueueDriver)
	update, cancel := context.WithTimeout(ctx, 3*time.Second)
	_, _ = s.pool.Exec(update, "UPDATE job_queue_stats SET delivery_errors=delivery_errors+1")
	cancel()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
	}
}

func (s *server) runConnected(parent context.Context, b delivery.Broker) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A full stream can reject new publishes. Keep draining existing
		// messages and let an in-flight provider call finish in that case.
		for ctx.Err() == nil {
			_ = s.poll(ctx, b)
			s.deliveryBackoff(ctx, "dispatcher")
		}
	}()
	_ = b.Consume(ctx, s.processJob)
	cancel()
	<-done
}
