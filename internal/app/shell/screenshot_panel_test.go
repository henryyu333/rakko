package shell

// The screenshot and screen-text entries as the shell sees them: the open
// panel stays in the picture, the app's keys travel with the capture, and
// the guide's keys stand down while an overlay or a scan is up.

import (
	"image"
	"image/color"
	stdpng "image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"

	appcapture "rakko/internal/app/capture"
	"rakko/internal/platform"
)

// captureTestFeature installs a capture feature with headless seams on a.
func captureTestFeature(t *testing.T, a *rakko, mutate func(*appcapture.Seams)) *appcapture.Feature {
	t.Helper()
	seams := appcapture.DefaultSeams()
	seams.Displays = func() []mygo.Display {
		return []mygo.Display{{ID: 1, Bounds: mygo.Rectangle{Width: 1000, Height: 800},
			WorkArea: mygo.Rectangle{Width: 1000, Height: 800}, ScaleFactor: 1, Primary: true}}
	}
	seams.Dispatch = func(fn func()) { fn() }
	seams.Work = func(fn func()) { fn() }
	seams.Preflight = func() bool { return true }
	seams.Capture = func(_ int, path string) error {
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		img := image.NewRGBA(image.Rect(0, 0, 10, 10))
		img.Set(0, 0, color.RGBA{A: 255})
		return stdpng.Encode(f, img)
	}
	seams.Windows = func() []platform.ScreenWindow { return nil }
	seams.CursorPoint = func() mygo.Point { return mygo.Point{X: 100, Y: 100} }
	seams.FrontPID = func() int { return 4242 }
	seams.Activate = func() {}
	seams.Layer = func(uintptr, platform.Layer) {}
	seams.OrderOverlay = func(uintptr) {}
	seams.After = func(time.Duration, func()) *time.Timer { return time.NewTimer(time.Hour) }
	seams.OpenWindow = func(*appcapture.Feature, int) {}
	seams.OpenPin = func(*appcapture.Feature, []byte, mygo.Rectangle, float64) {}
	seams.OCRPreflight = func() bool { return true }
	seams.OCRRecognize = func(string) ([]string, error) { return nil, nil }
	seams.OCRDispatch = func(fn func()) { fn() }
	seams.OCRWork = func(fn func()) { fn() }
	seams.OCRCapture = func(string) error { return nil }
	seams.OCRAfter = func(time.Duration, func()) *time.Timer { return time.NewTimer(time.Hour) }
	seams.OCRSleep = func(time.Duration) {}
	if mutate != nil {
		mutate(&seams)
	}
	f := appcapture.NewWithSeams(a, seams)
	a.capture = f
	return f
}

func TestPanelFullyOpenForCapture(t *testing.T) {
	a := &rakko{visible: true}
	a.fx.openK = 1
	if !a.PanelFullyOpen() {
		t.Fatal("fully open stable panel should stay open")
	}
	// Opened from the hover pill: the pointer still rests on the notch, so
	// peeking stays set while the panel is fully open (user report 11-17).
	hovered := &rakko{visible: true, peeking: true}
	hovered.fx.openK = 1
	if !hovered.PanelFullyOpen() {
		t.Fatal("a panel opened from the hover pill must stay open for the capture")
	}
	for name, mutate := range map[string]func(*rakko){
		"hidden":    func(s *rakko) { s.visible = false },
		"peek pill": func(s *rakko) { s.visible, s.peeking = false, true },
		"closing":   func(s *rakko) { s.closeAt = time.Now().Add(time.Second) },
		"opening":   func(s *rakko) { s.fx.openK = 0.8 },
	} {
		s := &rakko{visible: true}
		s.fx.openK = 1
		mutate(s)
		if s.PanelFullyOpen() {
			t.Fatalf("%s panel must not count as fully open", name)
		}
	}
}

func TestScreenshotKeepsFullyOpenPanelAndBlocksOverlayReorder(t *testing.T) {
	oldAccept, oldLayer := launchSeams.SetOverlayAcceptsMouse, launchSeams.SetWindowLayer
	oldActivate, oldActive, oldReg, oldUnreg := launchSeams.ActivateApp, launchSeams.AppIsActive, launchSeams.RegisterKey, launchSeams.UnregisterKey
	t.Cleanup(func() {
		launchSeams.SetOverlayAcceptsMouse, launchSeams.SetWindowLayer = oldAccept, oldLayer
		launchSeams.ActivateApp, launchSeams.AppIsActive, launchSeams.RegisterKey, launchSeams.UnregisterKey = oldActivate, oldActive, oldReg, oldUnreg
	})
	var acceptCalls, layerCalls, handedBack int
	launchSeams.SetOverlayAcceptsMouse = func(uintptr, bool) { acceptCalls++ }
	launchSeams.SetWindowLayer = func(uintptr, platform.Layer) { layerCalls++ }
	launchSeams.AppIsActive = func() bool { return true }
	launchSeams.ActivateApp = func(int) bool { handedBack++; return true }
	launchSeams.RegisterKey = func(string, func()) error { return nil }
	launchSeams.UnregisterKey = func(string) {}

	a := &rakko{visible: true, escHeld: true, spaceHeld: true}
	a.fx.openK = 1
	f := captureTestFeature(t, a, nil)
	f.StartScreenshotNow()
	if !a.visible {
		t.Fatal("fully open panel was hidden by screenshot start")
	}
	if a.escHeld || a.spaceHeld {
		t.Fatal("screenshot start must release global Esc/Space while panel stays open")
	}
	if !f.ShotActive() {
		t.Fatal("screenshot session was not installed")
	}

	// While a shot is up, pointer gate / layer sync must not touch native
	// window order.
	a.syncMousePassThrough()
	a.syncPointerGate()
	if acceptCalls != 0 || layerCalls != 0 {
		t.Fatalf("gate/layer changed during screenshot: accept=%d layer=%d", acceptCalls, layerCalls)
	}

	// Closing via the same shortcut must keep the panel open, restore keys,
	// and not hand back to prevPID.
	f.StartScreenshotNow()
	if !a.visible {
		t.Fatal("panel closed after screenshot close")
	}
	if !a.escHeld || !a.spaceHeld {
		t.Fatal("panel keys were not restored after screenshot close")
	}
	if handedBack != 0 {
		t.Fatalf("handBackApp called %d times while panel stayed open", handedBack)
	}
}

// The app records the app it was opened from; a screenshot taken while
// Rakko itself is frontmost must hand the keyboard back to that app, not
// look at who is frontmost now (Rakko is).
func TestScreenshotHandsBackToTheAppThePanelWasOpenedFrom(t *testing.T) {
	oldActive, oldActivate, oldFront := launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.FrontmostPID
	t.Cleanup(func() {
		launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.FrontmostPID = oldActive, oldActivate, oldFront
	})
	launchSeams.AppIsActive = func() bool { return true }
	var activated []int
	launchSeams.ActivateApp = func(pid int) bool { activated = append(activated, pid); return true }
	launchSeams.FrontmostPID = func() int { return platform.OwnPID() }

	a := &rakko{prevAppPID: 7777}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.FrontPID = func() int { return platform.OwnPID() }
		s.CleanTemp = func() {}
	})
	f.StartScreenshotNow()
	if !f.ShotActive() {
		t.Fatal("screenshot session was not installed")
	}
	f.StartScreenshotNow()
	if len(activated) != 1 || activated[0] != 7777 {
		t.Fatalf("handed the keyboard to %v, want [7777]", activated)
	}
}

func TestCaptureReleasesAndRestoresOnboardingKeys(t *testing.T) {
	oldReg, oldUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	t.Cleanup(func() { launchSeams.RegisterKey, launchSeams.UnregisterKey = oldReg, oldUnreg })
	held := map[string]bool{}
	launchSeams.RegisterKey = func(k string, _ func()) error { held[k] = true; return nil }
	launchSeams.UnregisterKey = func(k string) { delete(held, k) }

	a := &rakko{visible: true, level: 2, tab: pageOnboarding}
	a.settings.Onboarding.Pending = true
	a.fx.openK = 1
	f := captureTestFeature(t, a, nil)
	a.prefsFeature().SyncOnboardingKeys()
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if !held[k] || !a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("expected onboarding key %q held before capture", k)
		}
	}

	// Screenshot keeping the panel must release onboarding keys and
	// restore them on close.
	f.StartScreenshotNow()
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if held[k] || a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("onboarding key %q stayed held during screenshot", k)
		}
	}
	f.StartScreenshotNow()
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if !held[k] || !a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("onboarding key %q not restored after screenshot close", k)
		}
	}

	// Screen OCR keeping the panel must release onboarding keys while
	// scanning and restore them after.
	var pendingOCR func()
	f = captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRWork = func(fn func()) { pendingOCR = fn }
	})
	f.StartScreenOCR()
	if !f.Scanning() || pendingOCR == nil {
		t.Fatal("screen OCR did not start")
	}
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if held[k] || a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("onboarding key %q stayed held during screen OCR", k)
		}
	}
	pendingOCR()
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if !held[k] || !a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("onboarding key %q not restored after screen OCR", k)
		}
	}

	// If the user leaves onboarding before OCR finishes, keys stay released.
	pendingOCR = nil
	f.StartScreenOCR()
	a.tab = pageHome
	pendingOCR()
	for _, k := range a.prefsFeature().OnboardingKeys() {
		if held[k] || a.prefsFeature().HoldsOnboardingKey(k) {
			t.Fatalf("onboarding key %q restored after leaving onboarding page", k)
		}
	}
}

func TestScreenOCRSettleWaitOnlyWhenHidingPanel(t *testing.T) {
	var sleeps []time.Duration
	seams := func(s *appcapture.Seams) {
		s.OCRSleep = func(d time.Duration) { sleeps = append(sleeps, d) }
	}

	// Fully open panel stays open -> never sleeps before capture.
	a := &rakko{visible: true}
	a.fx.openK = 1
	captureTestFeature(t, a, seams)
	a.startScreenOCR()
	if len(sleeps) != 0 {
		t.Fatalf("keepPanel slept %v, want no sleep", sleeps)
	}

	// Peeking/opening panel must hide first -> the platform may settle the
	// fold before the picker opens; a fully open panel never waits.
	sleeps = nil
	b := &rakko{peeking: true}
	captureTestFeature(t, b, seams)
	b.startScreenOCR()
	if appcapture.OCRPanelSettle > 0 {
		if len(sleeps) != 1 || sleeps[0] != appcapture.OCRPanelSettle {
			t.Fatalf("hideFirst slept %v, want exactly one %v", sleeps, appcapture.OCRPanelSettle)
		}
	} else if len(sleeps) != 0 {
		t.Fatalf("hideFirst slept %v on a platform that needs no wait", sleeps)
	}
}
