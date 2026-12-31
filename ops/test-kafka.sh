#!/usr/bin/env bash
# One ephemeral KRaft broker. Only the TLS + SCRAM listener is published.
set -euo pipefail
: "${TEST_DATABASE_URL:?Set TEST_DATABASE_URL to an isolated PostgreSQL database}"
port="${TEST_KAFKA_PORT:-35497}"
tmp="$(mktemp -d)"
broker=""
cleanup() {
  if [[ -n "$broker" ]]; then docker stop -t 5 "$broker" >/dev/null || true; fi
  rm -rf -- "$tmp"
}
trap cleanup EXIT
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=localhost' \
  -addext 'subjectAltName=IP:127.0.0.1' -keyout "$tmp/key.pem" -out "$tmp/ca.pem" 2>/dev/null
openssl pkcs12 -export -in "$tmp/ca.pem" -inkey "$tmp/key.pem" \
  -out "$tmp/broker.p12" -passout pass:test-only
openssl rand -hex 18 > "$tmp/password"

cat > "$tmp/server.properties" <<EOF
process.roles=broker,controller
node.id=1
controller.quorum.voters=1@127.0.0.1:9091
controller.listener.names=CONTROLLER
inter.broker.listener.name=INTERNAL
listeners=CONTROLLER://127.0.0.1:9091,INTERNAL://127.0.0.1:9092,CLIENT://0.0.0.0:9093
advertised.listeners=INTERNAL://127.0.0.1:9092,CLIENT://127.0.0.1:$port
listener.security.protocol.map=CONTROLLER:PLAINTEXT,INTERNAL:PLAINTEXT,CLIENT:SASL_SSL
ssl.keystore.type=PKCS12
ssl.keystore.location=/fixture/broker.p12
ssl.keystore.password=test-only
ssl.key.password=test-only
sasl.enabled.mechanisms=SCRAM-SHA-512,SCRAM-SHA-256
listener.name.client.scram-sha-512.sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required;
listener.name.client.scram-sha-256.sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required;
auto.create.topics.enable=false
offsets.topic.replication.factor=1
offsets.topic.num.partitions=1
group.initial.rebalance.delay.ms=0
log.dirs=/tmp/kraft-logs
EOF
# The host UID may not own /opt/kafka, where Kafka writes JVM logs by default.
broker="$(docker run --rm -d --user "$(id -u):$(id -g)" -v "$tmp:/fixture:ro" \
  -e LOG_DIR=/tmp/kafka-logs \
  -p "127.0.0.1:$port:9093" --entrypoint /bin/bash apache/kafka:4.1.1 -ec '
  cd /opt/kafka
  creds="[name=worker,password=$(cat /fixture/password)]"
  bin/kafka-storage.sh format -t "$(bin/kafka-storage.sh random-uuid)" -c /fixture/server.properties \
    --add-scram "SCRAM-SHA-512=$creds" --add-scram "SCRAM-SHA-256=$creds"
  exec bin/kafka-server-start.sh /fixture/server.properties')"
for attempt in {1..60}; do
  if docker logs "$broker" 2>&1 | grep 'Kafka Server started' >/dev/null; then break; fi
  if [[ "$attempt" == 60 ]]; then docker logs "$broker" 2>&1 | tail -40; exit 1; fi
  sleep 1
done
for topic in wire jobs redelivery mirror; do
  docker exec "$broker" /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 \
    --create --topic "$topic" --partitions 1 --replication-factor 1
done
export TEST_KAFKA_ADDR="127.0.0.1:$port" TEST_KAFKA_CA="$tmp/ca.pem" TEST_KAFKA_PASSWORD_FILE="$tmp/password"
if [[ $# -eq 0 ]]; then
  set -- go test -race -count=1 -p=1 -run Kafka ./internal/delivery ./internal/app
fi
"$@"
