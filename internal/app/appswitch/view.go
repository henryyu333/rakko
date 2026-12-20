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
func (f *Feature) appsView(c *ui.Context, shellW, shellH, k float32) {
	l := l10n.Loc(c)
	baseW, _ := f.host.AnchorSize()
	g := f.appGeom()
	left, right := f.appShownRows()
	sel := f.appSelRows()
	selIx := map[string]int{}
	for i, e := range sel {
		selIx[e.bundleID] = i
	}
	picked := func(e appEntry) bool {
		i, ok := selIx[e.bundleID]
		return ok && f.apps.sel == i
	}
	body := ui.Row(c.Key("apps-wings")).Width(shellW).Height(shellH).
		Opacity(min(max(k*k, 0), 1)).AlignItems(ui.Center)
	body.Children(func() {
		// 左翼：固定位，左对齐贴翼外缘；固定没占满时留一个添加入口。
		lw := ui.Row(c.Key("apps-left")).Width(g.sideL).Height(shellH).
			Padding(0, appPadX, 0, appPadX).Gap(appGap).AlignItems(ui.Center).Justify(ui.Start)
		lw.Children(func() {
			for _, e := range left {
				f.appButton(c, e, picked(e))
			}
			if len(left) < g.ls && len(left) < settings.PinnedAppsMax {
				f.appsAddSeat(c)
			}
		})
		// 中央锚带：刘海或灵动岛本身，底部一个收起箭头。锚带其余位置
		// 的点击仍是搜索——中央路径不变。
		mid := ui.Column(c.Key("apps-mid")).Width(baseW).Height(shellH).
			Justify(ui.End).AlignItems(ui.Center)
		mid.Children(func() {
			row := ui.Row(c.Key("apps-midrow")).Gap(4).AlignItems(ui.Center)
			row.Children(func() {
				b := ui.ButtonBase(c.Key("apps-close")).Size(38, 22).Radius(7).Center().
					Label(l.AppsCollapse()).Description(l.AppsCollapse())
				wingTip(c, b, l.AppsCollapse())
				if b.Hovered() {
					b.Background(fill2)
				}
				b.Children(func() { ui.Icon(c, icons.ChevronUp).Size(12, 12).TextColor(ink2) })
				if b.Clicked() {
					f.endAppSwitch()
				}
				if g.rs == 0 {
					// 屏幕挤掉右翼时「更多」退到锚点下沿、收起箭头旁——
					// 壳体带内、硬件刘海之下，溢出座位始终可达。
					f.appsMoreButton(c)
				}
			})
		})
		if mid.Clicked() {
			f.host.ShowPanel() // 中央即搜索：收起两翼走原展开路径
		}
		// 右翼：其他运行中应用右对齐，末位固定是「更多」。
		rw := ui.Row(c.Key("apps-right")).Width(g.sideR).Height(shellH).
			Padding(0, appPadX, 0, appPadX).Gap(appGap).AlignItems(ui.Center).Justify(ui.End)
		rw.Children(func() {
			for _, e := range right {
				f.appButton(c, e, picked(e))
			}
			if g.rs > 0 {
				f.appsMoreButton(c)
			}
		})
	})
}

// appButton is one wing seat: the 46pt hover target with the 32pt app
// icon, a running dot under it, and the app's name as tooltip and
// accessible label. A missing pinned app draws dimmed and does nothing —
// it can only be removed from the manage list.
func (f *Feature) appButton(c *ui.Context, e appEntry, selected bool) {
	l := l10n.Loc(c)
	b := ui.ButtonBase(c.Key("app-"+e.bundleID)).Size(appBtn, appBtn).Radius(10).Center()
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
	wingTip(c, b, label)
	switch {
	case selected:
		b.Background(fill3)
	case b.Hovered() && !e.missing:
		b.Background(fill2)
	}
	b.Children(func() {
		ui.Column(c).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			if icon := f.switchIcon(e.bundleID); icon != nil {
				im := ui.Image(c.Key("ic-"+e.bundleID), icon).Size(appIcon, appIcon)
				if e.missing {
					im.Opacity(0.35)
				}
			} else {
				g := ui.Icon(c, icons.Apps).Size(24, 24).TextColor(ink2)
				if e.missing {
					g.Opacity(0.35)
				}
			}
		})
		if e.pid > 0 {
			ui.Box(c.Key("dot-"+e.bundleID)).Absolute().Bottom(4).Left(appBtn/2-2).Size(4, 4).Radius(2).Background(ink2)
		}
	})
	if !e.missing && b.Clicked() {
		f.switchToApp(e)
	}
}

// wingTip draws a wing button's tooltip under the button, outside the
// shell: the frame reserves appsTipRoom below the drawn shell for exactly
// this, so the tip sits fully below the black body — never over the
// anchor's top edge (the white hairline) and never in the hardware
// notch's columns (the camera housing). The look is the theme's own
// tooltip (Inverse fill, InverseText, a soft shadow); the placement is the
// only difference from Element.Tooltip, which would go above the anchor.
func wingTip(c *ui.Context, b ui.Element, text string) {
	if text == "" {
		return
	}
	t := c.Theme()
	ui.TooltipBase(c, b, func(tip ui.Element) {
		// AnchorBottom→AnchorTop puts the tip's top edge at the button's
		// bottom; the top margin is the gap under the shell the design's
		// label spacing asks for (buttons end ~7pt above the shell's
		// bottom edge, so 10pt lands the tip just clear of it).
		tip.AttachTo(b, ui.AnchorBottom, ui.AnchorTop).Margin(10, 0, 0, 0)
		tip.Padding(t.Space(1.25), t.Space(2)).Radius(t.Space(1.25)).
			Background(t.Inverse).TextColor(t.InverseText).FontSize(t.FontSize-1).
			Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.2))
		tip.Children(func() { ui.Text(c, text).SingleLine() })
	})
}

// appsAddSeat is the left wing's 添加入口: a plus seat that opens the
// manage popover. It only appears while a pinned seat is unused.
func (f *Feature) appsAddSeat(c *ui.Context) ui.Element {
	l := l10n.Loc(c)
	b := ui.ButtonBase(c.Key("apps-add")).Size(appBtn, appBtn).Radius(10).Center().
		Label(l.AppsEdit()).Description(l.AppsEdit())
	wingTip(c, b, l.AppsEdit())
	if b.Hovered() {
		b.Background(fill2)
	}
	b.Children(func() { ui.Icon(c, icons.Plus).Size(18, 18).TextColor(ink2) })
	if b.Clicked() {
		f.appsManageOpen()
	}
	return b
}

// appsMoreButton is the right wing's last seat: it opens the popover with
// the overflow running apps and the manage entry.
func (f *Feature) appsMoreButton(c *ui.Context) {
	l := l10n.Loc(c)
	b := ui.ButtonBase(c.Key("apps-more")).Size(appBtn, appBtn).Radius(10).Center().
		Label(l.AppsMore()).Description(l.AppsMore())
	wingTip(c, b, l.AppsMore())
	switch {
	case f.apps.more:
		b.Background(fill3)
	case b.Hovered():
		b.Background(fill2)
	}
	b.Children(func() { ui.Icon(c, icons.More).Size(18, 18).TextColor(ink2) })
	if b.Clicked() {
		f.toggleAppsMore()
	}
}

// toggleAppsMore flips the 更多 popover; opening it refreshes the snapshot
// — launches and quits since the wings opened are then visible — and
// re-lays out the seats so the counts stay true.
func (f *Feature) toggleAppsMore() {
	f.apps.more = !f.apps.more
	if f.apps.more {
		f.refreshAppList()
		f.apps.manage = false
		f.apps.appsScroll = ui.ScrollState{}
	}
	f.host.InvalidatePanel()
}

// appsManageOpen swaps 更多 for the manage list and starts a fresh
// installed scan — the catalogue may have changed since the mode opened.
// The pinned list is persisted already; the manage popover writes it
// through setPinnedApps so a broken settings.json keeps it read-only.
func (f *Feature) appsManageOpen() {
	f.apps.more, f.apps.manage = true, true
	f.apps.appsScroll = ui.ScrollState{}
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
func (f *Feature) appsPopView(c *ui.Context, shellH float32) {
	if !f.apps.more {
		f.apps.popRect = mygo.Rectangle{}
		return
	}
	r := f.appsPopSpot(shellH)
	f.apps.popRect = r
	l := l10n.Loc(c)
	lr := ui.Rect{X: float32(r.X - f.host.PanelFrame().X), Y: float32(r.Y - f.host.PanelFrame().Y), W: float32(r.Width), H: float32(r.Height)}
	paint.GlassBase(c, "apps-pop-base", lr, appPopR, 1)
	pane := ui.Column(c.Key("apps-pop")).Absolute().Left(lr.X).Top(lr.Y).Width(lr.W).Height(lr.H).
		Radius(appPopR).Draw(paint.Glass(appPopR)).Border(0.5, paint.GlassRim).Clip()
	pane.Children(func() {
		if f.apps.manage {
			f.appsManagePane(c, l)
		} else {
			f.appsMorePane(c, l)
		}
	})
}

// popHead is the popover's title row: the name plus a dismiss button.
func popHead(c *ui.Context, key, title string, icon *ui.SVG, onTap func()) {
	ui.Row(c.Key(key+"-head")).Height(appPopHead).FillWidth().Padding(0, 8, 0, 12).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).SingleLine().FontSize(11).TextColor(ink2).Grow(1)
		b := ui.ButtonBase(c.Key(key+"-headbtn")).Size(26, 26).Radius(7).Center().Label(title).Tooltip(title)
		if b.Hovered() {
			b.Background(fill1)
		}
		b.Children(func() { ui.Icon(c, icon).Size(14, 14).TextColor(ink2) })
		if b.Clicked() {
			onTap()
		}
	})
}

// appPopRow is one app line in a popover: icon, name, and trailing controls
// supplied by the caller. Returns the row so the caller can add a click.
func (f *Feature) appPopRow(c *ui.Context, e appEntry, controls func()) ui.Element {
	row := ui.Row(c.Key("row-"+e.bundleID)).Height(appPopRowH).FillWidth().
		Padding(0, 8, 0, 8).Gap(10).AlignItems(ui.Center)
	row.Children(func() {
		if icon := f.switchIcon(e.bundleID); icon != nil {
			im := ui.Image(c.Key("ic-"+e.bundleID), icon).Size(28, 28)
			if e.missing {
				im.Opacity(0.35)
			}
		} else {
			g := ui.Icon(c, icons.Apps).Size(20, 20).TextColor(ink2)
			if e.missing {
				g.Opacity(0.35)
			}
		}
		name := e.name
		if e.missing {
			name += " · " + l10n.Loc(c).AppsUninstalled()
		}
		t := ui.Text(c, name).SingleLine().FontSize(12).TextColor(ink).Grow(1).MinWidth(0)
		if e.missing {
			t.TextColor(ink3)
		}
		if controls != nil {
			controls()
		}
	})
	return row
}

// appsMorePane is the overflow list: the other running apps plus the
// 编辑常用应用 entry at the bottom.
func (f *Feature) appsMorePane(c *ui.Context, l locales.Messages) {
	popHead(c, "apps-more", l.AppsOtherRunning(), icons.Close, func() { f.toggleAppsMore() })
	rows := f.moreRows()
	if len(rows) == 0 {
		ui.Text(c, l.AppsNoOtherRunning()).FontSize(11).TextColor(ink3).Height(appPopRowH).Padding(0, 12, 0, 12)
	} else {
		ui.Scroll(c.Key("apps-more-scroll")).Grow(1).MinHeight(0).MaxHeight(float32(len(rows)) * appPopRowH).
			TrackScroll(&f.apps.appsScroll).Children(func() {
			ui.Column(c.Key("apps-more-list")).Children(func() {
				for _, e := range rows {
					e := e
					row := f.appPopRow(c, e, nil)
					if row.Clicked() {
						f.switchToApp(e)
					}
					if row.Hovered() {
						row.Background(fill1)
					}
				}
			})
		})
	}
	ui.Column(c.Key("apps-more-foot")).Height(appPopFoot).Justify(ui.Center).Children(func() {
		ui.Box(c.Key("apps-more-sep")).Height(1).FillWidth().Margin(0, 0, 4, 0).Background(fill2)
		b := ui.ButtonBase(c.Key("apps-manage")).Height(30).FillWidth().Radius(8).Padding(0, 8, 0, 8).
			Label(l.AppsEdit()).Tooltip(l.AppsEdit())
		if b.Hovered() {
			b.Background(fill1)
		}
		b.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Pin).Size(15, 15).TextColor(ink2)
				ui.Text(c, l.AppsEdit()).SingleLine().FontSize(12).TextColor(ink2)
			})
		})
		if b.Clicked() {
			f.appsManageOpen()
		}
	})
}

// appsManagePane is the pinned-list editor: pinned entries in saved order
// with move/remove controls, then every other installed or running app
// with a pin toggle. The installed scan's state is a real status row —
// loading, a retryable failure, or nothing when the catalogue is in —
// while the pinned and running candidates stay usable underneath.
func (f *Feature) appsManagePane(c *ui.Context, l locales.Messages) {
	popHead(c, "apps-manage", l.AppsManageTitle(), icons.ChevronDown, func() {
		f.apps.manage = false
		f.apps.appsScroll = ui.ScrollState{}
		f.host.InvalidatePanel()
	})
	switch {
	case f.apps.installedLoad:
		ui.Text(c, l.AppsManageLoading()).FontSize(11).TextColor(ink3).Height(appPopRowH).Padding(0, 12, 0, 12)
	case f.apps.installedErr != nil:
		ui.Row(c.Key("apps-scan-err")).Height(appPopRowH).FillWidth().Padding(0, 8, 0, 12).Gap(8).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, l.AppsManageFailed()).SingleLine().FontSize(11).TextColor(ink3).Grow(1).MinWidth(0)
			b := ui.ButtonBase(c.Key("apps-scan-retry")).Size(26, 26).Radius(7).Center().
				Label(l.AppsRetry()).Tooltip(l.AppsRetry())
			if b.Hovered() {
				b.Background(fill1)
			}
			b.Children(func() { ui.Icon(c, icons.Refresh).Size(14, 14).TextColor(ink2) })
			if b.Clicked() {
				f.ensureInstalled()
			}
		})
	}
	rows := f.manageRows()
	if len(rows) == 0 {
		ui.Text(c, l.AppsManageEmpty()).FontSize(11).TextColor(ink3).Height(appPopRowH).Padding(0, 12, 0, 12)
		return
	}
	ui.Scroll(c.Key("apps-manage-scroll")).Grow(1).MinHeight(0).TrackScroll(&f.apps.appsScroll).Children(func() {
		ui.Column(c.Key("apps-manage-list")).Children(func() {
			for _, r := range rows {
				r := r
				f.appManageRow(c, r)
			}
		})
	})
	ui.Column(c.Key("apps-manage-foot")).Height(appPopFoot).Justify(ui.Center).Children(func() {
		ui.Box(c.Key("apps-manage-sep")).Height(1).FillWidth().Margin(0, 0, 4, 0).Background(fill2)
		b := ui.ButtonBase(c.Key("apps-manage-done")).Height(30).FillWidth().Radius(8).Padding(0, 8, 0, 8).
			Label(l.AppsDone()).Tooltip(l.AppsDone())
		if b.Hovered() {
			b.Background(fill1)
		}
		b.Children(func() {
			ui.Text(c, l.AppsDone()).SingleLine().FontSize(12).TextColor(ink2)
		})
		if b.Clicked() {
			f.apps.manage = false
			f.host.InvalidatePanel()
		}
	})
}

// appManageRow draws one manage row: pinned rows get up/down/remove — the
// first row's 上移 and the last row's 下移 stay visible but dimmed — and
// other candidates get a pin toggle that's visibly full when the list is.
// A broken settings.json dims every control: the list stays read-only.
func (f *Feature) appManageRow(c *ui.Context, r manageRow) {
	l := l10n.Loc(c)
	f.appPopRow(c, r.appEntry, func() {
		if r.order >= 0 {
			up := f.appRowBtn(c, "up-"+r.bundleID, icons.ChevronUp, l.AppsMoveUp(), r.order == 0)
			if up {
				f.movePinned(r.bundleID, -1)
			}
			down := f.appRowBtn(c, "down-"+r.bundleID, icons.ChevronDown, l.AppsMoveDown(), r.last)
			if down {
				f.movePinned(r.bundleID, 1)
			}
			rm := f.appRowBtn(c, "rm-"+r.bundleID, icons.Minus, l.AppsUnpin(r.name), false)
			if rm {
				f.unpinApp(r.bundleID)
			}
			return
		}
		label := l.AppsPin(r.name)
		if r.full {
			label = l.AppsPinFull()
		}
		pin := ui.ButtonBase(c.Key("pin-"+r.bundleID)).Size(26, 26).Radius(7).Center().
			Label(label).Tooltip(label)
		if r.full || f.host.SettingsBroken() {
			pin.Opacity(0.35) // 满额/设置损坏：按钮仍在但暗下去，点击不悄悄丢弃
		} else if pin.Hovered() {
			pin.Background(fill1)
		}
		pin.Children(func() { ui.Icon(c, icons.Pin).Size(15, 15).TextColor(ink2) })
		if !r.full && !f.host.SettingsBroken() && pin.Clicked() {
			f.pinApp(r.bundleID)
		}
	})
}

// appRowBtn is one 26pt control at a manage row's right edge; disabled rows
// — first/last seats, or a broken settings.json — still draw dimmed and
// report clicked=false.
func (f *Feature) appRowBtn(c *ui.Context, key string, icon *ui.SVG, label string, dim bool) (clicked bool) {
	dim = dim || f.host.SettingsBroken()
	b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(7).Center().Label(label).Tooltip(label)
	if dim {
		b.Opacity(0.35)
	} else if b.Hovered() {
		b.Background(fill1)
	}
	b.Children(func() { ui.Icon(c, icon).Size(14, 14).TextColor(ink2) })
	if !dim && b.Clicked() {
		return true
	}
	return false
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
