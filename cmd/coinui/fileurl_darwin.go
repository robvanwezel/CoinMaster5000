// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

//go:build darwin

package main

import (
	"github.com/golang-gui/goui/platform/darwin/frameworks/appkit"
	"github.com/golang-gui/goui/platform/darwin/frameworks/foundation"
)

// resolveFileReferenceURL turns a decoded macOS file-reference pseudo-path
// ("/.file/id=<volume>.<file>") into the real filesystem path. AppKit hands
// such URLs out of drag sessions when the dragged item is identified by file
// id rather than path; NSURL -path resolves them against the volume catalog.
// Returns "" when resolution fails. Pure Go via GOUI's purego bindings — no
// CGO, no Apple-events permission needed.
func resolveFileReferenceURL(pseudoPath string) string {
	var resolved string
	foundation.AutoReleasePool(func() {
		s := foundation.ToNSString("file://" + pseudoPath)
		url := appkit.NSURLClassId.URLWithString(s)
		if url.IsNil() {
			return
		}
		resolved = url.Path()
	})
	return resolved
}
