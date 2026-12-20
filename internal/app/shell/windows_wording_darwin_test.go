//go:build darwin

package shell

// The Windows wording as the Settings window actually draws it: with the
// platform switched, both languages show Windows names and no macOS glyphs
// or Mac-only labels survive on any page that Windows opens.

import (
	"strings"
	"testing"

	"rakko/internal/l10n"
	"rakko/locales"
)

func TestWindowsSettingsPagesSayWindowsWords(t *testing.T) {
	orig := l10n.ForWindows
	l10n.ForWindows = true
	t.Cleanup(func() { l10n.ForWindows = orig })

	macOnly := []string{
		"⌘", "⌃", "⌥", "⇧", "↩",
		"访达", "Finder", "隔空投送", "AirDrop",
		"菜单栏", "快速查看", "Quick Look",
		"减少透明度", "Reduce Transparency",
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		a, view := newSettingsRakko(t)
		a.locale = lang
		view.SetLocale(lang)
		l := locales.In(lang)
		pages := []string{
			l.General(), l.SettingsNotchNav(),
			l.SettingsShortcutsSection(), l.SettingsAISection(),
		}
		for _, nav := range pages {
			openSettingsPage(t, view, nav)
			view.Frame()
			joined := strings.Join(view.Texts(), "\n")
			for _, bad := range macOnly {
				if strings.Contains(joined, bad) {
					t.Errorf("%s/%s still says %q: %q", lang, nav, bad, joined)
				}
			}
		}

		openSettingsPage(t, view, l.General())
		view.Frame()
		want := l10n.OSTextFor(true, l.SettingsLoginRow(), l.SettingsLoginRowWin())
		if !strings.Contains(strings.Join(view.Texts(), "\n"), want) {
			t.Errorf("%s general page missing %q", lang, want)
		}

		openSettingsPage(t, view, l.SettingsShortcutsSection())
		view.Frame()
		for _, cap := range []string{"Ctrl", "Alt", "Space"} {
			if !view.HasText(cap) {
				t.Errorf("%s shortcuts page does not show the %q keycap", lang, cap)
			}
		}

		openSettingsPage(t, view, l.SettingsNotchNav())
		view.Frame()
		joined := strings.Join(view.Texts(), "\n")
		want = l10n.OSTextFor(true, l.ShellStyleNotch(), l.ShellStyleNotchWin())
		if !strings.Contains(joined, want) {
			t.Errorf("%s appearance page missing %q", lang, want)
		}
		want = l10n.OSTextFor(true, l.SettingsSnapRow(), l.SettingsSnapRowWin())
		if !strings.Contains(joined, want) {
			t.Errorf("%s appearance page missing %q", lang, want)
		}
	}
}
