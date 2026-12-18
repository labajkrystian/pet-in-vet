#!/usr/bin/env bash
# Smoke test for the web image (OPS-02). Starts the image and checks what it must do:
# non-root on port 8080, deep links return index.html, API URL from env, gzip and cache headers.
#
#   web/scripts/container-smoke.sh [image]        (default image: petinvet-web:ci, build it first)
#
# Run by CI after building the image (docker job in .github/workflows/ci.yml) and by `make web-image`.
set -euo pipefail

IMAGE="${1:-petinvet-web:ci}"
API_URL="https://api.smoke.test"
NAME="petinvet-web-smoke-$$"
PORT="${SMOKE_PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"
failures=0

cleanup() { docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT

ok()   { echo "ok    $*"; }
fail() { echo "FAIL  $*"; failures=$((failures + 1)); }
check() { local desc="$1"; shift; if "$@"; then ok "$desc"; else fail "$desc"; fi; }

# Image metadata: runs as a non-root user and exposes 8080.
user="$(docker image inspect -f '{{.Config.User}}' "$IMAGE")"
check "image user is non-root (USER=$user)" test -n "$user" -a "$user" != "root" -a "$user" != "0"
check "image exposes 8080" bash -c "docker image inspect -f '{{json .Config.ExposedPorts}}' '$IMAGE' | grep -q '8080/tcp'"

# Bad config must stop the container instead of serving a broken app.
if docker run --rm -e API_BASE_URL= "$IMAGE" >/dev/null 2>&1; then
  fail "container refuses an empty API_BASE_URL"
else
  ok "container refuses an empty API_BASE_URL"
fi

docker run -d --name "$NAME" -p "127.0.0.1:${PORT}:8080" -e "API_BASE_URL=${API_URL}" "$IMAGE" >/dev/null
for _ in $(seq 1 30); do
  curl -fsS -o /dev/null "$BASE/" 2>/dev/null && break
  sleep 1
done

uid="$(docker exec "$NAME" id -u)"
check "nginx runs as uid $uid (non-root)" test "$uid" != "0"
check "no nginx process runs as root" bash -c "! docker exec '$NAME' ps -o user= | grep -qx root"

headers() { curl -fsS -D - -o /dev/null "$@"; }
body() { curl -fsS "$@"; }

index="$(body "$BASE/")"
check "/ serves index.html with <app-root>" grep -q '<app-root' <<<"$index"
check "index.html is not cached (no-cache)" bash -c "curl -fsS -D - -o /dev/null '$BASE/' | grep -qi '^cache-control: no-cache'"

for path in /pets /pets/42/visits /account; do
  check "deep link $path returns index.html (200)" bash -c "test \"\$(curl -fsS '$BASE$path')\" = \"\$1\"" _ "$index"
done

config="$(body "$BASE/config.json")"
check "/config.json carries API_BASE_URL from the env ($config)" \
  test "$config" = "{\"apiBaseUrl\":\"${API_URL}\"}"
check "/config.json is application/json and never cached" \
  bash -c "h=\$(curl -fsS -D - -o /dev/null '$BASE/config.json'); grep -qi '^content-type: application/json' <<<\"\$h\" && grep -qi '^cache-control: no-store' <<<\"\$h\""

main_js="$(grep -oE 'main-[A-Z0-9]{8}\.js' <<<"$index" | head -n1)"
check "index.html references a hashed main bundle ($main_js)" test -n "$main_js"
if [ -n "$main_js" ]; then
  h="$(headers -H 'Accept-Encoding: gzip' "$BASE/$main_js")"
  check "hashed assets are cached for a year, immutable" grep -qi '^cache-control: public, max-age=31536000, immutable' <<<"$h"
  check "JavaScript is served gzipped" grep -qi '^content-encoding: gzip' <<<"$h"
fi
chunk="$(docker exec "$NAME" sh -c 'cd /usr/share/nginx/html && ls chunk-*.js | head -n1')"
check "lazy chunks ($chunk) are cached for a year too" \
  bash -c "curl -fsS -D - -o /dev/null '$BASE/$chunk' | grep -qi '^cache-control: public, max-age=31536000, immutable'"
font="$(docker exec "$NAME" sh -c 'cd /usr/share/nginx/html && ls media/*.woff2 | head -n1')"
check "fonts ($font) are cached for a year too" \
  bash -c "curl -fsS -D - -o /dev/null '$BASE/$font' | grep -qi '^cache-control: public, max-age=31536000, immutable'"
status="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/main-ZZZZZZZZ.js")"
check "a missing hashed asset is a 404, not index.html (got $status)" test "$status" = 404
check "a 404 is not cached for a year" \
  bash -c "! curl -sS -D - -o /dev/null '$BASE/main-ZZZZZZZZ.js' | grep -qi 'immutable'"

if [ "$failures" -gt 0 ]; then
  echo "$failures check(s) failed"
  docker logs "$NAME" || true
  exit 1
fi
echo "web image smoke test passed"
