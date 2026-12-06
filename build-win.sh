#!/bin/sh
# SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
# SPDX-License-Identifier: MIT
# Cross-compile the CoinMaker5000 desktop app for Windows from macOS or Linux.
# GOUI is pure Go, so CGO stays off and no Windows toolchain is needed.
#
# Usage: ./build-win.sh [arch]    arch: amd64 (default, and the only
#                                 architecture GOUI's Windows backend supports)
set -eu

arch=${1:-amd64}
if [ "$arch" != amd64 ]; then
	# GOUI's Windows backend (COM/syscall ABI shims) is amd64-only; building
	# windows/arm64 fails deep inside its dependencies with a confusing error.
	echo "error: Windows builds support amd64 only (GOUI limitation)" >&2
	exit 1
fi
cd "$(dirname "$0")"

out=dist/coinui-windows-$arch.exe
CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "$out" ./cmd/coinui

# The brass HDRI is resolved relative to the executable at runtime; ship it
# beside the binary.
mkdir -p dist/assets
cp assets/environment.hdr dist/assets/environment.hdr

echo "built $out ($(du -h "$out" | cut -f1)) + dist/assets/environment.hdr"
