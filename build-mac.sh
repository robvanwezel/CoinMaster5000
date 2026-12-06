#!/bin/sh
# SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
# SPDX-License-Identifier: MIT
# Build the CoinMaker5000 desktop app for macOS. Runnable from macOS or
# Linux (Go cross-compiles AppKit calls via purego; CGO stays off).
#
# Usage: ./build-mac.sh [arch]    arch: arm64 (default) or amd64
set -eu

arch=${1:-}
if [ -z "$arch" ]; then
	arch=$(uname -m)
	case $arch in
	x86_64) arch=amd64 ;;
	esac
fi
case $arch in
amd64 | arm64) ;;
*)
	echo "usage: $0 [amd64|arm64]" >&2
	exit 1
	;;
esac

cd "$(dirname "$0")"

out=dist/coinui-darwin-$arch
CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "$out" ./cmd/coinui

# The brass HDRI is resolved relative to the executable at runtime; ship it
# beside the binary.
mkdir -p dist/assets
cp assets/environment.hdr dist/assets/environment.hdr

# Locally built macOS binaries are ad-hoc signed by the Go linker already;
# re-sign explicitly so Gatekeeper accepts the copied binary on other Macs
# after unquarantine (unsigned/ad-hoc keeps working locally).
if [ "$(uname -s)" = "Darwin" ] && command -v codesign >/dev/null 2>&1; then
	codesign --force --sign - "$out"
fi

echo "built $out ($(du -h "$out" | cut -f1)) + dist/assets/environment.hdr"
