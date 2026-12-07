#!/usr/bin/env bash
# Fails when a newer Go release with the same minor version as go.mod's is out (Go's patch releases carry its security
# fixes), or when go.mod's minor version no longer gets them (Go supports the two newest). The weekly canary runs it,
# so a Go security release shows up as a canary issue within a week; the fix is the one-line bump of go.mod's go line
# (docs/development.md > CI). Needs only curl, grep, sed and sort.
set -euo pipefail
cd "$(dirname "$0")/../.."
have="$(sed -n 's/^go \([0-9.]*\)\r\{0,1\}$/\1/p' go.mod)"
[ -n "$have" ] || { echo "no go line in go.mod"; exit 1; }
minor="${have%.*}"
# go.dev lists the newest release of each supported minor version (stable only); "go1.27.4", never "go1.28rc1"
supported="$(curl -sSf --retry 3 --retry-all-errors -m 60 'https://go.dev/dl/?mode=json' |
  grep -oE '"version": *"go[0-9]+\.[0-9]+(\.[0-9]+)?"' | sed -E 's/.*"go([0-9.]+)"/\1/' | sort -uV)"
[ -n "$supported" ] || { echo "go.dev listed no Go release"; exit 1; }
newest="$(grep -E "^${minor//./\\.}(\.|$)" <<< "$supported" | tail -n 1 || true)"
if [ -z "$newest" ]; then
  echo "::error title=Go::Go $minor no longer gets security fixes (supported: $(echo $supported)): move go.mod to a supported Go"
  exit 1
fi
if [ "$newest" != "$have" ]; then
  echo "::error title=Go::Go $newest is out (go.mod has $have): bump the go line in go.mod"
  exit 1
fi
echo "go.mod has Go $have, the newest release of Go $minor"
echo ok > "${PASSED_FILE:-/dev/null}"
