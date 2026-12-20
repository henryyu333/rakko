package tools

// The 工具 page: one grid holding the action cards and the widgets. Cards
// come from layout.json (internal/layout); drawing and per-card behaviour
// live in tools_cards.go. This file owns the adaptive packing (three to
// six columns, one to three drawn rows), the long-press /
// drag-to-reorder gestures, the editing chrome (⊖ badge, arc handle), and
// the page's own actions (the pencil, 完成). The editing drawer, the card
// menu and the corner resize live in tools_edit.go.

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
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

	Scroll   *ui.ScrollState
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
	LibScroll       *ui.ScrollState
	LibScrollTarget float32
	Menu            *Menu
	LP              *LibPress
	ChromeAt        time.Time // first frame in editing, for the chrome's pop
	LibraryRect     ui.Rect   // the drawn drawer's window rectangle
	StageWNow       float32   // the drawn grid width, for hit tests outside grid()
	// reduceMotion is the window's preference, cached for the input paths
	// that run outside a build.
	ReduceMotion bool

	// Reactive state for the mounted page. tick updates style bindings,
	// overlay layers and widget interiors without remounting the card
	// roots that capture pointer presses; listRev rebuilds the grid only
	// when its card list changes; editSig follows EditingMode.
	viewCtx     *ui.Context
	tick        *ui.Signal[int]
	listRev     *ui.Signal[int]
	editSig     *ui.Signal[bool]
	cellMap     map[string]toolCell
	gridW       float32
	gridH       float32
	slotVisible bool
	slotCell    toolCell

	SysmonHoveredThisFrame bool
	SysmonPopOpen          bool
	SysmonPopHovered       bool
	SysmonCellRect         ui.Rect
}

func (p *Page) ensureSignals() {
	if p.tick == nil {
		p.tick = ui.NewSignal(0)
	}
	if p.listRev == nil {
		p.listRev = ui.NewSignal(0)
	}
	if p.editSig == nil {
		p.editSig = ui.NewSignal(p.EditingMode)
	}
	if p.cellMap == nil {
		p.cellMap = map[string]toolCell{}
	}
}

func (p *Page) bumpTick() {
	if p.tick != nil {
		p.tick.Set(p.tick.Peek() + 1)
	}
}

func (p *Page) bumpList() {
	if p.listRev != nil {
		p.listRev.Set(p.listRev.Peek() + 1)
	}
}

func (p *Page) liveTick() int {
	if p.tick == nil {
		return 0
	}
	return p.tick.Get()
}

func (p *Page) liveListRev() int {
	if p.listRev == nil {
		return 0
	}
	return p.listRev.Get()
}

func (p *Page) liveEditing() bool {
	// Handlers publish the switch through editSig and notify(); reading the
	// signal here rebuilds the editing chrome, while the plain field read
	// keeps fixtures that set EditingMode before mounting in sync.
	if p.editSig != nil {
		_ = p.editSig.Get()
	}
	return p.EditingMode
}

// NotifyHost is the shell's hook: a widget asked to invalidate the panel,
// so the mounted page bindings and overlay layers follow its state.
func (p *Page) NotifyHost() {
	p.notify()
}

func (p *Page) notify() {
	p.refreshCells()
	p.bumpTick()
}

func (p *Page) nowTime() time.Time {
	if p.viewCtx != nil {
		return p.viewCtx.Now()
	}
	return time.Now()
}

func (p *Page) after(d time.Duration, fn func()) func() {
	if p.viewCtx != nil {
		return p.viewCtx.After(d, fn)
	}
	go func() {
		time.Sleep(d)
		fn()
	}()
	return func() {}
}

// refreshCells snapshots the grid the page currently packs (including a
// live reorder preview or resize) so style bindings can follow it without
// rebuilding card roots during a pointer capture.
func (p *Page) refreshCells() {
	g := p.grid()
	cells := make(map[string]toolCell, len(g.cells))
	for _, cell := range g.cells {
		cells[cell.id] = cell
	}
	p.cellMap = cells
	p.gridW = float32(g.cols)*CellW + float32(g.cols-1)*CellGap
	p.gridH = 0
	for _, cell := range g.cells {
		p.gridH = max(p.gridH, cell.y+cell.h)
	}
	p.StageWNow = p.gridW
	d := p.Press
	p.slotVisible = d != nil && d.Dragging && d.Index >= 0 && !p.overLibrary() && p.slotShows()
	p.slotCell = toolCell{}
	if p.slotVisible {
		for _, cell := range g.cells {
			if cell.id == d.ID {
				p.slotCell = cell
				break
			}
		}
	}
}

func (p *Page) cellFor(id string, fallback toolCell) toolCell {
	if c, ok := p.cellMap[id]; ok {
		return c
	}
	return fallback
}

func (p *Page) setEditing(on bool) {
	p.EditingMode = on
	if p.editSig != nil && p.editSig.Peek() != on {
		p.editSig.Set(on)
	}
	if on {
		if p.ChromeAt.IsZero() {
			p.ChromeAt = p.nowTime()
		}
	} else {
		p.ChromeAt = time.Time{}
	}
	p.notify()
	if p.host != nil {
		p.host.InvalidatePanel()
	}
}

func (p *Page) scheduleSettleEnd(d *Press, delay time.Duration) {
	p.after(delay, func() {
		if p.Press != d {
			return
		}
		p.Press = nil
		p.DragCols, p.DragRows = 0, 0
		p.notify()
		if p.host != nil {
			p.host.InvalidatePanel()
		}
	})
}

// NewPage builds the tool page from the shell's contract, the tool
// widgets' feature, and the cards other features contribute.
func NewPage(host PageHost, f *Feature, providers ...CardProvider) *Page {
	p := &Page{host: host, f: f, metrics: host.Metrics(), Scroll: ui.NewScrollState(), LibScroll: ui.NewScrollState()}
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
	p.notify()
}

// endEditing leaves the editing mode with no gesture left behind.
func (p *Page) endEditing() {
	p.cancelGestures()
	p.EditingMode = false
	if p.editSig != nil && p.editSig.Peek() {
		p.editSig.Set(false)
	}
	p.JiggleID = ""
	p.ChromeAt = time.Time{}
	p.SysmonHoveredThisFrame = false
	p.SysmonPopOpen = false
	p.SysmonPopHovered = false
	if p.host != nil && p.f.sysmon != nil {
		p.f.sysmon.SetPopoverOpen(false)
	}
	p.notify()
	if p.host != nil {
		p.host.InvalidatePanel()
	}
}

// actions is the page's own row: the pencil, or 完成 while editing.
func (p *Page) actions() []ui.Element {
	a := p.host
	p.ensureSignals()
	live := a.CurrentPage() == "tools"
	ui.Show(func() bool { return p.liveEditing() }, func() {
		p.toolDoneButton(live, "edit-done")
	}, func() {
		b := p.host.IconButton("edit", pencilSymbol, l10n.Loc().ToolsEdit())
		if live {
			b.OnClick(func() {
				p.editingPressed()
			})
		}
	})
	return nil
}

func (p *Page) editingPressed() {
	p.Menu = nil
	p.setEditing(true)
}

// toolDoneButton is the 完成 pill at the page's action row.
func (p *Page) toolDoneButton(live bool, key string) ui.Element {
	h := p.metrics.PageActionH
	b := ui.Row().Key(key).Style(style.Height(h), style.Padding(0, 10, 0, 10), style.Radius(h/2), style.Background(accent), style.Align(style.Center), style.Justify(style.Center)).Label(l10n.Loc().Done())
	if live {
		b.OnClick(func() {
			p.endEditing()
		})
	}
	b.Children(func() {
		p.host.PanelLabel(nil, l10n.Loc().Done(), 12, 600).Style(style.TextColor(ink))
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

// Body is the page's stable content host: the grid remounts only when the
// stored card list changes, while card roots, style bindings and widget
// interiors follow per-state signals without dropping a captured press.
func (p *Page) Body(_ bool, live bool) ui.Element {
	p.ensureSignals()
	if c := ui.Current(); c != nil {
		p.viewCtx = c
	}
	host := ui.Box().Key("tools-page").Style(style.Width(style.Fill), style.Height(style.Fill)).PassThrough(true)
	host.Children(func() {
		ui.Dynamic(func() {
			_ = p.liveListRev()
			p.body(live)
		})
	})
	return host
}

// body is the page's content box: the card grid at the width its packing
// needs, the card library under it while editing, and the lifted card on
// top of both.
func (p *Page) body(live bool) {
	p.refreshCells()
	stage := ui.Column().Key("tools-stage").Style(style.Grow(1), style.MinHeight(0))
	stage.Children(func() {
		scroll := ui.ScrollView().Key("cards").Style(style.Grow(1), style.MinHeight(0)).TrackScroll(p.Scroll)
		ui.AfterFrame(func() {
			if b := scroll.Bounds(); b.W > 0 || b.H > 0 {
				p.Viewport = b
			}
		})
		scroll.Children(func() {
			stack := ui.Box().Key("cards-stack").Style(
				style.Width(func() float32 { return p.gridWidthAt() }),
				style.Height(func() float32 { return p.gridHeightAt() }),
			)
			stack.Children(func() {
				ui.Box().Key("tool-slot").Style(
					style.Position(style.Absolute),
					style.Left(func() float32 { p.tickForLayout(); return p.slotCell.x }),
					style.Top(func() float32 { p.tickForLayout(); return p.slotCell.y }),
					style.Width(func() float32 { p.tickForLayout(); return p.slotCell.w }),
					style.Height(func() float32 { p.tickForLayout(); return p.slotCell.h }),
					style.Radius(CardRadius), style.BorderWidth(1.5), style.BorderColor(style.RGBA(255, 255, 255, 0.22)),
					style.BorderStyle(style.Dashed), style.Background(style.RGBA(255, 255, 255, 0.025)),
					style.Opacity(func() float32 {
						p.tickForLayout()
						if p.slotVisible {
							return 1
						}
						return 0
					}),
				).IgnoreInput(true)
				g := p.grid()
				for _, cell := range g.cells {
					p.toolCell(cell, live)
				}
				ui.Box().Key("resize-band").Style(
					style.Position(style.Absolute),
					style.Left(func() float32 {
						p.tickForLayout()
						if p.RS != nil {
							return p.RS.CellX
						}
						return 0
					}),
					style.Top(func() float32 {
						p.tickForLayout()
						if p.RS != nil {
							return p.RS.CellY
						}
						return 0
					}),
					style.Width(func() float32 {
						p.tickForLayout()
						if p.RS != nil {
							return p.RS.BandW
						}
						return 0
					}),
					style.Height(func() float32 {
						p.tickForLayout()
						if p.RS != nil {
							return p.RS.BandH
						}
						return 0
					}),
					style.Radius(CardRadius), style.BorderWidth(1.5), style.BorderColor(accent.Alpha(0.75)),
					style.Background(accent.Alpha(0.10)),
					style.Opacity(func() float32 {
						p.tickForLayout()
						if p.RS != nil {
							return 1
						}
						return 0
					}),
				).IgnoreInput(true)
			})
		})
		ui.Box().Key("library-space").Style(
			style.Width(style.Fill),
			style.Height(func() float32 {
				if p.liveEditing() {
					return toolLibraryH
				}
				return 0
			}),
		)
	})
}

func (p *Page) tickForLayout() {
	if p.tick != nil {
		p.tick.Get()
	}
}

func (p *Page) gridWidthAt() float32 {
	p.tickForLayout()
	return p.gridW
}

func (p *Page) gridHeightAt() float32 {
	p.tickForLayout()
	return p.gridH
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
func (p *Page) drawLiftedCard() {
	c := p.viewCtx
	if c == nil {
		cc := ui.Current()
		if cc == nil {
			return
		}
		c = cc
	}
	d := p.Press
	if d == nil {
		return
	}
	if d.FreshCancel && d.Settling {
		p.drawFreshCancel(d)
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
	top := p.Viewport.Y + d.PY - p.Scroll.Y() - v.CurGrabY
	d.VisReady = true
	d.VisWinX, d.VisWinY, d.VisW, d.VisH = left, top, v.W, v.H
	d.VisScale, d.VisRot = v.Scale, tilt
	ox, oy := p.overlayOrigin()
	p.DrawDragCard(spec, "tools-lift", cardW, left-ox, top-oy, v, m, tilt)
}

func (p *Page) drawFreshCancel(d *Press) {
	if reduceMotion() || d.FreshTileRect.W <= 0 || d.FreshTileRect.H <= 0 {
		return
	}
	spec := p.dragSpec(d.ID)
	cardW := p.host.Pins().CardWidth(d.ID, spec.Cols())
	m := DragMorphValue(d.MorphFrom, 0, d.MorphAt, p.nowTime(), p.ReduceMotion)
	v := ComputeDragCardVisual(spec, cardW, d.GrabDX, d.GrabDY, 1, m, p.ReduceMotion)
	ox, oy := p.overlayOrigin()
	tx := d.FreshTileRect.X + (d.FreshTileRect.W-v.W)/2 - ox
	ty := d.FreshTileRect.Y + (d.FreshTileRect.H-v.H)/2 - oy
	p.DrawDragCard(spec, "tools-lift", cardW, tx, ty, v, m, 0)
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
	x0 := r.X - p.Viewport.X + p.Scroll.X()
	y0 := r.Y - p.Viewport.Y + p.Scroll.Y()
	return d.PX >= x0 && d.PX <= x0+r.W && d.PY >= y0 && d.PY <= y0+r.H
}

// toolSlot is kept for the public layout contract; the dashed landing slot
// is a stable bound element inside the grid now.
func (p *Page) toolSlot(cell toolCell, d *Press) {
	_ = cell
	_ = d
}

// toolCell draws one packed cell: a parked card (in-flow, possibly a
// reorder's invisible press target), or the card itself. The card root stays
// mounted across pointer moves, resizes and edits; style bindings follow the
// current cell map so a captured press is never dropped.
func (p *Page) toolCell(cell toolCell, live bool) {
	d := p.Press
	if d != nil && d.Fresh && d.ID == cell.id {
		return
	}
	spec := p.cardSpec(cell)
	card := p.Card(spec, SurfacePanel, "cell-"+cell.id)
	id := cell.id
	cur := func() toolCell { return p.cellFor(id, cell) }
	card.Style(
		style.Position(style.Absolute),
		style.Left(func() float32 { p.tickForLayout(); return cur().x }),
		style.Top(func() float32 { p.tickForLayout(); return cur().y }),
		style.Width(func() float32 { p.tickForLayout(); return cur().w }),
		style.Height(func() float32 { p.tickForLayout(); return cur().h }),
	)
	if live {
		if cell.id == "sysmon" {
			card.OnHover(func(in bool) {
				p.SysmonHoveredThisFrame = in
				if in {
					c := p.cellFor(id, cell)
					p.SysmonCellRect = ui.Rect{
						X: p.metrics.SheetPadX + c.x,
						Y: p.contentTop() + c.y - p.Scroll.Y(),
						W: c.w,
						H: c.h,
					}
				}
				p.notify()
			})
		}
		p.toolCardInput(card, cell, live)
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
// and the long-press deadline turns editing on.
func (p *Page) toolCardInput(card ui.Element, cell toolCell, live bool) {
	a := p.host
	card.OnPointer(func(ev ui.PointerEvent) {
		now := p.nowTime()
		cur := p.cellFor(cell.id, cell)
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 1 {
				p.openMenu(cell.id, cur.x+ev.X, cur.y+ev.Y-p.Scroll.Y())
				return
			}
			if ev.Button != 0 {
				return
			}
			p.closeMenu()
			if p.Press != nil {
				return
			}
			d := &Press{
				ID: cell.id, DownAt: now,
				DownX: cur.x + ev.X, DownY: cur.y + ev.Y,
				PX: cur.x + ev.X, PY: cur.y + ev.Y,
				GrabDX: ev.X, GrabDY: ev.Y,
				CardX: cur.x, CardY: cur.y,
				CardW: cur.w, CardH: cur.h, CardScale: 1,
				LastX: cur.x + ev.X, LastY: cur.y + ev.Y,
				CandIndex: -1,
			}
			p.Press = d
			// The long-press deadline is a scheduled check rather than a
			// frame-by-frame poll: it fires once if the press is still
			// motionless and outside editing.
			p.after(DurLongPress, func() {
				if p.Press != d || d.Dragging || d.Settling || d.Suppress || p.EditingMode {
					return
				}
				d.Suppress = true
				p.setEditing(true)
			})
			p.notify()
		case ui.PointerMove:
			d := p.Press
			if d == nil || d.ID != cell.id || d.Settling {
				return
			}
			d.CardX, d.CardY = cur.x, cur.y
			d.PX, d.PY = d.cardLocalToStage(ev.X, ev.Y)
			if d.Dragging {
				d.recordVelocity(d.PX-d.LastX, d.PY-d.LastY, now)
				if p.overLibrary() {
					d.Index = -1
					d.CandIndex, d.CandSince = -1, time.Time{}
				} else if ins := toolInsertIndexStable(a.ToolsLayout().Cards, p.DragCols, d.ID, d.Index, d.PX, d.PY, a.InactiveWidget, &d.CandIndex, &d.CandSince, now); ins >= 0 {
					d.Index = ins
				}
				p.refreshCells()
				p.syncDragPreviewAt(p.toolPointer(ev), now)
				p.bumpTick()
				return
			}
			if hypot(d.PX-d.DownX, d.PY-d.DownY) <= toolDragSlop {
				p.bumpTick()
				return
			}
			if p.EditingMode {
				// The grid's width is pinned where the drag began: only
				// rows may grow while the pointer moves.
				g := p.grid()
				p.DragCols, p.DragRows = g.cols, g.rows
				d.Dragging = true
				d.Suppress = true
				d.LiftAt = now
				d.LastX, d.LastY, d.LastMove = d.PX, d.PY, now
				d.CandIndex, d.CandSince = -1, time.Time{}
				d.Index = toolInsertIndexStable(a.ToolsLayout().Cards, p.DragCols, d.ID, -1, d.PX, d.PY, a.InactiveWidget, nil, nil, now)
				if d.Index < 0 {
					d.Index = len(a.ToolsLayout().Cards) - 1
				}
				p.refreshCells()
				p.syncDragPreviewAt(p.toolPointer(ev), now)
			} else {
				d.Suppress = true
			}
			p.bumpTick()
		case ui.PointerCancel:
			if d := p.Press; d != nil && d.ID == cell.id {
				p.cancelGestures()
			}
		case ui.PointerRelease:
			d := p.Press
			if d == nil || d.ID != cell.id {
				return
			}
			if d.Settling {
				return
			}
			if d.Dragging {
				d.CardX, d.CardY = cur.x, cur.y
				d.PX, d.PY = d.cardLocalToStage(ev.X, ev.Y)
				p.syncDragPreviewAt(p.toolPointer(ev), now)
				p.toolCardDropAt(d, p.toolPointer(ev), now)
				p.notify()
				p.bumpList()
				return
			}
			p.SkipClick = d.Suppress
			p.TapX, p.TapY = d.DownX, d.DownY
			p.Press = nil
			p.bumpTick()
		}
	})
	if live {
		card.OnClick(func() {
			if p.EditingMode {
				return
			}
			if p.SkipClick {
				p.SkipClick = false
				return
			}
			tapCell := p.cellFor(cell.id, cell)
			p.toolCardTappedAt(cell.id, tapCell, p.TapX, p.TapY)
		})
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
		startY = d.VisWinY - p.Viewport.Y + p.Scroll.Y()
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
		d.PY >= p.Scroll.Y()-0.5 && d.PY <= p.Scroll.Y()+viewH+0.5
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
	p.scheduleSettleEnd(d, DurSettle)
}

// stageW is the grid's content width in the packing it shows now.
func (p *Page) stageW() float32 {
	g := p.grid()
	return float32(g.cols)*CellW + float32(g.cols-1)*CellGap
}

// toolSettle reports the committed cell's size; the card root is styled at
// its target cell and the press clears when the settle timer lands.
func (p *Page) toolSettle(card ui.Element, d *Press, cell toolCell) (float32, float32) {
	_ = card
	_ = d
	return cell.w, cell.h
}

// toolChrome draws the editing chrome over the whole shell: the ⊖ badge
// nine points outside each card's top-left corner, clear of the editing
// glyph at 10pt, and the arc handle inside the bottom-right corner. This
// layer is built when editing starts (or the card list changes); its
// buttons' positions follow the grid cell map through bindings, so a resize
// handle keeps its pointer capture while the packing follows the drag.
func (p *Page) toolChrome(live bool) {
	if !live || !p.liveEditing() {
		return
	}
	a, l := p.host, l10n.Loc()
	cells := p.grid().cells
	for _, cell := range cells {
		cell := cell
		xAt := func() float32 {
			p.tickForLayout()
			if !p.chromeVisible(cell) {
				return -2000
			}
			return p.metrics.SheetPadX + p.cellFor(cell.id, cell).x - 9
		}
		yAt := func() float32 {
			p.tickForLayout()
			if !p.chromeVisible(cell) {
				return -2000
			}
			return p.contentTop() + p.cellFor(cell.id, cell).y - p.Scroll.Y() - 9
		}
		minus := ui.ButtonBase().Key("minus-"+cell.id).Style(
			style.Position(style.Absolute),
			style.Left(xAt), style.Top(yAt),
			style.Width(18), style.Height(18), style.Radius(9),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(surfaceBadge), style.BorderWidth(1.5), style.BorderColor(surface),
			style.Enter(style.Scale(0.2), style.Opacity(0)),
			style.Scale(1), style.Opacity(1),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.15}}, Pose: true, Opacity: true}),
		).Label(l.Remove()).Tooltip(l.Remove())
		minus.Children(func() {
			ui.Icon(minusSymbol).Style(style.Width(8), style.Height(8), style.TextColor(ink))
		})
		remove := func() {
			if a.MutateToolsChanged(func(l *layout.Layout) bool {
				at := slices.IndexFunc(l.Cards, func(c layout.Card) bool { return c.ID == cell.id })
				if at < 0 {
					return false
				}
				l.RemoveCard(cell.id)
				return true
			}) {
				p.cancelGestures()
				p.bumpList()
			}
		}
		minus.OnClick(remove)
		if len(p.cardSizes(cell.id)) < 2 {
			continue
		}
		p.toolResizeHandle(cell, p.cardSpec(cell), xAt, yAt)
	}
}

// toolResizeHandle builds the arc handle at the card's bottom-right. It is
// also called for a resizing card whose re-packed cell has left the visible
// rows: the pressed handle must stay in the tree to receive the release.
func (p *Page) toolResizeHandle(cell toolCell, spec layout.Card, xAt, yAt func() float32) {
	_ = xAt
	_ = yAt
	l := l10n.Loc()
	hovered := ui.NewSignal(false)
	handle := ui.Box().Key("size-"+cell.id).Style(
		style.Position(style.Absolute),
		style.Left(func() float32 {
			p.tickForLayout()
			if !p.chromeVisible(cell) {
				return -2000
			}
			c := p.cellFor(cell.id, cell)
			return p.metrics.SheetPadX + c.x + c.w - 5 - 18
		}),
		style.Top(func() float32 {
			p.tickForLayout()
			if !p.chromeVisible(cell) {
				return -2000
			}
			c := p.cellFor(cell.id, cell)
			return p.contentTop() + c.y - p.Scroll.Y() + c.h - 5 - 18
		}),
		style.Width(18), style.Height(18),
		style.Enter(style.Scale(0.2), style.Opacity(0)),
		style.Scale(1), style.Opacity(1),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.15}}, Pose: true, Opacity: true}),
	).Label(l.ToolsResize()).Tooltip(l.ToolsResize())
	handle.OnHover(func(in bool) { hovered.Set(in) })
	handle.Draw(func(pt *ui.Painter, r ui.Rect) {
		col := style.RGBA(255, 255, 255, 0.62)
		if hovered.Peek() || (p.RS != nil && p.RS.ID == cell.id) {
			col = ink
		}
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
	ui.Watch(hovered.Get, func(_, _ bool) { handle.Repaint() })
	handle.OnPointer(func(ev ui.PointerEvent) {
		wx, wy := ev.Window.X, ev.Window.Y
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			p.beginResize(cell.id, spec, p.cellFor(cell.id, cell), wx, wy)
		case ui.PointerMove:
			if p.RS != nil && p.RS.ID == cell.id {
				p.moveResize(wx, wy)
			}
		case ui.PointerCancel:
			if p.RS != nil && p.RS.ID == cell.id {
				p.RS = nil
				p.notify()
				if p.host.HasWindow() {
					p.host.InvalidatePanel()
				}
			}
		case ui.PointerRelease:
			if p.RS != nil && p.RS.ID == cell.id {
				p.endResize()
			}
		}
	})
}

func (p *Page) chromeVisible(cell toolCell) bool {
	if d := p.Press; d != nil && d.ID == cell.id && (d.Dragging || d.Settling) {
		return false
	}
	c := p.cellFor(cell.id, cell)
	y := c.y - p.Scroll.Y()
	if p.Viewport.H > 0 && (y < 0 || y+c.h > p.Viewport.H+0.5) {
		if p.RS == nil || p.RS.ID != cell.id {
			return false
		}
		return len(p.cardSizes(cell.id)) >= 2
	}
	return true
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
func (p *Page) Icon(_ bool) ui.Element { return ui.Icon(ToolsNavSymbol) }

// Width is the shell width the page needs now.
func (p *Page) Width() float32 { return p.width() }

// Height is the shell height the page needs now.
func (p *Page) Height() float32 { return p.height() }

// MaxSize is the largest shell the page can ask for.
func (p *Page) MaxSize() (float32, float32) { return p.maxSize() }

// MaxSizeWithin is the widest tools page whose tallest state fits limit.
func (p *Page) MaxSizeWithin(limit float32) (float32, float32) { return p.maxSizeWithin(limit) }

// Actions is the page's own action row.
func (p *Page) Actions() []ui.Element { return p.actions() }

// Body is the page's content box.

// Overlay is the page's top-most layer: the editing chrome, the lifted
// card, the drawer, the sysmon popover and the card menu.
func (p *Page) Overlay(live bool) {
	if !live {
		return
	}
	p.ensureSignals()
	// Each layer follows only the signal it needs: the chrome stays mounted
	// through a resize so its handle keeps the press, while the lifted copy
	// and menu follow every tick.
	chromeKey := func() string {
		return fmt.Sprintf("%v/%d", p.liveEditing(), p.liveListRev())
	}
	ui.DynamicOn(chromeKey, func(string) { p.toolChrome(true) })
	ui.DynamicOn(chromeKey, func(string) {
		if p.liveEditing() {
			p.toolLibrary(true)
		}
	})
	ui.Dynamic(func() {
		_ = p.liveTick()
		p.drawLiftedCard()
		p.sysmonPopoverOverlay(true)
		p.toolMenuView(true)
	})
}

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
func (p *Page) ResizeActive() bool { return p.RS != nil }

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
