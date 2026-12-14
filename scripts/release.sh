#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist
stage=$(mktemp -d)
trap 'rm -f "$stage/configrelay" "$stage/configrelay.exe"; rmdir "$stage"' EXIT
for platform in darwin linux windows; do
  for arch in amd64 arm64; do
    binary=configrelay
    if [[ $platform == windows ]]; then
      binary=configrelay.exe
    fi
    name="configrelay-$platform-$arch.zip"
    echo "Building $name"
    CGO_ENABLED=0 GOOS="$platform" GOARCH="$arch" go build -trimpath -o "$stage/$binary" .
    zip -qj "$stage/$name" "$stage/$binary" README.md
    mv "$stage/$name" dist/
  done
done
cd dist
shasum -a 256 configrelay-{darwin,linux,windows}-{amd64,arm64}.zip > SHA256SUMS
