//go:build darwin

package prefs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"rakko/internal/platform"
)

// defaultSeams is the real OS seam set.
func defaultSeams() Seams {
	s := baseSeams()
	s.ActivateSelf = platform.ActivateSelf
	s.AccessibilityRequest = platform.RequestAccessibility
	s.OpenPrivacyPane = platform.OpenPrivacySecurityPane
	s.FullDiskProbe = platform.CanReadDownloads
	s.FullDiskRequest = platform.RequestFullDiskAccess
	s.AccessibilityProbe = platform.CanSendInput
	s.ScreenCaptureProbe = platform.CanCaptureScreen
	s.ScreenCaptureRequest = platform.RequestScreenCapture
	s.RelaunchStart = startRelaunch
	s.MoveExecutable = moveExecutable
	s.MoveHome = moveHome
	s.MoveApplicationsDir = moveApplicationsDir
	s.MoveTrash = platform.TrashFile
	s.MoveCopyOnly = func(bundle string) bool {
		return strings.HasPrefix(bundle, "/Volumes/") || strings.Contains(bundle, "/AppTranslocation/")
	}
	s.MoveStripQuarantine = func(bundle string) (string, error) {
		out, err := exec.Command("/usr/bin/xattr", "-dr", "com.apple.quarantine", bundle).CombinedOutput()
		return string(out), err
	}
	s.MoveCopyBundle = CopyBundle
	return s
}

// startRelaunch starts the wait-then-open plan detached from this process,
// so quitting the app does not take the waiter down with it.
func startRelaunch(p RelaunchPlan) error {
	cmd := exec.Command(p.Exec, p.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// moveExecutable is the resolved executable the guide probes.
func moveExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	return exe, nil
}

// moveHome is where ~/Downloads is looked for. RAKKO_ONBOARDING_HOME
// points it at a temporary tree for the native smoke, so a copy can "run
// from Downloads" without touching the real folder.
func moveHome() (string, error) {
	if dir := os.Getenv("RAKKO_ONBOARDING_HOME"); dir != "" {
		return dir, nil
	}
	return os.UserHomeDir()
}

// moveApplicationsDir is where the move lands. /Applications in the app;
// RAKKO_ONBOARDING_APPS points it at a temporary folder for the native
// smoke, so no test can move anything into the real Applications.
func moveApplicationsDir() string {
	if dir := os.Getenv("RAKKO_ONBOARDING_APPS"); dir != "" {
		return dir
	}
	return "/Applications"
}
