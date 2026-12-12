#!/usr/bin/env bash
# test-web-search.sh
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  echo 'Usage: test-web-search.sh [PROMPT...]'
  exit 0
fi

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
prompt="${*:-Найди через веб-поиск свежие новости науки и дай ссылку на источник.}"

if ! response=$(jq -n --arg model "${OPENAI_MODEL:-}" --arg input "$prompt" \
  '{input: $input, store: false, tools: [{type: "web_search"}],
    tool_choice: "auto", max_tool_calls: 1}
   + if $model != "" then {model: $model} else {} end' |
  curl -sS --fail-with-body -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/responses"); then
  printf '%s\n' "$response" >&2
  exit 1
fi

jq . <<< "$response"
if ! jq -e '.response.status == "completed" and
  any(.response.output[]?; .type == "web_search_call" and .status == "completed")' \
  <<< "$response" >/dev/null; then
  echo 'No completed web search in the response.' >&2
  exit 1
fi
