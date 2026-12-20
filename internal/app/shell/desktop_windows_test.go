//go:build windows

package shell

// The shell's Windows live tests use the same desktop marker as the
// platform package: rw desk sets RAKKO_WIN_DESKTOP=1 for the logged-on
// session; rw go/run clear it so a headless run skips them with a reason.

import (
	"os"
	"testing"
)

func windowsDesktop() bool { return os.Getenv("RAKKO_WIN_DESKTOP") == "1" }

func requireWindowsDesktop(t *testing.T) {
	t.Helper()
	if !windowsDesktop() {
		t.Skip("needs an interactive Windows desktop; run through rw desk (RAKKO_WIN_DESKTOP=1)")
	}
}
