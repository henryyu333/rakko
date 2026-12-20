//go:build darwin

package shell

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/theme"
	"rakko/locales"
)

func TestSettingsAIUsageCheckboxDoesNotStickDrag(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.settings.AIUsage.Enabled = true
	a.usage = newUsageForTest(a, appusage.Deps{})
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.Frame()

	l := locales.In(a.settings.Language)
	before := slices.Clone(a.settings.AIUsage.OrderedQuotaTools())
	glmLabel := settingsQuotaToolTitle(aiusage.ToolGLM, l) + " " + l.SettingsAIQuotaGroup()
	if err := view.Click(glmLabel); err != nil {
		t.Fatalf("click GLM panel switch %q: %v", glmLabel, err)
	}
	view.Frame()

	for _, target := range []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolKimi} {
		r, ok := view.Find(settingsQuotaToolTitle(target, l))
		if !ok {
			t.Fatalf("missing row %s", target)
		}
		view.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		view.Frame()
	}

	after := a.settings.AIUsage.OrderedQuotaTools()
	if !slices.Equal(before, after) {
		t.Fatalf("order changed after clicking checkbox and hovering: before=%v after=%v", before, after)
	}
}

func TestSettingsAIUsageDragHandleReorders(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.settings.AIUsage.Enabled = true
	a.usage = newUsageForTest(a, appusage.Deps{})
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.Frame()

	held := false
	origLeftDown := launchSeams.DragLeftDown
	launchSeams.DragLeftDown = func() bool { return held }
	t.Cleanup(func() { launchSeams.DragLeftDown = origLeftDown })

	l := locales.In(a.settings.Language)
	before := slices.Clone(a.settings.AIUsage.OrderedQuotaTools())
	codexRect, ok := view.Find(settingsQuotaToolTitle(aiusage.ToolCodex, l))
	if !ok {
		t.Fatal("missing Codex row")
	}
	glmRect, ok := view.Find(settingsQuotaToolTitle(aiusage.ToolGLM, l))
	if !ok {
		t.Fatal("missing GLM row")
	}

	held = true
	view.PressButton(ui.Point{X: glmRect.X + 40, Y: glmRect.Y + glmRect.H/2}, 0, 1)
	view.Frame()
	// Small jitter below slop must not reorder.
	view.MoveTo(ui.Point{X: glmRect.X + 42, Y: glmRect.Y + glmRect.H/2 + 2})
	view.Frame()
	if !slices.Equal(before, a.settings.AIUsage.OrderedQuotaTools()) {
		t.Fatalf("reordered below drag slop: before=%v after=%v", before, a.settings.AIUsage.OrderedQuotaTools())
	}

	// Move across to Codex row to reorder.
	view.MoveTo(ui.Point{X: codexRect.X + 40, Y: codexRect.Y + codexRect.H/2})
	view.Frame()

	held = false
	view.ReleaseButton(ui.Point{X: codexRect.X + 40, Y: codexRect.Y + codexRect.H/2}, 0)
	view.Frame()

	reordered := slices.Clone(a.settings.AIUsage.OrderedQuotaTools())
	if slices.Equal(before, reordered) {
		t.Fatalf("expected order to change after dragging GLM onto Codex, still %v", reordered)
	}

	// Hovering another row after release must not reorder further.
	kimiRect, ok := view.Find(settingsQuotaToolTitle(aiusage.ToolKimi, l))
	if !ok {
		t.Fatal("missing Kimi row")
	}
	view.MoveTo(ui.Point{X: kimiRect.X + 10, Y: kimiRect.Y + kimiRect.H/2})
	view.Frame()
	if !slices.Equal(reordered, a.settings.AIUsage.OrderedQuotaTools()) {
		t.Fatalf("order changed while hovering after release: want=%v got=%v", reordered, a.settings.AIUsage.OrderedQuotaTools())
	}
}

// usageTestSeams swaps the goroutine and main-dispatch seams for a test and
// restores them only once the goroutines they started have finished: the
// refresher reads both seams again when it hands off to the main thread, so
// restoring them while one is still in flight races with that read.
func usageTestSeams(t *testing.T, mainQ chan func()) {
	t.Helper()
	oldGoWork, oldDispatch := launchSeams.GoWork, launchSeams.RunOnMain
	var work atomic.Int64
	launchSeams.GoWork = func(fn func()) {
		work.Add(1)
		go func() {
			defer work.Add(-1)
			fn()
		}()
	}
	launchSeams.RunOnMain = func(fn func()) { mainQ <- fn }
	t.Cleanup(func() {
		// Run the queued main-thread work while waiting, so a goroutine
		// blocked handing off against a full queue still gets through.
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if work.Load() == 0 && len(mainQ) == 0 {
				break
			}
			select {
			case fn := <-mainQ:
				fn()
			case <-time.After(2 * time.Millisecond):
			}
		}
		launchSeams.GoWork, launchSeams.RunOnMain = oldGoWork, oldDispatch
	})
}

func TestSettingsEnglishCodexClaudeSourceLabels(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	view.SetLocale("en")
	a.settings.Language = "en"
	a.settings.AIUsage.Enabled = true
	seedUsageSources(a, map[aiusage.Tool]aiusage.QuotaSource{
		aiusage.ToolCodex:  {Kind: aiusage.SourceLocalLogin},
		aiusage.ToolClaude: {Kind: aiusage.SourceLocalLogin},
	})

	openSettingsPage(t, view, "AI")
	view.Frame()
	if !view.HasText("Local Codex login") {
		t.Fatalf("missing English Codex local login label; texts=%v", view.Texts())
	}
	if !view.HasText("Local Claude Code login") {
		t.Fatalf("missing English Claude local login label; texts=%v", view.Texts())
	}
}

func TestSettingsAntigravityPanelDashAndEvidence(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	dir := usageEvidenceDir(t, "Rakko-v1170b")
	a, view := newSettingsRakko(t)
	a.settings.AIUsage.Enabled = true
	a.usage = newUsageForTest(a, appusage.Deps{})
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.SetScale(2)
	view.Frame()
	view.Frame()

	// Antigravity must not appear in the quota group at all.
	l := locales.In("zh-Hans")
	if _, ok := view.Find(settingsQuotaToolTitle(aiusage.ToolAntigravity, l)); ok {
		t.Fatal("expected no Antigravity row in quota group")
	}
	if slices.Contains(a.settings.AIUsage.OrderedQuotaTools(), aiusage.ToolAntigravity) {
		t.Fatal("OrderedQuotaTools must not contain ToolAntigravity")
	}
	if a.settings.AIUsage.SetQuotaCard(aiusage.ToolAntigravity, true) {
		t.Fatal("SetQuotaCard(ToolAntigravity, true) must return false")
	}
	saveTestPNG(t, dir, "settings-aiusage-zh.png", view)

	// English screenshot.
	view.SetLocale("en")
	view.Frame()
	view.Frame()
	saveTestPNG(t, dir, "settings-aiusage-en.png", view)
}

func TestRefreshSourcesForceQueuesWhileRunning(t *testing.T) {
	mainQ := make(chan func(), 32)
	usageTestSeams(t, mainQ)
	drainMain := func() {
		for {
			select {
			case fn := <-mainQ:
				fn()
			default:
				return
			}
		}
	}

	a, _ := newSettingsRakko(t)
	firstGate := make(chan struct{})
	var hasSavedKey atomic.Bool
	var glmProbes atomic.Int32
	f := appusage.NewWithSeams(a, appusage.Deps{
		Now: time.Now,
		DetectSource: func(tool aiusage.Tool) aiusage.QuotaSource {
			if tool == aiusage.ToolGLM {
				n := glmProbes.Add(1)
				if n == 1 {
					<-firstGate
				}
				if hasSavedKey.Load() {
					return aiusage.QuotaSource{Kind: aiusage.SourceSavedKey}
				}
			}
			return aiusage.QuotaSource{Kind: aiusage.SourceNone}
		},
		SaveSecret: func(tool aiusage.Tool, key string) error {
			hasSavedKey.Store(key != "")
			return nil
		},
		GoWork: func(fn func()) { go fn() },
	}, appusage.Seams{RunOnMain: func(fn func()) { mainQ <- fn }})

	// 1. Start initial probe (blocks on firstGate).
	f.RefreshSources(false)
	for i := 0; i < 40 && glmProbes.Load() < 1; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if glmProbes.Load() != 1 {
		t.Fatalf("first probe did not start: glmProbes=%d", glmProbes.Load())
	}

	// 2. Save API key while initial probe is in flight.
	f.SaveAPIKey(aiusage.ToolGLM, "glm-new-key")
	for i := 0; i < 40 && !hasSavedKey.Load(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	drainMain()

	// 3. Release initial probe (returns SourceNone); queued force refresh must run next.
	close(firstGate)
	for i := 0; i < 60 && (glmProbes.Load() < 2 || f.SourceOf(aiusage.ToolGLM).Kind != aiusage.SourceSavedKey); i++ {
		drainMain()
		time.Sleep(10 * time.Millisecond)
	}
	if glmProbes.Load() < 2 || f.SourceOf(aiusage.ToolGLM).Kind != aiusage.SourceSavedKey {
		t.Fatalf("expected queued force refresh after saveAPIKey: glmProbes=%d source=%v", glmProbes.Load(), f.SourceOf(aiusage.ToolGLM))
	}
}

func TestCodexResetBusyAndAfterEvidence(t *testing.T) {
	dir := usageEvidenceDir(t, "Rakko-v1170b")
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	codex := aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 83, Length: 5 * time.Hour, ResetsAt: now.Add(32 * time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(75 * time.Hour)},
		},
		ResetCredits: &aiusage.ResetCredits{Count: 2, FirstID: "cr-1"},
	}
	var mu sync.Mutex
	cur := codex
	hold := false
	var queue []func()
	a, _ := makeV1170Rakko(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now,
		func(d *appusage.Deps) {
			d.FetchCodex = func(context.Context) aiusage.Quota {
				mu.Lock()
				defer mu.Unlock()
				return cur
			}
			d.UseCodexReset = func(context.Context) (aiusage.ResetOutcome, error) {
				return aiusage.ResetOutcome{Code: "reset", Windows: 2}, nil
			}
			d.GoWork = func(fn func()) {
				if hold {
					queue = append(queue, fn)
					return
				}
				fn()
			}
		})
	view := newRealTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.SetScale(2)

	codexRect, _ := view.Find("Codex")
	view.MoveTo(ui.Point{X: codexRect.X + codexRect.W/2, Y: codexRect.Y + codexRect.H/2})
	view.Frame()
	view.Frame()
	hold = true
	if err := view.Click("使用"); err != nil {
		t.Fatalf("click 使用: %v", err)
	}
	view.Frame()
	if err := view.Click("确认使用"); err != nil {
		t.Fatalf("click 确认使用: %v", err)
	}
	view.Frame()
	view.Frame()
	saveTestPNG(t, dir, "codex-reset-busy.png", view)

	// After post-consume refresh: the count is one and both windows reset.
	mu.Lock()
	cur = aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 0, Length: 5 * time.Hour, ResetsAt: now.Add(5 * time.Hour)},
			{Name: "7 days", UsedPct: 0, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(7 * 24 * time.Hour)},
		},
		ResetCredits: &aiusage.ResetCredits{Count: 1, SoonestAt: now.Add(time.Hour), FirstID: "cr-2"},
	}
	mu.Unlock()
	hold = false
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		fn()
	}
	view.Frame()
	view.Frame()
	saveTestPNG(t, dir, "codex-reset-after.png", view)
}
