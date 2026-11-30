#!/usr/bin/env bash
# down.sh
set -euo pipefail

echo down
docker compose down --remove-orphans
