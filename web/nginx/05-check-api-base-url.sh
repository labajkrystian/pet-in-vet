#!/bin/sh
# Runs from /docker-entrypoint.d before the templates are rendered: refuse to start with an API URL that
# is empty or would break the JSON (or nginx string) it is written into.
set -eu

case "${API_BASE_URL:-}" in
  "")
    echo "$0: API_BASE_URL is empty; set it to the API's public URL, e.g. https://api.example.com" >&2
    exit 1
    ;;
  *[\"\'\\\$\ ]*)
    echo "$0: API_BASE_URL must not contain quotes, backslashes, \$ or spaces" >&2
    exit 1
    ;;
  http://* | https://* | /*) ;;
  *)
    echo "$0: API_BASE_URL must start with http://, https:// or / (got: $API_BASE_URL)" >&2
    exit 1
    ;;
esac

echo "$0: web app will call the API at $API_BASE_URL"
