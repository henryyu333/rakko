package tools

// Pure grid math for the tools page: pack the card list into a variable
// number of columns, choose the panel size from the packing, find the
// insertion index a dragged card's pointer means, and build the virtual
// list a drop previews. Split from tools_page.go so tests can exercise it
// without a view.
//
// Cards carry a column span and a row span: action cards take one cell,
// the widgets keep the rectangles they had on the old home canvas (the
// music player is 2 × 2). Packing is row-major first-fit over a grid that
// grows downward.
//
// The panel hugs its cards (design/explore/tools-v3.html §2): the first
// rung of the ladder below the cards fit in wins, then the packing is
// trimmed to the columns it used, never under three. Past three rows the
// panel keeps three and the page scrolls.

import (
	"math"
	"time"

	"rakko/internal/layout"
)

const (
	CellW   = 99.5 // one cell, the design's CELL_W
	CellH   = 84
	CellGap = 6

	MinCols = 3 // the band keeps room for chips on both sides
	MaxCols = 6
	MaxRows = 3 // rows drawn; more scroll
)

// toolLadder is the order widths are tried in: grow sideways first, then
// down. Each rung carries the widest row count it may use.
var toolLadder = [][2]int{
	{3, 1}, {4, 1}, {4, 2}, {5, 2}, {6, 2}, {6, 3},
}

// toolColW is a card's pixel width for its column span.
func toolColW(span int) float32 {
	span = max(1, min(span, MaxCols))
	return float32(span)*CellW + float32(span-1)*CellGap
}

// toolRowH is a card's pixel height for its row span.
func toolRowH(rows int) float32 {
	rows = max(1, min(rows, 2))
	return float32(rows)*CellH + float32(rows-1)*CellGap
}

// toolPanelW is the shell width a grid of cols columns needs: the 12pt
// padding on each side plus the cells and their gaps.
func toolPanelW(cols int, padX float32) float32 {
	cols = max(MinCols, min(cols, MaxCols))
	return 2*padX + float32(cols)*CellW + float32(cols-1)*CellGap
}

// toolPanelH is the shell height a page showing rows rows needs: the band,
// the gap, the action row, its gap, the cells and the 12pt bottom pad.
func toolPanelH(rows int, m PageMetrics) float32 {
	rows = max(1, min(rows, MaxRows))
	return m.BandH + m.PanelBodyGap + m.PageActionH + m.ActionsGap + m.PanelPadBottom +
		float32(rows)*CellH + float32(rows-1)*CellGap
}

// toolGrid is one packing: the cards' cells, the columns the panel shows,
// and the rows it is sized for.
type toolGrid struct {
	cells []toolCell
	cols  int
	rows  int // rows the cards need, at least 1
	vis   int // rows drawn: rows, capped at three
}

// packToolCards lays cards into cols columns, first fit in row-major
// order: each card takes the first w × h block of free cells, scanning
// rows top to bottom. skip names cards that take no space right now (a
// widget whose feature is off): their cells read as free, their entries
// stay. editing appends the dashed + slot.
func packToolCards(cards []layout.Card, cols int, skip func(string) bool) []toolCell {
	cols = max(MinCols, min(cols, MaxCols))
	taken := map[[2]int]bool{}
	var cells []toolCell
	place := func(id string, span, rows int) {
		span, rows = max(1, min(span, cols)), max(1, min(rows, 2))
		for y := 0; ; y++ {
			for x := 0; x+span <= cols; x++ {
				free := true
				for dy := range rows {
					for dx := range span {
						if taken[[2]int{x + dx, y + dy}] {
							free = false
						}
					}
				}
				if !free {
					continue
				}
				for dy := range rows {
					for dx := range span {
						taken[[2]int{x + dx, y + dy}] = true
					}
				}
				cells = append(cells, toolCell{
					id: id,
					x:  float32(x) * (CellW + CellGap),
					y:  float32(y) * (CellH + CellGap),
					w:  toolColW(span), h: toolRowH(rows),
				})
				return
			}
		}
	}
	for _, card := range cards {
		if skip != nil && skip(card.ID) {
			continue
		}
		place(card.ID, card.Cols(), card.Height())
	}
	return cells
}

// toolGridAt packs cards into exactly cols columns and reports the rows
// the packing used and the rows actually drawn. The caller decides when
// to trim the shell to the columns that packing touched (toolGridFor); a
// locked reorder drag keeps cols as given.
func toolGridAt(cards []layout.Card, cols int, skip func(string) bool) toolGrid {
	cols = max(MinCols, min(cols, MaxCols))
	cells := packToolCards(cards, cols, skip)
	rows := 1
	for _, cell := range cells {
		rows = max(rows, int(math.Round(float64(cell.y+cell.h+CellGap)/float64(CellH+CellGap))))
	}
	return toolGrid{cells: cells, cols: cols, rows: rows, vis: min(rows, MaxRows)}
}

// toolGridUsedCols is the number of columns the packed cells touch.
func toolGridUsedCols(cells []toolCell) int {
	used := 0
	pitch := CellW + CellGap
	for _, cell := range cells {
		used = max(used, int(math.Round(float64(cell.x+cell.w+CellGap)/float64(pitch))))
	}
	return used
}

// toolGridFor picks the panel's box for cards: the first ladder rung that
// holds every card and is at least minCols wide, packed at that rung and
// then trimmed to the columns the cells touch (never under three). minCols
// is the band's requirement and always wins the trim. With nothing left to
// pack the smallest panel stays. Past the last rung the six-column grid
// shows three rows and scrolls.
func toolGridFor(cards []layout.Card, skip func(string) bool, minCols int) toolGrid {
	minCols = max(MinCols, min(minCols, MaxCols))
	finish := func(g toolGrid) toolGrid {
		g.cols = max(minCols, max(MinCols, toolGridUsedCols(g.cells)))
		return g
	}
	for _, rung := range toolLadder {
		if rung[0] < minCols {
			continue
		}
		g := toolGridAt(cards, rung[0], skip)
		if g.rows <= rung[1] {
			return finish(g)
		}
	}
	return finish(toolGridAt(cards, MaxCols, skip))
}

// toolVirtualCards is the list the grid would have if the dragged card
// dropped at index now: cards minus it, with it re-inserted there. The
// parked copy keeps its own size.
func toolVirtualCards(cards []layout.Card, dragID string, index int) []layout.Card {
	var (
		rest  []layout.Card
		drag  layout.Card
		found bool
	)
	for _, card := range cards {
		if card.ID == dragID {
			drag, found = card, true
			continue
		}
		rest = append(rest, card)
	}
	if !found {
		return cards
	}
	index = max(0, min(index, len(rest)))
	out := make([]layout.Card, 0, len(rest)+1)
	out = append(out, rest[:index]...)
	out = append(out, drag)
	return append(out, rest[index:]...)
}

const (
	// slotSwitchMargin requires a candidate slot centre to be noticeably closer
	// than the current slot before an immediate swap, stopping ping-pong on
	// mixed 2×2 / 1×1 packings. slotSwitchDwell lets deliberate smaller
	// adjustments settle after a brief pause.
	slotSwitchMargin = 16.0
	slotSwitchDwell  = 100 * time.Millisecond
)

// pickInsertSlot selects the best slot index among candCount layouts, applying
// distance hysteresis and optional dwell when switching away from current.
func pickInsertSlot(candCount int, current int, px, py float32, cellAt func(i int) (x, y float32, ok bool), candIdx *int, candSince *time.Time, now time.Time) int {
	best, bestD := -1, float64(math.MaxFloat64)
	curD, hasCur := float64(math.MaxFloat64), false
	for i := 0; i < candCount; i++ {
		cx, cy, ok := cellAt(i)
		if !ok {
			continue
		}
		dx := float64(px - cx)
		dy := float64(py - cy)
		d := dx*dx + dy*dy
		if d < bestD || (d == bestD && i == current) {
			best, bestD = i, d
		}
		if i == current {
			curD, hasCur = d, true
		}
	}
	if best < 0 || current < 0 || !hasCur || best == current {
		if candIdx != nil {
			*candIdx = -1
		}
		if candSince != nil {
			*candSince = time.Time{}
		}
		return best
	}
	if math.Sqrt(curD)-math.Sqrt(bestD) >= slotSwitchMargin {
		if candIdx != nil {
			*candIdx = -1
		}
		if candSince != nil {
			*candSince = time.Time{}
		}
		return best
	}
	if candIdx != nil && candSince != nil && !now.IsZero() {
		if *candIdx != best {
			*candIdx, *candSince = best, now
		} else if now.Sub(*candSince) >= slotSwitchDwell {
			*candIdx, *candSince = -1, time.Time{}
			return best
		}
	}
	return current
}

// toolInsertIndexStable is where the pointer means to drop the dragged card:
// the index inside cards (without it) whose packed cell's centre is
// nearest, in row-major scan order, packed at cols columns. It returns -1
// when the drag id is unknown. px, py are stage content coordinates.
func toolInsertIndexStable(cards []layout.Card, cols int, dragID string, current int, px, py float32, skip func(string) bool, candIdx *int, candSince *time.Time, now time.Time) int {
	drag := layout.Card{ID: dragID}
	for _, card := range cards {
		if card.ID == dragID {
			drag = card
		}
	}
	if drag.ID == "" {
		return -1
	}
	cols = max(MinCols, min(cols, MaxCols))
	return pickInsertSlot(len(cards), current, px, py, func(i int) (float32, float32, bool) {
		virtual := toolVirtualCards(cards, dragID, i)
		for _, cell := range packToolCards(virtual, cols, skip) {
			if cell.id == dragID {
				return cell.x + cell.w/2, cell.y + cell.h/2, true
			}
		}
		return 0, 0, false
	}, candIdx, candSince, now)
}

// toolInsertIndexFreshStable is toolInsertIndexStable for a card that is not
// in the list yet (dragged in from the library): the candidate list is the
// cards with id inserted at each index.
func toolInsertIndexFreshStable(cards []layout.Card, cols int, spec layout.Card, current int, px, py float32, skip func(string) bool, candIdx *int, candSince *time.Time, now time.Time) int {
	if spec.ID == "" {
		return -1
	}
	cols = max(MinCols, min(cols, MaxCols))
	return pickInsertSlot(len(cards)+1, current, px, py, func(i int) (float32, float32, bool) {
		v := make([]layout.Card, 0, len(cards)+1)
		v = append(v, cards[:i]...)
		v = append(v, spec)
		v = append(v, cards[i:]...)
		for _, cell := range packToolCards(v, cols, skip) {
			if cell.id == spec.ID {
				return cell.x + cell.w/2, cell.y + cell.h/2, true
			}
		}
		return 0, 0, false
	}, candIdx, candSince, now)
}

// ColW is a card's pixel width for its column span.
func ColW(span int) float32 { return toolColW(span) }

// RowH is a card's pixel height for its row span.
func RowH(rows int) float32 { return toolRowH(rows) }

// PanelW is the shell width a grid of cols columns needs.
func PanelW(cols int, padX float32) float32 { return toolPanelW(cols, padX) }

// PanelH is the shell height a page showing rows rows needs.
func PanelH(rows int, m PageMetrics) float32 { return toolPanelH(rows, m) }

// Cell and Grid are the packing's public shape for the shell's
// integration tests.
type Cell struct {
	ID   string
	X, Y float32
	W, H float32
}

// Grid is one packing.
type Grid struct {
	Cells []Cell
	Cols  int
	Rows  int
	Vis   int
}

func publicGrid(g toolGrid) Grid {
	out := Grid{Cols: g.cols, Rows: g.rows, Vis: g.vis}
	for _, c := range g.cells {
		out.Cells = append(out.Cells, Cell{ID: c.id, X: c.x, Y: c.y, W: c.w, H: c.h})
	}
	return out
}

// PackCards packs cards for the shell's tests.
func PackCards(cards []layout.Card, cols int, skip func(string) bool) []Cell {
	return publicGrid(toolGrid{cells: packToolCards(cards, cols, skip)}).Cells
}

// GridFor packs for the shell's tests.
func GridFor(cards []layout.Card, skip func(string) bool, minCols int) Grid {
	return publicGrid(toolGridFor(cards, skip, minCols))
}

// VirtualCards is the reorder preview for the shell's tests.
func VirtualCards(cards []layout.Card, dragID string, index int) []layout.Card {
	return toolVirtualCards(cards, dragID, index)
}

// InsertIndexStable is the drop slot for the shell's tests.
func InsertIndexStable(cards []layout.Card, cols int, dragID string, current int, px, py float32, skip func(string) bool, candIdx *int, candSince *time.Time, now time.Time) int {
	return toolInsertIndexStable(cards, cols, dragID, current, px, py, skip, candIdx, candSince, now)
}
