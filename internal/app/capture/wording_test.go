//go:build darwin

package capture

// The screenshot toolbar's tooltips teach the keys the running platform's
// users press: macOS glyphs, Windows words.

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
)

func TestScreenshotTipsSpellWindowsKeys(t *testing.T) {
	orig := l10n.ForWindows
	l10n.ForWindows = true
	t.Cleanup(func() { l10n.ForWindows = orig })

	got := map[shotBarKind]string{}
	view := ui.NewTester(func(c *ui.Context) {
		for _, it := range []shotBarItem{
			{kind: shotBarUndo}, {kind: shotBarRedo},
			{kind: shotBarSave}, {kind: shotBarCopy},
		} {
			_, keys := shotBarTip(c, it)
			got[it.kind] = keys
		}
	}, 10, 10)
	view.SetLocale("zh-Hans")
	view.Frame()

	for kind, want := range map[shotBarKind]string{
		shotBarUndo: "Ctrl+Z", shotBarRedo: "Ctrl+Shift+Z",
		shotBarSave: "Ctrl+S", shotBarCopy: "Ctrl+C",
	} {
		if got[kind] != want {
			t.Errorf("shot tooltip %d = %q, want %q", kind, got[kind], want)
		}
	}
}
