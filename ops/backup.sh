#!/usr/bin/env bash
# Media files are immutable. Dump the DB before copying files to include every reference.
set -euo pipefail
umask 077
dir="${1:-backups/$(date -u +%Y%m%dT%H%M%SZ)}"
mkdir -p "$(dirname "$dir")"
mkdir "$dir"
app="$(docker compose ps -q app)"
test -n "$app" || { echo "Start the application first" >&2; exit 1; }
docker compose exec -T postgres pg_dump -U community -d community -Fc > "$dir/database.dump"
docker run --rm --network none --volumes-from "$app:ro" --entrypoint tar postgres:18 -C /data -cf - . > "$dir/media.tar"
(cd "$dir" && sha256sum database.dump media.tar > SHA256SUMS)
echo "Saved $dir"
