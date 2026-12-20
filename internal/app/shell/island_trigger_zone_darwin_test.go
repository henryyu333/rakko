//go:build darwin

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestUpperBarrierZonesKeepTheMenuBar(t *testing.T) {
	// The Mac build must be untouched: a menu bar above the island (the
	// work area starts 25pt down) still stretches the zones to the
	// screen's top edge, where the shell is reachable.
	a := upperBarrierRakko(mygo.Rectangle{Y: 25, Width: 1920, Height: 1055})
	now := time.Now()
	for _, p := range []mygo.Point{
		{X: 960, Y: 0}, {X: 960, Y: 5}, {X: 960, Y: 24},
	} {
		if !a.overHoverAnchor(p, now) {
			t.Errorf("Mac hover at %+v lost the menu-bar rows", p)
		}
		if !a.dropBandX(p) {
			t.Errorf("Mac drop band at %+v lost the menu-bar rows", p)
		}
	}
}
