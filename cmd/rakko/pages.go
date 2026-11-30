package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
	"rakko/locales"
)

// pageID names one page of the expanded panel. Pages are self-contained
// (a panelPage holds its own host), so there is no registry map to keep in
// sync: a page joins by registerPage and leaves by returning false from
// enabled.
type pageID string

const (
	pageHome      pageID = "home"      // 首页：此刻（播放器 / Agent / 最近）
	pageTray      pageID = "tray"      // 托盘：全部内容
	pageClipboard pageID = "clipboard" // 剪贴板：只显示剪贴板收录的文字与图片
	pageUsage     pageID = "usage"     // AI 用量（由 AI 用量切片实现并登记）
	pageWeekly    pageID = "weekly"    // 每周简报（由周报切片实现并登记）
)

// panelPage is one page of the expanded sheet. A page draws inside the
// shell's page area and scrolls there when it has more to show; a page
// without pageWidth/pageHeight uses the shared 416 × 174 content box at
// 440 × 250. live is false while the page is only the outgoing picture of
// a fade — drawn, but never taking the pointer or the keyboard; over is
// true while a drag hovers the panel. icon's active means the button is
// highlighted (the current page or a hovered icon).
type panelPage interface {
	id() pageID
	label() string // tooltip and accessible name of the page icon
	icon(c *ui.Context, active bool) ui.Element
	enabled() bool                                       // false keeps the icon off the panel and falls the current page back to the tray
	body(c *ui.Context, over bool, live bool) ui.Element // the fixed 416 × 174 content
	// title is the back row's plain page name. Its slot is as wide as the
	// widest enabled page name, so the icons behind it never move.
	title() string
	actions(c *ui.Context) []ui.Element // the back row's right side, appended in order
}

// pageWidth is a page whose shell is not the sheet's 440 points: the home
// page widens to 640 beside its lyrics, and the tools page hugs its card
// grid from 334.5 to 651. A page without it uses sheetW and the 416 × 174
// content box every other page shares.
type pageWidth interface {
	width() float32
}

// pageHeight is a page whose shell is not the sheet's 250: the 每周简报
// reads at 560 × 600, as its prototype does, and the tools page is 160,
// 250 or 340 with its rows. A page without it keeps sheetH. The page's
// content box is whatever is left below the band and the action row, so a
// page only needs fullBleed when it draws over that action row too.
type pageHeight interface {
	height() float32
}

// pageEnvelope is a page whose shell can grow past the size it asks for
// right now (the tools page gains columns and rows as cards are added).
// The session frame holds the envelope so a resize never lands under a
// spring.
type pageEnvelope interface {
	maxSize() (w, h float32)
	// maxSizeWithin is the largest page size whose height fits limit, for
	// an island side with less room than the absolute maximum.
	maxSizeWithin(limit float32) (w, h float32)
}

// pageOverlay is a page's transient chrome (the card menu) drawn over the
// whole shell after the band and the page: the content box clips, but a
// context menu may cover the band and the action row.
type pageOverlay interface {
	overlay(c *ui.Context, live bool)
}

// pageBleed is a page that owns its whole 200pt page area: no action row
// above the content, no shared 174pt box. The home page uses it so the
// player sits in the middle of the page, as the design has it.
type pageBleed interface {
	fullBleed() bool
}

// pageNavless is a page opened from a surface of its own rather than from a
// seat in the band or the page capsule. The 每周简报 is reached from the home
// page; it still registers, becomes current, animates and warms like any
// other page.
type pageNavless interface {
	navless() bool
}

// pageHasNavSeat reports whether p offers a seat in the band and the page
// capsule. A page without the interface keeps a seat.
func pageHasNavSeat(p panelPage) bool {
	if n, ok := p.(pageNavless); ok {
		return !n.navless()
	}
	return true
}

// pageText is a page whose name it says in a given language. label and
// title carry no context, so the panel asks for the name in the language
// of its window here; a page without it falls back to its own label and
// title (see pageLabel and pageTitle in panel.go).
type pageText interface {
	labelIn(l locales.Messages) string
	titleIn(l locales.Messages) string
}

// ensurePages registers the built-in pages once; later pages are appended
// by registerPage in ear order. Pages assigned to a.pages before the first
// use (a test replacing the registry) keep their ids: a tray or clipboard
// page among them takes the built-in's seat.
func (a *shelf) ensurePages() {
	if a.pagesReady {
		return
	}
	a.pagesReady = true
	extra := a.pages
	a.pages = []panelPage{&homePage{host: a}, &trayPage{host: a}, &clipboardPage{host: a}, &toolsPage{host: a}}
	for _, p := range extra {
		a.registerPage(p)
	}
}

// registerPage adds p to the panel's page list, after the pages already
// registered; a page registered under an existing id replaces it (the
// order and ear position are kept). Built-in pages are registered lazily
// on first use so tests that build a bare &shelf{} get the same registry
// as the app.
func (a *shelf) registerPage(p panelPage) {
	a.ensurePages()
	for i, q := range a.pages {
		if q.id() == p.id() {
			a.pages[i] = p
			return
		}
	}
	a.pages = append(a.pages, p)
}

// enabledPages are the registered pages whose icon is on the ear bar, in
// ear order.
func (a *shelf) enabledPages() []panelPage {
	a.ensurePages()
	var out []panelPage
	for _, p := range a.pages {
		if p.enabled() {
			out = append(out, p)
		}
	}
	return out
}

// page returns the registered page with id, nil when none is registered
// (a disabled page still answers — enabled is what drops it).
func (a *shelf) page(id pageID) panelPage {
	a.ensurePages()
	for _, p := range a.pages {
		if p.id() == id {
			return p
		}
	}
	return nil
}

// pageIndex is id's position in the registered order; the ear icons share
// that order. -1 when no such page is registered.
func (a *shelf) pageIndex(id pageID) int {
	a.ensurePages()
	for i, p := range a.pages {
		if p.id() == id {
			return i
		}
	}
	return -1
}

// currentPage is the page the panel shows now: a.tab's page when it is
// registered and enabled, falling back to the tray — a page that gets
// switched off (e.g. AI 用量's setting) never stays current.
func (a *shelf) currentPage() panelPage {
	if p := a.page(a.tab); p != nil && p.enabled() {
		return p
	}
	if p := a.page(pageTray); p != nil {
		return p
	}
	return &trayPage{host: a}
}

// normalizeTab folds a stale a.tab (unset, or the id of a page that is now
// disabled or unregistered) back to the tray. The switch is silent: no
// fade, no outgoing page.
func (a *shelf) normalizeTab() {
	if p := a.page(a.tab); p != nil && p.enabled() {
		return
	}
	a.tab, a.tabFrom = pageTray, pageTray
	a.selection.keepExisting(a.visibleItems())
}

// trayPage is the 托盘 page: the 5-column thumbnail grid of every stored
// item except ones hidden from the tray.
type trayPage struct {
	host   *shelf
	scroll ui.ScrollState // where the grid is scrolled to
}

func (p *trayPage) id() pageID                        { return pageTray }
func (p *trayPage) label() string                     { return locales.PageTray() }
func (p *trayPage) labelIn(l locales.Messages) string { return l.PageTray() }
func (p *trayPage) icon(c *ui.Context, _ bool) ui.Element {
	return ui.Icon(c, trayNavSymbol)
}
func (p *trayPage) enabled() bool { return true }

// items is the page's list: everything but captures hidden from the tray
// (OffTray, or a drag-out removal still in its grace); pinned first.
func (p *trayPage) items() []store.Item {
	a := p.host
	if a.store == nil {
		return nil
	}
	var pinned, rest []store.Item
	for _, it := range a.store.Items {
		// 托盘页的移除对剪贴板收录只做到「不在托盘显示」：标了 OffTray 的
		// 项目仍留在剪贴板页，托盘不再列出。
		if it.OffTray || a.isLeaving(it) {
			continue
		}
		// 设计决定：剪贴板收录的文字只属于剪贴板标签；托盘放文件、
		// 文件夹、图片（含剪贴板截图）以及拖入/服务收录/置顶的文字。
		if it.Source == store.SourceClipboard && it.Kind == store.KindText && !it.Pinned {
			continue
		}
		if it.Pinned {
			pinned = append(pinned, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(pinned, rest...)
}

func (p *trayPage) body(c *ui.Context, _ bool, _ bool) ui.Element {
	a := p.host
	list := p.items()
	if len(list) == 0 {
		l := loc(c)
		return a.emptyState(c, shelfSymbol, l.PageTrayEmptyTitle(), "")
	}
	// 托盘网格不做滚动边缘模糊：格子是 85pt 高、5 列一块，比模糊边带
	// 宽得多，任何模糊都会落到整块缩略图和文件名上，而不是把半行融进
	// 壳里（用户实测：托盘看起来整页糊掉）。模糊只留给 30pt 一行的
	// 剪贴板列表（见 fadedRow）。
	return ui.Column(c.Key("tray-stage")).FillWidth().FillHeight().Children(func() {
		ui.Scroll(c.Key("items")).Grow(1).MinHeight(0).TrackScroll(&p.scroll).Children(func() {
			ui.Grid(c.Key("grid")).ColumnTracks(ui.Fr(1), ui.Fr(1), ui.Fr(1), ui.Fr(1), ui.Fr(1)).
				Gap(gapGrid).FillWidth().Children(func() {
				// 快照：右键菜单或拖入回调可改变原切片。
				for _, item := range list {
					a.itemTile(c, item)
				}
			})
		})
	})
}

func (p *trayPage) title() string                     { return locales.PageTray() }
func (p *trayPage) titleIn(l locales.Messages) string { return l.PageTray() }

func (p *trayPage) actions(c *ui.Context) []ui.Element {
	a := p.host
	l := loc(c)
	live := a.tab == pageTray
	list := p.items()
	var out []ui.Element
	if len(list) > 0 {
		hint := osText(l.PageMultiHint(), l.PageMultiHintWin())
		if n := a.selection.count(); n > 1 {
			hint = l.PageSelectedCount(n)
		}
		out = append(out, ui.Text(c.Key("multi-hint"), hint).SingleLine().FontSize(10.5).FontWeight(600).TextColor(ink3))
	}
	if gone := a.clearable(list, p.id()); len(gone) > 0 {
		b := a.iconButton(c, "clear", trashSymbol, l.PageClear())
		if b.Clicked() && live {
			a.removeFrom(gone, p.id())
		}
		out = append(out, b)
	}
	return out
}

// clipboardPage is the capture history: 30pt rows (16pt source-app icon,
// text, 「应用 · 时间」 on the right). Only clipboard
// captures matching the search text are listed.
type clipboardPage struct {
	host   *shelf
	scroll ui.ScrollState // where the list is scrolled to
}

func (p *clipboardPage) id() pageID                        { return pageClipboard }
func (p *clipboardPage) label() string                     { return locales.PageClipboard() }
func (p *clipboardPage) labelIn(l locales.Messages) string { return l.PageClipboard() }
func (p *clipboardPage) icon(c *ui.Context, _ bool) ui.Element {
	return ui.Icon(c, clipNavSymbol)
}
func (p *clipboardPage) enabled() bool { return p.host.settings.ClipboardOn() }

// items is the page's list: clipboard captures matching the (already
// trimmed) search text; pinned first. Captures removed from this page
// (OffClip) are gone from it while they stay on the tray.
func (p *clipboardPage) items() []store.Item {
	a := p.host
	if a.store == nil {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(a.search))
	visible := make([]store.Item, 0, len(a.store.Items))
	for _, it := range a.store.Items {
		if it.Source != store.SourceClipboard || it.OffClip || !clipboardItemMatches(it, query) {
			continue
		}
		visible = append(visible, it)
	}
	return clipboardOrder(visible)
}

// clipboardOrder is the capture list's order: pinned first, newest first
// within each group. The page and the 剪贴板最新 card share it, so the
// card shows what the page shows.
func clipboardOrder(items []store.Item) []store.Item {
	out := make([]store.Item, 0, len(items))
	for _, it := range items {
		if it.Pinned {
			out = append(out, it)
		}
	}
	for _, it := range items {
		if !it.Pinned {
			out = append(out, it)
		}
	}
	return out
}

func (p *clipboardPage) body(c *ui.Context, _ bool, _ bool) ui.Element {
	a := p.host
	list := p.items()
	if a.tab == pageClipboard && a.search != "" && len(list) > 0 && indexOf(list, a.selection.anchor) < 0 {
		a.selection.only(list[0].ID)
	}
	if len(list) == 0 {
		l := loc(c)
		icon, title, hint := textSymbol, l.PageClipEmptyTitle(), ""
		if a.search != "" {
			icon, title = searchSymbol, l.PageClipNoMatchTitle()
		}
		return a.emptyState(c, icon, title, hint)
	}
	listH := float32(len(list)*(clipRowH+clipRowGap) - clipRowGap)
	top, bottom, viewH := scrollEdges(&p.scroll, listH)
	band := edgeBandFor(clipRowH)
	return ui.Column(c.Key("clip-stage")).FillWidth().FillHeight().Children(func() {
		ui.Scroll(c.Key("items")).Grow(1).MinHeight(0).TrackScroll(&p.scroll).Children(func() {
			ui.Column(c.Key("clip-list")).Gap(clipRowGap).FillWidth().Children(func() {
				for i, item := range list {
					rowTop := float32(i*(clipRowH+clipRowGap)) - p.scroll.Y
					// 前 9 行带 ⌘N 编号（只有活着的那一页才提示，退场画面不抢戏）。
					number := 0
					if i < len(clipShortcutKeys) && a.tab == pageClipboard {
						number = i + 1
					}
					a.fadedRow(c, item.ID, rowTop, clipRowH, viewH, top, bottom, band, func() {
						a.clipRow(c, item, number)
					})
				}
			})
		})
	})
}

func (p *clipboardPage) title() string                     { return locales.PageClipboard() }
func (p *clipboardPage) titleIn(l locales.Messages) string { return l.PageClipboard() }

// actions is the back row's right side: the compact search box and, when
// there is something to clear, the trash button. While the page is the
// outgoing picture the box is drawn without an input.
func (p *clipboardPage) actions(c *ui.Context) []ui.Element {
	a := p.host
	out := []ui.Element{p.host.searchField(c, p.host.tab == pageClipboard)}
	if gone := a.clearable(p.items(), p.id()); len(gone) > 0 {
		b := a.iconButton(c, "clear", trashSymbol, loc(c).PageClear())
		if b.Clicked() && a.tab == pageClipboard {
			a.removeFrom(gone, p.id())
		}
		out = append(out, b)
	}
	return out
}

// Progressive edge blur: the clipboard list does not cut its rows off at a
// hard line. The last edgeBand points toward an edge that still has
// content beyond it blur, most at the edge itself and less the further in
// a row sits, so rows melt into the shell as they scroll out. There is no
// overlay and no dimming: a row fully in the open stays exactly as it is.
const (
	// edgeBlurPerPT is the blur sigma at the very edge per point of band:
	// 1.8 at the clipboard's 15pt.
	edgeBlurPerPT = 0.12
)

// edgeBandFor is how deep the melt reaches for rows rowH tall: never
// deeper than half a row, so a band cannot swallow a whole row at once.
func edgeBandFor(rowH float32) float32 { return rowH / 2 }

// scrollEdges reports which melts a scroll container shows now — the top
// while its content has scrolled down, the bottom while more is below —
// and the viewport height both are measured in. MaxY is what the last
// layout made scrollable, so a list that fits shows neither. contentH is
// the list's full height, not the viewport's.
func scrollEdges(st *ui.ScrollState, contentH float32) (top, bottom bool, viewH float32) {
	viewH = contentH - st.MaxY
	if viewH <= 0 {
		viewH = contentH
	}
	return st.Y > 0.5, st.MaxY > 0.5 && st.Y < st.MaxY-0.5, viewH
}

// edgeFade is how strong the blur is d points into the band: 1 at the
// edge itself, 0 at its inner end, smooth in between (and 1 outside the
// viewport, for a row that is only partly visible).
func edgeFade(d, band float32) float32 {
	if d <= 0 {
		return 1
	}
	if band <= 0 || d >= band {
		return 0
	}
	t := 1 - d/band
	return t * t * (3 - 2*t)
}

// rowFade is the blur weight of one row: 0 unless it is inside the
// viewport and reaches into an edge that still has content beyond it.
func rowFade(rowTop, rowH, viewH float32, top, bottom bool, band float32) float32 {
	if rowTop+rowH <= 0 || rowTop >= viewH {
		return 0
	}
	var t float32
	if top {
		t = max(t, edgeFade(rowTop, band))
	}
	if bottom {
		t = max(t, edgeFade(viewH-(rowTop+rowH), band))
	}
	return t
}

// onRowBlur reports every row a frame melts, with the blur sigma it hands
// the painter: a test checks which rows a page's edge blur reaches, which
// the layout tree cannot show. Production leaves it nil.
var onRowBlur func(a *shelf, id string, sigma float32)

// fadedRow wraps one scrolling clipboard row so the edge blur follows it as
// it scrolls; the row itself keeps its key and behaviour. A page switch
// pauses the blur: both pages are moving and re-rasterising blurred rows
// for 240ms would cost more than the fade shows.
func (a *shelf) fadedRow(c *ui.Context, id string, rowTop, rowH, viewH float32, top, bottom bool, band float32, children func()) {
	row := ui.Column(c.Key(id + "-fade")).Height(rowH)
	if a.win == nil || a.tabPhase(c.Now()) >= 1 {
		if t := rowFade(rowTop, rowH, viewH, top, bottom, band); t > 0 {
			sigma := band * edgeBlurPerPT * t
			if onRowBlur != nil {
				onRowBlur(a, id, sigma)
			}
			row.Blur(sigma)
		}
	}
	row.Children(children)
}
