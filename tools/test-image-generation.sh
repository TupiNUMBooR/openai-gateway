#!/usr/bin/env bash
# test-image-generation.sh
set -euo pipefail

if [[ "${1:-}" == --help || "${1:-}" == -h ]]; then
  echo 'Usage: test-image-generation.sh [OUTPUT.png [PROMPT...]]'
  exit 0
fi

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
if [[ $# -gt 0 ]]; then
  output="$1"
  shift
else
  output="user/test-image-$(date -u +%Y%m%dT%H%M%S).png"
fi
prompt="${*:-Нарисуй рыжего кота в скафандре на Луне.}"

if [[ "$output" != *.png ]]; then
  echo 'Expected a .png output path.' >&2
  exit 2
fi
if [[ -e "$output" || -L "$output" ]]; then
  printf 'Output already exists: %s\n' "$output" >&2
  exit 2
fi

dir="$(dirname -- "$output")"
mkdir -p -- "$dir"
tmp="$(mktemp -- "$dir/.gateway-image.XXXXXX")"
trap 'rm -f -- "$tmp"' EXIT

if ! response=$(jq -n --arg model "${OPENAI_MODEL:-}" --arg input "$prompt" \
  '{input: $input, store: false, tools: [{type: "image_generation", output_format: "png"}],
    tool_choice: "auto", max_tool_calls: 1}
   + if $model != "" then {model: $model} else {} end' |
  curl -sS --fail-with-body -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/responses"); then
  printf '%s\n' "$response" >&2
  exit 1
fi

if ! image=$(jq -er 'select(.response.status == "completed") |
  first(.response.output[]? | select(.type == "image_generation_call") |
    .result | strings | select(length > 0))' <<< "$response"); then
  jq . <<< "$response"
  echo 'No generated image in the response.' >&2
  exit 1
fi

printf '%s' "$image" | base64 --decode > "$tmp"
ln -T -- "$tmp" "$output"
jq 'del(.response.output[]? | select(.type == "image_generation_call") | .result)' <<< "$response"
printf 'Saved image: %s\n' "$output" >&2
