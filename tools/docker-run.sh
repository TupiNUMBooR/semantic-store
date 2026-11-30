#!/usr/bin/env bash
# docker-run.sh
set -euo pipefail

echo up
docker compose up -d --no-recreate ollama
docker compose up -d --build --no-deps semantic-store
echo logs
docker compose logs -f semantic-store
