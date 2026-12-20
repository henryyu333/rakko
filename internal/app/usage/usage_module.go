package usage

// AI 用量页的数据侧：刷新节奏、后台取数、回主线程发布。页面绘制在
// usage_page.go。取数和扫描的具体实现由别的部分提供，这里只依赖
// internal/aiusage 的类型和注入进来的函数，所以页面可以在没有真数据源
// 的测试里跑通整条刷新链路。
//
// 线程模型（同 updater.go）：慢活（查额度、扫本地记录）跑在 goWork 的
// goroutine 上，结果经 Seams.RunOnMain 回主线程再写入 f.* 状态并
// Invalidate；UI、设置和调度只在主线程读写。首次扫描的进度条是唯一后台
// 直写的状态，走 atomic。

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/settings"
)

const (
	// usageLocalInterval is how often the local token summary is rebuilt
	// while the page shows; a page visit refreshes it at once when stale.
	usageLocalInterval = 60 * time.Second
	// usageQuotaInterval is how often an automatic refresh asks a quota
	// endpoint: Codex at most this fast. A server RetryAfter holds a tool
	// back longer.
	usageQuotaInterval = 5 * time.Minute
	// usageQuotaManual is the shortest gap a manual refresh asks the Codex
	// quota endpoint again.
	usageQuotaManual = 60 * time.Second
	// usageClaudeFloor is the fastest any Claude Code /usage read runs,
	// however it was started (page open, refresh button, timer): each read
	// is a whole Claude Code process, and Magpie holds the same 30s floor.
	usageClaudeFloor = 30 * time.Second
	// usageClaudeProbeGap is the fastest the "was Claude Code used since
	// the last read" projects scan repeats. The tick driving it runs every
	// 30ms; the tree walk must not be part of that rate however idle the
	// allowance is.
	usageClaudeProbeGap = time.Minute
	// usageQuotaTimeout and usageScanTimeout bound one round of work so a
	// stalled source frees its busy flag instead of silencing refreshes.
	usageQuotaTimeout = 20 * time.Second
	usageScanTimeout  = 10 * time.Minute
)

// Deps injects the data collectors so the page never imports their
// implementations: quota fetches, the even-pace estimator, the local
// scanner and the clock (all swappable by tests).
type Deps struct {
	FetchCodex    func(context.Context) aiusage.Quota
	FetchClaude   func(context.Context) aiusage.Quota
	FetchMore     map[aiusage.Tool]func(context.Context) aiusage.Quota
	UseCodexReset func(context.Context) (aiusage.ResetOutcome, error)
	DetectSource  func(aiusage.Tool) aiusage.QuotaSource
	SaveSecret    func(aiusage.Tool, string) error
	Pace          func(aiusage.Window, time.Time) aiusage.PaceInfo
	// ClaudeUsedSince reports whether Claude Code wrote a session log
	// after t; an unused allowance is not worth an automatic /usage read.
	// ClaudeWait is the random whole-minute gap before the next one.
	ClaudeUsedSince func(time.Time) bool
	ClaudeWait      func() time.Duration
	// ClaudeProbe starts the background projects scan (defaults to
	// GoWork); tests replace it to decide when the scan runs.
	ClaudeProbe func(func())
	// LoadLast/SaveLast keep the last good reading across restarts.
	LoadLast func() []aiusage.Quota
	SaveLast func(aiusage.Quota)
	// NewScanner builds a fresh local scanner per refresh; every
	// supported reader is on and the on-disk incremental cache makes a
	// rebuild cheap.
	NewScanner func() Scanner
	// LoginClaude signs Rakko's own Claude Code in: Claude Code drives the
	// browser flow itself and the call returns when that process ends.
	LoginClaude func(ctx context.Context) error
	Now         func() time.Time
	// GoWork runs slow work off the main thread; Seams.RunOnMain returns it.
	GoWork func(func())
	// ApprovalWait overrides the card's reading time; zero keeps 45 s.
	ApprovalWait time.Duration
}

// Scanner is the local record store slice B provides: Scan walks new
// records (incremental after the first pass) and Summary aggregates one
// range of what has been scanned so far.
type Scanner interface {
	Scan(ctx context.Context, progress func(done, total int64)) error
	Summary(r aiusage.Range, now time.Time) aiusage.Summary
	UnreadableTools() []aiusage.Tool
}

// usageQuotaState keeps the latest answer and the last usable windows.
// attemptAt enforces each provider's cadence; retryTill is server backoff.
type usageQuotaState struct {
	latest, good aiusage.Quota
	attemptAt    time.Time // when the last request was dispatched
	ask          bool      // the user asked to see a fresh Claude reading
	nextAt       time.Time // Claude's next unasked read is due
	retryTill    time.Time // Codex's server RetryAfter
	busy         bool
	generation   int    // distinguishes dispatches when fake-clock times tie
	seq          uint64 // monotonic per-tool fetch counter
	minSeq       uint64 // drops pre-consume in-flight Codex results (< minSeq)

	// Claude's "was Claude Code used since attemptAt" probe: the answer
	// costs a projects walk, so it runs in the background, one at a time,
	// no faster than usageClaudeProbeGap. usedFor records which attempt
	// the answer belongs to.
	usedProbing bool
	usedProbeAt time.Time
	usedFor     time.Time
	usedSince   bool
}

// usageClaudeLogin is the sign-in session the Claude card reports: busy
// while Claude Code's browser flow runs, then its result. Main thread only.
type usageClaudeLogin struct {
	busy      bool
	failed    bool
	cancelled bool
	cancel    context.CancelFunc
}

// PageID is the page id the shell registers this feature under.
const PageID = "usage"

// Feature is the AI 用量 page: the panelPage whose ear icon and stage
// usage_page.go draws, and the module that schedules refreshes from the
// monitor tick.
type Feature struct {
	host  Host
	deps  Deps
	seams Seams

	// agent and approval are the two notch features this page owns; both
	// start lazily.
	agent    *agentNotifyFeature
	approval *approvalFeature
	// approvalWait is the card's reading time.
	approvalWait time.Duration

	quota              map[aiusage.Tool]*usageQuotaState
	sources            map[aiusage.Tool]aiusage.QuotaSource
	sourcesAt          time.Time
	sourcesRun         bool
	sourcesPending     bool
	scanDone           atomic.Int64
	scanTotal          atomic.Int64
	localBusy          bool
	scanned            bool      // a local pass finished at least once (errors count)
	localErr           error     // last local scan/summary error, nil after success
	localAt            time.Time // last successful local refresh (drives 「N 前更新」)
	lastLocal          time.Time // last local refresh attempt (schedules the next)
	summary            aiusage.Summary
	hasSummary         bool
	unreadable         []aiusage.Tool
	rangeSel           aiusage.Range
	wasVisible         bool
	hoverTool          aiusage.Tool // the quota card under the pointer this frame
	hoverCol           int          // 0 or 1 in wide grid, so popover avoids covering it
	lastHoverCol       int
	lastInteractivePop bool
	popHovered         bool

	// Codex reset-credit confirmation overlay and result toast.
	codexResetConfirm bool
	codexResetBusy    bool
	// codexPostConsume marks the one refresh a finished consume is allowed
	// to start while the busy guard is still up; every other start waits.
	codexPostConsume bool
	// codexConsumeInFlight says the reset request itself is still on its
	// way to the server. Only then may the busy guard outlive a cancelled
	// refresh: once the consume has answered, nothing is left to guard.
	codexConsumeInFlight bool

	// Rakko's own Claude sign-in; loginGen retires a cancelled run's
	// late answer.
	claudeLogin    usageClaudeLogin
	claudeLoginGen int

	// workGen/workCancel retire local scans and cancel in-flight fetches.
	// Completed quota answers remain useful after a page change.
	workGen    int
	workCtx    context.Context
	workCancel context.CancelFunc

	viewRev  *ui.Signal[int]
	hoverRev *ui.Signal[int]
}

// New wires the AI 用量 page to the shell. The shell registers it as a
// page and appends it to the modules; a test builds one with
// NewWithSeams.
func New(host Host, deps Deps) *Feature {
	return NewWithSeams(host, deps, Seams{})
}

// NewWithSeams is New with the OS seams a headless fixture replaces; a nil
// field keeps the real implementation.
func NewWithSeams(host Host, deps Deps, seams Seams) *Feature {
	d := seams.withDefaults()
	f := &Feature{
		host:         host,
		deps:         deps,
		seams:        d,
		quota:        map[aiusage.Tool]*usageQuotaState{},
		sources:      map[aiusage.Tool]aiusage.QuotaSource{},
		approvalWait: approvalWait,
		viewRev:      ui.NewSignal(0),
		hoverRev:     ui.NewSignal(0),
	}
	if deps.ApprovalWait > 0 {
		f.approvalWait = deps.ApprovalWait
	}
	if f.deps.Now == nil {
		f.deps.Now = time.Now
	}
	if f.deps.ClaudeWait == nil {
		f.deps.ClaudeWait = defaultClaudeWait
	}
	if f.deps.GoWork == nil {
		f.deps.GoWork = func(fn func()) { go fn() }
	}
	if f.deps.LoadLast != nil {
		for _, q := range f.deps.LoadLast() {
			if q.Status != aiusage.QuotaOK || !quotaUsable(q) {
				continue
			}
			st := f.quotaState(q.Tool)
			st.latest, st.good = q, q
		}
	}
	return f
}

// defaultClaudeWait is the next unasked /usage read's gap: a whole minute
// from 5 to 15, drawn afresh after each run as Magpie does.
func defaultClaudeWait() time.Duration {
	return (5 + time.Duration(rand.N(11))) * time.Minute
}

func (f *Feature) cfg() settings.AIUsageSettings { return f.host.Settings().AIUsage }

func quotaUsable(q aiusage.Quota) bool {
	return len(q.Windows) > 0 || q.Balance != nil
}

func (f *Feature) quotaState(t aiusage.Tool) *usageQuotaState {
	if f.quota == nil {
		f.quota = map[aiusage.Tool]*usageQuotaState{}
	}
	st, ok := f.quota[t]
	if !ok {
		st = &usageQuotaState{}
		f.quota[t] = st
	}
	return st
}

// quotaTools returns the selected quota cards in the order configured in settings.
func (f *Feature) quotaTools() []aiusage.Tool {
	return f.cfg().SelectedQuotaTools()
}

func (f *Feature) fetcher(t aiusage.Tool) func(context.Context) aiusage.Quota {
	switch t {
	case aiusage.ToolCodex:
		return f.deps.FetchCodex
	case aiusage.ToolClaude:
		return f.deps.FetchClaude
	default:
		if f.deps.FetchMore != nil {
			return f.deps.FetchMore[t]
		}
		return nil
	}
}

// quotaOn reports whether tool's quota card is enabled.
func (f *Feature) quotaOn(t aiusage.Tool) bool {
	return f.cfg().QuotaCardEnabled(t) && f.fetcher(t) != nil
}

// localOn reports whether the local usage section can draw: it needs a
// scanner, and every supported reader is on.
func (f *Feature) localOn() bool {
	return f.deps.NewScanner != nil
}

// usageVisible reports whether the AI 用量 page is the one the open panel
// shows: refreshes only happen while the user can see them.
func (f *Feature) PageVisible() bool {
	// Level 1 is the search bar: the page is gone from the screen even
	// though the tab still names it, so nothing may refresh or scan there
	// (the weekly page already draws this line).
	return f.host.PanelVisible() && f.host.PanelLevel() == 2 && f.host.CurrentPage() == PageID
}

// workContext returns the background context current work runs under; it is
// (re)created after stopWork cancelled the previous one. Main thread only.
func (f *Feature) workContext() context.Context {
	if f.workCtx == nil || f.workCtx.Err() != nil {
		f.workCtx, f.workCancel = context.WithCancel(context.Background())
	}
	return f.workCtx
}

// stopWork retires everything running in the background: the shared
// context is cancelled so workers stop at their next checkpoint (fetchers
// check it before reading credentials, the scanner before each file and
// before writing its cache), busy flags clear so nothing looks in flight,
// and workGen invalidates any result that still arrives.
func (f *Feature) StopWork() {
	f.workGen++
	if f.workCancel != nil {
		f.workCancel()
		f.workCtx, f.workCancel = nil, nil
	}
	for _, st := range f.quota {
		st.busy = false
	}
	f.localBusy = false
	// The reset confirmation belongs to the page it was opened on; a fold
	// or a switch must not bring it back with old numbers.
	f.codexResetConfirm = false
	// A cancelled post-consume refresh reports nothing (its aborted branch
	// returns early for Codex), so the busy guard would outlive every
	// answer and block all later refreshes. Once the consume itself has
	// finished, its guard goes with the work that was cancelled.
	if !f.codexConsumeInFlight {
		f.codexResetBusy = false
	}
	f.invalidate()
}

// tick runs from the monitor loop (main thread). It does nothing while the
// feature is disabled; once the page becomes visible it refreshes stale
// data at once and keeps it fresh at the two intervals. Leaving visibility
// (feature off, panel hidden, page switched away) cancels in-flight work.
func (f *Feature) Tick(now time.Time) {
	if !f.Enabled() || !f.PageVisible() {
		if f.wasVisible {
			f.wasVisible = false
			f.StopWork()
		}
		return
	}
	if !f.wasVisible {
		f.wasVisible = true
		// Opening the page is the user asking to see fresh numbers; the
		// Claude floor still applies, so this only marks the ask.
		f.askQuota(aiusage.ToolClaude)
	}
	// A page switch is still running: start no fetch or scan until it has
	// settled. Reading credentials and walking the local usage logs would
	// otherwise contend with the 240ms transition the user is watching.
	if f.host.HasWindow() && f.host.TabPhase(now) < 1 {
		return
	}
	f.ensureFresh(now)
	// Keep repainting while the first scan's progress bar moves.
	if f.localBusy && !f.hasSummary {
		f.invalidate()
	}
}

// ensureFresh starts the refreshes whose data is due at now: Codex every
// usageQuotaInterval (or its RetryAfter), Claude at the user's ask but no
// faster than usageClaudeFloor and otherwise on its random wait once
// Claude Code was used, the local summary every usageLocalInterval or once
// the chosen range has none.
func (f *Feature) ensureFresh(now time.Time) {
	for _, t := range f.quotaTools() {
		if !f.quotaOn(t) {
			continue
		}
		st := f.quotaState(t)
		if st.busy || now.Before(st.retryTill) {
			continue
		}
		if t == aiusage.ToolClaude {
			if f.claudeDue(st, now) {
				f.startQuota(t)
			}
			continue
		}
		if st.attemptAt.IsZero() || now.Sub(st.attemptAt) >= usageQuotaInterval {
			f.startQuota(t)
		}
	}
	if f.localOn() && !f.localBusy {
		missing := f.summary.Range != f.rangeSel || !f.hasSummary
		if f.lastLocal.IsZero() || missing || now.Sub(f.lastLocal) >= usageLocalInterval {
			f.startLocal(now)
		}
	}
}

// requestRefresh rebuilds local usage and asks each enabled quota source
// within its minimum gap and RetryAfter. Every click gets a status toast,
// even when a fast local scan leaves no visibly busy frame.
func (f *Feature) requestRefresh() {
	if !f.Enabled() {
		return
	}
	now := f.deps.Now()
	started := false
	var wait time.Duration
	for _, t := range f.quotaTools() {
		if !f.quotaOn(t) {
			continue
		}
		minGap := usageQuotaManual
		st := f.quotaState(t)
		if t == aiusage.ToolClaude {
			minGap = usageClaudeFloor
			st.ask = true
		}
		if st.busy {
			started = true
			continue
		}
		due := st.attemptAt.Add(minGap)
		if st.retryTill.After(due) {
			due = st.retryTill
		}
		if now.Before(due) {
			if d := due.Sub(now); wait == 0 || d < wait {
				wait = d
			}
			continue
		}
		f.startQuota(t)
		started = true
	}
	if f.localOn() {
		if !f.localBusy {
			f.startLocal(now)
		}
		started = true
	}
	// A held-back quota source is what makes a click look dead when the
	// local scan is instant: say when it may be asked again.
	l := f.host.Loc()
	switch {
	case wait > 0:
		f.host.ToastInfo(l.UsageRefreshHeld(usageWait(l, wait)), time.Time{})
	case started:
		f.host.ToastProgress(l.UsageRefreshing(), time.Time{})
	default:
		f.host.ToastInfo(l.UsageNothingToRefresh(), time.Time{})
	}
}

// startQuota begins one fetch for tool on a worker goroutine, under the
// feature's work context so hiding the panel or disabling the page stops
// it; a result from a retired generation still reaches gotQuota, which
// records it without touching the busy flag.
func (f *Feature) startQuota(tool aiusage.Tool) {
	st := f.quotaState(tool)
	if st.busy {
		return
	}
	if tool == aiusage.ToolCodex && f.codexResetBusy && !f.codexPostConsume {
		// A reset is being consumed: an automatic or manual refresh would
		// land with a sequence number the busy guard cannot tell from the
		// post-consume one, and unlock the button mid-consume. Only the
		// post-consume refresh starts while busy.
		return
	}
	fetch := f.fetcher(tool)
	if fetch == nil {
		return
	}
	st.busy = true
	attempted := f.deps.Now()
	st.attemptAt = attempted
	if tool == aiusage.ToolClaude {
		st.ask = false
		st.nextAt = attempted.Add(f.deps.ClaudeWait())
	}
	f.invalidate()
	gen := f.workGen
	st.generation = gen
	st.seq++
	seq := st.seq
	base := f.workContext()
	f.deps.GoWork(func() {
		ctx, cancel := context.WithTimeout(base, usageQuotaTimeout)
		q := fetch(ctx)
		// Our own retirement (hide, page switch, disable) cancels ctx; the
		// timeout belongs to the request. Only the former means the fetch
		// says nothing about the endpoint.
		aborted := errors.Is(ctx.Err(), context.Canceled)
		cancel()
		q.Tool = tool
		f.seams.RunOnMain(func() { f.gotQuota(q, gen, seq, attempted, aborted) })
	})
}

// gotQuota retains completed answers even after a page change, so reopening
// never shows an unanswered card for a request that already finished.
// Cancelled Codex work may be retried immediately. Claude attempts still
// retain their 30-second floor because cancellation cannot prove that the
// process never ran, but the failed outcome of a cancelled
// fetch never replaces a previous answer (that would fake 网络不通); a first
// look still publishes it so the card cannot sit on 正在查询…. Server
// RetryAfter always survives.
func (f *Feature) gotQuota(q aiusage.Quota, gen int, seq uint64, attempted time.Time, aborted bool) {
	st := f.quotaState(q.Tool)
	if q.Tool == aiusage.ToolCodex && seq > 0 && seq < st.minSeq {
		return
	}
	if q.Tool == aiusage.ToolCodex && f.codexResetBusy && seq >= st.minSeq {
		f.codexResetBusy = false
	}
	if q.RetryAfter > 0 {
		at := q.FetchedAt
		if at.IsZero() {
			at = f.deps.Now()
		}
		if until := at.Add(q.RetryAfter); until.After(st.retryTill) {
			st.retryTill = until
		}
	}
	if aborted && q.Status == aiusage.QuotaFailed && q.RetryAfter <= 0 {
		if st.generation == gen && st.attemptAt.Equal(attempted) {
			st.busy = false
			if q.Tool == aiusage.ToolCodex {
				st.attemptAt = time.Time{}
			}
		}
		if q.Tool == aiusage.ToolCodex || !st.latest.FetchedAt.IsZero() {
			f.invalidate()
			return
		}
	}
	if q.FetchedAt.IsZero() {
		q.FetchedAt = f.deps.Now()
	}
	if st.generation == gen && st.attemptAt.Equal(attempted) {
		st.busy = false // this answer belongs to the attempt still in flight
	}
	if q.FetchedAt.Before(st.latest.FetchedAt) {
		return
	}
	if q.Tool == aiusage.ToolCodex && q.Status == aiusage.QuotaOK && q.ResetCreditsStale {
		// The quota answer is fresh; the credit count is not. Keep the last
		// known count rather than letting this answer erase it.
		q.ResetCredits = st.good.ResetCredits
	}
	st.latest = q
	if q.Status == aiusage.QuotaOK && quotaUsable(q) {
		st.good = q
		if f.deps.SaveLast != nil {
			f.deps.SaveLast(q)
		}
	}
	f.invalidate()
}

// startLocal begins the local refresh: scan what's new, then aggregate the
// currently selected range. Both run on the worker under the feature's
// work context; only the progress counters (atomics) and the published
// summary reach the UI.
func (f *Feature) startLocal(now time.Time) {
	if f.localBusy {
		return
	}
	scanner := f.deps.NewScanner
	if scanner == nil {
		return
	}
	sc := scanner()
	if sc == nil {
		return
	}
	f.localBusy = true
	f.lastLocal = now
	f.scanDone.Store(0)
	f.scanTotal.Store(0)
	f.invalidate()
	r := f.rangeSel // captured on the main thread: the worker never reads f.*
	gen := f.workGen
	base := f.workContext()
	f.deps.GoWork(func() {
		ctx, cancel := context.WithTimeout(base, usageScanTimeout)
		scanErr := sc.Scan(ctx, func(done, total int64) {
			f.scanDone.Store(done)
			f.scanTotal.Store(total)
		})
		var sum aiusage.Summary
		var unreadable []aiusage.Tool
		if ctx.Err() == nil {
			sum = sc.Summary(r, f.deps.Now())
			unreadable = sc.UnreadableTools()
		}
		cancel()
		f.seams.RunOnMain(func() { f.gotLocal(sum, unreadable, r, scanErr, gen) })
	})
}

// gotLocal publishes the local refresh outcome on the main thread. A
// summary the user has since switched away from is dropped and a fresh
// pass for the new range is started instead; a result retired by stopWork
// while the worker ran is dropped outright.
func (f *Feature) gotLocal(sum aiusage.Summary, unreadable []aiusage.Tool, r aiusage.Range, err error, gen int) {
	if gen != f.workGen || !f.Enabled() || !f.PageVisible() {
		return // retired by stopWork or a page/settings change while in flight
	}
	f.localBusy = false
	f.scanned = true
	f.localErr = err
	if err == nil {
		sum.Range = r
		f.summary, f.hasSummary = sum, true
		f.unreadable = unreadable
		f.localAt = f.deps.Now()
	}
	f.invalidate()
	// The range may have moved on while the worker ran: refresh it.
	if f.localOn() && f.summary.Range != f.rangeSel && f.PageVisible() {
		f.startLocal(f.deps.Now())
	}
}

// quotaShown is the quota a card draws: the latest answer while it was
// good, otherwise the last good one (shown dimmed as stale data) when the
// newest attempt only failed to reach the endpoint. An answer about the
// account — signed out, sign-in expired, allowance used up, no CLI — is
// returned as it came: last good numbers must never paper it over.
// stale is false when there is nothing to fall back to, so no fake
// numbers render.
func (f *Feature) QuotaShown(t aiusage.Tool) (q aiusage.Quota, stale bool) {
	st := f.quotaState(t)
	now := f.deps.Now()
	if st.latest.Status == aiusage.QuotaOK && quotaUsable(st.latest) {
		q := st.latest
		q.Windows = aiusage.Elapsed(q.Windows, now)
		return q, false
	}
	if st.latest.Status != aiusage.QuotaOK && !st.latest.FetchedAt.IsZero() && !st.latest.Status.Transient() {
		return st.latest, false
	}
	q = st.good
	q.Windows = aiusage.Elapsed(q.Windows, now)
	return q, !st.good.FetchedAt.IsZero()
}

// claudeDue reports whether an unasked /usage read is due: the random
// whole-minute gap has passed and Claude Code was used since the last
// attempt. The "was it used" answer costs a walk of ~/.claude/projects, so
// it comes from an earlier tick's background probe; a tick that finds no
// answer yet asks for one and is not due.
func (f *Feature) claudeDue(st *usageQuotaState, now time.Time) bool {
	if st.attemptAt.IsZero() {
		return true
	}
	if now.Sub(st.attemptAt) < usageClaudeFloor {
		return false
	}
	if st.ask {
		return true
	}
	if st.nextAt.IsZero() || now.Before(st.nextAt) {
		return false
	}
	if f.deps.ClaudeUsedSince == nil {
		return true
	}
	// An answer is trusted only while it is fresh: past the probe gap the
	// tree may have changed, so a new scan is due.
	if !st.usedProbing && (st.usedProbeAt.IsZero() || now.Sub(st.usedProbeAt) >= usageClaudeProbeGap) {
		f.probeClaudeUsed(st, now)
		return false
	}
	return st.usedFor.Equal(st.attemptAt) && st.usedSince
}

// probeClaudeUsed starts the projects scan for st, off the main thread: the
// walk gets slower with every session history, and this runs on a 30ms
// monitor tick that also drives animation and drops. One scan is in flight
// at a time and at most one starts per usageClaudeProbeGap, so an idle
// machine never rereads the tree; the answer is left on st for a later
// tick's claudeDue.
func (f *Feature) probeClaudeUsed(st *usageQuotaState, now time.Time) {
	used := f.deps.ClaudeUsedSince
	if used == nil || st.usedProbing {
		return
	}
	if !st.usedProbeAt.IsZero() && now.Sub(st.usedProbeAt) < usageClaudeProbeGap {
		return
	}
	st.usedProbing = true
	st.usedProbeAt = now
	probeAt, since := now, st.attemptAt
	run := f.deps.ClaudeProbe
	if run == nil {
		run = f.deps.GoWork
	}
	run(func() {
		hit := used(since)
		f.seams.RunOnMain(func() {
			if !st.usedProbeAt.Equal(probeAt) {
				return // retired while scanning: a newer probe owns the state
			}
			st.usedProbing = false
			st.usedFor, st.usedSince = since, hit
		})
	})
}

// askQuota marks the next Claude read as one the user asked for.
func (f *Feature) askQuota(t aiusage.Tool) {
	if t != aiusage.ToolClaude {
		return
	}
	f.quotaState(t).ask = true
}

// startClaudeLogin signs Rakko's own Claude Code in on a worker: Claude
// Code opens the browser and completes the flow itself, and the card only
// waits for the process. One sign-in runs at a time; a cancelled run's late
// answer is retired by the generation.
func (f *Feature) startClaudeLogin() {
	if f.claudeLogin.busy || f.deps.LoginClaude == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.claudeLogin = usageClaudeLogin{busy: true, cancel: cancel}
	f.claudeLoginGen++
	gen := f.claudeLoginGen
	f.clearHover()
	f.invalidate()
	run := f.deps.LoginClaude
	f.deps.GoWork(func() {
		err := run(ctx)
		f.seams.RunOnMain(func() { f.gotClaudeLogin(err, gen) })
	})
}

// cancelClaudeLogin stops the sign-in the user started and leaves the
// cancellation on the card.
func (f *Feature) cancelClaudeLogin() {
	if !f.claudeLogin.busy {
		return
	}
	if f.claudeLogin.cancel != nil {
		f.claudeLogin.cancel()
	}
	f.claudeLoginGen++
	f.claudeLogin = usageClaudeLogin{cancelled: true}
	f.invalidate()
}

// gotClaudeLogin publishes the sign-in's end. A successful one makes the
// next Claude read an explicit user request; a failure or timeout stays on
// the card until the user tries again.
func (f *Feature) gotClaudeLogin(err error, gen int) {
	if gen != f.claudeLoginGen {
		return // a cancelled run, or a newer sign-in, owns the card
	}
	cancel := f.claudeLogin.cancel
	f.claudeLogin = usageClaudeLogin{}
	if cancel != nil {
		cancel()
	}
	switch {
	case err == nil:
		// The old "not signed in" answer is no longer true: show the
		// check rather than offering a second sign-in.
		st := f.quotaState(aiusage.ToolClaude)
		if st.latest.Status == aiusage.QuotaNotLoggedIn {
			st.latest = aiusage.Quota{Tool: aiusage.ToolClaude}
		}
		f.askQuota(aiusage.ToolClaude)
		f.startDueClaude(f.deps.Now())
	case errors.Is(err, context.Canceled):
		f.claudeLogin.cancelled = true
	case errors.Is(err, aiusage.ErrClaudeNotInstalled):
		st := f.quotaState(aiusage.ToolClaude)
		st.latest = aiusage.Quota{
			Tool:      aiusage.ToolClaude,
			Status:    aiusage.QuotaNoCLI,
			FetchedAt: f.deps.Now(),
		}
	default:
		f.claudeLogin.failed = true
		if f.host != nil && err != nil {
			f.host.ToastError(err.Error(), time.Time{})
		}
	}
	f.invalidate()
}

// startDueClaude reads Claude now when the floor has passed, or leaves the
// ask for the monitor tick that starts it at the floor.
func (f *Feature) startDueClaude(now time.Time) {
	if !f.quotaOn(aiusage.ToolClaude) || f.deps.FetchClaude == nil {
		return
	}
	st := f.quotaState(aiusage.ToolClaude)
	if st.busy {
		return
	}
	if !st.attemptAt.IsZero() && now.Sub(st.attemptAt) < usageClaudeFloor {
		return
	}
	f.startQuota(aiusage.ToolClaude)
}

// offline reports whether an enabled quota source's last fetch failed on
// the network: the module bar appends 「· 网络不通」 while stale data shows.
func (f *Feature) offline() bool {
	for _, t := range f.quotaTools() {
		if f.quotaOn(t) && f.quotaState(t).latest.Status == aiusage.QuotaFailed {
			return true
		}
	}
	return false
}

// paceOf returns the even-pace estimate for a window, safe when the
// estimator was not injected.
func (f *Feature) paceOf(w *aiusage.Window, now time.Time) (aiusage.PaceInfo, bool) {
	if w == nil || f.deps.Pace == nil {
		return aiusage.PaceInfo{}, false
	}
	return f.deps.Pace(*w, now), true
}

// lastUpdatedAt is the newest moment any shown data was fetched (the last
// good quota answer, not a failed attempt); zero while nothing ever
// arrived.
func (f *Feature) lastUpdatedAt() time.Time {
	var t time.Time
	for _, tool := range f.quotaTools() {
		q, _ := f.QuotaShown(tool)
		if at := q.FetchedAt; at.After(t) {
			t = at
		}
	}
	if f.localAt.After(t) {
		t = f.localAt
	}
	return t
}

func (f *Feature) anyQuotaBusy() bool {
	for _, t := range f.quotaTools() {
		if f.quotaOn(t) && f.quotaState(t).busy {
			return true
		}
	}
	return false
}

func (f *Feature) canUseCodexReset() (bool, string) {
	q, _ := f.QuotaShown(aiusage.ToolCodex)
	l := f.host.Loc()
	if q.ResetCredits == nil || q.ResetCredits.Count <= 0 {
		return false, l.UsageResetNoCredit()
	}
	for _, w := range q.Windows {
		if w.UsedPct > 0 {
			return true, ""
		}
	}
	return false, l.UsageResetNothingToReset()
}

// spendLocalResetCredit takes the credit the toast just announced off the
// numbers on screen. A reset is a finite resource: if the refresh after it
// fails, the old count must not come back and invite a second consume.
func (f *Feature) spendLocalResetCredit() {
	st := f.quotaState(aiusage.ToolCodex)
	spend := func(q *aiusage.Quota) bool {
		if q.ResetCredits == nil {
			return false
		}
		next := *q.ResetCredits
		next.Count--
		if next.Count <= 0 {
			q.ResetCredits = nil
		} else {
			q.ResetCredits = &next
		}
		return true
	}
	// latest and good usually share the answer's pointer: spend once and
	// hand the same result to both. When the card shows an older good answer
	// that the latest failure never replaced, the count the user is looking
	// at must come down too — otherwise it invites a second consume.
	orig := st.latest.ResetCredits
	spent := spend(&st.latest)
	if st.good.ResetCredits == orig {
		if spent {
			st.good.ResetCredits = st.latest.ResetCredits
		}
		return
	}
	spend(&st.good)
}

func (f *Feature) refreshCodexAfterConsume() {
	st := f.quotaState(aiusage.ToolCodex)
	st.minSeq = st.seq + 1
	st.busy = false
	st.attemptAt = time.Time{}
	if f.fetcher(aiusage.ToolCodex) == nil {
		f.codexResetBusy = false
		return
	}
	f.codexPostConsume = true
	f.startQuota(aiusage.ToolCodex)
	f.codexPostConsume = false
}

// endCodexReset releases the consume guard on a path that will not start the
// post-consume refresh. Raising minSeq dropped the answer of any refresh that
// was in flight, so nothing else would clear its busy flag: the tool would
// look in flight until the panel folded, and every later refresh would be
// held back. The attempt time goes too, so the next refresh is due at once.
func (f *Feature) endCodexReset() {
	f.codexResetBusy = false
	st := f.quotaState(aiusage.ToolCodex)
	st.busy = false
	st.attemptAt = time.Time{}
}

// requestUseCodexReset opens the confirmation overlay if Codex has a reset
// credit and at least one window has been used; otherwise explains why without
// consuming a credit.
func (f *Feature) requestUseCodexReset() {
	if f.codexResetBusy || f.deps.UseCodexReset == nil {
		return
	}
	if ok, reason := f.canUseCodexReset(); !ok {
		f.host.ToastInfo(reason, time.Time{})
		return
	}
	f.codexResetConfirm = true
	f.invalidate()
}

func (f *Feature) cancelUseCodexReset() {
	if !f.codexResetConfirm {
		return
	}
	f.codexResetConfirm = false
	f.invalidate()
}

func (f *Feature) confirmUseCodexReset() {
	if f.codexResetBusy || f.deps.UseCodexReset == nil {
		return
	}
	f.codexResetConfirm = false
	if ok, reason := f.canUseCodexReset(); !ok {
		f.host.ToastInfo(reason, time.Time{})
		f.invalidate()
		return
	}
	f.codexResetBusy = true
	f.codexConsumeInFlight = true
	// Freeze every refresh already in flight: their answers predate the
	// consume and must not clear the busy state that guards it.
	st := f.quotaState(aiusage.ToolCodex)
	st.minSeq = st.seq + 1
	f.invalidate()
	use := f.deps.UseCodexReset
	f.deps.GoWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), usageQuotaTimeout)
		out, err := use(ctx)
		cancel()
		f.seams.RunOnMain(func() {
			f.codexConsumeInFlight = false
			l := f.host.Loc()
			switch {
			case err != nil:
				f.host.ToastError(l.UsageResetFailed(err.Error()), time.Time{})
				if out.PostSent {
					f.refreshCodexAfterConsume()
				} else {
					f.endCodexReset()
				}
			case out.Code == "reset":
				f.host.ToastInfo(l.UsageResetDone(), time.Time{})
				f.spendLocalResetCredit()
				f.refreshCodexAfterConsume()
			case out.Code == "nothing_to_reset":
				f.endCodexReset()
				f.host.ToastInfo(l.UsageResetNothingToReset(), time.Time{})
			case out.Code == "no_credit":
				f.endCodexReset()
				f.host.ToastInfo(l.UsageResetNoCredit(), time.Time{})
			default:
				f.endCodexReset()
				f.host.ToastError(l.UsageResetFailed(out.Code), time.Time{})
			}
			f.invalidate()
		})
	})
}

func (f *Feature) SourceOf(t aiusage.Tool) aiusage.QuotaSource {
	if f.sources == nil {
		return aiusage.QuotaSource{}
	}
	return f.sources[t]
}

// refreshSources probes credential sources for all 8 quota tools off the main
// thread and caches the results for the Settings UI.
// SettingsChanged rebuilds the page after the preferences its drawing reads
// (quota cards, used/left, language) change outside the page's own handlers.
func (f *Feature) SettingsChanged() {
	f.bumpView()
}

func (f *Feature) RefreshSources(force bool) {
	if f.deps.DetectSource == nil {
		return
	}
	if f.sourcesRun {
		if force {
			f.sourcesPending = true
		}
		return
	}
	if !force && !f.sourcesAt.IsZero() && f.deps.Now().Sub(f.sourcesAt) < 10*time.Second {
		return
	}
	f.sourcesRun = true
	f.sourcesPending = false
	detect := f.deps.DetectSource
	tools := aiusage.QuotaPanelTools()
	f.deps.GoWork(func() {
		res := make(map[aiusage.Tool]aiusage.QuotaSource, len(tools))
		for _, t := range tools {
			res[t] = detect(t)
		}
		f.seams.RunOnMain(func() {
			f.sourcesRun = false
			f.sourcesAt = f.deps.Now()
			f.sources = res
			f.invalidate()
			if f.sourcesPending {
				f.sourcesPending = false
				f.RefreshSources(true)
			}
		})
	})
}

func (f *Feature) SaveAPIKey(t aiusage.Tool, key string) {
	if f.deps.SaveSecret == nil {
		return
	}
	save := f.deps.SaveSecret
	f.deps.GoWork(func() {
		err := save(t, key)
		f.seams.RunOnMain(func() {
			if err != nil {
				f.host.ToastError(err.Error(), time.Time{})
				return
			}
			st := f.quotaState(t)
			st.attemptAt = time.Time{}
			f.RefreshSources(true)
			if f.quotaOn(t) && f.PageVisible() {
				f.startQuota(t)
			}
		})
	})
}

// invalidate asks the panel and the Settings window for a repaint after
// state changed: both draw this feature's answers (the panel's cards, the
// Settings rows' credential sources), and neither redraws on its own.
func (f *Feature) invalidate() {
	f.bumpView()
	if f.host == nil {
		return
	}
	f.host.Invalidate()
}
