//go:build !darwin

package main

// resolveFileReferenceURL is a no-op off macOS: Explorer drags always carry
// ordinary filesystem paths, so the "/.file/id=…" pseudo-path never appears.
func resolveFileReferenceURL(string) string { return "" }
