package app

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/karma-git/stackbyline/internal/delivery"
	"github.com/karma-git/stackbyline/internal/document"
)

type translateFunc func(context.Context, document.Document) (document.Document, error)

func (f translateFunc) Translate(ctx context.Context, d document.Document) (document.Document, error) {
	return f(ctx, d)
}

type publishFunc func(context.Context, int64) error

func (f publishFunc) Publish(ctx context.Context, id int64) error { return f(ctx, id) }

type fullBroker struct {
	publishFunc
	consume func(context.Context, func(context.Context, int64) error) error
}

func (b fullBroker) Consume(ctx context.Context, handle func(context.Context, int64) error) error {
	return b.consume(ctx, handle)
}

func (fullBroker) Close() {}

func jobServer(t *testing.T) *server {
	t.Helper()
	s := &server{Config: Config{QueueDriver: "postgres", Media: t.TempDir(), Translator: &fakeTranslator{},
		Speech: &fakeSpeech{}, Voices: map[string]string{"ru": "voice1"}}, pool: testPool(t)}
	if _, err := s.pool.Exec(t.Context(), `INSERT INTO users(name,role) VALUES('Writer','author')`); err != nil {
		t.Fatal(err)
	}
	return s
}

func publishJob(t *testing.T, s *server) int64 {
	t.Helper()
	a, err := s.persist(t.Context(), 1, "", submission{Status: "published",
		Document: document.Document{Metadata: document.Metadata{Title: "Пример"}, Body: "Материал"}})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.pool.QueryRow(t.Context(), "SELECT id FROM editorial_jobs WHERE article_id=$1", a.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func jobSQL(t *testing.T, s *server, query string, args ...any) {
	t.Helper()
	if _, err := s.pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func checkJobs(t *testing.T, s *server, query string, args ...any) {
	t.Helper()
	var ok bool
	if err := s.pool.QueryRow(t.Context(), query, args...).Scan(&ok); err != nil || !ok {
		t.Fatalf("unexpected queue state (%v) for %s", err, query)
	}
}

func TestQueueTransactionRollback(t *testing.T) {
	s := jobServer(t)
	ctx := t.Context()
	jobSQL(t, s, "ALTER TABLE job_outbox ADD CONSTRAINT unavailable CHECK (false)")
	_, err := s.persist(ctx, 1, "", submission{Status: "published",
		Document: document.Document{Metadata: document.Metadata{Title: "Пример"}, Body: "Материал"}})
	if err == nil {
		t.Fatal("publication succeeded without a durable outbox")
	}
	checkJobs(t, s, `SELECT NOT EXISTS(SELECT FROM articles) AND NOT EXISTS(SELECT FROM article_revisions)
 AND NOT EXISTS(SELECT FROM editorial_jobs) AND NOT EXISTS(SELECT FROM job_outbox)`)
	jobSQL(t, s, "ALTER TABLE job_outbox DROP CONSTRAINT unavailable")
	id := publishJob(t, s)
	c, err := s.claimJob(ctx, id)
	if err != nil || c.id != id {
		t.Fatal("claim", err)
	}
	result, err := s.translate(ctx, c.job)
	if err != nil {
		t.Fatal(err)
	}
	// Fail after the state change and result insert, before commit.
	write := result.save
	failed := errors.New("commit interrupted")
	result.save = func(ctx context.Context, tx pgx.Tx) error {
		if err := write(ctx, tx); err != nil {
			return err
		}
		return failed
	}
	if err := s.finishJob(ctx, c, result); !errors.Is(err, failed) {
		t.Fatal("unexpected completion", err)
	}
	checkJobs(t, s, `SELECT state='queued' AND attempts=0 AND NOT EXISTS(SELECT FROM translations)
 FROM editorial_jobs WHERE id=$1`, id)
}

func TestQueueClaims(t *testing.T) {
	s := jobServer(t)
	ctx := t.Context()
	first, second := publishJob(t, s), publishJob(t, s)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT id FROM editorial_jobs WHERE id=$1 FOR UPDATE", first); err != nil {
		t.Fatal(err)
	}
	c, err := s.claimJob(ctx, 0)
	if err != nil || c.id != second {
		t.Fatal("did not skip locked job", err, c)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.processJob(ctx, second); err != nil || s.Translator.(*fakeTranslator).calls != 0 {
		t.Fatal("active lease was stolen", err)
	}
	if err = s.renewLease(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err = s.processJob(ctx, first); err != nil {
		t.Fatal(err)
	}
	jobSQL(t, s, "UPDATE editorial_jobs SET lease_until=now()-interval '1 second' WHERE id=$1", second)
	jobSQL(t, s, "UPDATE job_outbox SET sent_at=now()-interval '2 seconds' WHERE job_id=$1", second)
	if !errors.Is(s.renewLease(ctx, c), errLeaseLost) {
		t.Fatal("expired lease renewed")
	}
	if nextJob(t, s) != second {
		t.Fatal("missing redelivery after expiry")
	}
	replacement, err := s.claimJob(ctx, second)
	if err != nil || replacement.id != second || replacement.lease <= c.lease {
		t.Fatal("reclaim", err)
	}
	if err := s.finishJob(ctx, c, jobResult{failure: "stale"}); !errors.Is(err, errLeaseLost) {
		t.Fatal("late result accepted", err)
	}
	if err := s.executeJob(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	checkJobs(t, s, `SELECT expired_leases=1 AND completed_jobs=2 AND completion_seconds>0
 AND (SELECT count(*) FROM translations)=2 FROM job_queue_stats`)
}

func TestQueueLatePublishConfirmation(t *testing.T) {
	s := jobServer(t)
	ctx := t.Context()
	tr := s.Translator.(*fakeTranslator)
	tr.failure = context.DeadlineExceeded
	id := publishJob(t, s)
	// The message reaches a consumer before the dispatcher receives its ack.
	if sent, err := s.dispatch(ctx, publishFunc(s.processJob)); !sent || err != nil {
		t.Fatal("dispatch", err)
	}
	checkJobs(t, s, `SELECT sent_at IS NULL AND publishing_until IS NULL AND send_epoch>1
 FROM job_outbox WHERE job_id=$1`, id)
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now()+interval '1 hour' WHERE id=$1", id)
	jobSQL(t, s, "DELETE FROM job_outbox WHERE job_id=$1", id)
	tr.failure = nil
	runTwice(t, s, id)
	checkJobs(t, s, "SELECT count(*)=1 FROM job_outbox WHERE job_id=$1 AND sent_at IS NULL", id)
	if tr.calls != 1 {
		t.Fatal("early duplicate called the model")
	}
	if c, err := s.claimJob(ctx, 0); err != nil || c.id != 0 {
		t.Fatal("PostgreSQL ignored retry schedule", err)
	}
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", id)
	if nextJob(t, s) != id {
		t.Fatal("retry lost")
	}
	// A confirmed message aged out. Reconcile it without spending attempts.
	jobSQL(t, s, "UPDATE job_outbox SET sent_at=now()-interval '6 minutes' WHERE job_id=$1", id)
	if nextJob(t, s) != id {
		t.Fatal("expired message lost")
	}
	runTwice(t, s, id)
	checkJobs(t, s, `SELECT state='ready' AND attempts=2 FROM editorial_jobs WHERE id=$1`, id)
}

func TestQueueDrainsWhenPublishingFails(t *testing.T) {
	s := jobServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first := publishJob(t, s)
	if nextJob(t, s) != first {
		t.Fatal("missing initial delivery")
	}
	second := publishJob(t, s)
	s.runConnected(ctx, fullBroker{
		publishFunc: func(context.Context, int64) error { return errors.New("stream full") },
		consume: func(ctx context.Context, handle func(context.Context, int64) error) error {
			// Wait for the dispatcher's first failed publish before draining.
			for {
				var rejected bool
				if err := s.pool.QueryRow(ctx, "SELECT delivery_errors>0 FROM job_queue_stats").Scan(&rejected); err != nil {
					return err
				}
				if rejected {
					return handle(ctx, first)
				}
				time.Sleep(10 * time.Millisecond)
			}
		},
	})
	checkJobs(t, s, `SELECT state='ready' AND attempts=1 FROM editorial_jobs WHERE id=$1`, first)
	checkJobs(t, s, `SELECT state='queued' AND attempts=0 AND sent_at IS NULL AND publishing_until IS NULL
 FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id WHERE j.id=$1`, second)
}

func TestQueueSwitchWithPendingWork(t *testing.T) {
	s := jobServer(t)
	ctx := t.Context()
	switchSQL, err := os.ReadFile("../../ops/requeue-jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	ready := publishJob(t, s)
	runTwice(t, s, nextJob(t, s))
	tr := s.Translator.(*fakeTranslator)
	tr.failure = errors.New("permanent failure")
	failed := publishJob(t, s)
	runTwice(t, s, nextJob(t, s))
	tr.failure = context.DeadlineExceeded
	delayed := publishJob(t, s)
	if err := s.processJob(ctx, nextJob(t, s)); err != nil {
		t.Fatal(err)
	}
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now()+interval '1 hour' WHERE id=$1", delayed)
	tr.failure = nil
	pending := publishJob(t, s)
	if nextJob(t, s) != pending {
		t.Fatal("wrong pending ID")
	}
	jobSQL(t, s, "UPDATE job_outbox SET publishing_until=now()+interval '1 minute' WHERE job_id=$1", pending)
	if _, err := s.pool.Exec(ctx, string(switchSQL)); err == nil {
		t.Fatal("switched with an active dispatcher")
	}
	jobSQL(t, s, "UPDATE job_outbox SET publishing_until=NULL WHERE job_id=$1", pending)
	jobSQL(t, s, string(switchSQL))
	// A PostgreSQL worker takes a previously sent ID. Switching back opens
	// only the remaining delayed job and preserves its schedule and budget.
	c, err := s.claimJob(ctx, 0)
	if err != nil || c.id != pending {
		t.Fatal("switch to PostgreSQL", err, c)
	}
	if _, err := s.pool.Exec(ctx, string(switchSQL)); err == nil {
		t.Fatal("switched with an active worker")
	}
	if err := s.executeJob(ctx, c); err != nil {
		t.Fatal(err)
	}
	jobSQL(t, s, string(switchSQL))
	checkJobs(t, s, `SELECT count(*)=2 AND bool_and(sent_at IS NOT NULL AND send_epoch=2)
 FROM job_outbox WHERE job_id IN ($1,$2)`, ready, failed)
	checkJobs(t, s, `SELECT attempts=1 AND next_attempt_at>now() AND sent_at IS NULL
 FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id WHERE j.id=$1`, delayed)
	jobSQL(t, s, "UPDATE editorial_jobs SET next_attempt_at=now() WHERE id=$1", delayed)
	if nextJob(t, s) != delayed {
		t.Fatal("switch back lost the retry")
	}
	runTwice(t, s, delayed)
	checkJobs(t, s, `SELECT count(*)=3 AND sum(attempts)=4 FROM editorial_jobs WHERE state='ready'`)
	checkJobs(t, s, `SELECT state='failed' AND attempts=1 FROM editorial_jobs WHERE id=$1`, failed)
}

func TestQueueLeaseHeartbeat(t *testing.T) {
	s := jobServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	id := publishJob(t, s)
	started := make(chan struct{})
	s.Translator = translateFunc(func(ctx context.Context, d document.Document) (document.Document, error) {
		close(started)
		<-ctx.Done()
		return d, ctx.Err()
	})
	done := make(chan error, 1)
	go func() { done <- s.processJob(ctx, id) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal("job exited", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if n := s.pool.Stat().AcquiredConns(); n != 0 {
		t.Fatal("model call pinned a database connection", n)
	}
	jobSQL(t, s, "UPDATE editorial_jobs SET lease_until=now()-interval '1 second' WHERE id=$1", id)
	select {
	case err := <-done:
		if !errors.Is(err, errLeaseLost) {
			t.Fatal("lease loss did not cancel provider", err)
		}
	case <-ctx.Done():
		t.Fatal("provider still active")
	}
	checkJobs(t, s, "SELECT attempts=0 AND state='queued' FROM editorial_jobs WHERE id=$1", id)
}

func testKafka(t *testing.T, topic string) delivery.KafkaConfig {
	t.Helper()
	addr := os.Getenv("TEST_KAFKA_ADDR")
	if addr == "" {
		t.Skip("run ops/test-kafka.sh")
	}
	return delivery.KafkaConfig{Brokers: []string{addr}, Topic: topic, ConsumerGroup: topic + "-workers",
		TLSCAFile: os.Getenv("TEST_KAFKA_CA"), SASLMechanism: "SCRAM-SHA-512", SASLUsername: "worker",
		SASLPasswordFile: os.Getenv("TEST_KAFKA_PASSWORD_FILE")}
}

func TestKafkaRedeliveryAfterCommit(t *testing.T) {
	cfg := testKafka(t, "redelivery")
	s := jobServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	first, second := publishJob(t, s), publishJob(t, s)
	connect := func() delivery.Broker {
		t.Helper()
		b, err := delivery.ConnectKafka(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := connect()
	for range 2 {
		if sent, err := s.dispatch(ctx, b); !sent || err != nil {
			t.Fatal("dispatch", err)
		}
	}
	// Stop a group member after committing the translation but before its
	// offset. The next member commits the duplicate, then stops at ID two.
	read := func(b delivery.Broker, expected ...int64) {
		t.Helper()
		defer b.Close()
		run, stop := context.WithCancel(ctx)
		defer stop()
		err := b.Consume(run, func(work context.Context, id int64) error {
			if len(expected) == 0 || id != expected[0] {
				t.Fatalf("unexpected delivery %d, want %v", id, expected)
			}
			if err := s.processJob(work, id); err != nil {
				return err
			}
			expected = expected[1:]
			if len(expected) == 0 {
				stop()
			}
			return nil
		})
		if !errors.Is(err, context.Canceled) || len(expected) != 0 {
			t.Fatal("missing delivery", err, expected)
		}
	}
	read(b, first)
	read(connect(), first, second)
	read(connect(), second)
	if calls := s.Translator.(*fakeTranslator).calls; calls != 2 {
		t.Fatal("duplicate provider call", calls)
	}
	checkJobs(t, s, "SELECT count(*)=2 AND max(attempts)=1 FROM editorial_jobs WHERE state='ready'")
}

func TestPostgresWorkers(t *testing.T) {
	runQueueWorkers(t, Config{QueueDriver: "postgres"})
}

func TestNATSWorkers(t *testing.T) {
	url := os.Getenv("TEST_NATS_URL")
	if url == "" {
		t.Skip("requires a disposable JetStream server and go test -p=1")
	}
	runQueueWorkers(t, Config{QueueDriver: "nats", NATS: url})
}

func TestKafkaWorkers(t *testing.T) {
	runQueueWorkers(t, Config{QueueDriver: "kafka", Kafka: testKafka(t, "jobs")})
}

func runQueueWorkers(t *testing.T, cfg Config) {
	t.Helper()
	s := jobServer(t)
	ctx, stop := context.WithTimeout(t.Context(), 45*time.Second)
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }()
	var calls atomic.Int32
	s.Translator = translateFunc(func(ctx context.Context, d document.Document) (document.Document, error) {
		if calls.Add(1) == 1 {
			return d, context.DeadlineExceeded
		}
		return localEnglish{}.Translate(ctx, d)
	})
	s.QueueDriver, s.NATS, s.Kafka = cfg.QueueDriver, cfg.NATS, cfg.Kafka
	s.Process = "web"
	id := publishJob(t, s)
	// A separate web process never attempts a connection or claims work.
	RunJobs(ctx, s.Config, s.pool)
	if ctx.Err() != nil || calls.Load() != 0 {
		t.Fatal("web process started a worker")
	}
	var article int64
	if err := s.pool.QueryRow(ctx, "SELECT article_id FROM editorial_jobs WHERE id=$1", id).Scan(&article); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return enqueue(ctx, tx, job{Article: article, Version: 1, Kind: "speech", Lang: "ru", Profile: s.voiceProfile("ru")})
	}); err != nil {
		t.Fatal(err)
	}
	english, err := s.persist(ctx, 1, "", submission{Status: "published",
		Document: document.Document{Metadata: document.Metadata{Title: "TestEN1"}, Body: "An example with code"}})
	if err != nil {
		t.Fatal(err)
	}
	s.Process = "worker"
	for range 2 {
		wg.Go(func() { RunJobs(ctx, s.Config, s.pool) })
	}
	var passedSpeech bool
	for {
		var translated, spoken bool
		err := s.pool.QueryRow(ctx, "SELECT (SELECT count(*)=2 FROM translations),EXISTS(SELECT FROM speech_tracks)").Scan(&translated, &spoken)
		if err != nil {
			t.Fatal(err)
		}
		if spoken && !translated {
			passedSpeech = true
		}
		if spoken && translated {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("workers did not finish")
		case <-time.After(30 * time.Millisecond):
		}
	}
	stop()
	wg.Wait()
	if !passedSpeech || calls.Load() != 3 || s.Speech.(*fakeSpeech).calls != 1 {
		t.Fatal("retry blocked another job or work duplicated", passedSpeech, calls.Load())
	}
	checkJobs(t, s, `SELECT EXISTS(SELECT FROM translations WHERE article_id=$1 AND language='en')
 AND EXISTS(SELECT FROM translations WHERE article_id=$2 AND language='ru' AND title='Перевод1')`, article, english.ID)
	checkJobs(t, s, `SELECT count(*)=3 AND sum(attempts)=4 AND bool_and(lease_until IS NULL)
 FROM editorial_jobs WHERE state='ready'`)
	if cfg.QueueDriver == "postgres" {
		checkJobs(t, s, `SELECT bool_and(sent_at IS NULL AND send_epoch<=1) FROM job_outbox`)
	}
}
