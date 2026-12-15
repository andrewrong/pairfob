#!/usr/bin/env bash
# Shared web gate.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

step() {
  local label="$1" start=$SECONDS
  shift
  echo "verify: starting $label"
  "$@"
  echo "verify: $label passed in $((SECONDS - start))s"
}

cd "$ROOT/pwa"
step "PWA tests" bun test src
step "PWA QA" bun run test:qa
step "PWA types" bun run typecheck
step "PWA QA types" bun run typecheck:qa
step "PWA build" bun run build
