#!/usr/bin/env bash
# docker-restart.sh
set -euo pipefail

echo down
docker compose down --remove-orphans
echo up
docker compose up -d --build
echo logs
docker compose logs -f
