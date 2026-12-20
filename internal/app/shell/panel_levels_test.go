//go:build darwin

package shell

// Level geometry and navigation: the island opens first, a page icon opens
// the sheet, and Esc / outside clicks / the shortcut close it in the
// documented order. Every page must fit the fixed 396 × 174 content box
// without clipped or wrapped text.

import (
	"context"
	"errors"
	"fmt"
	apptools "rakko/internal/app/tools"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appfileops "rakko/internal/app/fileops"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/internal/textfit"
)

// levelRakko is a headless rakko on the overview with a little of both
// stores so every page has content.
func levelRakko(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.AddText("托盘里一条"); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		if err := s.AddClipText(fmt.Sprintf("剪贴板内容 %d · 一段足够长的文字", i), "com.example.Source"); err != nil {
			t.Fatal(err)
		}
	}
	a := &rakko{
		store: s, dataDir: t.TempDir(), level: 1, settings: settings.Default(),
		appNames: map[string]string{},
	}
	return a, newRealTester(a.view, float32(sheetW), float32(panelTestH))
}

// TestSearchBarOpensFirstAndCapsuleOpensThePage: one click on the notch is
// the search bar; a capsule page button grows the same shell to the page's
// size, and its own button on the page goes back to the bar.
func TestSearchBarOpensFirstAndCapsuleOpensThePage(t *testing.T) {
	a, view := levelRakko(t)
	a.visible = true
	a.invalidatePanelView()
	view.Frame()
	if a.currentLevel() != 1 {
		t.Fatalf("level = %d, want the search bar", a.currentLevel())
	}
	if !view.HasText("搜索") {
		t.Fatalf("the search bar lost its field; texts %v", view.Texts())
	}
	if err := view.Click("托盘"); err != nil {
		t.Fatalf("page button: %v", err)
	}
	if a.currentLevel() != 2 || a.tab != pageTray {
		t.Fatalf("page button: level=%d tab=%s, want the page on the tray", a.currentLevel(), a.tab)
	}
	view.Frame()
	if !view.HasText("托盘里一条") {
		t.Fatalf("the tray page did not draw its item; texts %v", view.Texts())
	}
	// The current page's capsule button goes back to the search bar; the
	// search bar's Esc closes.
	if err := view.Click("托盘"); err != nil {
		t.Fatalf("the current page's button: %v", err)
	}
	if a.currentLevel() != 1 || !a.visible {
		t.Fatalf("the current page's button left level %d visible=%v, want the search bar", a.currentLevel(), a.visible)
	}
	view.Frame()
	view.Key(0, ui.KeyEscape)
	if a.visible {
		t.Fatal("the search bar's Esc did not close the panel")
	}
}

// TestPageTabsCarryNoBackControl: the band carries the page icons, the
// page's own row carries no ‹ and no 「返回」 wording.
func TestPageTabsCarryNoBackControl(t *testing.T) {
	a, view := levelRakko(t)
	a.visible, a.level = true, 2
	for _, id := range []pageID{pageTray, pageClipboard, pageTools} {
		a.setTab(id)
		view.Frame()
		view.Frame()
		for _, text := range view.Texts() {
			if strings.Contains(text, "‹") || strings.Contains(text, "返回") {
				t.Fatalf("%s: the page row still shows a back control %q; texts %v", id, text, view.Texts())
			}
		}
		if _, ok := view.Find("设置"); !ok {
			t.Fatalf("%s: the band lost its settings button", id)
		}
	}
}

// TestOutsideClickAndShortcutCloseFromEitherLevel closes from both sizes.
func TestOutsideClickAndShortcutCloseFromEitherLevel(t *testing.T) {
	a, _ := levelRakko(t)
	for _, level := range []int{1, 2} {
		a.visible, a.level = true, level
		a.mouseDown(false, 0, mygo.Point{X: a.x, Y: 400})
		if a.visible {
			t.Fatalf("level %d: an outside click did not close the panel", level)
		}
		a.toggle()
		if !a.visible || a.currentLevel() != 1 {
			t.Fatalf("level %d: toggle opened level %d visible=%v, want the overview", level, a.currentLevel(), a.visible)
		}
		a.toggle()
		if a.visible {
			t.Fatalf("level %d: toggle did not close", level)
		}
		a.closeAt = time.Time{} // no fade to wait for between cases
	}
}

func TestIncomingDragOpensThePageOnTheTray(t *testing.T) {
	a, view := levelRakko(t)
	t.Setenv("RAKKO_DEBUG_DROP_FILES", "/tmp/a.png,/tmp/b.png")
	a.dragging = true
	a.inBand = true
	a.show(true)
	view.Frame()
	if a.currentLevel() != 2 || a.tab != pageTray {
		t.Fatalf("drag open: level=%d tab=%s, want the page on the tray", a.currentLevel(), a.tab)
	}
	if !view.HasText("放入托盘") || !view.HasText("投放") {
		t.Fatalf("the drop zone is missing; texts %v", view.Texts())
	}
}

func TestClipboardShortcutOpensThePageOnSearch(t *testing.T) {
	a, view := levelRakko(t)
	a.openClipboardSearch()
	view.Frame()
	if a.currentLevel() != 2 || a.tab != pageClipboard || !a.focusMode {
		t.Fatalf("⌃⌥V: level=%d tab=%s focus=%v", a.currentLevel(), a.tab, a.focusMode)
	}
	if !view.Focused(searchLabel) {
		t.Fatal("⌃⌥V did not focus the search field")
	}
}

// fitSink installs the measuring seams' sink for one page audit: panelLabel,
// panelLines and the home pages' textfit.FitText all report through textfit.Issue.
// drain returns the notes collected since the last call.
func fitSink(t *testing.T) (drain func() []string) {
	t.Helper()
	old := textfit.Issue
	var notes []string
	textfit.Issue = func(s string) { notes = append(notes, s) }
	t.Cleanup(func() { textfit.Issue = old })
	return func() []string {
		out := notes
		notes = nil
		return out
	}
}

// pageRows are the three rows a sheet page draws in: the menu-bar row, the
// back row (返回行 — audited like any other row, not skipped) and the 396 ×
// 174 content box. A text outside all three has escaped its parent.
func pageRows(top int) []ui.Rect { return pageRowsAt(sheetW, sheetH, top) }

// pageRowsAt is pageRows for a page whose shell is w × h: the tools page
// hugs its cards, so its rows move and grow with the packing.
func pageRowsAt(w, h float32, top int) []ui.Rect {
	inner := w - 2*sheetPadX
	content := h - bandH - bodyGap - padBottom - pageActionH - actionsGap
	return []ui.Rect{
		{X: 0, Y: float32(top), W: w, H: bandH},
		{X: sheetPadX, Y: float32(top + bandH), W: inner, H: pageActionH},
		{X: sheetPadX, Y: float32(top + bandH + pageActionH + actionsGap), W: inner, H: content},
		// The page capsule hangs under the shell: its buttons are labels of
		// this frame too, on their own glass row.
		{X: 0, Y: float32(top) + h + navGap, W: w, H: navH},
	}
}

// assertPageFits is the page audit. It fails when
//   - a label's words do not fit the box the layout gave them: panelLabel
//     and panelLines measure every label at its own font (the same
//     MeasureText call the home pages' textfit.FitText makes) and report one that
//     needs more width than its box or more height than its lines spell, so
//     an ellipsis can no longer be how a label passes;
//   - a text — the back row's own included — is drawn outside its parent
//     row: the menu-bar band, the back row or the content box (the rows a
//     sheet page is made of), not merely outside the content box;
//   - a measured label is taller than one line of its own font size.
//
// notes are the seam's reports for this frame. top is where the sheet
// starts inside the window (sheetTop). The tester answers one box per
// distinct text, so a row that carries its words as its own label is
// audited through those words' measurement rather than through the row's
// box; text drawn with a raw ui.Text (files outside panel.go and
// usage_page.go) has no measurement to report and is checked by the rows
// above only.
func assertPageFits(t *testing.T, view *ui.Tester, page string, notes []string, top int) {
	t.Helper()
	assertPageFitsRows(t, view, page, notes, pageRows(top), nil)
}

// assertPageFitsRows is assertPageFits for a page whose rows are not the
// sheet's (the tools page's box follows its cards). skip names controls
// that live over the shell rather than in a page row; callers that skip
// them must audit their bounds against the shell themselves.
func assertPageFitsRows(t *testing.T, view *ui.Tester, page string, notes []string, rows []ui.Rect, skip map[string]bool) {
	t.Helper()
	for _, note := range notes {
		t.Errorf("%s: %s", page, note)
	}
	seen := map[string]bool{}
	access := view.AccessAll()
	for _, text := range view.Texts() {
		if seen[text] || skip[text] {
			continue
		}
		seen[text] = true
		r, ok := shownTextRect(view, access, text)
		if !ok || r.W <= 0 || r.H <= 0 {
			continue
		}
		inside := false
		for _, row := range rows {
			if r.X >= row.X-0.5 && r.X+r.W <= row.X+row.W+0.5 &&
				r.Y >= row.Y-0.5 && r.Y+r.H <= row.Y+row.H+0.5 {
				inside = true
				break
			}
		}
		if !inside {
			t.Errorf("%s: text %q at %+v leaves its row (rows %v)", page, text, r, rows)
			continue
		}
		// One line at the text's own font size: the seam recorded the
		// height the words need, so a second line is caught whatever page
		// font grew it. User content is drawn SingleLine and ellipsizes
		// instead of wrapping. A measured label is checked through its own
		// box: Tester.Find answers the first node carrying the text, which
		// can be the 24pt pill or the 30pt row around the label.
		height := r.H
		if b, ok := labelBox(text); ok {
			height = b.H
		}
		if lh, ok := textfit.LineHeight(text); ok && height > lh*1.5 {
			t.Errorf("%s: text %q is %.1fpt tall for a %.1fpt line: it wrapped", page, text, height, lh)
		}
	}
}

func TestEveryPageFitsTheContentBox(t *testing.T) {
	a, view := levelRakko(t)
	a.visible, a.level = true, 2
	drain := fitSink(t)
	for _, id := range []pageID{pageTray, pageClipboard} {
		a.setTab(id)
		view.Frame()
		drain() // the first frame has no boxes to measure yet
		view.Frame()
		assertPageFits(t, view, string(id), drain(), a.sheetTop())
	}
	// The tools page hugs its cards, so every state is audited at the box
	// that state asks for (editing's + tile can add a column; the wider
	// grid can add a row).
	a.setTab(pageTools)
	p := a.toolsPage()
	for _, state := range []struct {
		name    string
		editing bool
	}{
		{"tools", false},
		{"tools-edit", true},
	} {
		p.EditingMode = state.editing
		tv := toolsTester(a)
		tv.Frame()
		drain()
		tv.Frame()
		// The state must really be on screen, or the audit proves nothing.
		want := "工具"
		if state.editing {
			want = "完成"
		}
		if !tv.HasText(want) {
			t.Fatalf("%s: the page did not draw its state (%q missing); texts %v", state.name, want, tv.Texts())
		}
		rows := pageRowsAt(a.pageShellW(), a.pageShellH(), a.sheetTop())
		for i := range rows {
			rows[i].X += earR // the shell sits in the tester's ear margin
		}
		var skip map[string]bool
		if state.editing {
			// The card library is a full-width band over the shell's
			// bottom edge, outside the clipped page content.
			rows = append(rows, ui.Rect{X: earR, Y: a.pageShellH() - apptools.LibraryH, W: a.pageShellW(), H: apptools.LibraryH})
			// The editing chrome is drawn over the whole shell: the ⊖
			// badge sits nine points outside each card's corner. Audit it
			// against the shell instead of the clipped page rows.
			remove, resize := a.appLoc().Remove(), a.appLoc().ToolsResize()
			skip = map[string]bool{remove: true, resize: true}
			shell := ui.Rect{X: earR, Y: 0, W: a.pageShellW(), H: a.pageShellH()}
			for _, label := range []string{remove, resize} {
				r, ok := tv.Find(label)
				if !ok {
					continue
				}
				if r.X < shell.X-0.5 || r.X+r.W > shell.X+shell.W+0.5 || r.Y < shell.Y-0.5 || r.Y+r.H > shell.Y+shell.H+0.5 {
					t.Errorf("%s: chrome control %q at %+v escapes the shell %v", state.name, label, r, shell)
				}
			}
		}
		assertPageFitsRows(t, tv, state.name, drain(), rows, skip)
	}
	p.EditingMode = false
}

// firstScanProbe reports 37/100 and then waits, so the page draws the
// widest progress line while the scan is genuinely in flight.
type firstScanProbe struct {
	started chan struct{}
	release chan struct{}
}

func (p *firstScanProbe) Scan(_ context.Context, report func(int64, int64)) error {
	report(37, 100)
	close(p.started)
	<-p.release
	return nil
}

func (p *firstScanProbe) Summary(r aiusage.Range, _ time.Time) aiusage.Summary {
	return aiusage.Summary{Range: r}
}

func (p *firstScanProbe) UnreadableTools() []aiusage.Tool { return nil }

// usageStates draws the AI 用量 page in the states the local panel and the
// quota cards can be in, and each one must fit: every range, both login
// failures, a quota answer that only failed to arrive, the first scan and a
// local read error.
func TestUsagePageStatesFitTheContentBox(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	summary := func(r aiusage.Range) aiusage.Summary {
		return aiusage.Summary{
			Range:   r,
			Total:   aiusage.Totals{Input: 8_400_000, Output: 1_100_000, CacheRead: 5_200_000, CacheWrite: 90_000, Requests: 412, Unpriced: 7, Cost: 3.72},
			ByTool:  map[aiusage.Tool]aiusage.Totals{aiusage.ToolClaude: {Requests: 260, Cost: 2.4}, aiusage.ToolCodex: {Requests: 152, Cost: 1.32}},
			Buckets: []aiusage.Bucket{{Start: now, Tokens: map[aiusage.Tool]int64{aiusage.ToolOmp: 1_000_000, aiusage.ToolClaude: 400_000}}},
		}
	}
	build := func(t *testing.T, mutate func(*usageShellFixture), after func(*usageShellFixture)) (*ui.Tester, int, []string) {
		t.Helper()
		drain := fitSink(t)
		fx := newUsageShell(t, true)
		fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
		fx.claude.q = okQuota(aiusage.ToolClaude, "Pro", now)
		fx.scan.summaries = map[aiusage.Range]aiusage.Summary{}
		for _, r := range []aiusage.Range{aiusage.RangeToday, aiusage.Range7d, aiusage.Range30d, aiusage.RangeAll} {
			fx.scan.summaries[r] = summary(r)
		}
		// The page must be the visible one before the tick: gotLocal drops
		// a summary published while another page is current (and the old
		// version of this test ticked before switching, so the KPI grid
		// and the chart were never drawn).
		fx.a.level, fx.a.visible, fx.a.tab = 2, true, pageUsage
		if mutate != nil {
			mutate(fx)
		}
		if fx.cleanup != nil {
			t.Cleanup(fx.cleanup)
		}
		fx.f.Tick(now)
		if fx.wait != nil {
			fx.wait(t)
		}
		fx.view.Frame()
		if after != nil {
			after(fx)
			fx.a.invalidatePanelView()
			fx.view.Frame()
		}
		drain()
		fx.view.Frame()
		return fx.view, fx.a.sheetTop(), drain()
	}
	for _, tc := range []struct {
		name   string
		kpi    bool
		mutate func(*usageShellFixture)
		after  func(*usageShellFixture)
	}{
		{"today", true, nil, nil},
		{"7 days", true, func(fx *usageShellFixture) { fx.f.SelectRange(aiusage.Range7d) }, nil},
		{"30 days", true, func(fx *usageShellFixture) { fx.f.SelectRange(aiusage.Range30d) }, nil},
		{"all", true, func(fx *usageShellFixture) { fx.f.SelectRange(aiusage.RangeAll) }, nil},
		{"not logged in", false, func(fx *usageShellFixture) {
			fx.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now}
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now}
		}, nil},
		{"claude signed out", false, func(fx *usageShellFixture) {
			fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn,
				FetchedAt: now}
		}, nil},
		{"claude sign-in waiting", false, func(fx *usageShellFixture) {
			fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now}
		}, func(fx *usageShellFixture) {
			fx.queuedWork()
			if err := fx.view.Click("登录"); err != nil {
				t.Fatalf("sign-in button: %v", err)
			}
		}},
		{"claude sign-in failed", false, func(fx *usageShellFixture) {
			fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now}
			fx.loginErr = errors.New("login failed")
		}, func(fx *usageShellFixture) {
			if err := fx.view.Click("登录"); err != nil {
				t.Fatalf("sign-in button: %v", err)
			}
			if !fx.view.HasText(fx.a.appLoc().UsageClaudeLoginFailed()) {
				t.Fatalf("the failed sign-in is not on the card; texts=%v", fx.view.Texts())
			}
			// The error toast lives on the shell capsule, outside the
			// page's rows; this case measures the card, not the capsule.
			fx.a.status = ""
		}},
		{"expired", false, func(fx *usageShellFixture) {
			fx.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaExpired, FetchedAt: now}
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaExpired, FetchedAt: now}
		}, nil},
		{"quota unavailable", false, func(fx *usageShellFixture) {
			fx.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaFailed, Err: "dial tcp: no route to host", FetchedAt: now}
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaRateLimited, RetryAfter: time.Minute, FetchedAt: now}
		}, nil},
		{"limit reached", false, func(fx *usageShellFixture) {
			fx.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaLimitReached, FetchedAt: now}
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaLimitReached,
				LimitResetsAt: now.Add(2*time.Hour + 7*time.Minute), FetchedAt: now}
		}, nil},
		{"first scan", false, func(fx *usageShellFixture) {
			// 37/100 makes the percentage text as wide as it gets; the
			// scan stays in flight until the assertion is done.
			probe := &firstScanProbe{started: make(chan struct{}), release: make(chan struct{})}
			workDone := make(chan struct{})
			var closeOnce sync.Once
			fx.scanner = probe
			fx.queueMain = true
			fx.work = func(fn func()) {
				go func() {
					fn()
					closeOnce.Do(func() { close(workDone) })
				}()
			}
			fx.wait = func(t *testing.T) {
				select {
				case <-probe.started:
				case <-time.After(2 * time.Second):
					t.Fatal("the first scan never reported progress")
				}
				fx.drainMain()
			}
			fx.cleanup = func() {
				close(probe.release)
				<-workDone
				fx.drainMain()
			}
		}, nil},
		{"local read failed", false, func(fx *usageShellFixture) {
			fx.scan.err = errors.New("permission denied")
		}, nil},
		{"full windows", true, func(fx *usageShellFixture) {
			// 100% left is the widest a row gets; both readings must fit.
			for i := range fx.codex.q.Windows {
				fx.codex.q.Windows[i].UsedPct = 0
			}
			fx.a.settings.AIUsage.QuotaLeft = true
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view, top, notes := build(t, tc.mutate, tc.after)
			assertPageFits(t, view, "usage/"+tc.name, notes, top)
			// The metric cells are the point of the local panel: a state
			// that should show numbers must draw them, not the scan card.
			if tc.kpi {
				for _, want := range []string{"Token", "请求", "费用", "缓存命中"} {
					if !view.HasText(want) {
						t.Fatalf("%s: the metric cell %q is missing; texts %v", tc.name, want, view.Texts())
					}
				}
				if !view.HasText("本机用量") {
					t.Fatalf("%s: the local panel header is missing", tc.name)
				}
			}
		})
	}
}

func TestUsageHoverDetailStaysInsideTheContentBox(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	drain := fitSink(t)
	fx := newUsageShell(t, true)
	fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
	fx.claude.q = okQuota(aiusage.ToolClaude, "Pro", now)
	fx.a.level, fx.a.visible, fx.a.tab = 2, true, pageUsage
	fx.f.Tick(now)
	fx.view.Frame()
	card, _ := fx.view.Find("Codex")
	fx.view.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}) // over the first quota card
	fx.view.Frame()
	if !fx.view.HasText("比均匀用量") {
		t.Fatalf("the hover detail did not appear; texts %v", fx.view.Texts())
	}
	drain()
	fx.view.Frame()
	assertPageFits(t, fx.view, "usage-hover", drain(), fx.a.sheetTop())
}

func TestDragOverTheIslandOpensTheSheet(t *testing.T) {
	a, view := levelRakko(t)
	t.Setenv("RAKKO_DEBUG_DROP_FILES", "/tmp/a.png")
	a.visible, a.level = true, 1
	a.dragging = true
	a.invalidatePanelView()
	view.Frame()
	if a.currentLevel() != 2 || a.tab != pageTray {
		t.Fatalf("island drag: level=%d tab=%s, want the sheet on the tray", a.currentLevel(), a.tab)
	}
	if !view.HasText("放入托盘") {
		t.Fatalf("the drop zone is missing; texts %v", view.Texts())
	}
}

func TestActivityChipActionsStillWork(t *testing.T) {
	t.Run("converter cancel", func(t *testing.T) {
		a := &rakko{level: 2}
		a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now().Add(-time.Second), "", 1, 3, false)
		a.modules = []module{fileopsModule{host: a}}
		view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
		view.Frame()
		if !view.HasText("正在转成 JPEG · 2/3") {
			t.Fatalf("the converter chip lost its progress tooltip; texts %v", view.Texts())
		}
		if err := view.Click("正在转成 JPEG · 2/3"); err != nil {
			t.Fatalf("tap the chip: %v", err)
		}
		view.Frame()
		if err := view.Click("取消转换"); err != nil {
			t.Fatalf("the chip did not reveal 取消: %v", err)
		}
		if !a.fileops.JobCanceledForTest() {
			t.Fatal("取消 did not cancel the job")
		}
	})
	t.Run("awake stop", func(t *testing.T) {
		p := newFakePower()
		m := newAwakeStub(p)
		m.Start(time.Now(), 30*time.Minute)
		a := &rakko{level: 2}
		a.modules = []module{awakeModule{m}}
		view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
		view.Frame()
		if !view.HasText("保持唤醒") {
			t.Fatalf("the awake chip is missing; texts %v", view.Texts())
		}
		if err := view.Click("保持唤醒"); err != nil {
			t.Fatalf("tap the chip: %v", err)
		}
		if m.Active() || p.held() != 0 {
			t.Fatal("tapping the chip did not stop the keep-awake hold")
		}
	})
}

// The page capsule under the search bar carries every page, then settings
// and collapse: one button each, side by side on the capsule's row.
func TestCapsuleHoldsEveryPageAndTheCommands(t *testing.T) {
	fx := newUsageShell(t, true)
	a := fx.a
	a.level, a.visible = 1, true
	a.registerPage(&fakePage{on: true}) // a sixth page: the capsule keeps six
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	navTop := float32(a.sheetTop() + homeShellH + navGap)
	prev := ui.Rect{}
	for _, label := range []string{"托盘", "剪贴板", "工具", "AI 用量", "假页面", "设置", "收起"} {
		r, ok := view.Find(label)
		if !ok {
			t.Fatalf("the capsule lost the %q button; texts %v", label, view.Texts())
		}
		if r.Y < navTop-0.5 || r.Y+r.H > navTop+navH+0.5 {
			t.Fatalf("the %q button left the capsule: %+v", label, r)
		}
		if prev.W > 0 && r.X < prev.X+prev.W-0.5 {
			t.Fatalf("the %q button overlaps the one before it: %+v then %+v", label, prev, r)
		}
		prev = r
	}
}

func TestTwoActivityChipsFitTheRightEar(t *testing.T) {
	a := &rakko{level: 2, notchW: 180, notchH: 32, topInset: 32, settings: settings.Default()}
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{Playing: true, Title: "夜曲", Artist: "周杰伦"}))
	p := newFakePower()
	awake := newAwakeStub(p)
	awake.Start(time.Now(), 30*time.Minute)
	a.modules = []module{nowPlayingModule{a.playerWidget()}, awakeModule{awake}}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	music, ok := view.Find("夜曲")
	if !ok {
		t.Fatalf("the now-playing chip is missing; texts %v", view.Texts())
	}
	hold, ok := view.Find("保持唤醒")
	if !ok {
		t.Fatalf("the awake chip is missing; texts %v", view.Texts())
	}
	// The band's right ear ends at the panel's right padding; the housing
	// splits it on the left.
	housingRight := float32(sheetW-sheetPadX) - (float32(sheetW)-float32(180+12))/2
	if music.X < housingRight-0.5 || hold.X+hold.W > sheetW-sheetPadX+0.5 {
		t.Fatalf("chips %+v and %+v do not fit the right ear", music, hold)
	}
	if music.Y+music.H > bandH+0.5 || hold.Y+hold.H > bandH+0.5 {
		t.Fatalf("chips %+v and %+v left the band", music, hold)
	}
}

func TestMusicAndCancelChipsFitTheRightEar(t *testing.T) {
	a := &rakko{level: 2, notchW: 180, notchH: 32, topInset: 32, settings: settings.Default()}
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{Playing: true, Title: "夜曲"}))
	a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now().Add(-time.Second), "", 1, 3, false)
	a.fileops.SetCancelOpenForTest(true)
	a.modules = []module{nowPlayingModule{a.playerWidget()}, fileopsModule{host: a}}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	music, ok := view.Find("夜曲")
	if !ok {
		t.Fatalf("the now-playing chip is missing; texts %v", view.Texts())
	}
	cancel, ok := view.Find("取消转换")
	if !ok {
		t.Fatalf("the cancel state is missing; texts %v", view.Texts())
	}
	housingRight := float32(sheetW-sheetPadX) - (float32(sheetW)-float32(180+12))/2
	if music.X < housingRight-0.5 || cancel.X+cancel.W > sheetW-sheetPadX+0.5 {
		t.Fatalf("chips %+v and %+v do not fit the right ear", music, cancel)
	}
}

func TestLevelSpringsBetweenTheTwoSizes(t *testing.T) {
	a := motionWindow()
	a.level, a.visible, a.jumpLevel = 1, true, true
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	for range 60 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.w < homeShellW-0.5 || a.fx.w > homeShellW+1 || a.fx.h < homeShellH-0.5 || a.fx.h > homeShellH+1 {
		t.Fatalf("island shell = %.1f×%.1f, want %d×%d", a.fx.w, a.fx.h, homeShellW, homeShellH)
	}
	a.setLevel(2)
	for i := range 80 {
		view.Frame()
		f := a.desiredFrame()
		if f.Width < int(a.fx.w+0.5)+2*earR-1 || f.Height < int(a.fx.h+0.5) {
			t.Fatalf("frame %d cuts the growing shell %.1f×%.1f", i, a.fx.w, a.fx.h)
		}
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.w < sheetW-0.5 || a.fx.h < sheetH-0.5 {
		t.Fatalf("sheet shell = %.1f×%.1f, want %d×%d", a.fx.w, a.fx.h, sheetW, sheetH)
	}
	a.setLevel(1)
	for range 80 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.w > homeShellW+1 || a.fx.h > homeShellH+1 {
		t.Fatalf("back to island: shell %.1f×%.1f", a.fx.w, a.fx.h)
	}
}

// A plan with per-model weekly windows lists them in the hover detail; the
// compact rows must still fit the 396 × 174 content box.
func TestUsageScopedHoverDetailStaysInsideTheContentBox(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	drain := fitSink(t)
	fx := newUsageShell(t, true)
	fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
	q := okQuota(aiusage.ToolClaude, "Pro", now)
	q.Windows = append(q.Windows,
		aiusage.Window{Name: "7 days · Opus", Model: "opus", UsedPct: 37, Length: 7 * 24 * time.Hour},
		aiusage.Window{Name: "7 days · Sonnet", Model: "sonnet", UsedPct: 2, Length: 7 * 24 * time.Hour})
	fx.claude.q = q
	fx.a.level, fx.a.visible, fx.a.tab = 2, true, pageUsage
	fx.f.Tick(now)
	fx.view.Frame()
	card, _ := fx.view.Find("Claude Code")
	fx.view.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}) // Claude's card
	fx.view.Frame()
	if !fx.view.HasText("每周 · Opus") {
		t.Fatalf("the scoped windows are missing from the hover detail; texts %v", fx.view.Texts())
	}
	drain()
	fx.view.Frame()
	assertPageFits(t, fx.view, "usage-hover-scoped", drain(), fx.a.sheetTop())
}
