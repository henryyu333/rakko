//go:build darwin

package shell

// Real-window proof for the desktop otter and the 便利贴 window, run only
// under RAKKO_BASKET_SMOKE=1 (the shared TestMain hosts the app loop). Shots
// land in /tmp/rakko-pet/; the instance works in the smoke data dir and
// never touches ~/Library/Application Support/Rakko.

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	appcompanion "rakko/internal/app/companion"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/layout"
	"rakko/internal/platform"
	"rakko/internal/settings"
)

const petShotDir = "/tmp/rakko-pet"

// smokeArt points the otter's loader at the repository's artwork: a test
// binary resolves its resources inside internal/app/shell, where nothing
// ships. The smoke harness only runs locally, where the brand files are
// present.
func smokeArt(t *testing.T) {
	t.Helper()
	old := launchSeams.CompanionSeams
	launchSeams.CompanionSeams = func() appcompanion.Seams {
		seams := old()
		seams.OtterDir = func() string { return "../../../resources/otter" }
		return seams
	}

	t.Cleanup(func() {
		launchSeams.CompanionSeams = old
	})
	// The shared fixture may already hold a companion built from the old
	// seams; drop it so the next start reads this artwork path.
	onMain(func() {
		if smokeRakko != nil && smokeRakko.petF != nil {
			smokeRakko.petF.Close()
			smokeRakko.petF = nil
		}
	})
	if appcompanion.NewWithSeams(nil, launchSeams.CompanionSeams()).ArtAvailable() == false {
		t.Skip("resources/otter is not in this checkout (public build)")
	}
}

// petShot captures one window of this process into petShotDir.
func petShot(t *testing.T, win *mygo.Window, name string) string {
	t.Helper()
	if win == nil {
		t.Fatalf("%s: no window", name)
	}
	num := platform.WindowNumber(win.NativeHandle())
	if num == 0 {
		t.Fatalf("%s: window has no CGWindowID", name)
	}
	time.Sleep(500 * time.Millisecond) // let the drawn frame settle
	if err := os.MkdirAll(petShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(petShotDir, name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, path)
	return path
}

// petRegionShot captures what is behind and around the otter's window: the
// wallpaper and the Dock make its place readable.
func petRegionShot(t *testing.T, a *rakko, name string) string {
	t.Helper()
	var r mygo.Rectangle
	onMain(func() {
		if _, frame, ok := a.companionFeature().PetFrameForTest(); ok {
			r = frame
		}
	})
	if r.Width == 0 {
		t.Fatalf("%s: the otter has no frame", name)
	}
	if err := os.MkdirAll(petShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pad := 160
	path := filepath.Join(petShotDir, name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", "-R",
		fmt.Sprintf("%d,%d,%d,%d", max(r.X-pad, 0), max(r.Y-pad, 0), r.Width+2*pad, r.Height+2*pad),
		path).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, path)
	return path
}

// petAdvanceToRest runs the settle's frames to the end, as the monitor
// would.
func petAdvanceToRest(t *testing.T, a *rakko) {
	t.Helper()
	for range 200 {
		done := false
		onMain(func() {
			f := a.companionFeature()
			done = f.AtRestForTest()
			if !done {
				f.AdvanceForTest(time.Now())
			}
		})
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the otter never came to rest")
}

// TestSmokePetDesktop puts the otter on the desktop: standing, carried,
// seated, holding a catch, with its right-click menu written beside the
// shots.
func TestSmokePetDesktop(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to capture the desktop otter")
	}
	smokeArt(t)
	a := resetShellFixture(t)
	if problem := onMainProblem(func() string {
		if a.win != nil {
			a.hide(hideExplicit)
		}
		a.settings.Pet = settings.PetSettings{Shown: true, Size: settings.PetSizeMedium}
		a.settings.PetPos = nil
		a.settings.PetDisplay = ""
		a.companionFeature().Close()
		a.companionFeature().Start()
		if !a.companionFeature().Visible() {
			return "the otter did not start"
		}
		primary := mygo.Screen.PrimaryDisplay()
		area := primary.WorkArea
		f := a.companionFeature()
		w, h := f.PetSizeForTest(settings.PetSizeMedium)
		f.SetPetPlacementForTest(primary.ID, appcompanion.DefaultSpotForTest(area, w, h))
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}
	time.Sleep(time.Second)
	if !a.companionFeature().Visible() || a.companionFeature().PetWindowForTest() == nil {
		t.Fatal("the otter window did not open")
	}
	petShot(t, a.companionFeature().PetWindowForTest(), "pet-desktop")
	petRegionShot(t, a, "pet-desktop-region")

	// Carried: the press the pointer session arms, and the frame the tick
	// applies — the same two calls a real drag makes.
	onMain(func() {
		f := a.companionFeature()
		_, frame, _ := f.PetFrameForTest()
		f.PressPetForTest(30, 40)
		f.LockPetMoveForTest(44, -120)
		f.Tick(time.Now(), mygo.Point{X: frame.X + 120, Y: frame.Y + 60}, true)
	})
	time.Sleep(500 * time.Millisecond)
	petShot(t, a.companionFeature().PetWindowForTest(), "pet-carried")
	if pose := a.companionFeature().PetDrawnForTest(); pose != appcompanion.PetLifted {
		t.Fatalf("carried pose = %q, want %q", pose, appcompanion.PetLifted)
	}

	// Seated on the work area's floor: the release near the Dock's top.
	onMain(func() {
		f := a.companionFeature()
		display, frame, _ := f.PetFrameForTest()
		area := f.AreaForTest(display)
		f.SetPressFlagsForTest(false, false)
		f.Release(mygo.Point{X: frame.X + 10, Y: area.Y + area.Height - 8})
	})
	petAdvanceToRest(t, a)
	petShot(t, a.companionFeature().PetWindowForTest(), "pet-seated")
	petRegionShot(t, a, "pet-seated-region")
	if problem := onMainProblem(func() string {
		f := a.companionFeature()
		display, frame, _ := f.PetFrameForTest()
		area := f.AreaForTest(display)
		if frame.Y+frame.Height != area.Y+area.Height {
			return fmt.Sprintf("the otter is not on the floor: %+v vs %+v", frame, area)
		}
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}

	// A catch: the same path a drop on the otter takes, with a real file.
	p := writeSmokePNG(t, t.TempDir(), "接住.png", 320, 240)
	u := (&url.URL{Scheme: "file", Path: p}).String()
	onMain(func() {
		a.companionFeature().Receive(transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, []byte(u)))))
		a.companionFeature().RepaintForTest()
	})
	time.Sleep(300 * time.Millisecond)
	petShot(t, a.companionFeature().PetWindowForTest(), "pet-caught")

	// The right-click menu's items, as the view builds them. The native
	// menu is AppKit's own, so the evidence is its content.
	var lines []string
	if problem := onMainProblem(func() string {
		_, frame, _ := a.companionFeature().PetFrameForTest()
		view := ui.NewTester(a.companionFeature().ViewForTest, frame.Width, frame.Height)
		view.Frame()
		if err := view.RightClick("海獭"); err != nil {
			return fmt.Sprintf("the otter's menu did not open: %v", err)
		}
		lines = view.Menu()
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}
	body := ""
	for _, line := range lines {
		body += line + "\n"
	}
	if err := os.MkdirAll(petShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(petShotDir, "pet-menu.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("otter menu items: %v", lines)
	if len(lines) < 4 {
		t.Fatalf("the otter's menu is short: %v", lines)
	}
	onMain(func() { a.companionFeature().Close() })
}

// TestSmokeNoteCardAndWindow proves the 便利贴 card and its real window:
// the card's tap opens it, what was typed is on screen, and the window
// outlives the panel.
func TestSmokeNoteCardAndWindow(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to capture the note card and window")
	}
	a := dropSmokeRakko(t)
	onMain(func() {
		if a.note != nil && a.note.Window() != nil {
			a.note.Close()
		}
		a.settings.Pet = settings.PetSettings{Shown: true, Size: settings.PetSizeMedium}
		a.mutateTools(func(l *layout.Layout) {
			l.AddCardSize("note", 2, 1)
			l.MoveCard("note", 0)
			l.SetCardSize("note", 2, 1)
		})
	})
	expandRakko(t, a)
	onMain(func() { a.setTab(pageTools) })
	time.Sleep(700 * time.Millisecond)
	onMain(func() {
		a.syncWindowFrame()
		a.win.Invalidate()
	})
	time.Sleep(300 * time.Millisecond)
	petShot(t, a.win, "note-card-2x1")

	var opened bool
	onMain(func() { opened = a.runToolCard("note") })
	if !opened || a.note == nil || a.note.Window() == nil {
		t.Fatal("the note card did not open its window")
	}
	onMain(func() {
		a.note.SeedText("# 周五发版前\n– 改 README 顶栏描述\n– 补 v1.13 截图\n– 问 Codex 额度为什么 5 小时窗口跳\n– [ ] 桌宠姿态验收")
		a.note.Invalidate()
	})
	petShot(t, a.note.Window(), "note-window")

	// The panel folds away; the window stays, with what it holds.
	onMain(func() { a.hide(hideExplicit) })
	time.Sleep(400 * time.Millisecond)
	var up bool
	onMain(func() { up = a.note.Window() != nil && a.note.Window().IsVisible() })
	if !up {
		t.Fatal("the note window went away with the panel")
	}
	petShot(t, a.note.Window(), "note-window-panel-closed")
	// The card and its heading after the note has text: the wide form
	// shows the heading and its preview lines.
	onMain(func() {
		a.note.Close()
		a.mutateTools(func(l *layout.Layout) { l.SetCardSize("note", 2, 1) })
	})
	time.Sleep(400 * time.Millisecond)
	expandRakko(t, a)
	onMain(func() {
		a.setTab(pageTools)
		a.syncWindowFrame()
		a.win.Invalidate()
	})
	time.Sleep(500 * time.Millisecond)
	onMain(a.syncWindowFrame)
	petShot(t, a.win, "note-card-with-note")
	onMain(func() {
		if a.note != nil {
			a.note.Shutdown()
		}
		a.note = nil
		a.hide(hidePassive)
	})
}

// TestSmokePetSettings captures the 桌宠 group in the real Settings window.
func TestSmokePetSettings(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to capture the desktop otter's settings")
	}
	smokeArt(t)
	a := resetShellFixture(t)
	var oldDir string
	onMain(func() {
		oldDir = a.dataDir
		a.dataDir = t.TempDir()
		prefs, _ := settings.Load(a.dataDir)
		a.settings = prefs
		a.prefsFeature().Open()
		a.prefsFeature().SetPage(appprefs.PageNotch)
		a.prefsFeature().SetScrollForTest(0)
	})
	t.Cleanup(func() {
		onMain(func() {
			a.dataDir = oldDir
			a.settings = settings.Default()
		})
	})
	if a.prefsWindow() == nil {
		t.Fatal("the Settings window did not open")
	}
	time.Sleep(700 * time.Millisecond)
	petShot(t, a.prefsWindow(), "pet-settings")
	onMain(func() {
		if a.prefsWindow() != nil {
			a.prefsWindow().Close()
			a.prefsFeature().WindowClosed()
		}
	})
}
