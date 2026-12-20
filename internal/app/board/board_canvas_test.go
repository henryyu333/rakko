package board

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
)

// TestDegradedStrokeKeepsTheAccent: when the mask atlas is over budget, every
// undashed stroke is drawn as a polyline, the translucent sketch accent
// included. The accent used to be skipped, so a shape large enough to degrade
// lost its second pass while the same shape under budget kept it.
func TestDegradedStrokeKeepsTheAccent(t *testing.T) {
	path := (&geo.Path{}).Poly([]geo.Vec{{X: 0}, {X: 10}}, false)
	accent := editor.Prim{Kind: editor.PrimStroke, Path: path, Width: 2, Color: editor.Hex("#FF0000").Alpha(0.32)}
	if !degradedStrokePolyline(accent) {
		t.Fatal("the translucent accent stroke would be skipped when degraded")
	}
	opaque := accent
	opaque.Color = editor.Hex("#FF0000")
	if !degradedStrokePolyline(opaque) {
		t.Fatal("an opaque stroke would not be drawn as a polyline")
	}
	dashed := accent
	dashed.Dash = []float64{2, 2}
	if degradedStrokePolyline(dashed) {
		t.Fatal("a dashed stroke has no cheap polyline fallback")
	}
}

// TestBoardDegradedSketchKeepsAccentPixels renders a hand-drawn outline whose
// mask area exceeds the atlas budget, so the planner degrades it, and counts
// translucent accent pixels far enough from the opaque main stroke that only
// the accent pass can paint them. Skipping the accent in the degraded branch
// left none: every softened pixel then sat within the main stroke's
// anti-aliasing halo.
func TestBoardDegradedSketchKeepsAccentPixels(t *testing.T) {
	_, b := boardTestRakko(t)
	view := ui.NewTester(b.boardView, 900, 520)
	view.SetLocale("zh-Hans")
	view.SetScale(3)
	b.setDarkMode(false)
	b.ed.SetPaper(doc.PaperBlank)
	b.ed.SetLook(doc.LookSketch)

	// The rectangle covers nearly the whole viewport, and at scale 3 its two
	// degradable masks exceed the 6M atlas budget, so the planner must
	// degrade it. Its right and bottom edges stay inside the viewport.
	b.ed.ToolLocked = true
	b.ed.SetGeoTool("rectangle")
	b.ed.Next.Stroke = "#FF0000"
	b.ed.Next.Fill = "none"
	b.ed.Next.PenWidth = 0.6
	b.ed.PointerDown(-1000, -1000, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(850, 400, editor.Mods{}, 0.2)
	b.ed.PointerUp(850, 400, editor.Mods{}, 0.3)
	b.ed.ToolLocked = false
	b.ed.SetTool(editor.ToolSelect)
	b.ed.SelectNone()

	view.Frame()
	if b.lastDegradedCount == 0 {
		t.Fatalf("expected the oversized sketch outline to degrade, estMaskArea=%.0f budget=%.0f", b.lastMaskArea, boardAtlasBudget)
	}

	// A partially covered red pixel is a blend of #FF0000 and the near-white
	// paper: red stays high, green and blue drop together. Requiring no opaque
	// stroke pixel within three pixels keeps the count to the accent layering
	// beside the main line instead of the main line's own anti-aliasing.
	img := view.Image()
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 246 || c.G < 140 || c.G > 225 || max(int(c.B)-int(c.G), int(c.G)-int(c.B)) > 8 {
				continue
			}
			far := true
			for yy := max(img.Bounds().Min.Y, y-3); yy <= min(img.Bounds().Max.Y-1, y+3) && far; yy++ {
				for xx := max(img.Bounds().Min.X, x-3); xx <= min(img.Bounds().Max.X-1, x+3); xx++ {
					if img.RGBAAt(xx, yy).G < 40 {
						far = false
						break
					}
				}
			}
			if far {
				n++
			}
		}
	}
	if n < 20 {
		t.Fatalf("degraded sketch lost its translucent accent: %d accent pixels beside the main stroke, want the second pass drawn", n)
	}
}
