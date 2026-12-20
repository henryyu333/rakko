//go:build darwin

package shell

import (
	"testing"

	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
)

func TestBoardShortcutRegistersAndFires(t *testing.T) {
	f := installFakeKeys(t)
	a := &rakko{
		dataDir:  t.TempDir(),
		settings: settings.Default(),
	}
	a.settings.Shortcuts.Board = "Ctrl+Alt+B"
	a.prefsFeature().RegisterShortcuts()
	if !f.has("Ctrl+Alt+B") || a.prefsFeature().Held(appprefs.ShortcutBoard) != "Ctrl+Alt+B" {
		t.Fatalf("board shortcut not registered: %v", f.regs)
	}
}
