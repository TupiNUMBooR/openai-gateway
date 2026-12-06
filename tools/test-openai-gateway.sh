#!/usr/bin/env bash
# test-openai-gateway.sh
set -euo pipefail

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
model="${OPENAI_MODEL:-gpt-6-luna}"
prompt="${*:-Привет! Ответь одной короткой фразой.}"

jq -n --arg model "$model" --arg input "$prompt" \
  '{model: $model, input: $input, store: false}' |
  curl --silent --show-error --fail-with-body \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    "${url%/}/v1/responses" |
  jq .
