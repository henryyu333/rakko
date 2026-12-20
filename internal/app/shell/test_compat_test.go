package shell

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// newRealTester keeps the pre-1.0 tests' real clock behavior: Tester 1.0
// starts at a fixed epoch, while shell deadlines and companions use wall time.
func newRealTester(view func(), w, h float32) *ui.Tester {
	return ui.NewTesterWith(view, w, h, ui.TesterOptions{Now: time.Now()})
}

// newFixedTester starts the Tester's public clock at start; the test then
// knows the frame times it steps explicitly.
func newFixedTester(view func(), w, h float32, start time.Time) *ui.Tester {
	return ui.NewTesterWith(view, w, h, ui.TesterOptions{Now: start})
}

// shownTextRect is the visible part of the box showing text exactly: Find
// gives the full layout box, and the accessible node with that exact name
// gives what paint lets show of it (clipped by scroll and clip ancestors).
func shownTextRect(view *ui.Tester, all []ui.AccessInfo, text string) (ui.Rect, bool) {
	r, ok := view.Find(text)
	if !ok {
		return ui.Rect{}, false
	}
	best := ui.Rect{}
	bestArea := float32(0)
	for _, a := range all {
		if a.Name != text || a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			continue
		}
		x0, y0 := max(r.X, a.Bounds.X), max(r.Y, a.Bounds.Y)
		x1, y1 := min(r.X+r.W, a.Bounds.X+a.Bounds.W), min(r.Y+r.H, a.Bounds.Y+a.Bounds.H)
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		ir := ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		if area := ir.W * ir.H; area > bestArea {
			best, bestArea = ir, area
		}
	}
	if bestArea <= 0 {
		return ui.Rect{}, false
	}
	return best, true
}

// exactAccessNamed reports whether a visible accessible node carries the
// exact name text.
func exactAccessNamed(all []ui.AccessInfo, text string) bool {
	for _, a := range all {
		if a.Bounds.W > 0 && a.Bounds.H > 0 && a.Name == text {
			return true
		}
	}
	return false
}
