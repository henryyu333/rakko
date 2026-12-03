package main

import (
	"testing"

	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
)

// TestDegradedStrokeKeepsTheAccent: when the mask atlas is over budget,
// every undashed stroke is drawn as a polyline, the translucent sketch
// accent included. The accent used to be skipped, so a shape large enough
// to degrade lost its second pass while the same shape under budget kept
// it.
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
