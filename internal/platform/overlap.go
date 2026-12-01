package platform

// overlapOrder ranks n rectangles by how much r is on them: the rectangle
// r overlaps the most comes first, and when it is on none, the nearest one
// does (the squared gap from r's edges, not its centre). An empty r is a
// point. Ties keep the system's order. mygo's byOverlap, which the Mac
// uses, is the same rule, so both platforms pick the same display.

// overlapOrder returns the n rectangles' indices in that order; bounds
// reports each rectangle.
func overlapOrder(r Rect, n int, bounds func(int) Rect) []int {
	if n <= 0 {
		return nil
	}
	w0, h0 := max(r.Width, 1), max(r.Height, 1)
	type rank struct {
		i              int
		area, distance float64
	}
	ranks := make([]rank, n)
	for i := range n {
		b := bounds(i)
		ow := min(r.X+w0, b.X+b.Width) - max(r.X, b.X)
		oh := min(r.Y+h0, b.Y+b.Height) - max(r.Y, b.Y)
		k := rank{i: i}
		if ow > 0 && oh > 0 {
			k.area = ow * oh
		} else {
			dx, dy := max(0, -ow), max(0, -oh)
			k.distance = dx*dx + dy*dy
		}
		ranks[i] = k
	}
	// Insertion sort: there are a few displays, and ties keep the system's
	// order.
	for i := 1; i < n; i++ {
		for j := i; j > 0; j-- {
			a, b := ranks[j-1], ranks[j]
			if a.area > b.area || a.area == b.area && a.distance <= b.distance {
				break
			}
			ranks[j-1], ranks[j] = b, a
		}
	}
	order := make([]int, n)
	for i, k := range ranks {
		order[i] = k.i
	}
	return order
}
