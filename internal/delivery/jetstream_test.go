package delivery

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

func TestConnectionErrors(t *testing.T) {
	for _, url := range []string{"", "nats://fake:secret@localhost:invalid"} {
		if _, err := Connect(t.Context(), url); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("expected a safe configuration error")
		}
	}
}

// Use only an isolated, empty JetStream server dedicated to this test.
// TEST_NATS_URL=nats://127.0.0.1:35492 go test -count=1 ./internal/delivery
func TestJetStreamRedelivery(t *testing.T) {
	url := os.Getenv("TEST_NATS_URL")
	if url == "" {
		t.Skip("set TEST_NATS_URL to a disposable JetStream server")
	}
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	connect := func() *broker {
		t.Helper()
		b, err := Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(b.Close)
		return b.(*broker)
	}
	first := connect()
	stream, err := first.js.Stream(ctx, streamName)
	if err != nil {
		t.Fatal("stream missing")
	}
	info := stream.CachedInfo()
	if info.State.Msgs != 0 || info.State.Consumers != 1 || info.Config.Storage != jetstream.FileStorage || info.Config.Retention != jetstream.WorkQueuePolicy {
		t.Fatal("expected one durable consumer on an empty file-backed work queue")
	}
	if cfg := first.worker.CachedInfo().Config; cfg.Durable != workerName || cfg.AckWait <= 2*time.Minute || cfg.MaxDeliver != -1 {
		t.Fatal("worker may drop or redeliver slow jobs")
	}
	if err = first.Publish(ctx, 0); err == nil {
		t.Fatal("invalid ID accepted")
	}
	const job = 1234567890123456
	if err = first.Publish(ctx, job); err != nil {
		t.Fatal(err)
	}
	raw, err := stream.GetLastMsgForSubject(ctx, subject)
	if err != nil || string(raw.Data) != "1234567890123456" {
		t.Fatal("expected only the decimal job ID")
	}

	// The first worker fails before its commit and shuts down. Its replacement
	// must receive the same message without another Publish.
	runOnce := func(b *broker, result error) {
		t.Helper()
		run, cancel := context.WithCancel(ctx)
		defer cancel()
		err := b.Consume(run, func(_ context.Context, id int64) error {
			cancel()
			if id != job {
				t.Fatalf("unexpected ID %d", id)
			}
			return result
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	started := time.Now()
	runOnce(first, errors.New("database unavailable"))
	first.Close()
	if err = first.Publish(ctx, job); err == nil {
		t.Fatal("closed connection confirmed publish")
	}
	second := connect()
	runOnce(second, nil)
	if time.Since(started) < retryDelay/2 {
		t.Fatal("redelivered without delay")
	}
	status, err := second.worker.Info(ctx)
	if err != nil || status.NumAckPending != 0 || status.NumPending != 0 {
		t.Fatal("committed message still pending")
	}
}
