//go:build windows

package prefs

// The permission probes and the guide's move are macOS-only. The Windows
// seams keep the compile-time shape: no permission is ever granted, so the
// walk stays idle and the page is absent, and the guide never offers a
// move.

import (
	"os"
	"os/exec"
)

// defaultSeams is the real OS seam set.
func defaultSeams() Seams {
	s := baseSeams()
	s.ActivateSelf = func() {}
	s.AccessibilityRequest = func() bool { return true }
	s.OpenPrivacyPane = func() {}
	s.FullDiskProbe = func() bool { return false }
	s.FullDiskRequest = func() bool { return false }
	s.AccessibilityProbe = func() bool { return true }
	s.ScreenCaptureProbe = func() bool { return true }
	s.ScreenCaptureRequest = func() bool { return true }
	s.RelaunchStart = func(p RelaunchPlan) error {
		return exec.Command(p.Exec, p.Args...).Start()
	}
	s.MoveExecutable = os.Executable
	s.MoveHome = os.UserHomeDir
	s.MoveApplicationsDir = func() string { return "" }
	s.MoveTrash = func(string) (string, error) { return "", nil }
	s.MoveCopyOnly = func(string) bool { return false }
	s.MoveCopyBundle = func(string, string, func(string) (string, error)) error { return nil }
	s.MoveStripQuarantine = func(string) (string, error) { return "", nil }
	return s
}
