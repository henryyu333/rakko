//go:build darwin

package usage

// OpenCode Go's monthly allowance must show beside 5 hours and the week on
// the standard card, the compact row and the hover detail — in both the
// used and remaining modes. These tests cover the shape and the text; the
// evidence screenshot test renders the pixels.

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/settings"
	"rakko/internal/theme"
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

func storeQuota(f *Feature, q aiusage.Quota) {
	st := f.quotaState(q.Tool)
	st.latest = q
	st.good = q
}

// monthlyPage builds a usage page showing cards with every quota tool the
// fixture needs a fetcher for.
func monthlyPage(t *testing.T, cards []aiusage.Tool, now time.Time) (*fixtureHost, *Feature) {
	t.Helper()
	cfg := settings.Default()
	cfg.Language = "zh-Hans"
	cfg.AIUsage.Enabled = true
	raw := make([]string, len(cards))
	for i, c := range cards {
		raw[i] = string(c)
	}
	cfg.AIUsage.QuotaCards = &raw
	h := &fixtureHost{dataDir: t.TempDir(), level: 2, page: PageID, visible: true, window: true,
		locale: "zh-Hans", settings: cfg}
	noop := func(_ context.Context) aiusage.Quota { return aiusage.Quota{} }
	f := NewWithSeams(h, Deps{
		FetchCodex:  noop,
		FetchClaude: noop,
		FetchMore: map[aiusage.Tool]func(context.Context) aiusage.Quota{
			aiusage.ToolGLM:         noop,
			aiusage.ToolDeepSeek:    noop,
			aiusage.ToolCursor:      noop,
			aiusage.ToolKimi:        noop,
			aiusage.ToolOpencode:    noop,
			aiusage.ToolCommandCode: noop,
		},
		NewScanner: func() Scanner { return balanceFakeScanner{} },
		Pace:       fakePace,
		Now:        func() time.Time { return now },
		GoWork:     func(fn func()) { fn() },
	}, testSeams(h, func(fn func()) { fn() }))
	h.view = func() { f.Body(false, false) }
	return h, f
}

// monthlyView is a tester the page's own width asks for: the wide sheet
// when more than two cards are on.
func monthlyView(h *fixtureHost) *ui.Tester {
	w := float32(theme.SheetW)
	if len(h.settings.AIUsage.SelectedQuotaTools()) > 2 {
		w = WideSheetW
	}
	view := ui.NewTester(h.view, float32(int(w)), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	return view
}

func threeCardPage(t *testing.T, now time.Time, openCode aiusage.Quota) (*fixtureHost, *Feature, *ui.Tester) {
	t.Helper()
	h, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolCodex, aiusage.ToolClaude}, now)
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
	return h, f, monthlyView(h)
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
	if !monthlyWindow(ws[2]) || monthlyWindow(ws[1]) || windowColor(ws[2]) != MonthlyColor {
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
	if !monthlyWindow(*week) || windowColor(*week) != MonthlyColor {
		t.Fatalf("month-only outer window = %+v, want the monthly colour", *week)
	}
}

func TestSingleMonthCardShowsMonth(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	h, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolCursor}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCursor, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	})
	h.settings.AIUsage.QuotaLeft = true
	view := monthlyView(h)
	for _, want := range []string{"本月", "60% 剩余", "12-07"} {
		if !view.HasText(want) {
			t.Fatalf("single-month card missing %q; texts=%v", want, view.Texts())
		}
	}
}

func TestFiveHourPlusMonthCardShowsMonth(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	h, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolOpencode}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolOpencode, Plan: "Go", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 37, Length: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
			{Name: "Month", UsedPct: 40, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
		},
	})
	h.settings.AIUsage.QuotaLeft = true
	view := monthlyView(h)
	for _, want := range []string{"5 小时", "本月", "63% 剩余", "60% 剩余"} {
		if !view.HasText(want) {
			t.Fatalf("5h+month card missing %q; texts=%v", want, view.Texts())
		}
	}
	rect, ok := view.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing 5h+month card")
	}
	view.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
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
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	h, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolCodex}, now)
	storeQuota(f, okQuota(aiusage.ToolCodex, "Plus", now))
	view := monthlyView(h)
	rect, ok := view.Find("Codex")
	if !ok {
		t.Fatal("missing Codex card")
	}
	view.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
	view.Frame()
	view.Frame()
	for _, want := range []string{"每周 · 外圈", "5 小时 · 内圈"} {
		if !view.HasText(want) {
			t.Fatalf("2-window hover missing legend %q; texts=%v", want, view.Texts())
		}
	}
	// Both windows must still reach the ring selector; the regression
	// replaced them with a three-cycle answer that is nil for two windows.
	five, week, _, three := quotaRingWindows(okQuota(aiusage.ToolCodex, "Plus", now).Windows)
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
			h, f, view := threeCardPage(t, now, openCodeGoMonthly(now, 37, 52, 40))
			h.settings.AIUsage.QuotaLeft = tc.left
			f.SettingsChanged()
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
	h, f := monthlyPage(t, allEight, now)
	storeQuota(f, openCodeGoMonthly(now, 37, 52, 40))
	h.settings.AIUsage.QuotaLeft = true
	view := monthlyView(h)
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
	h, f, view := threeCardPage(t, now, openCodeGoMonthly(now, 22, 68, 93))
	h.settings.AIUsage.QuotaLeft = true
	f.SettingsChanged()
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
	h, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now)
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 5, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 30, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	view := monthlyView(h)
	if !view.HasText("节奏正常") {
		t.Fatalf("2-window card lost its pace line; texts=%v", view.Texts())
	}
	if view.HasText("本月") {
		t.Fatal("a 2-window card grew a month row")
	}
}

func TestOpenCodeGoMonthlyHoverDetailLegendAndRows(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	h, f, view := threeCardPage(t, now, openCodeGoMonthly(now, 37, 52, 40))
	h.settings.AIUsage.QuotaLeft = true
	f.SettingsChanged()
	view.Frame()
	rect, ok := view.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing OpenCode Go card")
	}
	view.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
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
	_, f := monthlyPage(t, []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolCodex}, now)
	storeQuota(f, openCodeGoMonthly(now, 22, 68, 93)) // month 7% left
	storeQuota(f, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 20, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	five, week, month, tool, ok := f.LeastWindow()
	if !ok || tool != aiusage.ToolOpencode || five == nil || week == nil || month == nil {
		t.Fatalf("least window = %+v %+v %+v %q %v; want OpenCode Go's three cycles", five, week, month, tool, ok)
	}
	if month.LeftPct() != 7 || month.LeftPct() >= five.LeftPct() {
		t.Fatalf("least window month left = %.0f, five left = %.0f", month.LeftPct(), five.LeftPct())
	}

	// A 2-window plan keeps the old 5-hour pick.
	_, f2 := monthlyPage(t, []aiusage.Tool{aiusage.ToolCodex}, now)
	storeQuota(f2, aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
			{Name: "7 days", UsedPct: 90, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
		},
	})
	five2, week2, month2, tool2, ok2 := f2.LeastWindow()
	if !ok2 || tool2 != aiusage.ToolCodex || five2 == nil || five2.UsedPct != 20 || month2 != nil || week2 == nil {
		t.Fatalf("2-window least = %+v %+v %+v %q %v", five2, week2, month2, tool2, ok2)
	}
}

// TestV1192OpenCodeMonthlyEvidence writes the rendered evidence: the
// standard card in both modes and the low-month warning, the 5–8 card
// compact grid and the hover detail. Set RAKKO_SHOTS to write them.
func TestV1192OpenCodeMonthlyEvidence(t *testing.T) {
	outDir := usageEvidenceDir(t, "Rakko-v1192-clip-usage")
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	save := func(name string, h *fixtureHost) *ui.Tester {
		t.Helper()
		view := monthlyView(h)
		view.SetScale(2)
		view.Frame()
		view.Frame()
		if outDir != "" {
			saveTestPNG(t, outDir, name, view)
		}
		return view
	}

	h, f, _ := threeCardPage(t, now, openCodeGoMonthly(now, 37, 52, 40))
	h.settings.AIUsage.QuotaLeft = true
	f.SettingsChanged()
	save("usage-opencode-month-left.png", h)
	h.settings.AIUsage.QuotaLeft = false
	f.SettingsChanged()
	save("usage-opencode-month-used.png", h)

	lowH, lowF, _ := threeCardPage(t, now, openCodeGoMonthly(now, 22, 68, 93))
	lowH.settings.AIUsage.QuotaLeft = true
	lowF.SettingsChanged()
	save("usage-opencode-month-low.png", lowH)

	allEight := []aiusage.Tool{
		aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM, aiusage.ToolDeepSeek,
		aiusage.ToolCursor, aiusage.ToolKimi, aiusage.ToolOpencode, aiusage.ToolCommandCode,
	}
	ca, cf := monthlyPage(t, allEight, now)
	storeQuota(cf, openCodeGoMonthly(now, 37, 52, 40))
	ca.settings.AIUsage.QuotaLeft = true
	cf.SettingsChanged()
	save("usage-opencode-month-compact.png", ca)

	// Two-window plans must keep both coloured rings and their legend.
	p0H, p0F, p0 := threeCardPage(t, now, openCodeGoMonthly(now, 37, 52, 40))
	p0H.settings.AIUsage.QuotaLeft = true
	p0F.SettingsChanged()
	p0.SetScale(2)
	p0.Frame()
	p0.Frame()
	if rect, ok := p0.Find("Codex"); ok {
		p0.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
		p0.Frame()
		p0.Frame()
	}
	for _, want := range []string{"每周 · 外圈", "5 小时 · 内圈"} {
		if !p0.HasText(want) {
			t.Fatalf("two-window hover missing %q; texts=%v", want, p0.Texts())
		}
	}
	if outDir != "" {
		saveTestPNG(t, outDir, "usage-two-window-hover.png", p0)
	}

	// Every plan that reports a monthly window must show it: four cards in
	// the standard grid, then five in the compact layout.
	multiTools := []aiusage.Tool{aiusage.ToolOpencode, aiusage.ToolKimi, aiusage.ToolCursor, aiusage.ToolCodex}
	ma, mf := monthlyPage(t, multiTools, now)
	storeQuota(mf, openCodeGoMonthly(now, 37, 52, 40))
	storeQuota(mf, kimiThreeCycles(now))
	storeQuota(mf, cursorMonthly(now))
	storeQuota(mf, okQuota(aiusage.ToolCodex, "Plus", now))
	ma.settings.AIUsage.QuotaLeft = true
	mview := save("usage-monthly-multi-standard.png", ma)
	if !mview.HasText("本月") {
		t.Fatalf("multi-plan standard grid lost the month rows; texts=%v", mview.Texts())
	}
	if rect, ok := mview.Find("Cursor"); ok {
		mview.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
		mview.Frame()
		mview.Frame()
	}
	if !mview.HasText("本月") {
		t.Fatalf("monthly outer hover lost its legend; texts=%v", mview.Texts())
	}
	if mview.HasText("每周 · 外圈") {
		t.Fatal("monthly outer ring was labelled weekly")
	}
	if outDir != "" {
		saveTestPNG(t, outDir, "usage-monthly-outer-hover.png", mview)
	}

	fiveTools := append(slices.Clone(multiTools), aiusage.ToolClaude)
	fa, ff := monthlyPage(t, fiveTools, now)
	storeQuota(ff, openCodeGoMonthly(now, 37, 52, 40))
	storeQuota(ff, kimiThreeCycles(now))
	storeQuota(ff, cursorMonthly(now))
	storeQuota(ff, okQuota(aiusage.ToolCodex, "Plus", now))
	storeQuota(ff, aiusage.Quota{
		Tool: aiusage.ToolClaude, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 45, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 31*time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
	})
	fa.settings.AIUsage.QuotaLeft = true
	save("usage-monthly-multi-compact.png", fa)

	// Hover the OpenCode Go card for the 300pt detail card.
	a2, _, v := threeCardPage(t, now, openCodeGoMonthly(now, 37, 52, 40))
	a2.settings.AIUsage.QuotaLeft = true
	v.SetScale(2)
	v.Frame()
	v.Frame()
	rect, ok := v.Find("OpenCode Go")
	if !ok {
		t.Fatal("missing OpenCode Go card for the hover shot")
	}
	v.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
	v.Frame()
	v.Frame()
	if outDir != "" {
		saveTestPNG(t, outDir, "usage-opencode-month-hover.png", v)
	}
}
