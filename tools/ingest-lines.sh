#!/usr/bin/env bash
# ingest-lines.sh
set -euo pipefail

usage='Usage: ingest-lines.sh INPUT.txt'
if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  printf '%s\n' "$usage"
  exit
fi

if [[ $# -ne 1 ]]; then
  printf '%s\n' "$usage" >&2
  exit 2
fi

if [[ ! -f "$1" || ! -r "$1" ]]; then
  printf 'Cannot read file: %s\n' "$1" >&2
  exit 2
fi

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
namespace="${NAMESPACE:-default}"
total="$(awk '/[^[:space:]]/ { count++ } END { print count + 0 }' < "$1")"
done_count=0
line_number=0
progress_visible=0

finish_progress() {
  if (( progress_visible )); then
    printf '\n' >&2
    progress_visible=0
  fi
}

draw_progress() {
  if [[ -t 2 ]] && (( total > 0 )); then
    printf '\rIngesting %d/%d (%d%%)' "$done_count" "$total" "$((100 * done_count / total))" >&2
    progress_visible=1
  fi
}

trap finish_progress EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

draw_progress
while IFS= read -r line || [[ -n "$line" ]]; do
  line_number=$((line_number + 1))
  line="${line%$'\r'}"
  [[ "$line" =~ [^[:space:]] ]] || continue

  if ! error="$(
    {
      jq -nc --arg text "$line" --arg ns "$namespace" '{text:$text,namespace:$ns}' |
        curl -fsS --connect-timeout 10 --max-time 1800 \
          -H 'Content-Type: application/json' \
          --data-binary @- -o /dev/null "${url%/}/v1/ingest"
    } 2>&1
  )"; then
    finish_progress
    printf 'Ingest failed at file line %d (%d/%d succeeded).\n%s\n' \
      "$line_number" "$done_count" "$total" "$error" >&2
    exit 1
  fi

  done_count=$((done_count + 1))
  draw_progress
done < "$1"

if (( progress_visible )); then
  finish_progress
else
  printf 'Ingested %d/%d lines.\n' "$done_count" "$total" >&2
fi
