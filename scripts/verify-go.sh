#!/usr/bin/env bash
# Go and script gate: embeds the PWA, then lint, vet, race tests, govulncheck and
# the bun script tests. Needs `bun install` in pwa and site/doc first.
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
bash -n "$ROOT/scripts/pack-origin-assets.sh"
bash -n "$ROOT/scripts/ship-guard.sh"
bash -n "$ROOT/scripts/verify.sh"
bash -n "$ROOT/scripts/verify-go.sh"
bash -n "$ROOT/scripts/verify-web.sh"
bash -n "$ROOT/scripts/dev-acme.sh"
bash -n "$ROOT/scripts/dev-up.sh"
bash -n "$ROOT/scripts/dev-down.sh"
bash -n "$ROOT/plugin/herdr/open-pane.sh"
bash -n "$ROOT/plugin/herdr/pairfob.sh"

jq empty proto/pairfob-vectors.json proto/pgp-words.json proto/rpc.schema.json
go vet ./...
go test -race ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.7.0 ./...
bun test scripts/load-mux.test.ts
bun test scripts/dev-acme.test.ts
bun test scripts/ship-guard.test.ts
bun test scripts/pwa-release-scope.test.ts
bun test plugin/herdr/plugin.test.ts
(cd "$ROOT/site/doc" && bun test)

