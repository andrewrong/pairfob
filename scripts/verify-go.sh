#!/usr/bin/env bash
# Go and script gate: embeds the PWA, then lint, vet, race tests, the bun script
# tests and, last so it cannot skip them, govulncheck (scripts/vulncheck.sh).
# Needs `bun install` in pwa first.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

bash "$ROOT/scripts/embed-pwa.sh"
# Tests that need the built PWA must fail, not skip, in the full gate.
export PAIRFOB_REQUIRE_EMBEDDED_UI=1

unformatted="$(gofmt -l ./cmd ./internal)"
if [[ -n "$unformatted" ]]; then
  echo "gofmt required:" >&2
  echo "$unformatted" >&2
  exit 1
fi

bash -n "$ROOT/scripts/install.sh"
bash -n "$ROOT/scripts/release.sh"
bash -n "$ROOT/scripts/ship-guard.sh"
bash -n "$ROOT/scripts/verify.sh"
bash -n "$ROOT/scripts/verify-go.sh"
bash -n "$ROOT/scripts/verify-web.sh"
bash -n "$ROOT/scripts/vulncheck.sh"
bash -n "$ROOT/plugin/herdr/open-pane.sh"
bash -n "$ROOT/plugin/herdr/pairfob.sh"

jq empty proto/pairfob-vectors.json proto/pgp-words.json proto/rpc.schema.json
go vet ./...
go test -race ./...
bun test scripts/ship-guard.test.ts
bun test plugin/herdr/plugin.test.ts
bun test scripts/vulncheck.test.ts
bash "$ROOT/scripts/vulncheck.sh"

