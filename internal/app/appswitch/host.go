package appswitch

// The app switcher's contract with the shell. The feature owns the wings'
// mode: the snapshot, the selection, the key holds, the pin list and the
// 更多 / 编辑常用应用 panes. The shell owns the panel, the frame and the
// pointer gate, the running settings copy, the global key registration and
// the screen geometry. The interface is declared here, where it is used, so
// the feature never imports the app's main package or another feature.

import (
	"github.com/egoist/mygo"

	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the app switcher needs from the shell.
type Host interface {
	// Loc is the language the wings and panes say.
	Loc() locales.Messages
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation through the shell's single write
	// path; false when settings.json could not be written.
	UpdateSettings(mutate func(*settings.Settings)) bool
	// SettingsBroken is true when settings.json could not be read: the
	// manage pane stays read-only.
	SettingsBroken() bool
	// Report shows a failure the way the app reports every other one.
	Report(error)

	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// PanelVisible reports the expanded panel.
	PanelVisible() bool
	// HidePanel folds the panel by its own dismissal.
	HidePanel()
	// ShowPanel opens the panel at its resting page.
	ShowPanel()

	// SetPeek turns the closed shell's peek content on or off.
	SetPeek(bool)
	// SyncMousePassThrough re-reads the shell's click-through shape.
	SyncMousePassThrough()
	// PeekApps reports whether the shell's current peek content is these
	// wings: the drawn shell's offset only applies then.
	PeekApps() bool

	// AnchorSize is the resting notch width and height.
	AnchorSize() (w, h float32)
	// WorkArea is the display's visible frame.
	WorkArea() mygo.Rectangle
	// Bounds is the display's full frame, the fallback work area.
	Bounds() mygo.Rectangle
	// PanelFrame is the shell window's current frame, for window-local
	// paint rectangles.
	PanelFrame() mygo.Rectangle
	// StripCenter is the anchor's screen x.
	StripCenter() int
	// FrameTop is the shell window's top edge.
	FrameTop() int
	// SheetTop is the expanded sheet's top inset inside the window.
	SheetTop() int

	// RegisterKey claims a global key while the mode is open; an error
	// leaves that key to the mouse.
	RegisterKey(key string, fn func()) error
	// UnregisterKey releases one.
	UnregisterKey(key string)
	// EscapeHeld reports whether the panel already holds Escape: the mode
	// then rides that registration instead of grabbing a second one.
	EscapeHeld() bool
	// Escape is the shell's dismiss routing, the callback an Escape hold
	// runs.
	Escape()
}
