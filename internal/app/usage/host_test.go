package usage

// The fixture's shell: just enough of the app for the page to draw and
// report. It keeps the state the page reads (settings, visibility, page
// name) and records what the page says (toasts, notices, repaints), so a
// test asserts the feature's behaviour without a window server.

import (
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
	"rakko/locales"
)

type fixtureHost struct {
	mu       sync.Mutex
	settings settings.Settings
	dataDir  string
	homeDir  string
	exePath  string
	locale   string
	page     string
	visible  bool
	level    int
	tabPhase float32
	window   bool

	invalidated int
	hidden      int
	notices     []string
	toasts      []fixtureToast

	// Live cards: what the feature pushed, the queue and who is on screen.
	pushed  []LiveCard
	live    fixtureQueue
	back    int
	anchorW float32
	anchorH float32
	notchH  float32
	island  bool
	maxCard float32
	focused bool
	keys    int
	keyFn   map[string]func()

	// view renders the page as the panel would; a test that needs a new
	// tester asks for it here.
	view func()

	// f is the feature under test in the agent and approval fixtures.
	f *Feature
}

type fixtureToast struct {
	msg  string
	kind string
}

func (h *fixtureHost) Settings() settings.Settings { return h.settings }

// testSeams is the fixture's process environment: a test home and binary
// keep every agent read on the fixture's own paths.
func testSeams(h *fixtureHost, main func(func())) Seams {
	return Seams{
		RunOnMain:      main,
		HomeDir:        func() (string, error) { return h.homeDir, nil },
		ExecutablePath: func() (string, error) { return h.exePath, nil },
	}
}

func (h *fixtureHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	next := h.settings
	mutate(&next)
	h.settings = next
	if h.f != nil {
		h.f.SettingsChanged()
	}
	return true
}

func (h *fixtureHost) Loc() locales.Messages {
	if h.locale != "" {
		return locales.In(h.locale)
	}
	return locales.In(h.settings.Language)
}

func (h *fixtureHost) DataDir() string { return h.dataDir }
func (h *fixtureHost) HasWindow() bool { return h.window }
func (h *fixtureHost) Invalidate()     { h.mu.Lock(); h.invalidated++; h.mu.Unlock() }
func (h *fixtureHost) Wake()           {}

func (h *fixtureHost) Report(err error) { h.recordToast("report", err.Error()) }

func (h *fixtureHost) ToastInfo(msg string, until time.Time)     { h.recordToast("info", msg) }
func (h *fixtureHost) ToastError(msg string, until time.Time)    { h.recordToast("error", msg) }
func (h *fixtureHost) ToastProgress(msg string, until time.Time) { h.recordToast("progress", msg) }

func (h *fixtureHost) recordToast(kind, msg string) {
	h.mu.Lock()
	h.toasts = append(h.toasts, fixtureToast{msg: msg, kind: kind})
	h.mu.Unlock()
}

func (h *fixtureHost) Notice(msg string) {
	h.mu.Lock()
	h.notices = append(h.notices, msg)
	h.mu.Unlock()
}

func (h *fixtureHost) Notify(title, body string) bool { return true }

func (h *fixtureHost) PanelVisible() bool  { return h.visible }
func (h *fixtureHost) PanelLevel() int     { return h.level }
func (h *fixtureHost) CurrentPage() string { return h.page }
func (h *fixtureHost) TabPhase(time.Time) float32 {
	if h.tabPhase == 0 {
		return 1
	}
	return h.tabPhase
}

func (h *fixtureHost) HidePanel() {
	h.visible = false
	h.hidden++
	q := &h.live
	if q.shown {
		if ask, ok := q.cur.card.(LiveAsk); !ok || !ask.Active() {
			q.shown = false
			q.cur = fixtureEvent{}
			q.until = time.Time{}
		}
	}
	kept := q.queued[:0]
	for _, ev := range q.queued {
		if ask, ok := ev.card.(LiveAsk); ok && ask.Active() {
			kept = append(kept, ev)
		}
	}
	q.queued = kept
}

// lastToast returns the newest message of any kind, "" when none.
func (h *fixtureHost) lastToast() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.toasts) == 0 {
		return ""
	}
	return h.toasts[len(h.toasts)-1].msg
}

// IconButton is the shell's 22pt circular band button.
func (h *fixtureHost) IconButton(key string, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(fill2))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(ink2), s.Hover(s.TextColor(ink)))
	})
	return b
}

// EmptyState is the shell's centred empty-page layout.
func (h *fixtureHost) EmptyState(icon *ui.SVG, title, text string) ui.Element {
	return ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		plate := ui.Row().Key("empty-plate").Style(s.Width(44), s.Height(44), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.Background(fill1), s.BorderWidth(0.5), s.BorderColor(s.RGBA(255, 255, 255, 0.08)))
		plate.Children(func() {
			ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(ink2))
		})
		h.PanelLabel(nil, title, 12.5, 500).Style(s.TextColor(ink2))
		if text != "" {
			h.PanelLabel(nil, text, 11, 0).Style(s.TextAlign(s.Center), s.TextColor(ink3))
		}
	})
}

// PanelLabel is a one-line, non-wrapping label.
func (h *fixtureHost) PanelLabel(key any, text string, size float32, weight int) ui.Element {
	var t ui.Element
	if key != nil {
		t = ui.Text(text).Key(key)
	} else {
		t = ui.Text(text)
	}
	attrs := []s.Attr{s.SingleLine(true), s.FontSize(size)}
	if weight != 0 {
		attrs = append(attrs, s.FontWeight(weight))
	}
	t.Style(attrs...)
	return t
}

type fixtureKind int

const (
	fixtureAgentDone fixtureKind = iota
	fixtureAgentAsk
	fixtureAgentBack
)

type fixtureEvent struct {
	kind     fixtureKind
	card     LiveCard
	hold     time.Duration
	queuedAt time.Time
	pct      int
}

type fixtureQueue struct {
	queued []fixtureEvent
	cur    fixtureEvent
	until  time.Time
	shown  bool
}

// PushLive queues a card; liveNow shows it the way the notch does.
func (h *fixtureHost) PushLive(card LiveCard, hold time.Duration, at time.Time) {
	kind := fixtureAgentDone
	if _, ok := card.(LiveAsk); ok {
		kind = fixtureAgentAsk
	}
	h.live.queued = append(h.live.queued, fixtureEvent{kind: kind, card: card, hold: hold, queuedAt: at})
	h.pushed = append(h.pushed, card)
}

// liveNow advances the fixture queue and returns the card to draw.
func (h *fixtureHost) liveNow(now time.Time, allow bool) (fixtureEvent, bool) {
	q := &h.live
	if !allow {
		// A permission request may claim the notch while a drag or the
		// guide would otherwise hold it, as long as it is not folding.
		if len(q.queued) == 0 || q.queued[0].kind != fixtureAgentAsk || h.visible {
			return fixtureEvent{}, false
		}
	}
	if q.shown {
		if now.Before(q.until) {
			return q.cur, true
		}
		if ask, ok := q.cur.card.(LiveAsk); ok {
			ask.OffScreen()
		}
		q.shown = false
		q.cur = fixtureEvent{}
	}
	if len(q.queued) == 0 {
		return fixtureEvent{}, false
	}
	ev := q.queued[0]
	q.queued = q.queued[1:]
	until := now.Add(ev.hold)
	if ev.kind == fixtureAgentAsk {
		ask := ev.card.(LiveAsk)
		if !ask.Arm(now) {
			ask.Expire(now)
			h.PushAgentBack(1, now)
			return fixtureEvent{}, false
		}
		until = ask.Deadline()
	}
	q.cur, q.until, q.shown = ev, until, true
	if ev.kind == fixtureAgentAsk {
		ev.card.(LiveAsk).OnScreen()
	}
	return ev, true
}

// liveAllow mirrors the shell's gate: no transient activity over the open
// panel or the first-launch guide.
func (h *fixtureHost) liveAllow() bool {
	return !h.visible && !h.settings.Onboarding.Pending
}

func (h *fixtureHost) DropLive(card LiveCard) {
	if h.live.shown && h.live.cur.card == card {
		if ask, ok := h.live.cur.card.(LiveAsk); ok {
			ask.OffScreen()
		}
		h.live.shown = false
		h.live.cur = fixtureEvent{}
		h.live.until = time.Time{}
	}
	kept := h.live.queued[:0]
	for _, ev := range h.live.queued {
		if ev.card != card {
			kept = append(kept, ev)
		}
	}
	h.live.queued = kept
}

func (h *fixtureHost) PreemptLive(at time.Time) {
	if h.live.shown && h.live.cur.kind != fixtureAgentAsk {
		h.live.until = at
	}
}

func (h *fixtureHost) SetLiveUntil(card LiveCard, until time.Time) {
	if h.live.shown && h.live.cur.card == card {
		h.live.until = until
	}
}

func (h *fixtureHost) ShownLive(card LiveCard) bool {
	return h.live.shown && h.live.cur.card == card
}

func (h *fixtureHost) PushAgentBack(n int, now time.Time) {
	h.back += n
	h.live.queued = append(h.live.queued, fixtureEvent{kind: fixtureAgentBack, pct: n, queuedAt: now})
}

func (h *fixtureHost) AnchorSize() (float32, float32) { return h.anchorW, h.anchorH }
func (h *fixtureHost) NotchHeight() float32           { return h.notchH }
func (h *fixtureHost) Island() bool                   { return h.island }
func (h *fixtureHost) MaxCardWidth() float32          { return h.maxCard }

func (h *fixtureHost) FocusMode() bool { return h.focused }
func (h *fixtureHost) TakeKeyboard()   { h.keys++; h.focused = true }
func (h *fixtureHost) LeaveFocusMode() { h.focused = false }

func (h *fixtureHost) RegisterKey(combo string, fn func()) error {
	if h.keyFn == nil {
		h.keyFn = map[string]func(){}
	}
	h.keyFn[combo] = fn
	return nil
}

func (h *fixtureHost) UnregisterKey(combo string) { delete(h.keyFn, combo) }

func (h *fixtureHost) agentFeature() *agentNotifyFeature { return h.f.agentFeature() }
func (h *fixtureHost) approvalFeature() *approvalFeature { return h.f.approvalFeature() }
