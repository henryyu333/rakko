package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
	"rakko/internal/settings"
)

// islandBlankRakko is an island-style rakko with a native handle, an open
// panel to grow into, and the native seams recorded.
func islandBlankRakko(t *testing.T, occluded bool) (*rakko, *[]mygo.Rectangle) {
	t.Helper()
	stubKeyboard(t)
	a, _ := levelRakko(t)
	a.win = &mygo.Window{}
	a.winH = 1
	a.dispBounds = mygo.Rectangle{X: 0, Y: 0, Width: 1512, Height: 982}
	a.dispWork = mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 957}
	a.hasNotch, a.notchX, a.notchY, a.notchW, a.notchH = false, 696, 0, 120, 30
	a.island, a.islandTop = true, islandTopGap
	a.settings.ShellStyle = settings.ShellStyleIsland
	a.idleIslandDrawn = true
	a.level = 1
	a.visible = true // the target frame is the panel's: bigger than the capsule
	// A stand-in for the resting capsule window: already shown and on its
	// box, so no native window is created or touched.
	a.mainIdle = &mainIdleCapsule{win: &mygo.Window{}, frame: a.islandRect(), shown: true}

	origOcc, origSet, origCursor := launchSeams.WindowOccluded, launchSeams.SetNativeWindowFrame, launchSeams.CursorPoint
	t.Cleanup(func() {
		launchSeams.WindowOccluded, launchSeams.SetNativeWindowFrame, launchSeams.CursorPoint = origOcc, origSet, origCursor
	})
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 756, Y: 10} }
	origAccept, origLayer := launchSeams.SetOverlayAcceptsMouse, launchSeams.SetWindowLayer
	t.Cleanup(func() { launchSeams.SetOverlayAcceptsMouse, launchSeams.SetWindowLayer = origAccept, origLayer })
	launchSeams.SetOverlayAcceptsMouse = func(uintptr, bool) {}
	launchSeams.SetWindowLayer = func(uintptr, platform.Layer) {}
	launchSeams.WindowOccluded = func(uintptr) bool { return occluded }
	var sets []mygo.Rectangle
	launchSeams.SetNativeWindowFrame = func(_ uintptr, x, y, w, h int) {
		sets = append(sets, mygo.Rectangle{X: x, Y: y, Width: w, Height: h})
	}
	return a, &sets
}

func TestIslandDisplayDisconnectOrOccludedDoesNotDeadlockBlankFrame(t *testing.T) {
	capsule := mygo.Rectangle{X: 696, Y: 7, Width: 120, Height: 30}

	t.Run("occluded window resizes at once", func(t *testing.T) {
		a, sets := islandBlankRakko(t, true)
		a.frame = capsule
		a.blankQueued, a.blankFrame, a.blankQueuedAt = true, true, time.Now()
		a.syncWindowFrame()
		if len(*sets) != 1 || a.frame != (*sets)[0] || a.frame == capsule {
			t.Fatalf("occluded window did not resize: sets=%v frame=%v", *sets, a.frame)
		}
		if a.blankFrame || a.blankQueued || a.blankReady || !a.blankQueuedAt.IsZero() {
			t.Fatalf("blank handshake left behind: %+v", a)
		}

		a, _ = islandBlankRakko(t, true)
		a.visible = false
		a.frame = capsule
		a.beginClosedPeekBlank()
		if a.blankQueued || a.blankFrame {
			t.Fatal("beginClosedPeekBlank queued a blank frame for an occluded window")
		}
	})

	t.Run("window left on the unplugged display moves at once", func(t *testing.T) {
		a, sets := islandBlankRakko(t, false)
		a.frame = mygo.Rectangle{X: 3140, Y: 7, Width: 120, Height: 30} // on the gone 1920,0 2560x1440 display
		a.syncWindowFrame()
		if len(*sets) != 1 {
			t.Fatalf("native frame not set (waiting for a blank frame?): %v", *sets)
		}
		if !a.frameOnCurrentDisplay() || a.blankQueued || a.blankFrame {
			t.Fatalf("window still off the built-in display: frame=%v queued=%v", a.frame, a.blankQueued)
		}
	})

	t.Run("a healthy window still waits for the blank frame", func(t *testing.T) {
		a, sets := islandBlankRakko(t, false)
		a.frame = capsule
		a.syncWindowFrame()
		if len(*sets) != 0 || !a.blankQueued || !a.blankFrame || a.blankQueuedAt.IsZero() {
			t.Fatalf("expected a queued blank frame and no resize: sets=%v queued=%v", *sets, a.blankQueued)
		}
	})

	t.Run("a stuck wait times out", func(t *testing.T) {
		a, sets := islandBlankRakko(t, false)
		a.frame = capsule
		a.blankQueued, a.blankFrame = true, true
		a.blankQueuedAt = time.Now().Add(-2 * blankQueueTimeout)
		a.syncWindowFrame()
		if len(*sets) != 1 || a.blankQueued || a.blankFrame {
			t.Fatalf("timed-out wait did not release the resize: sets=%v queued=%v", *sets, a.blankQueued)
		}
	})

	t.Run("system wake clears the handshake and the cached frame", func(t *testing.T) {
		// Without a native window object only the bookkeeping runs: the
		// stale handshake and the cached frame (so the next sync places the
		// window again rather than trusting where it was before the sleep).
		a, _ := islandBlankRakko(t, false)
		a.win, a.mainIdle = nil, nil
		a.frame = capsule
		a.blankQueued, a.blankFrame, a.blankReady, a.blankQueuedAt = true, true, true, time.Now()
		origNearest := launchSeams.DisplayNearest
		t.Cleanup(func() { launchSeams.DisplayNearest = origNearest })
		launchSeams.DisplayNearest = func(mygo.Point) mygo.Display {
			b := mygo.Rectangle{X: 0, Y: 0, Width: 1512, Height: 982}
			return mygo.Display{ID: 1, Bounds: b, WorkArea: mygo.Rectangle{Y: 25, Width: 1512, Height: 957}, ScaleFactor: 2, Primary: true}
		}
		a.handleSystemWake()
		if a.blankFrame || a.blankQueued || a.blankReady || !a.blankQueuedAt.IsZero() {
			t.Fatalf("wake left blank state behind: %+v", a)
		}
		if a.frame != (mygo.Rectangle{}) {
			t.Fatalf("wake kept the cached frame %v", a.frame)
		}
	})
}

// A blank-frame handshake the window never painted must not stay armed
// when the target falls back to the current frame: the next growth resize
// would skip its transparent frame and stretch the capsule canvas.
func TestStaleBlankHandshakeClearsWhenTargetMatchesFrame(t *testing.T) {
	a, _ := islandBlankRakko(t, false)
	a.visible = false
	rest := a.targetFrame()
	a.frame = rest // no resize is pending at all
	a.blankQueued, a.blankFrame, a.blankReady = true, true, false
	a.blankQueuedAt = time.Now().Add(-2 * blankQueueTimeout)
	a.syncWindowFrame()
	if a.blankFrame || a.blankQueued || a.blankReady || !a.blankQueuedAt.IsZero() {
		t.Fatalf("a stale blank handshake stayed armed: blank=%v queued=%v ready=%v at=%v",
			a.blankFrame, a.blankQueued, a.blankReady, a.blankQueuedAt)
	}
}
