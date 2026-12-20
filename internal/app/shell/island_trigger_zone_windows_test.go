//go:build windows

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestUpperBarrierZonesKeepTheMenuBar(t *testing.T) {
	// Windows: a menu bar's rows become a top taskbar's. With the work area
	// starting 25pt down, the taskbar owns 0..24 and the stretch starts at
	// 25, where the island itself is reachable.
	a := upperBarrierRakko(mygo.Rectangle{Y: 25, Width: 1920, Height: 1055})
	now := time.Now()
	for _, p := range []mygo.Point{
		{X: 960, Y: 0}, {X: 960, Y: 5}, {X: 960, Y: 24},
	} {
		if a.overHoverAnchor(p, now) {
			t.Errorf("Windows hover at %+v ate a taskbar row", p)
		}
		if a.dropBandX(p) {
			t.Errorf("Windows drop band at %+v ate a taskbar row", p)
		}
	}
	for _, p := range []mygo.Point{
		{X: 960, Y: 25}, {X: 960, Y: 30},
	} {
		if !a.overHoverAnchor(p, now) {
			t.Errorf("Windows hover at %+v lost the work-area rows", p)
		}
		if !a.dropBandX(p) {
			t.Errorf("Windows drop band at %+v lost the work-area rows", p)
		}
	}
}
