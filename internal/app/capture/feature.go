package capture

// The screenshot overlay (⌃⌥A), pinned screenshots and 「框选文字」: one
// feature because a pinned picture comes out of the crop and the screen text
// shares the freeze, the selection and the recognition path. The shell owns
// the panel, the keyboard, the clipboard page and every status surface; the
// feature owns the session, the overlay windows, the pinned pictures and the
// background OCR index.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Feature is the capture feature behind the tray menu, the shortcuts, the
// tools page cards and the background recognition.
type Feature struct {
	host  Host
	seams Seams

	shot     *shotSession
	shotPins []*shotPin

	ocr             ocrIndex
	ocrScan         bool
	ocrRestoreKeys  bool
	ocrBusyAt       time.Time
	ocrRunID        int
	ocrSheet        bool
	ocrSheetGranted bool
	ocrSheetShot    bool
	sheetRev        *ui.Signal[int]
}

func (f *Feature) ensureSheetSignals() {
	if f.sheetRev == nil {
		f.sheetRev = ui.NewSignal(0)
	}
}

func (f *Feature) bumpSheet() {
	f.ensureSheetSignals()
	f.sheetRev.Set(f.sheetRev.Peek() + 1)
}

// SheetRevision publishes the permission card's state to retained views.
func (f *Feature) SheetRevision() *ui.Signal[int] {
	f.ensureSheetSignals()
	return f.sheetRev
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with the OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	f := &Feature{host: host, seams: seams.withDefaults()}
	f.ocr.f = f
	f.ensureSheetSignals()
	return f
}

// ShotActive reports a live screenshot session: the shell's mouse gate and
// the onboarding keys stand down while the overlay owns the screen.
func (f *Feature) ShotActive() bool { return f.shot != nil }

// SheetUp reports the screen-recording permission card is on the panel.
func (f *Feature) SheetUp() bool { return f.ocrSheet }

// Scanning reports a screen-text round in flight (capture or recognition).
func (f *Feature) Scanning() bool { return f.ocrScan }

// CancelSheet drops the permission card; the panel closing does this so an
// old card never comes back with the next opening.
func (f *Feature) CancelSheet() {
	if !f.ocrSheet && !f.ocrSheetShot && !f.ocrSheetGranted {
		return
	}
	f.ocrSheet, f.ocrSheetShot, f.ocrSheetGranted = false, false, false
	f.bumpSheet()
}

// TickOCR is the monitor tick for the background recognizer.
func (f *Feature) TickOCR(now time.Time) { f.ocr.tick(now) }

// NextTickOCR is when the background recognizer next has work.
func (f *Feature) NextTickOCR(now time.Time) time.Time { return f.ocr.nextTick(now) }

// WakeOCR asks the background pass to scan the history again.
func (f *Feature) WakeOCR() { f.ocr.wake() }
