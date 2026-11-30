#!/usr/bin/env bash
# Usage: ingest.sh TEXT | --file FILE
set -euo pipefail
if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then cat -- "${BASH_SOURCE[0]}"; exit; fi
url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
http=(curl -fsS --connect-timeout 10 --max-time 300)
if [[ "${1:-}" == --file ]]; then
  [[ $# -eq 2 && -f "$2" ]] || { echo 'Expected --file FILE' >&2; exit 2; }
  name="${2##*/}"
  [[ "$name" != *$'\n'* && "$name" != *$'\r'* ]] || { echo 'Invalid filename' >&2; exit 2; }
  name="${name//\\/\\\\}"
  name="${name//\"/\\\"}"
  "${http[@]}" --form-string "namespace=${NAMESPACE:-default}" -F "file=@-;filename=\"$name\"" "${url%/}/v1/ingest" < "$2" | jq .
else
  [[ $# -eq 1 ]] || { echo 'Expected text' >&2; exit 2; }
  jq -nc --arg text "$1" --arg ns "${NAMESPACE:-default}" '{text:$text,namespace:$ns}' |
    "${http[@]}" -H 'Content-Type: application/json' --data-binary @- "${url%/}/v1/ingest" | jq .
fi
