// Package textfit measures and fits the app's text: the one-line text the
// home and tools pages draw, the display width estimates the capsule and the
// approval card size themselves with, and the clipped task line.
package textfit

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Issue receives every measured text that cannot fit the width its layout
// gives it. The home and tools pages install it in tests as the permanent
// guard against clipped or wrapped text in the fixed 416 × 174 content area;
// production leaves it nil and pays nothing.
var Issue func(string)

// FitText is the one-line text the home and tools pages draw. When a test
// installs Issue, every text is measured at its real font and recorded if it
// cannot fit.
func FitText(text string, size float32, weight int, avail float32) ui.Element {
	st := style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)))
	if Issue != nil {
		c := ui.Current()
		if w := c.ShapeText(text, st, 0).Width; w > avail+0.5 {
			Issue(fmt.Sprintf("%q needs %.1fpt, has %.1fpt (size %g)", text, w, avail, size))
		}
	}
	return ui.Text(text).Style(style.SingleLine(true), st)
}

// FitSize is the largest size at or above floor at which text fits avail,
// stepping down by half a point from base. features is the OpenType feature
// string the caller draws with (e.g. tabular figures); "" for none.
func FitSize(text string, weight int, features string, base, floor, avail float32) float32 {
	if avail <= 0 || text == "" {
		return base
	}
	c := ui.Current()
	size := base
	for ; size > floor; size -= 0.5 {
		st := style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)), style.FontFeatures(features))
		if c.ShapeText(text, st, 0).Width <= avail {
			return size
		}
	}
	return floor
}

// PanelLines is a fixed multi-line message: the newlines are part of the
// design (an empty state's advice, a quota card's two lines), so it wraps
// only where the text says to. While a test measures, every line must fit
// the box on its own and the drawn height must be the lines the text
// spells — a message that grew a third line is a layout bug.
func PanelLines(text string, size float32, weight int) ui.Element {
	st := style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)))
	t := ui.Text(text).Style(st)
	if Issue != nil {
		el := t
		ui.AfterFrame(func() {
			b := el.Bounds()
			if b.W <= 0 {
				return
			}
			c := ui.Current()
			lines := strings.Split(text, "\n")
			var lineH float32
			for _, line := range lines {
				l := c.ShapeText(line, st, 0)
				w, h := l.Width, l.Height
				RememberLineHeight(line, h)
				if w > b.W+0.5 {
					Issue(fmt.Sprintf("%q needs %.1fpt, box is %.1fpt (size %g): the line is cut",
						line, w, b.W, size))
				}
				lineH = max(lineH, h)
			}
			if b.H > lineH*float32(len(lines))*1.5 {
				Issue(fmt.Sprintf("%q is %.1fpt tall for %d line(s) of %.1fpt (size %g)",
					text, b.H, len(lines), lineH, size))
			}
		})
	}
	return t
}

// labelLines is the single-line height every measured label was drawn at,
// by text — filled only while a test measures (Issue != nil).
var labelLines = map[string]float32{}

// RememberLineHeight remembers how tall one line of text is at the size it
// was drawn with. Tests only.
func RememberLineHeight(text string, h float32) {
	if h > 0 {
		labelLines[text] = h
	}
}

// LineHeight returns how tall one line of text is at the size it was last
// drawn with, when a measuring test recorded it.
func LineHeight(text string) (float32, bool) {
	h, ok := labelLines[text]
	return h, ok
}

// isWideRune reports whether r takes two display columns in CJK-aware width
// calculations (CJK blocks and full-width punctuation).
func isWideRune(r rune) bool { return r > 0x2E80 }

// runeWidth is one rune's estimated width using caller-supplied wide (CJK)
// and narrow (Latin) sizes.
func runeWidth(r rune, wide, narrow float32) float32 {
	if isWideRune(r) {
		return wide
	}
	return narrow
}

// Width estimates display width using caller-supplied wide (CJK) and narrow
// (Latin) per-rune widths.
func Width(s string, wide, narrow float32) float32 {
	var w float32
	for _, r := range s {
		w += runeWidth(r, wide, narrow)
	}
	return w
}

// Lines counts the display lines text wraps to at width, using the same
// per-rune widths as Width. A non-positive width always fits in one line.
func Lines(text string, width, wide, narrow float32) int {
	if width <= 0 {
		return 1
	}
	lines := 1
	var used float32
	for _, r := range text {
		w := runeWidth(r, wide, narrow)
		if used+w > width {
			lines++
			used = 0
		}
		used += w
	}
	return lines
}

// Clip shortens s to limit display columns (a wide rune counts two) and
// marks the cut with an ellipsis.
func Clip(s string, limit int) string {
	units := 0
	for i, r := range s {
		w := 1
		if isWideRune(r) {
			w = 2
		}
		if units+w > limit {
			return strings.TrimSpace(s[:i]) + "…"
		}
		units += w
	}
	return s
}
