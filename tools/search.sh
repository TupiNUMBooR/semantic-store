#!/usr/bin/env bash
# Usage: search.sh QUERY [LIMIT]
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -ge 1 && $# -le 2 ]] || { echo "Expected query [limit]" >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"

jq -nc --arg query "$1" --arg ns "${NAMESPACE:-default}" \
  --argjson limit "${2:-5}" \
  '{query:$query,namespace:$ns,limit:$limit}' |
  curl -fsS --connect-timeout 10 --max-time 300 \
    -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/search" | jq .
