//go:build darwin

package main

// OpenCode Go's monthly allowance must show beside 5 hours and the week on
// the standard card, the compact row and the hover detail — in both the
// used and remaining modes. These tests cover the shape and the text; the
// evidence screenshot test renders the pixels.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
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
