#!/usr/bin/env bash
# ingest.sh
# Usage: ingest.sh TEXT | --file FILE [FILE ...]
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
ns="${NAMESPACE:-default}"
http=(curl -fsS --connect-timeout 10 --max-time 300 "${url%/}/v1/ingest")

if [[ "${1:-}" == --file ]]; then
  shift
  [[ $# -gt 0 ]] || { echo "Expected files" >&2; exit 2; }

  for file in "$@"; do
    [[ -f "$file" ]] || { echo "File not found: $file" >&2; exit 2; }
    name="${file##*/}"
    [[ "$name" != *$'\n'* && "$name" != *$'\r'* ]] || { echo "Invalid filename" >&2; exit 2; }
    name="${name//\\/\\\\}"
    name="${name//\"/\\\"}"

    "${http[@]}" --form-string "namespace=$ns" \
      -F "file=@-;filename=\"$name\"" < "$file" | jq .
  done
else
  [[ $# -eq 1 ]] || { echo "Expected one quoted text argument" >&2; exit 2; }

  jq -nc --arg text "$1" --arg ns "$ns" '{text:$text,namespace:$ns}' |
    "${http[@]}" -H 'Content-Type: application/json' --data-binary @- | jq .
fi
