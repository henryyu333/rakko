package appswitch

// 应用切换的绘制：两翼是收起态内容（peek 家族的一员），壳按 appsSize
// 长成；「更多 / 编辑常用应用」浮层是挂在壳下的玻璃窗格，与搜索结果
// 面板、小岛导航同一套材质。几何规则：每翼的位宽由锚点该侧到工作区
// 边缘的真实距离决定——灵动岛靠边时拥挤侧自然让位，壳整体平移夹进
// 屏幕（锚点不动，壳不对称伸展），而不是对称加宽冲出屏幕。屏幕放不下
// 的座位只进「更多」浮层，壳本身永远不截断按钮、不长出屏幕。
//
// 行集派生一次、按代重建：快照（appSnapshot）或固定列表变化时
// rowsDirty/manageDirty 置位，appShownRows/moreRows/manageRows 各取各的
// 缓存——视图里没有任何逐帧的排序、map 或系统查询。

import (
	"sort"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/locales"
)

const (
	appBtn    = 46 // 两翼按钮
	appIcon   = 32 // 按钮里的应用图标
	appGap    = 12 // 按钮间距
	appPadX   = 18 // 翼外侧留白
	appsBody  = 28 // 两翼在锚点（刘海 / 灵动岛）下面占的带
	appsSlots = 4  // 单翼最多按钮数

	appPopW    = 280 // 浮层宽
	appPopMaxH = 380 // 浮层最大高
	appPopRowH = 38  // 浮层行高
	appPopHead = 34  // 浮层头行
	appPopFoot = 40  // 浮层尾行
	appPopGap  = 10  // 壳 → 浮层间距
	appPopR    = 16  // 浮层圆角
	// appsTipRoom is the strip below the wings the window keeps for the
	// hover tips: a tip hangs under its button, outside the drawn shell,
	// and needs that height plus the shell→tip gap, its shadow and the
	// overlay's own edge margin. Nothing is drawn there but the tip.
	appsTipRoom = 40

	// switchIconFloor is the icon cache's floor: wings + overflow + a
	// working set of manage rows. The real cap grows with the installed
	// catalogue this mode scanned, so scrolling the full list never
	// re-decodes icons that fell out of a too-small cache.
	switchIconFloor = 48
)

// appViewState holds what the mounted wings and popover follow as the mode
// changes: selection, which pane is open, and a revision of the derived
// rows and installed-scan state. The model mutators publish into these
// signals after they change the plain state the tests inspect.
type appViewState struct {
	sel    *ui.Signal[int]
	more   *ui.Signal[bool]
	manage *ui.Signal[bool]
	rows   *ui.Signal[int]
}

func (f *Feature) ensureViewState() *appViewState {
	if f.view == nil {
		f.view = &appViewState{
			sel:    ui.NewSignal(f.apps.sel),
			more:   ui.NewSignal(f.apps.more),
			manage: ui.NewSignal(f.apps.manage),
			rows:   ui.NewSignal(0),
		}
	}
	return f.view
}

func (f *Feature) syncView() {
	v := f.view
	if v == nil {
		return
	}
	v.sel.Set(f.apps.sel)
	v.more.Set(f.apps.more)
	v.manage.Set(f.apps.manage)
}

func (f *Feature) bumpRows() {
	v := f.view
	if v == nil {
		return
	}
	v.rows.Set(v.rows.Peek() + 1)
}

func (f *Feature) appsScrollState() *ui.ScrollState {
	if f.apps.appsScroll == nil {
		f.apps.appsScroll = ui.NewScrollState()
	}
	return f.apps.appsScroll
}

func (f *Feature) resetAppsScroll() {
	f.apps.appsScroll = ui.NewScrollState()
}

// appPicked reports whether e is the keyboard-selected seat right now.
func (f *Feature) appPicked(e appEntry) bool {
	sel := f.appSelRows()
	if f.apps.sel < 0 || f.apps.sel >= len(sel) {
		return false
	}
	return sel[f.apps.sel].bundleID == e.bundleID
}

// appGeom is the wings' placement for the current display: how many seats
// each wing can draw beside the anchor, their widths, and how far the drawn
// shell's centre sits off the anchor's axis (sideR−sideL)/2 — an island at
// the screen edge gets a wider wing on the roomy side while the anchor keeps
// its saved spot. Everything that reads the shell's X — drawing, hit test,
// frame, popover — shares this one value.
type appGeom struct {
	ls, rs       int     // seats per wing (0 allowed: that side draws no buttons)
	sideL, sideR float32 // drawn wing widths
	off          float32 // shell centre offset from stripCenter
}

// appGeom resolves the wings' geometry from the anchor's real position
// against the work area. Each side fits what the distance from the
// anchor's flank to the edge allows: a cornered island keeps full seats
// on the roomy side and few or none on the pinned side — the shell leans
// into the room it has instead of symmetric overflow past the edge.
func (f *Feature) appGeom() appGeom {
	baseW, _ := f.host.AnchorSize()
	work := f.host.WorkArea()
	if work.Width <= 0 {
		work = f.host.Bounds()
	}
	cx := float32(f.host.StripCenter())
	// room on each side of the anchor: flank → work-area edge, minus the
	// screen margin the shell keeps.
	roomL := cx - baseW/2 - float32(work.X) - 8
	roomR := float32(work.X+work.Width) - (cx + baseW/2) - 8
	fit := func(room float32) int {
		if room < 2*appPadX+appBtn {
			return 0
		}
		return min(int((room-2*appPadX+appGap)/(appBtn+appGap)), appsSlots)
	}
	g := appGeom{ls: fit(roomL), rs: fit(roomR)}
	g.sideL, g.sideR = appsWingW(g.ls), appsWingW(g.rs)
	g.off = (g.sideR - g.sideL) / 2
	return g
}

// appsSlots is how many button seats each wing draws on this display.
// Either side may be 0 on a pinned-corner island; the rest overflow into
// 更多, never clipped. Kept as the seats accessor for tests.
func (f *Feature) appsSlots() (left, right int) {
	g := f.appGeom()
	return g.ls, g.rs
}

// appsDrawOff is the drawn shell's offset from the anchor axis while the
// wings are the peek content: (sideR−sideL)/2, folded to 0 in every other
// state so only the wings' own frames — open or mid-fold — carry it.
func (f *Feature) appsDrawOff() float32 {
	if f.host.PeekApps() {
		return f.appGeom().off
	}
	return 0
}

// appsWingW is one wing's share of the shell width for n button seats.
func appsWingW(n int) float32 {
	if n <= 0 {
		return 0
	}
	return float32(appPadX + n*appBtn + (n-1)*appGap + appPadX)
}

// appsSize is the switcher's peek shape: the anchor plus the two wings,
// the band below it tall enough for the buttons and the collapse affordance.
func (f *Feature) appsSize() (w, h float32) {
	baseW, baseH := f.host.AnchorSize()
	g := f.appGeom()
	return baseW + g.sideL + g.sideR, baseH + appsBody
}

// appsSplit splits the snapshot into the pinned prefix and the running
// tail — zero-copy: appSnapshot keeps all pinned entries first.
func (f *Feature) appsSplit() (pinned, running []appEntry) {
	list := f.apps.list
	i := 0
	for i < len(list) && list[i].pinned {
		i++
	}
	return list[:i], list[i:]
}

// rebuildAppRows recomputes the derived row sets from the snapshot and the
// current slot counts: the seats each wing draws (left pinned, right
// running minus the 更多 seat), the selectable subset (missing pinned
// entries drawn but never selected), and the 更多 popover's rows (pinned
// overflow then running overflow). All slices share the snapshot's backing
// array — nothing is copied per frame.
func (f *Feature) rebuildAppRows() {
	as := &f.apps
	pinned, running := f.appsSplit()
	ls, rs := f.appsSlots()
	as.shownL = pinned[:min(len(pinned), ls)]
	seats := max(rs-1, 0) // 右翼末位永远是「更多」
	as.shownR = running[:min(len(running), seats)]
	as.selV = as.selV[:0]
	for _, e := range as.shownL {
		if !e.missing {
			as.selV = append(as.selV, e)
		}
	}
	as.selV = append(as.selV, as.shownR...)
	as.moreV = as.moreV[:0]
	for _, e := range pinned[min(len(pinned), ls):] {
		if !e.missing {
			as.moreV = append(as.moreV, e)
		}
	}
	as.moreV = append(as.moreV, running[min(len(running), seats):]...)
	as.shownSlots = [2]int{ls, rs}
	as.rowsDirty = false
}

// appShownRows are the buttons the wings draw now. Rebuilt only when the
// snapshot changed or the slot counts moved (display/geometry change), so
// a frame never re-splits or re-sorts.
func (f *Feature) appShownRows() (left, right []appEntry) {
	ls, rs := f.appsSlots()
	if f.apps.rowsDirty || f.apps.shownSlots != [2]int{ls, rs} {
		f.rebuildAppRows()
	}
	return f.apps.shownL, f.apps.shownR
}

// appSelRows are the selectable seats in shown order — missing pinned
// entries skipped. Cached with the shown rows.
func (f *Feature) appSelRows() []appEntry {
	f.appShownRows()
	return f.apps.selV
}

// moreRows is what the 更多 popover lists: pinned seats that did not fit
// the left wing (still switchable — missing ones are manage-only), then
// every other running app past the right wing's seats. Cached.
func (f *Feature) moreRows() []appEntry {
	f.appShownRows()
	return f.apps.moreV
}

// manageRow is one row of the 编辑常用应用 popover: a pinned entry first
// (ordered, removable, movable), then every other installed or running app
// the user can pin.
type manageRow struct {
	appEntry
	order int  // position inside the pinned list; -1 for unpinned
	last  bool // last pinned row: 下移 is disabled
	full  bool // the pinned list is full: a pin click would be dropped
}

// manageRows builds the manage list once per rebuild: pinned in saved
// order, then unpinned candidates (installed ∪ running by bundle id)
// sorted by name. Rebuilt only when the snapshot, the pinned list or the
// installed catalogue changed — never per frame.
func (f *Feature) manageRows() []manageRow {
	if !f.apps.manageDirty {
		return f.apps.manageV
	}
	f.apps.manageV = f.buildManageRows()
	f.apps.manageDirty = false
	return f.apps.manageV
}

// buildManageRows does the actual manage-list construction: saved pinned
// order first, then installed ∪ running candidates sorted by name.
func (f *Feature) buildManageRows() []manageRow {
	pinnedIDs := f.effectivePinnedIDs()
	pinSet := make(map[string]bool, len(pinnedIDs))
	byID := make(map[string]appEntry, len(f.apps.list))
	for _, e := range f.apps.list {
		byID[e.bundleID] = e
	}
	var out []manageRow
	for i, id := range pinnedIDs {
		pinSet[id] = true
		e := byID[id]
		e.pinned, e.bundleID = true, id
		if e.name == "" {
			e.name = f.switchAppName(id)
		}
		if !e.missing && f.seams.AppPath(id) == "" && e.pid == 0 {
			e.missing = true
		}
		out = append(out, manageRow{
			appEntry: e, order: i,
			last: i == len(pinnedIDs)-1,
			full: len(pinnedIDs) >= settings.PinnedAppsMax,
		})
	}
	type cand struct {
		id   string
		name string
	}
	seen := map[string]bool{}
	var cands []cand
	for _, app := range f.apps.installed {
		if app.ID == "" || pinSet[app.ID] || seen[app.ID] {
			continue
		}
		seen[app.ID] = true
		name := app.Name
		if name == "" {
			name = f.switchAppName(app.ID)
		}
		cands = append(cands, cand{id: app.ID, name: name})
	}
	for _, e := range f.apps.list {
		if e.pinned || seen[e.bundleID] {
			continue
		}
		seen[e.bundleID] = true
		cands = append(cands, cand{id: e.bundleID, name: e.name})
	}
	// 已安装清单还没回来时（后台在途或取数失败）候选人至少包含运行中应用，
	// 界面永远不假装「没有可固定的应用」。
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].name == cands[j].name {
			return cands[i].id < cands[j].id
		}
		return cands[i].name < cands[j].name
	})
	full := len(pinnedIDs) >= settings.PinnedAppsMax
	for _, cd := range cands {
		e := byID[cd.id]
		e.bundleID, e.name = cd.id, cd.name
		out = append(out, manageRow{appEntry: e, order: -1, full: full})
	}
	return out
}

// switchIcon returns the 64pt icon for a bundle id. The cache is bounded
// by this open's working set — the installed catalogue's size plus the
// wings' and overflow's seats — so it neither thrashes (a fixed 64 would
// evict-and-redecode forever while a 200-app manage list scrolls) nor
// grows without bound. Misses are cached as nil; over the cap an app
// falls back to the grid glyph instead of decoding every frame.
func (f *Feature) switchIcon(bundleID string) *ui.Bitmap {
	if f.apps.icons == nil {
		f.apps.icons = map[string]*ui.Bitmap{}
	}
	if b, ok := f.apps.icons[bundleID]; ok {
		return b
	}
	if cap := max(switchIconFloor, len(f.apps.installed)+16); len(f.apps.icons) >= cap {
		return nil
	}
	var b *ui.Bitmap
	if png := platform.AppIcon(bundleID, 64); len(png) > 0 {
		if decoded, err := ui.DecodeBitmap(png); err == nil {
			b = decoded
		}
	}
	f.apps.icons[bundleID] = b
	return b
}

// appsView draws the switcher inside the peek shell: the left wing's pinned
// buttons, the right wing's running buttons and the 「更多」 seat, and the
// collapse chevron under the anchor. shellW/shellH are the drawn shell this
// frame; k is the peek reveal. The row lays out at the final wing sizes —
// possibly asymmetric on a cornered island — so the anchor column always
// lands on the strip's axis while the shell shifts around it.
func (f *Feature) appsView(shellW, shellH, k float32) {
	v := f.ensureViewState()
	l := l10n.Loc()
	baseW, _ := f.host.AnchorSize()
	g := f.appGeom()
	body := ui.Row().Key("apps-wings").Style(s.Width(shellW), s.Height(shellH), s.Opacity(min(max(k*k, 0), 1)), s.Align(s.Center))
	body.Children(func() {
		// 左翼：固定位，左对齐贴翼外缘；固定没占满时留一个添加入口。
		lw := ui.Row().Key("apps-left").Style(s.Width(g.sideL), s.Height(shellH), s.Padding(0, appPadX, 0, appPadX), s.Gap(appGap), s.Align(s.Center), s.Justify(s.Start))
		lw.Children(func() {
			ui.For(func() []appEntry {
				v.rows.Get()
				left, _ := f.appShownRows()
				return left
			}, func(e appEntry) string { return e.bundleID }, func(e appEntry) {
				f.appButton(e)
			})
			ui.Show(func() bool {
				v.rows.Get()
				left, _ := f.appShownRows()
				return len(left) < g.ls && len(left) < settings.PinnedAppsMax
			}, func() { f.appsAddSeat() })
		})
		// 中央锚带：刘海或灵动岛本身，底部一个收起箭头。锚带其余位置
		// 的点击仍是搜索——中央路径不变。
		mid := ui.Column().Key("apps-mid").Style(s.Width(baseW), s.Height(shellH), s.Justify(s.End), s.Align(s.Center))
		mid.Children(func() {
			row := ui.Row().Key("apps-midrow").Style(s.Gap(4), s.Align(s.Center))
			row.Children(func() {
				b := ui.ButtonBase().Key("apps-close").Style(
					s.Width(38), s.Height(22), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(fill2)),
				).Label(l.AppsCollapse()).Description(l.AppsCollapse())
				wingTip(b, l.AppsCollapse())
				b.Children(func() { ui.Icon(icons.ChevronUp).Style(s.Width(12), s.Height(12), s.TextColor(ink2)) })
				b.OnClick(func() {
					f.endAppSwitch()
				})
				if g.rs == 0 {
					// 屏幕挤掉右翼时「更多」退到锚点下沿、收起箭头旁——
					// 壳体带内、硬件刘海之下，溢出座位始终可达。
					f.appsMoreButton()
				}
			})
		})
		mid.OnClick(func() {
			f.host.ShowPanel() // 中央即搜索：收起两翼走原展开路径
		})
		// 右翼：其他运行中应用右对齐，末位固定是「更多」。
		rw := ui.Row().Key("apps-right").Style(s.Width(g.sideR), s.Height(shellH), s.Padding(0, appPadX, 0, appPadX), s.Gap(appGap), s.Align(s.Center), s.Justify(s.End))
		rw.Children(func() {
			ui.For(func() []appEntry {
				v.rows.Get()
				_, right := f.appShownRows()
				return right
			}, func(e appEntry) string { return e.bundleID }, func(e appEntry) {
				f.appButton(e)
			})
			if g.rs > 0 {
				f.appsMoreButton()
			}
		})
	})
}

// appButton is one wing seat: the 46pt hover target with the 32pt app
// icon, a running dot under it, and the app's name as tooltip and
// accessible label. A missing pinned app draws dimmed and does nothing —
// it can only be removed from the manage list.
func (f *Feature) appButton(e appEntry) {
	v := f.ensureViewState()
	l := l10n.Loc()
	attrs := []s.Attr{
		s.Width(appBtn), s.Height(appBtn), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
	}
	if !e.missing {
		attrs = append(attrs, s.Hover(s.Background(fill2)))
	}
	attrs = append(attrs, s.When(func() bool {
		v.sel.Get()
		v.rows.Get()
		return f.appPicked(e)
	}, s.Background(fill3), s.Hover(s.Background(fill3))))
	b := ui.ButtonBase().Key("app-" + e.bundleID).Style(attrs...)
	label := l.AppsSwitchTo(e.name)
	if e.pid == 0 && !e.missing {
		label = l.AppsLaunch(e.name)
	}
	if e.missing {
		label = l.AppsUninstalledLabel(e.name)
	}
	// The tip hangs under the button, outside the drawn shell, in the
	// strip the wings' frame reserves for it (appsTipRoom). Above or beside
	// the button is wrong here: the rakko hangs from the screen's top edge,
	// so a tip over the anchor clips to a hairline at the window's corner,
	// and one beside it reaches into the hardware notch's columns where the
	// camera housing hides it. A Label keeps the a11y name, a Description
	// tells what the button does, and the tip carries nothing else.
	b.Label(label).Description(label)
	wingTip(b, label)
	b.Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if icon := f.switchIcon(e.bundleID); icon != nil {
				iconAttrs := []s.Attr{s.Width(appIcon), s.Height(appIcon)}
				if e.missing {
					iconAttrs = append(iconAttrs, s.Opacity(0.35))
				}
				ui.Image(icon).Key("ic-" + e.bundleID).Style(iconAttrs...)
			} else {
				iconAttrs := []s.Attr{s.Width(24), s.Height(24), s.TextColor(ink2)}
				if e.missing {
					iconAttrs = append(iconAttrs, s.Opacity(0.35))
				}
				ui.Icon(icons.Apps).Style(iconAttrs...)
			}
		})
		if e.pid > 0 {
			ui.Box().Key("dot-"+e.bundleID).Style(s.Position(s.Absolute), s.Bottom(4), s.Left(appBtn/2-2), s.Width(4), s.Height(4), s.Radius(2), s.Background(ink2))
		}
	})
	if !e.missing {
		b.OnClick(func() {
			f.switchToApp(e)
		})
	}
}

// wingTip draws a wing button's tooltip under the button, outside the
// shell: the frame reserves appsTipRoom below the drawn shell for exactly
// this, so the tip sits fully below the black body — never over the
// anchor's top edge (the white hairline) and never in the hardware
// notch's columns (the camera housing). The look is the theme's own
// tooltip (Inverse fill, InverseText, a soft shadow); the placement is the
// only difference from Element.Tooltip, which would go above the anchor.
func wingTip(b ui.Element, text string) {
	c := ui.Current()
	if text == "" {
		return
	}
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	// SideBottom places the tip's top edge at the button's bottom; the 10pt
	// offset is the gap under the shell the design's label spacing asks for
	// (buttons end ~7pt above the shell's bottom edge, so 10pt lands the
	// tip just clear of it).
	ui.TooltipBase(b, text, func(tip ui.Element) {
		tip.Style(
			s.Padding(t.Space(1.25), t.Space(2)),
			s.Radius(t.Space(1.25)),
			s.Background(s.Palette.Inverse),
			s.TextColor(s.Palette.InverseText),
			s.FontSize(t.FontSize-1),
			s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: s.RGBA(0, 0, 0, 0.2)}),
		)
		ui.Text(text).Style(s.SingleLine(true))
	})
	b.TooltipPlacement(ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: 10})
}

// appsAddSeat is the left wing's 添加入口: a plus seat that opens the
// manage popover. It only appears while a pinned seat is unused.
func (f *Feature) appsAddSeat() ui.Element {
	l := l10n.Loc()
	b := ui.ButtonBase().Key("apps-add").Style(
		s.Width(appBtn), s.Height(appBtn), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(fill2)),
	).Label(l.AppsEdit()).Description(l.AppsEdit())
	wingTip(b, l.AppsEdit())
	b.Children(func() { ui.Icon(icons.Plus).Style(s.Width(18), s.Height(18), s.TextColor(ink2)) })
	b.OnClick(func() {
		f.appsManageOpen()
	})
	return b
}

// appsMoreButton is the right wing's last seat: it opens the popover with
// the overflow running apps and the manage entry.
func (f *Feature) appsMoreButton() {
	v := f.ensureViewState()
	l := l10n.Loc()
	attrs := []s.Attr{
		s.Width(appBtn), s.Height(appBtn), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
		s.Hover(s.Background(fill2)),
	}
	attrs = append(attrs, s.When(func() bool {
		return v.more.Get()
	}, s.Background(fill3), s.Hover(s.Background(fill3))))
	b := ui.ButtonBase().Key("apps-more").Style(attrs...).
		Label(l.AppsMore()).Description(l.AppsMore())
	wingTip(b, l.AppsMore())
	b.Children(func() { ui.Icon(icons.More).Style(s.Width(18), s.Height(18), s.TextColor(ink2)) })
	b.OnClick(func() {
		f.toggleAppsMore()
	})
}

// toggleAppsMore flips the 更多 popover; opening it refreshes the snapshot
// — launches and quits since the wings opened are then visible — and
// re-lays out the seats so the counts stay true.
func (f *Feature) toggleAppsMore() {
	f.apps.more = !f.apps.more
	if f.apps.more {
		f.refreshAppList()
		f.apps.manage = false
		f.resetAppsScroll()
	}
	f.syncView()
	f.host.InvalidatePanel()
}

// appsManageOpen swaps 更多 for the manage list and starts a fresh
// installed scan — the catalogue may have changed since the mode opened.
// The pinned list is persisted already; the manage popover writes it
// through setPinnedApps so a broken settings.json keeps it read-only.
func (f *Feature) appsManageOpen() {
	f.apps.more, f.apps.manage = true, true
	f.resetAppsScroll()
	f.syncView()
	f.ensureInstalled()
	f.host.InvalidatePanel()
}

// appsPopSpot is the popover's box on screen, computed from the shell's
// drawn top and the wings' geometry. It prefers hanging under the shell on
// the right wing's centre; without room below (an island near the bottom, a
// Dock that lifted the work area) it hangs above instead. Horizontally it
// clamps inside the work area, and its height is capped by whichever side
// it lands on — the list scrolls inside the box it gets.
func (f *Feature) appsPopSpot(shellH float32) mygo.Rectangle {
	baseW, _ := f.host.AnchorSize()
	g := f.appGeom()
	rows := len(f.moreRows())
	if f.apps.manage {
		rows = len(f.manageRows())
	}
	h := float32(appPopHead+appPopFoot) + float32(rows)*appPopRowH
	h = min(max(h, appPopHead+appPopFoot+appPopRowH), appPopMaxH)
	w := float32(appPopW)
	work := f.host.WorkArea()
	if work.Width <= 0 {
		work = f.host.Bounds()
	}
	workBot := float32(work.Y + work.Height)
	// 右翼中心（壳内坐标）：锚点右缘 + 右翼一半。右翼为 0 时退到锚带右缘。
	cx := float32(f.host.StripCenter()) + baseW/2 + g.sideR/2
	x := cx - w/2
	x = min(max(x, float32(work.X)+8), float32(work.X+work.Width)-8-w)
	top := float32(f.host.FrameTop() + f.host.SheetTop())
	y := top + shellH + appPopGap
	if y+h > workBot-4 {
		y = top - appPopGap - h // 下方放不下就挂到壳上沿（灵动岛在屏幕底部时）
	}
	if y < float32(work.Y)+4 {
		y = float32(work.Y) + 4
	}
	// 高度跟着落点收窄：浮层永远完整落在工作区内，内容靠滚动。
	if y+h > workBot-4 {
		h = max(workBot-4-y, appPopHead+appPopRowH)
	}
	return mygo.Rectangle{X: int(x + 0.5), Y: int(y + 0.5), Width: int(w), Height: int(h)}
}

// appsPopView draws the 更多 / 编辑常用应用 pane hung under the shell, the
// same glass and rim the page capsule uses. The pane's box is recorded in
// screen coordinates so the outside-press test owns it.
func (f *Feature) appsPopView(shellH float32) {
	v := f.ensureViewState()
	spot := ui.NewMemo(func() mygo.Rectangle {
		v.more.Get()
		v.manage.Get()
		v.rows.Get()
		if !f.apps.more {
			return mygo.Rectangle{}
		}
		return f.appsPopSpot(shellH)
	})
	ui.Watch(func() mygo.Rectangle { return spot.Get() }, func(r, _ mygo.Rectangle) {
		f.apps.popRect = r
	})
	ui.Show(func() bool { return v.more.Get() }, func() {
		ui.Dynamic(func() {
			r := spot.Get()
			if r.Width <= 0 {
				return
			}
			l := l10n.Loc()
			lr := ui.Rect{X: float32(r.X - f.host.PanelFrame().X), Y: float32(r.Y - f.host.PanelFrame().Y), W: float32(r.Width), H: float32(r.Height)}
			paint.GlassBase("apps-pop-base", lr, appPopR, 1)
			pane := ui.Column().Key("apps-pop").Style(s.Position(s.Absolute), s.Left(lr.X), s.Top(lr.Y), s.Width(lr.W), s.Height(lr.H), s.Radius(appPopR), s.BorderWidth(0.5), s.BorderColor(paint.GlassRim), s.Overflow(s.Clip)).Draw(paint.Glass(appPopR))
			pane.Children(func() {
				ui.Show(func() bool { return v.manage.Get() }, func() {
					f.appsManagePane(l)
				}, func() {
					f.appsMorePane(l)
				})
			})
		})
	})
}

// popHead is the popover's title row: the name plus a dismiss button.
func popHead(key, title string, icon *ui.SVG, onTap func()) {
	ui.Row().Key(key+"-head").Style(s.Height(appPopHead), s.Width(s.Fill), s.Padding(0, 8, 0, 12), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink2), s.Grow(1))
		b := ui.ButtonBase().Key(key+"-headbtn").Style(
			s.Width(26), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(fill1)),
		).Label(title).Tooltip(title)
		b.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(ink2)) })
		b.OnClick(func() {
			onTap()
		})
	})
}

// appPopRow is one app line in a popover: icon, name, and trailing controls
// supplied by the caller. Returns the row so the caller can add a click.
func (f *Feature) appPopRow(e appEntry, controls func()) ui.Element {
	row := ui.Row().Key("row-"+e.bundleID).Style(s.Height(appPopRowH), s.Width(s.Fill), s.Padding(0, 8, 0, 8), s.Gap(10), s.Align(s.Center))
	row.Children(func() {
		if icon := f.switchIcon(e.bundleID); icon != nil {
			iconAttrs := []s.Attr{s.Width(28), s.Height(28)}
			if e.missing {
				iconAttrs = append(iconAttrs, s.Opacity(0.35))
			}
			ui.Image(icon).Key("ic-" + e.bundleID).Style(iconAttrs...)
		} else {
			iconAttrs := []s.Attr{s.Width(20), s.Height(20), s.TextColor(ink2)}
			if e.missing {
				iconAttrs = append(iconAttrs, s.Opacity(0.35))
			}
			ui.Icon(icons.Apps).Style(iconAttrs...)
		}
		name := e.name
		if e.missing {
			name += " · " + l10n.Loc().AppsUninstalled()
		}
		textAttrs := []s.Attr{s.SingleLine(true), s.FontSize(12), s.TextColor(ink), s.Grow(1), s.MinWidth(0)}
		if e.missing {
			textAttrs = append(textAttrs, s.TextColor(ink3))
		}
		ui.Text(name).Style(textAttrs...)
		if controls != nil {
			controls()
		}
	})
	return row
}

// appsMorePane is the overflow list: the other running apps plus the
// 编辑常用应用 entry at the bottom.
func (f *Feature) appsMorePane(l locales.Messages) {
	v := f.ensureViewState()
	popHead("apps-more", l.AppsOtherRunning(), icons.Close, func() { f.toggleAppsMore() })
	ui.Show(func() bool {
		v.rows.Get()
		return len(f.moreRows()) == 0
	}, func() {
		ui.Text(l.AppsNoOtherRunning()).Style(s.FontSize(11), s.TextColor(ink3), s.Height(appPopRowH), s.Padding(0, 12, 0, 12))
	}, func() {
		ui.ScrollView().Key("apps-more-scroll").Style(
			s.Grow(1), s.MinHeight(0),
			s.MaxHeight(func() float32 {
				v.rows.Get()
				return float32(len(f.moreRows())) * appPopRowH
			}),
		).TrackScroll(f.appsScrollState()).Children(func() {
			ui.Column().Key("apps-more-list").Children(func() {
				ui.For(func() []appEntry {
					v.rows.Get()
					return f.moreRows()
				}, func(e appEntry) string { return e.bundleID }, func(e appEntry) {
					row := f.appPopRow(e, nil)
					row.Style(s.Hover(s.Background(fill1)))
					row.OnClick(func() {
						f.switchToApp(e)
					})
				})
			})
		})
	})
	ui.Column().Key("apps-more-foot").Style(s.Height(appPopFoot), s.Justify(s.Center)).Children(func() {
		ui.Box().Key("apps-more-sep").Style(s.Height(1), s.Width(s.Fill), s.Margin(0, 0, 4, 0), s.Background(fill2))
		b := ui.ButtonBase().Key("apps-manage").Style(
			s.Height(30), s.Width(s.Fill), s.Radius(8), s.Padding(0, 8, 0, 8),
			s.Hover(s.Background(fill1)),
		).Label(l.AppsEdit()).Tooltip(l.AppsEdit())
		b.Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Pin).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
				ui.Text(l.AppsEdit()).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(ink2))
			})
		})
		b.OnClick(func() {
			f.appsManageOpen()
		})
	})
}

// appsManagePane is the pinned-list editor: pinned entries in saved order
// with move/remove controls, then every other installed or running app
// with a pin toggle. The installed scan's state is a real status row —
// loading, a retryable failure, or nothing when the catalogue is in —
// while the pinned and running candidates stay usable underneath.
func (f *Feature) appsManagePane(l locales.Messages) {
	v := f.ensureViewState()
	popHead("apps-manage", l.AppsManageTitle(), icons.ChevronDown, func() {
		f.apps.manage = false
		f.resetAppsScroll()
		f.syncView()
		f.host.InvalidatePanel()
	})
	ui.Show(func() bool {
		v.rows.Get()
		return f.apps.installedLoad
	}, func() {
		ui.Text(l.AppsManageLoading()).Style(s.FontSize(11), s.TextColor(ink3), s.Height(appPopRowH), s.Padding(0, 12, 0, 12))
	})
	ui.Show(func() bool {
		v.rows.Get()
		return !f.apps.installedLoad && f.apps.installedErr != nil
	}, func() {
		ui.Row().Key("apps-scan-err").Style(s.Height(appPopRowH), s.Width(s.Fill), s.Padding(0, 8, 0, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(l.AppsManageFailed()).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink3), s.Grow(1), s.MinWidth(0))
			b := ui.ButtonBase().Key("apps-scan-retry").Style(
				s.Width(26), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(fill1)),
			).Label(l.AppsRetry()).Tooltip(l.AppsRetry())
			b.Children(func() { ui.Icon(icons.Refresh).Style(s.Width(14), s.Height(14), s.TextColor(ink2)) })
			b.OnClick(func() {
				f.ensureInstalled()
			})
		})
	})
	ui.Show(func() bool {
		v.rows.Get()
		return len(f.manageRows()) == 0
	}, func() {
		ui.Text(l.AppsManageEmpty()).Style(s.FontSize(11), s.TextColor(ink3), s.Height(appPopRowH), s.Padding(0, 12, 0, 12))
	}, func() {
		ui.ScrollView().Key("apps-manage-scroll").Style(s.Grow(1), s.MinHeight(0)).TrackScroll(f.appsScrollState()).Children(func() {
			ui.Column().Key("apps-manage-list").Children(func() {
				ui.For(func() []manageRow {
					v.rows.Get()
					return f.manageRows()
				}, func(r manageRow) string { return r.bundleID }, func(r manageRow) {
					f.appManageRow(r)
				})
			})
		})
		ui.Column().Key("apps-manage-foot").Style(s.Height(appPopFoot), s.Justify(s.Center)).Children(func() {
			ui.Box().Key("apps-manage-sep").Style(s.Height(1), s.Width(s.Fill), s.Margin(0, 0, 4, 0), s.Background(fill2))
			b := ui.ButtonBase().Key("apps-manage-done").Style(
				s.Height(30), s.Width(s.Fill), s.Radius(8), s.Padding(0, 8, 0, 8),
				s.Hover(s.Background(fill1)),
			).Label(l.AppsDone()).Tooltip(l.AppsDone())
			b.Children(func() {
				ui.Text(l.AppsDone()).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(ink2))
			})
			b.OnClick(func() {
				f.apps.manage = false
				f.syncView()
				f.host.InvalidatePanel()
			})
		})
	})
}

// appManageRow draws one manage row: pinned rows get up/down/remove — the
// first row's 上移 and the last row's 下移 stay visible but dimmed — and
// other candidates get a pin toggle that's visibly full when the list is.
// A broken settings.json dims every control: the list stays read-only.
func (f *Feature) appManageRow(r manageRow) {
	l := l10n.Loc()
	f.appPopRow(r.appEntry, func() {
		if r.order >= 0 {
			f.appRowBtn("up-"+r.bundleID, icons.ChevronUp, l.AppsMoveUp(), r.order == 0, func() {
				f.movePinned(r.bundleID, -1)
			})
			f.appRowBtn("down-"+r.bundleID, icons.ChevronDown, l.AppsMoveDown(), r.last, func() {
				f.movePinned(r.bundleID, 1)
			})
			f.appRowBtn("rm-"+r.bundleID, icons.Minus, l.AppsUnpin(r.name), false, func() {
				f.unpinApp(r.bundleID)
			})
			return
		}
		label := l.AppsPin(r.name)
		if r.full {
			label = l.AppsPinFull()
		}
		disabled := r.full || f.host.SettingsBroken()
		attrs := []s.Attr{s.Width(26), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)}
		if disabled {
			// 满额/设置损坏：按钮仍在但暗下去，点击不悄悄丢弃
			attrs = append(attrs, s.Opacity(0.35))
		} else {
			attrs = append(attrs, s.Hover(s.Background(fill1)))
		}
		pin := ui.ButtonBase().Key("pin-" + r.bundleID).Style(attrs...).
			Label(label).Tooltip(label)
		pin.Children(func() { ui.Icon(icons.Pin).Style(s.Width(15), s.Height(15), s.TextColor(ink2)) })
		if !disabled {
			pin.OnClick(func() {
				f.pinApp(r.bundleID)
			})
		}
	})
}

// appRowBtn is one 26pt control at a manage row's right edge; disabled rows
// — first/last seats, or a broken settings.json — still draw dimmed and do
// nothing when pressed.
func (f *Feature) appRowBtn(key string, icon *ui.SVG, label string, dim bool, onTap func()) {
	dim = dim || f.host.SettingsBroken()
	attrs := []s.Attr{s.Width(26), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)}
	if dim {
		attrs = append(attrs, s.Opacity(0.35))
	} else {
		attrs = append(attrs, s.Hover(s.Background(fill1)))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label).Tooltip(label)
	b.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(ink2)) })
	if !dim && onTap != nil {
		b.OnClick(onTap)
	}
}

// overAppsPop reports whether p (screen) is inside the popover's drawn box.
func (f *Feature) overAppsPop(p mygo.Point) bool {
	r := f.apps.popRect
	return r.Width > 0 && geometry.Contains(p, r)
}

// TipRoom is the strip below the wings the window keeps for the hover tips:
// a tip hangs under its button, outside the drawn shell, and needs that
// height plus its own shadow and the overlay's edge margin.
const TipRoom = appsTipRoom

// The wing and popover metrics a shell test needs to aim at a seat or a
// pane row.
const (
	ButtonSize = appBtn
	ButtonGap  = appGap
	WingPadX   = appPadX
	PopHead    = appPopHead
	PopFoot    = appPopFoot
	PopRowH    = appPopRowH
)

// MaxSeats is the most button seats one wing ever draws.
const MaxSeats = appsSlots

// BodyHeight is the band the wings occupy below the anchor.
const BodyHeight = appsBody
