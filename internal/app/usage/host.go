package usage

// The AI usage page's contract with the shell. The feature owns the page,
// the quota and local-usage state, the agent hook socket and the approval
// queue; the shell owns the panel, the windows, the notch geometry and the
// status surfaces the feature reports through. The interface is defined
// here, where it is used, so the feature never imports the app's main
// package.

import (
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the AI usage feature needs from the shell.
type Host interface {
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation and applies it; false when
	// settings.json could not be written and nothing changed.
	UpdateSettings(mutate func(*settings.Settings)) bool
	// Loc is the language the native surfaces and the window titles say.
	Loc() locales.Messages
	// DataDir is where the app's files live; empty in a headless fixture.
	DataDir() string

	// HasWindow is false in a headless fixture: no repaint is possible.
	HasWindow() bool
	// Invalidate repaints the panel, the Settings window and the pins.
	Invalidate()
	// Wake asks the monitor tick to run again soon.
	Wake()

	// ToastInfo posts an ordinary status pill or notch capsule.
	ToastInfo(msg string, until time.Time)
	// ToastError posts an error status: a red dot, and at least four
	// seconds when until is zero. Off the search bar it also reaches
	// Notification Center.
	ToastError(msg string, until time.Time)
	// ToastProgress posts a status whose capsule span is capped at a few
	// seconds while the panel's pill keeps until.
	ToastProgress(msg string, until time.Time)

	// PanelVisible is true while the panel is open (any level).
	PanelVisible() bool
	// PanelLevel is 1 on the search bar, 2 on a page.
	PanelLevel() int
	// CurrentPage is the id of the page the panel shows.
	CurrentPage() string
	// TabPhase is the running tab switch's progress, 1 when settled.
	TabPhase(now time.Time) float32
	// HidePanel folds the panel the way a click outside or a finished
	// drag does.
	HidePanel()

	// IconButton is one 22pt circular icon button for a page's action row.
	IconButton(c *ui.Context, key string, icon *ui.SVG, label string) ui.Element
	// EmptyState is the shared centred empty-page layout.
	EmptyState(c *ui.Context, icon *ui.SVG, title, hint string) ui.Element
	// PanelLabel is the panel's non-content one-line text; while a test
	// measures, it reports labels that do not fit their box.
	PanelLabel(c *ui.Context, key any, text string, size float32, weight int) ui.Element

	// PushLive queues a card on the notch for hold. at is when it arrived.
	PushLive(card LiveCard, hold time.Duration, at time.Time)
	// DropLive removes a card, shown or waiting.
	DropLive(card LiveCard)
	// PreemptLive ends the shown non-ask activity now, so an approval can
	// take the notch.
	PreemptLive(at time.Time)
	// SetLiveUntil changes how long the shown card stays.
	SetLiveUntil(card LiveCard, until time.Time)
	// ShownLive reports whether the notch is showing card right now. The
	// shell's queue is the one source of that answer.
	ShownLive(card LiveCard) bool
	// PushAgentBack notes that n permission requests were handed back to
	// their terminal without ever reaching the screen.
	PushAgentBack(n int, now time.Time)

	// AnchorSize is the resting notch width and height.
	AnchorSize() (w, h float32)
	// NotchHeight is the hardware notch band, 0 without one.
	NotchHeight() float32
	// Island is true when the simulated island replaces the notch.
	Island() bool
	// MaxCardWidth is the widest a card may grow.
	MaxCardWidth() float32

	// FocusMode is true while the app owns the keyboard.
	FocusMode() bool
	// TakeKeyboard makes the app key, as the deny reason field does.
	TakeKeyboard()
	// LeaveFocusMode hands the keyboard back.
	LeaveFocusMode()
	// RegisterKey claims a global shortcut; nil means it was registered.
	RegisterKey(combo string, fn func()) error
	// UnregisterKey releases a shortcut claimed by RegisterKey.
	UnregisterKey(combo string)
}

// Seams are the process calls the feature makes. New fills them with the
// real implementations; a headless test replaces the ones it needs.
type Seams struct {
	RunOnMain      func(func())
	HomeDir        func() (string, error)
	ExecutablePath func() (string, error)
}

// withDefaults fills every seam the caller left zero with the real call.
func (s Seams) withDefaults() Seams {
	if s.RunOnMain == nil {
		s.RunOnMain = mygo.RunOnMain
	}
	if s.HomeDir == nil {
		s.HomeDir = os.UserHomeDir
	}
	if s.ExecutablePath == nil {
		s.ExecutablePath = os.Executable
	}
	return s
}
