//go:build darwin

package shell

import (
	"testing"
	"time"
)

// A resting shell asks for no further frames: neither an open or folded
// panel nor the idle island keeps the display loop awake. Notifications
// still wake it and settle back to rest.
func TestPanelRestStopsAskingForFrames(t *testing.T) {
	a := motionWindow()
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	a.visible = true
	a.invalidatePanelView()
	view.Advance(2 * time.Second)
	view.Frame()
	if view.FrameRequested() {
		t.Fatal("resting expanded panel still requested a frame")
	}
	a.visible = false
	a.invalidatePanelView()
	view.Advance(2 * time.Second)
	view.Frame()
	if view.FrameRequested() {
		t.Fatal("resting folded panel still requested a frame")
	}

	b := motionWindow()
	b.island = true
	b.islandTop = 38
	iv := newRealTester(b.view, 280, 120)
	iv.Frame()
	iv.Advance(200 * time.Millisecond)
	iv.Frame()
	if iv.FrameRequested() {
		t.Fatal("resting idle island still requested a frame")
	}
}

// The clipboard search field, created through the clipboard hotkey's
// production open path, keeps focus across the opening settle's frames and
// the shell returns to rest afterward.
func TestClipboardSearchFocusSurvivesFramesAndShellRests(t *testing.T) {
	a, view, _ := clipRakko(t, "alpha one", "beta two")
	a.openClipboardSearch()
	view.Frame()
	if !view.Focused(searchLabel) {
		t.Fatal("search field not focused after open")
	}
	for range 10 {
		view.Advance(16 * time.Millisecond)
		view.Frame()
	}
	if !view.Focused(searchLabel) {
		t.Fatal("search field lost focus across frames")
	}
	if view.FrameRequested() {
		t.Fatal("focused resting panel still requested a frame")
	}
}

// A rescheduled wake must not let the older timer clear the newer one or
// invalidate the settled shell when it fires late; the newer timer still
// fires and invalidates once at its own deadline.
func TestStalePanelWakeDoesNotClearNewTimer(t *testing.T) {
	a := motionWindow()
	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	now := start
	view := newFixedTester(a.view, float32(sheetW), float32(panelTestH), start)
	view.Frame()
	now = now.Add(16 * time.Millisecond)
	a.visible = true
	a.invalidatePanelView()
	view.Advance(2 * time.Second)
	now = now.Add(2*time.Second + 16*time.Millisecond)

	a.toastStatus("old", now.Add(4*time.Second), statusInfo)
	view.Frame()
	now = now.Add(16 * time.Millisecond)
	oldWake := a.panelStatusWake
	if oldWake.IsZero() {
		t.Fatal("status toast did not arm a wake")
	}

	a.toastStatus("new", now.Add(14*time.Second), statusInfo)
	view.Frame()
	now = now.Add(16 * time.Millisecond)
	newWake := a.panelStatusWake
	if newWake.IsZero() || !newWake.After(oldWake) {
		t.Fatalf("rescheduled wake = %v, want later than %v", newWake, oldWake)
	}
	rev := a.panelRev.Peek()

	if wait := oldWake.Sub(now) + 10*time.Millisecond; wait > 0 {
		view.Advance(wait)
		now = now.Add(wait + 16*time.Millisecond)
	}
	if !a.panelStatusWake.Equal(newWake) {
		t.Fatalf("stale wake cleared the new timer: wake=%v, want %v", a.panelStatusWake, newWake)
	}
	if got := a.panelRev.Peek(); got != rev {
		t.Fatalf("stale wake invalidated the settled panel: rev=%d -> %d", rev, got)
	}

	if wait := newWake.Sub(now) + 10*time.Millisecond; wait > 0 {
		view.Advance(wait)
	}
	if got := a.panelRev.Peek(); got <= rev {
		t.Fatalf("current wake did not invalidate the panel: rev=%d -> %d", rev, got)
	}
}
