#!/usr/bin/env bash
# search.sh
# Usage: search.sh QUERY [LIMIT] | --file FILE [LIMIT]
# NAMESPACE=* (default), book-1, or book-1,book-2
# CONTENT_TYPE=* (default), text/*, image/*, audio/*, or exact MIME type
# DOWNLOAD=true replaces the contents of data/search/ with the downloaded results.
# OPEN=true opens the first downloaded image in VS Code.
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

if [[ "${1:-}" == --file ]]; then
  [[ $# -ge 2 && $# -le 3 && -f "$2" ]] || { echo 'Expected --file FILE [LIMIT]' >&2; exit 2; }
else
  [[ $# -ge 1 && $# -le 2 ]] || { echo 'Expected query [limit]' >&2; exit 2; }
fi

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
http=(curl -fsS --connect-timeout 10 --max-time 300)
ns="$(jq -nc --arg ns "${NAMESPACE:-*}" '$ns|split(",")')"
if [[ "${1:-}" == --file ]]; then
  response="$("${http[@]}" --form-string "namespaces=$ns" --form-string "limit=${3:-5}" --form-string "content_type=${CONTENT_TYPE:-*}" \
    -F 'file=@-;filename=upload' "${url%/}/v1/search" < "$2")"
else
  response="$(jq -nc --arg query "$1" --argjson ns "$ns" --argjson limit "${2:-5}" --arg type "${CONTENT_TYPE:-*}" \
    '{query:$query,namespaces:$ns,limit:$limit,content_type:$type}' |
    "${http[@]}" -H 'Content-Type: application/json' --data-binary @- "${url%/}/v1/search")"
fi
jq . <<< "$response"
[[ "${DOWNLOAD:-true}" == true ]] || exit 0

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
search_dir="$root/data/search"
if [[ -d "$search_dir" ]]; then
  [[ "$(cd -- "$search_dir" && pwd -P)" == "$search_dir" ]] ||
    { echo "Cannot clear search results outside $search_dir" >&2; exit 1; }
  rm -rf -- "$search_dir"/*
fi

dir= first= failed=0
while IFS= read -r entry; do
  id="$(jq -er '.value.id' <<< "$entry")"
  rank="$(jq -er '.key+1' <<< "$entry")"
  encoded="$(jq -er '.value.namespace|@uri' <<< "$entry")"
  safe="$(jq -er '.value.namespace|gsub("[^a-zA-Z0-9_-]";"_")|.[0:80]' <<< "$entry")"
  type="$(jq -er '.value.content_type' <<< "$entry")"
  case "$type" in
    image/avif) ext=avif ;;
    audio/ogg) ext=opus ;;
    *) continue ;;
  esac
  if [[ -z "$dir" ]]; then
    dir="$search_dir"
    mkdir -p -- "$dir"
  fi
  name="$(jq -r '.value.filename // "" | sub("\\.[^.]*$"; "") | gsub("[^a-zA-Z0-9_.-]"; "_") | .[0:80]' <<< "$entry")"
  suffix="${name:+-$name}"
  printf -v path '%s/%02d-%s-%s%s.%s' "$dir" "$rank" "$safe" "$id" "$suffix" "$ext"
  part="$(mktemp -- "$path.XXXXXX.part")"
  if "${http[@]}" -o "$part" "${url%/}/v1/content/$id?namespace=$encoded"; then
    mv -f -- "$part" "$path"
    if [[ "$ext" == avif && -z "$first" ]]; then
      first="$path"
    fi
  else
    rm -f -- "$part"
    failed=1
    echo "Download failed: $id" >&2
  fi
done < <(jq -c '.results | to_entries[] |
  select(.value.content_type == "image/avif" or .value.content_type == "audio/ogg")' <<< "$response")
if [[ -n "$dir" ]]; then
  printf 'Media: %s\n' "$dir" >&2
fi
if [[ "${OPEN:-true}" == true && -n "$first" ]]; then
  (cd -- "$root" && code "./${first#"$root"/}") >&2
fi
exit "$failed"
