#!/usr/bin/env bash
# Build a universal app and disk image. Production mode also signs the CLI ZIPs.
set -euo pipefail

version=${1:-0.0.0}
version=${version#v}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected version X.Y.Z" >&2; exit 1; }
mode=${2:-local}
buildVersion="v$version"
if [[ "$version" == 0.0.0 ]]; then buildVersion=dev; fi
case "$mode" in
  local) signing=(--sign -) ;;
  release)
    : "${MAC_SIGN_IDENTITY:?Developer ID Application identity required}"
    : "${MAC_NOTARY_PROFILE:?Keychain profile required}"
    [[ $MAC_SIGN_IDENTITY == "Developer ID Application: "* ]] || exit 1
    : "${MAC_KEYCHAIN:?Temporary signing keychain required}"
    signing=(--sign "$MAC_SIGN_IDENTITY" --keychain "$MAC_KEYCHAIN" --timestamp)
    ;;
  *) exit 1 ;;
esac

out=${MAC_DIST:-dist}
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
image="$work/image"
app="$image/ConfigRelay.app"
contents="$app/Contents"
iconset="$work/ConfigRelay.iconset"
mkdir -p "$contents/MacOS" "$contents/Resources" "$iconset"
cp macos/Info.plist "$contents/"
plutil -replace CFBundleShortVersionString -string "$version" "$contents/Info.plist"
plutil -replace CFBundleVersion -string "${GITHUB_RUN_NUMBER:-1}" "$contents/Info.plist"
plutil -lint "$contents/Info.plist"
swift macos/Icon.swift "$iconset"
iconutil -c icns "$iconset" -o "$contents/Resources/ConfigRelay.icns"

for arch in arm64 amd64; do
  echo "Building macOS app for $arch"
  MACOSX_DEPLOYMENT_TARGET=13.0 GOOS=darwin GOARCH=$arch CGO_ENABLED=1 \
    go build -trimpath -tags macapp -ldflags "-X main.version=$buildVersion" -o "$work/$arch" .
done
lipo -create "$work/arm64" "$work/amd64" -output "$contents/MacOS/ConfigRelay"
lipo "$contents/MacOS/ConfigRelay" -verify_arch arm64 x86_64
codesign --force --options runtime "${signing[@]}" "$app"
codesign --verify --deep --strict --verbose=2 "$app"

notarize() {
  xcrun notarytool submit "$1" --keychain "$MAC_KEYCHAIN" --keychain-profile "$MAC_NOTARY_PROFILE" \
    --wait --timeout 30m --output-format plist > "$work/submission.plist"
  plutil -p "$work/submission.plist"
  [[ $(plutil -extract status raw "$work/submission.plist") == Accepted ]] || return 1
}

if [[ $mode == release ]]; then
  ditto -c -k --keepParent "$app" "$work/notary.zip"
  notarize "$work/notary.zip"
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  codesign --verify --deep --strict "$app"
  spctl --assess --type execute --verbose "$app"
fi

ditto -c -k --keepParent "$app" "$work/ConfigRelay-macOS.zip"
ln -s /Applications "$image/Applications"
dmg="$work/ConfigRelay-macOS.dmg"
hdiutil create -quiet -volname ConfigRelay -srcfolder "$image" -fs HFS+ -format UDZO "$dmg"
if [[ $mode == release ]]; then
  codesign "${signing[@]}" "$dmg"
  notarize "$dmg"
  xcrun stapler staple "$dmg"
  xcrun stapler validate "$dmg"
  codesign --verify --strict "$dmg"
  spctl --assess --type open --context context:primary-signature --verbose "$dmg"
fi
hdiutil verify "$dmg"
mv "$work/ConfigRelay-macOS.zip" "$dmg" "$out/"
echo "Built ConfigRelay-macOS.zip and ConfigRelay-macOS.dmg ($mode)"
