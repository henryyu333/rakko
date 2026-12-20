package shell

// The tool widgets' shell-side glue: the lazily created feature, the monitor
// adapters and the host calls the clock, player, sysmon, downloads, weekly
// report and retention make.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/app/tools"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/internal/weekly"
	"rakko/locales"
)

// playerFeature is the feature behind the tool widgets, created on first use.
func (a *rakko) playerFeature() *tools.Feature {
	if a.tools != nil {
		return a.tools
	}
	a.tools = tools.NewWithSeams(a, a.seam().ToolsSeams())
	return a.tools
}

// The widgets behind the shell's quick reads. Each returns nil until the
// feature exists, so a draw or mouse path never builds it by accident.

func (a *rakko) clockWidget() *tools.Clock {
	if a.tools == nil {
		return nil
	}
	return a.tools.Clock()
}

func (a *rakko) awakeWidget() *tools.Awake {
	if a.tools == nil {
		return nil
	}
	return a.tools.Awake()
}

func (a *rakko) playerWidget() *tools.NowPlaying {
	if a.tools == nil {
		return nil
	}
	return a.tools.Player()
}

func (a *rakko) downloadsWidget() *tools.Downloads {
	if a.tools == nil {
		return nil
	}
	return a.tools.Downloads()
}

func (a *rakko) sysmonWidget() *tools.SysMon {
	if a.tools == nil {
		return nil
	}
	return a.tools.SysMon()
}

// music is the player's rails, created on first use for a shell surface
// that draws them before the tools page ever opened.
func (a *rakko) music() *tools.Music { return a.playerFeature().Music() }

// The monitor adapters: the module contract stays in the shell.

type clockModule struct{ host *rakko }

func (clockModule) live() bool           { return false }
func (m clockModule) tick(now time.Time) { m.host.playerFeature().Clock().Tick(now) }
func (m clockModule) nextTick(now time.Time) time.Time {
	return m.host.playerFeature().Clock().NextTick(now)
}

type timerChip struct{ m *tools.Clock }

func (timerChip) tick(time.Time)                   {}
func (t timerChip) live() bool                     { return t.m.TimerLive() }
func (t timerChip) chip(c *ui.Context) ui.Element  { return t.m.TimerChip(c) }
func (t timerChip) nextTick(n time.Time) time.Time { return t.m.NextTick(n) }

type stopwatchChip struct{ m *tools.Clock }

func (stopwatchChip) tick(time.Time)                  {}
func (s stopwatchChip) live() bool                    { return s.m.WatchLive() }
func (s stopwatchChip) chip(c *ui.Context) ui.Element { return s.m.StopwatchChip(c) }

type awakeModule struct{ m *tools.Awake }

func (a awakeModule) tick(now time.Time)             { a.m.Tick(now) }
func (a awakeModule) live() bool                     { return a.m.Active() }
func (a awakeModule) chip(c *ui.Context) ui.Element  { return a.m.Chip(c) }
func (a awakeModule) nextTick(n time.Time) time.Time { return a.m.NextTick(n) }

type nowPlayingModule struct{ m *tools.NowPlaying }

func (m nowPlayingModule) live() bool                       { return m.m.Live() }
func (m nowPlayingModule) tick(now time.Time)               { m.m.Tick(now) }
func (m nowPlayingModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }
func (m nowPlayingModule) chip(c *ui.Context) ui.Element    { return m.m.Chip(c) }

type sysmonModule struct{ m *tools.SysMon }

func (sysmonModule) live() bool                         { return false }
func (m sysmonModule) tick(now time.Time)               { m.m.Tick(now) }
func (m sysmonModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }

type downloadsModule struct{ m *tools.Downloads }

func (m downloadsModule) live() bool                       { return m.m.Live() }
func (m downloadsModule) tick(now time.Time)               { m.m.Tick(now) }
func (m downloadsModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }
func (m downloadsModule) chip(c *ui.Context) ui.Element    { return m.m.Chip(c) }

type powerModule struct{ m *tools.Power }

func (powerModule) live() bool                         { return false }
func (m powerModule) tick(now time.Time)               { m.m.Tick(now) }
func (m powerModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }

type audioModule struct{ m *tools.Audio }

func (audioModule) live() bool                         { return false }
func (m audioModule) tick(now time.Time)               { m.m.Tick(now) }
func (m audioModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }

type retentionModule struct{ m *tools.Retention }

func (m retentionModule) tick(now time.Time)               { m.m.Tick(now) }
func (m retentionModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }

type weeklyModule struct{ m *tools.Weekly }

func (weeklyModule) live() bool                         { return false }
func (m weeklyModule) tick(now time.Time)               { m.m.Tick(now) }
func (m weeklyModule) nextTick(now time.Time) time.Time { return m.m.NextTick(now) }

// The Host contract.

// ShowPage opens one page of the panel by its id.
func (a *rakko) ShowPage(id string) { a.showPage(pageID(id)) }

// AppName is the display name of a bundle id.
func (a *rakko) AppName(bundle string) string { return a.appName(bundle) }

// ClipAppIcon is a bundle id's icon for the weekly report's app rows.
func (a *rakko) ClipAppIcon(bundle string) *ui.Bitmap { return a.trayFeature().AppIcon(bundle) }

// Dragging is true while the shell is moving files.
func (a *rakko) Dragging() bool { return a.dragging }

// GoHome opens the panel on the search bar.
func (a *rakko) GoHome() { a.goHome() }

// LiveWingWidth is how far one wing grows beside the notch.
func (a *rakko) LiveWingWidth() float32 { return float32(a.liveWingW()) }

// HasExpandedPin reports an expanded desktop card with this ID.
func (a *rakko) HasExpandedPin(cardID string) bool { return a.hasExpandedPin(cardID) }

// HasSysMonCard reports a sysmon card in the tools layout.
func (a *rakko) HasSysMonCard() bool {
	for _, c := range a.toolsLayout().Cards {
		if c.ID == "sysmon" {
			return true
		}
	}
	return false
}

// SysMonWingsShown reports that the resting sysmon wings are the shape on
// the closed notch right now.
func (a *rakko) SysMonWingsShown() bool { return a.sysmonWingsShown() }

// RemoveExpired applies the retention setting once.
func (a *rakko) RemoveExpired(now time.Time) { a.removeExpired(now) }

// The live events the tool widgets post.

func (a *rakko) LiveCharging(pct int, now time.Time) {
	a.pushLive(liveEvent{kind: liveCharging, label: a.appLoc().LiveCharging(), pct: pct}, liveHoldCharge, now)
}

func (a *rakko) LiveCharged(pct int, now time.Time) {
	a.pushLive(liveEvent{kind: liveCharged, label: a.appLoc().LiveCharged(), pct: pct}, liveHoldFull, now)
}

func (a *rakko) LiveLow(pct int, now time.Time) {
	a.pushLive(liveEvent{kind: liveLow, label: a.appLoc().LiveLow(), pct: pct}, liveHoldLow, now)
}

func (a *rakko) LiveHeadset(name, token string, now time.Time) {
	a.pushLive(liveEvent{kind: liveHeadset, label: name, token: token}, liveHoldHeadset, now)
}

func (a *rakko) LiveHeadsetLevels(token string, levels []platform.BatteryLevel) {
	out := make([]batteryLevel, 0, len(levels))
	for _, l := range levels {
		out = append(out, batteryLevel{part: headphonePartOf(l.Part), pct: l.Pct})
	}
	a.liveEnrich(token, out)
}

func (a *rakko) LiveHeadsetOff(name string, now time.Time) {
	a.pushLive(liveEvent{kind: liveHeadsetOff, label: name}, liveHoldUnplug, now)
}

func (a *rakko) LiveDownloaded(paths []string, now time.Time) { a.pushDownloaded(paths, now) }

// headphonePartOf maps the platform's part onto the live queue's.
func headphonePartOf(part platform.HeadphonePart) batteryPart {
	switch part {
	case platform.HeadphoneLeft:
		return batteryLeft
	case platform.HeadphoneRight:
		return batteryRight
	case platform.HeadphoneCase:
		return batteryCase
	}
	return batteryWhole
}

// The weekly report's page and module adapters.

type weeklyPage struct{ f *tools.Weekly }

func newWeeklyPage(f *tools.Weekly) *weeklyPage { return &weeklyPage{f: f} }

func (p *weeklyPage) id() pageID                                 { return pageWeekly }
func (p *weeklyPage) label() string                              { return p.f.Label() }
func (p *weeklyPage) enabled() bool                              { return p.f.Enabled() }
func (p *weeklyPage) icon(c *ui.Context, active bool) ui.Element { return p.f.Icon(c, active) }
func (p *weeklyPage) title() string                              { return p.f.Title() }
func (p *weeklyPage) actions(c *ui.Context) []ui.Element         { return p.f.Actions(c) }
func (p *weeklyPage) width() float32                             { return p.f.Width() }
func (p *weeklyPage) height() float32                            { return p.f.Height() }
func (p *weeklyPage) fullBleed() bool                            { return p.f.FullBleed() }
func (p *weeklyPage) navless() bool                              { return p.f.Navless() }
func (p *weeklyPage) body(c *ui.Context, _ bool, live bool) ui.Element {
	return p.f.Body(c, pageBoxW(p), pageBodyHeight(p), live)
}

// weeklyEvent counts one completed Rakko action for the report.
func (a *rakko) weeklyEvent(kind weekly.EventKind) {
	if a.weekly != nil {
		a.weekly.AddEvent(kind, time.Now())
	}
}

// sysmon's live data for the settings page and the popover.
func (a *rakko) sysmonSnapshot() (sysmon.Snapshot, sysmon.History) {
	return a.playerFeature().SysMon().Snapshot()
}

func (a *rakko) sysmonCardTitle(l locales.Messages) string {
	return a.playerFeature().SysMon().CardTitle(l)
}

// timerWingsShown reports whether the countdown's wings are the shape to
// draw: while it runs or is paused and the pointer rests on the notch.
func (a *rakko) timerWingsShown() bool {
	return a.peeking && !a.visible && a.clockWidget() != nil && a.clockWidget().TimerWingsUp()
}

// clockAlarmFree is the unanswered countdown alert without an approval
// card's claim: that card is the one thing the alert yields to.
func (a *rakko) clockAlarmFree() bool {
	return a.clockWidget() != nil && a.clockWidget().AlarmUp() && !a.visible
}

// clockAlarmUp reports whether the alert is the shape to draw now.
func (a *rakko) clockAlarmUp(now time.Time) bool {
	if !a.clockAlarmFree() {
		return false
	}
	if a.live.shown && a.live.cur.kind == liveAgentAsk && now.Before(a.live.until) {
		return false
	}
	return true
}

// sysmonWingsUp reports whether resting sysmon wings should occupy the
// closed notch when no higher-priority event is shown.
func (a *rakko) sysmonWingsUp() bool {
	return a != nil && a.sysmonWidget() != nil && a.settings.SysMon.WingsEnabled && !a.visible
}

// sysmonWingsShown reports whether resting sysmon wings are the active
// closed-shell view (not preempted by hover peek, app switcher, live
// notices, or alarms). Downloads and the countdown show their wings
// only while hovering, when peeking already preempts these.
func (a *rakko) sysmonWingsShown() bool {
	if !a.sysmonWingsUp() || a.peeking || a.appsOn() || a.liveUp() || a.clockAlarmFree() {
		return false
	}
	return true
}

// awakeMenu is the 保持唤醒 submenu of the tray menu: the timed choices with
// the current one checked, the display toggle, and 关闭 greyed out while
// nothing is held.
func (a *rakko) awakeMenu() []*mygo.MenuItem {
	l := a.appLoc()
	m := a.playerFeature().Awake()

	var items []*mygo.MenuItem
	for _, c := range tools.Durations(l) {
		d, label := c.D, c.Label
		items = append(items, &mygo.MenuItem{
			Label: label, Type: mygo.MenuItemRadio,
			Checked: m.Active() && m.Duration() == d,
			Click:   func(*mygo.MenuItem, *mygo.Window) { m.Start(time.Now(), d) },
		})
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			Label: l.AwakeKeepScreen(), Type: mygo.MenuItemCheckbox, Checked: m.WantsDisplay(),
			Click: func(*mygo.MenuItem, *mygo.Window) { m.SetDisplay(time.Now(), !m.WantsDisplay()) },
		},
		mygo.Separator(),
		&mygo.MenuItem{
			Label: l.AwakeOff(), Disabled: !m.Active(),
			Click: func(*mygo.MenuItem, *mygo.Window) { m.Stop(time.Now()) },
		},
	)
	return items
}

// The notch's geometry calls into the feature's own views.

func (a *rakko) timerAlarmSize() (float32, float32) {
	return a.playerFeature().TimerAlarmSize()
}

func (a *rakko) timerAlarmView(c *ui.Context, shellW, shellH, k float32) {
	a.playerFeature().TimerAlarmView(c, shellW, shellH, k)
}

func (a *rakko) timerWingsSize() (float32, float32) {
	return a.playerFeature().TimerWingsSize()
}

func (a *rakko) timerWings(c *ui.Context, shellW, shellH, k float32) {
	a.playerFeature().TimerWings(c, shellW, shellH, k)
}

func (a *rakko) sysmonWingsSize() (float32, float32) {
	return a.playerFeature().SysMon().WingsSize()
}

func (a *rakko) sysmonWings(c *ui.Context, shellW, shellH, k float32) {
	a.playerFeature().SysMon().Wings(c, shellW, shellH, k)
}

// toggleAwake is the 保持唤醒 card's tap and its global shortcut: a hold that
// runs stops, otherwise a one-hour hold starts.
func (a *rakko) toggleAwake() {
	m := a.awakeWidget()
	if m == nil {
		m = a.playerFeature().Awake()
	}
	if m.Active() {
		m.Stop(time.Now())
	} else {
		m.Start(time.Now(), time.Hour)
	}
}

// setSysMon saves one sysmon settings mutation and repaints.
func (a *rakko) setSysMon(mutate func(*settings.SysMonSettings)) {
	if a == nil {
		return
	}
	prevWings := a.settings.SysMon.WingsEnabled
	next := a.settings
	mutate(&next.SysMon)
	next.SysMon = next.SysMon.Normalized()
	if !a.applySettings(next) {
		return
	}
	if prevWings != next.SysMon.WingsEnabled {
		a.syncWindowFrame()
		a.syncMousePassThrough()
		a.syncMainIdleCapsule()
	}
	if a.sysmonWidget() != nil && a.sysmonWidget().Needed() {
		a.sysmonWidget().Wake(time.Now())
	}
}

func (a *rakko) cycleSysMonPrimary() {
	a.setSysMon(func(s *settings.SysMonSettings) {
		switch s.Normalized().PrimaryMetric {
		case settings.SysMonMetricCPU:
			s.PrimaryMetric = settings.SysMonMetricMem
		case settings.SysMonMetricMem:
			s.PrimaryMetric = settings.SysMonMetricNet
		default:
			s.PrimaryMetric = settings.SysMonMetricCPU
		}
	})
}

func (a *rakko) runSysMonTap(span int) bool {
	if span == 1 {
		a.cycleSysMonPrimary()
	}
	return true
}

func (a *rakko) sysmonSpanForTap() int {
	for _, c := range a.toolsLayoutNow().Cards {
		if c.ID == "sysmon" {
			return c.Cols()
		}
	}
	for _, it := range a.pins {
		if it.cardID == "sysmon" && !it.preview {
			return it.span
		}
	}
	return 2
}
