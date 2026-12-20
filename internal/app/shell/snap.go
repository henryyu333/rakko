package shell

// 拖窗口到刘海分屏: a window dragged by its title bar toward the notch grows
// the 排列窗口 panel, the hovered tile previews its target on that display,
// and releasing the button arranges the window with Accessibility.

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/locales"
)

const (
	snapW, snapH   = 360, 150 // 排列窗口面板，从刘海长出
	snapPadX       = 12
	snapTitleTop   = 9
	snapGridTop    = 40
	snapTileW      = 108
	snapTileH      = 46
	snapTileGap    = 6
	snapTileR      = 11
	snapMiniW      = 34
	snapMiniH      = 22
	snapGhostR     = 12
	snapGhostEdge  = 1
	snapZonePad    = 8  // 触发区相对刘海的水平、上沿外扩
	snapZoneBottom = 40 // 触发区相对刘海下沿再向下
	snapDragDist   = 4.0
	snapMovedDist  = 2.0 // AX 帧位置变化多少算窗口真的在动
	snapGhostOmega = 18  // 预览框弹簧角速度（rad/s，临界阻尼）
	snapConfirmAt  = 120 * time.Millisecond
	snapConfirmGap = 180 * time.Millisecond
	// snapConfirmLife bounds how long the rakko keeps an arrangement alive
	// after the drag. The window server can re-apply its own drag-time tile
	// for up to about a second after the release (measured on macOS 27: a
	// move at the release and several repairs were each overwritten within
	// ~20 ms while its tiling settled), so the check waits for the target
	// to hold across two checks instead of giving up after a count.
	snapConfirmLife = 2 * time.Second
	snapConfirmTol  = 2.0
)

// snapTarget is one arrangement: the horizontal span of the window it
// covers (as fractions of the visible area), drawn in the tile's small
// screen icon.
type snapTarget struct {
	From, To float32
}

// snapTargets is the design's order: 左半、全屏、右半、左 1/3、中 1/3、右 1/3;
// snapTargetName says each one.
var snapTargets = []snapTarget{
	{0, 0.5},
	{0, 1},
	{0.5, 1},
	{0, 1.0 / 3},
	{1.0 / 3, 2.0 / 3},
	{2.0 / 3, 1},
}

// snapTargetName is the tile's name in the language of l.
func snapTargetName(l locales.Messages, slot int) string {
	switch slot {
	case 0:
		return l.SnapLeftHalf()
	case 1:
		return l.SnapFull()
	case 2:
		return l.SnapRightHalf()
	case 3:
		return l.SnapLeftThird()
	case 4:
		return l.SnapMidThird()
	}
	return l.SnapRightThird()
}

// snapGhost is the translucent target preview; it never takes the mouse.
type snapGhost struct {
	win            *mygo.Window
	frame          mygo.Rectangle // last applied screen rect
	target         mygo.Rectangle
	x, y, w, h     float64
	vx, vy, vw, vh float64
	at             time.Time
}

// snapConfirm is an arrangement applied at release that the rakko keeps
// checking for a moment. The window server may finish its own drag-time
// tiling after the AX frame is set; a second look and one re-apply makes
// Rakko's target stick.
type snapConfirm struct {
	win      snapWindow
	target   platform.Rect
	resize   bool
	at       time.Time
	until    time.Time
	last     platform.Rect
	haveLast bool
	nearAt   time.Time
}

// snapWindow is the Accessible window a session follows. The production
// value is platform.AppWindow; tests supply a fake without touching AX.
type snapWindow interface {
	Valid() bool
	Frame() (platform.Rect, bool)
	Settable() (move, resize bool)
	MoveResize(r platform.Rect, resize bool) error
	// ArrangementError reports why a posted arrangement did not land, once
	// the confirmation window has run out. A platform that arranges
	// synchronously has already reported from MoveResize and answers nil.
	ArrangementError(target platform.Rect, resize bool) error
	Release()
}

// snapState is one window-drag session. Zero is idle.
type snapState struct {
	armed     bool
	press     mygo.Point
	win       snapWindow
	start     platform.Rect // window frame at the press
	frame     platform.Rect // latest frame read while dragging
	move      bool          // the window's position is settable
	resize    bool          // the window's size is settable
	trusted   bool          // Accessibility at the press
	dragging  bool          // the press turned out to be a window drag
	hot       int           // hovered tile, -1 for none
	panel     bool          // the 排列窗口 panel is (or is closing as) the open panel
	drawn     bool          // the shell currently drawn is the snap box
	wasOpen   bool          // the rakko panel was already open when the snap panel took over
	prevLevel int           // that panel's level, restored when the snap panel leaves
	confirm   *snapConfirm  // the arrangement still being verified after the drag
	ghost     *snapGhost
}

// Seams for the headless tests and the smoke run.

// snapSlotRect is one arrangement's target in a display's visible frame
// (menu bar and Dock excluded). Needle edges share the boundary, so the six
// targets tile the frame exactly. Pure; unit-tested.
func snapSlotRect(work mygo.Rectangle, slot int) mygo.Rectangle {
	if slot < 0 || slot >= len(snapTargets) {
		return mygo.Rectangle{}
	}
	x0, x1 := 0, work.Width
	switch slot {
	case 0: // 左半
		x1 = work.Width / 2
	case 1: // 全屏
	case 2: // 右半
		x0 = work.Width / 2
	case 3, 4, 5: // 三等分
		i := slot - 3
		x0, x1 = work.Width*i/3, work.Width*(i+1)/3
	}
	return mygo.Rectangle{X: work.X + x0, Y: work.Y, Width: x1 - x0, Height: work.Height}
}

// snapAnchorRect is the resting anchor on screen: the measured hardware
// notch, or the floating island capsule. islandTop is where the shell
// starts inside the window (0 for the notch), so the trigger, the panel
// and the drawn shell all share one origin. Pure; unit-tested.
func snapAnchorRect(stripCenter, y, islandTop int, w, h float32) mygo.Rectangle {
	return mygo.Rectangle{
		X: stripCenter - int(w/2), Y: y + islandTop,
		Width: int(w + 0.5), Height: int(h + 0.5),
	}
}

// snapTriggerRect is the anchor's hot zone: its rectangle grown by
// snapZonePad on every side and another snapZoneBottom below its lower
// edge. Under the island style it follows the floating capsule. Pure;
// unit-tested.
func snapTriggerRect(anchor mygo.Rectangle) mygo.Rectangle {
	return mygo.Rectangle{
		X:      anchor.X - snapZonePad,
		Y:      anchor.Y - snapZonePad,
		Width:  anchor.Width + 2*snapZonePad,
		Height: anchor.Height + 2*snapZonePad + snapZoneBottom,
	}
}

// snapPanelRect is the panel's on-screen box: centred on the anchor, its
// top edge where the shell starts (the notch's top, or the island's
// floating top). Pure.
func snapPanelRect(stripCenter, top int) mygo.Rectangle {
	return mygo.Rectangle{X: stripCenter - snapW/2, Y: top, Width: snapW, Height: snapH}
}

// snapTileRect is one tile's box in screen coordinates. Pure.
func snapTileRect(panel mygo.Rectangle, slot int) mygo.Rectangle {
	col, row := slot%3, slot/3
	return mygo.Rectangle{
		X:      panel.X + snapPadX + col*(snapTileW+snapTileGap),
		Y:      panel.Y + snapGridTop + row*(snapTileH+snapTileGap),
		Width:  snapTileW,
		Height: snapTileH,
	}
}

// snapHotSlot is the tile under p, or -1 over a gap or outside the grid.
// Pure; unit-tested.
func snapHotSlot(panel mygo.Rectangle, p mygo.Point) int {
	for i := range snapTargets {
		if insideRect(p, snapTileRect(panel, i)) {
			return i
		}
	}
	return -1
}

// snapIsWindowDrag decides whether an armed press has become a window drag.
// A confirmed window whose position is changing wins even when the drag
// pasteboard changed: macOS starts a drag session for some window moves
// too. A file drag leaves the window still, so it never reaches that test.
// Without Accessibility the panel still appears, greyed out, so the user
// learns what is missing — movement alone is the only signal available
// then. Pure; unit-tested.
func snapIsWindowDrag(trusted, pressedWindow, movable, fileDrag bool, distance, frameMoved float64) bool {
	if trusted && pressedWindow && movable && frameMoved >= snapMovedDist {
		return true
	}
	if fileDrag {
		return false
	}
	if !trusted {
		return distance >= snapDragDist
	}
	return false
}

// snapPress starts (or replaces) a window-drag session at a left press.
// Presses on the rakko and its own interface windows never arm it.
func (a *rakko) snapPress(inside bool, button int, p mygo.Point) {
	if button != 0 || inside {
		return
	}
	a.cancelSnapConfirm()
	a.endSnapSession(false)
	if a.quitting || !a.settings.SnapWindows || a.notchW <= 0 || a.notchH <= 0 {
		return
	}
	s := &a.snap
	s.armed, s.press, s.hot = true, p, -1
	s.trusted = a.seam().AccessibilityProbe()
	if !s.trusted {
		return
	}
	w, pid, ok := a.seam().SnapAXWindowAt(float64(p.X), float64(p.Y))
	if !ok {
		s.armed = false
		return
	}
	move, resize := w.Settable()
	f, fok := w.Frame()
	if !move || !fok {
		w.Release()
		s.armed = false
		return
	}
	if pid == a.seam().OwnPID() && a.seam().SnapOwnWindow(a, f) {
		w.Release()
		s.armed = false
		return
	}
	s.win, s.move, s.resize = w, move, resize
	s.start, s.frame = f, f
}

// snapOwnWindowFrame reports whether f is one of Rakko's own interface
// windows: the notch overlay, a desktop pin, the basket, the preview, the
// Settings or 重新命名 window. AXWindowNumber is unsupported on macOS 27,
// so the frame is what identifies them. A normal window of the same
// process (the smoke test's, for one) is not Rakko's interface and may be
// arranged.
func (a *rakko) snapOwnWindowFrame(f platform.Rect) bool {
	if f.Width <= 0 || f.Height <= 0 {
		return false
	}
	var handles []uintptr
	if a.win != nil {
		handles = append(handles, a.win.NativeHandle())
	}
	if w := a.prefsWindow(); w != nil {
		handles = append(handles, w.NativeHandle())
	}
	if a.fileops != nil && a.fileops.RenameOpen() {
		handles = append(handles, a.fileops.RenameWindow().NativeHandle())
	}
	if h := a.trayFeature().BasketWindowHandle(); h != 0 {
		handles = append(handles, h)
	}
	if a.snap.ghost != nil && a.snap.ghost.win != nil {
		handles = append(handles, a.snap.ghost.win.NativeHandle())
	}
	for _, it := range a.pins {
		if it.win != nil {
			handles = append(handles, it.win.NativeHandle())
		}
	}
	for _, h := range handles {
		num := platform.WindowNumber(h)
		if num == 0 {
			continue
		}
		r, ok := platform.WindowScreenRect(num)
		if !ok {
			continue
		}
		if math.Abs(r.X-f.X) <= 1 && math.Abs(r.Y-f.Y) <= 1 &&
			math.Abs(r.Width-f.Width) <= 1 && math.Abs(r.Height-f.Height) <= 1 {
			return true
		}
	}
	return false
}

// snapTick follows an armed press while it is held and finishes the
// session on release. fileDrag is the system drag pasteboard state: a drag
// that wrote the pasteboard is a file drag, not a window move.
func (a *rakko) snapTick(now time.Time, p mygo.Point, fileDrag bool) {
	a.snapConfirmTick(now)
	s := &a.snap
	if s.armed {
		dx, dy := float64(p.X-s.press.X), float64(p.Y-s.press.Y)
		moved, window := 0.0, s.win != nil && s.win.Valid()
		if window {
			if f, ok := s.win.Frame(); ok {
				s.frame = f
				moved = math.Abs(f.X-s.start.X) + math.Abs(f.Y-s.start.Y)
			}
		}
		movingWindow := s.trusted && window && s.move && moved >= snapMovedDist
		if fileDrag && !movingWindow {
			// A drag that wrote the pasteboard and left the window still
			// is a file drag; the drop zone keeps that gesture.
			a.endSnapSession(true)
		} else if down := a.seam().DragLeftDown(); !down {
			a.snapRelease(p)
		} else {
			s.dragging = snapIsWindowDrag(s.trusted, window, s.move, fileDrag,
				math.Hypot(dx, dy), moved)
			if !s.dragging {
				a.advanceGhost(now)
				return
			}
			trigger := snapTriggerRect(a.snapAnchor())
			panel := a.snapPanelBox()
			if !s.panel && insideRect(p, trigger) {
				a.openSnapPanel()
			}
			if s.panel {
				// Once open, the panel itself is part of the active area:
				// the pointer must be able to travel down to the tiles.
				if !insideRect(p, trigger) && !insideRect(p, panel) {
					a.endSnapSession(true)
					a.advanceGhost(now)
					return
				}
				a.snapHover(p)
			}
		}
	}
	a.advanceGhost(now)
}

// snapHover updates the hovered tile and the preview box. Without
// Accessibility there is nothing to arrange: no tile lights up and no
// preview appears, only the permission row.
func (a *rakko) snapHover(p mygo.Point) {
	s := &a.snap
	prev := s.hot
	s.hot = -1
	if s.trusted && s.win != nil && s.win.Valid() {
		s.hot = snapHotSlot(a.snapPanelBox(), p)
	}
	if s.hot != prev {
		// The hovered tile is the panel's only changing picture while the
		// user drags another app's window; nothing else redraws it.
		a.seam().SnapInvalidate(a)
	}
	if s.hot < 0 {
		a.closeGhost()
		return
	}
	target := snapSlotRect(a.seam().SnapWorkAreaAt(screenPointOf(s.frame)), s.hot)
	a.showGhost(target)
}

// snapRelease finishes the press: arrange on the hovered tile, or cancel.
// Without Accessibility a panel that appeared stays open with what it is
// waiting for; the user can click 开启 (or anywhere else to dismiss it).
func (a *rakko) snapRelease(p mygo.Point) {
	s := &a.snap
	hadPanel := s.panel
	target := -1
	// Only a panel that actually opened, and is still open at the release,
	// may arrange anything. A hidden 360 × 150 box is not a target: the
	// drag can end beside the notch without ever opening it.
	if s.panel && a.visible && s.dragging && s.trusted && s.win != nil && s.win.Valid() {
		// Read the window once: the tile is computed from the same panel
		// geometry that is logged and used for the move.
		if f, ok := s.win.Frame(); ok {
			s.frame = f
		}
		target = snapHotSlot(a.snapPanelBox(), p)
	}
	resizeErr, moveErr := false, false
	resize := s.resize
	if target >= 0 {
		r := snapSlotRect(a.seam().SnapWorkAreaAt(screenPointOf(s.frame)), target)
		want := platform.Rect{
			X: float64(r.X), Y: float64(r.Y),
			Width: float64(r.Width), Height: float64(r.Height),
		}
		err := s.win.MoveResize(want, resize)
		switch {
		case errors.Is(err, platform.ErrAppWindowResize):
			resizeErr = true
		case err != nil:
			moveErr = true
		}
		// The window server can finish its drag-time tiling a frame or two
		// after this call and overwrite the frame. Keep the reference and
		// look again; a mismatch is re-applied once or twice.
		s.confirm = &snapConfirm{win: s.win, target: want, resize: resize,
			at: time.Now().Add(snapConfirmAt), until: time.Now().Add(snapConfirmLife)}
		s.win = nil
	}
	keepForPermission := hadPanel && !s.trusted
	a.endSnapSession(!keepForPermission)
	// The result is posted after the panel is gone (or the panel that was
	// underneath is back): with no rakko panel up it grows out of the notch
	// as a capsule instead of landing in a pill no one can see.
	switch {
	case resizeErr || (target >= 0 && !resize):
		// A failure like any other: on the search bar it reaches
		// Notification Center, and its pill carries the error dot.
		a.toastStatus(a.appLoc().SnapCantResize(), time.Now().Add(4*time.Second), statusErr)
	case moveErr:
		a.toastStatus(a.appLoc().SnapCantMove(), time.Now().Add(4*time.Second), statusErr)
	}
}

// snapConfirmTick checks the arrangement after the drag has settled. The
// window server may still be re-applying its own drag-time tile for a while
// after the release, so a frame it overwrites is arranged again once it has
// stopped moving; the rakko accepts the window's own frame only when the
// whole check runs out of time.
func (a *rakko) snapConfirmTick(now time.Time) {
	c := a.snap.confirm
	if c == nil || now.Before(c.at) {
		return
	}
	done := func() {
		c.win.Release()
		a.snap.confirm = nil
	}
	f, ok := c.win.Frame()
	if !ok {
		done()
		return
	}
	if now.After(c.until) {
		// The confirmation window ran out without the arrangement holding.
		// A platform that posts the move could not report synchronously;
		// it reports the refusal here, into the same notices a synchronous
		// refusal gets.
		switch err := c.win.ArrangementError(c.target, c.resize); {
		case errors.Is(err, platform.ErrAppWindowResize):
			a.toastStatus(a.appLoc().SnapCantResize(), time.Now().Add(4*time.Second), statusErr)
		case err != nil:
			a.toastStatus(a.appLoc().SnapCantMove(), time.Now().Add(4*time.Second), statusErr)
		}
		done()
		return
	}
	if snapFrameNear(f, c.target) {
		// The frame has to hold for one gap: the server can still apply
		// its tile a moment after accepting ours.
		if c.nearAt.IsZero() {
			c.nearAt = now
		} else if now.Sub(c.nearAt) >= snapConfirmGap {
			done()
			return
		}
		c.at = now.Add(snapConfirmGap)
		return
	}
	c.nearAt = time.Time{}
	if c.haveLast && f != c.last {
		// The server is still moving it: wait for it to settle.
		c.last = f
		c.at = now.Add(snapConfirmGap)
		return
	}
	c.last, c.haveLast = f, true
	c.at = now.Add(snapConfirmGap)
	c.win.MoveResize(c.target, c.resize)
}

// cancelSnapConfirm drops a pending verification without touching the
// window (quit path).
func (a *rakko) cancelSnapConfirm() {
	if c := a.snap.confirm; c != nil {
		c.win.Release()
		a.snap.confirm = nil
	}
}

// snapFrameNear reports whether two frames are the same arrangement
// within the one-point rounding the window server applies.
func snapFrameNear(a, b platform.Rect) bool {
	return math.Abs(a.X-b.X) <= snapConfirmTol && math.Abs(a.Y-b.Y) <= snapConfirmTol &&
		math.Abs(a.Width-b.Width) <= snapConfirmTol && math.Abs(a.Height-b.Height) <= snapConfirmTol
}

// endSnapSession drops the AX reference and the preview; hidePanel also
// folds a panel the session opened. The panel's shell geometry is retired
// by view() once the fold is over.
func (a *rakko) endSnapSession(hidePanel bool) {
	s := &a.snap
	if s.win != nil {
		s.win.Release()
	}
	s.win = nil
	s.armed, s.dragging, s.move, s.resize = false, false, false, false
	s.press = mygo.Point{}
	s.hot = -1
	a.closeGhost()
	if hidePanel {
		a.removeSnapPanel()
	}
}

// openSnapPanel shows the rakko as the 360 × 150 arrangement panel. When a
// panel is already open the snap panel takes it over in place: the level
// returns to the island and the content becomes the six tiles, with the
// shell morphing to its own box. show() would refuse (already visible), so
// this path sets the drawn state and the native frame itself.
func (a *rakko) openSnapPanel() {
	s := &a.snap
	if s.panel {
		return
	}
	s.panel, s.hot = true, -1
	if a.visible {
		s.wasOpen = true
		s.prevLevel = a.currentLevel()
		s.drawn = true
		a.level = 1
		a.jumpLevel = false
		a.syncMousePassThrough()
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	s.wasOpen, s.prevLevel = false, 0
	a.show(false)
}

// removeSnapPanel leaves the arrangement panel. A panel the drag opened
// folds away; one that was already open underneath returns to the level it
// had (its page is still current, because the snap panel never switched
// pages). drawn stays true for a fold so the shell animates from its own
// box, and clears at once when restoring a panel.
func (a *rakko) removeSnapPanel() {
	s := &a.snap
	if !s.panel {
		return
	}
	s.panel = false
	if !a.visible {
		s.wasOpen, s.prevLevel = false, 0
		return
	}
	if s.wasOpen {
		level := s.prevLevel
		s.wasOpen, s.prevLevel = false, 0
		s.drawn = false
		a.level = level
		if a.level < 1 {
			a.level = 1
		}
		// Put the old page back at once; only the shell has to spring
		// from the 360 × 150 box to its own.
		a.jumpLevel = true
		a.syncMousePassThrough()
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	a.hide(hidePassive)
}

// openSnapPermissions is the panel's 开启 button: the existing single
// permission flow, which opens Settings and walks the missing items.
func (a *rakko) openSnapPermissions() {
	a.removeSnapPanel()
	a.prefsFeature().ShowPermissions()
}

// snapAnchor is the current display's resting shell box on screen: the
// measured notch, or the island's floating capsule.
func (a *rakko) snapAnchor() mygo.Rectangle {
	w, h := a.anchorSize()
	return snapAnchorRect(a.stripCenter(), a.y, a.islandTop, w, h)
}

// screenPointOf is the AX frame's centre as the point that picks a display.
func screenPointOf(r platform.Rect) mygo.Point {
	return mygo.Point{X: int(math.Round(r.X + r.Width/2)), Y: int(math.Round(r.Y + r.Height/2))}
}

// setSnapWindows saves the setting; switching it off ends any session and
// folds a panel the session opened.
func (a *rakko) setSnapWindows(on bool) {
	if a.settings.SnapWindows == on {
		return
	}
	next := a.settings
	next.SnapWindows = on
	if !a.applySettings(next) {
		return
	}
	if !on {
		a.endSnapSession(true)
		a.cancelSnapConfirm()
	}
}

// showGhost points the preview box at target, creating its window on the
// first hover. Moving the window to the next tile is the spring in
// advanceGhost, not a jump.
func (a *rakko) showGhost(target mygo.Rectangle) {
	s := &a.snap
	if target.Width <= 0 || target.Height <= 0 {
		return
	}
	g := s.ghost
	if g == nil {
		g = &snapGhost{}
		s.ghost = g
		g.target = target
		g.frame = target
		g.x, g.y, g.w, g.h = float64(target.X), float64(target.Y), float64(target.Width), float64(target.Height)
		if a.win != nil {
			a.openGhostWindow(g)
		}
		return
	}
	g.target = target
}

// advanceGhost steps the preview's spring and applies the new frame. The
// window never takes the mouse; a headless rakko only keeps the target so
// the hover logic stays testable.
func (a *rakko) advanceGhost(now time.Time) {
	g := a.snap.ghost
	if g == nil {
		return
	}
	if g.at.IsZero() {
		g.at = now
		return
	}
	dt := min(max(now.Sub(g.at).Seconds(), 0), 0.1)
	g.at = now
	if dt > 0 {
		step := func(cur, vel *float64, target float64) {
			acc := snapGhostOmega*snapGhostOmega*(target-*cur) - 2*snapGhostOmega**vel
			*vel += acc * dt
			*cur += *vel * dt
		}
		step(&g.x, &g.vx, float64(g.target.X))
		step(&g.y, &g.vy, float64(g.target.Y))
		step(&g.w, &g.vw, float64(g.target.Width))
		step(&g.h, &g.vh, float64(g.target.Height))
	}
	r := mygo.Rectangle{
		X: int(math.Round(g.x)), Y: int(math.Round(g.y)),
		Width: max(1, int(math.Round(g.w))), Height: max(1, int(math.Round(g.h))),
	}
	if r == g.frame {
		return
	}
	g.frame = r
	if g.win != nil {
		platform.SetWindowFrame(g.win.NativeHandle(), r.X, r.Y, r.Width, r.Height)
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		g.win.Invalidate()
	}
}

// openGhostWindow creates the preview's native window at its target.
func (a *rakko) openGhostWindow(g *snapGhost) {
	f := g.frame
	w := newOverlayWindow(a.appLoc().WindowSnap(), f, 0, snapGhostView)
	g.win = w
	platform.ConfigureDragPreview(w.NativeHandle(), a.windowLevel())
	platform.SetWindowFrame(w.NativeHandle(), f.X, f.Y, f.Width, f.Height)
	w.ShowInactive()
}

// closeGhost destroys the preview window. Idempotent.
func (a *rakko) closeGhost() {
	g := a.snap.ghost
	a.snap.ghost = nil
	if g != nil && g.win != nil {
		g.win.Destroy()
	}
}

// snapGhostView paints a translucent light preview with a thin white edge.
func snapGhostView() {
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	ui.Column().Key("ghost").Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(16), style.Background(style.RGBA(255, 255, 255, 0.22)), style.BorderWidth(snapGhostEdge), style.BorderColor(style.RGBA(255, 255, 255, 0.4)))
}

// snapView lays out the 360 × 150 panel: the title at the top left, the
// 3 × 2 tile grid, and — without Accessibility — the permission row over
// the greyed out tiles.
func (a *rakko) snapView() {
	type snapViewState struct {
		trusted bool
		hot     int
	}
	ui.Column().Key("snap").Style(style.Width(snapW), style.Height(snapH)).Children(func() {
		ui.DynamicOn(func() snapViewState {
			_ = a.panelEpoch.Get()
			return snapViewState{trusted: a.snap.trusted, hot: a.snap.hot}
		}, func(st snapViewState) {
			trusted := st.trusted
			panelLabel("snap-title", l10n.Loc().SnapTitle(), 11, 600).
				Style(style.Position(style.Absolute), style.Left(14), style.Top(snapTitleTop), style.TextColor(ink3))
			grid := ui.Column().Key("snap-grid").Style(style.Position(style.Absolute), style.Left(snapPadX), style.Top(snapGridTop), style.Width(3*snapTileW+2*snapTileGap), style.Gap(snapTileGap))
			grid.Disabled(!trusted)
			if !trusted {
				grid = grid.Style(ui.LiveOpacity(0.35))
			}
			grid.Children(func() {
				for row := range 2 {
					ui.Row().Key(fmt.Sprintf("snap-row-%d", row)).Style(style.Width(style.Fill), style.Gap(snapTileGap)).Children(func() {
						for col := range 3 {
							a.snapTile(row*3+col, trusted)
						}
					})
				}
			})
			if !trusted {
				a.snapPermissionRow()
			}
		})
	})
}

// snapTile draws one arrangement: a small screen icon with the target
// region, then its name. The hovered tile takes the accent fill and edge.
func (a *rakko) snapTile(slot int, trusted bool) {
	t := snapTargets[slot]
	name := snapTargetName(l10n.Loc(), slot)
	hot := trusted && a.snap.hot == slot
	tileAttrs := []style.Attr{style.Width(snapTileW), style.Height(snapTileH), style.Radius(snapTileR), style.Padding(0, 10), style.Gap(8), style.Align(style.Center)}
	if hot {
		tileAttrs = append(tileAttrs, style.Background(accent.Alpha(0.28)), style.BorderWidth(1.5), style.BorderColor(accent))
	} else {
		tileAttrs = append(tileAttrs, style.Background(fill1))
	}
	tile := ui.Row().Key(fmt.Sprintf("snap-tile-%d", slot)).Style(tileAttrs...).
		Label(name)
	tile.Children(func() {
		mini := ui.Box().Key(fmt.Sprintf("snap-mini-%d", slot)).Style(style.Width(snapMiniW), style.Height(snapMiniH))
		mini.Draw(func(p *ui.Painter, r ui.Rect) {
			edge, inner := style.RGBA(255, 255, 255, 0.45), style.RGBA(255, 255, 255, 0.55)
			if hot {
				edge, inner = style.Hex("#FFFFFF"), accent
			}
			p.Border(r, edge, 1.4, 4)
			x := r.X + r.W*t.From
			p.Fill(ui.Rect{X: x, Y: r.Y + 1.4, W: r.W * (t.To - t.From), H: r.H - 2.8}, inner, 1)
		})
		n := panelLabel(fmt.Sprintf("snap-name-%d", slot), name, 11.5, 600)
		if hot {
			n.Style(style.TextColor(ink))
		} else {
			n.Style(style.TextColor(ink2))
		}
	})
}

// snapPermissionRow is the panel's one line without Accessibility: what is
// missing and the button that starts the existing permission flow.
func (a *rakko) snapPermissionRow() {
	ui.Row().Key("snap-perm").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(58), style.Height(34), style.Justify(style.Center)).Children(func() {
		row := ui.Row().Key("snap-perm-pill").Style(style.Height(26), style.Radius(13), style.Background(style.RGBA(0, 0, 0, 0.9)), style.BorderWidth(0.5), style.BorderColor(fill2), style.Padding(0, 10), style.Gap(8), style.Align(style.Center))
		row.Children(func() {
			ui.Text(l10n.Loc().SnapNeedsAccess()).Style(style.SingleLine(true), style.FontSize(11.5), style.TextColor(ink2))
			b := ui.ButtonBase().Key("snap-perm-open").Style(style.Height(20), style.Radius(10), style.Padding(0, 10), style.Align(style.Center), style.Justify(style.Center), style.Background(accent), style.Hover(style.Background(accent.Alpha(0.8)))).Label(l10n.Loc().SnapEnable())
			b.Children(func() {
				ui.Text(l10n.Loc().SnapEnable()).Style(style.SingleLine(true), style.FontSize(11), style.FontWeight(600), style.TextColor(ink))
			})
			b.OnClick(func() {
				a.openSnapPermissions()
			})
		})
	})
}

// snapPanelBox is the arrangement panel's on-screen box: centred on the
// island's axis when it fits, clamped into the visible frame otherwise,
// and growing upward when the island is too low for it.
func (a *rakko) snapPanelBox() mygo.Rectangle {
	if !a.island {
		return snapPanelRect(a.stripCenter(), a.frameTop()+a.sheetTop())
	}
	p := panelSpot(a.stripCenter(), a.anchorScreenTop(), islandIdleH, a.workArea(), snapW, snapH)
	return mygo.Rectangle{X: p.X, Y: p.Y, Width: p.W, Height: p.H}
}
