#!/usr/bin/env bash
# run.sh

echo down
docker compose down --remove-orphans
echo up
docker compose up -d --build
echo logs
docker compose logs -f
