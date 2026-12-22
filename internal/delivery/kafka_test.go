package delivery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestJobIDs(t *testing.T) {
	for _, raw := range []string{"", "0", "01", "-1", "+1", " 12", "9\n", "9223372036854775808", "{1}"} {
		if _, ok := jobID([]byte(raw)); ok {
			t.Errorf("accepted malformed job ID %q", raw)
		}
	}
	if id, ok := jobID([]byte("9223372036854775807")); !ok || id != 9223372036854775807 {
		t.Fatal("bigint ID lost precision")
	}
}

func TestKafkaConfig(t *testing.T) {
	for _, addr := range []string{"broker:9093", "kafka-1.internal:443", "[::1]:9093", "127.0.0.1:1234"} {
		if !brokerAddress(addr) {
			t.Errorf("rejected %q", addr)
		}
	}
	for _, addr := range []string{"", ":9093", "a", "broker:0", "user:pass@k:9093", "http://host:90", "k:65536",
		"host name:9093", "a..b:9093", "-host:123", "[not-ip]:9093", "::1:9093", "x:tls", "x:9093/foo"} {
		if brokerAddress(addr) {
			t.Errorf("accepted %q", addr)
		}
	}
	cfg := KafkaConfig{Brokers: []string{"broker:9093"}, Topic: "my.jobs", ConsumerGroup: "workers"}
	opts, err := cfg.options()
	if err != nil {
		t.Fatal(err)
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if client.OptValue(kgo.RequiredAcks) != kgo.AllISRAcks() ||
		client.OptValue(kgo.DisableAutoCommit) != true || client.OptValue(kgo.BlockRebalanceOnPoll) != true {
		t.Fatal("unsafe Kafka acknowledgements")
	}
}

// ops/test-kafka.sh creates a private CA, a SCRAM user and a one-partition
// topic. Never point this test at a shared cluster.
func TestKafkaWire(t *testing.T) {
	addr := os.Getenv("TEST_KAFKA_ADDR")
	if addr == "" {
		t.Skip("run ops/test-kafka.sh")
	}
	ctx, stop := context.WithTimeout(t.Context(), 45*time.Second)
	defer stop()
	cfg := KafkaConfig{
		Brokers: []string{addr}, Topic: "wire", ConsumerGroup: "wire-workers",
		TLSCAFile: os.Getenv("TEST_KAFKA_CA"), SASLMechanism: "SCRAM-SHA-512",
		SASLUsername: "worker", SASLPasswordFile: os.Getenv("TEST_KAFKA_PASSWORD_FILE"),
	}
	wrong := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(wrong, []byte("secret-do-not-log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*KafkaConfig){
		func(c *KafkaConfig) { c.TLSCAFile = "" },
		func(c *KafkaConfig) { c.Brokers = []string{strings.Replace(addr, "127.0.0.1", "localhost", 1)} },
		func(c *KafkaConfig) { c.SASLPasswordFile = wrong },
	} {
		bad := cfg
		change(&bad)
		b, err := ConnectKafka(ctx, bad)
		if err == nil {
			b.Close()
			t.Fatal("accepted invalid TLS or SCRAM")
		}
		if strings.Contains(err.Error(), "secret-do-not-log") || strings.Contains(err.Error(), addr) {
			t.Fatal("connection error disclosed credentials or broker")
		}
	}
	connect := func() *kafkaBroker {
		t.Helper()
		b, err := ConnectKafka(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return b.(*kafkaBroker)
	}
	first := connect()
	if err := first.Publish(ctx, 0); err == nil {
		t.Fatal("accepted invalid ID")
	}
	const id = 9223372036854775806
	if err := first.Publish(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := first.Publish(ctx, id+1); err != nil {
		t.Fatal(err)
	}
	f := first.client.PollRecords(ctx, 1)
	records := f.Records()
	if f.Err() != nil || len(records) != 1 || string(records[0].Value) != "9223372036854775806" ||
		len(records[0].Key) != 0 || len(records[0].Headers) != 0 {
		t.Fatal("expected a bare decimal ID")
	}
	first.Close()
	// The first job fails to persist. A later offset must not be committed.
	cfg.SASLMechanism = "SCRAM-SHA-256"
	second := connect()
	var got int64
	err := second.Consume(ctx, func(_ context.Context, job int64) error {
		got = job
		return errors.New("database offline")
	})
	second.Close()
	if err == nil || got != id {
		t.Fatal("failed job was skipped", err, got)
	}
	third := connect()
	defer third.Close()
	read, cancel := context.WithCancel(ctx)
	defer cancel()
	var seen []int64
	_ = third.Consume(read, func(_ context.Context, job int64) error {
		seen = append(seen, job)
		if len(seen) == 2 {
			cancel()
		}
		return nil
	})
	if len(seen) != 2 || seen[0] != id || seen[1] != id+1 {
		t.Fatal("lost partition order on reassignment", seen)
	}
}
