package tools

// 每周简报的数据侧：应用使用采样（须用户明确同意）、Rakko 完成事件、以及
// 每日本机 AI 用量的后台汇总。页面绘制在 weekly_page.go。
//
// 采样与记录全部在本机：weekly.json 只存 bundle id、显示名和累计毫秒，不存
// 窗口标题、网址或输入内容。停用统计后立即停止采样，不补历史，缺的时段保持
// 未知，不当作零。AI 部分只读本机日志，不请求线上额度。

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/settings"
	"rakko/internal/weekly"
)

const (
	// weeklyScanInterval is how often a visible report rescans the local
	// AI logs: the logs grow slowly, and a manual revisiting refreshes at
	// once.
	weeklyScanInterval = 60 * time.Second
	// weeklyScanTimeout bounds one scan so a stuck reader cannot leave the
	// section on 正在读取 forever.
	weeklyScanTimeout = 10 * time.Minute
	// weeklyFlushInterval is how often dirty app samples reach the disk.
	weeklyFlushInterval = 60 * time.Second
	// weeklyWeekOptions is the oldest week the picker steps to when the
	// history is younger: a year of local AI logs may reach further back
	// than app samples or Rakko events do.
	weeklyWeekOptions = 52
)

// weeklyScanner is the slice of aiusage.Scanner the report uses: a local
// scan and one arbitrary span, with the scanner's own dedupe.
type Scanner interface {
	Scan(ctx context.Context, progress func(done, total int64)) error
	SummarySpan(from, to time.Time) aiusage.Summary
	// FailedTools names the readers the pass could not read: with a zero
	// total it separates "no usage" from "usage Rakko could not see".
	FailedTools() []aiusage.Tool
	UnreadableTools() []aiusage.Tool
}

// weeklyDeps injects every system call and background seam the feature
// needs, so tests describe a machine and a log set without AppKit or the
// user's real data.
type WeeklyDeps struct {
	Now           func() time.Time
	FrontApp      func() (bundleID, name string)
	IdleSeconds   func() (float64, error)
	SessionActive func() bool
	DisplayAsleep func() bool
	NewScanner    func() Scanner
	GoWork        func(func())
	OnMain        func(func())
}

// Weekly is the 每周简报 page and its sampler.
type Weekly struct {
	host  Host
	deps  WeeklyDeps
	store *weekly.Store

	// storeErr is the load error Open reported: a corrupt file keeps its
	// original bytes and refuses new writes, which the page must say.
	storeErr error

	sampler    *weekly.Sampler
	lastSample time.Time
	lastFlush  time.Time

	metric weekly.Metric
	// week is the shown Monday, pinned when the page opens and moved only
	// by a step: recomputing an offset from "this week" would change the
	// page under the reader at Monday's midnight.
	week time.Time

	// AI summary for one week. scanWeek is the week of the last attempt
	// (successful or not); a different visible week starts a new scan.
	scanBusy     atomic.Bool
	scanCancel   context.CancelFunc
	scanWeek     time.Time
	scanAt       time.Time
	aiWeek       time.Time
	aiHave       bool
	aiSummary    aiusage.Summary
	aiFailed     []aiusage.Tool
	aiUnreadable []aiusage.Tool
	aiErr        error
	gen          int

	scroll *ui.ScrollState
}

// NewWeekly wires the feature around an opened store. A store load error is
// kept for the page; the store is still usable in memory.
func NewWeekly(host Host, deps WeeklyDeps, store *weekly.Store, storeErr error) *Weekly {
	f := &Weekly{host: host, deps: deps, store: store, storeErr: storeErr, scroll: ui.NewScrollState()}
	if f.deps.Now == nil {
		f.deps.Now = time.Now
	}
	if f.unwrap() != nil {
		probe := weekly.Probe{
			Front:         f.deps.FrontApp,
			IdleSeconds:   f.deps.IdleSeconds,
			SessionActive: f.deps.SessionActive,
			DisplayAsleep: f.deps.DisplayAsleep,
		}
		f.sampler = weekly.NewSampler(f.unwrap(), probe)
	}
	return f
}

// unwrap is the store or nil: a nil store means the feature only renders
// empty states (a test without a data directory).
func (f *Weekly) unwrap() *weekly.Store { return f.store }

// consent is the user's explicit choice to collect app time.
func (f *Weekly) consent() bool { return f.host.Settings().Weekly.AppStats }

// weekFor is the week the page shows, pinned on first use so a midnight
// crossing cannot move it. Steps call setWeek.
func (f *Weekly) weekFor(now time.Time) time.Time {
	if f.week.IsZero() {
		f.week = weekly.WeekStart(now)
	}
	return f.week
}

// oldestWeek is the earliest week the picker may show: a year before this
// week, or the week holding the first recorded day when that is older. The
// previous week stays reachable even before anything was recorded, so the
// home entry's 上周简报 always lands on the week its label names.
func (f *Weekly) oldestWeek(now time.Time) time.Time {
	limit := weekly.WeekStart(now).AddDate(0, 0, -7*weeklyWeekOptions)
	if earliest, ok := f.earliest(); ok {
		if first := weekly.WeekStart(earliest); first.Before(limit) {
			limit = first
		}
	}
	return limit
}

// earliest is the first recorded day, the nav's oldest anchor.
func (f *Weekly) earliest() (time.Time, bool) {
	if f.store == nil {
		return time.Time{}, false
	}
	return f.store.Earliest()
}

// setWeek shows start's week, clamped to [oldestWeek, this week]. A change
// clears the scroll and drops an in-flight scan for the week left behind.
func (f *Weekly) setWeek(now, start time.Time) {
	start = weekly.WeekStart(start)
	if this := weekly.WeekStart(now); start.After(this) {
		start = this
	}
	if oldest := f.oldestWeek(now); start.Before(oldest) {
		start = oldest
	}
	if !start.Equal(f.week) {
		if f.scroll != nil {
			f.scroll.ScrollTo(0, 0)
		}
		f.cancelScan()
	}
	f.week = start
}

// openLastWeek opens the report on the previous calendar week, as the home
// entry says.
func (f *Weekly) openLastWeek() {
	now := f.deps.Now()
	f.setWeek(now, weekly.WeekStart(now).AddDate(0, 0, -7))
}

// openLastWeekPage is the home surfaces' tap: show the previous week's
// report. Both the idle entry and the player's report button land here.
func (f *Weekly) OpenLastWeekPage() {
	f.openLastWeek()
	f.host.ShowPage("weekly")
}

// tick runs from the monitor loop on the main thread. Sampling runs while
// consent is on, even with the panel closed; the AI scan runs only while
// the report is the visible page.
func (f *Weekly) Tick(now time.Time) {
	if f.sampler != nil {
		if f.lastSample.IsZero() || now.Sub(f.lastSample) >= weekly.SampleInterval {
			f.lastSample = now
			f.sampler.Tick(now, f.consent())
		}
	}
	if f.store != nil && f.store.Dirty() {
		if f.lastFlush.IsZero() || now.Sub(f.lastFlush) >= weeklyFlushInterval {
			f.lastFlush = now
			_ = f.store.MaybeFlush(now, 0)
		}
	}
	if f.Visible(now) {
		f.maybeScan(now)
	}
}

// visible reports whether the report is the page on screen and its switch
// has settled.
func (f *Weekly) Visible(now time.Time) bool {
	if !f.host.PanelVisible() || f.host.PanelLevel() != 2 || f.host.CurrentPage() != "weekly" {
		return false
	}
	if f.host.HasWindow() && f.host.TabPhase(now) < 1 {
		return false
	}
	return true
}

// flush writes the app history now, best effort: a failure stays visible
// on the page and the in-memory data is kept.
func (f *Weekly) Flush() {
	if f.store == nil {
		return
	}
	_ = f.store.Flush()
}

// setStats records the user's consent and starts or stops collection at
// once. Turning it off flushes what was measured, then resets the sampler
// so no later tick counts an interval from before the switch.
func (f *Weekly) setStats(on bool) {
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.Weekly.AppStats = on }) {
		return // settings.json could not be saved: do not collect without a record of consent
	}
	if on {
		if f.sampler != nil {
			f.sampler.Reset()
		}
		f.lastSample = time.Time{}
		return
	}
	if f.sampler != nil {
		f.sampler.Reset()
	}
	f.Flush()
	f.invalidate()
}

// AddEvent counts one completed Rakko action. Callers reach here only after
// the action actually succeeded; a failed conversion, a capture without text
// or an empty drag never calls it.
func (f *Weekly) AddEvent(kind weekly.EventKind, now time.Time) {
	if f == nil || f.store == nil {
		return
	}
	f.store.AddEvent(kind, now)
}

// maybeScan rebuilds the AI summary when the visible week changed or the
// last answer is older than weeklyScanInterval.
func (f *Weekly) maybeScan(now time.Time) {
	if f.scanBusy.Load() {
		return
	}
	start := f.weekFor(now)
	if f.deps.NewScanner == nil {
		f.aiErr = errors.New("no local home directory")
		f.aiHave = false
		f.aiWeek = time.Time{}
		f.scanWeek, f.scanAt = start, now
		return
	}
	if f.scanWeek.Equal(start) && now.Sub(f.scanAt) < weeklyScanInterval {
		return
	}
	f.startScan(start, now)
}

// startScan runs one scan and one span summary on a worker. The summary is
// published on the main thread and only kept when it still belongs to the
// week on screen.
func (f *Weekly) startScan(start, now time.Time) {
	scanner := f.deps.NewScanner()
	if scanner == nil {
		f.aiErr = errors.New("no local scanner")
		f.scanWeek, f.scanAt = start, now
		return
	}
	f.scanBusy.Store(true)
	f.gen++
	gen := f.gen
	goWork := f.deps.GoWork
	if goWork == nil {
		goWork = func(fn func()) { go fn() }
	}
	onMain := f.deps.OnMain
	if onMain == nil {
		onMain = mygo.RunOnMain
	}
	ctx, cancel := context.WithTimeout(context.Background(), weeklyScanTimeout)
	f.scanCancel = cancel
	end := start.AddDate(0, 0, 7)
	goWork(func() {
		defer cancel()
		err := scanner.Scan(ctx, nil)
		var sum aiusage.Summary
		var failed, unreadable []aiusage.Tool
		if err == nil {
			sum = scanner.SummarySpan(start, end)
			failed = scanner.FailedTools()
			unreadable = scanner.UnreadableTools()
		}
		onMain(func() { f.gotScan(start, sum, failed, unreadable, err, gen) })
	})
}

// gotScan publishes one scan's outcome. A result for a week the user has
// since left is dropped; the visible week is scanned again by the next
// tick.
func (f *Weekly) gotScan(start time.Time, sum aiusage.Summary, failed, unreadable []aiusage.Tool, err error, gen int) {
	if gen != f.gen {
		return
	}
	f.scanBusy.Store(false)
	f.scanCancel = nil
	now := f.deps.Now()
	f.scanWeek, f.scanAt = start, now
	if !start.Equal(f.weekFor(now)) {
		// The picker moved while this scan ran. Keep no answer for the
		// wrong week; the next tick starts the right one.
		f.aiErr, f.aiHave, f.aiWeek = nil, false, time.Time{}
		f.aiFailed = nil
		f.aiUnreadable = nil
		f.scanWeek = time.Time{}
		f.invalidate()
		return
	}
	if err != nil {
		f.aiErr = err
		f.aiHave = false
		f.aiWeek = time.Time{}
		f.aiFailed = nil
		f.aiUnreadable = nil
		f.invalidate()
		return
	}
	f.aiErr = nil
	f.aiHave = true
	f.aiWeek = start
	f.aiSummary = sum
	f.aiFailed = failed
	f.aiUnreadable = unreadable
	f.invalidate()
}

// cancelScan drops a scan in flight and its answer. The caller decides
// whether the next tick should start a new one.
func (f *Weekly) cancelScan() {
	f.gen++
	f.scanBusy.Store(false)
	if f.scanCancel != nil {
		f.scanCancel()
		f.scanCancel = nil
	}
}

// leavingPage cancels an AI scan in flight when the report is no longer on
// screen. App sampling keeps running: it is not the page's work.
func (f *Weekly) LeavingPage() {
	f.cancelScan()
	f.scanAt = time.Time{} // a later visit starts a fresh read
}

// invalidate repaints the panel so the arriving summary shows.
func (f *Weekly) invalidate() {
	if f.host.HasWindow() {
		f.host.InvalidatePanel()
	}
}

// nextTick is the next sample or dirty flush; the report scan runs from
// the page's own active ticks.
func (f *Weekly) NextTick(now time.Time) time.Time {
	var next time.Time
	due := func(at time.Time) {
		if at.IsZero() || !at.After(now) {
			at = now
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	if f.sampler != nil && f.consent() {
		if f.lastSample.IsZero() {
			due(now)
		} else {
			due(f.lastSample.Add(weekly.SampleInterval))
		}
	}
	if f.store != nil && f.store.Dirty() {
		if f.lastFlush.IsZero() {
			due(now)
		} else {
			due(f.lastFlush.Add(weeklyFlushInterval))
		}
	}
	return next
}
