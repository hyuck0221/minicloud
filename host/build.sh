#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
app="$PWD/build/minicloud.app"
bin="$app/Contents/MacOS"
icons=$(mktemp -d)
trap 'rm -rf "$icons"' EXIT
mkdir -p "$bin" "$app/Contents/Resources" "$icons/minicloud.iconset"
swift mac/Icon.swift web/favicon.svg "$icons/minicloud.iconset"
iconutil -c icns "$icons/minicloud.iconset" -o "$app/Contents/Resources/minicloud.icns"
cp mac/Info.plist "$app/Contents/"
go build -trimpath -o "$bin/minicloud-server" .
swiftc -parse-as-library -O mac/Host.swift mac/TrustGuide.swift -o "$bin/minicloud"
codesign --force --sign - "$bin/minicloud-server"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
echo "$app"
