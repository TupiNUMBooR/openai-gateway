#!/usr/bin/env bash
set -euo pipefail

if [[ $# -eq 0 || ( $# -eq 1 && "$1" == --web-search ) ]]; then
  echo 'Usage: respond.sh [--web-search] PROMPT' >&2
  exit 2
fi

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
exec bash "$script_dir/test-openai-gateway.sh" "$@"
