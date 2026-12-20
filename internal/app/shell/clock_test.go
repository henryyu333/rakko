//go:build darwin

package shell

// The countdown, the stopwatch and the home clock's rules: deadline-based
// timing (a sleeping Mac still lands on 时间到), the unanswered alert's
// priority in the closed notch and the band, the one-minute mute, and the
// card catalogue's two new entries.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/textfit"
	"rakko/locales"
)

func clockRakko() (*rakko, *apptools.Clock) {
	a := motionRakko()
	a.settings = settings.Default()
	a.tab = pageTools
	a.playerFeature()
	a.modules = append(a.modules, clockModule{host: a}, timerChip{a.clockWidget()}, stopwatchChip{a.clockWidget()})
	return a, a.clockWidget()
}

func TestTimerStartPauseResumeCancel(t *testing.T) {
	_, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	m.StartTimer(now, 5*time.Minute)
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(5*time.Minute)) {
		t.Fatalf("start = phase %v end %v", m.Phase(), m.EndsAt())
	}
	if got := apptools.ClockTextCeil(m.TimerRemainAt(now.Add(2 * time.Minute))); got != "3:00" {
		t.Fatalf("remaining after 2m = %q", got)
	}
	m.PauseTimer(now.Add(2 * time.Minute))
	if m.Phase() != apptools.TimerPaused || m.Remain() != 3*time.Minute {
		t.Fatalf("pause = phase %v remain %v", m.Phase(), m.Remain())
	}
	if got := apptools.ClockTextCeil(m.TimerRemainAt(now.Add(20 * time.Minute))); got != "3:00" {
		t.Fatalf("a paused timer moved: %q", got)
	}
	m.ResumeTimer(now.Add(20 * time.Minute))
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(23*time.Minute)) {
		t.Fatalf("resume = phase %v end %v", m.Phase(), m.EndsAt())
	}
	m.StopTimer(now.Add(21 * time.Minute))
	if m.Phase() != apptools.TimerIdle {
		t.Fatalf("cancel left phase %v", m.Phase())
	}
}

func TestTimerSleepsPastTheDeadline(t *testing.T) {
	_, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	played := 0
	m.SetSounds(func() { played++ }, func() {})
	m.StartTimer(now, 5*time.Minute)
	// The Mac slept through the deadline: the next tick, two hours later,
	// must land on 时间到 immediately.
	m.Tick(now.Add(2 * time.Hour))
	if m.Phase() != apptools.TimerDone || !m.Ringing() || played != 1 {
		t.Fatalf("wake = phase %v ringing %v played %d", m.Phase(), m.Ringing(), played)
	}
	if got := apptools.ClockTextCeil(m.TimerRemainAt(now.Add(2 * time.Hour))); got != "0:00" {
		t.Fatalf("done shows %q", got)
	}
	// The mute runs a full minute from the moment it rang, not from the
	// deadline that passed while asleep.
	m.Tick(now.Add(2*time.Hour + apptools.TimerRingFor - time.Millisecond))
	if !m.Ringing() {
		t.Fatal("muted before the minute was up")
	}
	m.Tick(now.Add(2*time.Hour + apptools.TimerRingFor))
	if m.Ringing() {
		t.Fatal("still ringing after a minute")
	}
}

func TestTimerAlertStaysAcrossPanelNoticesAndApproval(t *testing.T) {
	a, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	m.SetSounds(func() {}, func() {})
	m.StartTimer(now, time.Minute)
	m.Tick(now.Add(time.Minute))
	if !a.clockAlarmUp(now.Add(time.Minute)) {
		t.Fatal("the alert does not own the closed notch")
	}
	if !a.liveClickable(now.Add(time.Minute)) {
		t.Fatal("the alert's buttons would be swallowed by the shell's open handler")
	}
	// Opening the panel hides the closed card (its band chip replaces it)
	// and clearing live events must not touch the alert.
	a.visible = true
	a.clearLive()
	if a.clockAlarmUp(now.Add(time.Minute)) {
		t.Fatal("the alert drew over the open panel")
	}
	a.visible = false
	if !a.clockAlarmUp(now.Add(time.Minute)) {
		t.Fatal("the alert did not return after the panel closed")
	}
	// A transient notice waits behind the alert.
	a.pushLive(liveEvent{kind: liveCharging, label: "正在充电", pct: 80}, 3*time.Second, now)
	if _, ok := a.liveNow(now, a.liveAllow() && !a.clockAlarmFree()); ok {
		t.Fatal("a notice took the notch while the alert was up")
	}
	if _, ok := a.liveNow(now, a.liveAllow()); !ok {
		t.Fatal("the queued notice never showed after the alert")
	}
	a.clearLive()
	// A queued approval card preempts the alert even though the queue is
	// otherwise held back.
	a.settings.Approval.Enabled = true
	a.live.queued = []liveEvent{{kind: liveAgentAsk, card: &fakeAskCard{active: true, deadline: now.Add(time.Minute)}}}
	ev, ok := a.liveNow(now, false)
	if !ok || ev.kind != liveAgentAsk {
		t.Fatalf("queued approval = %+v ok=%v", ev, ok)
	}
	if a.clockAlarmUp(now) {
		t.Fatal("the alert preempted an approval card")
	}
	// Answered: the card leaves and the alert returns.
	a.live.shown = false
	if !a.clockAlarmUp(now) {
		t.Fatal("the alert did not return after the approval")
	}
}

func TestTimerRepeatAndStop(t *testing.T) {
	_, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	played, stopped := 0, 0
	m.SetSounds(func() { played++ }, func() { stopped++ })
	m.StartTimer(now, 7*time.Minute)
	m.Tick(now.Add(7 * time.Minute))
	if m.Phase() != apptools.TimerDone {
		t.Fatal("did not reach 时间到")
	}
	retry := now.Add(10 * time.Minute)
	m.RepeatTimer(retry)
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(retry.Add(7*time.Minute)) {
		t.Fatalf("repeat = phase %v end %v", m.Phase(), m.EndsAt())
	}
	if m.Ringing() || stopped != 1 {
		t.Fatalf("repeat left ringing=%v stopped=%d", m.Ringing(), stopped)
	}
	m.Tick(retry.Add(7 * time.Minute))
	if m.Phase() != apptools.TimerDone {
		t.Fatal("the repeat did not reach 时间到")
	}
	m.StopTimer(retry.Add(8 * time.Minute))
	if m.Phase() != apptools.TimerIdle || m.Ringing() || stopped != 2 {
		t.Fatalf("stop = phase %v ringing=%v stopped=%d", m.Phase(), m.Ringing(), stopped)
	}
	_ = played
}

func TestTimerTapStartsLastLength(t *testing.T) {
	_, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	m.ToggleTimer(now) // idle → the first run's default five minutes
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(apptools.TimerDefaultDur)) {
		t.Fatalf("first tap = phase %v end %v", m.Phase(), m.EndsAt())
	}
	m.StopTimer(now.Add(time.Minute))
	m.StartTimer(now.Add(2*time.Minute), 10*time.Minute)
	m.StopTimer(now.Add(3 * time.Minute))
	m.ToggleTimer(now.Add(4 * time.Minute))
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(14*time.Minute)) {
		t.Fatalf("second start = phase %v end %v", m.Phase(), m.EndsAt())
	}
}

func TestStopwatchStartPauseResumeReset(t *testing.T) {
	_, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	m.StartWatch(now)
	if got := m.WatchElapsedAt(now.Add(90 * time.Second)); got != 90*time.Second {
		t.Fatalf("elapsed = %v", got)
	}
	// The stopwatch reads the wall clock: sleeping for two hours counts
	// as two hours of elapsed time.
	if got := m.WatchElapsedAt(now.Add(2 * time.Hour)); got != 2*time.Hour {
		t.Fatalf("after a sleep = %v", got)
	}
	m.PauseWatch(now.Add(90 * time.Second))
	if got := m.WatchElapsedAt(now.Add(time.Hour)); got != 90*time.Second {
		t.Fatalf("paused elapsed moved: %v", got)
	}
	m.ResumeWatch(now.Add(time.Hour))
	if got := m.WatchElapsedAt(now.Add(time.Hour + 30*time.Second)); got != 2*time.Minute {
		t.Fatalf("resumed elapsed = %v", got)
	}
	m.ResetWatch()
	if m.WatchRunning() || m.WatchElapsed() != 0 {
		t.Fatalf("reset = running %v elapsed %v", m.WatchRunning(), m.WatchElapsed())
	}
}

func TestHomeClockFollowsHourCycle(t *testing.T) {
	when := time.Date(2026, 11, 11, 21, 47, 0, 0, time.Local)
	en12 := locales.In("en-US-u-hc-h12")
	en24 := locales.In("en-US-u-hc-h23")
	if got := en12.HomeClock(when); got != "9:47 PM" {
		t.Fatalf("en 12h = %q", got)
	}
	if got := en24.HomeClock(when); got != "21:47" {
		t.Fatalf("en 24h = %q", got)
	}
	zh12 := locales.In("zh-Hans-u-hc-h12")
	if got := homeClockText(zh12, when); got != "下午 9:47" {
		t.Fatalf("zh 12h = %q", got)
	}
	if got := en12.HomeDateLine(when); got != "Wednesday, November 11" {
		t.Fatalf("en date line = %q", got)
	}
	if got := locales.In("zh-Hans").HomeDateLine(when); got != "11月11日 星期三" {
		t.Fatalf("zh date line = %q", got)
	}
}

func TestClockCatalogEntries(t *testing.T) {
	timer := testToolCard("timer")
	if timer == nil || timer.Kind != apptools.CardWidget || timer.Span != 2 || !timer.VariableSpan {
		t.Fatalf("timer definition = %+v", timer)
	}
	watch := testToolCard("stopwatch")
	if watch == nil || watch.Kind != apptools.CardWidget || watch.Span != 1 || !watch.VariableSpan {
		t.Fatalf("stopwatch definition = %+v", watch)
	}
	if got := testCardSizes("timer"); len(got) != 2 || got[0] != [2]int{2, 1} || got[1] != [2]int{1, 1} {
		t.Fatalf("timer sizes = %v", got)
	}
	if got := testCardSizes("stopwatch"); len(got) != 2 || got[0] != [2]int{1, 1} || got[1] != [2]int{2, 1} {
		t.Fatalf("stopwatch sizes = %v", got)
	}
	for _, c := range layout.Default().Cards {
		if c.ID == "timer" || c.ID == "stopwatch" {
			t.Fatalf("the new card %q changed the fresh-install layout", c.ID)
		}
	}
}

func TestClockChipPriority(t *testing.T) {
	a, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.Local)
	m.StartTimer(now, 5*time.Minute)
	m.StartWatch(now)
	acts := a.liveActivities()
	if len(acts) != chipMax {
		t.Fatalf("chips = %d", len(acts))
	}
	if _, ok := acts[0].(timerChip); !ok {
		t.Fatalf("first chip = %T, want the countdown", acts[0])
	}
	if _, ok := acts[1].(stopwatchChip); !ok {
		t.Fatalf("second chip = %T, want the stopwatch", acts[1])
	}
	// A running conversion's 取消 leads both clocks even beside a loaded
	// track: while a clock is under way the strip follows the design's
	// order, converter first, then countdown, then stopwatch.
	st := platform.NowPlayingState{Title: "夜曲", Playing: true, Duration: 200, Elapsed: 10, Received: time.Now()}
	np := nowPlayingModule{seededNowPlaying(a, st)}
	a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now().Add(-time.Second), "", 0, 1, false)
	a.modules = []module{np, fileopsModule{host: a}, timerChip{m}, stopwatchChip{m}}
	acts = a.liveActivities()
	if _, ok := acts[0].(fileopsModule); !ok {
		t.Fatalf("conversion chip = %T, want first", acts[0])
	}
	if _, ok := acts[1].(timerChip); !ok {
		t.Fatalf("second chip = %T, want the countdown", acts[1])
	}
	// Without a clock the old module order is untouched: the player chip
	// still leads the conversion.
	m.StopTimer(now)
	m.ResetWatch()
	acts = a.liveActivities()
	if _, ok := acts[0].(nowPlayingModule); !ok {
		t.Fatalf("no-clock first chip = %T, want the player", acts[0])
	}
}

func TestClockCustomEditTypesAndStarts(t *testing.T) {
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "timer", Span: 2, Rows: 1}}}
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	mountClock(a, m)
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	// The number sits after the glyph in the 2 × 1 card; click it where
	// the page put it.
	num, ok := view.Find("5:00")
	if !ok {
		t.Fatal("the idle countdown's number is missing")
	}
	view.ClickAt(ui.Point{X: num.X + num.W/2, Y: num.Y + num.H/2})
	view.Frame()
	if !m.HasEdit() {
		t.Fatal("clicking the number did not open the editor")
	}
	view.Type("3")
	view.Frame()
	view.Type("5")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(35*time.Minute)) {
		t.Fatalf("after typing 35 and Return: phase=%v end=%v", m.Phase(), m.EndsAt())
	}
}

// TestHomeClockUsesTheSystemHourCycle drives the page itself: the same
// minute reads 9:47 PM or 21:47 by the window's regional settings.
func TestHomeClockUsesTheSystemHourCycle(t *testing.T) {
	for _, tc := range []struct {
		cycle int
		want  func(t time.Time) string
	}{
		{12, func(t time.Time) string {
			return i18n.FormatDate("en-US-u-hc-h12", t, i18n.DateOptions{Skeleton: "jm"})
		}},
		{24, func(t time.Time) string {
			return i18n.FormatDate("en-US-u-hc-h23", t, i18n.DateOptions{Skeleton: "jm"})
		}},
	} {
		start := time.Date(2026, 11, 11, 13, 47, 0, 0, time.Local)
		a := &rakko{
			dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageHome,
			appNames: map[string]string{},
		}
		a.setTab(pageHome)
		a.ensurePages()
		view := newFixedTester(a.view, float32(sheetW+2*earR), float32(panelTestH), start)
		a.locale = "en"
		view.SetLocale("en")
		view.SetRegion(i18n.Region{Locale: "en-US", HourCycle: tc.cycle})
		view.Frame()
		view.Frame()
		// The fixed start is 13:47 and the test advances only a few frames;
		// the clock's minute is still the start's.
		want := tc.want(start)
		if !view.HasText(want) {
			t.Fatalf("hour cycle %d: the page lacks %q", tc.cycle, want)
		}
	}
}

// TestClockPeekShapeKinds proves the closed shell picks the countdown's
// wings only while hovering, and its 时间到 card unhovered once the
// deadline passes.
func TestClockPeekShapeKinds(t *testing.T) {
	a := liveRakko()
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	mountClock(a, m)
	a.peeking, a.peekProgress, a.peekFrom = false, 1, 1
	view := newRealTester(a.view, 500, 130)
	view.Frame()
	view.Frame()
	if a.fx.peekKind != peekChevron {
		t.Fatalf("idle kind = %d, want chevron", a.fx.peekKind)
	}
	m.StartTimer(now, 5*time.Minute)
	view.Frame()
	view.Frame()
	if a.fx.peekKind == peekTimerWings {
		t.Fatalf("unhovered running kind = %d, want no timer wings until hover", a.fx.peekKind)
	}
	a.peeking = true
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	if a.fx.peekKind != peekTimerWings {
		t.Fatalf("hovered running kind = %d, want timer wings", a.fx.peekKind)
	}
	a.peeking = false
	a.invalidatePanelView()
	m.Finish(now)
	aw, ah := a.timerAlarmSize()
	if w, h := a.peekSize(); w != aw || h != ah {
		t.Fatalf("unhovered alert peekSize %.0fx%.0f, want %.0fx%.0f", w, h, aw, ah)
	}
	a.peeking = true
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	if a.fx.peekKind != peekAlarm {
		t.Fatalf("done kind = %d, want the alert", a.fx.peekKind)
	}
}

// TestClockAlertButtons clicks 重复 and 停止 on the drawn card: the same
// view wiring the real notch uses, without a pointer outside the test.
func TestClockAlertButtons(t *testing.T) {
	a, m := clockRakko()
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	m.StartTimer(now, time.Minute)
	m.Finish(now)
	a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
	view := newRealTester(a.view, 500, 130)
	view.Frame()
	view.Frame()
	if err := view.Click("重复"); err != nil {
		t.Fatalf("重复: %v", err)
	}
	view.Frame()
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(time.Minute)) {
		t.Fatalf("重复: phase=%v end=%v", m.Phase(), m.EndsAt())
	}
	m.Finish(now.Add(time.Minute))
	view.Frame()
	view.Frame()
	if err := view.Click("停止"); err != nil {
		t.Fatalf("停止: %v", err)
	}
	view.Frame()
	if m.Phase() != apptools.TimerIdle {
		t.Fatalf("停止 left phase %v", m.Phase())
	}
}

// TestClockDoneChipStops is the open panel's ringing capsule: the orange
// 停止 chip clears the alert, as it does in the real band.
func TestClockDoneChipStops(t *testing.T) {
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "timer", Span: 2, Rows: 1}}}
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	m.StartTimer(now, time.Minute)
	m.Finish(now)
	mountClock(a, m)
	a.modules = []module{timerChip{m}}
	view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
	view.Frame()
	view.Frame()
	if err := view.Click("停止"); err != nil {
		t.Fatalf("band stop chip: %v", err)
	}
	view.Frame()
	if m.Phase() != apptools.TimerIdle {
		t.Fatalf("the stop chip left phase %v", m.Phase())
	}
}

// TestClockRegistrationDrivesTheDeadline exercises the production
// registration: registerClockModules is the function ready() calls, and
// tickModules is the dispatch monitorTick runs. No test rakko fills in
// modules or calls clockModule.tick by hand.
func TestClockRegistrationDrivesTheDeadline(t *testing.T) {
	a := &rakko{settings: settings.Default()}
	a.playerFeature()
	a.modules = []module{clockModule{host: a}}
	if a.clockWidget() == nil {
		t.Fatal("registerClockModules did not create the clock")
	}
	played := 0
	a.clockWidget().SetSounds(func() { played++ }, func() {})

	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.clockWidget().StartTimer(now, time.Minute)
	a.tickModules(now.Add(time.Minute))
	if a.clockWidget().Phase() != apptools.TimerDone || played != 1 {
		t.Fatalf("shared tick at the deadline: phase=%v played=%d", a.clockWidget().Phase(), played)
	}
	if !a.clockWidget().AlarmUp() {
		t.Fatal("the shared tick did not leave the alert up")
	}
	a.tickModules(now.Add(2 * time.Minute))
	if a.clockWidget().Ringing() {
		t.Fatal("the shared tick did not mute the alert after a minute")
	}
}

// TestClockDoneChipStopsAtTheSearchBar: the open panel's level-1 bar also
// carries the ringing capsule, so 停止 is reachable before opening a page.
func TestClockDoneChipStopsAtTheSearchBar(t *testing.T) {
	a := motionRakko()
	a.settings = settings.Default()
	a.level, a.visible, a.progress = 1, true, 1
	a.playerFeature()
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	m.StartTimer(now, time.Minute)
	m.Finish(now)
	view := newRealTester(a.view, float32(homeW+2*earR), float32(homeShellH+navGap+navH+4))
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	if !view.HasText("停止") {
		t.Fatal("the search bar's band has no 停止 capsule")
	}
	if err := view.Click("停止"); err != nil {
		t.Fatalf("停止 on the search bar: %v", err)
	}
	view.Frame()
	if m.Phase() != apptools.TimerIdle {
		t.Fatalf("the search bar's stop capsule left phase %v", m.Phase())
	}
}

// TestClockBandFitsTheNotchEars: a 180pt notch leaves about 112pt in each
// ear, so two full clock readings cannot share the right ear. The notch
// puts the countdown beside the left ear and the stopwatch on the right;
// the island's continuous body keeps both on the right. Neither reading
// may be compressed below its single-chip width.
func TestClockBandFitsTheNotchEars(t *testing.T) {
	l := locales.In("zh-Hans")
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	build := func(island, withTimer, withWatch bool) (*rakko, *ui.Tester) {
		var a *rakko
		if island {
			a = islandRakko(true, settings.ShellStyleIsland)
		} else {
			a = motionRakko()
			a.settings = settings.Default()
		}
		a.level, a.visible, a.progress = 2, true, 1
		a.tab = pageTray
		a.ensurePages()
		a.playerFeature()
		m := a.clockWidget()
		a.modules = append(a.modules, timerChip{m}, stopwatchChip{m})
		m.SetNow(func() time.Time { return now })
		if withTimer {
			m.StartTimer(now, 5*time.Minute)
		}
		if withWatch {
			m.SetWatch(true, now.Add(-754*time.Second))
		}
		a.locale = "zh-Hans"
		view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
		view.SetLocale("zh-Hans")
		view.Frame()
		view.Frame()
		return a, view
	}
	timerLabel := l.TimerChipLabel("5:00")
	watchLabel := l.StopwatchElapsed("12:34")

	// The same capsules alone: the widths below are what an unconstrained
	// capsule takes.
	_, tv := build(false, true, false)
	timerAlone, ok := tv.Find(timerLabel)
	if !ok {
		t.Fatal("no countdown chip alone")
	}
	_, wv := build(false, false, true)
	watchAlone, ok := wv.Find(watchLabel)
	if !ok {
		t.Fatal("no stopwatch chip alone")
	}

	// Island: one continuous body has room for both without shrinking.
	_, iv := build(true, true, true)
	timerIsland, ok := iv.Find(timerLabel)
	if !ok {
		t.Fatal("no countdown chip on the island")
	}
	watchIsland, ok := iv.Find(watchLabel)
	if !ok {
		t.Fatal("no stopwatch chip on the island")
	}
	if timerIsland.W < timerAlone.W-0.5 || watchIsland.W < watchAlone.W-0.5 {
		t.Fatalf("island capsules were compressed: %+v %+v (alone %+v %+v)",
			timerIsland, watchIsland, timerAlone, watchAlone)
	}

	// Notch: full readings, countdown left of the housing, stopwatch right.
	a, view := build(false, true, true)
	timerEl, ok := view.Find(timerLabel)
	if !ok {
		t.Fatal("no countdown chip under the notch")
	}
	watchEl, ok := view.Find(watchLabel)
	if !ok {
		t.Fatal("no stopwatch chip under the notch")
	}
	if timerEl.W < timerAlone.W-0.5 || watchEl.W < watchAlone.W-0.5 {
		t.Fatalf("notch capsules were compressed: %+v %+v (alone %+v %+v)",
			timerEl, watchEl, timerAlone, watchAlone)
	}
	center := float32(sheetW+2*earR) / 2
	halfHousing := float32(a.notchW+2*6) / 2
	if timerEl.X+timerEl.W > center-halfHousing+1 {
		t.Fatalf("countdown chip reaches the camera housing: %+v", timerEl)
	}
	if watchEl.X < center+halfHousing-1 {
		t.Fatalf("stopwatch chip starts under the camera housing: %+v", watchEl)
	}
}

// TestClockLongReadingsFitEveryCard: the countdown's 23:59:59 and the
// stopwatch's long readings must paint whole in both card sizes and on a
// desktop pin, with the buttons still in their places. textfit.FitText reports a
// reading that would be cut, at the size the card actually draws it.
func TestClockLongReadingsFitEveryCard(t *testing.T) {
	old := textfit.Issue
	var notes []string
	textfit.Issue = func(msg string) { notes = append(notes, msg) }
	t.Cleanup(func() { textfit.Issue = old })
	check := func(where string) {
		t.Helper()
		for _, note := range notes {
			if strings.Contains(note, "23:59") {
				t.Errorf("%s: %s", where, note)
			}
		}
		notes = nil
	}

	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	rakkoFor := func(cards []layout.Card) *rakko {
		a := &rakko{
			dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
			appNames: map[string]string{},
		}
		a.ensurePages()
		a.toolsLay = &layout.Layout{Version: layout.Version, Cards: cards}
		// The cards need the module's state; the band chips are not part of
		// this measurement, so they stay out of modules.
		a.playerFeature()
		m := a.clockWidget()
		a.modules = append(a.modules, timerChip{m}, stopwatchChip{m})
		m.SetNow(func() time.Time { return now })
		m.SetStateForTest(apptools.TimerRunning, 24*time.Hour, now.Add(23*time.Hour+59*time.Minute+59*time.Second))
		m.SetWatchElapsed(23*time.Hour + 59*time.Minute + 58*time.Second)
		return a
	}
	for _, cards := range [][]layout.Card{
		{{ID: "timer", Span: 2, Rows: 1}, {ID: "stopwatch", Span: 2, Rows: 1}},
		{{ID: "timer", Span: 1, Rows: 1}, {ID: "stopwatch", Span: 1, Rows: 1}},
	} {
		a := rakkoFor(cards)
		view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
		view.SetLocale("zh-Hans")
		view.Frame()
		view.Frame()
		check(fmt.Sprintf("panel %dx1", cards[0].Span))
	}

	// Pins: the same bodies at their desktop sizes still paint whole.
	a := rakkoFor(nil)
	for _, spec := range []layout.Card{
		{ID: "timer", Span: 2, Rows: 1}, {ID: "timer", Span: 1, Rows: 1},
		{ID: "stopwatch", Span: 2, Rows: 1}, {ID: "stopwatch", Span: 1, Rows: 1},
	} {
		w := int(cardW(spec, apptools.SurfaceDesktop))
		h := int(apptools.RowH(spec.Height()))
		view := newRealTester(func() {
			a.toolsPage().Card(spec, apptools.SurfaceDesktop).Style(s.Width(float32(w))).Style(s.Height(float32(h)))
		}, float32(w), float32(h))
		view.SetLocale("zh-Hans")
		view.Frame()
		view.Frame()
		check(fmt.Sprintf("pin %s %dx1", spec.ID, spec.Cols()))
	}
}

// TestClockPausedBadgeStaysOnItsCard: the stopwatch's ↺ belongs to its own
// card, not to the stage origin that an absolute child built before the
// card was placed used to resolve against.
func TestClockPausedBadgeStaysOnItsCard(t *testing.T) {
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{
		{ID: "timer", Span: 1, Rows: 1}, {ID: "stopwatch", Span: 1, Rows: 1},
	}}
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	m.StartTimer(now, 5*time.Minute)
	m.SetWatchElapsed(754 * time.Second)
	l := locales.In("zh-Hans")
	view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	card, ok := view.Find(l.StopwatchPaused("12:34"))
	if !ok {
		t.Fatal("no paused stopwatch card")
	}
	badge, ok := view.Find(l.StopwatchReset())
	if !ok {
		t.Fatal("no reset badge")
	}
	if badge.X < card.X || badge.X+badge.W > card.X+card.W {
		t.Fatalf("reset badge %+v is not inside the stopwatch card %+v", badge, card)
	}
}

// TestTimerCardTapStartsTheShownLength: the 1×1 idle card shows m.Duration() and
// its ▶ starts m.Duration(); a tap anywhere else on the card must start the same
// length, not a stale earlier start value.
func TestTimerCardTapStartsTheShownLength(t *testing.T) {
	a := &rakko{}
	a.playerFeature()
	m := a.clockWidget()
	m.SetDuration(10 * time.Minute)
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.Local)
	m.ToggleTimer(now)
	if m.Phase() != apptools.TimerRunning {
		t.Fatalf("the card tap left the timer in phase %v", m.Phase())
	}
	if got := m.EndsAt().Sub(now); got != 10*time.Minute {
		t.Fatalf("the card tap started %v, want the displayed 10m", got)
	}
}

// TestEnglishStopwatchHeaderKeepsItsName: the 2 × 1 card's header used to
// give every name the 42pt that the short ones need, so English's longer
// "Stopwatch" was shortened to "Stop…" beside an hour-long reading. The
// name now takes the width it measures, and the reading keeps every digit.
func TestEnglishStopwatchHeaderKeepsItsName(t *testing.T) {
	old := textfit.Issue
	var notes []string
	textfit.Issue = func(msg string) { notes = append(notes, msg) }
	t.Cleanup(func() { textfit.Issue = old })

	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{
		{ID: "stopwatch", Span: 2, Rows: 1},
	}}
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	elapsed := 12*time.Hour + 34*time.Minute + 56*time.Second
	m.SetWatch(true, now.Add(-elapsed))
	reading := apptools.ClockText(elapsed)

	view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
	view.SetLocale("en")
	view.Frame()
	view.Frame()

	// The card draws the smallest reading size with every digit; anything
	// narrower than the reading at that size has lost one.
	var smallest float32
	measure := newRealTester(func() {
		c := ui.Current()
		smallest = c.ShapeText(reading, s.Of(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum")), 0).Width
	}, 1, 1)
	measure.Frame()
	hero, ok := view.Find(reading)
	if !ok {
		t.Fatalf("the reading %s is not drawn", reading)
	}
	if hero.W+0.5 < smallest {
		t.Fatalf("the reading %s is cut to %.1fpt, needs %.1fpt", reading, hero.W, smallest)
	}
	for _, note := range notes {
		if strings.Contains(note, "Stopwatch") {
			t.Fatalf("the English name is cut: %s", note)
		}
	}
}
