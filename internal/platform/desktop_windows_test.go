//go:build windows

package platform

// One marker for every Windows test that needs a real, visible desktop
// session. The SSH runner clears RAKKO_WIN_DESKTOP, so the headless
// `go test ./internal/...` pass skips these tests with a printed reason
// instead of waiting on a window that can never become visible. The desktop
// queue sets it.

import (
	"os"
	"testing"
)

func requireWindowsDesktop(t *testing.T) {
	t.Helper()
	if os.Getenv("RAKKO_WIN_DESKTOP") != "1" {
		t.Skip("needs an interactive Windows desktop; run with RAKKO_WIN_DESKTOP=1 on the logged-on session")
	}
}
