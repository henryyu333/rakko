package fileops

// The file operations' contract with the shell. The feature owns conversion
// jobs, the 重新命名 window and the thumbnail cache; the shell owns the panel,
// the tray selection, the weekly report, the status surfaces and the
// keyboard. The interface is defined here, where it is used, so the feature
// never imports the app's main package.

import (
	"time"

	"rakko/internal/store"
	"rakko/locales"
)

// A Host is everything the file operations need from the shell.
type Host interface {
	// Loc is the language the menus, the window and the status lines say.
	Loc() locales.Messages
	// Store is the tray history; nil only in a headless fixture.
	Store() *store.Store
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Quitting is true during app shutdown.
	Quitting() bool

	// HasWindow is false in a headless fixture: no repaint is possible.
	HasWindow() bool
	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// UpdatePanel runs fn on the main thread and repaints the panel; a
	// thumbnail decode lands through it.
	UpdatePanel(fn func())
	// SyncWindowFrame resizes the panel's host window to the drawn shell.
	SyncWindowFrame()
	// SyncCopyKey updates the ⌘C registration for the current selection.
	SyncCopyKey()
	// ShowTrayTab brings the tray page forward.
	ShowTrayTab()
	// SelectItems replaces the tray selection with ids.
	SelectItems(ids []string)
	// RecordConversion counts one finished conversion in the weekly report.
	RecordConversion()

	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
	// ToastInfo posts an ordinary status pill or notch capsule.
	ToastInfo(msg string, until time.Time)
	// ToastError posts an error status: a red dot.
	ToastError(msg string, until time.Time)

	// DataDir is the app's data directory; empty in a headless fixture.
	DataDir() string
	// Hide collapses the notch panel before a window comes up.
	Hide()
	// ReleaseKeys gives up the app's global Esc/Space while a window is key.
	ReleaseKeys()
	// PriorAppPID is the app to give the keyboard back to, 0 for none.
	PriorAppPID() int
	// WindowClosed hands the keyboard back after one of our windows closes.
	WindowClosed(prevPID int)
}
