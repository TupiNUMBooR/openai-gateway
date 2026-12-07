#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 3 || "$1" != *.png ]]; then
  echo 'Usage: generate-image.sh OUTPUT.png WIDTHxHEIGHT PROMPT' >&2
  exit 2
fi

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
output="$1"
tmp="$(mktemp -- "$(dirname -- "$output")/.gateway-image.XXXXXX")"
trap 'rm -f -- "$tmp"' EXIT

if ! response=$(jq -n --arg size "$2" --arg prompt "$3"   '{size: $size, prompt: $prompt, output_format: "png"}' |
  curl -sS --fail-with-body -H 'Content-Type: application/json'   --data-binary @- "${url%/}/v1/images/generations"); then
  printf '%s\n' "$response" >&2
  exit 1
fi

jq -er '.response.data[0].b64_json | strings | select(length > 0)' <<< "$response" |
  base64 --decode > "$tmp"
mv -fT -- "$tmp" "$output"
jq 'del(.response.data[]?.b64_json)' <<< "$response"
