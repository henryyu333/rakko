package prefs

// The Settings window's own controls, tested where they live.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The confirm row's buttons answer only a real release on themselves: a
// canceled press (the system took the pointer) and a release outside pick
// nothing.
func TestSettingsConfirmButtonNeedsItsOwnRelease(t *testing.T) {
	fired := 0
	view := ui.NewTester(func() {
		settingsConfirmButton("test", "继续", true, func() { fired++ })
	}, 200, 60)
	view.Frame()
	r, ok := view.Find("继续")
	if !ok {
		t.Fatalf("the button did not draw: %v", view.Texts())
	}
	p := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
	view.Press(p, 0)
	view.CancelPress()
	if fired != 0 {
		t.Fatalf("a canceled press chose the button %d times", fired)
	}
	view.Press(p, 0)
	view.Release(ui.Point{X: 195, Y: 55})
	if fired != 0 {
		t.Fatalf("a release outside the button chose it %d times", fired)
	}
	view.Press(p, 0)
	view.Release(p)
	if fired != 1 {
		t.Fatalf("a release on the button chose it %d times, want once", fired)
	}
}

// keyboardFixture is the minimal host the handover's pure decision reads.
type keyboardFixture struct {
	Host
	visible   bool
	level     int
	focusMode bool
}

func (h *keyboardFixture) PanelVisible() bool { return h.visible }
func (h *keyboardFixture) PanelLevel() int    { return h.level }
func (h *keyboardFixture) FocusMode() bool    { return h.focusMode }

// settingsKeyboardExit is the pure decision the handover runs on.
func TestSettingsKeyboardExit(t *testing.T) {
	if got := (&Feature{host: &keyboardFixture{visible: true, level: 2, focusMode: true}}).keyboardExit(); got != settingsToPanel {
		t.Fatalf("clipboard search must win: %v", got)
	}
	if got := (&Feature{host: &keyboardFixture{visible: true, level: 2}}).keyboardExit(); got != settingsToRakko {
		t.Fatalf("an open panel takes the keys back: %v", got)
	}
	if got := (&Feature{host: &keyboardFixture{}}).keyboardExit(); got != settingsToPrevApp {
		t.Fatalf("otherwise the app we came from gets the keyboard: %v", got)
	}
}
