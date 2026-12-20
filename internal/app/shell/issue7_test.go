package shell

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	appcapture "rakko/internal/app/capture"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
)

func TestScreenshotTimeoutRestoresMousePassThrough(t *testing.T) {
	// The failed shot closes by handing the keyboard back; whether this app
	// is active is the platform's answer, and on Windows that answer
	// dispatches to the app loop, which a headless test does not run. The
	// seam the other headless tests already replace says "not active", so
	// the hand-back stops at the same guard production uses.
	origActive := launchSeams.AppIsActive
	launchSeams.AppIsActive = func() bool { return false }
	t.Cleanup(func() { launchSeams.AppIsActive = origActive })

	a := &rakko{settings: settings.Default()}
	a.prefsFeature().SetShortcutStateForTest(map[appprefs.ShortcutKind]string{}, map[appprefs.ShortcutKind]bool{}, 0, appprefs.ShortcutNone, time.Time{})
	a.syncMousePassThrough()
	if !a.ignoringMouse {
		t.Fatal("precondition: idle rakko should ignore mouse")
	}

	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.Preflight = func() bool { return true }
		s.Capture = func(int, string) error { return context.DeadlineExceeded }
	})
	f.StartScreenshotNow()
	if f.ShotActive() {
		t.Fatalf("a shot is active after timed-out capture")
	}
	if !a.ignoringMouse {
		t.Fatalf("a.ignoringMouse = false after failed capture, want true")
	}
}

func TestWriteDiagnosticsIncludesRequiredStateAndStacks(t *testing.T) {
	origDispatch := launchSeams.RunOnMain
	t.Cleanup(func() { launchSeams.RunOnMain = origDispatch })
	launchSeams.RunOnMain = func(fn func()) { fn() }

	a := &rakko{
		visible:       true,
		peeking:       false,
		ignoringMouse: false,

		blankFrame:      true,
		blankQueued:     true,
		idleIslandDrawn: true,
		frame:           mygo.Rectangle{X: 3140, Y: 7, Width: 120, Height: 30},
	}
	a.prefsFeature().SetShortcutStateForTest(
		map[appprefs.ShortcutKind]string{appprefs.ShortcutToggle: "Option+Space"},
		map[appprefs.ShortcutKind]bool{appprefs.ShortcutToggle: false},
		3, appprefs.ShortcutNone, time.Time{})
	dir := t.TempDir()
	path, err := writeDiagnostics(a, dir)
	if err != nil {
		t.Fatalf("writeDiagnostics: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	text := string(data)
	for _, want := range []string{
		"MainThreadResponsive: true",
		"IgnoringMouse (a.ignoringMouse): false",
		"NativeIgnoresMouse (ignoresMouseEvents): false",
		"Visible (a.visible): true",
		"Peeking (a.peeking): false",
		"ShotActive (a.shot != nil): false",
		"BlankState: frame=true queued=true ready=false idleIslandDrawn=true",
		"CachedFrame (a.frame): {X:3140 Y:7 Width:120 Height:30}",
		"TargetFrame (a.targetFrame):",
		"ShortcutFires: count=3 lastKind=0",
		`accel="Option+Space"`,
		"--- Goroutine Stacks ---",
		"TestWriteDiagnosticsIncludesRequiredStateAndStacks",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostics output missing %q:\n%s", want, text)
		}
	}

	// Also verify timeout path when main thread is unresponsive.
	launchSeams.RunOnMain = func(func()) {} // drops callback
	start := time.Now()
	path2, err := writeDiagnostics(a, dir)
	if err != nil {
		t.Fatalf("writeDiagnostics unresponsive: %v", err)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatalf("expected ~1s timeout when main thread unresponsive")
	}
	data2, _ := os.ReadFile(path2)
	if !strings.Contains(string(data2), "MainThreadResponsive: false") {
		t.Fatalf("expected MainThreadResponsive: false, got:\n%s", string(data2))
	}
}

func TestFormatDiagnosticsReportsWindowOcclusion(t *testing.T) {
	text := formatDiagnostics(diagSnapshot{MainThreadOK: true, HasOccluded: true, WindowOccluded: true, HasNativeBounds: true}, nil)
	for _, want := range []string{"WindowOccluded: true", "NativeBounds (win.Bounds):", "MainIdleCapsule: exists=false"} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostics missing %q:\n%s", want, text)
		}
	}
}
