#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
export MACOSX_DEPLOYMENT_TARGET=14.0
if [[ "${1:-}" == test ]]; then
    xcrun swiftc macos/{Stream,Display}.swift macos/Tests/main.swift -o bin/check-mac
    shift
    exec bin/check-mac "$@"
fi

app=bin/PICOConnectProtector.app
mkdir -p "$app/Contents/"{MacOS,Resources}
cp macos/Info.plist "$app/Contents/"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
icons="$tmp/Protector.iconset"
mkdir "$icons"
for size in 16 32 128 256 512; do
    sips -z "$size" "$size" frontend/icon.png --out "$icons/icon_${size}x${size}.png" >/dev/null
    double=$((size*2))
    sips -z "$double" "$double" frontend/icon.png --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icons" -o "$app/Contents/Resources/Protector.icns"
xcrun swiftc -O macos/*.swift -o "$app/Contents/MacOS/PICOConnectProtector"
codesign -s - --force "$app"
codesign --verify --deep --strict "$app"
echo "$app"
