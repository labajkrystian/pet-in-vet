#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
docker compose -f e2e/docker-compose.e2e.yml down -v
