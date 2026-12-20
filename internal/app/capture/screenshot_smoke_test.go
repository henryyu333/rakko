//go:build darwin

package capture

// Real-window proof for the screenshot overlay: a synthetic freeze (the
// test never needs screen-recording permission for its own pictures), the
// per-display overlay windows, a real HID drag that selects a region, a
// window screenshot, and a real Esc that tears the session down. Also
// measures the real `screencapture -D` freeze so the report can state what
// the user waits for. Run with RAKKO_BASKET_SMOKE=1 through native-gate.sh.

import (
	"bytes"
	"fmt"
	"image/color"
	stdpng "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
)

const screenshotShotDir = "/tmp/rakko-shot/smoke"

// TestMain keeps go test hermetic by default; with RAKKO_BASKET_SMOKE=1 it
// runs the real app loop so the overlay's native windows can be inspected
// and screenshotted.
func TestMain(m *testing.M) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		os.Exit(m.Run())
	}
	mygo.App.SetName("Rakko")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		if err := platform.Init(); err != nil {
			panic(err)
		}
		go func() {
			code := m.Run()
			mygo.App.Quit()
			os.Exit(code)
		}()
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}

// onMain runs fn on the app's main thread and waits for it.
func onMain(fn func()) {
	done := make(chan struct{})
	mygo.RunOnMain(func() {
		fn()
		close(done)
	})
	<-done
}

// smokeHost is the headless host with the one real window factory the
// overlay needs; the panel stays closed for the whole capture.
type smokeHost struct{ *testHost }

func (h *smokeHost) NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func(*ui.Context)) *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: title, Width: frame.Width, Height: frame.Height,
		X: frame.X, Y: frame.Y, Opacity: opacity,
		Hidden: true, Frameless: true, Transparent: true, DisableShadow: true,
		AlwaysOnTop: true, SkipTaskbar: true, Panel: true,
		DisableMove: true, DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(view),
	})
	if w == nil {
		return nil
	}
	w.SetVisibleOnAllWorkspaces(true)
	return w
}

// smokeFeature builds a feature over the real window server, with the
// production work/dispatch seams and a fake panel.
func smokeFeature(t *testing.T) *Feature {
	t.Helper()
	h := &smokeHost{testHost: newTestHost()}
	seams := DefaultSeams()
	seams.OpenPin = func(*Feature, []byte, mygo.Rectangle, float64) {}
	f := NewWithSeams(h, seams)
	t.Cleanup(func() {
		onMain(func() {
			if f.shot != nil {
				f.shot.close(false)
			}
		})
	})
	return f
}

// waitShot polls the session state on the main thread.
func waitShot(t *testing.T, f *Feature, timeout time.Duration, done func(*shotSession) bool) *shotSession {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var s *shotSession
		var ok bool
		onMain(func() {
			s = f.shot
			ok = s != nil && done(s)
		})
		if ok {
			return s
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("screenshot session did not reach the expected state in %s", timeout)
	return nil
}

// shotWindow screenshots the native window w to name.png.
func shotWindow(t *testing.T, w *mygo.Window, name string) string {
	t.Helper()
	num := platform.WindowNumber(w.NativeHandle())
	if num == 0 {
		t.Fatalf("%s: window has no CGWindowID", name)
	}
	time.Sleep(350 * time.Millisecond) // let the drawn frame settle
	if err := os.MkdirAll(screenshotShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shot := filepath.Join(screenshotShotDir, name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), shot).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, shot)
	return shot
}

func TestScreenshotSmokeOverlay(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	f := smokeFeature(t)
	d := mygo.Screen.PrimaryDisplay()
	w, h := d.Bounds.Width, d.Bounds.Height
	scale := d.ScaleFactor
	if scale <= 0 {
		scale = 1
	}
	pixW := int(float64(w) * scale)
	pixH := int(float64(h) * scale)

	// A synthetic freeze: a wallpaper and two windows, captured in-process.
	// The capture seam replaces only the subprocess, so the rest of the
	// session (decode, bitmap, window, crop) is the production path.
	f.seams.Preflight = func() bool { return true }
	f.seams.Capture = func(index int, path string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		writeShotTestPNG(t, path, pixW, pixH, color.RGBA{42, 54, 66, 255})
		return nil
	}
	if err := os.MkdirAll(screenshotShotDir, 0o755); err != nil {
		t.Fatal(err)
	}

	onMain(func() { f.StartScreenshotNow() })
	s := waitShot(t, f, 5*time.Second, func(s *shotSession) bool { return s.installed })
	if len(s.displays) == 0 {
		t.Fatal("no frozen display")
	}
	// WindowServer publishes the order a beat after orderFrontRegardless;
	// ask again once it has, and prove the overlay covers the menu bar.
	time.Sleep(300 * time.Millisecond)
	od := s.displays[0]
	if od.win == nil {
		t.Fatal("overlay window missing")
	}
	var num int
	onMain(func() { num = platform.WindowNumber(od.win.NativeHandle()) })
	if num == 0 {
		t.Fatal("overlay window has no CGWindowID")
	}
	var level platform.Layer
	var srect platform.Rect
	var onScreen bool
	var menuHit int
	onMain(func() {
		level = platform.WindowLayer(od.win.NativeHandle())
		srect, onScreen = platform.WindowScreenRect(num)
		primary := mygo.Screen.PrimaryDisplay()
		menuHit = platform.WindowAtPoint(float64(d.Bounds.X+w/2), float64(d.Bounds.Y+10), float64(primary.Bounds.Y+primary.Bounds.Height))
	})
	t.Logf("overlay level=%d screenRect=%+v onscreen=%v menuHit=%d", level, srect, onScreen, menuHit)
	if menuHit != num {
		t.Fatalf("the overlay does not cover the menu bar: WindowServer routes a press there to %d, not %d", menuHit, num)
	}
	t.Logf("overlay display %d: bounds=%+v pix=%dx%d window=%d capture=%dms", od.ID, od.Bounds, od.pixW, od.pixH, num, s.captureMS)

	// Real HID drag inside the display: move, press, drag, release.
	target := mygo.Rectangle{X: d.Bounds.X + w/4, Y: d.Bounds.Y + h/4, Width: w / 3, Height: h / 3}
	postShotMouse(t, float64(target.X), float64(target.Y), num, 5)
	time.Sleep(150 * time.Millisecond)
	postShotMouse(t, float64(target.X), float64(target.Y), num, 1)
	for i := 1; i <= 8; i++ {
		postShotMouse(t,
			float64(target.X)+float64(target.Width)*float64(i)/8,
			float64(target.Y)+float64(target.Height)*float64(i)/8, num, 6)
		time.Sleep(30 * time.Millisecond)
	}
	postShotMouse(t, float64(target.X+target.Width), float64(target.Y+target.Height), num, 2)
	time.Sleep(300 * time.Millisecond)

	var hasSel bool
	var sel mygo.Rectangle
	onMain(func() {
		hasSel, sel = s.hasSel, s.sel
	})
	if !hasSel {
		t.Fatal("the real drag did not make a selection")
	}
	if sel.Width < target.Width/2 || sel.Height < target.Height/2 {
		t.Fatalf("selection = %+v, drag target = %+v", sel, target)
	}

	// Real HID: pick the arrow tool from the toolbar and drag a diagonal
	// arrow inside the selection.
	clickBar := func(kind shotBarKind, tool shotTool) {
		var r mygo.Rectangle
		onMain(func() {
			look := func(strip shotBarStrip) {
				for _, it := range strip.items {
					if it.kind == kind && (kind != shotBarTool || it.tool == tool) {
						r = it.rect
					}
				}
			}
			look(s.bar.shotBarStrip)
			if s.bar.hasProps {
				look(s.bar.props)
			}
		})
		if r.Width == 0 {
			t.Fatalf("no toolbar control kind=%v tool=%v", kind, tool)
		}
		postShotMouse(t, float64(r.X+r.Width/2), float64(r.Y+r.Height/2), num, 5, 1, 2)
		time.Sleep(250 * time.Millisecond)
	}
	clickBar(shotBarTool, shotToolArrow)
	from := mygo.Point{X: sel.X + 20, Y: sel.Y + 20}
	to := mygo.Point{X: sel.X + 80, Y: sel.Y + 70}
	postShotMouse(t, float64(from.X), float64(from.Y), num, 5, 1)
	for i := 1; i <= 6; i++ {
		postShotMouse(t, float64(from.X+(to.X-from.X)*i/6), float64(from.Y+(to.Y-from.Y)*i/6), num, 6)
		time.Sleep(30 * time.Millisecond)
	}
	postShotMouse(t, float64(to.X), float64(to.Y), num, 2)
	time.Sleep(250 * time.Millisecond)
	var hasArrow bool
	onMain(func() {
		for _, an := range s.hist.annots {
			if an.tool == shotToolArrow && an.b.X-an.a.X != 0 && an.b.Y-an.a.Y != 0 {
				hasArrow = true
			}
		}
	})
	if !hasArrow {
		t.Fatalf("the real diagonal drag made no diagonal arrow: %+v", s.hist.annots)
	}

	// Real keyboard: choose the text tool and its white colour, click a
	// spot, type two lines and commit with ⌘Return.
	clickBar(shotBarTool, shotToolText)
	// The property bar's last colour swatch is white.
	clickBar(shotBarColor, shotToolNone)
	textAt := mygo.Point{X: sel.X + 30, Y: sel.Y + sel.Height - 90}
	postShotMouse(t, float64(textAt.X), float64(textAt.Y), num, 5, 1, 2)
	time.Sleep(300 * time.Millisecond)
	var textLevel platform.Layer
	onMain(func() { textLevel = platform.WindowLayer(od.win.NativeHandle()) })
	t.Logf("text editing level=%d", textLevel)
	if textLevel != platform.LayerSearchKeyboard {
		t.Fatalf("the overlay under an editing box is at level %d, want %d below the input method's candidates", textLevel, platform.LayerSearchKeyboard)
	}

	// The candidate panel anchors to the text input client's caret rect:
	// it must be a real rect inside the overlay and near the text box.
	var caret platform.NSRect
	var caretOK bool
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		onMain(func() { caret, caretOK = platform.IMECompositionRect(od.win.NativeHandle(), 0, 0) })
		if caretOK {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !caretOK {
		t.Fatal("firstRectForCharacterRange returned no caret rect for the text box")
	}
	var frame platform.NSRect
	var box mygo.Rectangle
	onMain(func() {
		frame = platform.WindowFrame(od.win.NativeHandle())
		te := s.text
		box = mygo.Rectangle{
			X: te.at.X - shotTextBoxPadX, Y: te.at.Y - shotTextBoxPadY,
			Width: te.width + 2*shotTextBoxPadX, Height: s.textHeight(te) + 2*shotTextBoxPadY,
		}
	})
	if caret.Origin.X < frame.Origin.X || caret.Origin.Y < frame.Origin.Y ||
		caret.Origin.X > frame.Origin.X+frame.Size.Width ||
		caret.Origin.Y+caret.Size.Height > frame.Origin.Y+frame.Size.Height {
		t.Fatalf("caret rect %+v is outside the overlay frame %+v", caret, frame)
	}
	caretX := caret.Origin.X + caret.Size.Width/2
	caretY := float64(h) - (caret.Origin.Y + caret.Size.Height) + caret.Size.Height/2
	near := mygo.Rectangle{X: box.X - 60, Y: box.Y - 60, Width: box.Width + 120, Height: box.Height + 120}
	if caretX < float64(near.X) || caretX > float64(near.X+near.Width) ||
		caretY < float64(near.Y) || caretY > float64(near.Y+near.Height) {
		t.Fatalf("caret anchor %.1f,%.1f is not near the text box %+v", caretX, caretY, box)
	}
	t.Logf("editing box=%+v caretAnchor=%+v screen rect=%+v", box, platform.NSPoint{X: caretX, Y: caretY}, caret)
	postTyping(t, "hello")
	time.Sleep(150 * time.Millisecond)
	postReturn(t)
	time.Sleep(150 * time.Millisecond)
	postTyping(t, "world")
	time.Sleep(150 * time.Millisecond)
	postCmdReturn(t)
	time.Sleep(300 * time.Millisecond)
	var gotText string
	onMain(func() {
		for _, an := range s.hist.annots {
			if an.tool == shotToolText {
				gotText = an.text
			}
		}
	})
	if gotText != "hello\nworld" {
		t.Fatalf("typed text = %q, want two lines", gotText)
	}
	var restoredLevel platform.Layer
	onMain(func() { restoredLevel = platform.WindowLayer(od.win.NativeHandle()) })
	if restoredLevel != platform.LayerCapture {
		t.Fatalf("after ⌘Return the overlay level = %d, want %d", restoredLevel, platform.LayerCapture)
	}
	t.Logf("overlay level after editing=%d", restoredLevel)

	// The output crop is the production path, at the selection's pixels.
	var pngLen int
	var reds, whites, bands int
	onMain(func() {
		png, err := s.outputPNG(true)
		if err != nil {
			t.Errorf("output: %v", err)
			return
		}
		pngLen = len(png)
		img, derr := stdpng.Decode(bytes.NewReader(png))
		if derr != nil {
			t.Errorf("decode output: %v", derr)
			return
		}
		bands = shotTextRowBands(img, img.Bounds())
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				switch {
				case r > 180<<8 && g < 120<<8 && b < 120<<8:
					reds++
				case r > 180<<8 && g > 180<<8 && b > 180<<8:
					whites++
				}
			}
		}
	})
	if pngLen == 0 {
		t.Fatal("no PNG produced")
	}
	if reds == 0 {
		t.Fatal("the exported crop has no arrow pixels")
	}
	if whites < 20 {
		t.Fatalf("the exported crop has %d text pixels, want the typed lines", whites)
	}
	if bands < 2 {
		t.Fatalf("the exported crop has text in %d row bands, want two lines", bands)
	}
	t.Logf("export pixels: %d arrow red, %d text white in %d row bands", reds, whites, bands)
	shotWindow(t, od.win, "overlay-selection")
	t.Logf("selection %+v, annotated PNG %d bytes", sel, pngLen)

	// Real Escapes while the overlay is key: drop the tool, leave the
	// selection, then close.
	postEscape(t)
	postEscape(t)
	postEscape(t)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var live bool
		onMain(func() { live = f.shot != nil })
		if !live {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("the session survived Esc")
}

// TestScreenshotRealCaptureTiming measures the actual system freeze, the
// only part of the flow that waits on a subprocess. Without the
// screen-recording grant the test says so and leaves the timing unproven.
func TestScreenshotRealCaptureTiming(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native capture timing")
	}
	if !platform.CanCaptureScreen() {
		t.Skip("no screen-recording grant: real capture timing unproven")
	}
	dir := t.TempDir()
	var times []time.Duration
	for i := range 3 {
		path := filepath.Join(dir, fmt.Sprintf("cap-%d.png", i))
		start := time.Now()
		if err := platform.CaptureDisplay(1, path); err != nil {
			t.Fatalf("screencapture: %v", err)
		}
		times = append(times, time.Since(start))
		img, err := decodeShotPNG(path)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if img.Bounds().Empty() {
			t.Fatal("empty capture")
		}
	}
	t.Logf("screencapture -D 1: %v, %v, %v", times[0], times[1], times[2])
}

// postShotMouse posts one real HID mouse event per type at a screen point,
// proving first that WindowServer routes the point to this capture's own
// overlay window.
func postShotMouse(t *testing.T, x, y float64, overlay int, events ...uint32) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreGraphics: %v", err)
	}
	var (
		create  func(source uintptr, typ uint32, p platform.CGPoint, button uint32) uintptr
		post    func(tap uint32, ev uintptr)
		release func(cf uintptr)
	)
	purego.RegisterLibFunc(&create, lib, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreFoundation: %v", err)
	}
	purego.RegisterLibFunc(&release, libCF, "CFRelease")
	button := uint32(0)
	for _, typ := range events {
		if typ == 3 || typ == 4 || typ == 27 {
			button = 1
		}
		var hit int
		onMain(func() {
			primary := mygo.Screen.PrimaryDisplay()
			hit = platform.WindowAtPoint(x, y, float64(primary.Bounds.Y+primary.Bounds.Height))
		})
		if hit != overlay {
			t.Fatalf("refusing mouse event at %v,%v: WindowServer routes it to window %d, not the overlay %d", x, y, hit, overlay)
		}
		ev := create(0, typ, platform.CGPoint{X: x, Y: y}, button)
		if ev == 0 {
			t.Fatal("CGEventCreateMouseEvent returned nil")
		}
		post(0, ev)
		release(ev)
		time.Sleep(20 * time.Millisecond)
	}
}

// postTyping types s with real key events, as a person would: one keydown
// carrying the text, then the key-up.
func postTyping(t *testing.T, s string) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreGraphics: %v", err)
	}
	var (
		createKey  func(source uintptr, key uint16, down bool) uintptr
		post       func(tap uint32, ev uintptr)
		setUnicode func(ev uintptr, n uint64, chars *uint16)
	)
	purego.RegisterLibFunc(&createKey, lib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	purego.RegisterLibFunc(&setUnicode, lib, "CGEventKeyboardSetUnicodeString")
	u := utf16.Encode([]rune(s))
	down := createKey(0, 0, true)
	if down == 0 {
		t.Fatal("CGEventCreateKeyboardEvent returned nil")
	}
	setUnicode(down, uint64(len(u)), &u[0])
	post(0, down)
	up := createKey(0, 0, false)
	post(0, up)
}

// postReturn presses Return (keycode 36) with real key events.
func postReturn(t *testing.T) {
	t.Helper()
	key(t, 36)
}

// postEscape presses a real Escape.
func postEscape(t *testing.T) {
	t.Helper()
	key(t, 53)
}

// postCmdReturn presses ⌘Return with real key events.
func postCmdReturn(t *testing.T) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreGraphics: %v", err)
	}
	var (
		createKey func(source uintptr, key uint16, down bool) uintptr
		post      func(tap uint32, ev uintptr)
		release   func(cf uintptr)
	)
	purego.RegisterLibFunc(&createKey, lib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreFoundation: %v", err)
	}
	purego.RegisterLibFunc(&release, libCF, "CFRelease")
	const cmdKey, returnKey = 55, 36
	steps := []struct {
		key  uint16
		down bool
	}{{cmdKey, true}, {returnKey, true}, {returnKey, false}, {cmdKey, false}}
	for _, st := range steps {
		ev := createKey(0, st.key, st.down)
		if ev == 0 {
			t.Fatal("CGEventCreateKeyboardEvent returned nil")
		}
		post(0, ev)
		release(ev)
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
}

func key(t *testing.T, code uint16) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	var (
		createKey func(source uintptr, key uint16, down bool) uintptr
		post      func(tap uint32, ev uintptr)
		rel       func(cf uintptr)
	)
	purego.RegisterLibFunc(&createKey, lib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&rel, libCF, "CFRelease")
	for _, down := range []bool{true, false} {
		ev := createKey(0, code, down)
		if ev == 0 {
			t.Fatal("CGEventCreateKeyboardEvent returned nil")
		}
		post(0, ev)
		rel(ev)
	}
}
