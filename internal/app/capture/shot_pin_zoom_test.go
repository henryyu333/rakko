package capture

// The desktop pin's wheel zoom: a discrete notch steps once, however many
// units the platform encodes it with, while a precise trackpad delta grows
// with the distance scrolled.

import (
	"math"
	"testing"
)

func TestPinZoomFactor(t *testing.T) {
	cases := []struct {
		name    string
		dy      float64
		precise bool
		want    float64
	}{
		{"windows wheel in", -99, false, 1.2},
		{"windows wheel out", 99, false, 1 / 1.2},
		{"darwin wheel in", -1, false, 1.2},
		{"trackpad in", -2, true, math.Exp(0.12)},
		{"trackpad out", 2, true, math.Exp(-0.12)},
		{"no delta", 0, false, 1},
	}
	for _, c := range cases {
		if got := pinZoomFactor(c.dy, c.precise); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: pinZoomFactor = %v, want %v", c.name, got, c.want)
		}
	}
	// One notch must be a modest step, not the old exponential's ×380.
	if got := pinZoomFactor(-99, false); got > 1.3 {
		t.Fatalf("one Windows wheel notch zooms ×%v: too coarse", got)
	}
}
