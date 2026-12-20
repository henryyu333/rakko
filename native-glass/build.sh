#!/bin/sh
# Invoked by go generate from internal/platform. MyGo signs Mach-O resources.
set -eu
cd "$(dirname "$0")"
out=../resources/darwin-arm64/RakkoGlass.dylib
sdk=$(xcrun --sdk macosx --show-sdk-version)
if [ "${sdk%%.*}" -lt 26 ] || ! xcrun --find swiftc >/dev/null 2>&1; then
    rm -f "$out"
    echo "Liquid Glass unavailable with this SDK. Using the standard renderer."
    exit 0
fi
mkdir -p "$(dirname "$out")"
tmp=$(mktemp -d "$PWD/.glass.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
xcrun swiftc -swift-version 6 -O -target arm64-apple-macosx26.0 \
    -emit-library -framework AppKit GlassMaterial.swift GlassBridge.swift \
    -Xlinker -install_name -Xlinker '@rpath/RakkoGlass.dylib' \
    -o "$tmp/RakkoGlass.dylib"
mv "$tmp/RakkoGlass.dylib" "$out"
