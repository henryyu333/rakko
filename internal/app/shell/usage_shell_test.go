//go:build darwin

package shell

// The shell-side AI usage fixture: the real panel, the real feature wiring,
// and fake data seams. Tests that draw the page inside the notch shell use
// this; the page's own state machine has its tests in internal/app/usage.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
)

type shellQuotaFetch struct {
	calls int
	q     aiusage.Quota
	qs    []aiusage.Quota
}

func (f *shellQuotaFetch) fetch(context.Context) aiusage.Quota {
	q := f.q
	if len(f.qs) > 0 {
		q = f.qs[0]
		if len(f.qs) > 1 {
			f.qs = f.qs[1:]
		}
	}
	f.calls++
	return q
}

type shellUsageScanner struct {
	scans      int
	summaries  map[aiusage.Range]aiusage.Summary
	unreadable []aiusage.Tool
	err        error
}

func (s *shellUsageScanner) Scan(context.Context, func(int64, int64)) error {
	s.scans++
	return s.err
}

func (s *shellUsageScanner) Summary(r aiusage.Range, _ time.Time) aiusage.Summary {
	if s.summaries != nil {
		if sum, ok := s.summaries[r]; ok {
			return sum
		}
	}
	return aiusage.Summary{Range: r}
}

func (s *shellUsageScanner) UnreadableTools() []aiusage.Tool {
	return append([]aiusage.Tool(nil), s.unreadable...)
}

type usageShellFixture struct {
	a        *rakko
	f        *appusage.Feature
	view     *ui.Tester
	now      *time.Time
	codex    *shellQuotaFetch
	claude   *shellQuotaFetch
	scan     *shellUsageScanner
	queue    []func()
	queued   bool
	loginErr error
	// scanner overrides the fixture scanner; work runs the slow job (the
	// default inline queue); wait runs after the tick, before the frame;
	// cleanup releases a fixture kept alive for the assertion.
	scanner appusage.Scanner
	work    func(func())
	wait    func(*testing.T)
	cleanup func()
	// dispatch runs the feature's main-thread hand-offs; queueMain makes
	// them wait for drainMain on the test goroutine, which a test that runs
	// slow work on a real goroutine needs for -race.
	dispatch  func(func())
	queueMain bool
	mainMu    sync.Mutex
	mainQ     []func()
}

func newUsageShell(t *testing.T, on bool) *usageShellFixture {
	return newUsageShellWith(t, on, nil)
}

func newUsageShellWith(t *testing.T, on bool, tweak func(*appusage.Deps)) *usageShellFixture {
	t.Helper()
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	a := &rakko{dataDir: t.TempDir(), visible: true, level: 2, tab: pageUsage,
		settings: settings.Default(),
		appNames: map[string]string{}}
	a.settings.AIUsage.Enabled = on
	fx := &usageShellFixture{a: a, now: &now, codex: &shellQuotaFetch{}, claude: &shellQuotaFetch{}, scan: &shellUsageScanner{}}
	run := func(fn func()) {
		if fx.queued {
			fx.queue = append(fx.queue, fn)
			return
		}
		fn()
	}
	fx.work = run
	fx.dispatch = run
	deps := appusage.Deps{
		FetchCodex:  fx.codex.fetch,
		FetchClaude: fx.claude.fetch,
		Pace:        shellPace,
		NewScanner: func() appusage.Scanner {
			if fx.scanner != nil {
				return fx.scanner
			}
			return fx.scan
		},
		ClaudeWait:  func() time.Duration { return 5 * time.Minute },
		LoginClaude: func(context.Context) error { return fx.loginErr },
		Now:         func() time.Time { return *fx.now },
		GoWork:      func(fn func()) { fx.work(fn) },
	}
	if tweak != nil {
		tweak(&deps)
	}
	fx.f = appusage.NewWithSeams(a, deps, usageSeamsWith(func(fn func()) { fx.dispatchFn(fn) }))
	a.usage = fx.f
	a.registerPage(newUsagePage(fx.f))
	fx.view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	return fx
}

// queuedWork makes the feature's slow work wait for flush.
func (fx *usageShellFixture) queuedWork() func() {
	fx.queued = true
	return fx.flush
}

func (fx *usageShellFixture) flush() {
	for len(fx.queue) > 0 {
		fn := fx.queue[0]
		fx.queue = fx.queue[1:]
		fn()
	}
}

// dispatchFn hands work to the main thread, queued when a test needs the
// wait and drain to happen on its own goroutine.
func (fx *usageShellFixture) dispatchFn(fn func()) {
	if fx.queueMain {
		fx.mainMu.Lock()
		fx.mainQ = append(fx.mainQ, fn)
		fx.mainMu.Unlock()
		return
	}
	fx.dispatch(fn)
}

// drainMain runs every hand-off queued so far, in order.
func (fx *usageShellFixture) drainMain() {
	for {
		fx.mainMu.Lock()
		if len(fx.mainQ) == 0 {
			fx.mainMu.Unlock()
			return
		}
		fn := fx.mainQ[0]
		fx.mainQ = fx.mainQ[1:]
		fx.mainMu.Unlock()
		fn()
	}
}

func (fx *usageShellFixture) open() {
	fx.a.tab, fx.a.level, fx.a.visible = pageUsage, 2, true
	fx.f.Tick(*fx.now)
}

func (fx *usageShellFixture) hide() { fx.a.hide(hideExplicit) }

func (fx *usageShellFixture) setTab(id pageID) { fx.a.switchTab(id) }

func shellPace(w aiusage.Window, now time.Time) aiusage.PaceInfo {
	return aiusage.PaceInfo{ExpectedLeftPct: 40, LastsUntilReset: true}
}

// ensureUsage attaches a bare feature when a fixture only needs the
// feature's non-page surfaces.
func ensureUsage(a *rakko) *appusage.Feature {
	if a.usage == nil {
		a.usage = appusage.NewWithSeams(a, appusage.Deps{}, usageSeams(&launchSeams))
	}
	return a.usage
}

// stubUsageEnv points the agent features' home and executable at a test's
// temporary files and restores them afterwards.
func stubUsageEnv(t *testing.T, home, exe string) {
	t.Helper()
	oldHome, oldExe := launchSeams.UsageHome, launchSeams.UsageExe
	launchSeams.UsageHome = func() (string, error) { return home, nil }
	if exe != "" {
		launchSeams.UsageExe = func() (string, error) { return exe, nil }
	}
	t.Cleanup(func() { launchSeams.UsageHome, launchSeams.UsageExe = oldHome, oldExe })
}

// seedUsageSources attaches a feature whose credential probes report the
// given sources, and runs the probe once.
func seedUsageSources(a *rakko, sources map[aiusage.Tool]aiusage.QuotaSource) {
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		DetectSource: func(t aiusage.Tool) aiusage.QuotaSource { return sources[t] },
		GoWork:       func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	a.usage.RefreshSources(true)
}

// okQuota is a healthy quota answer: 5% used on the 5-hour window, 30% on
// the weekly one.
func okQuota(t aiusage.Tool, plan string, now time.Time) aiusage.Quota {
	return aiusage.Quota{
		Tool:      t,
		Plan:      plan,
		Status:    aiusage.QuotaOK,
		FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 5, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 25*time.Minute)},
			{Name: "7 days", UsedPct: 30, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	}
}

func windowUsed(q aiusage.Quota, index int, used float64) aiusage.Quota {
	q.Windows[index].UsedPct = used
	return q
}

// usageShotSummaries is the mock's 今天 page: the same 164M / 626 / ≈$42.96
// numbers and the 24 hourly bars.
func usageShotSummaries(now time.Time) map[aiusage.Range]aiusage.Summary {
	buckets := make([]aiusage.Bucket, 24)
	hours := []int64{38, 36, 19, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 32, 34, 2, 0, 0, 0, 0, 0, 0, 0, 0}
	for i, v := range hours {
		buckets[i] = aiusage.Bucket{Start: now.Add(time.Duration(i-24) * time.Hour), Tokens: map[aiusage.Tool]int64{
			aiusage.ToolOmp:    v * 1_000_000 * 72 / 100,
			aiusage.ToolClaude: v * 1_000_000 * 25 / 100,
			aiusage.ToolCodex:  v * 1_000_000 * 3 / 100,
		}}
	}
	return map[aiusage.Range]aiusage.Summary{
		aiusage.RangeToday: {
			Range: aiusage.RangeToday,
			Total: aiusage.Totals{Input: 2_500_000, Output: 467_000, CacheRead: 161_000_000, Requests: 626, Cost: 42.96, Unpriced: 143},
			ByTool: map[aiusage.Tool]aiusage.Totals{
				aiusage.ToolOmp:    {Input: 400_000, Output: 400_000, CacheRead: 119_600_000, Requests: 600, Cost: 40.12},
				aiusage.ToolClaude: {Input: 1_000_000, Output: 60_000, CacheRead: 2_140_000, Requests: 20},
				aiusage.ToolCodex:  {Input: 1_100_000, Output: 7_000, CacheRead: 39_260_000, Requests: 6, Unpriced: 143},
			},
			Buckets: buckets,
		},
	}
}
