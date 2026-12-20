package update

// The update feature's contract with the shell. The feature owns the
// signed check/download/install state machine, its window and the tray,
// panel and Settings wording; the shell owns the running settings copy
// and its one write path, the panel and Settings windows, the keyboard
// handover and the other features whose open windows defer a prompt. The
// interface is declared here, where it is used, so the feature never
// imports the app's main package or another feature.

import (
	"time"

	"rakko/internal/settings"
	"rakko/locales"
)

// A Host is everything the update feature needs from the shell.
type Host interface {
	// Settings is the running copy of the preferences.
	Settings() settings.Settings
	// UpdateSettings saves one mutation through the shell's single write
	// path; false when settings.json could not be written.
	UpdateSettings(mutate func(*settings.Settings)) bool
	// SettingsBroken is true when settings.json could not be read.
	SettingsBroken() bool
	// Loc is the language the menu, pills and windows say.
	Loc() locales.Messages

	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// RepaintPrefs repaints the Settings window when it is open.
	RepaintPrefs()
	// ToastProgress posts a progress status line.
	ToastProgress(msg string, until time.Time)
	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
	// ToastError posts a failure status: a red dot.
	ToastError(msg string, until time.Time)

	// TakeKeyboard makes the app key for the update window.
	TakeKeyboard()
	// ReleaseKeyboard gives the keyboard back by the Settings rules.
	ReleaseKeyboard()
	// ActivateSelf brings the app forward before a window focuses.
	ActivateSelf()
	// FocusPrefs focuses the open Settings window and reports whether it
	// exists; the update window hands the keyboard back there first.
	FocusPrefs() bool
	// Quitting is true during app shutdown.
	Quitting() bool

	// Dragging is true during a file drag: an automatic prompt waits for
	// the gesture to end.
	Dragging() bool
	// RecordingShortcut is true while the shortcut recorder owns the
	// keyboard.
	RecordingShortcut() bool
	// PermissionBusy is true while the permission walk is on screen.
	PermissionBusy() bool
	// RenameOpen is true while the 重新命名 window is open.
	RenameOpen() bool
}
