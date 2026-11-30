#!/usr/bin/env bash
# get-content.sh
# Usage: get-content.sh ID [OUTPUT]
# NAMESPACE=default; without OUTPUT writes raw bytes to stdout.
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -ge 1 && $# -le 2 && "$1" =~ ^[1-9][0-9]*$ ]] || { echo 'Expected ID [OUTPUT]' >&2; exit 2; }

url="${SEMANTIC_STORE_URL:-http://127.0.0.1:17031}"
args=()
if [[ $# -eq 2 ]]; then
  args=(-o "$2")
fi
curl -fsS --connect-timeout 10 --max-time 300 "${args[@]}" --get \
  --data-urlencode "namespace=${NAMESPACE:-default}" "${url%/}/v1/content/$1"
