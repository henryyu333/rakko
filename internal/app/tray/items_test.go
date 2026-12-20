package tray

// The clipboard rows' pure text and colour helpers: a solid-colour capture
// reads as a swatch, and a search hit highlights the first match in a row's
// title.

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// spanHasHighlight renders one run and reports whether its background shows
// the accent tint the highlight span carries.
func spanHasHighlight(t *testing.T, span ui.Span) bool {
	t.Helper()
	v := ui.NewTester(func() { ui.Spans([]ui.Span{span}) }, 140, 28)
	v.SetDark(true)
	v.Frame()
	img := v.Image()
	if img == nil {
		t.Fatal("span render produced no image")
	}
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			c := img.RGBAAt(x, y)
			if int(c.B) > int(c.R)+12 && c.B > 40 {
				n++
			}
		}
	}
	return n > 10
}

func TestParseColorSwatch(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want s.Color
		ok   bool
	}{
		{"#FFF", s.RGBA(255, 255, 255, 255), true},
		{"#ff453a", s.RGBA(255, 69, 58, 255), true},
		{" #0A84FF ", s.RGBA(10, 132, 255, 255), true},
		{"rgb(10, 132, 255)", s.RGBA(10, 132, 255, 255), true},
		{"RGB(255,0,0)", s.RGBA(255, 0, 0, 255), true},
		{"rgb( 1 , 2 , 3 )", s.RGBA(1, 2, 3, 255), true},
		{"#12", s.Color{}, false},
		{"#GGGGGG", s.Color{}, false},
		{"rgb(300,0,0)", s.Color{}, false},
		{"rgb(1,2)", s.Color{}, false},
		{"#FFF and some words", s.Color{}, false},
		{"#FFF\n#000", s.Color{}, false},
		{"hello", s.Color{}, false},
		{"", s.Color{}, false},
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
	if !spanHasHighlight(t, spans[0]) {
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
		!spanHasHighlight(t, spans[0]) {
		t.Fatalf("whole-title hit was lost: matched=%v %+v", matched, spans)
	}

	if spans, matched := clipTitleSpans("nothing here", "needle"); matched || len(spans) != 1 ||
		spans[0].Text != "nothing here" || spanHasHighlight(t, spans[0]) {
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
