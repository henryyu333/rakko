//go:build darwin

package shell

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"rakko/internal/store"
)

// ArmDiagnostics arms SIGUSR1 before anything else runs: the default
// action for the signal is to kill the process, and the launch that hangs is
// exactly the one whose report is wanted. The handler holds no rakko: before
// one exists, the report carries the goroutine stacks alone, which is what a
// stuck launch needs.
func ArmDiagnostics() {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGUSR1)
	go func() {
		for range ch {
			diagReport()
		}
	}()
}

func diagLogDir(*rakko) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return os.TempDir()
	}
	return filepath.Join(home, "Library", "Logs", store.DirName)
}
