#!/usr/bin/env bash
# test-semantic-store.sh
# Test Semantic Store against a running instance.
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
  printf '\nPOST /v1/%s\n%s\n' "$1" "$2" >&2
  "${http[@]}" \
    -H 'Content-Type: application/json' \
    --data "$2" "${url%/}/v1/$1"
}

payload() {
  jq -nc --arg ns "$namespace" --arg text "$1" \
    '{namespace:$ns,text:$text}'
}

echo '=== HEALTH ==='
"${http[@]}" "${url%/}/v1/health" | jq .

echo '=== INGEST ==='
for text in "${texts[@]}"; do
  post ingest "$(payload "$text")" | jq .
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
    '{namespace:$ns,query:$query,limit:5}')" | jq .
done

echo '=== NAMESPACE ISOLATION ==='
post search "$(jq -nc --arg ns "$namespace-empty" \
  '{namespace:$ns,query:"Эмоции",limit:5}')" \
  | jq -e '.results | length == 0'

echo '=== REMOVE ==='
for text in "${texts[@]}"; do
  post remove "$(payload "$text")" | jq .
done

echo '=== SEARCH AFTER REMOVE ==='
post search "$(jq -nc --arg ns "$namespace" \
  '{namespace:$ns,query:"Эмоции",limit:5}')" \
  | jq -e '.results | length == 0'

echo '=== ALL TESTS PASSED ==='
