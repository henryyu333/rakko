package paint

// The glass panes hung under the shell: the opaque black a pane is drawn
// over (the material frosts what was painted under it, which must be a
// defined black and never the transparent window), the pane's glass, and
// the hairline round it.

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GlassRim is the hairline round a glass pane hung under the shell.
var GlassRim = s.RGBA(255, 255, 255, 0.14)

// glassRimClip is how far past a pane its glass is drawn and clipped away
// again, in points: the material lights a hairline on the pane's own edge,
// and on a dark screen that hairline reads as a second, bright line along
// the pane's bottom edge.
const glassRimClip float32 = 1

// GlassBase is the opaque box a glass pane is drawn over.
func GlassBase(key string, r ui.Rect, radius, opacity float32) {
	ui.Box().Key(key).Style(s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H), s.Radius(radius), s.Background(s.RGB(0, 0, 0)), s.Opacity(opacity)).PassThrough(true)
}

// Glass is the pane's glass, painted under its content and clipped back to
// the pane's own edge.
func Glass(radius float32) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		GlassPane(p, r, radius, [4]float32{radius, radius, radius, radius})
	}
}

// GlassPane paints the glass of a pane filling box, rounded by radii. The
// glass reaches one point past the box and is clipped back to it, so the
// material's lit edge hairline never shows and the pane's edge is its
// base's own outline.
func GlassPane(p *ui.Painter, box ui.Rect, clipR float32, radii [4]float32) {
	out := ui.Rect{X: box.X - glassRimClip, Y: box.Y - glassRimClip, W: box.W + 2*glassRimClip, H: box.H + 2*glassRimClip}
	for i := range radii {
		radii[i] += glassRimClip
	}
	p.Clip(box, clipR, func() {
		glass.Glass{}.PaintMaterial(p, out, radii)
	})
}
