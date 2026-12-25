//go:build darwin

package shell

// Hit testing below the shell: an upward-growing island draws its shell
// above the island while the results sheet and page capsule hang under the
// drawn shell's top, not at the old anchor row.

import (
	"math"
	"testing"

	"github.com/egoist/mygo"

	"rakko/internal/settings"
)

func TestUpwardOverBelowUsesDrawnShellTop(t *testing.T) {
	up := islandRakko(false, settings.ShellStyleIsland)
	up.level = 1
	up.visible = true
	up.y = 750
	up.fx.w = homeShellW
	up.fx.h = homeShellH
	up.fx.openK = 1
	up.fx.resultsH = 60
	up.fx.navK = 1
	if !up.shellUp() {
		t.Fatal("bottom-mounted island fixture did not enter upward mode")
	}
	if !up.island {
		t.Fatal("fixture is not an island")
	}

	realTop := float32(up.y+up.islandTop+islandIdleH) - up.fx.h
	oldTop := float32(up.frameTop() + up.sheetTop())
	if oldTop == realTop {
		t.Fatalf("fixture does not separate the drawn and anchor tops: both %v", realTop)
	}
	left := float32(up.shellCentreX(up.fx.openK)) - up.fx.w/2
	centerX := int(math.Round(float64(left + up.fx.w/2)))
	rowY := int(math.Round(float64(realTop + up.fx.h + resultsGap + up.fx.resultsH/2)))
	if rowY <= int(realTop+up.fx.h+resultsGap) || rowY >= int(realTop+up.fx.h+resultsGap+up.fx.resultsH) {
		t.Fatalf("row point y %d is outside the drawn results sheet", rowY)
	}
	if !up.overBelow(mygo.Point{X: centerX, Y: rowY}) {
		t.Fatalf("a point on the drawn results row y=%d is not over the below boxes", rowY)
	}
	capsuleY := int(math.Round(float64(realTop + up.fx.h + resultsGap + up.fx.resultsH + navGap + navH/2)))
	if !up.overBelow(mygo.Point{X: centerX, Y: capsuleY}) {
		t.Fatalf("a point on the drawn page capsule y=%d is not over the below boxes", capsuleY)
	}
	// A point on the old anchor-row layout, near the left edge so the
	// centered page capsule cannot claim it.
	oldPt := mygo.Point{
		X: int(math.Round(float64(left + 2))),
		Y: int(math.Round(float64(oldTop + up.fx.h + resultsGap + up.fx.resultsH/2))),
	}
	if up.overBelow(oldPt) {
		t.Fatalf("old anchor-row point %+v still hits overBelow in upward mode", oldPt)
	}
}

func TestOverBelowDownwardModeUnchanged(t *testing.T) {
	down := islandRakko(false, settings.ShellStyleIsland)
	down.level = 1
	down.visible = true
	down.fx.w = homeShellW
	down.fx.h = homeShellH
	down.fx.openK = 1
	down.fx.resultsH = 60
	down.fx.navK = 1
	if down.shellUp() {
		t.Fatal("top-mounted island fixture unexpectedly grows upward")
	}
	if got, want := float32(down.frameTop())+down.shellTopLocal(down.fx.h, down.fx.openK), float32(down.frameTop()+down.sheetTop()); got != want {
		t.Fatalf("downward shell top = %v, want old sheet-top value %v", got, want)
	}
	top := float32(down.frameTop() + down.sheetTop())
	left := float32(down.shellCentreX(down.fx.openK)) - down.fx.w/2
	centerX := int(math.Round(float64(left + down.fx.w/2)))
	rowY := int(math.Round(float64(top + down.fx.h + resultsGap + down.fx.resultsH/2)))
	capsuleY := int(math.Round(float64(top + down.fx.h + resultsGap + down.fx.resultsH + navGap + navH/2)))
	for _, pt := range []mygo.Point{{X: centerX, Y: rowY}, {X: centerX, Y: capsuleY}} {
		if !down.overBelow(pt) {
			t.Fatalf("downward mode lost hit for %+v", pt)
		}
	}
	belowAll := mygo.Point{X: centerX, Y: int(math.Round(float64(top + down.fx.h + resultsGap + down.fx.resultsH + navGap + navH + 10)))}
	if down.overBelow(belowAll) {
		t.Fatalf("downward mode gained a hit below every box at %+v", belowAll)
	}
}
