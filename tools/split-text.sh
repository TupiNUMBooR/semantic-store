#!/usr/bin/env bash
# split-text.sh
# Split text into numbered fragments.
# Usage: split-text.sh INPUT.txt
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 1 ]] || { echo "Invalid arguments" >&2; exit 2; }
[[ -f "$1" ]] || { echo "File not found: $1" >&2; exit 2; }

size="${CHUNK_SIZE:-1500}"
output="${1%.*}"

[[ "$size" =~ ^[1-9][0-9]{0,5}$ ]] || { echo "Invalid CHUNK_SIZE" >&2; exit 2; }
[[ ! -e "$output" ]] || { echo "Already exists: $output" >&2; exit 2; }

mkdir -- "$output"

jq -Rsc --argjson size "$size" '
  def pack($sep):
    reduce .[] as $p ([""];
      if .[-1] == "" then .[-1] = $p
      elif ((.[-1]|length)+($sep|length)+($p|length)) <= $size
      then .[-1] += $sep + $p
      else . + [$p]
      end
    );

  gsub("\r\n"; "\n")
  | [
      splits("\n[ \t]*\n+")
      | [
          splits("\\s+")
          | select(length > 0)
          | if length > $size
            then [range(0;length;$size) as $i | .[$i:$i+$size]][]
            else .
            end
        ]
      | pack(" ")
      | .[]
    ]
  | pack("\n\n")
  | .[]
  | select(length > 0)
' "$1" | (
  i=10
  while IFS= read -r chunk; do
    printf -v filename '%05d.txt' "$i"
    jq -r '.' <<< "$chunk" > "$output/$filename"
    i=$((i + 10))
  done
)
