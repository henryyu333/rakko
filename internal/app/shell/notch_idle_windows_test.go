//go:build windows

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/settings"
)

func windowsNotchRakko() *rakko {
	return &rakko{
		notchX:     870,
		notchY:     0,
		notchW:     180,
		notchH:     32,
		hasNotch:   true,
		x:          (1920 - sheetW) / 2,
		y:          0,
		dispBounds: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
		dispWork:   mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040},
		settings:   settings.Default(),
		appNames:   map[string]string{},
	}
}

func driveWindowsMonitor(t *testing.T, a *rakko, now time.Time, p mygo.Point) {
	t.Helper()
	oldCursor, oldState, oldTypes, oldDown := launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown
	t.Cleanup(func() {
		launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown = oldCursor, oldState, oldTypes, oldDown
	})
	launchSeams.CursorPoint = func() mygo.Point { return p }
	launchSeams.DragState = func() (bool, int64) { return false, 0 }
	launchSeams.DragTypes = func() []string { return nil }
	launchSeams.DragLeftDown = func() bool { return false }
	a.monitorDrag(now)
}

func TestWindowsNotchTopEdgeHoverTrigger(t *testing.T) {
	now := time.Now()
	cx := 960

	// Idle shell: only y = notchY + 0..2 within anchor width triggers peek.
	for _, y := range []int{0, 1, 2} {
		a := windowsNotchRakko()
		p := mygo.Point{X: cx, Y: y}
		if !a.pointerNearZone(p) {
			t.Fatalf("y=%d at top edge: pointerNearZone = false, want true", y)
		}
		driveWindowsMonitor(t, a, now, p)
		if !a.peeking {
			t.Fatalf("y=%d at top edge did not open peek", y)
		}
	}
	for _, x := range []int{870 - notchHoverPadX, 870 + 180 + notchHoverPadX} {
		a := windowsNotchRakko()
		p := mygo.Point{X: x, Y: 1}
		driveWindowsMonitor(t, a, now, p)
		if !a.peeking {
			t.Fatalf("top-edge horizontal boundary x=%d did not open peek", x)
		}
	}

	// Below the 3px top edge: an invisible hot zone must not cover tabs/title bars.
	for _, y := range []int{3, 4, 20, 32, 36} {
		a := windowsNotchRakko()
		p := mygo.Point{X: cx, Y: y}
		if a.pointerNearZone(p) {
			t.Fatalf("y=%d below top edge: pointerNearZone = true, want false", y)
		}
		driveWindowsMonitor(t, a, now, p)
		if a.peeking {
			t.Fatalf("y=%d below top edge unexpectedly opened peek", y)
		}
	}

	// Outside horizontal bounds at the top edge: must not trigger.
	for _, x := range []int{400, 870 - notchHoverPadX - 1, 870 + 180 + notchHoverPadX + 1} {
		a := windowsNotchRakko()
		p := mygo.Point{X: x, Y: 1}
		if a.pointerNearZone(p) {
			t.Fatalf("x=%d outside horizontal reach: pointerNearZone = true, want false", x)
		}
		driveWindowsMonitor(t, a, now, p)
		if a.peeking {
			t.Fatalf("x=%d outside horizontal reach unexpectedly opened peek", x)
		}
	}

	// Once peeking, moving down into the peek pill holds it; leaving retracts it;
	// after retracting, y=20 no longer re-triggers.
	a := windowsNotchRakko()
	driveWindowsMonitor(t, a, now, mygo.Point{X: cx, Y: 1})
	if !a.peeking {
		t.Fatal("initial top-edge hover did not open peek")
	}
	for _, p := range []mygo.Point{{X: cx, Y: 20}, {X: cx, Y: 40}} {
		driveWindowsMonitor(t, a, now, p)
		if !a.peeking {
			t.Fatalf("pointer at %+v inside peek shape dropped peek", p)
		}
	}
	driveWindowsMonitor(t, a, now, mygo.Point{X: cx, Y: 60})
	if a.peeking {
		t.Fatal("moving below the peek shape did not close peek")
	}
	driveWindowsMonitor(t, a, now, mygo.Point{X: cx, Y: 20})
	if a.peeking {
		t.Fatal("moving back to y=20 on an idle closed notch re-triggered peek")
	}
}

func TestWindowsNotchHoverUsesFullAnchorWhenWingsVisible(t *testing.T) {
	now := time.Now()
	a := windowsNotchRakko()
	a.playerFeature()
	a.clockWidget().SetSounds(func() {}, func() {})
	a.clockWidget().StartTimer(now, 5*time.Minute)

	// A running countdown no longer holds its wings open: unhovered,
	// only the top-edge strip triggers the peek, like the idle notch.
	if a.pointerNearZone(mygo.Point{X: 960, Y: 20}) {
		t.Fatal("unhovered countdown: pointerNearZone(960,20) = true, want false until the top edge triggers")
	}
	driveWindowsMonitor(t, a, now, mygo.Point{X: 960, Y: 1})
	if !a.peeking {
		t.Fatal("countdown wings: top-edge hover did not open peek")
	}
	p := mygo.Point{X: 960, Y: 20}
	if !a.pointerNearZone(p) {
		t.Fatal("countdown wings visible: pointerNearZone(960,20) = false, want true")
	}
	driveWindowsMonitor(t, a, now, p)
	if !a.peeking {
		t.Fatal("countdown wings visible: hover at y=20 did not hold peek")
	}
}

func TestWindowsNotchTopEdgeFollowsDisplayOriginAndIslandStyle(t *testing.T) {
	now := time.Now()

	// Secondary display above primary: notchY = -1080.
	sec := windowsNotchRakko()
	sec.notchY = -1080
	sec.y = -1080
	sec.dispBounds = mygo.Rectangle{X: 0, Y: -1080, Width: 1920, Height: 1080}
	driveWindowsMonitor(t, sec, now, mygo.Point{X: 960, Y: -1078})
	if !sec.peeking {
		t.Fatal("secondary display top edge y=-1078 did not open peek")
	}
	sec2 := windowsNotchRakko()
	sec2.notchY = -1080
	sec2.y = -1080
	sec2.dispBounds = mygo.Rectangle{X: 0, Y: -1080, Width: 1920, Height: 1080}
	driveWindowsMonitor(t, sec2, now, mygo.Point{X: 960, Y: -1077})
	if sec2.peeking {
		t.Fatal("secondary display y=-1077 (3px below top edge) unexpectedly opened peek")
	}

	// Top taskbar fallback / Island style keeps full island hover box.
	isl := windowsNotchRakko()
	isl.hasNotch = false
	isl.island = true
	isl.islandTop = islandTopGap
	driveWindowsMonitor(t, isl, now, mygo.Point{X: 960, Y: islandTopGap + 15})
	if !isl.peeking {
		t.Fatal("island style did not hover over its capsule")
	}
}
