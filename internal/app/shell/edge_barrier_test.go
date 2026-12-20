package shell

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestUpperDisplayTouchesSegmentLayouts(t *testing.T) {
	lower := mygo.Display{ID: 1, Primary: true, Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 1470, Height: 956}}
	if _, _, _, ok := upperDisplayTouchesSegment([]mygo.Display{lower}, lower, 645, 0, 180); ok {
		t.Fatal("single display enabled top-edge barrier")
	}

	sideBySide := mygo.Display{ID: 2, Bounds: mygo.Rectangle{X: 1470, Y: 0, Width: 1920, Height: 1080}}
	if _, _, _, ok := upperDisplayTouchesSegment([]mygo.Display{lower, sideBySide}, lower, 645, 0, 180); ok {
		t.Fatal("side-by-side display enabled top-edge barrier")
	}

	offsetNoOverlap := mygo.Display{ID: 3, Bounds: mygo.Rectangle{X: 0, Y: -1080, Width: 500, Height: 1080}}
	if _, _, _, ok := upperDisplayTouchesSegment([]mygo.Display{lower, offsetNoOverlap}, lower, 645, 0, 180); ok {
		t.Fatal("upper display outside notch horizontal span enabled barrier")
	}

	centeredAbove := mygo.Display{ID: 4, Bounds: mygo.Rectangle{X: -225, Y: -1080, Width: 1920, Height: 1080}}
	bx, by, bw, ok := upperDisplayTouchesSegment([]mygo.Display{lower, centeredAbove}, lower, 645, 0, 180)
	if !ok || bx != 645 || by != 0 || bw != 180 {
		t.Fatalf("stacked centered upper display got (%d,%d,%d,%v), want (645,0,180,true)", bx, by, bw, ok)
	}

	// Partial overlap clips precisely to the touching sub-segment, including
	// mixed-DPI ±1 DIP boundary rounding.
	partialMixedDPI := mygo.Display{ID: 5, Bounds: mygo.Rectangle{X: 700, Y: -719, Width: 1280, Height: 720}}
	bx, by, bw, ok = upperDisplayTouchesSegment([]mygo.Display{lower, partialMixedDPI}, lower, 645, 0, 180)
	if !ok || bx != 700 || by != 0 || bw != 125 {
		t.Fatalf("partial overlap got (%d,%d,%d,%v), want (700,0,125,true)", bx, by, bw, ok)
	}
}
