#!/usr/bin/env bash
# remove.sh
# Usage: remove.sh ID
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 1 && "$1" =~ ^[1-9][0-9]*$ ]] || { echo "Expected positive integer ID" >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"

jq -nc --argjson id "$1" --arg ns "${NAMESPACE:-default}" \
  '{id:$id,namespace:$ns}' |
  curl -fsS --connect-timeout 10 --max-time 300 \
    -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/remove" | jq .
