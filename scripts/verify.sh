#!/usr/bin/env bash
# Full local gate. CI runs verify-go.sh and verify-web.sh as parallel jobs.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [[ $# != 0 ]]; then
  echo "usage: $0" >&2
  exit 2
fi

bash "$ROOT/scripts/verify-go.sh"
bash "$ROOT/scripts/verify-web.sh"
