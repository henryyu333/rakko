package platform

import "testing"

// TestOverlapOrderRanksLikeMygo pins the rule both platforms share: an
// overlap outranks a distance, a fully off-screen rectangle goes to the
// nearest display by the gap between the edges, an empty rectangle is its
// top-left point, and equal ranks keep the system's order.
func TestOverlapOrderRanksLikeMygo(t *testing.T) {
	// Two 1000x800 displays side by side, the second starting at x=1000.
	screens := []Rect{
		{X: 0, Y: 0, Width: 1000, Height: 800},
		{X: 1000, Y: 0, Width: 1000, Height: 800},
	}
	order := func(r Rect) []int {
		return overlapOrder(r, len(screens), func(i int) Rect { return screens[i] })
	}
	cases := []struct {
		name string
		r    Rect
		want []int
	}{
		{"partly on the second", Rect{X: 950, Y: 100, Width: 200, Height: 100}, []int{1, 0}},
		{"mostly on the first", Rect{X: 100, Y: 100, Width: 200, Height: 100}, []int{0, 1}},
		{"off the left edge", Rect{X: -300, Y: 100, Width: 100, Height: 100}, []int{0, 1}},
		{"off the right edge", Rect{X: 2200, Y: 100, Width: 100, Height: 100}, []int{1, 0}},
		{"above both, closer to the first", Rect{X: 450, Y: -100, Width: 100, Height: 50}, []int{0, 1}},
		{"below both, closer to the second", Rect{X: 1450, Y: 900, Width: 100, Height: 50}, []int{1, 0}},
		{"the gap, not the centre, decides", Rect{X: 1000, Y: 100, Width: 1, Height: 1}, []int{1, 0}},
		{"empty rectangle is a point", Rect{X: 1200, Y: 100}, []int{1, 0}},
		{"tie keeps the system order", Rect{X: 980, Y: 100, Width: 40, Height: 100}, []int{0, 1}},
	}
	for _, c := range cases {
		got := order(c.r)
		if len(got) != 2 || got[0] != c.want[0] || got[1] != c.want[1] {
			t.Errorf("%s: order = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestOverlapOrderNoScreens covers the empty display list.
func TestOverlapOrderNoScreens(t *testing.T) {
	if got := overlapOrder(Rect{}, 0, func(int) Rect { return Rect{} }); got != nil {
		t.Fatalf("order for no screens = %v", got)
	}
}
