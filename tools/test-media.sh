#!/usr/bin/env bash
# test-media.sh
# Requires running service with a multimodal embedding model and local ffmpeg.
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -eq 0 ]] || { echo 'Unexpected arguments' >&2; exit 2; }

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export NAMESPACE="media-test-$(date +%s)-$$"
export DOWNLOAD=false OPEN=false
work="$(mktemp -d)"
ids=()
cleanup() {
  local id
  for id in "${ids[@]}"; do
    "$root/tools/remove.sh" "$id" >/dev/null || true
  done
  rm -rf -- "$work"
}
trap cleanup EXIT

ffmpeg -v error -f lavfi -i color=c=red:s=64x64 -frames:v 1 -threads 1 "$work/red.png"
ffmpeg -v error -f lavfi -i sine=frequency=440:duration=1 "$work/tone.wav"
for file in "$work/red.png" "$work/tone.wav"; do
  response="$("$root/tools/ingest.sh" --file "$file")"
  id="$(jq -er 'select(.created==true)|.id' <<< "$response")"
  ids+=("$id")
  "$root/tools/ingest.sh" --file "$file" | jq -e --argjson id "$id" '.id==$id and .created==false'
  "$root/tools/search.sh" --file "$file" 5 | jq -e --argjson id "$id" --arg name "${file##*/}" 'any(.results[]; .id==$id and .filename==$name)'
  "$root/tools/get-content.sh" "$id" "$work/$id.bin"
  ffprobe -v error "$work/$id.bin"
done
"$root/tools/search.sh" 'red image or sound' 5 | jq -e '.results|length==2'
echo '=== MEDIA TESTS PASSED ==='
