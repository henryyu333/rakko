//go:build windows

package main

// selfRenameBundle is a no-op on Windows: NSIS installs land at their final
// name, and an update replaces files in place.
func selfRenameBundle() {}
