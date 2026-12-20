//go:build darwin

package shell

import (
	apptools "rakko/internal/app/tools"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
	"rakko/internal/settings"
)

// dragRakko is a closed rakko on a notched display, mid incoming drag.
func dragRakko() *rakko {
	return &rakko{
		notchX: 600, notchY: 0, notchW: 180, notchH: 32,
		x: 410, y: 0,
		dispBounds: mygo.Rectangle{X: 0, Y: 0, Width: 1470, Height: 956},
		dragging:   true,
		settings:   settings.Default(),
	}
}

// driveMonitor stubs the drag/cursor seams and runs monitorDrag with p.
func driveMonitor(t *testing.T, a *rakko, p mygo.Point, active bool, serial int64, types []string) {
	t.Helper()
	old := launchSeams.CursorPoint
	oldS, oldT, oldD := launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown
	launchSeams.CursorPoint = func() mygo.Point { return p }
	launchSeams.DragState = func() (bool, int64) { return active, serial }
	launchSeams.DragTypes = func() []string { return types }
	launchSeams.DragLeftDown = func() bool { return active }
	a.monitorDrag(time.Now())
	launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown = old, oldS, oldT, oldD
}

// driveMonitorAt is driveMonitor with an explicit tick time, for the
// edgeLeaveDelay clock.
func driveMonitorAt(t *testing.T, a *rakko, now time.Time, p mygo.Point, active bool, serial int64, types []string) {
	t.Helper()
	old := launchSeams.CursorPoint
	oldS, oldT, oldD := launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown
	launchSeams.CursorPoint = func() mygo.Point { return p }
	launchSeams.DragState = func() (bool, int64) { return active, serial }
	launchSeams.DragTypes = func() []string { return types }
	launchSeams.DragLeftDown = func() bool { return active }
	a.monitorDrag(now)
	launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown = old, oldS, oldT, oldD
}

// A drag that never entered the menu-bar band gets nothing: no inBand,
// no panel, a menu-bar-high frame and a menu-bar-high guard corridor —
// even on the rows directly below the bar inside the band's width.
func TestDragBelowTheBarIsNotTheBand(t *testing.T) {
	a := dragRakko()
	t.Cleanup(a.stopDragGuard)
	a.dragging = false
	cx := a.stripCenter()
	g := a.dragGuardRegion()
	if g.Height != menuBandH(a.notchH)-1 {
		t.Fatalf("unentered guard corridor %d high, want menu-bar %d", g.Height, menuBandH(a.notchH)-1)
	}
	for _, y := range []int{menuBandH(a.notchH), menuBandH(a.notchH) + 8, dropBandH(a.notchH) - 1} {
		driveMonitor(t, a, mygo.Point{X: cx, Y: y}, true, 1, []string{"public.file-url"})
		if a.inBand || a.dropHot || a.visible {
			t.Fatalf("Y=%d below the bar: inBand=%v dropHot=%v visible=%v", y, a.inBand, a.dropHot, a.visible)
		}
		if f := a.desiredFrame(); f.Height > menuBandH(a.notchH) {
			t.Fatalf("Y=%d: frame %dpt tall exceeds the menu bar", y, f.Height)
		}
		if g := a.dragGuardRegion(); g.Height != menuBandH(a.notchH)-1 {
			t.Fatalf("Y=%d: corridor grew to %d without band entry", y, g.Height)
		}
	}
}

// monitorDrag must walk the band in and out: below-bar rows do not
// enter, the menu bar's own rows do (panel opens edgeOpened), the hold
// range keeps the band through the landing row, and leaving both band
// and panel past edgeLeaveDelay collapses it again.
func TestMonitorDragBandTransitions(t *testing.T) {
	a := dragRakko()
	t.Cleanup(a.stopDragGuard)
	a.dragging = false // the monitor owns the flag; start idle
	cx := a.stripCenter()
	// Outside the band's entry edge (below the bar): hint only.
	driveMonitor(t, a, mygo.Point{X: cx, Y: a.notchY + menuBandH(a.notchH) + 8}, true, 1, []string{"public.file-url"})
	if !a.dragging || a.inBand || a.dropHot || a.visible {
		t.Fatalf("below bar: dragging=%v inBand=%v dropHot=%v visible=%v", a.dragging, a.inBand, a.dropHot, a.visible)
	}
	if f := a.desiredFrame(); f.Height > menuBandH(a.notchH) {
		t.Fatalf("below the bar the frame is %dpt tall, above the menu bar", f.Height)
	}
	// Inside the menu bar: the drag enters the band and the panel opens.
	driveMonitor(t, a, mygo.Point{X: cx, Y: a.notchY + a.notchH - 1}, true, 1, []string{"public.file-url"})
	if !a.inBand || !a.dropHot || !a.visible || !a.edgeOpened {
		t.Fatalf("inside band: inBand=%v dropHot=%v visible=%v edgeOpened=%v", a.inBand, a.dropHot, a.visible, a.edgeOpened)
	}
	if g := a.dragGuardRegion(); g.Height != dropBandH(a.notchH)-1 {
		t.Fatalf("in-band corridor %d high, want landing %d", g.Height, dropBandH(a.notchH)-1)
	}
	// The hold range keeps the band on the landing row below the bar.
	driveMonitor(t, a, mygo.Point{X: cx, Y: a.notchY + dropBandH(a.notchH) - 1}, true, 1, []string{"public.file-url"})
	if !a.inBand {
		t.Fatal("the landing row dropped out of the band")
	}
	// …and loses it one row lower, or beside the band's width.
	driveMonitor(t, a, mygo.Point{X: cx, Y: a.notchY + dropBandH(a.notchH)}, true, 1, []string{"public.file-url"})
	if a.inBand {
		t.Fatal("one row past the landing row still counts as in-band")
	}
	a.inBand = true
	driveMonitor(t, a, mygo.Point{X: a.notchX - dropBandPadX - 1, Y: 10}, true, 1, []string{"public.file-url"})
	if a.inBand {
		t.Fatal("outside the band's width still counts as in-band")
	}
	// Re-entering the bar re-opens; then leaving band and panel past
	// edgeLeaveDelay collapses the edge-opened panel.
	driveMonitor(t, a, mygo.Point{X: cx, Y: a.notchY + a.notchH - 1}, true, 1, []string{"public.file-url"})
	if !a.inBand || !a.visible {
		t.Fatalf("re-entering the bar: inBand=%v visible=%v", a.inBand, a.visible)
	}
	a.animationStart = time.Time{} // the open animation is done
	driveMonitor(t, a, mygo.Point{X: 100, Y: 800}, true, 1, []string{"public.file-url"})
	driveMonitorAt(t, a, time.Now().Add(edgeLeaveDelay+time.Millisecond), mygo.Point{X: 100, Y: 800}, true, 1, []string{"public.file-url"})
	if a.visible {
		t.Fatal("leaving the band did not collapse the edge-opened panel")
	}
	if a.dropHot || a.inBand {
		t.Fatalf("after leaving: dropHot=%v inBand=%v", a.dropHot, a.inBand)
	}
	// Drag ends: the strip comes back to the no-drag resident frame.
	idle := (&rakko{notchX: 600, notchY: 0, notchW: 180, notchH: 32,
		x: 410, y: 0, settings: settings.Default()}).desiredFrame()
	driveMonitor(t, a, mygo.Point{X: 100, Y: 800}, false, 1, nil)
	if a.dragging || a.dropHot || a.inBand {
		t.Fatalf("drag end: dragging=%v dropHot=%v inBand=%v", a.dragging, a.dropHot, a.inBand)
	}
	if got := a.desiredFrame(); got != idle {
		t.Fatalf("after the drag the frame %+v did not return to idle %+v", got, idle)
	}
}

// A drag that leaves the panel auto-hides and suppresses itself; the same
// drag coming back to the band clears the suppression and opens the panel
// again. While suppressed the corridor pushes nothing, so the pointer (and
// the icon it carries) follows the user. A panel the user folds with Esc
// while the drag stays in the band stays folded: only a fresh entry into
// the band reopens it.
func TestDragReturningToTheBandReopensThePanel(t *testing.T) {
	var parks []bool
	oldPark := launchSeams.ParkNotchFilter
	launchSeams.ParkNotchFilter = func(parked bool) { parks = append(parks, parked) }
	t.Cleanup(func() { launchSeams.ParkNotchFilter = oldPark })
	parkedNow := func() bool { return len(parks) > 0 && parks[len(parks)-1] }

	a := dragRakko()
	t.Cleanup(a.stopDragGuard)
	a.dragging = false
	cx := a.stripCenter()
	enter := mygo.Point{X: cx, Y: a.notchY + a.notchH - 1}
	away := mygo.Point{X: 100, Y: 800}
	driveMonitor(t, a, enter, true, 1, []string{"public.file-url"})
	if !a.visible || !a.inBand {
		t.Fatalf("the drag did not open the panel: visible=%v inBand=%v", a.visible, a.inBand)
	}
	a.animationStart = time.Time{} // the open animation is done
	// Leaving both band and panel collapses it after the delay.
	driveMonitor(t, a, away, true, 1, []string{"public.file-url"})
	driveMonitorAt(t, a, time.Now().Add(edgeLeaveDelay+time.Millisecond), away, true, 1, []string{"public.file-url"})
	if a.visible || !a.suppressed {
		t.Fatalf("leaving did not suppress: visible=%v suppressed=%v", a.visible, a.suppressed)
	}
	if !parkedNow() {
		t.Fatal("the suppressed drag still had its corridor push the cursor")
	}
	// Esc folds the panel while the drag is still inside the band: the next
	// tick must not take that as an entry and reopen it.
	driveMonitor(t, a, enter, true, 1, []string{"public.file-url"})
	if !a.visible {
		t.Fatalf("re-entering the band did not open the panel: %+v", a)
	}
	a.animationStart = time.Time{}
	a.hide(hideExplicit)
	driveMonitor(t, a, enter, true, 1, []string{"public.file-url"})
	if a.visible || !a.suppressed {
		t.Fatalf("an Esc inside the band did not stay folded: visible=%v suppressed=%v", a.visible, a.suppressed)
	}
	// Leaving the band and entering again reopens it.
	driveMonitor(t, a, away, true, 1, []string{"public.file-url"})
	driveMonitor(t, a, enter, true, 1, []string{"public.file-url"})
	if a.suppressed || !a.dropHot || !a.visible || !a.inBand {
		t.Fatalf("returning to the band: suppressed=%v dropHot=%v visible=%v inBand=%v",
			a.suppressed, a.dropHot, a.visible, a.inBand)
	}
	if parkedNow() {
		t.Fatal("the corridor stayed parked after the drag re-entered the band")
	}
	// The landing row the guard clamps to stays inside the window.
	g := a.dragGuardRegion()
	if landing := g.Y + g.Height; landing >= a.desiredFrame().Height {
		t.Fatalf("landing %d outside frame %+v", landing, a.desiredFrame())
	}
}

// The incoming-drag frame must never exceed the menu bar's height while
// nothing taller is drawn: the widened hint stays band-high, and the
// wings/capsule's taller frames are not retained through a drag.
func TestIncomingDragFrameStaysInMenuBand(t *testing.T) {
	a := dragRakko()
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{Title: "Track"}))
	f := a.desiredFrame()
	bandW := max(180, a.notchW) + 2*dropBandPadX
	hintW := int(180+dropHintExtraW) + 2*earR // band may widen ±ears to cover the hint's corners
	if f.Height > max(32, a.notchH) {
		t.Fatalf("incoming-drag frame %dpt tall left the menu bar", f.Height)
	}
	if f.Width != max(bandW, hintW) {
		t.Fatalf("incoming-drag frame %dpt wide, want %d (band or hint+ears)", f.Width, max(bandW, hintW))
	}
	if f.X != a.stripCenter()-f.Width/2 || f.Y != a.y {
		t.Fatalf("incoming-drag frame %+v lost the notch anchor", f)
	}
	// Outside the band the drawn hint is also band-high: frame and shell
	// agree that nothing reaches below the menu bar.
	if w, h := a.peekSize(); h > float32(max(32, a.notchH)) {
		t.Fatalf("drag hint %.0fx%.0f exceeds the menu bar", w, h)
	}
}

// Entering the band aims the frame at the drop pill; mid-morph it still
// covers the drawn shell plus ears, and a fold remnant taller than the
// pill keeps its own room.
func TestDropBandFrameFollowsTheDrawnPill(t *testing.T) {
	a := dragRakko()
	a.dropHot = true
	f := a.desiredFrame()
	pillW := 180 + dropPillExtraW
	if f.Height != 32+dropPillBody || f.Width != pillW+2*earR {
		t.Fatalf("in-band frame %+v must cover the %dx%d pill plus ears", f, pillW, 32+dropPillBody)
	}
	// The pill mid-grow: the frame tracks the drawn shell plus ears.
	a.fx.peek, a.fx.w, a.fx.h = true, 240, 48
	f = a.desiredFrame()
	if f.Height != 64 || f.Width != max(pillW, 240)+2*earR {
		t.Fatalf("frame %+v does not follow the drawn pill", f)
	}
	// A fold remnant taller than the pill keeps its own room.
	a.fx.w, a.fx.h = 300, 90
	f = a.desiredFrame()
	if f.Height != 91 || f.Width != 300+2*earR {
		t.Fatalf("frame %+v clipped the fold remnant 300x90", f)
	}
}

// Rakko's own drag-out keeps the resident strip — no band, no hint.
func TestOwnDragKeepsTheNormalStrip(t *testing.T) {
	a := dragRakko()
	a.ownDrag = true
	f := a.desiredFrame()
	bandW := max(180, a.notchW) + 2*dropBandPadX
	if f.Width == bandW && f.Height == max(32, a.notchH) {
		t.Fatalf("own drag-out shrank to the drop band %+v", f)
	}
	if w, h := a.peekSize(); w == 180+dropPillExtraW || h == 32+dropPillBody {
		t.Fatalf("own drag-out drew the drop pill %.0fx%.0f", w, h)
	}
}

// Shake-to-summon arms only for drags carrying files or image data.
func TestDragSummonsBasketOnlyForFilesAndImages(t *testing.T) {
	for _, types := range [][]string{
		{"public.file-url"},
		{"NSFilenamesPboardType", "com.apple.finder.node"},
		{"com.apple.pasteboard.promised-file-url"},
		{"com.apple.NSFilePromiseItemMetaData"},
		{"public.png"},
		{"public.tiff", "public.utf8-plain-text"},
		{"public.heic"},
		{"public.file-promise"},
	} {
		if !dragSummonsBasket(types) {
			t.Fatalf("%v must summon the basket", types)
		}
	}
	for _, types := range [][]string{
		nil,
		{"public.utf8-plain-text"},
		{"public.utf8-plain-text", "NSStringPboardType"}, // Tern tab drag
		{"public.url", "public.utf8-plain-text"},         // a dragged link
		{"public.data"},
	} {
		if dragSummonsBasket(types) {
			t.Fatalf("%v must not summon the basket", types)
		}
	}
}

// The mouse-down observer and the peek shape both see the same drag band:
// outside it a drag press belongs to the app underneath, inside it the
// band accepts.
func TestIncomingDragAcceptsOnlyInsideTheBand(t *testing.T) {
	a := dragRakko()
	bandW := max(180, a.notchW) + 2*dropBandPadX
	f := a.desiredFrame()
	hintW := int(180+dropHintExtraW) + 2*earR
	if f.Width != max(bandW, hintW) {
		t.Fatalf("drag frame %d wide, want %d (band or hint+ears)", f.Width, max(bandW, hintW))
	}
	// The band's vertical reach is the guard's landing row: anything
	// below it is neither in the band nor the frame, so the drop
	// belongs to whatever is underneath.
	below := mygo.Point{X: a.notchX + a.notchW/2, Y: a.notchY + dropBandH(a.notchH) + 1}
	if a.dropBand(below) {
		t.Fatalf("point %+v below the band hit it", below)
	}
	if below.Y < f.Y+f.Height && below.X >= f.X && below.X < f.X+f.Width {
		t.Fatalf("point %+v below the band is inside the drag frame %+v", below, f)
	}
}

func TestEdgeLeaveWaitsForToolsPress(t *testing.T) {
	a := dragRakko()
	a.visible, a.edgeOpened, a.progress, a.tab = true, true, 1, pageTools
	p := a.toolsPage()
	p.EditingMode = true
	p.Press = &apptools.Press{ID: "zip", Dragging: true}
	now := time.Now()
	far := mygo.Point{X: 100, Y: 800}
	driveMonitorAt(t, a, now, far, false, 3, nil)
	driveMonitorAt(t, a, now.Add(2*edgeLeaveDelay), far, false, 3, nil)
	if !a.visible || p.Press == nil {
		t.Fatal("edge leave hid the panel and aborted an active tools press")
	}
	// Once the gesture ends, start a fresh leave countdown.
	p.Press = nil
	driveMonitorAt(t, a, now.Add(3*edgeLeaveDelay), far, false, 3, nil)
	if !a.visible {
		t.Fatal("the held gesture consumed the leave delay")
	}
	driveMonitorAt(t, a, now.Add(4*edgeLeaveDelay), far, false, 3, nil)
	if a.visible {
		t.Fatal("the panel did not resume passive hiding after the press ended")
	}
}

// A press delivered to our own window is the user's gesture, not an
// incoming drag: the notch corridor must stay parked for as long as the
// button is held. Otherwise a 1–3pt wobble on a band icon that lies under
// the corridor (the AI usage icon is the only one that does) gets the
// pointer warped onto the corridor's landing row and the press is lost.
func TestOwnWindowPressParksTheNotchCorridor(t *testing.T) {
	var parks []bool
	oldPark := launchSeams.ParkNotchFilter
	launchSeams.ParkNotchFilter = func(parked bool) { parks = append(parks, parked) }
	t.Cleanup(func() { launchSeams.ParkNotchFilter = oldPark })
	parkedNow := func() bool { return len(parks) > 0 && parks[len(parks)-1] }

	oldCursor, oldState, oldTypes, oldDown := launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown
	t.Cleanup(func() {
		launchSeams.CursorPoint, launchSeams.DragState, launchSeams.DragTypes, launchSeams.DragLeftDown = oldCursor, oldState, oldTypes, oldDown
	})
	a := dragRakko()
	t.Cleanup(a.stopDragGuard)
	a.dragging = false
	icon := mygo.Point{X: a.notchX - 25 + 7, Y: 12}
	held := false
	launchSeams.CursorPoint = func() mygo.Point { return icon }
	launchSeams.DragState = func() (bool, int64) { return false, 7 }
	launchSeams.DragTypes = func() []string { return nil }
	launchSeams.DragLeftDown = func() bool { return held }

	a.syncDragGuard()
	if parkedNow() {
		t.Fatal("an idle rakko parked the corridor")
	}
	// A press in another app is an incoming gesture: never parked.
	a.mouseDown(false, 0, icon)
	if parkedNow() {
		t.Fatal("a press outside our window parked the corridor")
	}
	// Our own press parks it for the whole hold, even as the button
	// travels the 2pt a real click wobbles.
	a.mouseDown(true, 0, icon)
	if !a.ownPress || !parkedNow() {
		t.Fatalf("the press did not park the corridor: ownPress=%v parks=%v", a.ownPress, parks)
	}
	held = true
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: icon.X, Y: icon.Y + 2} }
	a.monitorDrag(time.Now())
	if !parkedNow() {
		t.Fatal("the held press was unparked by a 2pt drag")
	}
	// The release brings normal protection back.
	held = false
	a.monitorDrag(time.Now())
	if a.ownPress || parkedNow() {
		t.Fatalf("the release left the corridor parked: ownPress=%v parks=%v", a.ownPress, parks)
	}
	// A foreign press starts a new gesture even if the 30ms poll missed
	// the release between two quick presses.
	a.mouseDown(true, 0, icon)
	a.mouseDown(false, 0, icon)
	if a.ownPress || parkedNow() {
		t.Fatal("a new foreign press inherited the panel's parked corridor")
	}
	// Dragging our own file out is a real drag: the corridor must protect
	// the top edge again the moment it starts.
	held = true
	a.mouseDown(true, 0, icon)
	if !parkedNow() {
		t.Fatal("the second press did not park the corridor")
	}
	a.BeginOwnDrag()
	if parkedNow() {
		t.Fatal("our own drag out left the corridor parked")
	}
	a.ownDrag = false
}

// TestEdgeAutoHideWaitsForTheDropCatch: a drag-opened panel whose receive
// failed still starts the otter's catch. While catchOn holds, leaving the
// panel must not count toward edgeLeaveDelay; once the retract is over the
// ordinary leave delay runs and collapses it.
func TestEdgeAutoHideWaitsForTheDropCatch(t *testing.T) {
	a := dragRakko()
	t.Cleanup(a.stopDragGuard)
	a.dragging = false
	cx := a.stripCenter()
	enter := mygo.Point{X: cx, Y: a.notchY + a.notchH - 1}
	driveMonitor(t, a, enter, true, 1, []string{"public.file-url"})
	if !a.visible || !a.edgeOpened || a.trayFeature().Received() {
		t.Fatalf("the drag did not open the panel: visible=%v edgeOpened=%v received=%v", a.visible, a.edgeOpened, a.trayFeature().Received())
	}
	a.animationStart = time.Time{}            // the open animation is done
	a.trayFeature().CatchDropForTest(120, 30) // the otter holds it; receive failed

	away := mygo.Point{X: 100, Y: 800}
	now := time.Now()
	driveMonitorAt(t, a, now, away, false, 1, nil)
	driveMonitorAt(t, a, now.Add(2*edgeLeaveDelay), away, false, 1, nil)
	if !a.visible {
		t.Fatal("the panel collapsed during the catch")
	}
	if !a.leftSince.IsZero() {
		t.Fatalf("leaving counted during the catch: leftSince %v", a.leftSince)
	}

	// The retract ends: the leave delay starts now, not before.
	end := time.Now()
	a.trayFeature().EndCatchForTest()
	driveMonitorAt(t, a, end, away, false, 1, nil)
	if !a.visible {
		t.Fatal("the panel collapsed before the leave delay after the catch")
	}
	driveMonitorAt(t, a, end.Add(edgeLeaveDelay+time.Millisecond), away, false, 1, nil)
	if a.visible {
		t.Fatal("leaving after the catch did not collapse the edge-opened panel")
	}
}
