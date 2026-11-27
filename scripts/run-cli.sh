#!/usr/bin/env bash
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
temp=$(mktemp -d)
trap 'rm -rf -- "$temp"' EXIT
binary="$temp/mediax-cli"
if [ "$(go env GOOS)" = windows ]; then binary="$binary.exe"; fi
CGO_ENABLED=0 go -C "$root/cli" build -o "$binary" .
"$binary" "$@"
