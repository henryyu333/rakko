package note

// The note's contract with the shell. The feature owns the note file, the
// editor state and its floating window; the shell owns the panel, the
// desktop pins and the keyboard. The interface is defined here, where it is
// used, so the note never imports the app's main package.

import (
	"github.com/egoist/mygo"

	"rakko/locales"
)

// A Host is everything the note needs from the shell.
type Host interface {
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Loc is the language the native surfaces and the window titles say.
	Loc() locales.Messages
	// DataDir is where the note file lives; empty means no session.
	DataDir() string
	// Hide collapses the notch panel before a window comes up.
	Hide()
	// ReleaseKeys gives up the app's global Esc/Space while a window is key.
	ReleaseKeys()
	// Quitting is true during app shutdown, when the keyboard is not handed back.
	Quitting() bool
	// InvalidatePanel repaints the notch panel, if there is one.
	InvalidatePanel()
	// InvalidatePins repaints the desktop cards with the given card ID.
	InvalidatePins(cardIDs ...string)
	// PanelFrame is the panel's current frame.
	PanelFrame() mygo.Rectangle
	// PinnedFrame is a desktop card's frame, if that card is pinned.
	PinnedFrame(cardID string) (mygo.Rectangle, bool)
	// ClearShell moves a window out from under the notch or island.
	ClearShell(frame, area mygo.Rectangle) mygo.Rectangle
	// PriorAppPID is the app to give the keyboard back to, 0 for none.
	PriorAppPID() int
	// WindowClosed hands the keyboard back after one of our windows closes.
	WindowClosed(prevPID int)
	// NoteStale asks the search to rescan the notes on its next query.
	NoteStale()
}
