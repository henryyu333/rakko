//go:build darwin

package main

// OpenCode Go's monthly allowance must show beside 5 hours and the week on
// the standard card, the compact row and the hover detail — in both the
// used and remaining modes. These tests cover the shape and the text; the
// evidence screenshot test renders the pixels.

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/locales"
)

func openCodeGoMonthly(now time.Time, five, week, month float64) aiusage.Quota {
	return aiusage.Quota{
		Tool: aiusage.ToolOpencode, Plan: "Go", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: five, Length: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
			{Name: "7 days", UsedPct: week, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(4 * 24 * time.Hour)},
			{Name: "Month", UsedPct: month, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	}
}

func kimiThreeCycles(now time.Time) aiusage.Quota {
	return aiusage.Quota{
		Tool: aiusage.ToolKimi, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 37, Length: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
			{Name: "7 days", UsedPct: 52, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(4 * 24 * time.Hour)},
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	}
}

func cursorMonthly(now time.Time) aiusage.Quota {
	return aiusage.Quota{
		Tool: aiusage.ToolCursor, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
			{Name: "API", UsedPct: 20, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	}
}

func storeQuota(f *usageFeature, q aiusage.Quota) {
	st := f.quotaState(q.Tool)
	st.latest = q
	st.good = q
}

func threeCardShelf(t *testing.T, now time.Time, openCode aiusage.Quota) (*shelf, *usageFeature, *ui.Tester) {
	t.Helper()
	a, f := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolCodex, aiusage.ToolClaude}, now)
	storeQuota(f, openCode)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 83, Length: 5 * time.Hour, ResetsAt: now.Add(32 * time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(75 * time.Hour)},
		},
	})
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolClaude, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 45, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 31*time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
	})
	view := ui.NewTester(a.view, int(usageWideSheetW), sheetH)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	return a, f, view
}

func TestThreeCycleWindowsShape(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	ws := openCodeGoMonthly(now, 37, 52, 40).Windows
	five, week, month, ok := threeCycleWindows(ws)
	if !ok || five.Name != "5 hours" || week.Name != "7 days" || month.Name != "Month" {
		t.Fatalf("three-cycle shape = %+v %+v %+v, %v", five, week, month, ok)
	}
	if _, _, m, ok := threeCycleWindows(kimiThreeCycles(now).Windows); !ok || m.Name != "Month" {
		t.Fatalf("Kimi's month was not recognized: %+v, %v", m, ok)
	}
	if !monthlyWindow(ws[2]) || monthlyWindow(ws[1]) || windowColor(ws[2]) != usageMonthly {
		t.Fatal("the monthly window did not take the monthly colour")
	}
	heavy := ws[2]
	heavy.UsedPct = 93
	if windowColor(heavy) != danger {
		t.Fatal("a 93%-used month must stay red, not blue")
	}

	// Claude's per-model weeks are detail rows, not a third cycle.
	claude := []aiusage.Window{
		{Name: "5 hours", UsedPct: 10, Length: 5 * time.Hour},
		{Name: "7 days", UsedPct: 20, Length: 7 * 24 * time.Hour},
		{Name: "7 days · Opus", Model: "opus", UsedPct: 30, Length: 7 * 24 * time.Hour},
	}
	if _, _, _, ok := threeCycleWindows(claude); ok {
		t.Fatal("scoped weekly windows were treated as a month")
	}
	if _, _, _, ok := threeCycleWindows(claude[:2]); ok {
		t.Fatal("a 2-window plan was treated as three cycles")
	}
	// Cursor's Month + API pair has no 5-hour or week cycle.
	cursor := []aiusage.Window{
		{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour},
		{Name: "API", UsedPct: 20, Length: 30 * 24 * time.Hour},
	}
	if _, _, _, ok := threeCycleWindows(cursor); ok {
		t.Fatal("Cursor's two monthly pools were treated as three cycles")
	}
}

func TestQuotaRingWindowsTwoWindowFallback(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	codex := okQuota(aiusage.ToolCodex, "Plus", now).Windows
	five, week, month, three := quotaRingWindows(codex)
	if three || month != nil || five == nil || week == nil {
		t.Fatalf("2-window rings = %+v %+v %+v %v, want the five/week pair", five, week, month, three)
	}
	if five.Name != "5 hours" || week.Name != "7 days" {
		t.Fatalf("2-window rings picked %q / %q", five.Name, week.Name)
	}

	// A plan with only a monthly window still draws an outside ring, in
	// the monthly colour rather than the weekly green.
	cursor := []aiusage.Window{{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour}}
	five, week, month, three = quotaRingWindows(cursor)
	if three || five != nil || week == nil || month != nil {
		t.Fatalf("month-only rings = %+v %+v %+v %v", five, week, month, three)
	}
	if !monthlyWindow(*week) || windowColor(*week) != usageMonthly {
		t.Fatalf("month-only outer window = %+v, want the monthly colour", *week)
	}
}

func TestSingleMonthCardShowsMonth(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, f := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCursor}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCursor, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	})
	a.settings.AIUsage.QuotaLeft = true
	view := ui.NewTester(a.view, sheetW, sheetH)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	for _, want := range []string{"本月", "60% 剩余", "12-07"} {
		if !view.HasText(want) {
			t.Fatalf("single-month card missing %q; texts=%v", want, view.Texts())
		}
	}
}

func TestFiveHourPlusMonthCardShowsMonth(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, f := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolOpencode}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolOpencode, Plan: "Go", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 37, Length: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	})
	a.settings.AIUsage.QuotaLeft = true
	view := ui.NewTester(a.view, sheetW, sheetH)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	for _, want := range []string{"5 小时", "本月", "63% 剩余", "60% 剩余"} {
		if !view.HasText(want) {
			t.Fatalf("5h+month card missing %q; texts=%v", want, view.Texts())
		}
	}
	rect, ok := view.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing 5h+month card")
	}
	view.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	view.Frame()
	view.Frame()
	if !view.HasText("本月") || !view.HasText("5 小时 · 内圈") {
		t.Fatalf("5h+month legend lacks month/five; texts=%v", view.Texts())
	}
	if view.HasText("每周 · 外圈") {
		t.Fatal("a monthly outer ring was labelled weekly")
	}
}

func TestTwoWindowHoverKeepsRingsAndLegend(t *testing.T) {
	fx := newUsageFixture(t, true)
	fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", *fx.now)
	fx.view.Click("AI 用量")
	fx.f.tick(*fx.now)
	fx.view.Frame()
	rect, ok := fx.view.Find("Codex")
	if !ok {
		t.Fatal("missing Codex card")
	}
	fx.view.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	fx.view.Frame()
	fx.view.Frame()
	for _, want := range []string{"每周 · 外圈", "5 小时 · 内圈"} {
		if !fx.view.HasText(want) {
			t.Fatalf("2-window hover missing legend %q; texts=%v", want, fx.view.Texts())
		}
	}
	// Both windows must still reach the ring selector; the regression
	// replaced them with a three-cycle answer that is nil for two windows.
	five, week, _, three := quotaRingWindows(fx.codex.q.Windows)
	if three || five == nil || week == nil {
		t.Fatalf("2-window ring selector = %+v %+v, three=%v", five, week, three)
	}
}

func TestUsageResetShortDistantUsesDate(t *testing.T) {
	l := locales.In("zh-Hans")
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	soon := now.Add(3 * 24 * time.Hour)
	if got, want := usageResetShort(l, soon, now), l.UsageWeekday(soon.Local()); got != want {
		t.Fatalf("3-day reset = %q, want weekday %q", got, want)
	}
	far := now.Add(18 * 24 * time.Hour)
	if got, want := usageResetShort(l, far, now), far.Local().Format("01-02"); got != want {
		t.Fatalf("18-day reset = %q, want %q", got, want)
	}
}

func TestOpenCodeGoMonthlyStandardCardShowsAllThree(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		name string
		left bool
		want []string
	}{
		{"remaining", true, []string{"63% 剩余", "48% 剩余", "60% 剩余"}},
		{"used", false, []string{"37% 已用", "52% 已用", "40% 已用"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, view := threeCardShelf(t, now, openCodeGoMonthly(now, 37, 52, 40))
			a.settings.AIUsage.QuotaLeft = tc.left
			view.Frame()
			view.Frame()
			for _, want := range append([]string{"OpenCode Go", "5 小时", "本周", "本月"}, tc.want...) {
				if !view.HasText(want) {
					t.Fatalf("standard card missing %q; texts=%v", want, view.Texts())
				}
			}
		})
	}
}

func TestOpenCodeGoMonthlyCompactRowShowsAllThree(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	allEight := []aiusage.Tool{
		aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM, aiusage.ToolDeepSeek,
		aiusage.ToolCursor, aiusage.ToolKimi, aiusage.ToolOpencode, aiusage.ToolCommandCode,
	}
	a, f := makeV1170Shelf(t, "zh-Hans", allEight, now)
	storeQuota(f, openCodeGoMonthly(now, 37, 52, 40))
	a.settings.AIUsage.QuotaLeft = true
	view := ui.NewTester(a.view, int(usageWideSheetW), sheetH)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	for _, want := range []string{"OpenCode Go", "63%", "48%", "60%"} {
		if !view.HasText(want) {
			t.Fatalf("compact row missing %q; texts=%v", want, view.Texts())
		}
	}
	ordered, three := compactWindows(openCodeGoMonthly(now, 37, 52, 40).Windows)
	if !three || len(ordered) != 3 {
		t.Fatalf("compact windows = %d, three=%v, want three", len(ordered), three)
	}
}

func TestOpenCodeGoMonthlyLowWarns(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, _, view := threeCardShelf(t, now, openCodeGoMonthly(now, 22, 68, 93))
	a.settings.AIUsage.QuotaLeft = true
	view.Frame()
	view.Frame()
	for _, want := range []string{"快用完了", "7% 剩余", "本月"} {
		if !view.HasText(want) {
			t.Fatalf("low month missing %q; texts=%v", want, view.Texts())
		}
	}
}

func TestTwoWindowCardKeepsItsPaceLine(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, f := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 5, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 30, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	view := ui.NewTester(a.view, sheetW, sheetH)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	if !view.HasText("节奏正常") {
		t.Fatalf("2-window card lost its pace line; texts=%v", view.Texts())
	}
	if view.HasText("本月") {
		t.Fatal("a 2-window card grew a month row")
	}
}

func TestOpenCodeGoMonthlyHoverDetailLegendAndRows(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, _, view := threeCardShelf(t, now, openCodeGoMonthly(now, 37, 52, 40))
	a.settings.AIUsage.QuotaLeft = true
	view.Frame()
	rect, ok := view.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing OpenCode Go card")
	}
	view.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	view.Frame()
	view.Frame()
	for _, want := range []string{"本月", "本周", "5 小时", "63% 剩余", "48% 剩余", "60% 剩余"} {
		if !view.HasText(want) {
			t.Fatalf("hover detail missing %q; texts=%v", want, view.Texts())
		}
	}
}

func TestMonthlyLowWinsLeastWindow(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	a, f := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolCodex}, now)
	storeQuota(f, openCodeGoMonthly(now, 22, 68, 93)) // month 7% left
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 20, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	five, week, month, tool, ok := f.leastWindow()
	if !ok || tool != aiusage.ToolOpencode || five == nil || week == nil || month == nil {
		t.Fatalf("least window = %+v %+v %+v %q %v; want OpenCode Go's three cycles", five, week, month, tool, ok)
	}
	if month.LeftPct() != 7 || month.LeftPct() >= five.LeftPct() {
		t.Fatalf("least window month left = %.0f, five left = %.0f", month.LeftPct(), five.LeftPct())
	}
	hero, _, _, have := a.usageWideShares()
	if !have || hero != 7 {
		t.Fatalf("tools card hero = %.0f (have %v), want the month's 7%%", hero, have)
	}

	// A 2-window plan keeps the old 5-hour pick.
	a2, f2 := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex}, now)
	storeQuota(f2, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 90, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	five2, week2, month2, tool2, ok2 := f2.leastWindow()
	if !ok2 || tool2 != aiusage.ToolCodex || five2 == nil || five2.UsedPct != 20 || month2 != nil || week2 == nil {
		t.Fatalf("2-window least = %+v %+v %+v %q %v", five2, week2, month2, tool2, ok2)
	}
	if hero, _, _, _ := a2.usageWideShares(); hero != 10 {
		t.Fatalf("2-window hero = %.0f, want the tighter week's 10%%", hero)
	}
}

// TestV1192OpenCodeMonthlyEvidence writes the rendered evidence: the
// standard card in both modes and the low-month warning, the 5–8 card
// compact grid and the hover detail. Set RAKKO_SHOTS to write them.
func TestV1192OpenCodeMonthlyEvidence(t *testing.T) {
	outDir := usageEvidenceDir(t, "Rakko-v1192-clip-usage")
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)

	save := func(name string, a *shelf, f *usageFeature, left bool) *ui.Tester {
		t.Helper()
		a.settings.AIUsage.QuotaLeft = left
		view := ui.NewTester(a.view, int(usageWideSheetW), sheetH)
		view.SetLocale("zh-Hans")
		view.SetScale(2)
		view.Frame()
		view.Frame()
		saveTestPNG(t, outDir, name, view)
		return view
	}

	a, f, _ := threeCardShelf(t, now, openCodeGoMonthly(now, 37, 52, 40))
	save("usage-opencode-month-left.png", a, f, true)
	save("usage-opencode-month-used.png", a, f, false)

	lowA, lowF, _ := threeCardShelf(t, now, openCodeGoMonthly(now, 22, 68, 93))
	save("usage-opencode-month-low.png", lowA, lowF, true)

	allEight := []aiusage.Tool{
		aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM, aiusage.ToolDeepSeek,
		aiusage.ToolCursor, aiusage.ToolKimi, aiusage.ToolOpencode, aiusage.ToolCommandCode,
	}
	ca, cf := makeV1170Shelf(t, "zh-Hans", allEight, now)
	storeQuota(cf, openCodeGoMonthly(now, 37, 52, 40))
	cview := ui.NewTester(ca.view, int(usageWideSheetW), sheetH)
	cview.SetLocale("zh-Hans")
	cview.SetScale(2)
	ca.settings.AIUsage.QuotaLeft = true
	cview.Frame()
	cview.Frame()
	saveTestPNG(t, outDir, "usage-opencode-month-compact.png", cview)

	// The tools page's 1 × 1 AI 用量 card follows the same least window:
	// the low month turns its outer arc red.
	toolA, toolF := makeV1170Shelf(t, "zh-Hans", []aiusage.Tool{aiusage.ToolOpencode}, now)
	storeQuota(toolF, openCodeGoMonthly(now, 22, 68, 93))
	toolA.settings.AIUsage.QuotaLeft = true
	tview := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Size(96, 96).Background(ui.RGB(10, 10, 12)).Children(func() {
			card := ui.Column(c).Size(96, 96)
			toolA.toolUsageBody(c, card, 1, cardPanel)
		})
	}, 96, 96)
	tview.SetScale(2)
	tview.Frame()
	tview.Frame()
	saveTestPNG(t, outDir, "usage-opencode-month-tool-card.png", tview)

	// Two-window plans must keep both coloured rings and their legend.
	p0A, _, _ := threeCardShelf(t, now, openCodeGoMonthly(now, 37, 52, 40))
	p0A.settings.AIUsage.QuotaLeft = true
	p0 := ui.NewTester(p0A.view, int(usageWideSheetW), sheetH)
	p0.SetLocale("zh-Hans")
	p0.SetScale(2)
	p0.Frame()
	p0.Frame()
	if rect, ok := p0.Find("Codex"); ok {
		p0.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
		p0.Frame()
		p0.Frame()
	}
	for _, want := range []string{"每周 · 外圈", "5 小时 · 内圈"} {
		if !p0.HasText(want) {
			t.Fatalf("two-window hover missing %q; texts=%v", want, p0.Texts())
		}
	}
	saveTestPNG(t, outDir, "usage-two-window-hover.png", p0)

	// Every plan that reports a monthly window must show it: four cards in
	// the standard grid, then five in the compact layout.
	multiTools := []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolKimi, aiusage.ToolCursor, aiusage.ToolCodex}
	ma, mf := makeV1170Shelf(t, "zh-Hans", multiTools, now)
	storeQuota(mf, openCodeGoMonthly(now, 37, 52, 40))
	storeQuota(mf, kimiThreeCycles(now))
	storeQuota(mf, cursorMonthly(now))
	storeQuota(mf, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 83, Length: 5 * time.Hour, ResetsAt: now.Add(32 * time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(75 * time.Hour)},
		},
	})
	ma.settings.AIUsage.QuotaLeft = true
	mview := ui.NewTester(ma.view, int(usageWideSheetW), sheetH)
	mview.SetLocale("zh-Hans")
	mview.SetScale(2)
	mview.Frame()
	mview.Frame()
	if !mview.HasText("本月") {
		t.Fatalf("multi-plan standard grid lost the month rows; texts=%v", mview.Texts())
	}
	saveTestPNG(t, outDir, "usage-monthly-multi-standard.png", mview)

	// A monthly outer ring names 本月, never 本周.
	if rect, ok := mview.Find("Cursor"); ok {
		mview.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
		mview.Frame()
		mview.Frame()
	}
	if !mview.HasText("本月") {
		t.Fatalf("monthly outer hover lost its legend; texts=%v", mview.Texts())
	}
	if mview.HasText("每周 · 外圈") {
		t.Fatal("monthly outer ring was labelled weekly")
	}
	saveTestPNG(t, outDir, "usage-monthly-outer-hover.png", mview)

	fiveTools := append(slices.Clone(multiTools), aiusage.ToolClaude)
	fa, ff := makeV1170Shelf(t, "zh-Hans", fiveTools, now)
	storeQuota(ff, openCodeGoMonthly(now, 37, 52, 40))
	storeQuota(ff, kimiThreeCycles(now))
	storeQuota(ff, cursorMonthly(now))
	storeQuota(ff, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 83, Length: 5 * time.Hour, ResetsAt: now.Add(32 * time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(75 * time.Hour)},
		},
	})
	storeQuota(ff, aiusage.Quota{
		Tool: aiusage.ToolClaude, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 45, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 31*time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
	})
	fa.settings.AIUsage.QuotaLeft = true
	fview := ui.NewTester(fa.view, int(usageWideSheetW), sheetH)
	fview.SetLocale("zh-Hans")
	fview.SetScale(2)
	fview.Frame()
	fview.Frame()
	saveTestPNG(t, outDir, "usage-monthly-multi-compact.png", fview)

	// Hover the OpenCode Go card for the 300pt detail card.
	a2, _, _ := threeCardShelf(t, now, openCodeGoMonthly(now, 37, 52, 40))
	a2.settings.AIUsage.QuotaLeft = true
	v := ui.NewTester(a2.view, int(usageWideSheetW), sheetH)
	v.SetLocale("zh-Hans")
	v.SetScale(2)
	v.Frame()
	v.Frame()
	rect, ok := v.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing OpenCode Go card for the hover shot")
	}
	v.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	v.Frame()
	v.Frame()
	saveTestPNG(t, outDir, "usage-opencode-month-hover.png", v)
}
