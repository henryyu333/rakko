package tools

// The tools page's editing gestures (v3 §1, §3, §4): the card library,
// the corner resize handle, the card context menu, and the fresh drag a
// library tile starts. The cards themselves are drawn by tools_cards.go;
// this file owns the transient state and the pointer bookkeeping.

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/l10n"
	"rakko/internal/layout"
)

// toolLibraryH is the drawer's height while editing (v3 .drawer).
const toolLibraryH = 80

// Resize is one handle drag: the pointer's window origin, the card's
// original rectangle, and the size it has snapped to. Nothing is written
// until the release.
type Resize struct {
	ID           string
	Orig         layout.Card
	StartX       float32 // pointer window x at the down
	StartY       float32
	W0, H0       float32 // original card box
	Cur          [2]int  // snapped return size (cols, rows)
	CellX, CellY float32 // the card's cell, for the rubber band
	BandW        float32 // the pointer's free size
	BandH        float32
}

// LibPress is the library tile's pointer session: it lives on the
// page, not in the build closure, because the tile is rebuilt every frame.
type LibPress struct {
	ID             string
	StartX, StartY float32
	Started, Down  bool
}

// Menu is the card context menu, at stage coordinates.
type Menu struct {
	ID string
	X  float32
	Y  float32
}

// gridOrigin is the grid content's origin in window coordinates.
func (p *Page) gridOrigin() (x, y float32) {
	return p.Viewport.X, p.Viewport.Y
}

// windowToContent maps a window point to the grid's content coordinates.
func (p *Page) windowToContent(wx, wy float32) (x, y float32) {
	ox, oy := p.gridOrigin()
	return wx - ox, wy - oy + p.Scroll.Y
}

// toolLibrary is the editing drawer under the grid: every catalogue card
// not on the page or the desktop, sized to its default rectangle. Clicking
// appends it; dragging it into the grid places it at the slot. A grid card
// held over the drawer turns it red.
func (p *Page) toolLibrary(c *ui.Context, live bool) {
	defs := p.libraryCards()
	d := p.Press
	catch := d != nil && d.Dragging && !d.Fresh && p.overLibrary()
	bg := ui.RGBA(0, 0, 0, 0.24)
	if catch {
		bg = ui.RGBA(255, 69, 58, 0.14)
	}
	box := ui.Column(c.Key("tool-drawer")).Absolute().Left(0).Right(0).Bottom(0).
		Height(toolLibraryH).Radius(0, 0, p.metrics.SheetRadius, p.metrics.SheetRadius).
		Background(bg).Padding(8, 12, 4, 12)
	box.Children(func() {
		sc := ui.ScrollHorizontal(c.Key("lib-scroll")).FillWidth().Height(68).
			AlignItems(ui.Start).TrackScroll(&p.LibScroll).
			ScrollbarInsets(0, 10, 0, 10).
			ScrollbarStyle(ui.ScrollbarStyle{
				TrackWidth: 8,
				ThumbWidth: 3,
				MinLength:  28,
				Thumb:      ui.RGBA(255, 255, 255, 0.22),
				Hover:      ui.RGBA(255, 255, 255, 0.38),
				Active:     ui.RGBA(255, 255, 255, 0.54),
			})
		sc.Children(func() {
			row := ui.Row(c.Key("lib-strip")).Height(56).Gap(6).AlignItems(ui.Center)
			row.Children(func() {
				for _, def := range defs {
					p.libTile(c, def, live)
				}
			})
		})
	})
	if live {
		box.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 {
				return false
			}
			if p.LibScroll.MaxX <= 0 {
				return true
			}
			if ev.Precise {
				to := min(max(p.LibScroll.X+ev.DY, 0), p.LibScroll.MaxX)
				p.LibScroll.X = to
				p.LibScrollTarget = to
				return true
			}
			base := p.LibScroll.X
			if p.LibScroll.Scrolling() && (ev.DY > 0) == (p.LibScrollTarget > p.LibScroll.X) {
				base = p.LibScrollTarget
			}
			to := min(max(base+ev.DY, 0), p.LibScroll.MaxX)
			p.LibScrollTarget = to
			if to != p.LibScroll.X || p.LibScroll.Scrolling() {
				p.LibScroll.ScrollTo(to, 0, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
			}
			return true
		})
	}
	p.LibraryRect = box.Bounds()
}

// libTile is one 56pt library tile: the card's default width (66 or 138),
// its glyph and name. A drag starts the fresh-card preview; a click adds
// the card at the end.
func (p *Page) libTile(c *ui.Context, def Card, live bool) {
	w := float32(66)
	if def.Span >= 2 {
		w = 138
	}
	l := l10n.Loc(c)
	name := def.Title(l)
	tile := ui.Column(c.Key("lib-"+def.ID)).Width(w).Height(56).Radius(11).
		Padding(8, 9, 8, 9).Background(fill1).Label(name).Tooltip(name)
	if p.Press != nil && p.Press.Fresh && p.Press.ID == def.ID {
		// Keep the pressed tile in the tree (the engine ends a press whose
		// element vanishes) but let the lifted copy be the visible card.
		tile.Opacity(0)
	} else if tile.Hovered() {
		tile.Background(fill2)
	}
	tile.Children(func() {
		ui.Icon(c, def.Icon).Size(16, 16).TextColor(ink2)
		ui.Box(c).Grow(1)
		// The design's tile names stay on one line; the full name is in
		// the label and tooltip.
		ui.Text(c, name).FontSize(10.5).FontWeight(600).LineHeight(1.15).
			SingleLine().Ellipsis("…").TextColor(ink2).Label(name)
	})
	if !live {
		return
	}
	tile.PointerPosition()
	tileBounds := tile.Bounds()
	originX, originY := tileBounds.X, tileBounds.Y
	tile.HandleInput(func(ev ui.InputEvent) bool {
		wx, wy := float32(originX)+ev.X, float32(originY)+ev.Y
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			p.closeMenu()
			p.LP = &LibPress{ID: def.ID, StartX: wx, StartY: wy, Down: true}
			return true
		case ui.InputPointerMove:
			lp := p.LP
			if lp == nil || !lp.Down || lp.ID != def.ID {
				return false
			}
			if !lp.Started && hypot(wx-lp.StartX, wy-lp.StartY) > toolDragSlop {
				lp.Started = true
				p.beginFreshDrag(def, wx, wy, ev.Time, tileBounds)
			}
			if lp.Started {
				p.moveFreshDrag(wx, wy, ev.Time)
			}
			return true
		case ui.InputPointerUp:
			lp := p.LP
			if lp == nil || !lp.Down || lp.ID != def.ID {
				return false
			}
			if ev.Canceled {
				// The system took the release: neither add the card nor
				// finish the fresh drag it began.
				p.cancelGestures()
				return true
			}
			p.LP = nil
			if lp.Started {
				p.endFreshDragAt(wx, wy, ev.Time)
			} else {
				p.addFromLibrary(def)
			}
			return true
		}
		return false
	})
}

// addFromLibrary is the tile click: append the card and let the packing
// put it at the first free rectangle.
func (p *Page) addFromLibrary(def Card) {
	p.closeMenu()
	p.host.MutateToolsChanged(func(l *layout.Layout) bool {
		l.AddCardSize(def.ID, def.Span, max(1, def.Rows))
		return true
	})
}

// beginFreshDrag starts the lifted preview of a card that is not in the
// grid yet. The grab point is the tile's centre.
func (p *Page) beginFreshDrag(def Card, wx, wy float32, evTime time.Time, tileRect ui.Rect) {
	p.closeMenu()
	p.closeDragPreview()
	if evTime.IsZero() {
		evTime = time.Now()
	}
	spec := layout.Card{ID: def.ID, Span: def.Span, Rows: max(1, def.Rows)}
	// Read the grid before the press exists: grid() treats a dragging
	// press as a locked-width preview, and an unset lock falls back to the
	// 3-column minimum.
	g := p.grid()
	p.Press = &Press{
		ID: def.ID, Fresh: true, FreshTileRect: tileRect, Spec: spec,
		DownAt: evTime, LiftAt: evTime, Dragging: true,
		GrabDX: toolColW(spec.Cols()) / 2, GrabDY: toolRowH(spec.Height()) / 2,
		Index: len(p.host.ToolsLayoutNow().Cards), CandIndex: -1,
	}
	p.Press.PX, p.Press.PY = p.windowToContent(wx, wy)
	p.Press.LastX, p.Press.LastY, p.Press.LastMove = p.Press.PX, p.Press.PY, evTime
	p.DragCols, p.DragRows = g.cols, g.rows
	p.moveFreshDrag(wx, wy, evTime)
}

// moveFreshDrag maps the pointer into the grid, updates the slot the fresh
// card would take, and shares the panel-shape preview handoff with grid cards.
func (p *Page) moveFreshDrag(wx, wy float32, evTime time.Time) {
	d := p.Press
	if d == nil || !d.Fresh {
		return
	}
	if evTime.IsZero() {
		evTime = time.Now()
	}
	d.PX, d.PY = p.windowToContent(wx, wy)
	d.CardX, d.CardY = d.PX-d.GrabDX, d.PY-d.GrabDY
	d.recordVelocity(d.PX-d.LastX, d.PY-d.LastY, evTime)
	if p.overLibrary() {
		d.Index = -1
		d.CandIndex, d.CandSince = -1, time.Time{}
	} else if i := toolInsertIndexFreshStable(p.host.ToolsLayoutNow().Cards, p.DragCols, d.Spec, d.Index, d.PX, d.PY, p.host.InactiveWidget, &d.CandIndex, &d.CandSince, evTime); i >= 0 {
		d.Index = i
	}
	cursor := mygo.Point{
		X: p.host.PanelFrame().X + int(math.Round(float64(wx))),
		Y: p.host.PanelFrame().Y + int(math.Round(float64(wy))),
	}
	p.syncDragPreviewAt(cursor, evTime)
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// endFreshDragAt commits the fresh card at the slot, or cancels it by flying
// smoothly back to its library tile.
func (p *Page) endFreshDragAt(wx, wy float32, now time.Time) {
	d := p.Press
	if d == nil || !d.Fresh {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	d.PX, d.PY = p.windowToContent(wx, wy)
	d.CardX, d.CardY = d.PX-d.GrabDX, d.PY-d.GrabDY
	if p.overLibrary() {
		d.Index = -1
		d.CandIndex, d.CandSince = -1, time.Time{}
	} else if i := toolInsertIndexFreshStable(p.host.ToolsLayoutNow().Cards, p.DragCols, d.Spec, d.Index, d.PX, d.PY, p.host.InactiveWidget, &d.CandIndex, &d.CandSince, now); i >= 0 {
		d.Index = i
	}
	startX, startY, startScale, startRot, svx, svy := p.captureSettleOrigin(d, now)
	visWinX, visWinY := wx-d.GrabDX, wy-d.GrabDY
	if d.VisReady {
		visWinX, visWinY = d.VisWinX, d.VisWinY
	}
	morphCur := d.DragMorphAt(now)
	if pv := p.Preview.Window(); pv != nil {
		morphCur = pv.morphVal(now)
	}
	p.closeDragPreview()
	inside := d.PX >= 0 && d.PX <= p.StageWNow &&
		d.PY >= p.Scroll.Y && d.PY <= p.Scroll.Y+p.Viewport.H
	if d.Index < 0 || p.overLibrary() || !inside {
		if d.FreshTileRect.W > 0 && d.FreshTileRect.H > 0 && !p.ReduceMotion {
			d.FreshCancel = true
			d.Settling, d.Dragging, d.SettleJump = true, false, false
			d.SettleStartX, d.SettleStartY = visWinX, visWinY
			d.SettleScale, d.SettleRot = startScale, startRot
			d.SettleVX, d.SettleVY = svx, svy
			d.setMorph(morphCur, 0, now)
		} else {
			p.Press = nil
			p.DragCols, p.DragRows = 0, 0
		}
		if p.host.HasWindow() {
			p.host.InvalidatePanel()
		}
		return
	}
	at, spec := d.Index, d.Spec
	if !p.host.MutateToolsInteractive(func(l *layout.Layout) bool {
		l.InsertCardSize(spec.ID, spec.Span, spec.Rows, at)
		return true
	}) {
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
		return
	}
	d.Fresh, d.Dragging, d.Settling, d.SettleJump = false, false, true, false
	d.SettleStartX, d.SettleStartY = startX, startY
	d.SettleScale, d.SettleRot = startScale, startRot
	d.SettleVX, d.SettleVY = svx, svy
	var cells []toolCell
	if p.DragCols > 0 {
		cells = toolGridAt(p.host.ToolsLayout().Cards, p.DragCols, p.host.InactiveWidget).cells
	} else {
		cells = p.grid().cells
	}
	for _, cell := range cells {
		if cell.id == d.ID {
			d.SettleX, d.SettleY = cell.x, cell.y
			break
		}
	}
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// dragTilt is the lifted card's rotation: ±5°, relaxing after 60 ms of a
// still pointer (v2 §7 拿起).
func (p *Page) dragTilt(now time.Time) float32 {
	d := p.Press
	if d == nil || !d.Dragging {
		return 0
	}
	if !d.LastMove.IsZero() && now.Sub(d.LastMove) > 60*time.Millisecond {
		d.VX *= 0.6
	}
	return min(max(d.VX*0.0088, -5), 5)
}

// toolResizeBand is the rubber band that follows the pointer while the
// corner handle drags: accent 75% stroke on a 10% fill, at the card's
// original cell.
func (p *Page) toolResizeBand(c *ui.Context) {
	rs := p.RS
	if rs == nil {
		return
	}
	ui.Box(c.Key("resize-band")).Absolute().Left(rs.CellX).Top(rs.CellY).
		Width(rs.BandW).Height(rs.BandH).Radius(CardRadius).BorderWidth(1.5).
		BorderColor(accent.Alpha(0.75)).Background(accent.Alpha(0.10)).IgnoreInput(true)
}

// beginResize starts a corner drag. The pointer's window position is all
// the gesture needs: the delta stays valid while the panel grows under it.
func (p *Page) beginResize(id string, spec layout.Card, cell toolCell, wx, wy float32) {
	p.cancelGestures()
	p.RS = &Resize{
		ID: id, Orig: spec, StartX: wx, StartY: wy,
		W0: cell.w, H0: cell.h, Cur: [2]int{spec.Cols(), spec.Height()},
		CellX: cell.x, CellY: cell.y, BandW: cell.w, BandH: cell.h,
	}
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// moveResize snaps the free rectangle to the nearest size the card has
// (the current one has 0.15 of stickiness). The packing and the shell
// follow the snapped rectangle; layout.json is untouched.
func (p *Page) moveResize(wx, wy float32) {
	rs := p.RS
	if rs == nil {
		return
	}
	rw := max(float32(70), rs.W0+wx-rs.StartX)
	rh := max(float32(60), rs.H0+wy-rs.StartY)
	rs.BandW, rs.BandH = rw, rh
	ww := (rw + CellGap) / (CellW + CellGap)
	wh := (rh + CellGap) / (CellH + CellGap)
	best, bestD := rs.Cur, math.MaxFloat64
	sizes := p.cardSizes(rs.ID)
	if !slices.Contains(sizes, rs.Cur) {
		// A legacy rectangle stays a resize target until the user picks
		// another shape.
		sizes = append(sizes, rs.Cur)
	}
	for _, s := range sizes {
		d := math.Abs(float64(s[0])-float64(ww)) + math.Abs(float64(s[1])-float64(wh))
		if s[0] == rs.Cur[0] && s[1] == rs.Cur[1] {
			d -= 0.15
		}
		if d < bestD {
			best, bestD = [2]int{s[0], s[1]}, d
		}
	}
	if best != rs.Cur {
		rs.Cur = best
		if p.host.HasWindow() {
			p.host.InvalidatePanel()
		}
	}
}

// endResize writes the snapped size, if it changed, and drops the band.
func (p *Page) endResize() {
	rs := p.RS
	p.RS = nil
	if rs == nil {
		return
	}
	if rs.Cur[0] != rs.Orig.Cols() || rs.Cur[1] != rs.Orig.Height() {
		p.host.MutateToolsInteractive(func(l *layout.Layout) bool {
			l.SetCardSize(rs.ID, rs.Cur[0], rs.Cur[1])
			return true
		})
	}
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// openMenu opens the card's context menu at stage coordinates.
func (p *Page) openMenu(id string, x, y float32) {
	p.cancelGestures()
	p.Menu = &Menu{ID: id, X: x, Y: y}
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// closeMenu closes the card menu.
func (p *Page) closeMenu() {
	if p.Menu == nil {
		return
	}
	p.Menu = nil
	if p.host.HasWindow() {
		p.host.InvalidatePanel()
	}
}

// menuHeight is the menu's height for its card: the size row appears only
// when the card has more than one rectangle.
func menuHeight(sizes int) float32 {
	h := float32(10 + 24*3 + 11) // padding, three items, one separator
	if sizes > 1 {
		h += 38 + 11
	}
	return h
}

// overlay draws the card menu over the whole shell: the page content's
// clip is only as tall as the shell's content, too short for the menu.
func (p *Page) overlay(c *ui.Context, live bool) {
	if !live {
		return
	}
	p.toolChrome(c, live)
	p.drawLiftedCard(c) // above the grid and its chrome, outside every page clip
	if p.EditingMode {
		p.toolLibrary(c, live) // the full-width drawer over the shell's bottom
	}
	p.sysmonPopoverOverlay(c, live)
	p.toolMenuView(c, live)
}

// toolMenuView draws the card menu: the size shapes (smallest area first,
// the current one accent), then the page's verbs. It is a custom menu
// rather than a native one: the shape row is the picker, and a native
// menu cannot hold it; the overlay window also keeps the menu inside the
// panel's glass.
func (p *Page) toolMenuView(c *ui.Context, live bool) {
	m := p.Menu
	if m == nil {
		return
	}
	a, l := p.host, l10n.Loc(c)
	spec := layout.Card{ID: m.ID, Span: 1, Rows: 1}
	if def := p.card(m.ID); def != nil {
		spec.Span, spec.Rows = def.Span, def.Rows
	}
	for _, cc := range a.ToolsLayout().Cards {
		if cc.ID == m.ID {
			spec.Span, spec.Rows = cc.Cols(), cc.Height()
		}
	}
	sizes := p.cardSizes(m.ID)
	if !slices.Contains(sizes, [2]int{spec.Cols(), spec.Height()}) {
		// A layout from an older canvas can hold a rectangle the current
		// size list no longer offers; keep it visible and selectable.
		sizes = append(sizes, [2]int{spec.Cols(), spec.Height()})
	}
	// smallest area first; the array's order stays for cycling elsewhere
	order := slices.Clone(sizes)
	slices.SortStableFunc(order, func(x, y [2]int) int {
		return x[0]*x[1] - y[0]*y[1]
	})
	h := menuHeight(len(order))
	w := float32(188)
	// The menu lives in the shell's coordinates (the page overlay): the
	// page content's own clip is 200 pt tall, too short for the menu.
	x := m.X + p.metrics.SheetPadX
	y := m.Y + p.contentTop()
	x = min(max(x, 4), max(a.PageShellW()-w-4, 4))
	y = min(max(y, 4), max(a.PageShellH()-h-4, 4))
	ui.Box(c.Key("menu-backdrop")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				p.closeMenu()
			}
			return true
		})
	box := ui.Column(c.Key("tool-menu")).Absolute().Left(x).Top(y).Width(w).
		Radius(10).Background(ui.RGBA(42, 42, 46, 0.94)).Border(0.5, ui.RGBA(255, 255, 255, 0.16)).
		Padding(5, 5, 5, 5).Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.4))
	box.Children(func() {
		if len(order) > 1 {
			row := ui.Row(c.Key("menu-sizes")).Height(38).Gap(4).Padding(2, 4, 2, 4)
			row.Children(func() {
				for _, s := range order {
					cur := s[0] == spec.Cols() && s[1] == spec.Height()
					btn := ui.Box(c.Key(fmtInts("menu-size", s))).Width(44).Height(38).Radius(7).Center().
						Label(l.CellSize(s[0], s[1])).Tooltip(l.CellSize(s[0], s[1]))
					if cur {
						btn.Background(accent)
					} else {
						btn.Background(ui.RGBA(255, 255, 255, 0.05))
					}
					if btn.Hovered() && !cur {
						btn.Background(ui.RGBA(255, 255, 255, 0.12))
					}
					btn.Children(func() {
						ui.Box(c).Size(float32(s[0]*11+(s[0]-1)*2), float32(s[1]*9+(s[1]-1)*2)).
							Radius(3).Background(ui.RGBA(255, 255, 255, 0.82))
					})
					if live && btn.Clicked() {
						a.MutateToolsChanged(func(layout *layout.Layout) bool {
							layout.SetCardSize(m.ID, s[0], s[1])
							return true
						})
						p.Menu = nil
					}
				}
			})
			menuSep(c, "menu-sep-1")
		}
		editLabel := l.ToolsMenuEdit()
		if p.EditingMode {
			editLabel = l.ToolsMenuDone()
		}
		p.menuItem(c, "menu-edit", editLabel, false, live, func() {
			next := !p.EditingMode
			p.endEditing()
			p.EditingMode = next
		})
		p.menuItem(c, "menu-pin", l.ToolsMenuPin(), false, live, func() {
			p.pinFromMenu(m.ID)
			p.Menu = nil
		})
		menuSep(c, "menu-sep-2")
		p.menuItem(c, "menu-remove", l.ToolsMenuRemove(), true, live, func() {
			a.MutateToolsChanged(func(layout *layout.Layout) bool {
				layout.RemoveCard(m.ID)
				return true
			})
			p.Menu = nil
		})
	})
}

// menuSep is a menu divider.
func menuSep(c *ui.Context, key string) {
	ui.Box(c.Key(key)).Height(1).Margin(5, 8, 5, 8).Background(ui.RGBA(255, 255, 255, 0.12))
}

// menuItem is one 24pt menu row; danger paints it red until hovered.
func (p *Page) menuItem(c *ui.Context, key, label string, danger, live bool, fn func()) {
	col := ink
	if danger {
		col = ui.Hex("#FF6961")
	}
	row := ui.Row(c.Key(key)).Height(24).Padding(0, 10, 0, 10).Radius(5).
		AlignItems(ui.Center).Label(label).Tooltip(label)
	if row.Hovered() {
		row.Background(accent)
		col = ink
	}
	row.Children(func() {
		p.host.PanelLabel(c, nil, label, 13, 0).TextColor(col)
	})
	ClockSwallow(row)
	if live && row.Clicked() {
		fn()
	}
}

// pinFromMenu pins the card at the screen spot of its current cell,
// clamped to the card's display: the menu's choice keeps the card where
// the user sees it, as the drag-out does.
func (p *Page) pinFromMenu(id string) {
	a := p.host
	g := toolGridFor(a.ToolsLayout().Cards, a.InactiveWidget, p.bandMinCols())
	var cell toolCell
	found := false
	for _, cc := range g.cells {
		if cc.id == id {
			cell, found = cc, true
			break
		}
	}
	if !found {
		return
	}
	spec := layout.Card{ID: id, Span: 1, Rows: 1}
	if def := p.card(id); def != nil {
		spec.Span, spec.Rows = def.Span, def.Rows
	}
	for _, cc := range a.ToolsLayout().Cards {
		if cc.ID == id {
			spec.Span, spec.Rows = cc.Cols(), cc.Height()
		}
	}
	pins := a.Pins()
	disp := a.DisplayID()
	panel := a.PanelFrame()
	x := int(float32(panel.X) + p.Viewport.X + cell.x)
	y := int(float32(panel.Y) + p.Viewport.Y + cell.y - p.Scroll.Y)
	// A pin's window is always one card row high; the row span is stored in
	// pinItem.rows by commitPin for a return to the grid.
	frame := mygo.Rectangle{X: x, Y: y, Width: pins.CardWidth(id, spec.Cols()), Height: pins.CardHeight()}
	frame = geometry.Clamp(frame, pins.Area(disp))
	pins.AddPin(id, spec.Cols(), disp, EdgeFree, frame)
}

// fmtInts is a stable key for a menu size shape.
func fmtInts(prefix string, s [2]int) string {
	return prefix + "-" + strconv.Itoa(s[0]) + "x" + strconv.Itoa(s[1])
}

// LibraryH is the editing drawer's height.
const LibraryH = toolLibraryH
