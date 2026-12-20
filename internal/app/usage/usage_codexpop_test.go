//go:build darwin

package usage

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"rakko/internal/aiusage"
	"rakko/internal/settings"
	"rakko/internal/theme"
)

type popFakeScanner struct{}

func (popFakeScanner) Scan(context.Context, func(int64, int64)) error { return nil }
func (popFakeScanner) Summary(r aiusage.Range, _ time.Time) aiusage.Summary {
	return aiusage.Summary{Range: r}
}
func (popFakeScanner) UnreadableTools() []aiusage.Tool { return nil }

// makeCodexPopFixture builds the two-or-more card page at a fixed time with
// the readings these hover tests move between.
func makeCodexPopFixture(t *testing.T, lang string, cards []aiusage.Tool, now time.Time) (*fixtureHost, *Feature) {
	t.Helper()
	cfg := settings.Default()
	cfg.Language = lang
	cfg.AIUsage.Enabled = true
	raw := make([]string, len(cards))
	for i, c := range cards {
		raw[i] = string(c)
	}
	cfg.AIUsage.QuotaCards = &raw
	h := &fixtureHost{dataDir: t.TempDir(), level: 2, page: PageID, visible: true, window: true,
		locale: lang, settings: cfg}
	noop := func(context.Context) aiusage.Quota { return aiusage.Quota{} }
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
		NewScanner: func() Scanner { return popFakeScanner{} },
		Pace:       fakePace,
		Now:        func() time.Time { return now },
		GoWork:     func(fn func()) { fn() },
	}, testSeams(h, func(fn func()) { fn() }))
	h.view = func() { f.Body(false, false) }

	codex := aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 55, Length: 5 * time.Hour, ResetsAt: now.Add(2 * time.Hour)},
			{Name: "7 days", UsedPct: 40, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
		ResetCredits: &aiusage.ResetCredits{
			Count:     2,
			SoonestAt: time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local),
			FirstID:   "cr-1",
		},
	}
	claude := aiusage.Quota{
		Tool: aiusage.ToolClaude, Plan: "Pro", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{
			{Name: "5 hours", UsedPct: 45, Length: 5 * time.Hour, ResetsAt: now.Add(4*time.Hour + 31*time.Minute)},
			{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
		},
	}
	for _, q := range []aiusage.Quota{codex, claude} {
		f.quotaState(q.Tool).latest = q
		f.quotaState(q.Tool).good = q
	}
	return h, f
}

// slideTo moves the pointer from (x0,y0) to (x1,y1) in small steps, rendering
// a frame at each so the hover state machine sees every intermediate position.
func slideTo(view *ui.Tester, x0, y0, x1, y1 float32) {
	const steps = 40
	for i := 1; i <= steps; i++ {
		k := float32(i) / steps
		view.MoveTo(ui.Point{X: x0 + (x1-x0)*k, Y: y0 + (y1-y0)*k})
		view.Frame()
	}
	view.Frame()
}

func stubCodexReset(f *Feature) {
	f.deps.UseCodexReset = func(context.Context) (aiusage.ResetOutcome, error) {
		return aiusage.ResetOutcome{Code: "reset", Windows: 2}, nil
	}
}

func center(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

func TestCodexPopTwoCardUseButtonReachable(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	cards := []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}
	a, f := makeCodexPopFixture(t, "zh-Hans", cards, now)
	stubCodexReset(f)
	view := ui.NewTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	if view.HasText("使用") || !view.HasText("重置卡 2") {
		t.Fatalf("unhovered: want reset line without button; texts=%v", view.Texts())
	}
	codex, ok := view.Find("Codex")
	if !ok {
		t.Fatal("missing Codex card")
	}
	cx, cy := center(codex)
	view.MoveTo(ui.Point{X: cx, Y: cy})
	view.Frame()
	view.Frame()
	btn, ok := view.Find("使用")
	if !ok {
		t.Fatalf("hover popover has no 使用 button; texts=%v", view.Texts())
	}
	bx, by := center(btn)
	if bx <= LeftW {
		t.Fatalf("button x=%.0f should lie beyond the left column (%d)", bx, LeftW)
	}
	slideTo(view, cx, cy, bx, by)
	if f.hoverTool != aiusage.ToolCodex || !view.HasText("使用") {
		t.Fatalf("popover closed while moving to the button; hover=%q", f.hoverTool)
	}
	if err := view.Click("使用"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !f.codexResetConfirm {
		t.Fatal("expected confirmation dialog")
	}
}

func TestCodexPopTwoCardLeavesCleanly(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	cards := []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}
	a, f := makeCodexPopFixture(t, "zh-Hans", cards, now)
	stubCodexReset(f)
	view := ui.NewTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.Frame()
	codex, _ := view.Find("Codex")
	claude, ok := view.Find("Claude Code")
	if !ok {
		t.Fatal("missing Claude card")
	}
	cx, cy := center(codex)
	view.MoveTo(ui.Point{X: cx, Y: cy})
	view.Frame()
	view.Frame()
	btn, _ := view.Find("使用")
	bx, by := center(btn)
	slideTo(view, cx, cy, bx, by)

	// Out to the empty right side: the popover closes.
	slideTo(view, bx, by, theme.SheetW-4, by)
	if view.HasText("使用") || f.hoverTool != "" {
		t.Fatalf("popover stuck after leaving to the right; hover=%q", f.hoverTool)
	}

	// Back onto the Codex card and its button: the popover reopens and holds.
	slideTo(view, theme.SheetW-4, by, cx, cy)
	slideTo(view, cx, cy, bx, by)
	if !view.HasText("使用") {
		t.Fatal("popover did not reopen")
	}
	// The popover covers the Claude card, so Claude is reached by leaving
	// the popover first, then entering the card from the side.
	slideTo(view, bx, by, theme.SheetW-4, by)
	clx, cly := center(claude)
	slideTo(view, theme.SheetW-4, by, theme.SheetW-4, cly)
	slideTo(view, theme.SheetW-4, cly, clx, cly)
	if f.hoverTool != aiusage.ToolClaude || view.HasText("使用") {
		t.Fatalf("want Claude popover, got hover=%q", f.hoverTool)
	}
}

func TestCodexPopWideCrossesColumnGap(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	for _, n := range []int{4, 8} {
		all := []aiusage.Tool{
			aiusage.ToolCodex, aiusage.ToolClaude, aiusage.ToolGLM, aiusage.ToolDeepSeek,
			aiusage.ToolCursor, aiusage.ToolKimi, aiusage.ToolOpencode, aiusage.ToolCommandCode,
		}
		a, f := makeCodexPopFixture(t, "zh-Hans", all[:n], now)
		stubCodexReset(f)
		view := ui.NewTester(a.view, float32(int(WideSheetW)), float32(theme.SheetH))
		view.SetLocale("zh-Hans")
		view.MoveTo(ui.Point{X: WideSheetW - 4, Y: theme.SheetH - 4})
		view.Frame()
		if view.HasText("使用") {
			t.Fatalf("%d cards: unhovered shows 使用", n)
		}
		codex, ok := view.Find("Codex")
		if !ok {
			t.Fatalf("%d cards: missing Codex", n)
		}
		cx, cy := center(codex)
		view.MoveTo(ui.Point{X: cx, Y: cy})
		view.Frame()
		view.Frame()
		btn, ok := view.Find("使用")
		if !ok {
			t.Fatalf("%d cards: no 使用 in popover", n)
		}
		bx, by := center(btn)
		if bx <= LeftW {
			t.Fatalf("%d cards: popover should sit in the right column, button x=%.0f", n, bx)
		}
		// Slow sweep straight across the old 6pt seam.
		slideTo(view, cx, cy, bx, cy)
		slideTo(view, bx, cy, bx, by)
		if f.hoverTool != aiusage.ToolCodex || !view.HasText("使用") {
			t.Fatalf("%d cards: popover dropped crossing the seam; hover=%q", n, f.hoverTool)
		}
		if err := view.Click("使用"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		if !f.codexResetConfirm {
			t.Fatalf("%d cards: expected confirmation dialog", n)
		}
	}
}

func TestCodexPopTwoCardScreenshots(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	a, _ := makeCodexPopFixture(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now)
	view := ui.NewTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	dir := t.TempDir()
	view.SetScale(2)
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	view.Frame()
	saveTestPNG(t, dir, "two-normal.png", view)
	codex, _ := view.Find("Codex")
	cx, cy := center(codex)
	view.MoveTo(ui.Point{X: cx, Y: cy})
	view.Frame()
	view.Frame()
	saveTestPNG(t, dir, "two-hover-codex.png", view)
}

// A single pointer step out of the usage page clears the hover detail:
// the root's OnHover(false) covers the move even when no OnPointerMove
// reaches the cards.
func TestCodexPopClearsOnSingleStepLeave(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	a, f := makeCodexPopFixture(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now)
	stubCodexReset(f)
	view := ui.NewTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	codex, ok := view.Find("Codex")
	if !ok {
		t.Fatal("missing Codex card")
	}
	cx, cy := center(codex)
	view.MoveTo(ui.Point{X: cx, Y: cy})
	view.Frame()
	view.Frame()
	if f.hoverTool != aiusage.ToolCodex || !view.HasText("使用") {
		t.Fatalf("hover did not open the detail: hover=%q", f.hoverTool)
	}
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	if f.hoverTool != "" {
		t.Fatalf("hover=%q after leaving the root", f.hoverTool)
	}
	if view.HasText("使用") {
		t.Fatalf("detail stayed after leaving the root; texts=%v", view.Texts())
	}
}

// While Claude sign-in waits, the hover detail must not paint the stale
// "未登录" message over the card's own waiting message.
func TestClaudeSignInWaitHidesStaleNotLoggedInDetail(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	a, f := makeCodexPopFixture(t, "zh-Hans", []aiusage.Tool{aiusage.ToolCodex, aiusage.ToolClaude}, now)
	f.quotaState(aiusage.ToolClaude).latest = aiusage.Quota{
		Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now,
	}
	f.claudeLogin = usageClaudeLogin{busy: true, cancel: func() {}}
	f.bumpView()
	view := ui.NewTester(a.view, float32(theme.SheetW), float32(theme.SheetH))
	view.SetLocale("zh-Hans")
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	view.Frame()
	claude, ok := view.Find("Claude Code")
	if !ok {
		t.Fatal("missing Claude card")
	}
	cx, cy := center(claude)
	view.MoveTo(ui.Point{X: cx, Y: cy})
	view.Frame()
	view.Frame()
	if !view.HasText("在浏览器中完成登录…") || !view.HasText("取消") {
		t.Fatalf("waiting state missing; texts=%v", view.Texts())
	}
	if view.HasText("未登录") {
		t.Fatalf("stale not-signed-in detail covers the waiting card; texts=%v", view.Texts())
	}
	if f.hoverTool != aiusage.ToolClaude {
		t.Fatalf("hover=%q, want the Claude card under the pointer", f.hoverTool)
	}
	// Leaving clears the hover while the waiting message stays on the card.
	view.MoveTo(ui.Point{X: theme.SheetW - 4, Y: theme.SheetH - 4})
	view.Frame()
	if f.hoverTool != "" {
		t.Fatalf("hover=%q after leaving the root", f.hoverTool)
	}
	if !view.HasText("在浏览器中完成登录…") {
		t.Fatalf("leaving dropped the card's waiting message; texts=%v", view.Texts())
	}
}
