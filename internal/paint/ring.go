// Package paint holds the stroked ring geometry the quota rings and the
// notch's battery badges share: a bare track, a filled arc and the even-pace
// tick. Every caller draws in its own colours; only the geometry lives here.

package paint

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/theme"
)

// RingTrack paints a ring's bare track: what an arc rides on before any
// value fills it.
func RingTrack(p *ui.Painter, cx, cy, rad, lw float32) {
	var track ui.Path
	track.Circle(cx, cy, rad)
	p.StrokePath(&track, lw, theme.Fill3)
}

// RingArc strokes the arc that is the fraction frac of a circle, starting
// at 12 o'clock clockwise. The Circle path starts at 3 o'clock and winds
// down, so 0.75 is the top.
func RingArc(p *ui.Painter, cx, cy, rad, lw, frac float32, col s.Color) {
	ArcAt(p, cx, cy, rad, 0.75, frac, lw, col)
}

// ArcAt strokes the arc that starts at frac start of the circle (0.75 is 12
// o'clock) and spans frac of it, clockwise, wrapping past the start.
func ArcAt(p *ui.Painter, cx, cy, rad, start, frac, width float32, col s.Color) {
	frac = min(max(frac, 0), 1)
	if frac <= 0 {
		return
	}
	end := start + frac
	if end <= 1 {
		var arc ui.Path
		arc.Circle(cx, cy, rad).Trim(start, end)
		p.StrokePath(&arc, width, col)
		return
	}
	var head ui.Path
	head.Circle(cx, cy, rad).Trim(start, 1)
	p.StrokePath(&head, width, col)
	var tail ui.Path
	tail.Circle(cx, cy, rad).Trim(0, end-1)
	p.StrokePath(&tail, width, col)
}

// RingTick draws the small white marker across the ring at the even-pace
// fraction (same clock as RingArc).
func RingTick(p *ui.Painter, cx, cy, rad, lw, frac float32) {
	a := float64(frac)*2*math.Pi - math.Pi/2
	ca, sa := float32(math.Cos(a)), float32(math.Sin(a))
	var tick ui.Path
	tick.MoveTo(cx+(rad-lw/2-1)*ca, cy+(rad-lw/2-1)*sa)
	tick.LineTo(cx+(rad+lw/2+1)*ca, cy+(rad+lw/2+1)*sa)
	p.StrokePath(&tick, 1.5, s.RGB(255, 255, 255))
}

// RoundPath builds a rounded rectangle path from its top-left corner. The
// radius shrinks to the shorter side so a thin bar keeps a clean cap.
func RoundPath(x, y, w, h, r float32) *ui.Path {
	r = min(r, min(w/2, h/2))
	var p ui.Path
	p.MoveTo(x+r, y)
	p.LineTo(x+w-r, y)
	p.QuadTo(x+w, y, x+w, y+r)
	p.LineTo(x+w, y+h-r)
	p.QuadTo(x+w, y+h, x+w-r, y+h)
	p.LineTo(x+r, y+h)
	p.QuadTo(x, y+h, x, y+h-r)
	p.LineTo(x, y+r)
	p.QuadTo(x, y, x+r, y)
	p.Close()
	return &p
}
