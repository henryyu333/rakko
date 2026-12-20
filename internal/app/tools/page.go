package tools

// The 工具 page: one grid holding the action cards and the widgets. Cards
// come from layout.json (internal/layout); drawing and per-card behaviour
// live in tools_cards.go. This file owns the adaptive packing (three to
// six columns, one to three drawn rows), the long-press /
// drag-to-reorder gestures, the editing chrome (⊖ badge, arc handle), and
// the page's own actions (the pencil, 完成). The editing drawer, the card
// menu and the corner resize live in tools_edit.go.

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/l10n"
	"rakko/internal/layout"
)

const (
	toolDragSlop = 6 // 普通态拖动超过此距离作废点击
)

// toolMoveSpring moves cards to their new cells after the panel's packing
// changes: 300 ms, Bounce 0.15 (design §2).
var toolMoveSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.15}}

// toolCell is one card's position in content coordinates.
type toolCell struct {
	id   string
	x, y float32
	w, h float32
}

// Press is the pointer session on one card: from the down, through a
// possible long-press or reorder drag, to the settle spring after the
// release. All coordinates are stage content space.
type Press struct {
	ID         string
	DownAt     time.Time
	LiftAt     time.Time // when dragging crossed toolDragSlop (120 ms lift transition)
	DownX      float32   // pointer position at the down (content space)
	DownY      float32
	PX, PY     float32 // latest pointer position
	GrabDX     float32 // pointer offset inside the card at the down
	GrabDY     float32
	CardX      float32 // the card element's rendered left/top this frame
	CardY      float32 //   (the animation's answer, so moves stay aligned)
	CardW      float32
	CardH      float32
	CardScale  float32 // press scale applied to card element (inverted for pointer mapping)
	Dragging   bool    // slop passed: the lifted copy follows the pointer
	Suppress   bool    // moved without edit: the release is not a click
	Settling   bool    // released: flying to the committed cell or back
	SettleJump bool    // the settle channels were Jump'ed to the start
	SettleX    float32
	SettleY    float32
	Index      int       // current insertion index while dragging
	CandIndex  int       // candidate slot index waiting for dwell hysteresis
	CandSince  time.Time // when candIndex became closest

	// A card dragged in from the library has no parked cell: fresh marks
	// it, spec is its default rectangle, freshTileRect is its drawer tile.
	Fresh         bool
	FreshCancel   bool
	FreshTileRect ui.Rect
	Spec          layout.Card
	VX, VY        float32   // pointer velocity in pt/s
	LastX, LastY  float32   // pointer position at the last move
	LastMove      time.Time // time of the last move (tilt relax after 60 ms)

	// Panel <-> preview window morph state (0 = lifted card, 1 = desktop pin).
	MorphFrom float32
	MorphTo   float32
	MorphAt   time.Time

	// Last drawn visual state so release springs directly from screen pixels.
	VisReady     bool
	VisWinX      float32
	VisWinY      float32
	VisW, VisH   float32
	VisScale     float32
	VisRot       float32
	SettleStartX float32
	SettleStartY float32
	SettleStartW float32
	SettleStartH float32
	SettleScale  float32
	SettleRot    float32
	SettleVX     float32
	SettleVY     float32
}

func (d *Press) LiftProgress(now time.Time, reduce bool) float32 {
	if reduce || d.LiftAt.IsZero() {
		return 1
	}
	p := float32(now.Sub(d.LiftAt)) / float32(DurLift)
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		return 1
	}
	inv := 1 - p
	return 1 - inv*inv*inv
}

func (d *Press) setMorph(from, to float32, at time.Time) {
	d.MorphFrom, d.MorphTo, d.MorphAt = from, to, at
}

func (d *Press) DragMorphAt(now time.Time) float32 {
	return DragMorphValue(d.MorphFrom, d.MorphTo, d.MorphAt, now, false)
}

func (d *Press) cardLocalToStage(lx, ly float32) (float32, float32) {
	s := d.CardScale
	if s <= 0 {
		s = 1
	}
	if d.CardW > 0 && d.CardH > 0 {
		lx = d.CardW/2 + (lx-d.CardW/2)*s
		ly = d.CardH/2 + (ly-d.CardH/2)*s
	}
	return d.CardX + lx, d.CardY + ly
}

func (d *Press) recordVelocity(dx, dy float32, evTime time.Time) {
	if dx == 0 && dy == 0 {
		return
	}
	if !d.LastMove.IsZero() {
		dt := evTime.Sub(d.LastMove).Seconds()
		if dt < 0.004 {
			dt = 0.008
		}
		d.VX = d.VX*0.75 + (dx/float32(dt))*0.25
		d.VY = d.VY*0.75 + (dy/float32(dt))*0.25
	}
	d.LastX, d.LastY, d.LastMove = d.PX, d.PY, evTime
}

// Page is the card grid page.
type Page struct {
	host    PageHost
	f       *Feature
	metrics PageMetrics
	catalog []Card
	byID    map[string]*Card

	// headlessPreview lets a fixture drive the preview windows without a
	// native window. Production never sets it.
	headlessPreview bool

	Scroll   ui.ScrollState
	Viewport ui.Rect      // previous frame's scroll viewport, in window coordinates
	Preview  PreviewStack // transient drag window; absent from layout and live pins

	EditingMode bool
	Press       *Press
	SkipClick   bool   // the last release was a suppressed press, not a tap
	JiggleID    string // card shaking for 无可执行项
	JiggleAt    time.Time
	TapX        float32 // the last card tap's press, in stage content space
	TapY        float32

	// A reorder drag pins the grid's columns where it began and may only
	// add rows: the panel must not follow the pointer sideways.
	DragCols int
	DragRows int

	// The resize gesture, the library's own scroll position and the card
	// context menu (nil while closed).
	RS              *Resize
	LibScroll       ui.ScrollState
	LibScrollTarget float32
	Menu            *Menu
	LP              *LibPress
	ChromeAt        time.Time // first frame in editing, for the chrome's pop
	LibraryRect     ui.Rect   // the drawn drawer's window rectangle
	StageWNow       float32   // the drawn grid width, for hit tests outside grid()
	// reduceMotion is the window's preference, cached for the input paths
	// that run outside a build.
	ReduceMotion bool

	SysmonHoveredThisFrame bool
	SysmonPopOpen          bool
	SysmonPopHovered       bool
	SysmonCellRect         ui.Rect
}

// NewPage builds the tool page from the shell's contract, the tool
// widgets' feature, and the cards other features contribute.
func NewPage(host PageHost, f *Feature, providers ...CardProvider) *Page {
	p := &Page{host: host, f: f, metrics: host.Metrics()}
	p.catalog = append(p.localCards(), providerCards(providers)...)
	slices.SortStableFunc(p.catalog, func(a, b Card) int { return a.Order - b.Order })
	p.byID = make(map[string]*Card, len(p.catalog))
	for i := range p.catalog {
		def := &p.catalog[i]
		if def.Rows < 1 {
			def.Rows = 1
		}
		if def.Span < 1 {
			def.Span = 1
		}
		p.byID[def.ID] = def
	}
	return p
}

// card is the catalogue entry for id, or nil for an id this build cannot
// draw.
func (p *Page) card(id string) *Card { return p.byID[id] }

// catalogCards is the catalogue in library order.
func (p *Page) catalogCards() []Card { return p.catalog }

// providerCards flattens the providers' cards.
func providerCards(providers []CardProvider) []Card {
	var out []Card
	for _, pr := range providers {
		out = append(out, pr.ToolCards()...)
	}
	return out
}

// InactiveWidget reports an id that is in layout.json but takes no cell
// right now: an unknown id, or a widget whose feature is off.
func (p *Page) InactiveWidget(id string) bool {
	def := p.card(id)
	if def == nil {
		return true
	}
	return def.Kind == CardWidget && def.Available != nil && !def.Available()
}

// gridCards is the card list the grid packs now: the stored order, the
// order a reorder previews, or the order with a library card at the
// pointer's slot. A resize shows its transient rectangle before it is
// saved. It records the preview's insertion index so the release commits
// the cell the pointer last meant.
func (p *Page) gridCards() ([]layout.Card, int) {
	l := p.host.ToolsLayoutNow()
	d := p.Press
	if d == nil || !p.EditingMode || (!d.Dragging && !d.Settling) {
		return p.withResize(l.Cards), 0
	}
	if d.Settling {
		if !d.FreshCancel && p.DragCols > 0 {
			return p.withResize(l.Cards), p.DragCols
		}
		return p.withResize(l.Cards), 0
	}
	cols := p.DragCols
	if cols <= 0 {
		cols = MinCols
	}
	if p.overLibrary() {
		d.Index = -1
		return p.withResize(l.Cards), cols
	}
	now := time.Now()
	if d.Fresh {
		if ins := toolInsertIndexFreshStable(l.Cards, cols, d.Spec, d.Index, d.PX, d.PY, p.host.InactiveWidget, &d.CandIndex, &d.CandSince, now); ins >= 0 {
			d.Index = ins
		}
		d.Index = max(0, min(d.Index, len(l.Cards)))
		out := make([]layout.Card, 0, len(l.Cards)+1)
		out = append(out, l.Cards[:d.Index]...)
		out = append(out, d.Spec)
		out = append(out, l.Cards[d.Index:]...)
		return p.withResize(out), cols
	}
	if ins := toolInsertIndexStable(l.Cards, cols, d.ID, d.Index, d.PX, d.PY, p.host.InactiveWidget, &d.CandIndex, &d.CandSince, now); ins >= 0 {
		d.Index = ins
		return p.withResize(toolVirtualCards(l.Cards, d.ID, ins)), cols
	}
	return p.withResize(l.Cards), cols
}

// withResize overlays the live resize rectangle on the stored list.
func (p *Page) withResize(cards []layout.Card) []layout.Card {
	if p.RS == nil {
		return cards
	}
	out := slices.Clone(cards)
	for i := range out {
		if out[i].ID == p.RS.ID {
			out[i].Span, out[i].Rows = p.RS.Cur[0], p.RS.Cur[1]
		}
	}
	return out
}

// grid is the packing the page shows: the narrowest ladder rung that holds
// the cards, widened for the band's ears. A reorder drag pins its starting
// columns and may only grow rows.
func (p *Page) grid() toolGrid {
	cards, locked := p.gridCards()
	if locked > 0 {
		g := toolGridAt(cards, locked, p.host.InactiveWidget)
		// Rows are cumulative during one drag: once the preview has needed
		// a third row, moving the card back must not make the shell and
		// the drawer jump upward under the pointer.
		if g.rows > p.DragRows {
			p.DragRows = g.rows
		}
		if p.DragRows > g.rows {
			g.rows, g.vis = p.DragRows, min(p.DragRows, MaxRows)
		}
		return g
	}
	return toolGridFor(cards, p.host.InactiveWidget, p.bandMinCols())
}

// width is the shell width the page needs now (pageWidth).
func (p *Page) width() float32 { return toolPanelW(p.grid().cols, p.metrics.SheetPadX) }

// height is the shell height the page needs now (pageHeight): the grid's
// rows plus the 80pt card library while editing.
func (p *Page) height() float32 {
	h := toolPanelH(p.grid().vis, p.metrics)
	if p.EditingMode {
		h += toolLibraryH
	}
	return h
}

// maxSize is the largest shell the page can ask for, for the session
// frame: six columns, three rows, and the 80pt card library under them.
func (p *Page) maxSize() (float32, float32) {
	return toolPanelW(MaxCols, p.metrics.SheetPadX), toolPanelH(MaxRows, p.metrics) + toolLibraryH
}

// maxSizeWithin is the widest tools page whose tallest state still fits
// limit: the six-column width is kept, and the row count picks the largest
// grid (with or without the library) that fits the island side.
func (p *Page) maxSizeWithin(limit float32) (float32, float32) {
	w := toolPanelW(MaxCols, p.metrics.SheetPadX)
	best := float32(0)
	for rows := 1; rows <= MaxRows; rows++ {
		for _, editing := range []bool{false, true} {
			h := toolPanelH(rows, p.metrics)
			if editing {
				h += toolLibraryH
			}
			if h <= limit {
				best = max(best, h)
			}
		}
	}
	if best == 0 {
		return w, toolPanelH(1, p.metrics)
	}
	return w, best
}

// bandMinCols is the narrowest panel that still leaves the band wide
// enough for its live chips. The band has priority over the cards' own
// width: a countdown or stopwatch that would ellipsize widens the panel,
// and the extra columns stay empty.
func (p *Page) bandMinCols() int {
	need := p.host.BandEarNeed()
	for cols := MinCols; cols <= MaxCols; cols++ {
		if p.host.BandEarWidth(toolPanelW(cols, p.metrics.SheetPadX)) >= need {
			return cols
		}
	}
	return MaxCols
}

// cancelGestures ends every pointer session the page may hold — a card
// press or drag, the library tile's press, a corner resize, the desktop
// preview window — and closes the card menu. Each of them keeps the overlay
// taking the mouse on Windows (toolsDragActive), so a path that abandons a
// gesture must drop all of them, not only the ones it started.
func (p *Page) cancelGestures() {
	p.closeDragPreview()
	p.closeMenu()
	p.Press, p.LP, p.RS = nil, nil, nil
	p.DragCols, p.DragRows = 0, 0
}

// endEditing leaves the editing mode with no gesture left behind.
func (p *Page) endEditing() {
	p.cancelGestures()
	p.EditingMode = false
	p.JiggleID = ""
	p.ChromeAt = time.Time{}
	p.SysmonHoveredThisFrame = false
	p.SysmonPopOpen = false
	p.SysmonPopHovered = false
	if p.host != nil && p.f.sysmon != nil {
		p.f.sysmon.SetPopoverOpen(false)
	}
}

// actions is the page's own row: the pencil, or 完成 while editing.
func (p *Page) actions(c *ui.Context) []ui.Element {
	a := p.host
	live := a.CurrentPage() == "tools"
	if p.EditingMode {
		return []ui.Element{p.toolDoneButton(c, live, "edit-done")}
	}
	b := a.IconButton(c, "edit", pencilSymbol, l10n.Loc(c).ToolsEdit())
	if live && b.Clicked() {
		p.EditingMode = true
		p.Menu = nil
	}
	return []ui.Element{b}
}

// toolDoneButton is the 完成 pill at the page's action row.
func (p *Page) toolDoneButton(c *ui.Context, live bool, key string) ui.Element {
	h := p.metrics.PageActionH
	b := ui.Row(c.Key(key)).Height(h).Padding(0, 10, 0, 10).Radius(h / 2).
		Background(accent).Center().Label(l10n.Loc(c).Done())
	if live && b.Clicked() {
		p.endEditing()
	}
	b.Children(func() {
		p.host.PanelLabel(c, nil, l10n.Loc(c).Done(), 12, 600).TextColor(ink)
	})
	return b
}

// libraryCards are the drawer's cards: everything the catalogue still
// offers that is neither in the grid nor on the desktop, in catalogue
// order. available keeps a feature that is off out (AI 用量).
func (p *Page) libraryCards() []Card {
	var out []Card
	for _, def := range p.catalogCards() {
		if def.Available != nil && !def.Available() || p.placed(def.ID) {
			continue
		}
		out = append(out, def)
	}
	return out
}

// placed reports whether a card is in the grid or pinned to the desktop.
func (p *Page) placed(id string) bool {
	for _, c := range p.host.ToolsLayout().Cards {
		if c.ID == id && !p.host.InactiveWidget(id) {
			return true
		}
	}
	if p.host.IsPinned(id) {
		return true
	}
	return false
}

// body is the page's content box: the card grid at the width its packing
// needs, the card library under it while editing, and the lifted card on
// top of both.
func (p *Page) body(c *ui.Context, _ bool, live bool) ui.Element {
	p.SysmonHoveredThisFrame = false
	g := p.grid()
	editing := p.EditingMode
	p.ReduceMotion = c.Preferences().ReduceMotion
	if editing && p.ChromeAt.IsZero() {
		p.ChromeAt = c.Now()
	} else if !editing {
		p.ChromeAt = time.Time{}
	}
	d := p.Press
	contentH := float32(0)
	for _, cell := range g.cells {
		contentH = max(contentH, cell.y+cell.h)
	}
	stageW := float32(g.cols)*CellW + float32(g.cols-1)*CellGap
	p.StageWNow = stageW
	return ui.Column(c.Key("tools-stage")).Grow(1).MinHeight(0).Children(func() {
		scroll := ui.Scroll(c.Key("cards")).Grow(1).MinHeight(0).TrackScroll(&p.Scroll)
		p.Viewport = scroll.Bounds()
		// The visible drawer is drawn over the shell; the grid keeps this
		// spacer so a card can never sit under the drawer.
		scroll.PointerPosition() // pointer tracking: the wheel and the rails
		scroll.Children(func() {
			// A box in normal flow carries the grid's real height: an
			// absolute child of the scroll itself counts toward neither
			// the scrollable content nor the offset, so a grid past the
			// visible rows could neither scroll nor be reached.
			ui.Box(c.Key("cards-stack")).Width(stageW).Height(contentH).Children(func() {
				if d != nil && d.Dragging && d.Index >= 0 && !p.overLibrary() && p.slotShows() {
					for _, cell := range g.cells {
						if cell.id == d.ID {
							p.toolSlot(c, cell, d)
							break
						}
					}
				}
				for _, cell := range g.cells {
					// The grid never blurs: the cards are the content, and
					// a row cut by the viewport stays as sharp as the rest
					// (the tray and clipboard pages keep the edge melt).
					p.toolCell(c, cell, editing, live)
				}
				if p.RS != nil {
					p.toolResizeBand(c)
				}
			})
		})
		if editing {
			ui.Box(c.Key("library-space")).FillWidth().Height(toolLibraryH)
		}
	})
}

// overlayOrigin is the window point the page overlay's (0, 0) sits at: the
// shell's top-left. The page body starts at p.contentTop() below the shell's
// top and p.metrics.SheetPadX in from its left, and viewport is that body's scroll box in
// window coordinates.
func (p *Page) overlayOrigin() (float32, float32) {
	return p.Viewport.X - p.metrics.SheetPadX, p.Viewport.Y - p.contentTop()
}

// drawLiftedCard draws the dragged card in the panel window's top-most layer
// (outside page-content and shell clips) while the pointer stays inside the
// panel's drawn shape, and drives the fly-back animation of a cancelled
// library-tile drag.
func (p *Page) drawLiftedCard(c *ui.Context) {
	d := p.Press
	if d == nil {
		return
	}
	if d.FreshCancel && d.Settling {
		p.drawFreshCancel(c, d)
		return
	}
	if !d.Dragging || p.Preview.Window() != nil {
		return
	}
	now := c.Now()
	spec := p.dragSpec(d.ID)
	cardW := p.host.Pins().CardWidth(d.ID, spec.Cols())
	liftK := d.LiftProgress(now, p.ReduceMotion)
	m := DragMorphValue(d.MorphFrom, d.MorphTo, d.MorphAt, now, p.ReduceMotion)
	tilt := p.dragTilt(now)
	if p.ReduceMotion {
		tilt = 0
	}
	v := ComputeDragCardVisual(spec, cardW, d.GrabDX, d.GrabDY, liftK, m, p.ReduceMotion)
	left := p.Viewport.X + d.PX - v.CurGrabX
	top := p.Viewport.Y + d.PY - p.Scroll.Y - v.CurGrabY
	d.VisReady = true
	d.VisWinX, d.VisWinY, d.VisW, d.VisH = left, top, v.W, v.H
	d.VisScale, d.VisRot = v.Scale, tilt
	ox, oy := p.overlayOrigin()
	p.DrawDragCard(c, spec, "tools-lift", cardW, left-ox, top-oy, v, m, tilt)
	c.AnimationFrame()
}

func (p *Page) drawFreshCancel(c *ui.Context, d *Press) {
	if reduceMotion(c) || d.FreshTileRect.W <= 0 || d.FreshTileRect.H <= 0 {
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
		return
	}
	spec := p.dragSpec(d.ID)
	cardW := p.host.Pins().CardWidth(d.ID, spec.Cols())
	m := DragMorphValue(d.MorphFrom, 0, d.MorphAt, c.Now(), p.ReduceMotion)
	v := ComputeDragCardVisual(spec, cardW, d.GrabDX, d.GrabDY, 1, m, p.ReduceMotion)
	ox, oy := p.overlayOrigin()
	tx := d.FreshTileRect.X + (d.FreshTileRect.W-v.W)/2 - ox
	ty := d.FreshTileRect.Y + (d.FreshTileRect.H-v.H)/2 - oy
	fly := ui.Box(c.Key("tools-fresh-cancel")).Absolute().IgnoreInput(true)
	var vx, vy float32
	if !d.SettleJump {
		fly.Jump("fx", d.VisWinX-ox)
		fly.Jump("fy", d.VisWinY-oy)
		fly.Jump("fsc", d.SettleScale)
		fly.Jump("frot", d.SettleRot)
		fly.Jump("fop", 1)
		vx, vy = d.SettleVX, d.SettleVY
		d.SettleJump = true
	}
	fx := fly.AnimateTo("fx", tx, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15, Velocity: vx}})
	fy := fly.AnimateTo("fy", ty, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15, Velocity: vy}})
	fsc := fly.AnimateTo("fsc", 0.72, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	frot := fly.AnimateTo("frot", 0, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	fop := fly.AnimateTo("fop", 0, ui.Animation{Duration: DurSettle, Ease: ui.EaseOut})
	v.Scale = fsc
	card := p.DrawDragCard(c, spec, "tools-lift", cardW, fx, fy, v, m, frot)
	card.Opacity(fop)
	if fly.Settled("fx") && fly.Settled("fy") && fly.Settled("fsc") && fly.Settled("frot") {
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
	}
}

// slotShows reports whether the dashed landing slot belongs in this frame:
// visible whenever the panel itself draws the lifted copy (no desktop preview
// window is up).
func (p *Page) slotShows() bool {
	return p.Preview.Window() == nil
}

// overLibrary reports whether the pointer is below the grid's viewport,
// where the editing drawer sits: a reorder there means removal, and a
// fresh library drag there is cancelled on release.
func (p *Page) overLibrary() bool {
	d := p.Press
	if d == nil || p.Viewport.H <= 0 {
		return false
	}
	// Use the drawer's own drawn window rectangle, converted into the
	// grid's content coordinates. Building it from pageShellH alone missed
	// the panel's top offset (38pt on an island) and shifted every hit.
	r := p.LibraryRect
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	x0 := r.X - p.Viewport.X + p.Scroll.X
	y0 := r.Y - p.Viewport.Y + p.Scroll.Y
	return d.PX >= x0 && d.PX <= x0+r.W && d.PY >= y0 && d.PY <= y0+r.H
}

// toolSlot is the dashed placeholder at the cell the dragged card would
// take. It follows the same spring as the cards that make room for it.
func (p *Page) toolSlot(c *ui.Context, cell toolCell, d *Press) {
	slot := ui.Box(c.Key("tool-slot")).Absolute().Width(cell.w).Height(cell.h).
		Radius(CardRadius).BorderWidth(1.5).BorderColor(ui.RGBA(255, 255, 255, 0.22)).
		BorderStyle(ui.BorderDashed).Background(ui.RGBA(255, 255, 255, 0.025)).IgnoreInput(true)
	var x, y float32
	if reduceMotion(c) {
		x, y = slot.Jump("sx", cell.x), slot.Jump("sy", cell.y)
	} else {
		x = slot.AnimateTo("sx", cell.x, toolMoveSpring)
		y = slot.AnimateTo("sy", cell.y, toolMoveSpring)
	}
	slot.Left(x).Top(y)
}

// toolCell draws one packed cell: a parked card (in-flow, possibly a
// reorder's invisible press target), or the card itself. A fresh library
// card has no cell of its own: the slot and the lifted copy show it.
func (p *Page) toolCell(c *ui.Context, cell toolCell, editing, live bool) {
	d := p.Press
	if d != nil && d.Fresh && d.ID == cell.id {
		return
	}
	spec := p.cardSpec(cell)
	parked := d != nil && d.ID == cell.id && (d.Dragging || d.Settling)
	card := p.Card(c, spec, surfFor(editing))
	cx, cy := cell.x, cell.y
	switch {
	case parked && d.Settling:
		sw, sh := p.toolSettle(c, card, d, cell)
		card.Absolute().Width(sw).Height(sh)
		cx, cy = d.CardX, d.CardY
	case parked:
		// Keep the invisible capture element directly at cell.x, cell.y so
		// event-to-stage mapping never drifts behind a spring during slot swaps.
		cx, cy = cell.x, cell.y
		d.CardX, d.CardY = cx, cy
		card.Absolute().Left(cx).Top(cy).Width(cell.w).Height(cell.h).Opacity(0)
	default:
		// A card follows a re-packed grid on the design's 300 ms spring;
		// Reduce Motion puts it in its new cell at once.
		if reduceMotion(c) {
			card.Jump("cx", cell.x)
			card.Jump("cy", cell.y)
		} else {
			cx = card.AnimateTo("cx", cell.x, toolMoveSpring)
			cy = card.AnimateTo("cy", cell.y, toolMoveSpring)
		}
		card.Absolute().Left(cx).Top(cy).Width(cell.w).Height(cell.h)
	}
	if live {
		if cell.id == "sysmon" && !editing && !parked {
			_, _, over := card.PointerPosition()
			if over {
				p.SysmonHoveredThisFrame = true
				p.SysmonCellRect = ui.Rect{
					X: p.metrics.SheetPadX + cx,
					Y: p.contentTop() + cy - p.Scroll.Y,
					W: cell.w,
					H: cell.h,
				}
			}
		}
		p.toolCardInput(c, card, cell, cx, cy, editing, live)
	}
}

// surfFor picks the card surface: glyph-only while editing.
func surfFor(editing bool) Surface {
	if editing {
		return SurfaceEdit
	}
	return SurfacePanel
}

// toolCardInput wires the pointer: down starts a press, move past the
// slop reorders in edit or kills the click outside it, up drops or lands,
// and the long-press deadline turns editing on. ox, oy are the card's
// drawn position: a card still springing into its cell must map the press
// from where it is painted, not from the cell it is heading for.
func (p *Page) toolCardInput(c *ui.Context, card ui.Element, cell toolCell, ox, oy float32, editing, live bool) {
	a := p.host
	card.PointerPosition() // interactive: a hit-test and tracking target
	card.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button == 1 {
				p.openMenu(cell.id, ox+ev.X, oy+ev.Y-p.Scroll.Y)
				return true
			}
			if ev.Button != 0 {
				return false
			}
			p.closeMenu()
			if p.Press != nil {
				return false
			}
			d := &Press{
				ID: cell.id, DownAt: ev.Time,
				DownX: ox + ev.X, DownY: oy + ev.Y,
				PX: ox + ev.X, PY: oy + ev.Y,
				GrabDX: ev.X, GrabDY: ev.Y,
				CardX: ox, CardY: oy,
				CardW: cell.w, CardH: cell.h, CardScale: 1,
				LastX: ox + ev.X, LastY: oy + ev.Y,
				CandIndex: -1,
			}
			p.Press = d
			c.AnimationFrame() // the long-press deadline needs frames
			return true
		case ui.InputPointerMove:
			defer p.syncDragPreviewAt(p.toolPointer(ev), ev.Time)
			d := p.Press
			if d == nil || d.ID != cell.id || d.Settling {
				return d != nil && d.ID == cell.id && d.Settling
			}
			d.PX, d.PY = d.cardLocalToStage(ev.X, ev.Y)
			if d.Dragging {
				d.recordVelocity(d.PX-d.LastX, d.PY-d.LastY, ev.Time)
				if p.overLibrary() {
					d.Index = -1
					d.CandIndex, d.CandSince = -1, time.Time{}
				} else if ins := toolInsertIndexStable(a.ToolsLayout().Cards, p.DragCols, d.ID, d.Index, d.PX, d.PY, a.InactiveWidget, &d.CandIndex, &d.CandSince, ev.Time); ins >= 0 {
					d.Index = ins
				}
				return true
			}
			if hypot(d.PX-d.DownX, d.PY-d.DownY) <= toolDragSlop {
				return true
			}
			if p.EditingMode {
				// The grid's width is pinned where the drag began: only
				// rows may grow while the pointer moves.
				g := p.grid()
				p.DragCols, p.DragRows = g.cols, g.rows
				d.Dragging = true
				d.LiftAt = ev.Time
				d.LastX, d.LastY, d.LastMove = d.PX, d.PY, ev.Time
				d.CandIndex, d.CandSince = -1, time.Time{}
				d.Index = toolInsertIndexStable(a.ToolsLayout().Cards, p.DragCols, d.ID, -1, d.PX, d.PY, a.InactiveWidget, nil, nil, ev.Time)
				if d.Index < 0 {
					d.Index = len(a.ToolsLayout().Cards) - 1
				}
			} else {
				d.Suppress = true
			}
			return true
		case ui.InputPointerUp:
			d := p.Press
			if d == nil || d.ID != cell.id {
				return false
			}
			if ev.Canceled {
				// The system took the release (⌘Tab, a gesture, a menu):
				// undo the press rather than commit its drop or tap.
				p.cancelGestures()
				return true
			}
			if d.Settling {
				return true
			}
			if d.Dragging {
				d.PX, d.PY = d.cardLocalToStage(ev.X, ev.Y)
				p.syncDragPreviewAt(p.toolPointer(ev), ev.Time)
				p.toolCardDropAt(d, p.toolPointer(ev), ev.Time)
				return true
			}
			p.SkipClick = d.Suppress // a moved press never becomes a tap
			p.TapX, p.TapY = d.DownX, d.DownY
			p.Press = nil
			return true
		}
		return false
	})
	// The long-press deadline is checked at build time: a still press asks
	// for every frame until it crosses the slop or editing starts, so the
	// deadline fires on the frame clock even when nothing else animates.
	if d := p.Press; d != nil && d.ID == cell.id && !d.Dragging && !d.Settling && !d.Suppress && !p.EditingMode {
		c.AnimationFrame()
		if c.Now().Sub(d.DownAt) >= DurLongPress {
			p.EditingMode = true
			d.Suppress = true // this press only entered edit; no click, no drag yet
		}
	}
	if !editing && live && card.Clicked() {
		if p.SkipClick {
			p.SkipClick = false
		} else {
			p.toolCardTappedAt(cell.id, cell, p.TapX, p.TapY)
		}
	}
}

// toolCardTapped runs the card's own action: an action card works on the
// tray's selection (design §3: 对托盘页当前选中的项目执行), a widget card
// does what its whole-card tap has always meant (keep-awake toggles, the
// clipboard card copies its newest capture, AI 用量 opens its page) —
// the music card opens the home page: its transport buttons and rails own
// their presses, and a tap beside them is never a play toggle.
// A card with nothing to act on jiggles with the hint.
func (p *Page) toolCardTapped(id string) {
	a := p.host
	if p.EditingMode {
		return
	}
	if def := p.card(id); def != nil && def.Kind == CardWidget && def.ID == "playing" {
		// The transport and the rails own their own presses; a tap on the
		// card itself opens the home page and its player.
		a.OpenHomePage()
		return
	}
	if a.CardTap(id) {
		return
	}
	p.JiggleID, p.JiggleAt = id, time.Now()
	a.CardTapFeedback()
}

// toolCardTappedAt is a click with its press position: the 2 × 1
// countdown's idle reading opens the custom length editor, while a press
// elsewhere on the card starts it (v3 §5). Pins keep the plain tap.
func (p *Page) toolCardTappedAt(id string, cell toolCell, x, y float32) {
	if id == "timer" && p.f.clock != nil && p.f.clock.Idle() &&
		cell.w > toolColW(1)+1 && y <= cell.y+CardPad+CardRowH+4 && x >= cell.x+cell.w*0.45 {
		p.f.clock.BeginEdit(p.f.clock.Now())
		return
	}
	if id == "sysmon" && !p.EditingMode {
		span := 2
		if cell.w <= toolColW(1)+1 {
			span = 1
		}
		p.host.RunSysMonTap(span)
		return
	}
	p.toolCardTapped(id)
}

func hypot(dx, dy float32) float64 {
	return math.Hypot(float64(dx), float64(dy))
}

// captureSettleOrigin reads the lifted card's current on-screen position,
// scale, tilt, and pointer velocity right before release so the settle
// spring continues smoothly from the rendered pixels with no snap.
func (p *Page) captureSettleOrigin(d *Press, now time.Time) (startX, startY, startScale, startRot, svx, svy float32) {
	startX, startY = d.PX-d.GrabDX, d.PY-d.GrabDY
	startScale = 1
	if !p.ReduceMotion {
		startScale = 1 + 0.04*d.LiftProgress(now, p.ReduceMotion)
	}
	startRot = p.dragTilt(now)
	if p.ReduceMotion {
		startRot = 0
	}
	d.SettleStartW, d.SettleStartH = 0, 0
	if d.VisReady {
		startX = d.VisWinX - p.Viewport.X
		startY = d.VisWinY - p.Viewport.Y + p.Scroll.Y
		startScale = d.VisScale
		startRot = d.VisRot
		if d.VisW > 0 && d.VisH > 0 {
			d.SettleStartW, d.SettleStartH = d.VisW, d.VisH
		}
	}
	if !d.LastMove.IsZero() && now.Sub(d.LastMove) <= 60*time.Millisecond {
		svx = min(max(d.VX, -2400), 2400)
		svy = min(max(d.VY, -2400), 2400)
	}
	return startX, startY, startScale, startRot, svx, svy
}

// toolCardDropAt ends a reorder: inside the panel it commits the index shown
// during the drag, outside the panel it pins the card to the desktop
// (design §2 把卡片拖出面板边缘 = 固定到桌面), elsewhere it flies back.
func (p *Page) toolCardDropAt(d *Press, cursor mygo.Point, now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	startX, startY, startScale, startRot, svx, svy := p.captureSettleOrigin(d, now)
	defer p.closeDragPreview()
	a := p.host
	if p.EditingMode && p.overLibrary() {
		// The library is the removal target: a reorder dropped there
		// leaves the page; a library card released there is simply
		// cancelled.
		if !d.Fresh {
			a.MutateToolsInteractive(func(l *layout.Layout) bool {
				l.RemoveCard(d.ID)
				return true
			})
		}
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
		return
	}
	panel := a.Pins().PanelDropRect()
	inPanel := geometry.Contains(cursor, panel)
	viewH := p.Viewport.H
	if viewH <= 0 {
		viewH = p.host.PageContentHeight()
	}
	inViewport := d.PX >= 0 && d.PX <= p.stageW() &&
		d.PY >= p.Scroll.Y-0.5 && d.PY <= p.Scroll.Y+viewH+0.5
	// Commit the reorder if released inside the panel (or inside the viewport)
	// and not beyond the scroll range on an overflow drag-out.
	target := toolCell{id: d.ID, x: d.CardX, y: d.CardY}
	if inViewport || inPanel {
		if ins := d.Index; ins >= 0 {
			a.MutateToolsInteractive(func(l *layout.Layout) bool {
				l.MoveCard(d.ID, ins)
				return true
			})
		}
		// Keep p.DragCols locked throughout the settle flight so the target cell
		// matches the dashed slot shown during the drag; toolSettle unlocks
		// dragCols once the card lands.
		cols := p.DragCols
		var cells []toolCell
		if cols > 0 {
			cells = toolGridAt(a.ToolsLayout().Cards, cols, a.InactiveWidget).cells
		} else {
			cells = toolGridFor(a.ToolsLayout().Cards, a.InactiveWidget, p.bandMinCols()).cells
		}
		for _, cell := range cells {
			if cell.id == d.ID {
				target = cell
				break
			}
		}
	} else {
		spec := p.dragSpec(d.ID)
		span, w := spec.Cols(), p.host.Pins().CardWidth(d.ID, spec.Cols())
		pins := a.Pins()
		disp := pins.DisplayAt(cursor)
		area := pins.Area(disp)
		edge := pins.ReleaseEdge(cursor, area)
		frame := PinFrameUnder(cursor, d.GrabDX, d.GrabDY, toolColW(spec.Cols()), toolRowH(spec.Height()), w)
		if edge != EdgeFree {
			frame = pins.StripFrame(edge, area, cursor.Y) // the 24 pt edge rule, same as pin drags
		}
		var committed bool
		if it := p.Preview.Take(); it != nil {
			committed = pins.CommitPreview(it.Item, d.ID, span, disp, edge, frame, edge == EdgeFree)
			if !committed {
				it.Item.Close()
			}
		} else {
			committed = pins.AddPin(d.ID, span, disp, edge, frame)
		}
		if committed {
			p.Press = nil // the parked cell is gone: no settle back
			p.DragCols, p.DragRows = 0, 0
			return
		}
		// The failed write kept the grid unchanged; fly back to its cell.
		p.DragCols, p.DragRows = 0, 0
		for _, cell := range toolGridFor(a.ToolsLayout().Cards, a.InactiveWidget, p.bandMinCols()).cells {
			if cell.id == d.ID {
				target = cell
				break
			}
		}
	}
	d.Settling, d.Dragging, d.SettleJump = true, false, false
	d.SettleStartX, d.SettleStartY = startX, startY
	d.SettleScale, d.SettleRot = startScale, startRot
	d.SettleVX, d.SettleVY = svx, svy
	d.SettleX, d.SettleY = target.x, target.y
}

// stageW is the grid's content width in the packing it shows now.
func (p *Page) stageW() float32 {
	g := p.grid()
	return float32(g.cols)*CellW + float32(g.cols-1)*CellGap
}

// toolSettle animates the released card from its visual position and velocity
// to its committed cell. The press clears once the flight rests: Settled, not
// Arrived — Arrived reports only the frame a moving value comes to rest, so a
// flight that starts at its goal never moves and never arrives.
func (p *Page) toolSettle(c *ui.Context, card ui.Element, d *Press, cell toolCell) (float32, float32) {
	if reduceMotion(c) {
		card.Jump("cx", d.SettleX)
		card.Jump("cy", d.SettleY)
		card.Jump("cw", cell.w)
		card.Jump("ch", cell.h)
		card.Jump("sc", 1)
		card.Jump("rot", 0)
		card.Left(d.SettleX).Top(d.SettleY)
		d.CardX, d.CardY = d.SettleX, d.SettleY
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
		return cell.w, cell.h
	}
	var vx, vy float32
	if !d.SettleJump {
		sw0, sh0 := d.SettleStartW, d.SettleStartH
		if sw0 <= 0 {
			sw0 = cell.w
		}
		if sh0 <= 0 {
			sh0 = cell.h
		}
		card.Jump("cx", d.SettleStartX)
		card.Jump("cy", d.SettleStartY)
		card.Jump("cw", sw0)
		card.Jump("ch", sh0)
		card.Jump("sc", d.SettleScale)
		card.Jump("rot", d.SettleRot)
		vx, vy = d.SettleVX, d.SettleVY
		d.SettleJump = true
	}
	cx := card.AnimateTo("cx", d.SettleX, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15, Velocity: vx}})
	cy := card.AnimateTo("cy", d.SettleY, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15, Velocity: vy}})
	cw := card.AnimateTo("cw", cell.w, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	ch := card.AnimateTo("ch", cell.h, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	sc := card.AnimateTo("sc", 1, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	rot := card.AnimateTo("rot", 0, ui.Animation{Spring: ui.SpringOptions{Duration: DurSettle, Bounce: 0.15}})
	card.Left(cx).Top(cy).Scale(sc, sc).Rotate(rot).TransformOrigin(0.5, 0.5)
	d.CardX, d.CardY = cx, cy
	if card.Settled("cx") && card.Settled("cy") && card.Settled("cw") && card.Settled("ch") && card.Settled("sc") && card.Settled("rot") {
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
	}
	return cw, ch
}

// toolChrome draws the editing chrome over the whole shell: the ⊖ badge
// at each card's top-left, nine points outside it so it never covers the
// editing glyph, and the arc handle inside the bottom-right corner. The
// page content clips at the grid's first row and column, and a badge at
// the card's corner would be cut there; drawing the chrome over the shell
// keeps the 18pt square whole. The layer only shows cards whose whole
// rectangle is inside the scrolled viewport.
func (p *Page) toolChrome(c *ui.Context, live bool) {
	if !p.EditingMode || !live {
		return
	}
	a, l := p.host, l10n.Loc(c)
	// A 1pt anchor carries the shared 220ms pop; a full-size layer would
	// sit between the cards and the pointer and swallow their presses.
	clock := ui.Box(c.Key("chrome-clock")).Absolute().Left(0).Top(0).Size(1, 1).IgnoreInput(true)
	pop := float32(1)
	if !reduceMotion(c) && !p.ChromeAt.IsZero() {
		if c.Now().Equal(p.ChromeAt) {
			clock.Jump("chrome", 0)
		}
		pop = clock.AnimateTo("chrome", 1, ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.15}})
		if pop < 1 {
			c.AnimationFrame()
		}
	}
	top := p.contentTop()
	for _, cell := range p.grid().cells {
		if d := p.Press; d != nil && d.ID == cell.id && (d.Dragging || d.Settling) {
			continue // the lifted copy carries the card, not its chrome
		}
		y := cell.y - p.Scroll.Y
		visible := !(p.Viewport.H > 0 && (y < 0 || y+cell.h > p.Viewport.H+0.5))
		activeResize := p.RS != nil && p.RS.ID == cell.id
		if !visible && !activeResize {
			continue // never float the chrome over the action row or the drawer
		}
		spec := p.cardSpec(cell)
		x := p.metrics.SheetPadX + cell.x
		sy := top + y
		if !visible {
			// The resizing card's handle is the pointer's press target;
			// it must stay in the tree even after the packing moves the
			// card out of the visible rows, or the release is lost.
			if len(p.cardSizes(cell.id)) < 2 {
				continue
			}
			p.toolResizeHandle(c, cell, spec, x, sy, pop)
			continue
		}
		minus := ui.ButtonBase(c.Key("minus-"+cell.id)).Absolute().Left(x-9).Top(sy-9).Size(18, 18).
			Radius(9).Center().Background(surfaceBadge).Border(1.5, surface).
			Label(l.Remove()).Tooltip(l.Remove()).Scale(pop, pop).Opacity(pop)
		minus.Children(func() {
			ui.Icon(c, minusSymbol).Size(8, 8).TextColor(ink)
		})
		remove := func() {
			if a.MutateToolsChanged(func(l *layout.Layout) bool {
				at := slices.IndexFunc(l.Cards, func(c layout.Card) bool { return c.ID == cell.id })
				if at < 0 {
					return false // already gone: the click came twice
				}
				l.RemoveCard(cell.id)
				return true
			}) {
				p.cancelGestures()
			}
		}
		minus.HandleInput(func(ev ui.InputEvent) bool {
			// Swallow the down so no card press starts; the removal itself
			// is the badge's click (OnClick below), which only fires when
			// the pointer is still on it — a press dragged off and
			// released must not delete the card.
			return ev.Kind == ui.InputPointerDown
		})
		// A screen reader, or automation driving the accessibility tree,
		// presses the badge through its Invoke pattern, which reports a
		// click rather than the pointer release InputPointerUp carries. The
		// removal is the same, and a pointer click that reports both only
		// removes the card once (remove finds it gone the second time).
		minus.OnClick(remove)
		minus.PointerPosition()
		if len(p.cardSizes(cell.id)) < 2 {
			continue
		}
		p.toolResizeHandle(c, cell, spec, x, sy, pop)
	}
}

// toolResizeHandle builds the arc handle at the card's bottom-right. It is
// also called for a resizing card whose re-packed cell has left the visible
// rows: the pressed handle must stay in the tree to receive the release.
func (p *Page) toolResizeHandle(c *ui.Context, cell toolCell, spec layout.Card, x, sy, pop float32) {
	l := l10n.Loc(c)
	hx, hy := x+cell.w-5-18, sy+cell.h-5-18
	handle := ui.Box(c.Key("size-"+cell.id)).Absolute().Left(hx).Top(hy).Size(18, 18).
		Label(l.ToolsResize()).Tooltip(l.ToolsResize()).Scale(pop, pop).Opacity(pop)
	handle.Draw(func(pt *ui.Painter, r ui.Rect) {
		col := ui.RGBA(255, 255, 255, 0.62)
		if handle.Hovered() || (p.RS != nil && p.RS.ID == cell.id) {
			col = ink
		}
		// the design's 18-unit arc: 3pt round stroke, white 62%
		var arc ui.Path
		arc.MoveTo(r.X+15, r.Y+4.5).LineTo(r.X+15, r.Y+6.5).
			QuadTo(r.X+15, r.Y+15, r.X+6.5, r.Y+15).LineTo(r.X+4.5, r.Y+15)
		pt.StrokePath(&arc, 3, col)
		var cap ui.Path
		cap.Circle(r.X+15, r.Y+4.5, 1.5)
		pt.FillPath(&cap, col)
		cap.Circle(r.X+4.5, r.Y+15, 1.5)
		pt.FillPath(&cap, col)
	})
	bx, by := handle.Bounds().X, handle.Bounds().Y
	handle.HandleInput(func(ev ui.InputEvent) bool {
		wx, wy := float32(bx)+ev.X, float32(by)+ev.Y
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			p.beginResize(cell.id, spec, cell, wx, wy)
			return true
		case ui.InputPointerMove:
			if p.RS != nil && p.RS.ID == cell.id {
				p.moveResize(wx, wy)
				return true
			}
		case ui.InputPointerUp:
			if p.RS != nil && p.RS.ID == cell.id {
				if ev.Canceled {
					// Undo the resize: nothing is written, and with the
					// session gone the card packs at its layout size again.
					p.RS = nil
					if p.host.HasWindow() {
						p.host.InvalidatePanel()
					}
					return true
				}
				p.endResize()
				return true
			}
		}
		return false
	})
	handle.PointerPosition()
}

// cardSpec is the card's rectangle now: the layout's, or the transient
// resize rectangle while the handle drags.
func (p *Page) cardSpec(cell toolCell) layout.Card {
	spec := layout.Card{ID: cell.id, Span: 1, Rows: 1}
	if def := p.card(cell.id); def != nil {
		spec.Span, spec.Rows = def.Span, def.Rows
	}
	for _, cc := range p.host.ToolsLayout().Cards {
		if cc.ID == cell.id {
			spec.Span, spec.Rows = cc.Cols(), cc.Height()
		}
	}
	if p.RS != nil && p.RS.ID == cell.id {
		spec.Span, spec.Rows = p.RS.Cur[0], p.RS.Cur[1]
	}
	return spec
}

// contentTop is the page content's y inside the panel shell: the band, the
// action row and the gap (the tab body has no top padding).
func (p *Page) contentTop() float32 {
	return p.metrics.BandH + p.metrics.PageActionH + p.metrics.ActionsGap
}

// Title is the page's name in the language of the shell.
func (p *Page) Title() string { return p.host.Loc().ToolsTitle() }

// Icon is the page's band icon.
func (p *Page) Icon(c *ui.Context, _ bool) ui.Element { return ui.Icon(c, ToolsNavSymbol) }

// Width is the shell width the page needs now.
func (p *Page) Width() float32 { return p.width() }

// Height is the shell height the page needs now.
func (p *Page) Height() float32 { return p.height() }

// MaxSize is the largest shell the page can ask for.
func (p *Page) MaxSize() (float32, float32) { return p.maxSize() }

// MaxSizeWithin is the widest tools page whose tallest state fits limit.
func (p *Page) MaxSizeWithin(limit float32) (float32, float32) { return p.maxSizeWithin(limit) }

// Actions is the page's own action row.
func (p *Page) Actions(c *ui.Context) []ui.Element { return p.actions(c) }

// Body is the page's content box.
func (p *Page) Body(c *ui.Context, over, live bool) ui.Element { return p.body(c, over, live) }

// Overlay is the page's top-most layer: the editing chrome, the lifted
// card, the drawer, the sysmon popover and the card menu.
func (p *Page) Overlay(c *ui.Context, live bool) { p.overlay(c, live) }

// Editing reports the page's editing mode.
func (p *Page) Editing() bool { return p.EditingMode }

// EndEditing leaves editing with no gesture left behind.
func (p *Page) EndEditing() { p.endEditing() }

// CancelGestures ends every pointer session the page may hold.
func (p *Page) CancelGestures() { p.cancelGestures() }

// MenuOpen reports the card menu is up.
func (p *Page) MenuOpen() bool { return p.Menu != nil }

// CloseMenu closes the card menu.
func (p *Page) CloseMenu() { p.closeMenu() }

// PointerSession reports a card press or settle is in progress.
func (p *Page) PointerSession() bool { return p.Press != nil }

// DragActive reports a gesture that must keep the panel's overlay taking
// the mouse: a card drag, a library drag, a resize, or a live preview.
func (p *Page) DragActive() bool {
	return (p.Press != nil && (p.Press.Dragging || p.Press.Fresh)) ||
		(p.LP != nil && p.LP.Started) ||
		p.Preview.Window() != nil ||
		p.RS != nil
}

// DropPreviewPadding collapses a preview window's drawing padding once its
// morph has finished. The monitor tick calls it each frame.
func (p *Page) DropPreviewPadding(now time.Time) {
	if it := p.Preview.Window(); it != nil && it.Item != nil && (it.State.PadL != 0 || it.State.PadT != 0) && it.morphVal(now) >= 0.999 {
		it.Item.DropPaddingNow()
	}
}

// Grid is the packing the page shows, for the shell's integration tests.
func (p *Page) Grid() Grid { return publicGrid(p.grid()) }

// SlotShows reports whether the dashed landing slot belongs in this frame.
func (p *Page) SlotShows() bool { return p.slotShows() }

// OverLibrary reports the pointer over the editing drawer.
func (p *Page) OverLibrary() bool { return p.overLibrary() }

// DropAt ends a reorder; the shell's tests drive it directly.
func (p *Page) DropAt(d *Press, cursor mygo.Point, now time.Time) { p.toolCardDropAt(d, cursor, now) }

// Tapped runs the card's own action.
func (p *Page) Tapped(id string) { p.toolCardTapped(id) }

// PinFromMenu pins the card at its current cell.
func (p *Page) PinFromMenu(id string) { p.pinFromMenu(id) }

// SetHeadlessPreview lets a fixture drive preview windows without a
// native window. It is a test seam; production never calls it.
func (p *Page) SetHeadlessPreview(on bool) { p.headlessPreview = on }

// SyncPreviewForTest drives the preview morph from the shell's tests.
func (p *Page) SyncPreviewForTest(spec layout.Card, cardW int, grabDX, grabDY, srcW, srcH float32, cursor mygo.Point, inside bool, tilt, morphFrom, morphTo float32, morphAt time.Time, liftK float32, reduceMotion bool, now time.Time) {
	p.syncDragPreviewMorph(&p.Preview, spec, cardW, grabDX, grabDY, srcW, srcH, cursor, inside, tilt, morphFrom, morphTo, morphAt, liftK, reduceMotion, now)
}

// LibraryCards is the editing drawer's list.
func (p *Page) LibraryCards() []Card { return p.libraryCards() }

// BandMinCols is the narrowest panel that leaves the band room for its
// live chips.
func (p *Page) BandMinCols() int { return p.bandMinCols() }

// ContentTop is the page content's y inside the panel shell.
func (p *Page) ContentTop() float32 { return p.contentTop() }
