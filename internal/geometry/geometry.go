// Package geometry holds the pure window geometry the desktop pins and the
// otter share: which display's work area a window belongs to, and how a
// window stays inside it. Nothing here reads the screen or owns a window.
package geometry

import "github.com/egoist/mygo"

// WorkAreaIn returns the work area of id from ds, or of the primary when the
// ID is absent (unplugged, or a test list that lacks it).
func WorkAreaIn(ds []mygo.Display, id int64) mygo.Rectangle {
	var primary mygo.Rectangle
	for _, d := range ds {
		if d.ID == id {
			return d.WorkArea
		}
		if d.Primary || primary == (mygo.Rectangle{}) {
			primary = d.WorkArea
		}
	}
	return primary
}

// Clamp holds r inside area: a window never sits under the menu bar or off
// its display.
func Clamp(r mygo.Rectangle, area mygo.Rectangle) mygo.Rectangle {
	r.X = min(max(r.X, area.X), max(area.X, area.X+area.Width-r.Width))
	r.Y = min(max(r.Y, area.Y), max(area.Y, area.Y+area.Height-r.Height))
	return r
}

// Contains reports whether p lies inside r: the left and top edges belong,
// the right and bottom edges do not.
func Contains(p mygo.Point, r mygo.Rectangle) bool {
	return p.X >= r.X && p.X < r.X+r.Width && p.Y >= r.Y && p.Y < r.Y+r.Height
}

// Abs is the absolute value of v.
func Abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Center centers a w×h window inside a display work area, as the Settings,
// Rename, note and whiteboard windows open.
func Center(w, h int, work mygo.Rectangle) mygo.Rectangle {
	return Clamp(mygo.Rectangle{
		X: work.X + (work.Width-w)/2, Y: work.Y + (work.Height-h)/2,
		Width: w, Height: h,
	}, work)
}
