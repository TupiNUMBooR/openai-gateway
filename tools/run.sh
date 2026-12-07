#!/usr/bin/env bash
# run.sh
set -euo pipefail

echo up
docker compose up -d --build
echo logs
docker compose logs -f openai-gateway || :
echo down
docker compose down
