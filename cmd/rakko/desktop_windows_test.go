//go:build windows

package main

// The live Windows tests use one marker for a real, visible desktop
// session: the desktop queue sets RAKKO_WIN_DESKTOP=1; a headless run
// clears it so these tests skip with a printed reason.

import (
	"os"
	"testing"
)

func windowsDesktop() bool { return os.Getenv("RAKKO_WIN_DESKTOP") == "1" }

func requireWindowsDesktop(t *testing.T) {
	t.Helper()
	if !windowsDesktop() {
		t.Skip("needs an interactive Windows desktop; run with RAKKO_WIN_DESKTOP=1 on the logged-on session")
	}
}
