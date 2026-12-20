//go:build darwin

package shell

// The smoke harness: the real app loop, a temporary data directory, and
// the native checks that need a window server. The basket's own behaviour
// lives in internal/app/tray; this file keeps the harness and the one test
// that proves its card is a real window.

import (
	"context"
	"fmt"
	"image"
	"os"
	"testing"
	"time"

	"rakko/internal/agentnotify"

	"github.com/egoist/mygo"

	appnote "rakko/internal/app/note"
	"rakko/internal/lyrics"
	filenote "rakko/internal/note"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// TestMain keeps go test hermetic by default; with RAKKO_BASKET_SMOKE=1 it
// runs the real app loop so the basket's native window can be inspected
// (CGWindowListCopyWindowInfo) and screenshotted. The test instance uses a
// temporary data dir and never touches ~/Library/Application Support/Rakko.
func TestMain(m *testing.M) {
	// The agent-notify and approval smokes run this same test binary as the
	// hook client, so the server and the client are one file and the peer
	// check passes for the same reason it does in the installed app.
	if agentnotify.RunHookCLI(os.Args[1:], os.Stdin) {
		os.Exit(0)
	}
	if agentnotify.RunApproveCLI(os.Args[1:], os.Stdin, os.Stdout) {
		os.Exit(0)
	}
	basket := os.Getenv("RAKKO_BASKET_SMOKE") == "1"
	// The approval smoke drives the real socket through onMain, so it needs
	// the app loop even when the basket suite is not selected.
	approve := os.Getenv("RAKKO_APPROVE_SMOKE") == "1"
	// A group narrows the run before the app loop starts; with no group the
	// whole suite runs as before.
	if basket {
		applySmokeGroup()
	}
	// The agent-notify code reads a home directory; tests get a temporary
	// one so no test can see the real ~/.claude, ~/.codex or any other
	// tool configuration.
	home, err := os.MkdirTemp("", "rakko-test-home-")
	if err != nil {
		panic(err)
	}
	launchSeams.UsageHome = func() (string, error) { return home, nil }
	// No test asks lrclib.net: the home page's lyrics seam answers "none".
	// Tests that need synced lines fill the page's cache or override this.
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		return lyrics.Result{None: true}, nil
	}
	if !basket && !approve {
		launchSeams.NoteSeams = func() appnote.Seams {
			s := appnote.DefaultSeams()
			s.WatchFile = func(string, func()) (*filenote.Watch, error) { return nil, nil }
			return s
		}
		os.Exit(finishTestRun(m.Run()))
	}
	dir, err := os.MkdirTemp("", "rakko-fix-smoke-")
	if err != nil {
		panic(err)
	}
	s, err := store.Open(dir)
	if err != nil {
		panic(err)
	}
	smokeDataDir = dir
	smokeRakko = &rakko{store: s, dataDir: dir, settings: settings.Default(), stop: make(chan struct{})}
	mygo.App.SetName(AppName)
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		if err := platform.Init(); err != nil {
			panic(err)
		}
		go func() {
			code := finishTestRun(m.Run())
			mygo.App.Quit()
			os.Exit(code)
		}()
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}

// finishTestRun fails a run that saved settings.json into the package
// directory: the file belongs in the instance's data directory, and a test
// fixture without one must use a temporary directory.
func finishTestRun(code int) int {
	if _, err := os.Stat(settings.FileName); err == nil {
		fmt.Fprintf(os.Stderr, "shell tests wrote %s into the package directory; use a temp data directory\n", settings.FileName)
		if code == 0 {
			code = 1
		}
	}
	return code
}

var (
	smokeRakko   *rakko
	smokeDataDir string // the harness data directory resetShellFixture restores
)

// onMain runs fn on the app's main thread and waits for it. Only reachable
// in the smoke harness where the app loop is up.
func onMain(fn func()) {
	done := make(chan struct{})
	mygo.RunOnMain(func() {
		// A callback that calls t.Fatal would abandon this goroutine; the
		// deferred close keeps the caller from waiting forever. The test
		// still fails, just later.
		defer close(done)
		fn()
	})
	<-done
}

// TestBasketWindowShownAndPlaced proves the summoned card is a real window:
// WindowServer sees it, its frame is the basket placement rect, and it
// sits inside the display's visible area. Run with RAKKO_BASKET_SMOKE=1.
func TestBasketWindowShownAndPlaced(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	a := resetShellFixture(t)
	cursor := mygo.Screen.CursorScreenPoint()
	onMain(func() {
		// Place near the cursor the way a shake at that point would.
		a.trayFeature().ShowBasket(cursor)
	})
	if a.trayFeature().BasketWindowHandle() == 0 {
		t.Fatal("basket window was not created")
	}
	defer onMain(a.trayFeature().CloseBasketForTest)
	want := a.trayFeature().BasketFrame()
	num := platform.WindowNumber(a.trayFeature().BasketWindowHandle())
	if num == 0 {
		t.Fatal("basket window has no CGWindowID")
	}
	t.Logf("basket CGWindowID=%d frame=%+v — screencapture -l %d shots it", num, want, num)
	// RAKKO_BASKET_HOLD=1 keeps the card up so an external
	// `screencapture -l <id>` can run against the live window.
	if os.Getenv("RAKKO_BASKET_HOLD") != "" {
		time.Sleep(8 * time.Second)
	}
	// WindowServer can report a transient frame while the window orders in;
	// poll until it matches the requested rect.
	var got platform.Rect
	match := false
	for i := range 60 {
		onMain(func() {
			var ok bool
			got, ok = platform.WindowScreenRect(num)
			match = ok && int(got.Width) == want.Width && int(got.Height) == want.Height &&
				int(got.X) == want.X && int(got.Y) == want.Y
		})
		if match {
			break
		}
		if i == 59 {
			t.Fatalf("window %d never settled to %+v; last seen %+v", num, want, got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	onMain(func() {
		t.Logf("basket frame=%+v", a.trayFeature().BasketFrame())
	})
}

// opaqueBounds is the bounding box of the non-transparent pixels; the gated
// smoke tests use it to size up real-window screenshots.
func opaqueBounds(img image.Image) image.Rectangle {
	b := img.Bounds()
	box := image.Rectangle{}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, alpha := img.At(x, y).RGBA(); alpha > 0 {
				if box.Empty() {
					box = image.Rect(x, y, x+1, y+1)
					continue
				}
				if x < box.Min.X {
					box.Min.X = x
				}
				if y < box.Min.Y {
					box.Min.Y = y
				}
				if x+1 > box.Max.X {
					box.Max.X = x + 1
				}
				if y+1 > box.Max.Y {
					box.Max.Y = y + 1
				}
			}
		}
	}
	return box
}
