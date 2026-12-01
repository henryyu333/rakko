package main

import "testing"

// fakePinWindow records what happens to a pin's window after it is closed.
// A repaint that arrives after the destroy is exactly the 30ms race the pin
// used to lose.
type fakePinWindow struct {
	invalidates          int
	invalidatesDestroyed int
	destroys             int
	destroyed            bool
}

func (f *fakePinWindow) Invalidate() {
	f.invalidates++
	if f.destroyed {
		f.invalidatesDestroyed++
	}
}

func (f *fakePinWindow) Destroy() {
	f.destroys++
	f.destroyed = true
}

func (f *fakePinWindow) NativeHandle() uintptr { return 1 }

// TestShotPinCloseForgetsItsWindow: closing a pin (once, or twice) must
// destroy its window once and leave nothing the delayed repaint can reach.
func TestShotPinCloseForgetsItsWindow(t *testing.T) {
	a := &shelf{}
	w := &fakePinWindow{}
	p := &shotPin{a: a, win: w}
	a.shotPins = []*shotPin{p}

	p.close()
	p.repaintIfAlive()
	if w.destroys != 1 {
		t.Fatalf("close destroyed the window %d times, want 1", w.destroys)
	}
	if w.invalidates != 0 {
		t.Fatalf("the delayed repaint touched a destroyed window %d time(s)", w.invalidates)
	}

	p.close()
	if w.destroys != 1 {
		t.Fatalf("a second close destroyed the window again: %d destroys", w.destroys)
	}
	if len(a.shotPins) != 0 {
		t.Fatalf("closed pin still listed: %d", len(a.shotPins))
	}
}

// TestShotPinWindowClosedBeforeTheRepaint: the window's own close (Esc,
// double click, the red button) forgets the window before the repaint and
// a later close is a no-op.
func TestShotPinWindowClosedBeforeTheRepaint(t *testing.T) {
	a := &shelf{}
	w := &fakePinWindow{}
	p := &shotPin{a: a, win: w}
	a.shotPins = []*shotPin{p}

	p.windowClosed()
	p.repaintIfAlive()
	p.close()
	if w.invalidatesDestroyed != 0 {
		t.Fatalf("the delayed repaint ran on the closed window")
	}
	if w.invalidates != 0 {
		t.Fatalf("the delayed repaint ran on the closed window %d time(s)", w.invalidates)
	}
	if w.destroys != 0 {
		t.Fatalf("a closed window was destroyed again %d time(s)", w.destroys)
	}
	if len(a.shotPins) != 0 {
		t.Fatalf("closed pin still listed: %d", len(a.shotPins))
	}
}
