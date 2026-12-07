#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || ! -f "$1" ]]; then
  echo 'Usage: transcribe.sh AUDIO_FILE' >&2
  exit 2
fi

url="${OPENAI_GATEWAY_URL:-http://127.0.0.1:17051}"
# Quote filenames for curl's multipart form grammar.
file="${1//\\/\\\\}"
file="${file//\"/\\\"}"

curl -sS --fail-with-body -F "file=@\"$file\"" -F 'response_format=json' "${url%/}/v1/audio/transcriptions" |
  jq .
