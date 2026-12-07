#!/usr/bin/env bash
# test-openai-gateway.sh
set -euo pipefail

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
model="${OPENAI_MODEL:-gpt-6-luna}"
web_search=false
if [[ "${1:-}" == --web-search ]]; then
  web_search=true
  shift
fi
prompt="${*:-Привет! Ответь одной короткой фразой.}"

jq -n --arg model "$model" --arg input "$prompt" --argjson web_search "$web_search" \
  '{model: $model, input: $input, store: false}
   + if $web_search then {tools: [{type: "web_search"}], tool_choice: "auto"} else {} end' |
  curl --silent --show-error --fail-with-body \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    "${url%/}/v1/responses" |
  jq .
