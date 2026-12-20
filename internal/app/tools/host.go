package tools

// The tool widgets' contract with the shell. A widget owns its own state and
// drawing; the shell owns the panel, the notch geometry, the windows, the
// store and every status surface. The interface is defined here, where it is
// used, so the feature never imports the app's main package.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the tool widgets need from the shell.
type Host interface {
	// Loc is the language the native surfaces and the window titles say.
	Loc() locales.Messages
	// Quitting is true during app shutdown.
	Quitting() bool
	// Stop closes when the app begins to quit.
	Stop() <-chan struct{}
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation and applies it; false when
	// settings.json could not be written and nothing changed.
	UpdateSettings(mutate func(*settings.Settings)) bool

	// HasWindow is false in a headless fixture: no repaint is possible.
	HasWindow() bool
	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// InvalidatePins repaints the desktop card with this ID.
	InvalidatePins(cardIDs ...string)
	// Wake asks the monitor tick to run again soon.
	Wake()

	// PanelVisible is true while the panel is open (any level).
	PanelVisible() bool
	// PanelLevel is 1 on the search bar, 2 on a page.
	PanelLevel() int
	// CurrentPage is the id of the page the panel shows.
	CurrentPage() string
	// TabPhase is the running tab switch's progress, 1 when settled.
	TabPhase(now time.Time) float32
	// ShowPage opens one page of the panel by its id.
	ShowPage(id string)
	// ShowPanel opens the panel the way a hover press does.
	ShowPanel()

	// ToastInfo posts an ordinary status pill or notch capsule.
	ToastInfo(msg string, until time.Time)
	// ToastError posts an error status: a red dot.
	ToastError(msg string, until time.Time)

	// LiveCharging, LiveCharged and LiveLow post power notices at the tick
	// that saw the change.
	LiveCharging(pct int, now time.Time)
	LiveCharged(pct int, now time.Time)
	LiveLow(pct int, now time.Time)
	// LiveHeadset posts a connection notice; token identifies the
	// connection a late battery reading belongs to.
	LiveHeadset(name, token string, now time.Time)
	// LiveHeadsetLevels fills a posted headset notice in.
	LiveHeadsetLevels(token string, levels []platform.BatteryLevel)
	// LiveHeadsetOff posts a removal notice.
	LiveHeadsetOff(name string, now time.Time)
	// LiveDownloaded posts one scan's completed downloads.
	LiveDownloaded(paths []string, now time.Time)

	// PanelLabel is the panel's non-content one-line text.
	PanelLabel(c *ui.Context, key any, text string, size float32, weight int) ui.Element
	// AppName is the display name of a bundle id, "" when unknown.
	AppName(bundle string) string
	// ClipAppIcon is a bundle id's icon for the weekly report's app rows.
	ClipAppIcon(bundle string) *ui.Bitmap
	// Dragging is true while the shell is moving files.
	Dragging() bool
	// GoHome opens the panel on the search bar.
	GoHome()
	// TakeKeyboard makes the app key.
	TakeKeyboard()
	// LeaveFocusMode hands the keyboard back.
	LeaveFocusMode()

	// AnchorSize is the resting notch width and height.
	AnchorSize() (w, h float32)
	// LiveWingWidth is how far one wing grows beside the notch.
	LiveWingWidth() float32
	// Island is true when the simulated island replaces the notch.
	Island() bool
	// MaxCardWidth is the widest a card may grow.
	MaxCardWidth() float32
	// HasExpandedPin reports an expanded desktop card with this ID.
	HasExpandedPin(cardID string) bool

	// HasSysMonCard reports a sysmon card in the tools layout.
	HasSysMonCard() bool
	// SysMonWingsShown reports that the resting sysmon wings are the shape
	// on the closed notch right now.
	SysMonWingsShown() bool

	// RemoveExpired applies the retention setting once.
	RemoveExpired(now time.Time)
}
