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
target=${1:-all}
case "$target" in
  all) platforms=(darwin linux windows) ;;
  linux|windows|darwin) platforms=("$target") ;;
  checksums) platforms=() ;;
  *) echo "Expected all, linux, windows, darwin or checksums" >&2; exit 1 ;;
esac

write_checksums() (
  cd dist
  files=(configrelay-{darwin,linux,windows}-{amd64,arm64}.zip
         ConfigRelay-Desktop-{linux,windows}-{amd64,arm64}.zip)
  if [[ "$target" == checksums || $(uname -s) == Darwin ]]; then
    files+=(ConfigRelay-macOS.zip ConfigRelay-macOS.dmg)
  fi
  for file in "${files[@]}"; do
    [[ -s "$file" ]] || { echo "Missing or empty release file: $file" >&2; exit 1; }
  done
  shasum -a 256 "${files[@]}" > SHA256SUMS
)

if [[ "$target" == checksums ]]; then
  write_checksums
  exit
fi
if [[ "$target" == darwin || ( "$target" == all && $(uname -s) == Darwin ) ]]; then
  appVersion="$version"
  if [[ "$appVersion" == dev ]]; then appVersion=0.0.0; fi
  MAC_DIST=dist bash scripts/macos.sh "$appVersion" "${MAC_SIGN_MODE:-local}"
fi
stage=$(mktemp -d)
mkdir "$stage/desktop"
trap 'rm -rf -- "$stage"' EXIT
# Git Bash on Windows ships without Info-ZIP. Python archives files by basename.
archive() {
  if [[ "${OS:-}" == Windows_NT ]]; then
    python -m zipfile -c "$@"
  else
    zip -qj "$@"
  fi
}

for platform in "${platforms[@]}"; do
  if [[ "$platform" == windows ]]; then
    modules=(github.com/jchv/go-webview2 github.com/jchv/go-winloader github.com/lxn/win)
    go mod download "${modules[@]}"
    for module in "${modules[@]}"; do
      dir=$(go list -m -f '{{.Dir}}' "$module")
      if [[ "${OS:-}" == Windows_NT ]]; then dir=$(cygpath -u "$dir"); fi
      cat "$dir"/LICENSE* >> "$stage/Windows-Licenses.txt"
      if [[ "$module" == github.com/jchv/go-webview2 ]]; then
        cat "$dir/webviewloader/sdk/LICENSE.txt" >> "$stage/Windows-Licenses.txt"
      fi
    done
  fi
  for arch in amd64 arm64; do
    binary=configrelay
    if [[ $platform == windows ]]; then
      binary=configrelay.exe
    fi
    name="configrelay-$platform-$arch.zip"
    echo "Building $name"
    CGO_ENABLED=0 GOOS="$platform" GOARCH="$arch" go build -trimpath -ldflags "-X main.version=$version -X main.updateKey=$key" -o "$stage/$binary" .
    archive "$stage/$name" "$stage/$binary" README.md
    mv "$stage/$name" dist/
    if [[ "$platform" != darwin ]]; then
      name="ConfigRelay-Desktop-$platform-$arch.zip"
      executable=ConfigRelay
      flags="-X main.version=$version -X main.updateFlavor=desktop -X main.updateKey=$key"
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
      archive "$stage/$name" "$stage/desktop/$executable" README.md "${extras[@]}"
      mv "$stage/$name" dist/
    fi
  done
done
if [[ "$target" == all ]]; then write_checksums; fi
