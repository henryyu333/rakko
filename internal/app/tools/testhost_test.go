package tools

// The headless fixture the widgets' tests run against: no window, no IOKit,
// no CoreAudio and no user data; every host call is recorded.

import (
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/locales"
)

type fixtureHost struct {
	mu       sync.Mutex
	settings settings.Settings
	loc      locales.Messages
	stop     chan struct{}

	window  bool
	visible bool
	level   int
	page    string
	tabK    float32

	invalidated int
	pins        []string
	wakes       int
	toasts      []string
	notices     []string

	anchW, anchH float32
	wingW        float32
	island       bool
	maxCard      float32

	pinIDs   map[string]bool
	sysmon   bool
	sysmonOn bool

	live []string
	went []string
}

func newFixtureHost() *fixtureHost {
	return &fixtureHost{
		settings: settings.Default(),
		loc:      locales.In("zh-Hans"),
		stop:     make(chan struct{}),
		anchW:    180,
		anchH:    32,
		wingW:    112,
		maxCard:  340,
		pinIDs:   map[string]bool{},
	}
}

func (h *fixtureHost) Loc() locales.Messages { return h.loc }
func (h *fixtureHost) Report(error)          {}
func (h *fixtureHost) Quitting() bool        { return false }
func (h *fixtureHost) Stop() <-chan struct{} { return h.stop }
func (h *fixtureHost) Settings() settings.Settings {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.settings
}
func (h *fixtureHost) UpdateSettings(fn func(*settings.Settings)) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := h.settings
	fn(&next)
	h.settings = next
	return true
}
func (h *fixtureHost) DataDir() string { return "" }
func (h *fixtureHost) HasWindow() bool { return h.window }
func (h *fixtureHost) InvalidatePanel() {
	h.mu.Lock()
	h.invalidated++
	h.mu.Unlock()
}
func (h *fixtureHost) InvalidatePins(ids ...string) {
	h.mu.Lock()
	h.pins = append(h.pins, ids...)
	h.mu.Unlock()
}
func (h *fixtureHost) Wake()               { h.wakes++ }
func (h *fixtureHost) PanelVisible() bool  { return h.visible }
func (h *fixtureHost) PanelLevel() int     { return h.level }
func (h *fixtureHost) CurrentPage() string { return h.page }
func (h *fixtureHost) TabPhase(time.Time) float32 {
	if h.tabK == 0 {
		return 1
	}
	return h.tabK
}
func (h *fixtureHost) ShowPage(id string)                         { h.page, h.level, h.visible = id, 2, true }
func (h *fixtureHost) ShowPanel()                                 { h.visible = true }
func (h *fixtureHost) ToastInfo(msg string, _ time.Time)          { h.toasts = append(h.toasts, msg) }
func (h *fixtureHost) ToastError(msg string, _ time.Time)         { h.toasts = append(h.toasts, msg) }
func (h *fixtureHost) ToastProgress(msg string, _ time.Time)      { h.toasts = append(h.toasts, msg) }
func (h *fixtureHost) ToastQuiet(msg string, _ time.Time, _ bool) { h.toasts = append(h.toasts, msg) }

func (h *fixtureHost) LiveCharging(pct int, _ time.Time) { h.live = append(h.live, "charging") }
func (h *fixtureHost) LiveCharged(pct int, _ time.Time)  { h.live = append(h.live, "charged") }
func (h *fixtureHost) LiveLow(pct int, _ time.Time)      { h.live = append(h.live, "low") }
func (h *fixtureHost) LiveHeadset(name, token string, _ time.Time) {
	h.live = append(h.live, "headset:"+name)
}
func (h *fixtureHost) LiveHeadsetLevels(token string, levels []platform.BatteryLevel) {
	h.live = append(h.live, "levels")
}
func (h *fixtureHost) LiveHeadsetOff(name string, _ time.Time) {
	h.live = append(h.live, "off:"+name)
}
func (h *fixtureHost) LiveDownloaded(paths []string, _ time.Time) {
	h.live = append(h.live, "downloads")
}

func (h *fixtureHost) PanelLabel(key any, text string, size float32, weight int) ui.Element {
	var t ui.Element
	if key != nil {
		t = ui.Text(text).Key(key)
	} else {
		t = ui.Text(text)
	}
	attrs := []style.Attr{style.SingleLine(true), style.FontSize(size)}
	if weight != 0 {
		attrs = append(attrs, style.FontWeight(weight))
	}
	t.Style(attrs...)
	return t
}

func (h *fixtureHost) AppName(bundle string) string   { return bundle }
func (h *fixtureHost) ClipAppIcon(string) *ui.Bitmap  { return nil }
func (h *fixtureHost) Dragging() bool                 { return false }
func (h *fixtureHost) GoHome()                        { h.page, h.visible = "home", true }
func (h *fixtureHost) TakeKeyboard()                  {}
func (h *fixtureHost) LeaveFocusMode()                {}
func (h *fixtureHost) OutputVolume() (float32, bool)  { return 0.5, true }
func (h *fixtureHost) SetOutputVolume(float32) error  { return nil }
func (h *fixtureHost) AnchorSize() (float32, float32) { return h.anchW, h.anchH }
func (h *fixtureHost) LiveWingWidth() float32         { return h.wingW }
func (h *fixtureHost) Island() bool                   { return h.island }
func (h *fixtureHost) MaxCardWidth() float32          { return h.maxCard }
func (h *fixtureHost) HasExpandedPin(id string) bool  { return h.pinIDs[id] }
func (h *fixtureHost) HasSysMonCard() bool            { return h.sysmon }
func (h *fixtureHost) SysMonWingsShown() bool         { return h.sysmonOn }
func (h *fixtureHost) RemoveExpired(time.Time)        { h.went = append(h.went, "retention") }
