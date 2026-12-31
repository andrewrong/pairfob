#!/usr/bin/env bash
# govulncheck gate. The vulnerability database changes daily.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# A template, because macOS mktemp -d otherwise ignores TMPDIR.
tmp="$(mktemp -d "${TMPDIR:-/tmp}/pairfob-vulncheck.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

# Installed, then run directly: `go run` turns every exit code into 1.
# govulncheck exits 3 for findings; any other failure means nothing was checked.
status=0
if GOBIN="$tmp" go install golang.org/x/vuln/cmd/govulncheck@v1.7.0 >"$tmp/output" 2>&1; then
  "$tmp/govulncheck" ./... >>"$tmp/output" 2>&1 || status=$?
else
  status=install
fi
cat "$tmp/output"
case "$status" in
  0) exit 0 ;;
  3) title="govulncheck 发现漏洞" ;;
  install) title="govulncheck 安装失败：这次没有查成，不代表没有漏洞" ;;
  *) title="govulncheck 运行失败（退出码 $status）：这次没有查成，不代表没有漏洞" ;;
esac

# Without a pull request base (main, local runs) everything blocks.
level=warning
base="${PAIRFOB_VULNCHECK_BASE:-}"
if [[ -z "$base" ]]; then
  level=error
  verdict="没有 PR 基线，按拦截处理。"
elif ! changed="$(git diff --name-only --no-renames "$base...HEAD" -- 2>"$tmp/diff-error")"; then
  level=error
  verdict="无法与 PR 基线比较，按拦截处理：$(head -n 1 "$tmp/diff-error")"
elif grep -qxE 'go\.mod|go\.sum|mise\.toml' <<<"$changed"; then
  level=error
  verdict="本次改动了 go.mod、go.sum 或 mise.toml，按拦截处理。"
else
  verdict="本次没有改动 go.mod、go.sum、mise.toml，只提醒，不拦截。"
fi
echo "$title。$verdict" >&2

if [[ "${GITHUB_ACTIONS:-}" == "true" ]]; then
  echo "::$level::$title。$verdict"
  if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    {
      printf '### %s\n\n%s\n\n```\n' "$title" "$verdict"
      cat "$tmp/output"
      printf '```\n'
    } >>"$GITHUB_STEP_SUMMARY"
  fi
fi
if [[ "$level" == error ]]; then
  exit 1
fi
