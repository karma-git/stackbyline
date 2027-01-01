#!/usr/bin/env bash
# Run from the repository root. Use only a local Docker daemon and demo data.
set -euo pipefail
port=${1:-38132}
[[ $port =~ ^[1-9][0-9]{3,4}$ && $port -le 65535 ]] || { echo "Choose a port from 1000 to 65535" >&2; exit 1; }
for tool in docker curl jq; do command -v "$tool" >/dev/null || { echo "Install $tool first" >&2; exit 1; }; done
origin="http://127.0.0.1:$port"
# Compose forwards many optional integrations from the shell. Start clean.
local_docker() { env -i HOME="$HOME" PATH="$PATH" PORT="$port" BASE_URL="$origin" docker "$@"; }
[[ $(local_docker context inspect --format '{{.Endpoints.docker.Host}}') == unix://* ]] ||
  { echo "Select a local Unix socket Docker context" >&2; exit 1; }
local_docker compose version
work=$(mktemp -d)
project="stackbyline-$(basename "$work" | tr -cd '[:alnum:]' | tr '[:upper:]' '[:lower:]')"
demo() { local_docker compose -p "$project" -f compose.yaml --env-file demo.env "$@"; }
request() { curl --disable --noproxy '*' -fsS --max-time 10 "$@"; }
sign_in() {
  request -c "$work/session" -H 'X-Community: 1' --json "{\"subject\":\"$1\"}" "$origin/api/demo" >/dev/null
}
cleanup() {
  rm -f "$work/session"
  rmdir "$work"
  demo down --volumes --rmi local
}
trap cleanup EXIT
echo "Disposable Compose project: $project"
demo up --build -d
request --retry 30 --retry-all-errors --retry-delay 1 "$origin/readyz"
sign_in maya
title="Is the new server ready?"
slug=$(
  jq -n --rawfile body docs/sample.md --arg title "$title" \
    '{title:$title, body:$body, language:"en", tags:["ops","postgresql"], status:"published", version:0}' |
    request -b "$work/session" -H 'X-Community: 1' --json @- "$origin/api/articles" |
    jq -er .slug
)
sign_in sam
request -b "$work/session" "$origin/api/reader" |
  jq -e --arg slug "$slug" 'any(.items[]; .id == $slug)' >/dev/null
request -b "$work/session" "$origin/api/reader/$slug" |
  jq -e --arg title "$title" '.title == $title and (.html | contains("Try it locally"))' >/dev/null
request -b "$work/session" "$origin/article/$slug" >/dev/null
printf '\nReader verified: %s/article/%s\n' "$origin" "$slug"
echo "Choose Sam Taylor at $origin and open the article. Press Enter here to delete the demo."
read -r || true
