package shell

// The AI usage page's shell-side glue: the status surfaces the feature
// reports through, the page adapter, and the tick. The page, quota state,
// agent socket and approval queue live in internal/app/usage.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
)

// mygoSecretBackend reads and deletes the previous app identity's keychain
// entries, so the key file can migrate them once on first read.
type mygoSecretBackend struct{}

func (mygoSecretBackend) Get(key string) ([]byte, error) { return mygo.Secrets.Get(key) }
func (mygoSecretBackend) Delete(key string) error        { return mygo.Secrets.Delete(key) }

// usageSeams is the feature's process environment plus the main-thread
// hand-off. The home and executable are test-overridable here, not on the
// Host contract.
func usageSeams(s *shellSeams) appusage.Seams {
	return appusage.Seams{RunOnMain: s.RunOnMain, HomeDir: s.UsageHome, ExecutablePath: s.UsageExe}
}

// usageFeature is the feature, created on first use for a shell surface
// that only needs its settings or status reads.
func (a *rakko) usageFeature() *appusage.Feature {
	if a.usage == nil {
		a.usage = appusage.NewWithSeams(a, appusage.Deps{}, usageSeams(a.seam()))
	}
	return a.usage
}

// usagePage adapts the feature to the panel's page contract. The page ids
// and interfaces stay in the shell; the feature only knows its own name.
type usagePage struct{ f *appusage.Feature }

func newUsagePage(f *appusage.Feature) *usagePage { return &usagePage{f: f} }

func (p *usagePage) id() pageID                                     { return pageUsage }
func (p *usagePage) label() string                                  { return p.f.Label() }
func (p *usagePage) enabled() bool                                  { return p.f.Enabled() }
func (p *usagePage) icon(active bool) ui.Element                    { return p.f.Icon(active) }
func (p *usagePage) width() float32                                 { return p.f.Width() }
func (p *usagePage) maxSize() (float32, float32)                    { return p.f.MaxSize() }
func (p *usagePage) maxSizeWithin(limit float32) (float32, float32) { return p.f.MaxSizeWithin(limit) }
func (p *usagePage) title() string                                  { return p.f.Title() }
func (p *usagePage) actions() []ui.Element                          { return p.f.Actions() }
func (p *usagePage) body(over, live bool) ui.Element {
	return p.f.Body(over, live)
}

// usageModule is the monitor tick: the feature refreshes while its page is
// the one the open panel shows.
type usageModule struct{ host *rakko }

func (usageModule) live() bool { return false }

func (m usageModule) tick(now time.Time) {
	if m.host.usage != nil {
		m.host.usage.Tick(now)
	}
}

// The status surfaces the feature reports through. Each is the app's own
// behaviour under the name the features' Host contracts use.

// ToastInfo posts an ordinary status pill or notch capsule.
func (a *rakko) ToastInfo(msg string, until time.Time) {
	a.toastStatus(msg, until, statusInfo)
}

// ToastError posts an error status: a red dot, and Notification Center
// when the panel is on the search bar.
func (a *rakko) ToastError(msg string, until time.Time) {
	a.toastStatus(msg, until, statusErr)
}

// ToastProgress posts a status whose capsule span is capped while the
// panel's pill keeps its deadline.
func (a *rakko) ToastProgress(msg string, until time.Time) {
	a.toastProgress(msg, until)
}

// Notice adds a startup problem without hiding an earlier status.
func (a *rakko) Notice(msg string) { a.notice(msg) }

// Notify posts a system notification; false when the platform has none.
func (a *rakko) Notify(title, body string) bool {
	return a.seam().SendNotification(title, body)
}

// Settings is the running copy of the preferences.
func (a *rakko) Settings() settings.Settings { return a.settings }

// UpdateSettings saves one mutation through applySettings, the single
// write path, and retires the usage page's in-flight work when the switch
// goes off.
func (a *rakko) UpdateSettings(mutate func(*settings.Settings)) bool {
	wasOn := a.settings.AIUsage.Enabled
	next := a.settings
	mutate(&next)
	if !a.applySettings(next) {
		return false
	}
	if wasOn && !next.AIUsage.Enabled && a.usage != nil {
		a.usage.StopWork()
	}
	return true
}

// HasWindow is false without a window server, when nothing can repaint.
func (a *rakko) HasWindow() bool { return a.win != nil }

// WindowReady is true once the panel window exists, the first moment a
// decoded thumbnail can land.
func (a *rakko) WindowReady() bool { return a.win != nil && a.winH != 0 }

// Invalidate repaints every surface that draws this feature's answers.
func (a *rakko) Invalidate() {
	a.invalidatePanelView()
	if a.win != nil {
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		a.win.Invalidate()
	}
	a.repaintPrefs()
	a.invalidatePins("usage")
}

// Wake asks the monitor tick to run again soon.
func (a *rakko) Wake() { a.wakeMonitor() }

// PanelVisible is true while the panel is open at any level.
func (a *rakko) PanelVisible() bool { return a.visible }

// PanelLevel is 1 on the search bar, 2 on a page.
func (a *rakko) PanelLevel() int { return a.currentLevel() }

// CurrentPage is the id of the page the panel shows.
func (a *rakko) CurrentPage() string { return string(a.currentPage().id()) }

// TabPhase is the running tab switch's progress, 1 when settled.
func (a *rakko) TabPhase(now time.Time) float32 { return a.tabPhase(now) }

// IconButton is one 22pt circular icon button in the band.
func (a *rakko) IconButton(key string, icon *ui.SVG, label string) ui.Element {
	return a.iconButton(key, icon, label)
}

// EmptyState is the shared centred empty-page layout.
func (a *rakko) EmptyState(icon *ui.SVG, title, hint string) ui.Element {
	return a.emptyState(icon, title, hint)
}

// PanelLabel is the panel's non-content one-line text.
func (a *rakko) PanelLabel(key any, text string, size float32, weight int) ui.Element {
	return panelLabel(key, text, size, weight)
}

// PushLive queues one of the feature's cards: an agent completion or a
// permission request.
func (a *rakko) PushLive(card appusage.LiveCard, hold time.Duration, at time.Time) {
	kind := liveAgentDone
	if _, ok := card.(appusage.LiveAsk); ok {
		kind = liveAgentAsk
	}
	a.pushLive(liveEvent{kind: kind, card: card}, hold, at)
}

// DropLive removes a card, whether it is on screen or still waiting.
func (a *rakko) DropLive(card appusage.LiveCard) {
	if a.live.shown && a.live.cur.card == card {
		offScreenLive(a.live.cur)
		a.live.shown = false
		a.live.cur = liveEvent{}
		a.live.until = time.Time{}
		a.live.coveredAt = time.Time{}
	}
	kept := a.live.queued[:0]
	for _, ev := range a.live.queued {
		if ev.card != card {
			kept = append(kept, ev)
		}
	}
	a.live.queued = kept
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// PreemptLive ends the shown non-ask activity now, so an approval can take
// the notch.
func (a *rakko) PreemptLive(at time.Time) {
	if a.live.shown && a.live.cur.kind != liveAgentAsk {
		a.live.until = at
	}
}

// SetLiveUntil changes how long the shown card stays.
func (a *rakko) SetLiveUntil(card appusage.LiveCard, until time.Time) {
	if a.live.shown && a.live.cur.card == card {
		a.live.until = until
		if !a.live.coveredAt.IsZero() {
			// The new hold starts now: only the cover from here on is
			// given back.
			a.live.coveredAt = time.Now()
		}
	}
}

// ShownLive reports whether the notch is showing card right now.
func (a *rakko) ShownLive(card appusage.LiveCard) bool {
	return a.live.shown && a.live.cur.card == card
}

// PushAgentBack notes that a permission request was handed back to its
// terminal without reaching the screen.
func (a *rakko) PushAgentBack(n int, now time.Time) { a.pushAgentBack(n, now) }

// AnchorSize is the resting notch's width and height.
func (a *rakko) AnchorSize() (float32, float32) { return a.anchorSize() }

// NotchHeight is the hardware notch band, 0 without one.
func (a *rakko) NotchHeight() float32 { return float32(a.notchH) }

// Island is true when the simulated island replaces the notch.
func (a *rakko) Island() bool { return a.island }

// MaxCardWidth is the widest a card may grow.
func (a *rakko) MaxCardWidth() float32 { return fbMaxW }

// FocusMode is true while the app owns the keyboard.
func (a *rakko) FocusMode() bool { return a.focusMode }

// TakeKeyboard makes the app key, as the deny reason field does.
func (a *rakko) TakeKeyboard() { a.takeKeyboard() }

// LeaveFocusMode hands the keyboard back.
func (a *rakko) LeaveFocusMode() { a.leaveFocusMode() }

// RegisterKey claims a global shortcut for the feature.
func (a *rakko) RegisterKey(combo string, fn func()) error {
	return a.seam().RegisterKey(combo, fn)
}

// UnregisterKey releases a shortcut claimed by the feature.
func (a *rakko) UnregisterKey(combo string) { a.seam().UnregisterKey(combo) }
