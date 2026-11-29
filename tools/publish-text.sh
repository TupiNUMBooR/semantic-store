#!/usr/bin/env bash
# publish-text.sh
# Split and publish text fragments to Semantic Store.
# Usage: publish-text.sh INPUT.txt
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 1 ]] || { echo "Invalid arguments" >&2; exit 2; }
[[ -f "$1" ]] || { echo "File not found: $1" >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
namespace="${NAMESPACE:-default}"
size="${CHUNK_SIZE:-1500}"

[[ "$size" =~ ^[1-9][0-9]{0,5}$ ]] || { echo "Invalid CHUNK_SIZE" >&2; exit 2; }

chunks="$(mktemp)"
trap 'rm -f "$chunks"' EXIT

jq -Rsc --argjson size "$size" --arg ns "$namespace" '
  def pieces:
    gsub("\r\n"; "\n")
    | splits("\n[ \t]*\n+")
    | gsub("[ \t\n]+"; " ")
    | gsub("^ +| +$"; "")
    | select(length > 0)
    | splits(" ")
    | select(length > 0)
    | if length > $size
      then [range(0;length;$size) as $i | .[$i:$i+$size]][]
      else .
      end;

  def pack($sep):
    reduce .[] as $p ([""];
      if .[-1] == "" then .[-1] = $p
      elif ((.[-1]|length)+($sep|length)+($p|length)) <= $size
      then .[-1] += $sep + $p
      else . + [$p]
      end
    );

  [split("\n\n")[] | [pieces] | pack(" ") | .[]]
  | pack("\n\n")
  | .[]
  | select(length > 0)
  | {text: ., namespace: $ns}
' "$1" > "$chunks"

while IFS= read -r payload; do
  curl -fsS --connect-timeout 10 --max-time 1800 \
    -H 'Content-Type: application/json' \
    --data "$payload" "${url%/}/v1/ingest"
  printf '\n'
done < "$chunks"
