#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"

version=${MINICLOUD_VERSION-$(plutil -extract CFBundleShortVersionString raw -o - mac/Info.plist)}
key=${MINICLOUD_UPDATE_PUBLIC_KEY-}
part='(0|[1-9][0-9]{0,2})'
if ! [[ $version =~ ^$part\.$part\.$part$ ]]; then
  echo 'Expected X.Y.Z with each component in 0–999 and no leading zeros' >&2
  exit 1
fi
buildNumber=$((5 + BASH_REMATCH[1] * 1000000 + BASH_REMATCH[2] * 1000 + BASH_REMATCH[3]))
if [[ -n $key && ! $key =~ ^[a-zA-Z0-9+/]{43}=$ ]]; then
  echo 'Expected a base64-encoded Ed25519 public key' >&2
  exit 1
fi

app="$PWD/build/minicloud.app"
bin="$app/Contents/MacOS"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$bin" "$app/Contents/Resources" "$tmp/minicloud.iconset"
swift mac/Icon.swift web/favicon.svg "$tmp/minicloud.iconset"
iconutil -c icns "$tmp/minicloud.iconset" -o "$app/Contents/Resources/minicloud.icns"
cp mac/Info.plist "$app/Contents/"
plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$buildNumber" "$app/Contents/Info.plist"

build_slice() {
  local arch=$1 output=$2
  local goarch=$arch
  if [[ $arch == x86_64 ]]; then goarch=amd64; fi
  mkdir -p "$output"
  CGO_ENABLED=1 GOARCH="$goarch" MACOSX_DEPLOYMENT_TARGET=13.0 \
    CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=13.0" go build -trimpath \
    -ldflags "-X main.hostVersion=$version -X main.updatePublicKey=$key" \
    -o "$output/minicloud-server" .
  swiftc -target "$arch-apple-macosx13.0" -explicit-module-build -parse-as-library \
    -O mac/Host.swift -o "$output/minicloud"
}
if [[ ${MINICLOUD_UNIVERSAL-} == 1 ]]; then
  build_slice arm64 "$tmp/arm64"
  build_slice x86_64 "$tmp/x86_64"
  for exe in minicloud minicloud-server; do
    lipo -create "$tmp/arm64/$exe" "$tmp/x86_64/$exe" -output "$bin/$exe"
  done
else
  build_slice "$(uname -m)" "$bin"
fi

codesign --force --sign - --identifier org.minicloud.host.server "$bin/minicloud-server"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
echo "$app"
