package capture

// The screenshot, pinned-screenshot and screen-text feature's contract with
// the shell. The feature owns the frozen displays, the overlay windows, the
// pinned pictures and the OCR index; the shell owns the panel, the keyboard,
// the clipboard history, the status surfaces and every native window. The
// interface is defined here, where it is used, so the feature never imports
// the app's main package.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
	"rakko/locales"
)

// A Host is everything the capture feature needs from the shell.
type Host interface {
	// Loc is the language the native surfaces and the window titles say.
	Loc() locales.Messages
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Quitting is true during app shutdown.
	Quitting() bool
	// Store is the clipboard and tray history; nil in a headless fixture.
	Store() *store.Store
	// Stop closes when the app begins to quit.
	Stop() <-chan struct{}

	// HasWindow is false in a headless fixture: no repaint is possible.
	HasWindow() bool
	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// Wake asks the monitor tick to run again soon.
	Wake()
	// NewOverlayWindow is the shell's transparent, frameless, always-on-top
	// panel used by the capture overlays and the pinned pictures.
	NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func(*ui.Context)) *mygo.Window

	// PanelVisible is true while the panel is open (any level).
	PanelVisible() bool
	// PanelShown is true while any part of the panel is on screen: open,
	// peeking, or folding away.
	PanelShown() bool
	// PanelFullyOpen reports a panel a capture keeps in the picture.
	PanelFullyOpen() bool
	// PanelSettle is how long the panel's fold takes before a freeze.
	PanelSettle() time.Duration
	// ShowPanel opens the panel the way a hover does.
	ShowPanel()
	// Hide collapses the panel before a capture.
	Hide()
	// FocusMode is true while the app owns the keyboard.
	FocusMode() bool
	// PrevApp is the app that had the keyboard before the panel opened.
	PrevApp() int

	// CaptureKeys gives up the app's global keys for the capture. It
	// reports whether the app held any (the panel window included), so the
	// end of the capture knows whether to take them back.
	CaptureKeys() bool
	// HoldKeys takes the app's global keys without touching the panel.
	HoldKeys()
	// FocusPanel makes the open panel key again.
	FocusPanel()
	// SyncOnboardingKeys re-registers the guide's keys.
	SyncOnboardingKeys()
	// ShotClosed repaints the shell after an overlay goes away: the mouse
	// gate follows the shell again and the drawing surfaces refresh.
	ShotClosed()
	// HandBackApp gives the keyboard back to pid.
	HandBackApp(pid int)

	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
	// ToastInfo posts an ordinary status pill or notch capsule.
	ToastInfo(msg string, until time.Time)
	// ToastError posts an error status: a red dot, and Notification Center
	// when the panel is on the search bar. until zero means the default.
	ToastError(msg string, until time.Time)
	// ToastQuietError posts an error that never grows the notch capsule:
	// background bookkeeping the user did not ask for.
	ToastQuietError(msg string)
	// ToastProgress posts a status whose capsule span is capped while the
	// panel's pill keeps until.
	ToastProgress(msg string, until time.Time)

	// RecordClipImage adds a copied screenshot to the clipboard page as
	// Rakko's own; the ordinary watcher skips that pasteboard write.
	RecordClipImage(png []byte)
	// CopyOCRText puts recognized text on the clipboard and records it as
	// a clipboard row. The two outcomes are independent.
	CopyOCRText(text string) (copied bool, recordErr error)
	// ScreenTextCaptured counts one completed 框选文字 for the weekly
	// report.
	ScreenTextCaptured()
	// Relaunch restarts Rakko into the new screen-recording grant.
	Relaunch()
}
