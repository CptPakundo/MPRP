#!/usr/bin/env bash
# Rebuilds the release files the way the release builds them, so a release can be checked byte for byte.
#   reproduce.sh <version> <out-dir>        builds MPRP.exe, MPRP-linux-amd64 and -arm64 into out-dir
#   reproduce.sh sums <out-dir>             prints exe=, linux_amd64= and linux_arm64= with the SHA-256 of the files built there
#   reproduce.sh same <name> <sha> <sha>    fails unless both checksums are the same (and not empty)
# The build needs the repository's files as they are committed (LF line endings) and the same Go version; no cgo.
set -euo pipefail

sha() { sha256sum "$1" | cut -d' ' -f1; }

case "${1:-}" in
  sums)
    echo "exe=$(sha "$2/MPRP.exe")"
    echo "linux_amd64=$(sha "$2/MPRP-linux-amd64")"
    echo "linux_arm64=$(sha "$2/MPRP-linux-arm64")"
    ;;
  same)
    echo "$2: release $3, rebuilt $4"
    if [ -z "$3" ] || [ -z "$4" ] || [ "$3" != "$4" ]; then
      echo "::error title=not reproducible::the rebuilt $2 differs from the release's (or a checksum is missing)"
      exit 1
    fi
    ;;
  *)
    v="$1"; out="$2"
    mkdir -p "$out"
    export CGO_ENABLED=0
    syso=cmd/mprp/rsrc_windows_amd64.syso
    go run ./tools/mkrsrc -version "$v" -out "$syso"
    GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-H=windowsgui -s -w -X main.version=$v" -o "$out/MPRP.exe" ./cmd/mprp
    rm -f "$syso"
    for arch in amd64 arm64; do
      GOOS=linux GOARCH=$arch go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$v" -o "$out/MPRP-linux-$arch" ./cmd/mprp
    done
    ls -l "$out"
    ;;
esac
