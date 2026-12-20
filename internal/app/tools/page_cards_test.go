package tools

// The card picture's two rules, tested where they live: only action cards
// dim on a drag class they cannot take, and only the panel's surfaces are
// painted by the panel's file drag.

import "testing"

func TestCardDimOnlyActionCards(t *testing.T) {
	classes := []DropClass{DropImages, DropPDFs, DropArchives, DropMixed}
	widgets := []Card{
		{ID: "playing", Kind: CardWidget},
		{ID: "awake", Kind: CardWidget},
		{ID: "timer", Kind: CardWidget},
		{ID: "stopwatch", Kind: CardWidget},
		{ID: "sysmon", Kind: CardWidget},
	}
	for i := range widgets {
		def := &widgets[i]
		for _, class := range classes {
			if cardDimmed(def, class) {
				t.Fatalf("widget %s dims on %v", def.ID, class)
			}
		}
	}
	imagesOnly := func(class DropClass) bool { return class == DropImages }
	pdf := &Card{ID: "topdf", Kind: CardAction, Accepts: imagesOnly}
	if !cardDimmed(pdf, DropPDFs) {
		t.Fatal("转成 PDF stays bright for a PDF drag it cannot take")
	}
	if cardDimmed(pdf, DropImages) {
		t.Fatal("转成 PDF dims for the images it takes")
	}
	zip := &Card{ID: "zip", Kind: CardAction, Accepts: func(DropClass) bool { return true }}
	if cardDimmed(zip, DropPDFs) {
		t.Fatal("打成 zip dims for a PDF it takes")
	}
	// An action card with no class rule takes no files and dims like one.
	if !cardDimmed(&Card{ID: "shot", Kind: CardAction}, DropPDFs) {
		t.Fatal("an action card with no drop class stays bright")
	}
}

func TestSurfaceDragPaint(t *testing.T) {
	if !surfaceDragPaint(SurfacePanel, true) || !surfaceDragPaint(SurfaceEdit, true) {
		t.Fatal("the panel's cards stopped answering a live drag")
	}
	if surfaceDragPaint(SurfaceDesktop, true) {
		t.Fatal("a pinned card answers the panel's drag")
	}
	for _, surf := range []Surface{SurfacePanel, SurfaceEdit, SurfaceDesktop} {
		if surfaceDragPaint(surf, false) {
			t.Fatalf("surface %v paints a drag that is over", surf)
		}
	}
}
