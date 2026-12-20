//go:build darwin

package prefs

// The recorder's grammar and the shipped defaults.

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/settings"
)

func TestShortcutAcceleratorAndConfirmRules(t *testing.T) {
	cases := []struct {
		mods ui.Modifiers
		key  ui.Key
		acc  string
		ask  bool
	}{
		{0, ui.KeyF1, "F1", false},
		{ui.Shift, ui.KeyF5, "Shift+F5", false},
		{0, ui.KeyLeft, "Left", false},
		{0, ui.KeyPageDown, "PageDown", false},
		{0, ui.KeyInsert, "Insert", false},
		{0, ui.KeyA, "A", true},
		{ui.Shift, ui.KeyA, "Shift+A", true},
		{ui.Ctrl, ui.KeyA, "Ctrl+A", false},
		{0, ui.Key0, "0", true},
		{0, ui.KeySpace, "Space", true},
		{ui.Alt, ui.KeySpace, "Alt+Space", false},
		{0, ui.KeyComma, ",", true},
		{0, ui.KeyEnter, "Enter", true},
	}
	for _, tc := range cases {
		acc, ok := ShortcutAccelerator(tc.mods, tc.key)
		if !ok || acc != tc.acc {
			t.Errorf("ShortcutAccelerator(%v, %v) = %q, %v; want %q", tc.mods, tc.key, acc, ok, tc.acc)
		}
		if got := ShortcutNeedsConfirm(tc.mods, tc.key); got != tc.ask {
			t.Errorf("ShortcutNeedsConfirm(%v, %v) = %v, want %v", tc.mods, tc.key, got, tc.ask)
		}
	}
	if _, ok := ShortcutAccelerator(0, ui.KeyUnknown); ok {
		t.Fatal("an unnamed key made an accelerator")
	}
	// The page shows the new spellings.
	if tokens, ok := l10n.ShortcutTokens("Shift+F5"); !ok || !slices.Equal(tokens, []string{"⇧", "F5"}) {
		t.Fatalf("Shift+F5 tokens = %v, %v", tokens, ok)
	}
	if got := l10n.ShortcutLabel("F5"); got != "F5" {
		t.Fatalf("ShortcutLabel(F5) = %q", got)
	}
}

// A click outside the keycaps ends the recording, like Esc.
func TestShortcutDefaultsForNewKindsAreUnset(t *testing.T) {
	def := settings.Default().Shortcuts
	for name, acc := range map[string]string{
		"playPause": def.PlayPause, "previous": def.Previous, "next": def.Next,
		"tools": def.Tools, "usage": def.Usage, "awake": def.Awake,
		"note": def.Note, "pet": def.Pet,
	} {
		if acc != "" {
			t.Fatalf("%s defaults to %q, want unset", name, acc)
		}
	}
}
