#!/usr/bin/env bash
set -euo pipefail

version=${GITHUB_REF_NAME:-dev}
key=${UPDATE_PUBLIC_KEY:-}
if [[ "$version" != dev && ! "$version" =~ ^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$ ]]; then
  echo "Expected a stable vX.Y.Z tag" >&2
  exit 1
fi
if [[ -n "$key" && ! "$key" =~ ^[A-Za-z0-9+/]{43}=$ ]]; then
  echo "Invalid update public key" >&2
  exit 1
fi
mkdir -p dist
artifacts=(configrelay-{darwin,linux,windows}-{amd64,arm64}.zip)
if [[ $(uname -s) == Darwin ]]; then
  appVersion="$version"
  if [[ "$appVersion" == dev ]]; then appVersion=0.0.0; fi
  MAC_DIST=dist bash scripts/macos.sh "$appVersion" "${MAC_SIGN_MODE:-local}"
  artifacts+=(ConfigRelay-macOS.zip ConfigRelay-macOS.dmg)
fi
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
    CGO_ENABLED=0 GOOS="$platform" GOARCH="$arch" go build -trimpath -ldflags "-X main.version=$version -X main.updateKey=$key" -o "$stage/$binary" .
    zip -qj "$stage/$name" "$stage/$binary" README.md
    mv "$stage/$name" dist/
  done
done
cd dist
shasum -a 256 "${artifacts[@]}" > SHA256SUMS
