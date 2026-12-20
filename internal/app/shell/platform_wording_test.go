package shell

import (
	apptray "rakko/internal/app/tray"
	"reflect"
	"testing"

	"rakko/internal/l10n"
	"rakko/locales"
)

// Windows users read shortcuts as the keys they print; macOS keeps its
// glyphs. The same accelerator must give both spellings.
func TestShortcutSpellingFollowsThePlatform(t *testing.T) {
	cases := []struct {
		acc          string
		mac, windows string
	}{
		{"Ctrl+Alt+Space", "⌃⌥Space", "Ctrl+Alt+Space"},
		{"Ctrl+Alt+V", "⌃⌥V", "Ctrl+Alt+V"},
		{"Cmd+Shift+Z", "⌘⇧Z", "Ctrl+Shift+Z"},
		{"CmdOrCtrl+Return", "⌘Return", "Ctrl+Return"},
		{"Super+Alt+2", "⌘⌥2", "Win+Alt+2"},
	}
	for _, tc := range cases {
		if got := l10n.ShortcutLabelFor(false, tc.acc); got != tc.mac {
			t.Errorf("%s on macOS = %q, want %q", tc.acc, got, tc.mac)
		}
		if got := l10n.ShortcutLabelFor(true, tc.acc); got != tc.windows {
			t.Errorf("%s on Windows = %q, want %q", tc.acc, got, tc.windows)
		}
	}

	if got, ok := l10n.ShortcutTokensFor(true, "Ctrl+Alt+Space"); !ok ||
		!reflect.DeepEqual(got, []string{"Ctrl", "Alt", "Space"}) {
		t.Errorf("Windows keycaps = %v (ok=%v), want Ctrl Alt Space", got, ok)
	}
	if got, ok := l10n.ShortcutTokensFor(false, "Ctrl+Alt+Space"); !ok ||
		!reflect.DeepEqual(got, []string{"⌃", "⌥", "Space"}) {
		t.Errorf("macOS keycaps = %v (ok=%v), want ⌃ ⌥ Space", got, ok)
	}
	if got := l10n.ShortcutLabelFor(true, "Bogus+X"); got != "Bogus+X" {
		t.Errorf("malformed accelerator = %q, want it unchanged", got)
	}
}

// The tools catalog offers AirDrop on macOS and omits nearby sharing on Windows.
func TestToolCatalogAirDropFollowsPlatform(t *testing.T) {
	found := false
	for _, def := range testToolCatalog() {
		if def.ID == "airdrop" {
			found = true
			if def.Title(locales.Messages{}) != "隔空投送" {
				t.Errorf("airdrop card title = %q, want 隔空投送", def.Title(locales.Messages{}))
			}
		}
	}
	if found != apptray.AirDrop {
		t.Errorf("toolCatalog contains airdrop = %v, want %v", found, apptray.AirDrop)
	}
}
