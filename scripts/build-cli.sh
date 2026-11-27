#!/usr/bin/env bash
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
mkdir -p dist
suffix=
if [ "$(go env GOOS)" = windows ]; then suffix=.exe; fi
CGO_ENABLED=0 go -C cli build -trimpath -ldflags='-s -w' -o "$root/dist/mediax-cli$suffix" .
cp "dist/mediax-cli$suffix" "dist/mxc$suffix"
rm -rf dist/skills
cp -R skills dist/skills
