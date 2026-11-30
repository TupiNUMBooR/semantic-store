#!/usr/bin/env bash
# Usage: ingest.sh TEXT
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 1 ]] || { echo "Expected text" >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"

jq -nc --arg text "$1" --arg ns "${NAMESPACE:-default}" \
  '{text:$text,namespace:$ns}' |
  curl -fsS --connect-timeout 10 --max-time 300 \
    -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/ingest" | jq .
