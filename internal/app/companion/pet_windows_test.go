//go:build windows

package companion

// Both platforms share the box-based petReturnTarget rule: a carried otter
// returns to the island capsule when its own box overlaps the capsule's zone,
// even when parked at the top of a Windows work area, and an otter released
// below the capsule stays on the desktop.

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestPetReturnUsesBoxOnWindows(t *testing.T) {
	h := newTestHost()
	h.island = true
	h.islandBox = mygo.Rectangle{X: 1200, Y: 0, Width: 180, Height: 32}
	capsule := h.islandBox

	// Box parked on the capsule at the top of the work area: stows.
	onCapsule := mygo.Rectangle{X: capsule.X + 20, Y: 0, Width: 74, Height: 96}
	if !petReturnTarget(h.Feature, onCapsule) {
		t.Fatalf("otter box %+v overlapping capsule %+v did not count as a return", onCapsule, capsule)
	}

	// Box released below the capsule: stays on desktop.
	belowCapsule := mygo.Rectangle{X: capsule.X + 20, Y: capsule.Y + capsule.Height + 8, Width: 74, Height: 96}
	if petReturnTarget(h.Feature, belowCapsule) {
		t.Fatalf("otter box %+v below capsule %+v counted as a return", belowCapsule, capsule)
	}
}
