package appswitch

// The headless shell the switcher tests run on: screen geometry, one
// settings copy with the real save path, and recorded key/panel/peek calls.
// It embeds the feature so a test reads the mode's own state through the
// same names production code uses.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
	"rakko/locales"
)

type testHost struct {
	*Feature

	settings       settings.Settings
	dataDir        string
	dir            string
	settingsBroken bool

	notchX, notchY int
	y              int
	notchW, notchH int
	dispWork       mygo.Rectangle
	dispBounds     mygo.Rectangle
	frame          mygo.Rectangle
	sheetY         int

	visible bool
	peeking bool
	peekOn  bool

	reg    map[string]func()
	regErr map[string]error

	reports []error
	invalid int
	shows   int
	hides   int
	syncs   int
	escapes int
	escHeld bool
}

func newTestHost() *testHost {
	h := &testHost{
		notchX:   600,
		notchY:   0,
		notchW:   180,
		notchH:   32,
		frame:    mygo.Rectangle{X: 410, Y: 0, Width: 1000, Height: 70},
		dispWork: mygo.Rectangle{X: 0, Y: 0, Width: 2560, Height: 1415},
		settings: settings.Default(),
		reg:      map[string]func(){},
		regErr:   map[string]error{},
	}
	h.dispBounds = h.dispWork
	h.Feature = NewWithSeams(h, DefaultSeams())
	return h
}

func (h *testHost) Loc() locales.Messages       { return locales.In("zh-Hans") }
func (h *testHost) Settings() settings.Settings { return h.settings }
func (h *testHost) SettingsBroken() bool        { return h.settingsBroken }
func (h *testHost) Report(err error)            { h.reports = append(h.reports, err) }
func (h *testHost) InvalidatePanel()            { h.invalid++ }
func (h *testHost) PanelVisible() bool          { return h.visible }
func (h *testHost) HidePanel()                  { h.hides++; h.visible = false }
func (h *testHost) ShowPanel()                  { h.shows++; h.visible = true }
func (h *testHost) SetPeek(on bool)             { h.peekOn = on }
func (h *testHost) SyncMousePassThrough()       { h.syncs++ }
func (h *testHost) PeekApps() bool              { return h.peeking }
func (h *testHost) AnchorSize() (float32, float32) {
	return float32(h.notchW), float32(h.notchH)
}
func (h *testHost) WorkArea() mygo.Rectangle   { return h.dispWork }
func (h *testHost) Bounds() mygo.Rectangle     { return h.dispBounds }
func (h *testHost) PanelFrame() mygo.Rectangle { return h.frame }
func (h *testHost) StripCenter() int           { return h.notchX + h.notchW/2 }
func (h *testHost) FrameTop() int              { return h.frame.Y }
func (h *testHost) SheetTop() int              { return h.sheetY }
func (h *testHost) EscapeHeld() bool           { return h.escHeld }
func (h *testHost) Escape()                    { h.escapes++ }

func (h *testHost) RegisterKey(key string, fn func()) error {
	if err := h.regErr[key]; err != nil {
		return err
	}
	h.reg[key] = fn
	return nil
}

func (h *testHost) UnregisterKey(key string) { delete(h.reg, key) }

func (h *testHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	if h.settingsBroken {
		return false
	}
	next := h.settings
	mutate(&next)
	if h.dataDir != "" {
		if err := settings.Save(h.dataDir, next); err != nil {
			return false
		}
	}
	h.settings = next
	return true
}

var _ = ui.Rect{}

func (h *testHost) anchorSize() (float32, float32) {
	return float32(h.notchW), float32(h.notchH)
}

func (h *testHost) stripCenter() int { return h.notchX + h.notchW/2 }

func (h *testHost) sheetTop() int { return h.sheetY }
