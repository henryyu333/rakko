package capture

// The system calls the capture feature makes. New fills them with the real
// implementations; a headless test replaces the ones it needs so no screen
// capture, window server, pasteboard or user Desktop is touched.

import (
	"image"
	"os"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// Seams are the OS calls behind the overlays, the outputs and the OCR index.
type Seams struct {
	Displays     func() []mygo.Display
	CursorPoint  func() mygo.Point
	Capture      func(int, string) error
	Decode       func(string) (*image.RGBA, error)
	Windows      func() []platform.ScreenWindow
	Dispatch     func(func())
	Work         func(func())
	Clock        func() time.Time
	FrontPID     func() int
	Activate     func()
	Layer        func(uintptr, platform.Layer)
	OrderOverlay func(uintptr)
	Preflight    func() bool
	Clipboard    func([]byte, string) error
	SaveDir      func() string
	WriteFile    func(string, []byte, os.FileMode) error
	After        func(time.Duration, func()) *time.Timer
	OpenWindow   func(*Feature, int)
	OpenPin      func(*Feature, []byte, mygo.Rectangle, float64)
	CleanTemp    func()

	OCRPreflight func() bool
	OCRGrant     func() bool
	OCRCapture   func(string) error
	OCRWork      func(func())
	OCRDispatch  func(func())
	OCRRecognize func(string) ([]string, error)
	OCRAfter     func(time.Duration, func()) *time.Timer
	OCRSleep     func(time.Duration)
}

// DefaultSeams is the real OS seam set. The app's headless tests take it and
// replace the calls they must fake.
func DefaultSeams() Seams {
	return Seams{
		Displays:     platform.StableDisplays,
		CursorPoint:  func() mygo.Point { return mygo.Screen.CursorScreenPoint() },
		Capture:      platform.CaptureDisplay,
		Decode:       decodeShotPNG,
		Windows:      platform.NormalWindows,
		Dispatch:     mygo.RunOnMain,
		Work:         func(fn func()) { go fn() },
		Clock:        time.Now,
		FrontPID:     platform.FrontmostPID,
		Activate:     platform.ActivateSelf,
		Layer:        platform.SetWindowLayer,
		OrderOverlay: platform.OrderOverlayFront,
		Preflight:    platform.CanCaptureScreen,
		Clipboard:    writeShotClipboard,
		SaveDir:      platform.ScreenshotFolder,
		WriteFile:    os.WriteFile,
		After:        time.AfterFunc,
		OpenWindow:   func(f *Feature, di int) { f.shot.openWindow(di) },
		OpenPin:      func(f *Feature, png []byte, frame mygo.Rectangle, scale float64) { f.openShotPin(png, frame, scale) },
		CleanTemp:    cleanShotTempDir,

		OCRPreflight: platform.CanCaptureScreen,
		OCRGrant:     platform.RequestScreenCapture,
		OCRCapture:   platform.PickScreenRegion,
		OCRWork:      func(fn func()) { go fn() },
		OCRDispatch:  mygo.RunOnMain,
		OCRRecognize: platform.RecognizeText,
		OCRAfter:     time.AfterFunc,
		OCRSleep:     time.Sleep,
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.Displays == nil {
		s.Displays = d.Displays
	}
	if s.CursorPoint == nil {
		s.CursorPoint = d.CursorPoint
	}
	if s.Capture == nil {
		s.Capture = d.Capture
	}
	if s.Decode == nil {
		s.Decode = d.Decode
	}
	if s.Windows == nil {
		s.Windows = d.Windows
	}
	if s.Dispatch == nil {
		s.Dispatch = d.Dispatch
	}
	if s.Work == nil {
		s.Work = d.Work
	}
	if s.Clock == nil {
		s.Clock = d.Clock
	}
	if s.FrontPID == nil {
		s.FrontPID = d.FrontPID
	}
	if s.Activate == nil {
		s.Activate = d.Activate
	}
	if s.Layer == nil {
		s.Layer = d.Layer
	}
	if s.OrderOverlay == nil {
		s.OrderOverlay = d.OrderOverlay
	}
	if s.Preflight == nil {
		s.Preflight = d.Preflight
	}
	if s.Clipboard == nil {
		s.Clipboard = d.Clipboard
	}
	if s.SaveDir == nil {
		s.SaveDir = d.SaveDir
	}
	if s.WriteFile == nil {
		s.WriteFile = d.WriteFile
	}
	if s.After == nil {
		s.After = d.After
	}
	if s.OpenWindow == nil {
		s.OpenWindow = d.OpenWindow
	}
	if s.OpenPin == nil {
		s.OpenPin = d.OpenPin
	}
	if s.CleanTemp == nil {
		s.CleanTemp = d.CleanTemp
	}
	if s.OCRPreflight == nil {
		s.OCRPreflight = d.OCRPreflight
	}
	if s.OCRGrant == nil {
		s.OCRGrant = d.OCRGrant
	}
	if s.OCRCapture == nil {
		s.OCRCapture = d.OCRCapture
	}
	if s.OCRWork == nil {
		s.OCRWork = d.OCRWork
	}
	if s.OCRDispatch == nil {
		s.OCRDispatch = d.OCRDispatch
	}
	if s.OCRRecognize == nil {
		s.OCRRecognize = d.OCRRecognize
	}
	if s.OCRAfter == nil {
		s.OCRAfter = d.OCRAfter
	}
	if s.OCRSleep == nil {
		s.OCRSleep = d.OCRSleep
	}
	return s
}
