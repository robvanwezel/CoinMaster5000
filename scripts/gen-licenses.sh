#!/bin/sh
# SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
# SPDX-License-Identifier: MIT
# Regenerate THIRD-PARTY-LICENSES.md from the modules actually linked into
# the shipped binaries (every build target we distribute), with the full
# license text of each dependency. Run from the repo root after any change
# to go.mod:  ./scripts/gen-licenses.sh
set -eu
cd "$(dirname "$0")/.."

out=THIRD-PARTY-LICENSES.md

# Modules imported into either command, across all distributed targets.
mods=$(for t in "darwin arm64" "darwin amd64" "windows amd64" "linux amd64" "linux arm64"; do
	set -- $t
	for c in ./cmd/coinmaker ./cmd/coinui; do
		GOOS=$1 GOARCH=$2 go list -deps -f '{{if .Module}}{{.Module.Path}}{{end}}' "$c" 2>/dev/null
	done
done | grep '\.' | grep -v '^coinmaker5000' | sort -u)

classify() { # $1 = license file
	head -3 "$1" | grep -qi "apache license" && { echo "Apache-2.0"; return; }
	head -3 "$1" | grep -qi "mit license" && { echo "MIT"; return; }
	head -10 "$1" | grep -qi "redistribution and use" && { echo "BSD-3-Clause"; return; }
	head -5 "$1" | grep -q "provided 'as-is'" && { echo "zlib"; return; }
	head -5 "$1" | grep -qi "bsd" && { echo "BSD-3-Clause"; return; }
	echo "unknown (see text)"
}

licfile() { # $1 = module dir
	for f in LICENSE LICENSE.txt LICENSE.md COPYING COPYING.md; do
		[ -f "$1/$f" ] && { echo "$1/$f"; return; }
	done
	echo ""
}

{
	echo "# Third-party licenses"
	echo
	# REUSE-IgnoreStart
	echo "<!-- SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel> -->"
	echo "<!-- SPDX-License-Identifier: MIT -->"
	# REUSE-IgnoreEnd
	echo
	echo "CoinMaker5000 is licensed under the MIT license (see \`LICENSE\`). It"
	echo "statically links the following third-party Go modules."
	echo "Their full license texts are reproduced below."
	echo
	echo "Regenerate this file with \`./scripts/gen-licenses.sh\`."
	echo
	echo "| Module | Version | License |"
	echo "|---|---|---|"
	for m in $mods; do
		v=$(go list -m -f '{{.Version}}' "$m")
		d=$(go list -m -f '{{.Dir}}' "$m")
		l=$(licfile "$d")
		[ -n "$l" ] && lic=$(classify "$l") || lic="MISSING - check upstream"
		echo "| $m | $v | $lic |"
	done
	echo
	for m in $mods; do
		v=$(go list -m -f '{{.Version}}' "$m")
		d=$(go list -m -f '{{.Dir}}' "$m")
		l=$(licfile "$d")
		echo "---"
	echo
		echo "## $m $v"
		echo
		if [ -n "$l" ]; then
			echo "License file: \`$(basename "$l")\`"
			echo
			echo '```'
			cat "$l"
			echo '```'
		else
			echo "**No license file found in the module; check the upstream repository.**"
		fi
		echo
	done
} > "$out"

echo "wrote $out ($(grep -c '^## ' "$out") dependencies)"
