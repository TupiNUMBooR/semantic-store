#!/usr/bin/env bash
# extract-text.sh
# Extract UTF-8 text from a PDF.
# Usage: extract-text.sh INPUT.pdf [OUTPUT.txt]
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  cat -- "${BASH_SOURCE[0]}"
  exit
fi

[[ $# -ge 1 && $# -le 2 ]] || { echo "Invalid arguments" >&2; exit 2; }
[[ -f "$1" ]] || { echo "File not found: $1" >&2; exit 2; }

pdftotext -enc UTF-8 -nopgbrk "$1" "${2:-${1%.*}.txt}"
