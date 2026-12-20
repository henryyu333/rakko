//go:build darwin

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/settings"
)

func TestDarwinNotchHoverUnchanged(t *testing.T) {
	if notchTopEdgeHoverOnly {
		t.Fatal("notchTopEdgeHoverOnly must remain false on macOS")
	}
	a := &rakko{
		notchX:     645,
		notchY:     0,
		notchW:     180,
		notchH:     32,
		hasNotch:   true,
		x:          (1470 - sheetW) / 2,
		y:          0,
		dispBounds: mygo.Rectangle{X: 0, Y: 0, Width: 1470, Height: 956},
		settings:   settings.Default(),
		appNames:   map[string]string{},
	}
	oldCursor, oldState, oldTypes, oldDown := launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown
	t.Cleanup(func() {
		launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown = oldCursor, oldState, oldTypes, oldDown
	})
	p := mygo.Point{X: 735, Y: 20}
	launchSeams.CursorPoint = func() mygo.Point { return p }
	launchSeams.DragState = func() (bool, int64) { return false, 0 }
	launchSeams.DragTypes = func() []string { return nil }
	launchSeams.DragLeftDown = func() bool { return false }

	a.monitorDrag(time.Now())
	if !a.peeking {
		t.Fatal("macOS notch hover at y=20 inside the camera housing must still peek")
	}
}
