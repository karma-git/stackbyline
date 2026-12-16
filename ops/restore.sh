#!/usr/bin/env bash
# Restore only into a new Compose project. Never overwrite an existing deployment.
set -euo pipefail
dir="${1:?Pass a backup directory}"
: "${COMPOSE_PROJECT_NAME:?Choose a new Compose project name}"
(cd "$dir" && sha256sum -c SHA256SUMS)
if [[ -n "$(docker compose ps -aq)" || -n "$(docker volume ls -q --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME")" ]]; then
 echo "Restore requires an unused Compose project name" >&2
 exit 1
fi
docker compose up -d --wait postgres
docker compose create --no-build app
app="$(docker compose ps -aq app)"
test -n "$app"
docker run --rm -i --network none --volumes-from "$app" --entrypoint tar postgres:18 -C /data -xf - < "$dir/media.tar"
docker compose exec -T postgres pg_restore --exit-on-error --no-owner --single-transaction -U community -d community < "$dir/database.dump"
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U community -d community -c 'TRUNCATE sessions, login_attempts, api_tokens'
docker compose up -d --no-build app
docker compose ps
