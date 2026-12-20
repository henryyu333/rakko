//go:build darwin

package shell

// The app switcher's shell-side tests: the peek shape, the window frame,
// the global-key lifecycle, the pointer routing and the live-priority rules.
// The mode's own model and row math are tested in internal/app/appswitch.

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appswitch "rakko/internal/app/appswitch"
	"rakko/internal/platform"
)

// Esc and an outside click close the wings without ever handing another
// app's focus anywhere: apps mode never took it, so there is nothing to
// restore — the close path must not call the focus hand-back.
func TestAppsCancelKeepsFocus(t *testing.T) {
	a := appSwitchRakko(t)
	st := &appsStub{paths: map[string]string{}}
	stubApps(t, a, st)
	a.prevAppPID = 99 // pretend the panel once held a remembered app
	restored := false
	old := launchSeams.AppIsActive
	launchSeams.AppIsActive = func() bool { restored = true; return true }
	t.Cleanup(func() { launchSeams.AppIsActive = old })
	a.appSwitch().Open()
	a.escape()
	if a.appsOn() {
		t.Fatal("Esc left the wings open")
	}
	if restored {
		t.Fatal("cancel reached the focus hand-back")
	}
	a.appSwitch().Open()
	a.mouseDown(false, 0, mygo.Point{X: 5, Y: 900})
	if a.appsOn() {
		t.Fatal("outside press left the wings open")
	}
	if restored {
		t.Fatal("outside press reached the focus hand-back")
	}
}

// The popover's frame coverage: desiredFrame grows to hold it, so its
// clicks reach the window instead of whatever is underneath.
func TestFrameCoversAppsPopover(t *testing.T) {
	a := appSwitchRakko(t)
	a.win = &mygo.Window{}
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().SetStateForTest(true, true, false, -1)
	a.fx.w, a.fx.h = a.appSwitch().Size()
	f := a.desiredFrame()
	r := a.appSwitch().PopSpot(a.fx.h)
	if r.X < f.X || r.X+r.Width > f.X+f.Width || r.Y < f.Y || r.Y+r.Height > f.Y+f.Height {
		t.Fatalf("frame %v does not cover the popover %v", f, r)
	}
	a.appSwitch().SetStateForTest(true, false, false, -1)
	f2 := a.desiredFrame()
	if f2.Height >= f.Height {
		t.Fatal("closing the popover must shrink the frame back")
	}
}

// A foreign file drag owns the shape over the wings: the switcher is not a
// drop target, and the mode survives to draw again when the drag ends.
func TestDragOutranksWings(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().SetStateForTest(true, false, false, -1)
	a.dragging = true
	pw, _ := a.peekSize()
	_, baseH := a.anchorSize()
	if pw != float32(max(180, a.notchW))+dropHintExtraW {
		t.Fatalf("foreign drag must take the hint shape, got %v", pw)
	}
	if baseH < 0 {
		t.Fatal("anchor")
	}
	a.dragging = false
	pw, _ = a.peekSize()
	if aw, _ := a.appSwitch().Size(); pw != aw {
		t.Fatalf("wings must own the shape again after the drag, %v != %v", pw, aw)
	}
}

// Opening the panel ends the mode; ending the mode never leaves keys or a
// popover behind, and the switcher's own open is idempotent through the
// toggle.
func TestModeLifecycleExclusive(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().Open()
	a.appSwitch().Open() // the second call is the toggle: it closes
	if a.appsOn() {
		t.Fatal("second openAppSwitch did not close the wings")
	}
	a.appSwitch().Open()
	if !a.appsOn() {
		t.Fatal("third openAppSwitch must reopen")
	}
	a.show(false)
	if a.appsOn() || !a.visible {
		t.Fatalf("show must end the mode and open the panel: on=%v visible=%v", a.appsOn(), a.visible)
	}
	if len(a.appSwitch().HeldKeys()) != 0 || a.appsMore() {
		t.Fatal("ending left keys or the popover behind")
	}
	// While the wings are open, a panel-opening path folds first.
	a.appSwitch().Open()
	a.appSwitch().Open()
	a.appSwitch().Open()
	if !a.appsOn() {
		t.Fatal("toggle parity broken")
	}
}

// setPeek(false) mid-mode must not strand the wings: the mode holds the
// peek target itself, so hover bookkeeping cannot fold it shut.
func TestAppsSurviveHoverFold(t *testing.T) {
	a := appSwitchRakko(t)
	a.win = &mygo.Window{}
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().Open()
	a.setPeek(false)
	a.peeking = false
	view := newRealTester(a.view, 1000, 400)
	view.Frame()
	if a.fx.peekW <= 0 || a.fx.peekH <= 0 {
		t.Fatalf("wings folded with the mode open: peek %.1fx%.1f", a.fx.peekW, a.fx.peekH)
	}
}

// A showing live notice pauses while the wings hold the shape and resumes
// with its remaining hold afterwards — the mode must not eat the reminder.
func TestAppsPausesLiveNotice(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	now := time.Now()
	a.pushLive(liveEvent{kind: liveCharging, label: "正在充电", pct: 80}, time.Second, now)
	if _, ok := a.liveNow(now, a.liveAllow()); !ok {
		t.Fatal("notice must show before the wings open")
	}
	a.appSwitch().Open()
	if _, ok := a.liveNow(now.Add(100*time.Millisecond), a.liveAllow()); ok {
		t.Fatal("wings must hide the notice, not draw it")
	}
	a.appSwitch().End()
	ev, ok := a.liveNow(now.Add(120*time.Millisecond), a.liveAllow())
	if !ok || ev.label != "正在充电" {
		t.Fatalf("notice must resume after the wings close, got %+v ok=%v", ev, ok)
	}
	// The remaining hold is the original minus what already showed, not a
	// restart and not zero.
	if !a.live.until.After(now.Add(time.Second)) {
		t.Fatalf("paused hold %v, want it pushed past its original end", a.live.until)
	}
}

// The manage rows' controls are clicked through the real button layer:
// 前移 on the second pinned row reorders, the first row's 上移 and last
// row's 下移 are dead, and 取消固定 of the last pinned app leaves the
// explicit empty list — never the defaults.
func TestManageRowButtonsClick(t *testing.T) {
	dir := t.TempDir()
	a := appSwitchRakko(t)
	a.dataDir = dir
	saved := []string{"com.t.one", "com.t.two"}
	a.settings.PinnedApps = &saved
	st := &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.one", Name: "One", PID: 1},
			{AppID: "com.t.two", Name: "Two", PID: 2},
		},
		paths:     map[string]string{"com.t.one": "/1", "com.t.two": "/2"},
		names:     map[string]string{"com.t.one": "One", "com.t.two": "Two"},
		installed: []mygo.InstalledApp{{ID: "com.t.cand", Name: "Cand"}},
	}
	stubApps(t, a, st)
	a.appSwitch().SetStateForTest(true, true, true, -1)
	a.appSwitch().Refresh()
	v := appsTester(a, 1000, 400)
	// Row i's centre in tester coords comes from the pane's recorded box:
	// head + i rows + half a row. Controls sit at the pane's right edge —
	// 上移/下移/取消固定 at 13/39/65 DIP in from the padding.
	rowTap := func(i int, fromRight float32) {
		t.Helper()
		pop := a.appSwitch().PopRect()
		if pop.Width <= 0 {
			t.Fatal("manage pane has no recorded box")
		}
		y := float32(pop.Y-a.frame.Y) + appswitch.PopHead + float32(i)*appswitch.PopRowH + appswitch.PopRowH/2
		x := float32(pop.X-a.frame.X) + float32(pop.Width) - 8 - fromRight
		v.ClickAt(ui.Point{X: x, Y: y})
		v.Frame()
	}
	// Two is the second pinned row (i=1): 前移 swaps it in front of One.
	rowTap(1, 73)
	if ids := pinned(a); len(ids) != 2 || ids[0] != "com.t.two" {
		t.Fatalf("上移 did not reorder: %v", ids)
	}
	// Now Two is first (i=0): its 上移 is the dimmed one — dead press.
	rowTap(0, 73)
	if ids := pinned(a); ids[0] != "com.t.two" {
		t.Fatalf("first row's 上移 must be inert, got %v", ids)
	}
	// One is the last row (i=1): its 下移 is dimmed — dead press.
	rowTap(1, 47)
	if ids := pinned(a); ids[1] != "com.t.one" {
		t.Fatalf("last row's 下移 must be inert, got %v", ids)
	}
	// 取消固定 removes by real button clicks; removing both leaves the
	// explicit empty — never the defaults.
	rowTap(0, 21)
	rowTap(0, 21)
	if ids := a.appSwitch().EffectivePinnedIDs(); ids == nil || len(ids) != 0 {
		t.Fatalf("removing the last pinned app resurrected defaults: %v", ids)
	}
	// The unpinned apps stay on the list as ordinary running seats — the
	// pinned section must be empty, never back-filled by defaults.
	if pinned := a.appSwitch().PinnedIDs(); len(pinned) != 0 {
		t.Fatalf("unpinning all seated defaults: %v", pinned)
	}
}

// The popover's seats are clicked through the same path: the wing's 更多
// button opens it, a running row switches, and 编辑常用应用 takes the
// manage pane.
func TestAppsPopoverClicks(t *testing.T) {
	a := appSwitchRakko(t)
	saved := []string{"com.t.pin"}
	a.settings.PinnedApps = &saved
	st := &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.pin", Name: "Pin", PID: 1},
			{AppID: "com.t.x", Name: "Xray", PID: 2},
			{AppID: "com.t.y", Name: "Yankee", PID: 3},
			{AppID: "com.t.z", Name: "Zulu", PID: 4},
			{AppID: "com.t.w", Name: "Whisky", PID: 5},
		},
		paths: map[string]string{"com.t.pin": "/P"},
		actOK: map[int]bool{5: true},
	}
	stubApps(t, a, st)
	a.appSwitch().Open()
	v := appsTester(a, 1000, 400)
	if err := v.Click("更多"); err != nil {
		t.Fatalf("more button: %v", err)
	}
	v.Frame()
	if !a.appsMore() {
		t.Fatal("更多 button did not open the popover")
	}
	// The overflow rows: 4 running minus the seats the right wing drew —
	// on a wide display only Zulu spills into 更多.
	if rows := a.appSwitch().MoreIDs(); len(rows) != 1 || rows[0] != "com.t.z" {
		t.Fatalf("overflow rows %v, want only Zulu", rows)
	}
	for _, name := range a.appSwitch().MoreNames() {
		if !v.HasText(name) {
			t.Fatalf("popover missing row %s", name)
		}
	}
	if err := v.Click("Zulu"); err != nil {
		t.Fatalf("overflow row: %v — texts: %v", err, v.Texts())
	}
	v.Frame()
	if a.appsOn() {
		t.Fatal("clicking an overflow row must switch and fold")
	}
	if len(st.reopened) != 1 || st.reopened[0] != "com.t.z" {
		t.Fatalf("popover row reopened %v, want zulu's bundle", st.reopened)
	}
	if len(st.activated) != 0 {
		t.Fatalf("pid activate leaked past the reopen: %v", st.activated)
	}
}

// 中央即搜索：inside presses on the anchor column open the panel; outside
// presses routed through the AppKit path take the same search path instead
// of being swallowed by the mode. The wing's inert padding still does
// nothing and the entry's own press opens the wings.
func TestAppsAnchorStillSearches(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().Open()
	v := appsTester(a, 1000, 400)
	// inside: the anchor column's free area (above the collapse chevron)
	// is a search press — innermost element wins, so the chevron is safe.
	v.ClickAt(ui.Point{X: float32(a.frame.Width) / 2, Y: 8})
	v.Frame()
	if !a.visible || a.appsOn() {
		t.Fatalf("anchor click must fold wings into search: visible=%v on=%v", a.visible, a.appsOn())
	}
	a.hide(hideExplicit)
	// outside routing: a press delivered off-window over the anchor takes
	// the same search path, not the swallow.
	a.appSwitch().Open()
	a.mouseDown(false, 0, mygo.Point{X: a.notchX + a.notchW/2, Y: a.notchH / 2})
	if !a.visible || a.appsOn() {
		t.Fatalf("outside anchor press must open search: visible=%v on=%v", a.visible, a.appsOn())
	}
	a.hide(hideExplicit)
}

// Cornered island: a dragged island keeps the wings inside the work area
// by dropping seats on the pinned side — the drawn shell leans off the
// anchor, and its hit box follows the same geometry.
func TestAppsGeomCorneredIsland(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.island = true
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 1000, Height: 800}
	a.dispBounds = a.dispWork
	// The drag clamp keeps the island inside the display: the capsule's
	// right edge can sit at the work area's at most.
	a.islandDX = a.dispWork.X + a.dispWork.Width - islandIdleW/2 - (a.notchX + a.notchW/2) // capsule centre 940
	a.appSwitch().SetStateForTest(true, false, false, -1)
	g := a.appSwitch().Geometry()
	cx := float32(a.stripCenter())
	work := float32(a.dispWork.Width)
	if g.RightSeats != 0 {
		t.Fatalf("pinned island must lose its right seats, got %d", g.RightSeats)
	}
	if g.LeftSeats != appswitch.MaxSeats {
		t.Fatalf("roomy side keeps its seats, got %d", g.LeftSeats)
	}
	left := cx + float32(g.Offset) - (float32(120)+g.LeftWidth+g.RightWidth)/2
	right := cx + float32(g.Offset) + (float32(120)+g.LeftWidth+g.RightWidth)/2
	if left < 8-0.5 || right > work+0.5 {
		t.Fatalf("shifted shell %.0f..%.0f escapes the work area", left, right)
	}
	// The hit box must sit on the drawn shell, not the anchor.
	a.fx.w, a.fx.h = a.appSwitch().Size()
	a.fx.peekKind = peekApps
	p := mygo.Point{X: int(left + 10), Y: 5}
	if !a.overShellShapeAt(p, a.fx.w, a.fx.h, 0, 0, 0) {
		t.Fatal("drawn wing is outside its own hit box")
	}
	p = mygo.Point{X: int(cx) + 120/2 + int(g.RightWidth) + 30, Y: 5}
	if a.overShellShapeAt(p, a.fx.w, a.fx.h, 0, 0, 0) {
		t.Fatal("a point past the dropped seats still hits the shell")
	}
}

// The wings' frame keeps a strip under the drawn shell for the hover tips:
// tall enough for one, and outside the shell the gate hits.
func TestWingsFrameReservesTipRoom(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.appSwitch().SetStateForTest(true, false, false, -1)
	a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
	_, shellH := a.appSwitch().Size()
	frame := a.desiredFrame()
	want := a.y + a.sheetTop() + int(math.Ceil(float64(shellH))) + appswitch.TipRoom
	if frame.Y+frame.Height < want {
		t.Fatalf("frame %+v leaves no tip strip: its bottom must reach %d", frame, want)
	}
	// The strip stays transparent for clicks: no wing hit shape covers it.
	below := mygo.Point{X: frame.X + frame.Width/2, Y: a.y + a.sheetTop() + int(shellH) + appswitch.TipRoom/2}
	if a.overShell(below) {
		t.Fatalf("the tip strip must not belong to the shell: %v", below)
	}
	if a.overPeekPill(below) {
		t.Fatalf("the tip strip must not belong to the peek pill: %v", below)
	}
}

// The wing hover tip hangs below its icon, outside the black shell: its
// pixels start under the shell's bottom edge, and none of them reach the
// hardware notch's rows at the top of the window.
func TestWingTipHangsBelowTheShell(t *testing.T) {
	a := appSwitchRakko(t)
	pins := []string{"com.t.one", "com.t.two", "com.t.three", "com.t.four"}
	stubApps(t, a, &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.one", Name: "One", PID: 1},
			{AppID: "com.t.two", Name: "Two", PID: 2},
			{AppID: "com.t.three", Name: "Three", PID: 3},
			{AppID: "com.t.four", Name: "Four", PID: 4},
		},
		paths: map[string]string{},
	})
	a.settings.PinnedApps = &pins
	a.appSwitch().SetStateForTest(true, false, false, -1)
	a.appSwitch().Refresh()
	a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
	a.frame = a.desiredFrame()
	_, appsH := a.appSwitch().Size()
	shellH := int(math.Ceil(float64(appsH)))
	_, baseH := a.anchorSize()
	v := newRealTester(a.view, float32(a.frame.Width), float32(a.frame.Height))
	v.Frame()
	v.Frame()
	// Seat 3 is the pinned seat nearest the anchor — the one whose side-
	// hung tip used to reach into the camera housing. Its centre in window
	// coordinates comes from the same wing math the view lays out with.
	g := a.appSwitch().Geometry()
	baseW, _ := a.anchorSize()
	centre := float64(a.stripCenter()) + float64(g.Offset)
	left := centre - float64(baseW+g.LeftWidth+g.RightWidth)/2
	seatX := left + float64(appswitch.WingPadX+appswitch.ButtonSize/2) + 3*float64(appswitch.ButtonSize+appswitch.ButtonGap) - float64(a.frame.X)
	seatY := float64(a.frameTop()+a.sheetTop()) + float64(a.fx.h)/2 - float64(a.frame.Y)
	v.MoveTo(ui.Point{X: float32(seatX), Y: float32(seatY)})
	v.Frame()
	v.Advance(700 * time.Millisecond) // past the SDK's 600ms tip delay
	v.Frame()

	img := v.Image()
	if img == nil {
		t.Fatal("the tester drew no frame")
	}
	// The tip's own fill (#2C2C2E, the theme's Inverse) is unique on the
	// wings: black shell, white-ish icons, 10% hover fill. Its bounding
	// box is the tip's box.
	minY, maxY := img.Bounds().Max.Y, -1
	minX, maxX := img.Bounds().Max.X, -1
	top := 0
	seen := false
	for py := img.Bounds().Min.Y; py < img.Bounds().Max.Y; py++ {
		for px := img.Bounds().Min.X; px < img.Bounds().Max.X; px++ {
			r, g, b, _ := img.At(px, py).RGBA()
			if r>>8 != 44 || g>>8 != 44 || b>>8 != 46 {
				continue
			}
			seen = true
			if py < minY {
				minY = py
			}
			if py > maxY {
				maxY = py
			}
			if px < minX {
				minX = px
			}
			if px > maxX {
				maxX = px
			}
			if py < int(math.Ceil(float64(baseH))) {
				top++
			}
		}
	}
	if !seen {
		t.Fatal("no tooltip painted under the hovered seat")
	}
	if top != 0 {
		t.Fatalf("%d tooltip pixels sit in the hardware notch's rows (%d high)", top, int(math.Ceil(float64(baseH))))
	}
	if minY < shellH {
		t.Fatalf("tooltip starts at y=%d, above the shell's bottom edge (%d): it must hang below", minY, shellH)
	}
	// And it is this seat's tip, centred under the button it belongs to,
	// not a stray pixel somewhere else in the window.
	if centre := float64(minX + (maxX-minX)/2); math.Abs(centre-seatX) > 60 {
		t.Fatalf("the tip sits at x≈%.0f, not under seat 3 at x≈%.0f", centre, seatX)
	}
}

// TestFrameCoversShiftedWings is the permanent form of the gate probe that
// caught a real clip: an island dragged to either edge leans the drawn
// wings off the anchor axis by off, and desiredFrame must union that drawn
// range — a negative offset grows the frame's LEFT edge, not just its
// width. Covers both sides, both offset signs, the popover open and shut,
// and a mid-fold frame where apps.on already ended but peekApps is still
// the drawn kind.
func TestFrameCoversShiftedWings(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	edge := []struct {
		name string
		dx   func(a *rakko) int
		sign float32 // expected appsDrawOff sign: −1 left-lean, +1 right-lean
	}{
		// Island pinned to the left edge: room is on the right, the right
		// wing outgrows the left — the drawn shell leans RIGHT (off > 0),
		// so the frame must extend its right edge.
		{"left edge, off>0", func(a *rakko) int {
			return a.dispWork.X + islandIdleW/2 + 8 - a.anchorCenterX()
		}, 1},
		// Right edge mirrors it: the left wing outgrows, the shell leans
		// LEFT (off < 0) — the geometry the gate clipped — and the frame
		// must move its left edge out.
		{"right edge, off<0", func(a *rakko) int {
			return a.dispWork.X + a.dispWork.Width - islandIdleW/2 - 8 - a.anchorCenterX()
		}, -1},
	}
	for _, e := range edge {
		for _, more := range []bool{false, true} {
			for _, folded := range []bool{false, true} {
				name := e.name
				if more {
					name += " +popover"
				}
				if folded {
					name += " mid-fold"
				}
				t.Run(name, func(t *testing.T) {
					a := appSwitchRakko(t)
					a.island = true
					a.islandDX = e.dx(a)
					a.win = &mygo.Window{}
					// Mid-fold: the mode ended but the wings still draw.
					a.appSwitch().SetStateForTest(!folded, more, false, -1)
					a.fx.peekKind = peekApps
					a.fx.peek = true
					w, h := a.appSwitch().Size()
					a.fx.w, a.fx.h = w, h
					f := a.desiredFrame()
					off := a.appSwitch().DrawOffset()
					if folded && off == 0 {
						t.Skip("mid-fold draws no lean on this geometry")
					}
					if !folded && off*e.sign <= 0 {
						t.Fatalf("edge case produced off %.1f, want sign %.0f", off, e.sign)
					}
					cx := float32(a.stripCenter()) + off
					l, r := cx-w/2, cx+w/2
					if l < float32(f.X) || r > float32(f.X+f.Width) {
						t.Fatalf("drawn wings %.1f..%.1f clipped by frame %d..%d (off %.1f)",
							l, r, f.X, f.X+f.Width, off)
					}
					if more {
						pop := a.appSwitch().PopSpot(h)
						if pop.X < f.X || pop.X+pop.Width > f.X+f.Width ||
							pop.Y < f.Y || pop.Y+pop.Height > f.Y+f.Height {
							t.Fatalf("popover %v escapes frame %v (off %.1f)", pop, f, off)
						}
					}
				})
			}
		}
	}
}

// 右翼无位时「更多」退到锚点下沿：一颗真实可达的按钮打开浮层，溢出座位
// 与管理入口照常工作——不只是 moreRows 返回列表。
func TestAppsMoreSeatWithoutRightWing(t *testing.T) {
	a := appSwitchRakko(t)
	a.island = true
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600}
	a.dispBounds = a.dispWork
	a.islandDX = a.dispWork.X + a.dispWork.Width - islandIdleW/2 - 8 - a.anchorCenterX()
	saved := []string{"com.t.pin"}
	a.settings.PinnedApps = &saved
	stubApps(t, a, &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.pin", Name: "Pin", PID: 1},
			{AppID: "com.t.a", Name: "Alpha", PID: 2},
		},
		paths: map[string]string{"com.t.pin": "/P"},
	})
	a.appSwitch().SetStateForTest(true, false, false, -1)
	a.appSwitch().Refresh()
	if _, rs := a.appSwitch().Slots(); rs != 0 {
		t.Skip("this display still fits a right wing")
	}
	v := appsTester(a, 800, 200)
	if err := v.Click("更多"); err != nil {
		t.Fatalf("fallback 更多 seat must be a real button: %v", err)
	}
	v.Frame()
	if !a.appsMore() {
		t.Fatal("clicking the fallback 更多 seat did not open the popover")
	}
	if a.appSwitch().PopRect().Width <= 0 {
		t.Fatal("popover did not record a drawn box")
	}
	if !v.HasText("Alpha") {
		t.Fatal("overflow rows must still be reachable without a right wing")
	}
}

// appsTester renders the closed rakko's peek content headlessly: the wings
// and — when open — the popover, at the same coordinates the real window
// would draw them.
func appsTester(a *rakko, w, h int) *ui.Tester {
	a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
	v := newRealTester(a.view, float32(w), float32(h))
	v.Frame()
	v.Frame()
	return v
}
