// Package delivery transports durable job IDs. Application state, retries
// and idempotency belong to the database, not the queue.
package delivery

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type Broker interface {
	Publish(context.Context, int64) error
	Consume(context.Context, func(context.Context, int64) error) error
	Close()
}

const (
	streamName = "RELAY_JOBS"
	subject    = "relay.jobs"
	workerName = "relay-worker"
	retryDelay = 3 * time.Second
)

type broker struct {
	conn   *nats.Conn
	js     jetstream.JetStream
	worker jetstream.Consumer
}

// Connect is called by the background reconnect loop, never by HTTP handlers.
// Neither connection URLs nor raw broker errors (which may contain credentials)
// should reach application logs.
func Connect(ctx context.Context, url string) (Broker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(url) == "" {
		return nil, errors.New("NATS URL required")
	}
	conn, err := nats.Connect(url, nats.Name("relay"), nats.NoReconnect(), nats.Timeout(3*time.Second),
		nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}))
	if err != nil {
		return nil, errors.New("NATS connection failed")
	}
	b := &broker{conn: conn}
	if err = b.setup(ctx); err != nil {
		b.Close()
		return nil, errors.New("JetStream initialization failed")
	}
	return b, nil
}

func (b *broker) setup(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	js, err := jetstream.New(b.conn)
	if err != nil {
		return err
	}
	b.js = js
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name: streamName, Subjects: []string{subject},
		Storage: jetstream.FileStorage, Retention: jetstream.WorkQueuePolicy,
		// Reject new publishes when full, leaving them in the outbox.
		MaxBytes: 64 << 20, Discard: jetstream.DiscardNew,
	})
	if err != nil {
		return err
	}
	b.worker, err = stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable: workerName, AckPolicy: jetstream.AckExplicitPolicy,
		// Allow two minutes for provider retries plus the database commit and ack.
		AckWait: 3 * time.Minute, MaxDeliver: -1, MaxRequestBatch: 1,
	})
	return err
}

func (b *broker) Close() { b.conn.Close() }

// Publish waits for JetStream to confirm durable storage. A failed ack may
// still mean the ID was stored, so consumers must tolerate duplicate IDs.
func (b *broker) Publish(ctx context.Context, id int64) error {
	if id < 1 {
		return errors.New("invalid job ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ack, err := b.js.Publish(ctx, subject, []byte(strconv.FormatInt(id, 10)))
	if err != nil || ack.Stream != streamName {
		return errors.New("JetStream publish unconfirmed")
	}
	return nil
}

// Consume pulls one message at a time. A handler returns nil only after it
// commits the final outcome, including a permanent failure. Any infrastructure
// error leaves the message available to this or another worker.
func (b *broker) Consume(ctx context.Context, handle func(context.Context, int64) error) error {
	for ctx.Err() == nil {
		msg, err := b.worker.Next(jetstream.FetchContext(ctx))
		if errors.Is(err, nats.ErrTimeout) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("JetStream pull failed")
		}
		if err = b.process(ctx, msg, handle); err != nil {
			return errors.New("JetStream acknowledgement failed")
		}
	}
	return ctx.Err()
}

func (b *broker) process(ctx context.Context, msg jetstream.Msg, handle func(context.Context, int64) error) error {
	id, err := strconv.ParseInt(string(msg.Data()), 10, 64)
	if err != nil || id < 1 {
		return msg.Term()
	}
	if ctx.Err() != nil {
		return msg.NakWithDelay(retryDelay)
	}
	work, stop := context.WithTimeout(ctx, 150*time.Second)
	err = handle(work, id)
	stop()
	if err != nil {
		return msg.NakWithDelay(retryDelay)
	}
	// A clean shutdown can coincide with a successful commit.
	ack, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return msg.DoubleAck(ack)
}
