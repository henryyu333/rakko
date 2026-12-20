package shell

// The shell side of the feature host contracts: what the whiteboard and the
// note ask of the app, implemented once. Each feature package declares the
// narrow interface it uses; these methods satisfy both.

import (
	"github.com/egoist/mygo"

	"rakko/locales"
)

// The frontmost app and this process, for the windows that hand the
// keyboard back.

// Report shows a failure the way the app reports every other one.
func (a *rakko) Report(err error) { a.report(err) }

// Loc is the language the native surfaces and the window titles say.
func (a *rakko) Loc() locales.Messages { return a.appLoc() }

// DataDir is where the app's files live; empty in a headless fixture.
func (a *rakko) DataDir() string { return a.dataDir }

// Hide collapses the notch panel before a window comes up.
func (a *rakko) Hide() { a.hide(hideExplicit) }

// ReleaseKeys gives up the app's global Esc/Space while a window is key.
func (a *rakko) ReleaseKeys() { a.releaseKeys() }

// Quitting is true during app shutdown.
func (a *rakko) Quitting() bool { return a.quitting }

// InvalidatePins repaints the named desktop cards.
func (a *rakko) InvalidatePins(cardIDs ...string) { a.invalidatePins(cardIDs...) }

// PanelFrame is the panel's current frame.
func (a *rakko) PanelFrame() mygo.Rectangle { return a.frame }

// PinnedFrame is a desktop card's frame, if that card is pinned.
func (a *rakko) PinnedFrame(cardID string) (mygo.Rectangle, bool) {
	for _, it := range a.pins {
		if it.cardID == cardID && it.win != nil {
			return it.frame, true
		}
	}
	return mygo.Rectangle{}, false
}

// PriorAppPID is the app to give the keyboard back to, 0 for none.
func (a *rakko) PriorAppPID() int {
	if pid := a.seam().FrontmostPID(); pid > 0 && pid != a.seam().OwnPID() {
		return pid
	}
	return 0
}

// WindowClosed hands the keyboard back after a feature window closes. A
// clipboard search keeps it in the panel; a shortcut-recording window hands
// it to the app; otherwise it goes back to whatever had it before.
func (a *rakko) WindowClosed(prevPID int) {
	switch {
	case a.focusMode:
		if a.win != nil {
			a.win.Focus()
		}
		return
	case a.visible:
		a.holdKeys()
	}
	a.handBackApp(prevPID)
}

// NoteStale asks the search to rescan the notes on its next query.
func (a *rakko) NoteStale() { a.noteStale() }

// ClearShell keeps a window opened inside the work area from landing
// underneath an always-on-top simulated notch or island capsule. A hardware
// notch sitting entirely above area.Y (inside the macOS menu bar) does not
// enter the work area and leaves frame unchanged.
func (a *rakko) ClearShell(frame, area mygo.Rectangle) mygo.Rectangle {
	const shellGap = 6
	var shell mygo.Rectangle
	switch {
	case a.island:
		shell = a.islandRect()
	case a.hasNotch:
		shell = mygo.Rectangle{X: a.notchX, Y: a.notchY, Width: a.notchW, Height: a.notchH}
	default:
		return frame
	}
	if shell.Width <= 0 || shell.Height <= 0 {
		return frame
	}
	if shell.Y+shell.Height <= area.Y || shell.Y >= area.Y+area.Height {
		return frame
	}
	if frame.X >= shell.X+shell.Width || frame.X+frame.Width <= shell.X {
		return frame
	}
	if frame.Y >= shell.Y+shell.Height || frame.Y+frame.Height <= shell.Y {
		return frame
	}
	belowY := shell.Y + shell.Height + shellGap
	if belowY+frame.Height <= area.Y+area.Height {
		frame.Y = belowY
		return frame
	}
	aboveY := shell.Y - shellGap - frame.Height
	if aboveY >= area.Y {
		frame.Y = aboveY
		return frame
	}
	spaceBelow := (area.Y + area.Height) - (shell.Y + shell.Height)
	spaceAbove := shell.Y - area.Y
	if spaceAbove > spaceBelow {
		frame.Y = max(area.Y, aboveY)
	} else {
		frame.Y = min(belowY, area.Y+max(0, area.Height-frame.Height))
	}
	return frame
}
