package companion

// The companion feature's contract with the shell. The feature owns the
// desktop otter (its window, pose, press session and remembered place), the
// brand artwork and the support line's click; the shell owns the panel, the
// settings write path, the pin geometry the otter shares with desktop cards,
// the tray's receive path and the windows around it.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/companion"
	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the companion feature needs from the shell.
type Host interface {
	// Loc is the language the window title, menu and labels say.
	Loc() locales.Messages
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation through the shell's one write path.
	UpdateSettings(mutate func(*settings.Settings)) bool
	// SettingsBroken is true when settings.json could not be read.
	SettingsBroken() bool
	// Report shows a failure the way the app reports every other one.
	Report(error)

	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// RepaintPrefs repaints the Settings window when it is open.
	RepaintPrefs()
	// PanelVisible reports the expanded panel.
	PanelVisible() bool
	// ShowPanel opens the panel at its resting page.
	ShowPanel()
	// SetPeek turns the closed shell's peek content on or off.
	SetPeek(bool)

	// Dragging is true during a file drag.
	Dragging() bool
	// OwnDrag is true when the drag started from Rakko's own tray.
	OwnDrag() bool
	// DesktopDropOptions is the transfer contract every desktop drop zone
	// reads; the tool page narrows its own copy to files.
	DesktopDropOptions() transfer.DropOptions
	// Receive adds a drop to the tray through the shell's one path.
	Receive(transfer.Data) error

	// NewOverlayWindow creates the transparent floating window the otter
	// lives in.
	NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func(*ui.Context)) *mygo.Window

	// CompanionStore is the loaded companionship record, nil before
	// startup loads it.
	CompanionStore() *companion.Store
	// OnboardingPending is true while the first-launch guide is owed.
	OnboardingPending() bool
	// OpenSettings shows the Settings window.
	OpenSettings()

	// Displays is the display list the desktop cards measure against.
	Displays() []mygo.Display
	// DisplayKey is a display's stable settings key.
	DisplayKey(display int64) string
	// PinArea is a display's work area for desktop cards and the otter.
	PinArea(display int64) mygo.Rectangle
	// PinReturnZone reports a carried thing put back into the shell.
	PinReturnZone(frame mygo.Rectangle, p mygo.Point) bool
	// PinTouches reports two boxes overlapping with the pin tolerance.
	PinTouches(frame, r mygo.Rectangle) bool
	// Island is true when the floating island replaces the notch.
	Island() bool
	// IslandRect is the floating island's box.
	IslandRect() mygo.Rectangle
	// DisplayIDAt is the display p falls on, keeping fallback when none.
	DisplayIDAt(p mygo.Point, fallback int64) int64
}
