//go:build darwin

package shell

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
	"rakko/internal/theme"
)

// usageEvidenceDir is where the usage page's evidence screenshots go:
// under RAKKO_SHOTS when a run asks for them, and "" to write none.
func usageEvidenceDir(t *testing.T, seg string) string {
	t.Helper()
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return ""
	}
	return filepath.Join(root, seg)
}

func saveTestPNG(t *testing.T, dir, name string, view *ui.Tester) {
	t.Helper()
	if dir == "" {
		return
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, view.Image()); err != nil {
		t.Fatal(err)
	}
}

type v1170FakeScanner struct {
	sum aiusage.Summary
}

func (s v1170FakeScanner) Scan(context.Context, func(int64, int64)) error   { return nil }
func (s v1170FakeScanner) Summary(aiusage.Range, time.Time) aiusage.Summary { return s.sum }
func (s v1170FakeScanner) UnreadableTools() []aiusage.Tool                  { return nil }

func makeV1170Rakko(t *testing.T, lang string, cards []aiusage.Tool, now time.Time, tweaks ...func(*appusage.Deps)) (*rakko, *appusage.Feature) {
	t.Helper()
	cfg := settings.Default()
	cfg.Language = lang
	cfg.AIUsage.Enabled = true
	raw := make([]string, len(cards))
	for i, c := range cards {
		raw[i] = string(c)
	}
	cfg.AIUsage.QuotaCards = &raw

	a := &rakko{
		dataDir: t.TempDir(), level: 2, tab: pageUsage, visible: true,
		locale:   lang,
		settings: cfg,
		appNames: map[string]string{},
	}
	a.fx.openK = 1

	sum := aiusage.Summary{
		Range: aiusage.RangeToday,
		Total: aiusage.Totals{Input: 120000, Output: 24000, Requests: 18, Cost: 1.42},
		Buckets: []aiusage.Bucket{
			{Start: now.Add(-6 * time.Hour), Tokens: map[aiusage.Tool]int64{aiusage.ToolCodex: 18000}},
			{Start: now.Add(-4 * time.Hour), Tokens: map[aiusage.Tool]int64{aiusage.ToolClaude: 34000}},
			{Start: now.Add(-2 * time.Hour), Tokens: map[aiusage.Tool]int64{aiusage.ToolCodex: 52000}},
			{Start: now.Add(-1 * time.Hour), Tokens: map[aiusage.Tool]int64{aiusage.ToolClaude: 40000}},
		},
	}

	// Populate realistic sample readings
	codexQ := aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 83, Length: 5 * time.Hour, ResetsAt: now.Add(32 * time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(75 * time.Hour)},
		},
		ResetCredits: &aiusage.ResetCredits{
			Count:     2,
			SoonestAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local),
			FirstID:   "cr-1",
		},
	}
	claudeQ := aiusage.Quota{
		Tool: aiusage.ToolClaude, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 45, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 31*time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
	}
	glmQ := aiusage.Quota{
		Tool: aiusage.ToolGLM, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 12, Length: 5 * time.Hour, ResetsAt: now.Add(2*time.Hour + 10*time.Minute)},
			{Name: "7 days", UsedPct: 40, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(96 * time.Hour)},
		},
	}
	dsQ := aiusage.Quota{
		Tool: aiusage.ToolDeepSeek, Plan: "API", Status: aiusage.QuotaOK, FetchedAt: now,
		Balance: &aiusage.BalanceInfo{
			Currency: "¥", Amount: 86.40, Text: "¥ 86.40", TopUp: "80", Granted: "6.40",
		},
	}
	deps := appusage.Deps{
		FetchCodex:  func(context.Context) aiusage.Quota { return codexQ },
		FetchClaude: func(context.Context) aiusage.Quota { return claudeQ },
		FetchMore: map[aiusage.Tool]func(context.Context) aiusage.Quota{
			aiusage.ToolGLM:      func(context.Context) aiusage.Quota { return glmQ },
			aiusage.ToolDeepSeek: func(context.Context) aiusage.Quota { return dsQ },
			aiusage.ToolAntigravity: func(context.Context) aiusage.Quota {
				return aiusage.Quota{Tool: aiusage.ToolAntigravity, Status: aiusage.QuotaOK, FetchedAt: now}
			},
			aiusage.ToolCursor: func(context.Context) aiusage.Quota {
				return aiusage.Quota{Tool: aiusage.ToolCursor, Status: aiusage.QuotaOK, FetchedAt: now}
			},
			aiusage.ToolKimi: func(context.Context) aiusage.Quota {
				return aiusage.Quota{Tool: aiusage.ToolKimi, Status: aiusage.QuotaOK, FetchedAt: now}
			},
			aiusage.ToolOpencode: func(context.Context) aiusage.Quota {
				return aiusage.Quota{Tool: aiusage.ToolOpencode, Status: aiusage.QuotaOK, FetchedAt: now}
			},
			aiusage.ToolCommandCode: func(context.Context) aiusage.Quota {
				return aiusage.Quota{Tool: aiusage.ToolCommandCode, Status: aiusage.QuotaOK, FetchedAt: now}
			},
		},
		NewScanner: func() appusage.Scanner { return v1170FakeScanner{sum: sum} },
		Pace:       aiusage.Pace,
		Now:        func() time.Time { return now },
		GoWork:     func(fn func()) { fn() },
	}
	for _, tweak := range tweaks {
		tweak(&deps)
	}
	f := appusage.NewWithSeams(a, deps, usageSeamsWith(func(fn func()) { fn() }))
	a.usage = f
	a.registerPage(newUsagePage(f))
	f.Tick(now)
	return a, f
}

func TestUsagePanelDynamicWidthAndRenderEvidence(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	evidenceDir := usageEvidenceDir(t, "Rakko-v1170")

	cardSets := []struct {
		name  string
		cards []aiusage.Tool
		wantW float32
	}{
		{"1card", []aiusage.Tool{aiusage.ToolCodex}, theme.SheetW},
		{"2card", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, theme.SheetW},
		{"3card", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM}, appusage.WideSheetW},
		{"4card", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM, aiusage.ToolDeepSeek}, appusage.WideSheetW},
	}

	for _, cs := range cardSets {
		for _, lang := range []string{"zh-Hans", "en"} {
			langTag := "zh"
			if lang == "en" {
				langTag = "en"
			}
			a, f := makeV1170Rakko(t, lang, cs.cards, now)
			if got := f.Width(); got != cs.wantW {
				t.Fatalf("%s/%s f.Width() = %.0f, want %.0f", cs.name, langTag, got, cs.wantW)
			}
			mw, mh := f.MaxSize()
			if mw != appusage.WideSheetW || mh != theme.SheetH {
				t.Fatalf("maxSize() = (%.0f, %.0f), want (%.0f, %.0f)", mw, mh, float32(appusage.WideSheetW), float32(theme.SheetH))
			}
			view := newRealTester(a.view, float32(int(cs.wantW)), float32(theme.SheetH))
			view.SetLocale(lang)
			view.SetScale(2)
			view.Frame()
			view.Frame()
			if cs.name == "4card" {
				if !view.HasText("¥ 86.40") {
					t.Fatalf("%s/%s missing DeepSeek balance text; texts=%v", cs.name, langTag, view.Texts())
				}
			}
			saveTestPNG(t, evidenceDir, "usage-"+cs.name+"-"+langTag+".png", view)
		}
	}
}

func TestCodexResetConfirmAndConsumeFlow(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	var consumed atomic.Int32
	a, _ := makeV1170Rakko(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now,
		func(d *appusage.Deps) {
			d.UseCodexReset = func(context.Context) (aiusage.ResetOutcome, error) {
				consumed.Add(1)
				return aiusage.ResetOutcome{Code: "reset", Windows: 2}, nil
			}
		})

	view := newRealTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	if view.HasText("使用") {
		t.Fatalf("unhovered card must not show the 使用 button; texts=%v", view.Texts())
	}
	codexRect, ok := view.Find("Codex")
	if !ok {
		t.Fatal("missing Codex card")
	}
	view.MoveTo(ui.Point{X: codexRect.X + codexRect.W/2, Y: codexRect.Y + codexRect.H/2})
	view.Frame()
	view.Frame()
	if err := view.Click("使用"); err != nil {
		t.Fatalf("click 使用: %v", err)
	}
	if consumed.Load() != 0 {
		t.Fatalf("consumed=%d before the user confirmed", consumed.Load())
	}
	view.Frame()
	if !view.HasText("使用 Codex 重置卡") {
		t.Fatalf("expected confirm dialog title; texts=%v", view.Texts())
	}
	if err := view.Click("确认使用"); err != nil {
		t.Fatalf("click 确认使用: %v", err)
	}
	if consumed.Load() != 1 {
		t.Fatalf("after confirm: consumed=%d", consumed.Load())
	}
	view.Frame()
	if view.HasText("使用 Codex 重置卡") {
		t.Fatal("the confirmation dialog stayed open after the answer")
	}
}

func TestSettingsAIUsageMaxFourAndEvidence(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.settings.AIUsage.Enabled = true
	four := []string{"codex", "claude", "glm", "deepseek"}
	a.settings.AIUsage.QuotaCards = &four
	sources := map[aiusage.Tool]aiusage.QuotaSource{
		aiusage.ToolCodex:       {Kind: aiusage.SourceLocalLogin},
		aiusage.ToolClaude:      {Kind: aiusage.SourceLocalLogin},
		aiusage.ToolGLM:         {Kind: aiusage.SourceLocalKey},
		aiusage.ToolDeepSeek:    {Kind: aiusage.SourceLocalKey},
		aiusage.ToolAntigravity: {Kind: aiusage.SourceLocalLogin},
		aiusage.ToolCursor:      {Kind: aiusage.SourceLocalLogin},
		aiusage.ToolOpencode:    {Kind: aiusage.SourceLocalKey},
	}
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		DetectSource: func(t aiusage.Tool) aiusage.QuotaSource { return sources[t] },
		GoWork:       func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	a.usage.RefreshSources(true)

	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.SetScale(2)
	view.Frame()
	view.Frame()
	saveTestPNG(t, usageEvidenceDir(t, "Rakko-v1170"), "settings-aiusage-4selected.png", view)

	// Enabling a 5th card is allowed (no 4-card cap).
	if !a.settings.AIUsage.SetQuotaCard(aiusage.ToolKimi, true) {
		t.Fatal("SetQuotaCard rejected a 5th card")
	}
	if len(a.settings.AIUsage.SelectedQuotaTools()) != 5 {
		t.Fatalf("selected count = %d, want 5", len(a.settings.AIUsage.SelectedQuotaTools()))
	}
}
