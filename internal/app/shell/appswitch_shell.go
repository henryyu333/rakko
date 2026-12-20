package shell

// The app switcher's shell-side glue: the lazily created feature, its
// seams, the screen geometry it reads and the module adapter that keeps it
// on the monitor's contract.

import (
	"github.com/egoist/mygo"

	appswitch "rakko/internal/app/appswitch"
)

// appSwitch is the wings mode, created on first use.
func (a *rakko) appSwitch() *appswitch.Feature {
	if a.appsF == nil {
		a.appsF = appswitch.NewWithSeams(a, a.seam().AppSwitchSeams())
	}
	return a.appsF
}

// appsOn is the mode's answer without creating the feature on a cold path.
func (a *rakko) appsOn() bool { return a.appsF != nil && a.appsF.On() }

// appsMore is the 更多 pane's answer without creating the feature.
func (a *rakko) appsMore() bool { return a.appsF != nil && a.appsF.More() }

// SetPeek turns the closed shell's peek content on or off.
func (a *rakko) SetPeek(on bool) { a.setPeek(on) }

// SyncMousePassThrough re-reads the shell's click-through shape.
func (a *rakko) SyncMousePassThrough() { a.syncMousePassThrough() }

// PeekApps reports whether the wings are the closed shell's current peek.
func (a *rakko) PeekApps() bool { return a.fx.peekKind == peekApps }

// WorkArea is the display's visible frame.
func (a *rakko) WorkArea() mygo.Rectangle { return a.dispWork }

// Bounds is the display's full frame, the work area's fallback.
func (a *rakko) Bounds() mygo.Rectangle { return a.dispBounds }

// StripCenter is the anchor's screen x.
func (a *rakko) StripCenter() int { return a.stripCenter() }

// FrameTop is the shell window's top edge.
func (a *rakko) FrameTop() int { return a.frameTop() }

// SheetTop is the expanded sheet's top inset inside the window.
func (a *rakko) SheetTop() int { return a.sheetTop() }

// EscapeHeld reports whether the panel already holds the global Escape.
func (a *rakko) EscapeHeld() bool { return a.escHeld }

// Escape is the shell's dismiss routing.
func (a *rakko) Escape() { a.escape() }

// The switcher's draw and hit answers without creating it on a cold path.

func (a *rakko) appSwitchOffset() float32 {
	if a.appsF == nil {
		return 0
	}
	return a.appsF.DrawOffset()
}

func (a *rakko) appSwitchOverPop(p mygo.Point) bool {
	return a.appsF != nil && a.appsF.OverPop(p)
}

func (a *rakko) appSwitchEnd() {
	if a.appsF != nil {
		a.appsF.End()
	}
}
