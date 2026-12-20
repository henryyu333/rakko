package clipboard

// The clipboard feature's contract with the shell. The feature owns the
// pasteboard watch, the source attribution, the paste hand-off and the
// history it records; the shell owns the store, the panel, the status
// surfaces and the clipboard writer. The interface is defined here, where it
// is used, so the feature never imports the app's main package.

import (
	"time"

	"rakko/internal/store"
	"rakko/locales"
)

// A Host is everything the clipboard feature needs from the shell.
type Host interface {
	// Store is the clipboard and tray history; nil in a headless fixture.
	Store() *store.Store
	// ExcludedApps are the app ids the user chose not to record.
	ExcludedApps() []string
	// ClipboardOn is 设置 → 剪贴板's master switch; false means no polling,
	// no observer and no recording.
	ClipboardOn() bool
	// HasWindow is false in a headless fixture: no activation observer.
	HasWindow() bool
	// Stop closes when the app begins to quit.
	Stop() <-chan struct{}
	// Wake asks the monitor tick to run again soon.
	Wake()
	// Loc is the language the status lines say.
	Loc() locales.Messages
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Changed tells the shell the store gained a row (repaint and thumbnail).
	Changed(error)
	// WarmSource resolves a new row's app name and icon now, on the tick
	// that recorded the copy.
	WarmSource(bundle string)
	// WakeOCR asks the screen-text index to scan the new picture.
	WakeOCR()

	// CopyText puts text on the clipboard without recording it again.
	CopyText(text string) bool
	// CopyItem puts one item on the clipboard as ⌘C on it would.
	CopyItem(item store.Item) bool
	// Hide collapses the panel before the paste.
	Hide()
	// PrevApp is the app that had the keyboard before the panel opened.
	PrevApp() int
	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
}
