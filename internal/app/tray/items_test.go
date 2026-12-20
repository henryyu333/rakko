package tray

// The clipboard rows' pure text and colour helpers: a solid-colour capture
// reads as a swatch, and a search hit highlights the first match in a row's
// title.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseColorSwatch(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want ui.Color
		ok   bool
	}{
		{"#FFF", ui.RGBA(255, 255, 255, 255), true},
		{"#ff453a", ui.RGBA(255, 69, 58, 255), true},
		{" #0A84FF ", ui.RGBA(10, 132, 255, 255), true},
		{"rgb(10, 132, 255)", ui.RGBA(10, 132, 255, 255), true},
		{"RGB(255,0,0)", ui.RGBA(255, 0, 0, 255), true},
		{"rgb( 1 , 2 , 3 )", ui.RGBA(1, 2, 3, 255), true},
		{"#12", ui.Color{}, false},
		{"#GGGGGG", ui.Color{}, false},
		{"rgb(300,0,0)", ui.Color{}, false},
		{"rgb(1,2)", ui.Color{}, false},
		{"#FFF and some words", ui.Color{}, false},
		{"#FFF\n#000", ui.Color{}, false},
		{"hello", ui.Color{}, false},
		{"", ui.Color{}, false},
	} {
		got, ok := parseColorSwatch(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseColorSwatch(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestClipTitleSpansHighlightFirstHit(t *testing.T) {
	spans, matched := clipTitleSpans("Dentist on Tuesday", "dentist")
	if !matched || len(spans) != 2 {
		t.Fatalf("spans = %d, matched=%v, want hit+after: %+v", len(spans), matched, spans)
	}
	if spans[0].Text != "Dentist" || spans[1].Text != " on Tuesday" {
		t.Fatalf("highlight sliced the wrong run: %+v", spans)
	}
	if spans[0].Background != accent.Alpha(0.34) {
		t.Fatalf("hit has no highlight background: %+v", spans[0])
	}

	spans, matched = clipTitleSpans("alpha beta alpha", "ALPHA")
	if !matched || len(spans) != 2 || spans[0].Text != "alpha" || spans[1].Text != " beta alpha" {
		t.Fatalf("only the first hit should be highlighted: %+v", spans)
	}

	// A query that equals the whole title is one span, but still a hit:
	// the row must take the RichText path for it.
	spans, matched = clipTitleSpans("#FF453A", "#ff453a")
	if !matched || len(spans) != 1 || spans[0].Text != "#FF453A" ||
		spans[0].Background != accent.Alpha(0.34) {
		t.Fatalf("whole-title hit was lost: matched=%v %+v", matched, spans)
	}

	if spans, matched := clipTitleSpans("nothing here", "needle"); matched || len(spans) != 1 ||
		spans[0].Text != "nothing here" || spans[0].Background != (ui.Color{}) {
		t.Fatalf("no hit must stay plain: matched=%v %+v", matched, spans)
	}
	if spans, matched := clipTitleSpans("text", "  "); matched || len(spans) != 1 {
		t.Fatalf("a blank query must stay plain: matched=%v %+v", matched, spans)
	}

	// Case folding that changes either byte length falls back to an exact
	// search instead of slicing at a byte offset from the folded string.
	if spans, matched := clipTitleSpans("İ", "İ"); !matched || len(spans) != 1 || spans[0].Text != "İ" {
		t.Fatalf("folded whole-title hit was lost: matched=%v %+v", matched, spans)
	}
}
