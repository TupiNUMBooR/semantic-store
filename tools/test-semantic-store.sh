#!/usr/bin/env bash
# test-semantic-store.sh
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 0 ]] || { echo "Unexpected arguments" >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
namespace="test-$(date +%s)-$$"

http=(curl -fsS --connect-timeout 10 --max-time 300)

texts=(
  "Подавленные эмоции могут проявляться через раздражительность."
  "Медитация помогает наблюдать за собственными мыслями."
  "Картофель следует жарить на хорошо разогретой сковороде."
  "SQLite хранит данные в локальном файле."
  "Страх осуждения мешает человеку выражать свои чувства."
)

post() {
  local response body elapsed

  printf '\nPOST /v1/%s\n%s\n' "$1" "$2"

  response="$("${http[@]}" \
    -H 'Content-Type: application/json' \
    --data-binary "$2" \
    -w '\n%{time_total}' "${url%/}/v1/$1")"

  body="${response%$'\n'*}"
  elapsed="${response##*$'\n'}"

  if [[ "$1" == search ]]; then
    jq . <<< "$body"
  fi

  printf 'Time: %ss\n' "$elapsed"

  if [[ "${3:-}" == empty ]]; then
    jq -e '.results | length == 0' <<< "$body" > /dev/null
  fi
}

payload() {
  jq -nc --arg ns "$namespace" --arg text "$1" \
    '{namespace:$ns,text:$text}'
}

echo '=== HEALTH ==='
"${http[@]}" -o /dev/null -w 'Time: %{time_total}s\n' \
  "${url%/}/v1/health"

echo '=== INGEST ==='
for text in "${texts[@]}"; do
  post ingest "$(payload "$text")"
done

echo '=== SEMANTIC SEARCH ==='
for query in \
  "Почему я постоянно злюсь?" \
  "Как лучше понять себя?" \
  "Приготовление еды" \
  "Хранение информации на диске"
do
  post search "$(jq -nc \
    --arg ns "$namespace" \
    --arg query "$query" \
    '{namespace:$ns,query:$query,limit:5}')"
done

echo '=== NAMESPACE ISOLATION ==='
post search "$(jq -nc --arg ns "$namespace-empty" \
  '{namespace:$ns,query:"Эмоции",limit:5}')" empty

echo '=== REMOVE ==='
for text in "${texts[@]}"; do
  post remove "$(payload "$text")"
done

echo '=== SEARCH AFTER REMOVE ==='
post search "$(jq -nc --arg ns "$namespace" \
  '{namespace:$ns,query:"Эмоции",limit:5}')" empty

echo '=== ALL TESTS PASSED ==='
