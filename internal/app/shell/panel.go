package shell

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	apptray "rakko/internal/app/tray"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/selection"
	"rakko/internal/store"
	"rakko/internal/textfit"
	"rakko/internal/theme"
)

var (
	// 收进托盘：U 形托盘 + 向下箭头（空状态、探头「松开放入 / 放回」、拖放篮）。
	rakkoSymbol = symbol(`<path d="M4.5 11v4.5A4.5 4.5 0 0 0 9 20h6a4.5 4.5 0 0 0 4.5-4.5V11"/><path d="M12 3.5v10m-3.5-3.5 3.5 3.5 3.5-3.5"/>`)
	textSymbol  = icons.Text
	fileSymbol  = symbol(`<path d="M14 3H6v18h12V7zM14 3v5h4M9 12h6M9 16h6"/>`)
	closeSymbol = icons.Close
	// 图钉：置顶标记（网格角标与列表行尾），填充的竖向 pin。
	pinSymbol = icons.Pin
	pinFill   = icons.PinFilled
	// 页面图标在一级岛与二级返回行；全局按钮（设置、收起）在菜单栏行；清空在返回行。
	trayNavSymbol   = symbol(`<path d="M4 13h4.5l1.5 2.5h4l1.5-2.5H20"/><path d="M5.5 6h13L20 13v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-5z"/>`)
	clipNavSymbol   = symbol(`<rect x="6" y="4.5" width="12" height="16" rx="2"/><path d="M9.5 4.5h5v2.5h-5zM9 11h6M9 14.5h6"/>`)
	trashSymbol     = symbol(`<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>`)
	gearSymbol      = symbol(`<path d="M10.49 5.27L10.72 2.69A9.4 9.4 0 0 1 13.28 2.69L13.51 5.27A6.9 6.9 0 0 1 17.08 7.33L19.43 6.24A9.4 9.4 0 0 1 20.7 8.45L18.58 9.94A6.9 6.9 0 0 1 18.58 14.06L20.7 15.55A9.4 9.4 0 0 1 19.43 17.76L17.08 16.67A6.9 6.9 0 0 1 13.51 18.73L13.28 21.31A9.4 9.4 0 0 1 10.72 21.31L10.49 18.73A6.9 6.9 0 0 1 6.92 16.67L4.57 17.76A9.4 9.4 0 0 1 3.3 15.55L5.42 14.06A6.9 6.9 0 0 1 5.42 9.94L3.3 8.45A9.4 9.4 0 0 1 4.57 6.24L6.92 7.33A6.9 6.9 0 0 1 10.49 5.27Z"/><circle cx="12" cy="12" r="2.8"/>`)
	chevronUpSymbol = icons.ChevronUp
	chevronDownSym  = icons.ChevronDown
	searchSymbol    = symbol(`<circle cx="11" cy="11" r="7"/><path d="M20 20l-4-4"/>`)
)

// The expanded panel's pages are registered in pages.go (pageID,
// panelPage); tray and clipboard are the built-in pages, further pages
// register themselves in ear order.

// symbol is the panel's line glyph; the definition lives in internal/icons
// so the feature packages draw the same shapes. The names here stay until
// the shell's own files move out in the last batches.
func symbol(paths string) *ui.SVG {
	return icons.Symbol(paths)
}

// symbolWidth is symbol with a custom stroke width (the peek chevron uses
// the mock's heavier 2.2).
func symbolWidth(paths string, w float64) *ui.SVG {
	return icons.SymbolWidth(paths, w)
}

// fillSymbol is symbol for solid glyphs (pin badge, transport controls):
// the path fills with currentColor instead of stroking it.
func fillSymbol(paths string) *ui.SVG {
	return icons.FillSymbol(paths)
}

// The palette and every other design token live in theme.go.

// panelTheme keeps the frame dark with the design's single accent: the
// default theme would take the user's accent color and a light appearance
// for scrollbars, focus rings and the search caret.
var panelTheme = func() *ui.Theme {
	t := ui.DarkTheme()
	t.Accent = accent
	t.AccentHover = accent.Alpha(0.8)
	t.AccentPressed = accent.Alpha(0.65)
	t.Selection = accent.Alpha(0.35)
	t.Focus = accent.Alpha(0.6)
	t.Background = s.Transparent
	// Tooltips (the ear icons' names) take Inverse/InverseText, which
	// otherwise fall back to Text on Background — ink on transparent, a
	// blank white tip. A raised dark chip reads on the black panel.
	t.Inverse = s.Hex("#2C2C2E")
	t.InverseText = ink
	t.FontSize = 13
	t.Scrollbar = s.RGBA(255, 255, 255, 0.20)
	t.ScrollbarWidth = 3
	return t
}()

// panelLabel is the panel's label text: everything that is not user
// content — page names, counts, buttons, units, states. It draws one line,
// because single-line text never wraps, and while a test measures it
// (textfit.Issue, the same seam and the same MeasureText call the home pages'
// textfit.FitText uses) it reports the labels whose words do not fit: the natural
// width must fit the box the layout gave the element, so a label can no
// longer pass by ending in an ellipsis. key may be nil; it is the
// element's c.Key identity. Production pays one nil check.
func panelLabel(key any, text string, size float32, weight int) ui.Element {
	var t ui.Element
	if key != nil {
		t = ui.Text(text).Key(key)
	} else {
		t = ui.Text(text)
	}
	attrs := []s.Attr{s.SingleLine(true), s.FontSize(size)}
	if weight != 0 {
		attrs = append(attrs, s.FontWeight(weight))
	}
	t.Style(attrs...)
	if textfit.Issue != nil {
		el := t
		ui.AfterFrame(func() {
			b := el.Bounds()
			if b.W <= 0 {
				return
			}
			c := ui.Current()
			l := c.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight))), 0)
			textfit.RememberLineHeight(text, l.Height)
			noteBox(text, b)
			if l.Width > b.W+0.5 {
				textfit.Issue(fmt.Sprintf("%q needs %.1fpt, box is %.1fpt (size %g): the label is cut",
					text, l.Width, b.W, size))
			}
			if b.H > l.Height*1.5 {
				textfit.Issue(fmt.Sprintf("%q is %.1fpt tall for a %.1fpt line (size %g): the label wrapped",
					text, b.H, l.Height, size))
			}
		})
	}
	return t
}

// labelBoxes is the box each measured label drew itself in, by text —
// filled only while a test measures. The page audit needs it because
// Tester.Find answers the first node carrying the text, which can be the
// 24pt pill or the 30pt row around the label rather than the label.
var labelBoxes = map[string]ui.Rect{}

// noteBox remembers the box a measured label drew in. Tests only.
func noteBox(text string, r ui.Rect) {
	if r.W > 0 && r.H > 0 {
		labelBoxes[text] = r
	}
}

// labelBox returns the box a label last drew in, when a measuring test
// recorded it.
func labelBox(text string) (ui.Rect, bool) {
	r, ok := labelBoxes[text]
	return r, ok
}

// 展开面板有两种尺寸（design/explore/notch-v3.html）：点刘海长出 520 × 76
// 的搜索条（32 菜单栏行 + 44 输入行，有查询时加宽到 560，结果面板另画在
// 它下方），点下方页面胶囊进页面 440 × 250（32 顶栏、6 间距、200 页面区、
// 12 底边；页面区自己再分 22 动作行 + 4 间距 + 416 × 174 内容）。
const (
	homeShellW, homeShellH = homeW, bandH + homeBarH
	sheetW, sheetH         = theme.SheetW, theme.SheetH
	contentW, contentH     = 416, 174
	pageBodyH              = 200

	bandH          = 32 // 顶栏那一行
	sheetPadX      = padX
	sheetPadBottom = padBottom
	contentGap     = bodyGap
	sheetRadius    = rPage
	tileRadius     = rTile

	bandBtn        = 22 // 顶栏行的按钮
	bandIcon       = 22 // 顶栏的页面图标
	bandIconGlyph  = 14
	bandIconGap    = 2
	pageActionH    = theme.PageActionH // 页面动作行
	pageActionsGap = theme.PageActionGap
	chipH          = 22 // 活动小胶囊
	chipMax        = 2  // 左耳最多两个

	menuBarMinH  = 24 // 无刘海屏的菜单栏高
	headerTopGap = 8  // 键盘搜索时：菜单栏下沿到面板顶边

	gridCols    = 5 // 托盘网格列数
	clipRowGap  = 0 // 行紧挨着，同原型 .cl
	clipSearchW = 150
	clipSearchH = 22
	// tabMaxPages is how many page icons the band carries; the current
	// page always has a seat (a sixth page replaces the last one while it
	// is current).
	tabMaxPages = 5

	toastLife = durToast     // 状态胶囊的展示时长
	toastFade = durToastFade // 淡出时长
	// earR 是壳顶边左右各伸出的耳角半径；窗口宽度必须包含两侧耳角，
	// 任何一帧耳角都是完整圆弧（desiredFrame 据此加宽）。
	earR = 12
)

// Page switch: the page being left fades out over the first tabOutShare of
// the switch while the arriving page starts its fade-in at tabInShare,
// drifting tabShift points in from its icon's side, all in tabAnimation
// (240ms). The two phases overlap, so no frame of a switch shows neither
// page (the old 35% + 65% split hit zero on both sides at 84ms).
const (
	tabShift    = 8
	tabOutShare = 0.5
	// tabInShare is where the arriving page starts to rise. It sits inside
	// the fade-out: the leaving page is still partly drawn there.
	tabInShare = 0.35
	// pageWarmOpacity is above the painter's 0.001 cull and far below what
	// an eye can see: the incoming page (and a page being warmed) is drawn
	// this faintly so its glyph atlas, pictures and text layouts are ready
	// before it shows at full strength.
	pageWarmOpacity = 0.006
)

// pageMotion is how far the current page switch has run and which side the
// new page arrives from: the pages sit left to right as their icons do, so
// going right the new page comes from the right.
func (a *rakko) pageMotion(now time.Time) (t, dir float32) {
	t = 1
	switch {
	case a.seam().PageSwitchPhase != nil:
		t = a.seam().PageSwitchPhase(a, now)
	case a.win != nil:
		t = a.tabPhase(now)
	}
	dir = 1
	if a.pageIndex(a.tab) < a.pageIndex(a.tabFrom) {
		dir = -1
	}
	return t, dir
}

// switchOpacities answers the two pages' opacities at t of the switch: the
// page being left and the page arriving. The fade-in starts before the
// fade-out ends, so out and in are never both zero — a switch has no blank
// frame. Pure; unit-tested.
func switchOpacities(t float32) (out, in float32) {
	t = min(max(t, 0), 1)
	out = 1 - ui.EaseIn(min(t/tabOutShare, 1))
	in = ui.EaseOut(min(max((t-tabInShare)/(1-tabInShare), 0), 1))
	return out, in
}

// tabPhase is how far a page switch has run, 0→1 over tabAnimation; 1 when
// no switch is under way.
func (a *rakko) tabPhase(now time.Time) float32 {
	if a.tabAt.IsZero() {
		return 1
	}
	t := float32(now.Sub(a.tabAt)) / float32(tabAnimation)
	return min(max(t, 0), 1)
}

// closeFade is how long the panel's content fades out after a hide; the
// shell folds on its own 220 ms spring at the same time.
const closeFade = 120 * time.Millisecond

// currentLevel is the panel's drawn level: 1 the island, 2 the sheet. A
// zero value on a headless surface (unit tests) reads as the sheet, which
// is the content those tests inspect; a live window always starts at the
// island.
func (a *rakko) currentLevel() int {
	if a.level >= 2 {
		return 2
	}
	if a.level == 0 && a.win == nil {
		return 2
	}
	return 1
}

// sheetTop is where the drawn shell starts inside the window: flush with
// the screen's top edge, the search bar included — it grows out of the
// notch even while it holds the keyboard (the window then sits below the
// menu bar's level, which draws over the empty black band). An island
// holding the keyboard drops below the menu bar instead.
func (a *rakko) sheetTop() int {
	return a.sheetTopAt(a.focusDropNow())
}

// sheetTopAt is sheetTop with an explicit search drop. The drawn shell
// reads the drop the ease has reached (focusDropNow); the window envelope
// reads the row the keyboard state settles on (sheetTopSettled).
func (a *rakko) sheetTopAt(drop int) int {
	// The island floats below the screen's top edge; the hardware notch
	// path starts at it. A panel that grows upward moves the window's top
	// above the island, so the anchor's local row gains that offset.
	top := a.islandTop
	if a.island {
		top += a.y - a.frameTop()
		top += drop
	}
	return top
}

// sheetTopSettled is where the shell comes to rest at the current keyboard
// state. The native frame is measured with it: the envelope has to hold the
// settled panel for the whole session, not the row the drop eases through.
func (a *rakko) sheetTopSettled() int {
	return a.sheetTopAt(a.focusDropSettled())
}

// focusDrop is how far an island's shell drops below its own top row while
// the window holds the keyboard at the menu bar's level: the search field
// and the pages have to clear the bar the window now sits under. The row it
// must clear is measured on screen from the display's top edge, so an island
// dragged below the menu bar needs no drop at all — it used to drop 33pt of
// its own window's rows whatever row it sat on, which jumped the panel on
// every open and fold (issue #6). Pure; unit-tested.
func focusDrop(dispTop, topInset, anchorTop int) int {
	return max(dispTop+max(topInset, menuBarMinH)+headerTopGap-anchorTop, 0)
}

// focusDropOnScreen is focusDrop measured on this display, drop and all.
func (a *rakko) focusDropOnScreen() int {
	if !a.island {
		// The notch style grows the sheet out of the hardware housing: its
		// band row is the empty strip the menu bar draws over.
		return 0
	}
	return focusDrop(a.dispBounds.Y, a.topInset, a.anchorScreenTop())
}

// focusDropSettled is the drop the current keyboard state settles at, for
// the window envelope.
func (a *rakko) focusDropSettled() int {
	if !a.focusMode {
		return 0
	}
	return a.focusDropOnScreen()
}

// focusDropNow is the drop the shell drawn now takes: focusK eases between
// the two rows (focusDropStep) so no frame moves the shell's top in one
// jump. It reads no focusMode on purpose — the ease is what carries the
// drop back to zero after the keyboard is handed back.
func (a *rakko) focusDropNow() int {
	return int(math.Round(float64(a.focusDropOnScreen()) * float64(a.fx.focusK)))
}

// tabPages are the page icons the band draws: five at most, in the
// registry's order. A navless page (the 每周简报) never takes a seat and a
// non-navless current page is always among them.
func (a *rakko) tabPages() []panelPage {
	// 正在播放 is a detail page: it takes one of the five seats only while
	// it is the page on screen, never in place of an ordinary page.
	enabled := a.enabledPages()
	pages := make([]panelPage, 0, len(enabled))
	for _, p := range enabled {
		if pageHasNavSeat(p) {
			pages = append(pages, p)
		}
	}
	cur := a.currentPage()
	if !pageHasNavSeat(cur) {
		if len(pages) > tabMaxPages {
			return pages[:tabMaxPages]
		}
		return pages
	}
	if len(pages) <= tabMaxPages {
		return pages
	}
	out := pages[:tabMaxPages]
	for _, p := range out {
		if p.id() == cur.id() {
			return out
		}
	}
	out[tabMaxPages-1] = cur
	return out
}

// pageLabel is the page icon's tooltip and accessible name in the
// language of c's window; a page that names itself only through label
// (no pageText) keeps its own wording.
func pageLabel(p panelPage) string {
	if t, ok := p.(pageText); ok {
		return t.labelIn(l10n.Loc())
	}
	return p.label()
}

// pageTitle is the back row's page name in the language of c's window.
func pageTitle(p panelPage) string {
	if t, ok := p.(pageText); ok {
		return t.titleIn(l10n.Loc())
	}
	return p.title()
}

// nextWarmPage queues one page that was never drawn, for the next frame's
// warmPage. It runs from the monitor tick while a page is on screen, so the
// first switch to every other page is as cheap as the ones after it. The
// search bar draws no page block, so nothing warms there.
func (a *rakko) nextWarmPage(now time.Time) {
	if a.win == nil || a.warming != "" || !a.visible || a.currentLevel() != 2 || a.tabPhase(now) < 1 {
		return
	}
	// Never warm while the shell itself is moving: the hidden page's first
	// layout would land in the middle of the open spring.
	if !a.animationStart.IsZero() || !a.closeAt.IsZero() || a.fx.openMoving || a.fx.sizeMoving {
		return
	}
	if a.warmed == nil {
		a.warmed = map[pageID]bool{}
	}
	for _, p := range a.enabledPages() {
		if a.warmed[p.id()] {
			continue
		}
		if p.id() == a.tab {
			// What the user is looking at is warm already.
			a.warmed[p.id()] = true
			continue
		}
		a.warming = p.id()
		a.invalidatePanelView()
		a.win.Invalidate()
		return
	}
}

// sheetFrame stacks a page's own top row, the gap and its content box —
// the current page's, so a transient zone on the tools page fills the
// panel width the page asked for.
func (a *rakko) sheetFrame(back, body func()) {
	p := a.currentPage()
	ui.Column().Key("page-frame").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		back()
		ui.Box().Key("page-gap").Style(s.Height(pageActionsGap))
		ui.Column().Key("page-content").Style(s.Width(pageBoxW(p)), s.Height(pageContentHeight(p)), s.Overflow(s.Clip)).Children(body)
	})
}

// homeTakesNoDrop reports whether the home page is the one on screen: it
// never accepts a dragged file (design: 首页只看此刻，不接收拖入).
func (a *rakko) homeTakesNoDrop() bool {
	return a.visible && a.currentLevel() == 2 && a.currentPage().id() == pageHome
}

// dropFrame is the page frame during a file drag: 投放 and its count in
// the back row, the release hint on the right, the zone in the content.
func (a *rakko) dropFrame(paths []string, class apptray.DropClass) {
	a.sheetFrame(a.dropZoneBar, func() {
		a.trayFeature().DropStage(paths, class)
	})
}

// dropZoneBar is dropFrame's back row: the count follows the live drop
// set and class in place, without remounting the zone or its drop target.
func (a *rakko) dropZoneBar() {
	l := l10n.Loc()
	ui.Row().Key("back-row").Style(s.Height(pageActionH), s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		panelLabel(nil, l.DropTitle(), 11.5, 600).Style(s.TextColor(ink))
		ui.Text(func() string {
			_ = a.panelEpoch.Get()
			_ = a.trayFeature().DropContentRev()
			live := l10n.Loc()
			return apptray.DropCountTextIn(live, len(a.trayFeature().DropFiles()), a.trayFeature().DropClass())
		}).Style(s.SingleLine(true), s.FontSize(10), s.FontWeight(600), s.TextColor(ink3))
		ui.Box().Style(s.Grow(1))
	})
}

// dropBar is a plain back row for the transient drop zone and OCR card.
func (a *rakko) dropBar(name, count, hint string) {
	ui.Row().Key("back-row").Style(s.Height(pageActionH), s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		panelLabel(nil, name, 11.5, 600).Style(s.TextColor(ink))
		if count != "" {
			panelLabel(nil, count, 10, 600).Style(s.TextColor(ink3))
		}
		ui.Box().Style(s.Grow(1))
		if hint != "" {
			panelLabel(nil, hint, 10.5, 600).Style(s.TextColor(ink3))
		}
	})
}

// clockBandSplit picks the countdown for the left ear when both clocks
// run under the notch style: one visible ear cannot hold both readings,
// while the island's continuous pill can. It returns the countdown's
// index in acts, or -1.
func (a *rakko) clockBandSplit(acts []liveActivity) (int, bool) {
	if a.island || a.notchW <= 0 {
		return -1, false
	}
	timerIdx, watch := -1, false
	for i, act := range acts {
		switch act.(type) {
		case timerChip:
			timerIdx = i
		case stopwatchChip:
			watch = true
		}
	}
	return timerIdx, timerIdx >= 0 && watch
}

// liveActivities are the modules with something under way, in module
// order, at most chipMax: the band's right ear has room for two chips.
// The converter's 取消 is registered before the clocks, and the clocks
// before the download and keep-awake widgets, so a running job keeps the
// first slot. While the playing page is on screen its own controls and
// artwork show the track, so the now-playing chip would repeat it; the
// remaining activities move up to fill the slot.
func (a *rakko) liveActivities() []liveActivity {
	var acts []liveActivity
	clocked := false
	onHome := a.tab == pageHome
	for _, m := range a.modules {
		if _, ok := m.(nowPlayingModule); ok && onHome {
			continue
		}
		act, ok := m.(liveActivity)
		if !ok || !act.live() {
			continue
		}
		switch act.(type) {
		case timerChip, stopwatchChip:
			clocked = true
		}
		acts = append(acts, act)
	}
	// While a clock is under way the strip follows the design's order:
	// the converter's 取消, then the countdown, the stopwatch, and only
	// then the other activities. With no clock the module order is left
	// exactly as it was.
	if clocked {
		rank := func(act liveActivity) int {
			switch act.(type) {
			case fileopsModule:
				return 0
			case timerChip:
				return 1
			case stopwatchChip:
				return 2
			}
			return 3
		}
		sort.SliceStable(acts, func(i, j int) bool { return rank(acts[i]) < rank(acts[j]) })
	}
	if len(acts) > chipMax {
		acts = acts[:chipMax]
	}
	return acts
}

// iconButton is one 22pt circular icon button in the band.
func (a *rakko) iconButton(key string, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Width(bandBtn), s.Height(bandBtn), s.Radius(bandBtn/2), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(fill2))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(ink2), s.Hover(s.TextColor(ink)))
	})
	return b
}

// clearable is what a page's 清空 removes: the unpinned rows the page
// shows, so the tray's button leaves the clipboard history alone and the
// other way round. While a search narrows the clipboard list there is
// nothing to clear — emptying only the matches would surprise.
func (a *rakko) clearable(list []store.Item, id pageID) []store.Item {
	if id == pageClipboard && strings.TrimSpace(a.search) != "" {
		return nil
	}
	var gone []store.Item
	for _, it := range list {
		if !it.Pinned {
			gone = append(gone, it)
		}
	}
	return gone
}

// searchField is the clipboard page's search box in the back row: a 150 ×
// 22 fill1 capsule with a magnifier, ink text and an accent caret. Typing
// filters the list as it goes; while the rakko was opened for search the
// box keeps the keyboard focus, so ↑/↓ walk the list and ⏎ pastes (⌘1..⌘9
// paste a numbered row directly, see clipboard_shell.go) without reaching for the
// mouse. Esc clears the search first, then closes the panel outright: the
// ⌃⌥V flow opens straight on the sheet, so there is no island state to back
// out to (see rakko.escape).
func (a *rakko) searchField(live bool) ui.Element {
	placeholder := l10n.Loc().PanelSearch()
	wrap := ui.Row().Key("clip-search").Style(s.Dynamic(func() s.Attr {
		_ = a.panelEpoch.Get()
		attrs := []s.Attr{s.Width(clipSearchW), s.Height(clipSearchH), s.Padding(0, 8, 0, 8), s.Gap(5), s.Align(s.Center), s.Radius(7), s.Background(fill1)}
		if live && a.focusMode {
			attrs = append(attrs, s.BorderWidth(1), s.BorderColor(accent.Alpha(0.55)), s.Background(s.RGBA(255, 255, 255, 0.075)))
		} else {
			attrs = append(attrs, s.BorderWidth(0))
		}
		return s.Of(attrs...)
	}))
	if !live {
		wrap.Children(func() {
			ui.Icon(searchSymbol).Style(s.Width(11), s.Height(11), s.TextColor(ink3))
			ui.Text(func() string {
				_ = a.panelEpoch.Get()
				if a.search != "" {
					return a.search
				}
				return placeholder
			}).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(func() s.Color {
				if a.search != "" {
					return ink
				}
				return ink3
			}()))
		})
		return wrap
	}
	refocus := a.clipSearchRefocus
	a.clipSearchRefocus = false
	searchSig := a.clipSearchSig
	var query *ui.TextInputElement
	wrap.Children(func() {
		ui.Icon(searchSymbol).Style(s.Width(11), s.Height(11), s.TextColor(ink3))
		query = ui.TextInputBase(searchSig)
		query.Placeholder(placeholder)
		query.OnChange(func() {
			a.setClipSearch(searchSig.Peek())
		})
		query.OnTextKey(func(k ui.TextKey) bool {
			switch k.Key {
			case ui.KeyUp:
				a.moveClipSelection(-1)
			case ui.KeyDown:
				a.moveClipSelection(1)
			case ui.KeyEnter:
				a.pasteClipSelection()
			case ui.KeyEscape:
				a.escape()
			default:
				return false
			}
			return true
		})
		query.Key("clip-query").Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(ink), s.CaretColor(accent)).Label(placeholder)
		if refocus {
			query.AutoFocus()
		}
		// The field follows the focus mode even when it was already mounted
		// before the keyboard was handed over (the clipboard hotkey switches
		// tab first and only then takes the keyboard).
		ui.Watch(func() bool {
			_ = a.panelEpoch.Get()
			return a.focusMode
		}, func(on, _ bool) {
			if on && query != nil && a.currentPage().id() == pageClipboard {
				query.AutoFocus()
			}
		})
		if a.win != nil {
			if a.focusMode {
				a.releaseKeys()
			} else if a.visible {
				a.holdKeys()
			}
		}
		ui.Show(func() bool {
			return searchSig.Get() != ""
		}, func() {
			b := ui.ButtonBase().Key("clip-clear").Style(s.Width(15), s.Height(15), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.RGBA(255, 255, 255, 0.14)), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.24)))).Label(l10n.Loc().ClipClearSearch())
			b.Children(func() {
				ui.Icon(closeSymbol).Key("x").Style(s.Width(9), s.Height(9), s.TextColor(ink2), s.Hover(s.TextColor(s.Hex("#FFFFFF"))))
			})
			b.OnClick(func() {
				a.setClipSearch("")
				if query != nil {
					query.Focus()
				}
			})
		})
	})
	return wrap
}

// emptyState is what a page shows when it has no rows: a centered ink3
// icon, a medium ink2 title and an ink3 note line. The page picks the
// contents; this draws the shared layout.
func (a *rakko) emptyState(icon *ui.SVG, title, hint string) ui.Element {
	return ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		// The glyph sits on a 44pt plate of the app's card material, so an
		// empty page reads as a quiet surface rather than a bare line icon.
		plate := ui.Row().Key("empty-plate").Style(s.Width(44), s.Height(44), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.Background(fill1), s.BorderWidth(0.5), s.BorderColor(s.RGBA(255, 255, 255, 0.08)), s.Shadow(s.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.12), Inset: true}))
		plate.Children(func() {
			ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(ink2))
		})
		panelLabel(nil, title, 12.5, 500).Style(s.TextColor(ink2))
		if hint != "" {
			panelLabel(nil, hint, 11, 0).Style(s.TextAlign(s.Center), s.TextColor(ink3))
		}
	})
}

// statusVisible reports whether the panel's status pill has time left now.
func (a *rakko) statusVisible() bool {
	if a.status == "" {
		return false
	}
	c := ui.Current()
	now := c.Now()
	seen := a.statusSeen
	if !a.statusSeenAt.IsZero() {
		seen += now.Sub(a.statusSeenAt)
	}
	until := a.statusUntil
	if until.IsZero() {
		until = now.Add(toastLife - seen)
	}
	return until.Sub(now) > 0
}

// statusRemaining is how long the pill has left; negative once expired.
func (a *rakko) statusRemaining(now time.Time) time.Duration {
	seen := a.statusSeen
	if !a.statusSeenAt.IsZero() {
		seen += now.Sub(a.statusSeenAt)
	}
	until := a.statusUntil
	if until.IsZero() {
		until = now.Add(toastLife - seen)
	}
	return until.Sub(now)
}

// buildStatusToast is the retained status pill: its text and dot follow the
// shell state, its last fragment fades, and its expiry wakes the shell once.
func (a *rakko) buildStatusToast(geom *ui.Memo[panelGeom]) {
	p := ui.Row().Key("pill-status").Style(s.Height(22), s.Padding(0, 12, 0, 12), s.Radius(11), s.Align(s.Center), s.Gap(6), s.Background(fill2)).IgnoreInput(true)
	p.Style(ui.LiveOpacity(func() float32 {
		c := ui.Current()
		rem := a.statusRemaining(c.Now())
		if rem <= 0 {
			return 0
		}
		if rem < toastFade {
			return float32(rem) / float32(toastFade)
		}
		return 1
	}))
	p.Children(func() {
		ui.DynamicOn(func() bool {
			_ = a.panelEpoch.Get()
			return a.statusKind == statusErr
		}, func(isErr bool) {
			if isErr {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(danger))
			}
		})
		ui.Text(func() string {
			_ = a.panelEpoch.Get()
			return a.status
		}).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink))
	})
}

// pill is one bottom-center capsule: 11pt ink2 on fill2, 22pt tall.
func (a *rakko) pill(key, text string, isErr bool) {
	p := ui.Row().Key("pill-"+key).Style(s.Height(22), s.Padding(0, 12, 0, 12), s.Radius(11), s.Align(s.Center), s.Gap(6), s.Background(fill2)).IgnoreInput(true)
	p.Children(func() {
		if isErr {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(danger))
		}
		panelLabel(nil, text, 11, 0).Style(s.TextColor(ink2))
	})
}

// peekView draws the pill under the hardware notch while hovering: the
// now-playing wings while a track is loaded, 「松开放入」 while a drag is
// on, otherwise the small downward chevron. A closed panel with something
// to report draws the status capsule instead (feedback.go). Like the
// wings, the pill's content is laid out at its final size and uncovered
// by the growing shell; the glyphs sit in the band below the hardware
// notch, where the screen has pixels.
func (a *rakko) peekView(shellW, shellH, openK, peekK, shake float32, over, folding bool) {
	c := ui.Current()
	now := c.Now()
	if a.fb.retracting && !a.peeking && !(a.dragging && !a.ownDrag) {
		// The shell is still folding back from the capsule: only the frame
		// moves, as when the panel closes. The hover wings are not drawn
		// over a capsule on its way out.
		return
	}
	// While the peek is folding (peek target 0) the shell keeps showing
	// the content it already had — folding is subtract-only. Re-evaluating
	// live state mid-fold would flash a loaded track's title inside the
	// shrinking shell.
	kind := a.fx.peekKind
	var liveEv liveEvent
	liveOK := false
	if !folding {
		// The queue advances once per drawn frame, so the kind chosen here
		// and the shape peekSize() returns agree.
		if ev, ok := a.liveNow(now, a.liveAllow()); ok {
			liveEv, liveOK = ev, true
		}
		switch {
		case a.petReturningNow():
			// The otter held over the notch: the same pill, stowing it.
			kind = peekPetStow
		case a.pinReturning:
			// A pinned card or the carried otter held over the notch wins
			// over the capsule and the wings: the release reads this same
			// zone, so the affordance must always be the pill it acts on
			// (design §4 松开放回).
			kind = peekReturn
		case a.capsuleUp(now):
			// The completion capsule outranks the wings: a status that is
			// up is what the shell grew for (peekSize and desiredFrame
			// agree), and the wings take the shape back when the toast
			// is done.
			kind = peekCapsule
		case liveOK && liveEv.kind == liveAgentAsk:
			// The permission card is the one thing the countdown's alert
			// yields to; it comes back when the card is answered.
			kind = peekLiveCapsule
		case a.clockAlarmUp(now):
			kind = peekAlarm
		case liveOK:
			// A charging / headphone / download notice covers the wings
			// for its own hold; the persistent download owns them after.
			if liveEv.kind.wings() {
				kind = peekLiveWings
			} else {
				kind = peekLiveCapsule
			}
		case a.dragging && !a.ownDrag:
			// Inside the notch band the drop pill invites the release;
			// outside it only the widened hint shows — never a glyph. A
			// file drag outranks the wings and the app switcher: the same
			// shape peekSize() reports.
			if a.dropHot {
				kind = peekDrop
			} else {
				kind = peekHint
			}
		case a.appsOn():
			kind = peekApps
		case a.downloadWingsUp():
			kind = peekDownload
		case a.timerWingsShown():
			// The countdown's wings outrank a loaded track while
			// hovering: both its sides are the timer.
			kind = peekTimerWings
		case a.sysmonWingsUp() && !a.peeking:
			kind = peekSysmonWings
		case a.playerWidget() != nil && a.playerWidget().ShowsPlayer():
			kind = peekWings
		default:
			kind = peekChevron
		}
		a.fx.peekKind = kind
		if a.seam().PeekKindTrace != nil {
			a.seam().PeekKindTrace(kind)
		}
	}
	switch kind {
	case peekCapsule:
		a.capsuleView(shellW, shellH, openK, peekK, shake, now)
		return
	case peekLiveWings:
		if !liveOK {
			return // the event ended: the fold shows only the shrinking shell
		}
		pw, ph := a.liveShape(liveEv)
		clip := ui.Column().Key("live-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() { a.liveView(pw, ph, peekK, liveEv) })
		return
	case peekLiveCapsule:
		if !liveOK {
			return
		}
		a.liveView(shellW, shellH, peekK, liveEv)
		return
	case peekAlarm:
		if !a.clockAlarmUp(now) {
			return
		}
		pw, ph := a.timerAlarmSize()
		clip := ui.Column().Key("alarm-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() { a.timerAlarmView(pw, ph, peekK) })
		return
	case peekTimerWings:
		if !a.timerWingsShown() {
			return
		}
		pw, ph := a.timerWingsSize()
		clip := ui.Column().Key("timer-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() { a.timerWings(pw, ph, peekK) })
		return
	case peekSysmonWings:
		if !a.sysmonWingsUp() {
			return
		}
		pw, ph := a.sysmonWingsSize()
		clip := ui.Column().Key("sysmon-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() { a.sysmonWings(pw, ph, peekK) })
		return
	case peekDownload:
		if !a.downloadWingsUp() {
			return
		}
		pw, ph := a.downloadShape()
		clip := ui.Column().Key("dl-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() { a.downloadWings(pw, ph, peekK, a.downloadsWidget().Progress()) })
		return
	case peekApps:
		pw, ph := a.appSwitch().Size()
		clip := ui.Column().Key("apps-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0), s.Translate(a.appSwitchOffset(), 0))
		clip.Children(func() { a.appSwitch().Draw(pw, ph, peekK) })
		// The popover lives outside the shell's clip: it hangs under the
		// wings (or above them on an island near the work area's bottom).
		a.appSwitch().Popover(ph)
		return
	case peekWings:
		if a.playerWidget() != nil {
			pw, ph := a.wingsSize()
			// The shell hangs from sheetTop inside the window (the island
			// floats below the top edge); its content starts there too.
			clip := ui.Column().Key("peek-clip").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0))
			drew := false
			clip.Children(func() { drew = a.playerWidget().PeekWings(pw, ph, peekK) })
			if drew {
				return
			}
		}
		// The wings' content is gone mid-fold (track ended): fold the
		// shell silently rather than swapping in another glyph.
		return
	case peekHint:
		// The drag hint draws nothing inside the shell: it only widens,
		// band-height, never a glyph below the notch.
		return
	}
	baseW, notchH := a.anchorSize()
	pw, ph := a.peekSize()
	if folding {
		// Folding keeps the content kind frozen but lays it out at the
		// shrinking shell's size: the frozen drop-pill size (a.fx.peekW/H)
		// would center the words below the clipping shell mid-fold, while
		// the live peekSize() answer (a loaded track's wings) pushes
		// them outside even sooner.
		pw, ph = shellW, shellH
	} else if kind == peekDrop || kind == peekReturn || kind == peekPetStow {
		// Guarantee the drop/return pill never lays out inside a shorter
		// hover or hint box even if a caller reaches peekView mid-change.
		pw = max(pw, baseW+dropPillExtraW)
		ph = max(ph, notchH+dropPillBody)
	}
	// 内容从壳顶内侧开始：刘海样式空出刘海那一条，灵动岛空出胶囊本身
	// 的高度，文字落在它下面长出的那一截。
	l := l10n.Loc()
	pill := ui.Column().Key("peek").Style(s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0)).Label(l.PanelExpand())
	pill.Children(func() {
		ui.Column().Key("peek-body").Style(s.Width(pw), s.Height(ph), s.Opacity(min(max(peekK, 0), 1))).Children(func() {
			ui.Box().Key("peek-notch").Style(s.Height(notchH))
			band := ui.Row().Key("peek-band").Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Gap(6))
			band.Children(func() {
				if kind == peekDrop {
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l.DropRelease(), 12, 600).Style(s.TextColor(ink))
				} else if kind == peekReturn {
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l.DropReturn(), 12, 600).Style(s.TextColor(ink))
				} else if kind == peekPetStow {
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l10n.OSText(l.DropStowPet(), l.DropStowPetWin()), 12, 600).Style(s.TextColor(ink))
				} else {
					ui.Icon(chevronDownSym).Style(s.Width(12), s.Height(12), s.TextColor(ink2))
				}
			})
			// 收起态探头胶囊只有下箭头：整块胶囊的点击仍是展开搜索。
			// 应用切换的入口只剩展开面板的导航胶囊。
		})
	})
	pill.OnClick(func() {
		a.show(false)
	})
}

// capsuleView draws the completion capsule: the 16pt status dot over the
// toast's words, hung below the notch band. The capsule's outline is the
// shell path itself — the same black the hardware draws — so nothing here
// paints a second shape, a border, or a glow; the status colour stays
// inside the shell as the dot, which breathes while a job runs. The
// content is clipped to the shell while it grows.
func (a *rakko) capsuleView(shellW, shellH, _ /* openK */, peekK, shake float32, now time.Time) {
	c := ui.Current(
	// The first drawn frame starts the capsule's clock: a status posted while
	// the panel was still closing is held for its full span from here.
	)
	f := &a.fb

	f.arm(now)

	cw, ch := a.capsuleSize()
	col := f.color()
	textW := cw - fbDot - fbGap - 2*fbPadX
	boxAttrs := []s.Attr{s.Width(shellW), s.Height(shellH), s.Align(s.Center), s.Margin(float32(a.sheetTop()), 0, 0, 0)}
	if shake != 0 {
		boxAttrs = append(boxAttrs, s.Translate(shake, 0))
	}
	box := ui.Column().Key("fb-capsule").Style(boxAttrs...).Label(l10n.Loc().PanelExpandText(f.text))
	box.Children(func() {
		// Everything inside the capsule is clipped to the shell actually
		// drawn this frame: the sliver grows out of the notch and uncovers
		// the words the same way the panel's shell uncovers its content.
		clip := ui.Column().Key("fb-clip").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(shellW), s.Height(shellH), s.Overflow(s.Clip), s.Justify(s.End), s.Align(s.Center)).PassThrough(true)
		clip.Children(func() {
			// 刘海的提示条长在刘海下沿那 22pt 的带里；灵动岛是一颗 36
			// 高的完整胶囊，文字垂直居中。
			rowH, justify := float32(fbBody), s.End
			if a.island {
				rowH, justify = ch, s.Center
			}
			body := ui.Column().Key("fb-body").Style(s.Width(cw), s.Height(ch), s.Justify(justify), s.Opacity(min(max(peekK, 0), 1)))
			body.Children(func() {
				ui.Row().Key("fb-msg").Style(s.Height(rowH), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(fbGap)).Children(func() {
					dot := ui.Row().Key("fb-dot").Style(s.Width(fbDot), s.Height(fbDot), s.Radius(fbDot/2), s.Background(col), s.Align(s.Center), s.Justify(s.Center))
					if f.live {
						// A running job has no verdict yet: the dot
						// breathes instead of a light the hardware
						// would never show.
						dot.Style(ui.LiveOpacity(f.accent(now, ui.Untrack(func() bool { return c.Preferences().ReduceMotion }))))
					}
					if g := f.glyph(); g != "" {
						dot.Children(func() { ui.Text(g).Style(s.FontSize(10), s.FontWeight(800), s.TextColor(surface)) })
					}
					ui.Text(f.text).Key("fb-text").Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(600), s.TextColor(ink), s.MaxWidth(textW))
				})
			})
		})
	})
	box.OnClick(func() {
		a.show(false)
	})
}

// openPage is a page icon's click (or a card's 全部): the panel shows that
// page at the tall size. Both directions run the same page switch; the
// shell's height springs on its own, while the content clips inside it.
func (a *rakko) openPage(id pageID) {
	p := a.page(id)
	if p == nil || !p.enabled() {
		return
	}
	if a.currentLevel() == 2 {
		if a.tab != id {
			a.setTab(id)
		}
		return
	}
	a.setLevelPage(2, id)
}

// showPage opens a page's global shortcut or a card tap: the panel comes
// up when it is closed, grows from the search bar, and lands on the page.
// openTray is the same move for the tray, which also has a page of its own.
func (a *rakko) showPage(id pageID) {
	p := a.page(id)
	if p == nil || !p.enabled() {
		return
	}
	if !a.visible {
		a.show(false)
	}
	if a.currentLevel() == 1 {
		a.setLevel(2)
	}
	a.setTab(id)
	if a.win != nil {
		a.win.Invalidate()
	}
}

// openUsagePage opens the AI 用量 page, or — while the feature is off and
// the page is not on the ear bar — the Settings window on the page that
// turns it on. Opening a page the panel does not offer would silently land
// on the tray instead.
func (a *rakko) openUsagePage() {
	if p := a.page(pageUsage); p != nil && p.enabled() {
		a.showPage(pageUsage)
		return
	}
	a.prefsFeature().OpenSettings()
	a.prefsFeature().SetPage(appprefs.PageAIUsage)
}

// setLevel moves between the search bar (1) and the pages (2), landing on
// the page already current. The content runs the page switch; the shell's
// height springs to the new size.
func (a *rakko) setLevel(level int) {
	a.setLevelPage(level, "")
}

// setLevelPage is setLevel landing on id when the level allows it (level 1
// has no page of its own; level 2 lands on id or keeps the current page).
func (a *rakko) setLevelPage(level int, id pageID) {
	level = min(max(level, 1), 2)
	next := id
	switch {
	case level == 2 && a.prefsFeature().OnboardingPending():
		// While the guide is owed every page landing is on it: a collapse to
		// the search bar is not offered until the guide ends.
		next = pageOnboarding
	case level == 1:
		next = a.tab
	case next == "":
		next = a.tab
	}
	// A page that is missing or switched off cannot be landed on: the tray
	// is the fallback every caller has always had (the guide's page itself
	// goes away the moment it is no longer owed).
	if p := a.page(next); p == nil || !p.enabled() {
		next = pageTray
	}
	from := a.currentPage().id()
	if a.level == level && from == next {
		return
	}
	a.level = level
	a.startPageSwitch(from, next)
	// The level's box may need a wider surface than the settled one: take
	// the envelope before the spring starts, never under it.
	a.beginSurfaceHold()
	// A page is not a search: the keyboard goes back unless the page is
	// the clipboard search that asked for it. The window then sits above
	// the menu bar again, so the page's band takes presses.
	if a.focusMode && level == 2 && next != pageClipboard {
		a.leaveFocusMode()
	}
	a.trayFeature().ClearReveal()
	a.selection.KeepExisting(a.visibleItems())
	a.notifySelection()
	a.syncClipSelection()
	a.syncWindowFrame()
	// The level's box is the shell's target shape, and the frame jumps to
	// it now. A still pointer inside the sheet (but outside the island it
	// grew from) must take presses from this moment, not from the frame
	// that draws the sheet.
	a.syncPointerGate()
	if a.win != nil {
		a.win.Invalidate()
	}
	a.syncCopyKey()
	a.prefsFeature().SyncOnboardingKeys()
	if level == 2 && next == pageTools && a.sysmonWidget() != nil {
		a.sysmonWidget().Wake(time.Now())
	}
	a.invalidatePanelView()
}

// visibleItems is the item list the expanded panel shows and acts on: the
// current page's rows. The tray lists every item except ones hidden from
// it, the clipboard page the captures matching the search text; on both
// pinned items come first, stable within each group (otherwise newest
// first). Rows, selection ranges, menus and drag-outs all use it, so no
// action can reach a row the page is not showing and the display order is
// the selection order. Pages without an item list answer nil.
func (a *rakko) visibleItems() []store.Item { return a.itemsFor(a.currentPage().id()) }

// itemsFor is visibleItems for the given page (the page fading out after
// a switch draws its own rows). Each store-backed page owns its list
// (see pages.go); a page without one answers nil.
func (a *rakko) itemsFor(id pageID) []store.Item {
	switch p := a.page(id).(type) {
	case *trayPage:
		return p.items()
	case *clipboardPage:
		return p.items()
	case *toolsPanelPage:
		// 工具页的动作卡作用于托盘选中项：它报托盘的列表，选择不随翻页丢。
		return a.itemsFor(pageTray)
	default:
		return nil
	}
}

// clipboardItemMatches reports whether a clipboard-list row matches the
// (already lowercased and trimmed) search text: text items by
// case-insensitive substring, images while the search is empty or by
// case-insensitive substring of their recognized text once recognition
// ran. The image text and the query go through the same full whitespace
// fold the OCR snippet uses, so a hit always renders a matching snippet and
// a match past the first 180 runes is not truncated away.
func clipboardItemMatches(it store.Item, query string) bool {
	if query == "" {
		return true
	}
	if it.Kind == store.KindImage && it.OCRDone && it.OCRText != "" {
		return strings.Contains(strings.ToLower(foldSpaces(it.OCRText)), foldSpaces(query))
	}
	if it.Kind != store.KindText {
		return false
	}
	return strings.Contains(strings.ToLower(it.Text), query)
}

// startPageSwitch starts the page timeline from the page on screen to id:
// the leaving page is recorded for the fade-out, the arriving one becomes
// the tab, and the clock starts while the panel is open. An interrupted
// switch carries the picture it had reached instead of flashing the page
// that was arriving (see setTab's old rule, now shared by every entry).
// While the panel is closed the pair is recorded without a clock: the next
// opening draws the target at full strength.
func (a *rakko) startPageSwitch(from, to pageID) {
	now := time.Now()
	outK, outShift := float32(1), float32(0)
	if from != to && !a.tabAt.IsZero() {
		if ph := a.tabPhase(now); ph < 1 {
			if ph < tabOutShare && a.tabFrom != from && a.tabFrom != to {
				// The switch that is running is still fading a page out
				// (its incoming one has not started): carry that page and
				// the opacity it has reached, so the fade continues where
				// it is instead of rising again.
				from = a.tabFrom
				outK = a.tabOutK * (1 - ui.EaseIn(ph/tabOutShare))
				outShift = a.tabOutShift * (1 - ph/tabOutShare)
			} else {
				_, in := switchOpacities(ph)
				outK = in
				dir := float32(1)
				if a.pageIndex(to) < a.pageIndex(a.tabFrom) {
					dir = -1
				}
				outShift = tabShift * dir * (1 - in)
			}
		}
	}
	a.tabFrom, a.tab = from, to
	a.tabOutK, a.tabOutShift = outK, outShift
	a.tabAt = time.Time{}
	if from != to && a.visible {
		a.tabAt = now
	}
}

// setTab switches the panel's page. The selection follows: ids the new
// list does not show are dropped, so a ⇧-range never spans rows the user
// cannot see. Disabled or unregistered pages cannot be switched to.
func (a *rakko) setTab(id pageID) {
	if a.prefsFeature().OnboardingPending() {
		// The guide owns the panel while it is owed: every caller asking
		// for another page lands on it.
		id = pageOnboarding
	}
	p := a.page(id)
	if p == nil || !p.enabled() {
		return
	}
	cur := a.currentPage().id()
	if cur == id {
		a.tab = id // a.tab was stale; nothing to fade from
		a.syncClipSelection()
		a.invalidatePanelView()
		return
	}
	// A taller page (the 每周简报) can need the other side of the island.
	// Capture the side before the switch and fly the box there afterwards,
	// instead of teleporting across the anchor.
	flipFrom := panelPlacement{}
	flipCheck := a.island && a.visible && a.currentLevel() == 2 && !a.flip.active
	if flipCheck {
		flipFrom = a.panelPlacement()
	}
	a.startPageSwitch(cur, id)
	// A page is not a search: leaving the clipboard page for another one
	// gives the keyboard back, so the new page's band takes presses.
	if a.focusMode && id != pageClipboard {
		a.leaveFocusMode()
	}
	// The tab and the shell size stay one state: every page is the tall
	// shell. A caller that names a page without switching levels (a test
	// seam, a shortcut) gets the size that page draws in; the arrangement
	// panel borrows the short box and is left alone.
	if !a.snap.panel && !a.snap.drawn && a.level != 2 {
		a.level = 2
		a.jumpLevel = a.win == nil || !a.visible
	}
	if cur == pageUsage && a.usage != nil { // 离开用量页即取消其后台工作
		a.usage.StopWork()
	}
	if cur == pageWeekly && a.weekly != nil { // 离开简报页即取消其日志扫描
		a.weekly.LeavingPage()
	}
	if cur == pageTools { // 离开工具页即退出编辑与目录
		a.resetToolsEdit()
	}
	a.trayFeature().ClearReveal()
	a.selection.KeepExisting(a.visibleItems())
	a.notifySelection()
	a.syncClipSelection()
	if flipCheck {
		if to := a.panelPlacement(); to.Up != flipFrom.Up {
			a.startPanelFlip(flipFrom, to)
		}
	}
	// A page may draw a box taller or wider than the settled one (the 每周
	// 简报, a reading page): hold its own box before the frame draws it.
	a.holdSurface(a.openFrame(pageShellWidth(p), pageShellHeight(p), 0))
	a.syncWindowFrame()
	if a.win != nil {
		a.win.Invalidate()
	}
	a.syncCopyKey()
	a.prefsFeature().SyncOnboardingKeys()
	if id == pageTools && a.sysmonWidget() != nil {
		a.sysmonWidget().Wake(time.Now())
	}
	a.invalidatePanelView()
}

// clipShortcutKeys are the digits ⌘1..⌘9 paste by, in the order the panel
// numbers its rows.
var clipShortcutKeys = []ui.Key{
	ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9,
}

// notifySelection tells the tray feature's mounted rows that the shared
// selection changed, so their selected ring and paste hint repaint.
func (a *rakko) notifySelection() {
	if a.trayF != nil {
		a.trayF.NotifySelectionChanged()
	}
}

// syncClipSelection keeps the clipboard picker on a row it shows: while a
// non-empty search filters the page, a selection outside the matches moves
// to the first match so ⏎ pastes it. Clearing the search leaves the
// selection where it was.
func (a *rakko) syncClipSelection() bool {
	if a.tab != pageClipboard || a.search == "" {
		return false
	}
	list := a.clipboardItems()
	if len(list) == 0 || selection.Index(list, a.selection.Anchor()) >= 0 {
		return false
	}
	a.selection.Only(list[0].ID)
	a.notifySelection()
	return true
}

// moveClipSelection moves the clipboard tab's selection by delta rows
// (↑/↓ in the search field). With nothing selected yet, ↓ starts at the
// first row and ↑ at the last; the row is scrolled into view.
func (a *rakko) moveClipSelection(delta int) {
	items := a.visibleItems()
	if len(items) == 0 {
		return
	}
	next := 0
	if cur := selection.Index(items, a.selection.Anchor()); cur >= 0 {
		next = min(max(cur+delta, 0), len(items)-1)
	} else if delta < 0 {
		next = len(items) - 1
	}
	a.selection.Only(items[next].ID)
	a.notifySelection()
	a.trayFeature().Reveal(items[next].ID)
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// pasteClipSelection (⏎) and pasteClipIndex (⌘1..⌘9) live in clipboard_shell.go: both
// paste into the app the picker was opened over, and fall back to a copy.
