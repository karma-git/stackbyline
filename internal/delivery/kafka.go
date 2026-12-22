package delivery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// KafkaConfig keeps file paths instead of credentials in the application config.
type KafkaConfig struct {
	Brokers                                       []string
	Topic, ConsumerGroup, TLSCAFile               string
	SASLMechanism, SASLUsername, SASLPasswordFile string
}

var (
	topicName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)
	hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

func brokerAddress(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Is6() == strings.HasPrefix(addr, "[")
	}
	host = strings.TrimSuffix(host, ".")
	if strings.HasPrefix(addr, "[") || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func readKafkaFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) == 0 || len(data) > limit {
		return nil, errors.New("invalid Kafka credential file")
	}
	return data, nil
}

// Validate checks local inputs without starting a Kafka client or looking up hosts.
func (c KafkaConfig) Validate() error {
	_, err := c.options()
	return err
}

func (c KafkaConfig) options() ([]kgo.Opt, error) {
	if len(c.Brokers) == 0 {
		return nil, errors.New("QUEUE_DRIVER=kafka requires KAFKA_BROKERS")
	}
	for _, addr := range c.Brokers {
		if !brokerAddress(addr) {
			return nil, errors.New("KAFKA_BROKERS must contain host:port addresses")
		}
	}
	if !topicName.MatchString(c.Topic) || c.Topic == "." || c.Topic == ".." {
		return nil, errors.New("set a valid KAFKA_TOPIC")
	}
	if c.ConsumerGroup == "" || strings.IndexFunc(c.ConsumerGroup, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0 {
		return nil, errors.New("set a valid KAFKA_CONSUMER_GROUP")
	}

	// franz-go derives ServerName from each broker, including discovered brokers.
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.TLSCAFile != "" {
		pem, err := readKafkaFile(c.TLSCAFile)
		if err != nil {
			return nil, errors.New("cannot read KAFKA_TLS_CA_FILE")
		}
		roots, err := x509.SystemCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("cannot load KAFKA_TLS_CA_FILE")
		}
		tlsConfig.RootCAs = roots
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(c.Brokers...), kgo.DialTLSConfig(tlsConfig), kgo.DialTimeout(3 * time.Second),
		kgo.RequiredAcks(kgo.AllISRAcks()), kgo.ProduceRequestTimeout(5 * time.Second),
		kgo.RecordDeliveryTimeout(10 * time.Second), kgo.DisableClientMetrics(),
		kgo.ConsumeTopics(c.Topic), kgo.ConsumerGroup(c.ConsumerGroup),
		kgo.DisableAutoCommit(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.BlockRebalanceOnPoll(), kgo.RebalanceTimeout(3 * time.Minute),
	}
	if c.SASLMechanism == "" && c.SASLUsername == "" && c.SASLPasswordFile == "" {
		return opts, nil
	}
	if strings.TrimSpace(c.SASLUsername) == "" || c.SASLPasswordFile == "" ||
		(c.SASLMechanism != "SCRAM-SHA-256" && c.SASLMechanism != "SCRAM-SHA-512") {
		return nil, errors.New("set KAFKA_SASL_MECHANISM (SCRAM-SHA-256 or SCRAM-SHA-512), KAFKA_SASL_USERNAME and KAFKA_SASL_PASSWORD_FILE together")
	}
	data, err := readKafkaFile(c.SASLPasswordFile)
	password := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if err != nil || password == "" || strings.ContainsAny(password, "\x00\r\n") {
		return nil, errors.New("KAFKA_SASL_PASSWORD_FILE must contain a password on one line")
	}
	auth := scram.Auth{User: c.SASLUsername, Pass: password}
	if c.SASLMechanism == "SCRAM-SHA-256" {
		return append(opts, kgo.SASL(auth.AsSha256Mechanism())), nil
	}
	return append(opts, kgo.SASL(auth.AsSha512Mechanism())), nil
}

type kafkaBroker struct {
	client *kgo.Client
	topic  string
}

func ConnectKafka(ctx context.Context, cfg KafkaConfig) (Broker, error) {
	opts, err := cfg.options()
	if err != nil {
		return nil, err
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, errors.New("invalid Kafka configuration")
	}
	ping, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if client.Ping(ping) != nil {
		client.Close()
		return nil, errors.New("Kafka connection failed")
	}
	return &kafkaBroker{client: client, topic: cfg.Topic}, nil
}

func (b *kafkaBroker) Close() {
	b.client.CloseAllowingRebalance()
}

func (b *kafkaBroker) Publish(ctx context.Context, id int64) error {
	if id < 1 {
		return errors.New("invalid job ID")
	}
	// An in-flight idempotent produce may outlive its context. Bound the
	// dispatcher's wait and let the outbox recover an uncertain acknowledgement.
	result := make(chan error, 1)
	record := &kgo.Record{Topic: b.topic, Value: []byte(strconv.FormatInt(id, 10))}
	b.client.Produce(ctx, record, func(_ *kgo.Record, err error) { result <- err })
	select {
	case err := <-result:
		if err != nil {
			return errors.New("Kafka publish unconfirmed")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *kafkaBroker) Consume(ctx context.Context, handle func(context.Context, int64) error) error {
	for ctx.Err() == nil {
		// Hold partition ownership for one bounded job. On any failure leave
		// the group and restart at the last committed offset, never poll past it.
		fetches := b.client.PollRecords(ctx, 1)
		err := b.process(ctx, fetches, handle)
		b.client.AllowRebalance()
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (b *kafkaBroker) process(ctx context.Context, fetches kgo.Fetches, handle func(context.Context, int64) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if fetches.Err() != nil {
		return errors.New("Kafka fetch failed")
	}
	for _, record := range fetches.Records() {
		// Discard malformed records just like a terminated JetStream message.
		if id, ok := jobID(record.Value); ok {
			work, cancel := context.WithTimeout(ctx, 150*time.Second)
			err := handle(work, id)
			cancel()
			if err != nil {
				return errors.New("Kafka job not committed")
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ack, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := b.client.CommitRecords(ack, record)
		cancel()
		if err != nil {
			return errors.New("Kafka offset not committed")
		}
	}
	return nil
}
