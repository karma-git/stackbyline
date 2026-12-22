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
# Broker receipts and active leases belong to the source installation.
# Restore only queued work, including backups from before migration 016.
docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U community -d community <<'SQL'
DO $$
BEGIN
 IF EXISTS (SELECT FROM pg_attribute WHERE attrelid=to_regclass('job_outbox')
            AND attname='send_epoch' AND NOT attisdropped) THEN
  UPDATE editorial_jobs SET lease_until=NULL, lease_id=lease_id+1 WHERE state='queued';
  UPDATE job_outbox SET sent_at=NULL, publishing_until=NULL, send_epoch=send_epoch+1
    WHERE job_id IN (SELECT id FROM editorial_jobs WHERE state='queued');
 ELSIF to_regclass('job_outbox') IS NOT NULL THEN
  UPDATE job_outbox SET sent_at=NULL WHERE job_id IN
    (SELECT id FROM editorial_jobs WHERE state='queued');
 END IF;
END $$;
SQL
docker compose up -d --no-build app
docker compose ps
