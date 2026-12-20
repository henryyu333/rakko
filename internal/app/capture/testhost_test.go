package capture

// The headless fixture the feature's tests run against: no window server,
// no pasteboard, no screen capture; every host call is recorded.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/store"
	"rakko/locales"
)

// saveTestShot writes a headless screenshot under RAKKO_SHOTS/<seg>/ when
// the environment asks for it, and writes nothing otherwise.
func saveTestShot(t *testing.T, seg, name string, img image.Image) {
	t.Helper()
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return
	}
	dir := filepath.Join(root, seg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// testImagePNG is a small real PNG; hue distinguishes captures so the
// content-addressed store keeps them as separate items.
func testImagePNG(t *testing.T, hue uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetRGBA(x, y, color.RGBA{R: hue, G: uint8(16 * x), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testClipSourceOCR is the source marker the shell writes on recognized
// text; the fixture host records the same value.
const testClipSourceOCR = store.SourceOCR

type testHost struct {
	loc       locales.Messages
	store     *store.Store
	stop      chan struct{}
	window    bool
	visible   bool
	peeking   bool
	closing   bool
	fullOpen  bool
	quitting  bool
	focusMode bool
	priorPID  int
	keysHeld  bool

	toasts       []string
	toastKinds   []string
	lastToast    string
	lastKind     string
	records      [][]byte
	ocrCopied    []string
	ocrRecordErr error
	weekly       int
	relaunched   int
	invalidates  int
	wakes        int
	closedShots  int
	handedBack   []int
}

func newTestHost() *testHost {
	return &testHost{
		loc:  locales.In("zh-Hans"),
		stop: make(chan struct{}),
	}
}

func (h *testHost) addToast(kind, msg string) {
	h.toasts = append(h.toasts, msg)
	h.toastKinds = append(h.toastKinds, kind)
	h.lastToast, h.lastKind = msg, kind
}

func (h *testHost) Loc() locales.Messages { return h.loc }
func (h *testHost) Report(error)          {}
func (h *testHost) Quitting() bool        { return h.quitting }
func (h *testHost) Store() *store.Store   { return h.store }
func (h *testHost) Stop() <-chan struct{} { return h.stop }

func (h *testHost) HasWindow() bool  { return h.window }
func (h *testHost) InvalidatePanel() { h.invalidates++ }
func (h *testHost) Wake()            { h.wakes++ }
func (h *testHost) NewOverlayWindow(string, mygo.Rectangle, float64, func(*ui.Context)) *mygo.Window {
	return nil
}
func (h *testHost) PanelVisible() bool         { return h.visible }
func (h *testHost) PanelShown() bool           { return h.visible || h.peeking || h.closing }
func (h *testHost) PanelFullyOpen() bool       { return h.fullOpen }
func (h *testHost) PanelSettle() time.Duration { return 0 }
func (h *testHost) ShowPanel()                 { h.visible = true }
func (h *testHost) Hide()                      { h.visible = false }
func (h *testHost) FocusMode() bool            { return h.focusMode }
func (h *testHost) PrevApp() int               { return h.priorPID }
func (h *testHost) CaptureKeys() bool          { held := h.keysHeld; h.keysHeld = false; return held }
func (h *testHost) HoldKeys()                  { h.keysHeld = true }
func (h *testHost) FocusPanel()                {}
func (h *testHost) SyncOnboardingKeys()        {}
func (h *testHost) ShotClosed()                { h.closedShots++ }
func (h *testHost) HandBackApp(pid int)        { h.handedBack = append(h.handedBack, pid) }
func (h *testHost) ToastOK(msg string, _ time.Time) {
	h.addToast("ok", msg)
}
func (h *testHost) ToastInfo(msg string, _ time.Time) {
	h.addToast("info", msg)
}
func (h *testHost) ToastError(msg string, _ time.Time) {
	h.addToast("error", msg)
}
func (h *testHost) ToastQuietError(msg string) { h.addToast("quiet-error", msg) }
func (h *testHost) ToastProgress(msg string, _ time.Time) {
	h.addToast("progress", msg)
}
func (h *testHost) RecordClipImage(png []byte) { h.records = append(h.records, png) }
func (h *testHost) CopyOCRText(text string) (bool, error) {
	if h.ocrRecordErr != nil {
		return true, h.ocrRecordErr
	}
	h.ocrCopied = append(h.ocrCopied, text)
	if h.store != nil {
		if err := h.store.AddClipText(text, testClipSourceOCR); err != nil {
			return true, err
		}
	}
	return true, nil
}
func (h *testHost) ScreenTextCaptured() { h.weekly++ }
func (h *testHost) Relaunch()           { h.relaunched++ }

// testSeams is the headless seam set: work runs inline, no window, no
// capture, and timers fire only when a test says so.
func testSeams(t *testing.T) Seams {
	t.Helper()
	return Seams{
		Displays: func() []mygo.Display {
			return []mygo.Display{{ID: 1, Bounds: mygo.Rectangle{Width: 1000, Height: 800},
				WorkArea: mygo.Rectangle{Width: 1000, Height: 800}, ScaleFactor: 1, Primary: true}}
		},
		CursorPoint: func() mygo.Point { return mygo.Point{} },
		Capture: func(int, string) error {
			return os.ErrNotExist
		},
		Windows:      func() []platform.ScreenWindow { return nil },
		Dispatch:     func(fn func()) { fn() },
		Work:         func(fn func()) { fn() },
		Clock:        time.Now,
		FrontPID:     func() int { return 0 },
		Activate:     func() {},
		Layer:        func(uintptr, platform.Layer) {},
		OrderOverlay: func(uintptr) {},
		Preflight:    func() bool { return true },
		Clipboard:    func([]byte, string) error { return nil },
		SaveDir:      func() string { return "" },
		WriteFile:    os.WriteFile,
		After:        func(time.Duration, func()) *time.Timer { return time.NewTimer(time.Hour) },
		OpenWindow:   func(*Feature, int) {},
		OpenPin:      func(*Feature, []byte, mygo.Rectangle, float64) {},
		CleanTemp:    func() { os.MkdirAll(shotTempDir(), 0o700) },

		OCRPreflight: func() bool { return true },
		OCRGrant:     func() bool { return false },
		OCRCapture:   func(string) error { return os.ErrNotExist },
		OCRWork:      func(fn func()) { fn() },
		OCRDispatch:  func(fn func()) { fn() },
		OCRRecognize: func(string) ([]string, error) { return nil, nil },
		OCRAfter:     func(time.Duration, func()) *time.Timer { return time.NewTimer(time.Hour) },
		OCRSleep:     func(time.Duration) {},
	}
}

func testFeature(t *testing.T) (*Feature, *testHost) {
	t.Helper()
	h := newTestHost()
	f := NewWithSeams(h, testSeams(t))
	t.Cleanup(func() {
		if f.shot != nil {
			f.shot.closed = true
		}
	})
	return f, h
}
