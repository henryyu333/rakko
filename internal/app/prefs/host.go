package prefs

// The Settings window, the permission walk and the first-launch guide's
// contract with the shell. The feature owns the windows, the pages, the
// shortcut recorder and the walk state; the shell owns the running
// preferences copy and its one write path, the panel, the app-level
// setters and every surface the other features own. The interface is
// declared here, where it is used, so the feature never imports the app's
// main package or another feature.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the preferences feature needs from the shell.
type Host interface {
	// Loc is the language the window and the guide say.
	Loc() locales.Messages
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation and applies it; false when
	// settings.json could not be written and nothing changed.
	UpdateSettings(mutate func(*settings.Settings)) bool
	// SettingsBroken is true when settings.json could not be read: every
	// page is locked and no write is attempted.
	SettingsBroken() bool
	// DataDir is where the app's files live; empty in a headless fixture.
	DataDir() string
	// ProductName is the app's display name ("Rakko").
	ProductName() string
	// AppName is the display name of a bundle id, "" when unknown.
	AppName(bundle string) string

	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Notice appends a startup problem without hiding an earlier status.
	Notice(msg string)
	// ToastInfo posts an ordinary status pill or notch capsule.
	ToastInfo(msg string, until time.Time)
	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
	// Quitting is true during app shutdown.
	Quitting() bool

	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// PanelLabel is the panel's non-content one-line text.
	PanelLabel(c *ui.Context, key any, text string, size float32, weight int) ui.Element

	// FocusMode is true while the panel owns the keyboard for clipboard
	// search.
	FocusMode() bool
	// PanelVisible is true while the panel is open (any level).
	PanelVisible() bool
	// PanelLevel is 1 on the search bar, 2 on a page.
	PanelLevel() int
	// CurrentTab is the id the panel switched to, even before its page is
	// registered or enabled.
	CurrentTab() string
	// FocusPanel makes the panel window key again.
	FocusPanel()
	// HidePanel folds the panel the way its own dismissal does.
	HidePanel()
	// PriorAppPID is the app to give the keyboard back to, 0 for none.
	PriorAppPID() int
	// HandBackApp gives the keyboard back to pid.
	HandBackApp(pid int)
	// HoldKeys takes the app's global Esc/Space.
	HoldKeys()
	// ReleaseKeys gives them up.
	ReleaseKeys()

	// RegisterKey claims a global shortcut; an error means another app
	// holds it.
	RegisterKey(acc string, fn func()) error
	// UnregisterKey releases a global shortcut.
	UnregisterKey(acc string)

	// ShortcutAction is what pressing kind runs, nil for an unbound kind.
	ShortcutAction(kind ShortcutKind) func()

	// SetLanguage applies and persists a language tag ("" follows the
	// system).
	SetLanguage(tag string)
	// SetSearchMode applies and persists the default search scope.
	SetSearchMode(mode settings.SearchMode)
	// SetShellStyle switches between the notch and the simulated island.
	SetShellStyle(style settings.ShellStyle)
	// ResetIslandPosition returns the dragged island to its rest spot.
	ResetIslandPosition()
	// SetLiveActivity mutates one live-activity switch and applies it.
	SetLiveActivity(mutate func(*settings.Settings))
	// SetSnapWindows turns window snapping on or off.
	SetSnapWindows(on bool)
	// SetSysMon mutates the system-monitor settings and applies them.
	SetSysMon(mutate func(*settings.SysMonSettings))
	// SetRetention applies and persists the cleanup retention.
	SetRetention(days int)
	// SetRemoveAfterDrag applies and persists the drag-out switch.
	SetRemoveAfterDrag(on bool)
	// SetClipboardLimit applies and persists the history limit.
	SetClipboardLimit(n int)
	// SetClipboardEnabled applies and persists the recorder switch.
	SetClipboardEnabled(on bool)
	// RemoveExcludedApp removes a bundle id from the clipboard exclusions.
	RemoveExcludedApp(bundleID string)

	// RefreshDisplayOptions re-reads the display list and marks this shell's display.
	RefreshDisplayOptions()
	// Island is true when the simulated island replaces the notch.
	Island() bool
	// NativeNotchGlass reports whether this build can render the notch
	// with the system's Liquid Glass material.
	NativeNotchGlass() bool
	// HasPetArtwork reports the desktop pet's artwork on this platform.
	HasPetArtwork() bool

	// OtterImage is the bundled otter pose named name, nil when missing.
	OtterImage(name string) *ui.Bitmap
	// BundleIcon is this app's own icon, nil when missing.
	BundleIcon() *ui.Bitmap
	// CompanionDays is the companionship day count and whether there is
	// one to show.
	CompanionDays(now time.Time) (int, bool)
	// CompanionClicked reports the support button was clicked this run.
	CompanionClicked() bool
	// OpenSupport opens the support page.
	OpenSupport()
	// UpdateBusy is true while a check, download or staged install owns
	// the update row.
	UpdateBusy() bool
	// CheckUpdates asks the update feature for a check; manual marks a
	// click on the Settings button.
	CheckUpdates(manual bool)

	// ShotActive is true while a screenshot is being taken.
	ShotActive() bool
	// OCRScanning is true while the screen-text reader runs.
	OCRScanning() bool
	// PetStart admits the desktop pet after the guide retires.
	PetStart()
}

// Sections are the Settings groups whose settings belong to another
// feature. The shell assembles them beside this feature and hands each
// one the exact place the page puts it; nil leaves the group out, which is
// what a headless fixture and a platform without that feature see.
type Sections struct {
	// Display draws the 显示 group's rows on the 外形 page.
	Display func(c *ui.Context)
	// Pet draws the 桌宠 group on the 外形 page.
	Pet func(c *ui.Context)
	// AIUsage draws the 套餐额度, Agent 完成提醒 and Agent 审批 groups on
	// the AI 用量 page, after its enable group.
	AIUsage func(c *ui.Context)
	// Update draws the 更新 card on the 关于 page.
	Update func(c *ui.Context)
}
