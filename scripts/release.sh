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
mkdir "$stage/desktop"
trap 'rm -rf -- "$stage"' EXIT
go mod download github.com/jchv/go-webview2 github.com/jchv/go-winloader github.com/lxn/win
for module in github.com/jchv/go-webview2 github.com/jchv/go-winloader github.com/lxn/win; do
  dir=$(go list -m -f '{{.Dir}}' "$module")
  cat "$dir"/LICENSE* >> "$stage/Windows-Licenses.txt"
  if [[ "$module" == github.com/jchv/go-webview2 ]]; then
    cat "$dir/webviewloader/sdk/LICENSE.txt" >> "$stage/Windows-Licenses.txt"
  fi
done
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
    if [[ "$platform" != darwin ]]; then
      name="ConfigRelay-Desktop-$platform-$arch.zip"
      artifacts+=("$name")
      executable=ConfigRelay
      flags="-X main.version=$version"
      extras=()
      if [[ "$platform" == windows ]]; then
        executable=ConfigRelay.exe
        flags="$flags -H=windowsgui"
        extras+=("$stage/Windows-Licenses.txt")
      else
        extras+=(linux/install.sh linux/icon.png)
      fi
      echo "Building $name"
      CGO_ENABLED=0 GOOS="$platform" GOARCH="$arch" go build -tags desktop -trimpath -ldflags "$flags" -o "$stage/desktop/$executable" .
      zip -qj "$stage/$name" "$stage/desktop/$executable" README.md "${extras[@]}"
      mv "$stage/$name" dist/
    fi
  done
done
cd dist
shasum -a 256 "${artifacts[@]}" > SHA256SUMS
