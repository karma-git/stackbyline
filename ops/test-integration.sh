#!/usr/bin/env bash
# Called by task integration with a clean environment and fresh binaries.
set -euo pipefail
[[ $(docker context inspect --format '{{.Endpoints.docker.Host}}') == unix://* ]] ||
  { echo "Select a local Unix socket Docker context" >&2; exit 1; }
tmp=$(mktemp -d)
pg="" nats="" fixture="" server=""
stop_server() {
  if [[ -n "$server" ]]; then
    kill "$server" 2>/dev/null || true
    wait "$server" || true
    server=""
  fi
}
cleanup() {
  stop_server
  if [[ -n "$fixture" ]]; then kill "$fixture" 2>/dev/null || true; fi
  for id in "$pg" "$nats"; do
    if [[ -n "$id" ]]; then docker stop -t 5 "$id" >/dev/null || true; fi
  done
  rm -rf -- "$tmp"
}
trap cleanup EXIT
pg=$(docker run --rm -d -e POSTGRES_PASSWORD=integration -p 127.0.0.1::5432 postgres:18)
nats=$(docker run --rm -d -p 127.0.0.1::4222 nats:2-alpine -js -sd /data)
pg_addr=$(docker port "$pg" 5432)
nats_addr=$(docker port "$nats" 4222)
export TEST_DATABASE_URL="postgres://postgres:integration@$pg_addr/postgres?sslmode=disable"
export TEST_NATS_URL="nats://$nats_addr"
export STACKBYLINE_TEST_CLI="$PWD/bin/community"
for attempt in {1..60}; do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
  if [[ $attempt == 60 ]]; then echo "PostgreSQL did not start" >&2; exit 1; fi
  sleep 1
done
# make test also checks the CLI's JSON diagnostics and the VS Code extension.
ops/test-kafka.sh make test
node web/fixtures/reader.mjs
(cd web && node fixtures/showcase.mjs)

start_server() {
  local addr="127.0.0.1:$1"
  shift
  export TEST_ORIGIN="http://$addr"
  DATABASE_URL="$TEST_DATABASE_URL" bin/server --demo --media-dir="$tmp/media" \
    --base-url="$TEST_ORIGIN" --listen="$addr" "$@" 2>"$tmp/server.log" &
  server=$!
  # Never run write tests against a different service occupying this port.
  for attempt in {1..20}; do
    if grep -Fq "serving on $addr " "$tmp/server.log"; then break; fi
    if ! kill -0 "$server" 2>/dev/null || [[ $attempt == 20 ]]; then
      cat "$tmp/server.log" >&2
      exit 1
    fi
    sleep 1
  done
  curl --disable -fsS --retry 20 --retry-connrefused --retry-delay 1 "$TEST_ORIGIN/readyz"
  kill -0 "$server"
}

node web/fixtures/translation.mjs &
fixture=$!
start_server 35490 --enable-gravatar --enable-social --enable-endorsements \
  --enable-comments --enable-reader --enable-mcp --enable-translation \
  --nats-url="$TEST_NATS_URL" --translation-url=http://127.0.0.1:35493/v1/chat/completions \
  --translation-model=synthetic --translation-api-key=synthetic
kill -0 "$fixture"
RELAY_LOCAL_PILOT=true npm --prefix web test
stop_server

start_server 35496 --enable-manual-translation
TEST_MANUAL_TRANSLATION=1 npm --prefix web test -- translation.spec.ts
stop_server

start_server 35494 --enable-mcp
TEST_MINIMAL=1 npm --prefix web test -- minimal.spec.ts docs.spec.ts mcp.spec.ts
stop_server

node web/fixtures/brand-theme.mjs "$tmp/branding"
start_server 35495 --enable-social --brand-theme="$tmp/branding/theme.yaml" \
  --brand-logo="$tmp/branding/logo.svg" --brand-favicon="$tmp/branding/logo.svg"
TEST_BRAND_THEME=1 npm --prefix web test -- brand-theme.spec.ts
