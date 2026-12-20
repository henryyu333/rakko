package prefs

import (
	"testing"

	"rakko/internal/settings"
)

type guardHost struct {
	Host
	settings settings.Settings
	broken   bool
}

func (h *guardHost) Settings() settings.Settings { return h.settings }

func (h *guardHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	mutate(&h.settings)
	return true
}

func (h *guardHost) SettingsBroken() bool { return h.broken }
func (h *guardHost) InvalidatePanel()     {}

// Replacing the seams must keep the Settings opener bound, exactly as the
// constructor leaves it: ShowPermissions calls it unconditionally.
func TestSetSeamsForTestBindsOpenSettings(t *testing.T) {
	f := NewWithSeams(&guardHost{settings: settings.Default()}, Sections{}, DefaultSeams())
	f.SetSeamsForTest(Seams{})
	if f.seams.OpenSettings == nil {
		t.Fatal("SetSeamsForTest left OpenSettings nil")
	}
}

// Clearing a shortcut on a feature whose shortcut maps were never built
// must report the failure on the row, not panic on a nil map.
func TestClearShortcutWithoutMapsDoesNotPanic(t *testing.T) {
	h := &guardHost{settings: settings.Default(), broken: true}
	f := NewWithSeams(h, Sections{}, DefaultSeams())
	if f.busy != nil {
		t.Fatal("the fixture unexpectedly has a busy map")
	}
	f.ClearShortcut(ShortcutToggle)
	if !f.busy[ShortcutToggle] {
		t.Fatal("the failed clear was not kept on the row")
	}
}
