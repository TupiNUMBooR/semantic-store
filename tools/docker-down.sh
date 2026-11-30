#!/usr/bin/env bash
# docker-down.sh
set -euo pipefail

echo down
docker compose down --remove-orphans
