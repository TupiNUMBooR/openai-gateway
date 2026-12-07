#!/usr/bin/env bash
# see.sh
set -euo pipefail

if [[ $# -lt 2 || ! -f "$1" ]]; then
  echo 'Usage: see.sh IMAGE_FILE PROMPT' >&2
  exit 2
fi

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
model="${OPENAI_MODEL:-gpt-6-luna}"

# Quote filenames for curl's multipart form grammar.
file="${1//\\/\\\\}"
file="${file//\"/\\\"}"
shift
prompt="$*"
if [[ ! "$prompt" =~ [^[:space:]] ]]; then
  echo 'Prompt is empty' >&2
  exit 2
fi

if ! upload=$(curl -sS --fail-with-body \
  -F "file=@\"$file\"" \
  -F 'purpose=vision' \
  -F 'expires_after[anchor]=created_at' \
  -F 'expires_after[seconds]=3600' \
  "${url%/}/v1/files"); then
  printf '%s\n' "$upload" >&2
  exit 1
fi

file_id=$(jq -er '.response.id | strings | select(length > 0)' <<< "$upload")
jq -n --arg model "$model" --arg id "$file_id" --arg prompt "$prompt" '{
  model: $model, store: false,
  input: [{role: "user", content: [
    {type: "input_text", text: $prompt},
    {type: "input_image", file_id: $id}
  ]}]
}' |
  curl -sS --fail-with-body -H 'Content-Type: application/json' \
    --data-binary @- "${url%/}/v1/responses" |
  jq .
