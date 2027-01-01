#!/usr/bin/env bash
# Start the e2e stack and wait until it answers on http://localhost:8088. Needs Docker and Go (for the migrations).
set -euo pipefail
cd "$(dirname "$0")/../.."
dc() { docker compose -f e2e/docker-compose.e2e.yml "$@"; }

dc up -d --wait postgres minio mailpit
dc run --rm minio-init
(cd api && DATABASE_URL='postgres://petinvet:petinvet@localhost:5432/petinvet?sslmode=disable' go run ./cmd/migrate up)
dc up -d --build api web worker proxy

for _ in $(seq 1 90); do
  if curl -fsS http://localhost:8088/healthz >/dev/null && curl -fsS http://localhost:8088/config.json >/dev/null; then
    echo "e2e stack is up on http://localhost:8088"
    exit 0
  fi
  sleep 1
done
echo "e2e stack did not become healthy" >&2
dc logs --tail=50 >&2
exit 1
