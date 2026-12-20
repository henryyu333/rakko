//go:build darwin

package shell

// Shared seams for the real-window smoke evidence: one rakko with a little
// of everything, and shots of the resident window or of the desktop around
// it. Run with RAKKO_BASKET_SMOKE=1; everything lands in /tmp/rakko-stagef-A.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	appcompanion "rakko/internal/app/companion"
	"rakko/internal/platform"
)

func stageADir(t *testing.T) string { return smokeShotDir(t, "stagef-A") }

// stageAShotRegion captures the window and the desktop around it, so an
// appearance change can be judged against what is behind the panel.
func stageAShotRegion(t *testing.T, a *rakko, name string) string {
	t.Helper()
	if a.win == nil {
		t.Fatal("no notch window")
	}
	var r mygo.Rectangle
	onMain(func() {
		if actual := a.win.Bounds(); actual.Width > 0 {
			r = actual
		} else {
			r = a.desiredFrame()
		}
	})
	time.Sleep(400 * time.Millisecond)
	if err := os.MkdirAll(stageADir(t), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stageADir(t), name+".png")
	pad := 140
	out, err := exec.Command("screencapture", "-x", "-o", "-R",
		fmt.Sprintf("%d,%d,%d,%d", r.X-pad, max(r.Y-pad, 0), r.Width+2*pad, r.Height+2*pad), path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, path)
	return path
}

// stageAShot screenshots the resident window into name.png.
func stageAShot(t *testing.T, a *rakko, name string) string {
	t.Helper()
	if a.win == nil {
		t.Fatal("no notch window")
	}
	num := platform.WindowNumber(a.win.NativeHandle())
	if num == 0 {
		t.Fatalf("%s: window has no CGWindowID", name)
	}
	time.Sleep(400 * time.Millisecond) // let the drawn frame settle
	if err := os.MkdirAll(stageADir(t), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stageADir(t), name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, path)
	return path
}

// stageARakko is the shared smoke rakko with the springs at rest.
func stageARakko(t *testing.T) *rakko {
	t.Helper()
	// The test binary's resource path follows its package directory; the
	// brand artwork lives in the repository's resources/otter.
	if _, err := os.Stat("../../../resources/otter"); err == nil {
		old := launchSeams.CompanionSeams
		launchSeams.CompanionSeams = func() appcompanion.Seams {
			seams := old()
			seams.OtterDir = func() string { return "../../../resources/otter" }
			return seams
		}

		t.Cleanup(func() { launchSeams.CompanionSeams = old })
	}
	a := redesignRakko(t)
	onMain(func() {
		a.place(mygo.Screen.CursorScreenPoint())
		a.status, a.statusKind, a.statusUntil = "", statusInfo, time.Time{}
		if a.updateF != nil {
			a.updateF.CloseForTest()
		}
		if a.fileops != nil {
			a.fileops.ClearJobForTest()
		}
		a.level, a.tab, a.tabFrom = 1, pageTray, pageTray
		a.visible = true
		a.progress, a.animationFrom = 1, 1
		a.animationStart = time.Time{}
		a.peeking = true
		a.peekProgress, a.peekFrom = 1, 1
		a.peekAnimStart = time.Time{}
		a.syncMousePassThrough()
		a.syncWindowFrame()
		a.win.Invalidate()
	})
	return a
}

// fillRakko puts a little of everything in the store: five tray items, a
// clipboard history and a playing track.
func fillRakko(t *testing.T, a *rakko) {
	t.Helper()
	files := t.TempDir()
	var paths []string
	for _, name := range []string{"报告.pdf", "截图 10.42.png", "草稿.docx", "表格.xlsx", "设计稿.png"} {
		paths = append(paths, writeFile(t, files, name, testPNGBytes(t)))
	}
	if problem := onMainProblem(func() string {
		for _, p := range paths {
			if err := a.store.AddFiles([]string{p}); err != nil {
				return err.Error()
			}
		}
		for i := range 12 {
			if err := a.store.AddClipText(fmt.Sprintf("剪贴板内容 %d · 一段足够长的文字用于检查省略", i), "com.apple.Safari"); err != nil {
				return err.Error()
			}
		}
		fakeTrack(a, true)
		a.modules = []module{nowPlayingModule{a.playerWidget()}}
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}
}
