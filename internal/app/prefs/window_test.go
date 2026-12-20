package prefs

// The Settings window's pure geometry: sizing, centring and the Windows
// frame arithmetic.

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo"
)

func rectHelper(x, y, w, h int) mygo.Rectangle {
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

func TestSettingsFrameCentersAndClamps(t *testing.T) {
	work := rectHelper(0, 25, 1512, 955)
	f := SettingsFrame(work, DefaultWidth, DefaultHeight)
	if f.Width != DefaultWidth || f.Height != DefaultHeight {
		t.Fatalf("frame size changed: %+v", f)
	}
	cx, cy := f.X+f.Width/2, f.Y+f.Height/2
	wx, wy := work.X+work.Width/2, work.Y+work.Height/2
	if cx != wx || cy != wy {
		t.Fatalf("window not centered: center=(%d,%d) want (%d,%d)", cx, cy, wx, wy)
	}
	// Sizes below the minimum clamp up to [MinWidth, MinHeight];
	// larger sizes are kept as long as they fit inside the work area.
	if small := SettingsFrame(work, 300, 120); small.Width != MinWidth || small.Height != MinHeight {
		t.Fatalf("clamped min size = %dx%d, want %dx%d", small.Width, small.Height, MinWidth, MinHeight)
	}
	if large := SettingsFrame(work, 1000, 800); large.Width != 1000 || large.Height != 800 {
		t.Fatalf("large size = %dx%d, want 1000x800", large.Width, large.Height)
	}
	// A work area smaller than the window must clamp, not go negative.
	tiny := rectHelper(100, 50, 200, 150)
	f2 := SettingsFrame(tiny, DefaultWidth, DefaultHeight)
	if f2.X < tiny.X || f2.Y < tiny.Y || f2.Width != tiny.Width || f2.Height != tiny.Height {
		t.Fatalf("frame left the work area: %+v vs %+v", f2, tiny)
	}
}

func TestChoiceSegments(t *testing.T) {
	labels, values, sel := ChoiceSegments(7, []int{1, 7, 30}, func(n int) string { return fmt.Sprintf("%dd", n) })
	if sel != 1 || len(labels) != 3 || values[0] != 1 {
		t.Fatalf("bad segments: %v %v sel=%d", labels, values, sel)
	}
	// A hand-edited value not among the presets must appear, sorted in.
	labels, values, sel = ChoiceSegments(14, []int{1, 7, 30}, func(n int) string { return fmt.Sprintf("%dd", n) })
	if sel != 2 || values[2] != 14 || labels[2] != "14d" {
		t.Fatalf("foreign value not inserted in order: %v %v sel=%d", labels, values, sel)
	}
}

func TestSettingsWindowMinSizeAddsBorderOnWindows(t *testing.T) {
	outer := mygo.Rectangle{X: 100, Y: 100, Width: 656, Height: 608}
	inner := mygo.Rectangle{X: 108, Y: 100, Width: 640, Height: 600}

	macW, macH := SettingsWindowMinSize(false, outer, inner)
	if macW != MinWidth || macH != MinHeight {
		t.Fatalf("macOS min size = %dx%d, want %dx%d", macW, macH, MinWidth, MinHeight)
	}

	winW, winH := SettingsWindowMinSize(true, outer, inner)
	if winW != MinWidth+16 || winH != MinHeight+8 {
		t.Fatalf("Windows min size = %dx%d, want %dx%d", winW, winH, MinWidth+16, MinHeight+8)
	}

	// Subtracting the window's non-client border leaves exact 600x420 content.
	if gotW, gotH := winW-(outer.Width-inner.Width), winH-(outer.Height-inner.Height); gotW != MinWidth || gotH != MinHeight {
		t.Fatalf("Windows min content = %dx%d, want %dx%d", gotW, gotH, MinWidth, MinHeight)
	}

	// Zero or negative frame delta never shrinks below MinWidth x MinHeight.
	clampedW, clampedH := SettingsWindowMinSize(true, inner, outer)
	if clampedW != MinWidth || clampedH != MinHeight {
		t.Fatalf("clamped min size = %dx%d, want %dx%d", clampedW, clampedH, MinWidth, MinHeight)
	}
}
func TestSettingsFrameForChrome(t *testing.T) {
	smallWork := mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600}
	outer := mygo.Rectangle{X: 100, Y: 100, Width: 656, Height: 608}
	inner := mygo.Rectangle{X: 108, Y: 100, Width: 640, Height: 600}

	// Windows: remembered 900x700 clamped so outer frame (content + 16x8 chrome) stays inside 800x600.
	winContent := SettingsFrameForChrome(smallWork, 900, 700, true, outer, inner)
	if winContent.Width != 800-16 || winContent.Height != 600-8 {
		t.Fatalf("win content = %dx%d, want %dx%d", winContent.Width, winContent.Height, 800-16, 600-8)
	}
	winOuterX := winContent.X - 8
	winOuterY := winContent.Y - 0
	winOuterW := winContent.Width + 16
	winOuterH := winContent.Height + 8
	if winOuterX < smallWork.X || winOuterY < smallWork.Y ||
		winOuterX+winOuterW > smallWork.X+smallWork.Width ||
		winOuterY+winOuterH > smallWork.Y+smallWork.Height {
		t.Fatalf("win outer frame (%d,%d %dx%d) exceeds work area %+v", winOuterX, winOuterY, winOuterW, winOuterH, smallWork)
	}

	// macOS: unaffected by Windows chrome padding.
	macContent := SettingsFrameForChrome(smallWork, 900, 700, false, outer, inner)
	if macContent != SettingsFrame(smallWork, 900, 700) {
		t.Fatalf("mac content = %+v, want %+v", macContent, SettingsFrame(smallWork, 900, 700))
	}
}
