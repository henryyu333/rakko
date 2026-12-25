//go:build darwin

package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo"

	appprefs "rakko/internal/app/prefs"
	"rakko/internal/platform"
	"rakko/internal/settings"
)

// TestSettingsWindowAnswersClicksAndScroll is the regression test for the
// class-level swizzle leak: the notch overlay's native patches used to be
// installed on the shared mygo classes, so every window inherited them and
// the Settings window's controls and scroll container went dead. The
// remaining patch (constrainFrameRect:toScreen:) gates on the window
// pointer; this test proves a real Settings window still answers clicks
// everywhere and scrolls its content next to the notch overlay. Run with
// RAKKO_BASKET_SMOKE=1 (the shared real-app harness); uses a temporary
// data dir and never the user's Rakko data.
func TestSettingsWindowAnswersClicksAndScroll(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	a := resetShellFixture(t)
	// A writable data dir with the real defaults, so the window shows what a
	// user sees (the zero value would render every switch off).
	a.dataDir = t.TempDir()
	a.settings, _ = settings.Load(a.dataDir)
	onMain(func() {
		a.newNotchWindow()
		a.place(mygo.Screen.CursorScreenPoint())
		a.syncMousePassThrough() // idle: the overlay ignores the mouse
		a.win.ShowInactive()
		a.prefsFeature().Open()
	})
	if a.win == nil || a.prefsWindow() == nil {
		t.Fatal("expected both the notch overlay and the Settings window")
	}
	defer onMain(func() {
		if a.prefsWindow() != nil {
			a.prefsWindow().Close()
		}
	})
	// Give AppKit a beat to order the windows in and run the first frames.
	time.Sleep(300 * time.Millisecond)

	notch := a.win.NativeHandle()
	settings := a.prefsWindow().NativeHandle()
	// Class hygiene: the patches gate on window/view pointers inside one
	// shared-class method — no subclassing, no reclassing, so every window
	// keeps its stock mygo class (a reclass would break AppKit's KVO
	// isa-swizzling on the titlebar view).
	t.Logf("notch class=%s settings class=%s", platform.WindowClassName(notch), platform.WindowClassName(settings))
	if cls := platform.WindowClassName(settings); cls != "MyGoWindow" {
		t.Fatalf("Settings window class %q, want plain MyGoWindow", cls)
	}
	if cls := platform.WindowClassName(notch); cls != "MyGoPanel" {
		t.Fatalf("notch window class %q, want plain MyGoPanel", cls)
	}

	// Hit-test, while the notch is idle: the Settings surface answers
	// across its content.
	onMain(func() {
		for _, p := range [][2]float64{{320, 32}, {320, 150}, {320, 250}, {120, 200}} {
			if !platform.SurfaceHitTest(settings, p[0], p[1]) {
				t.Errorf("Settings hitTest(%v,%v) rejected", p[0], p[1])
			}
		}
	})
	if t.Failed() {
		return
	}

	// Scroll: a wheel event on the Settings surface must move the tracked
	// scroll state. Use the first page that is taller than the 600pt
	// max window height; which page that is moves as the pages are trimmed.
	var before, after float32
	tall := false
	for _, page := range []appprefs.Page{appprefs.PageAIUsage, appprefs.PageShortcuts, appprefs.PageNotch, appprefs.PageAbout} {
		onMain(func() {
			a.prefsFeature().SetPage(page)
			a.prefsFeature().SetScrollForTest(0)
			a.prefsWindow().Invalidate()
		})
		time.Sleep(150 * time.Millisecond)
		onMain(func() { tall = a.prefsFeature().ScrollMaxY() > 0 })
		if tall {
			break
		}
	}
	if !tall {
		t.Fatal("no Settings page is taller than the window, so the scroll path cannot be exercised")
	}
	time.Sleep(150 * time.Millisecond)
	onMain(func() {
		a.prefsWindow().Invalidate()
		before = a.prefsFeature().ScrollY()
		if !platform.SurfaceScroll(settings, 320, 300, 240) {
			t.Error("SurfaceScroll delivered no event")
		}
	})
	time.Sleep(150 * time.Millisecond)
	onMain(func() {
		a.prefsWindow().Invalidate()
		after = a.prefsFeature().ScrollY()
	})
	if after == before || a.prefsFeature().ScrollMaxY() <= 0 {
		t.Fatalf("scroll event moved nothing: ScrollState.Y stayed %v (MaxY=%v)", after, a.prefsFeature().ScrollMaxY())
	}
	t.Logf("scroll moved %v → %v (max %v)", before, after, a.prefsFeature().ScrollMaxY())

	// Screenshot the scrolled window for eyeballing; the id pins
	// `screencapture -l` to this window alone.
	if n := platform.WindowNumber(settings); n != 0 {
		dir := smokeShotDir(t, "settings")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "rakko-settings-scrolled.png")
		if err := exec.Command("screencapture", "-l", strconv.Itoa(n), "-x", out).Run(); err == nil {
			t.Logf("scrolled Settings screenshot: %s", out)
		}
	}

	// The basket is the other mygo panel: it must keep the stock surface
	// class (the graft is per-instance, and only the notch asks for it).
	onMain(func() {
		a.trayFeature().ShowBasket(mygo.Point{X: 200, Y: 300})
	})
	defer onMain(a.trayFeature().CloseBasketForTest)
	if a.trayFeature().BasketWindowHandle() == 0 {
		t.Fatal("basket window was not created")
	}
	if cls := platform.WindowClassName(a.trayFeature().BasketWindowHandle()); cls != "MyGoPanel" {
		t.Errorf("basket window class %q carries a graft it never asked for", cls)
	}
	if !platform.SurfaceHitTest(a.trayFeature().BasketWindowHandle(), 110, 80) {
		t.Error("basket surface rejected a centered hit")
	}
}

func TestSettingsClipboardAlwaysOnNative(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	stubSettingsSeams(t, false, nil, nil)
	a := &rakko{dataDir: t.TempDir(), settings: settings.Default(),
		appNames: map[string]string{}}
	onMain(func() { a.prefsFeature().Open() })
	t.Cleanup(func() {
		onMain(func() {
			if a.prefsWindow() != nil {
				a.prefsWindow().Close()
			}
		})
	})
	time.Sleep(300 * time.Millisecond)
	onMain(func() {
		a.prefsFeature().SetPage(appprefs.PageClipboard)
		a.prefsFeature().SetScrollForTest(min(400, a.prefsFeature().ScrollMaxY()))
		a.prefsWindow().Invalidate()
	})
	time.Sleep(250 * time.Millisecond)
	var id int
	onMain(func() { id = platform.WindowNumber(a.prefsWindow().NativeHandle()) })
	if id == 0 {
		t.Fatal("settings window was not published to WindowServer")
	}
	if path := shotPath("L", "after-settings-clipboard.png"); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command("screencapture", "-l", strconv.Itoa(id), "-x", "-o", path).CombinedOutput(); err != nil {
			t.Fatalf("settings screenshot: %v: %s", err, b)
		}
		t.Log(path)
	}
}

// TestSettingsWindowBlurEndsRecording proves the real window's blur hook:
// when another window takes the keyboard while a shortcut records, the
// suspended combinations come back instead of staying dead.
func TestSettingsWindowBlurEndsRecording(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	stubSettingsSeams(t, false, nil, nil)
	f := installFakeKeys(t)
	a := resetShellFixture(t)
	a.dataDir = t.TempDir()
	a.settings, _ = settings.Load(a.dataDir)
	a.appNames = map[string]string{}
	onMain(func() { a.prefsFeature().Open() })
	if a.prefsWindow() == nil {
		t.Fatal("settings window was not created")
	}
	defer onMain(func() {
		if a.prefsWindow() != nil {
			a.prefsWindow().Close()
		}
	})
	time.Sleep(300 * time.Millisecond)
	onMain(func() {
		a.prefsFeature().SetPage(appprefs.PageShortcuts)
		a.prefsFeature().StartShortcutRecording(appprefs.ShortcutToggle)
	})
	if f.has(settings.DefaultShortcutToggle) {
		t.Fatal("recording did not suspend the combination")
	}
	onMain(func() {
		a.newNotchWindow()
		a.place(mygo.Screen.CursorScreenPoint())
		a.win.ShowInactive()
		a.win.Focus() // another window of the app takes the keyboard
	})
	time.Sleep(400 * time.Millisecond)
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("losing the keyboard left the row recording")
	}
	for _, acc := range []string{"Ctrl+Alt+Space", "Ctrl+Alt+V", "Ctrl+Alt+O"} {
		if !f.has(acc) {
			t.Fatalf("losing the keyboard left %q unregistered", acc)
		}
	}
	if a.win != nil {
		onMain(a.win.Destroy)
		a.win = nil
	}
}
