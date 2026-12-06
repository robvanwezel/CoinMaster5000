// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

//go:build !darwin

package main

// resolveFileReferenceURL is a no-op off macOS: Explorer drags always carry
// ordinary filesystem paths, so the "/.file/id=…" pseudo-path never appears.
func resolveFileReferenceURL(string) string { return "" }
