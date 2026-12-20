//go:build darwin

package shell

// Repairs from the stage review (2026-10-29): the tools grid's widget
// taps, its drag-out bounds and preview height, the catalogue's scrolling,
// the pinned window's width, the legacy pin rectangles, the light
// appearance's material sync and corner, the first-run test, the card
// marks and the overview's own deadlines. Each test fails on the build
// before its repair.

import (
	"os"
	"path/filepath"
	apptools "rakko/internal/app/tools"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/layout"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// toolsFixture is a headless rakko showing the tools page.
func toolsFixture(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s, dataDir: t.TempDir(), tab: pageTools, level: 2, visible: true}
	flushToolsLayoutOnCleanup(t, a)
	return a, toolsTester(a)
}

// TestWidgetCardTapRunsItsAction: a whole-card tap on a widget does what
// that widget always did — keep-awake toggles, the clipboard card copies
// its newest capture, AI 用量 opens its page — while the music card, whose
// transport buttons own every press, stays inert to a tap beside them.
func TestWidgetCardTapRunsItsAction(t *testing.T) {
	a, _ := toolsFixture(t)
	p := a.toolsPage()

	// 保持唤醒: the tap starts and stops the hold.
	power := newFakePower()
	mountAwake(a, newAwakeStub(power))
	a.awakeWidget().SetHost(a)
	p.Tapped("awake")
	if !a.awakeWidget().Active() || power.held() != 1 {
		t.Fatalf("a tap on 保持唤醒 did not start it: active=%v held=%d", a.awakeWidget().Active(), power.held())
	}
	p.Tapped("awake")
	if a.awakeWidget().Active() {
		t.Fatal("a second tap did not stop 保持唤醒")
	}

	// AI 用量: the page opens.
	usage := newUsageShell(t, true)
	a.registerPage(newUsagePage(usage.f))
	a.usage = usage.f
	p.Tapped("usage")
	if a.tab != pageUsage || a.currentLevel() != 2 {
		t.Fatalf("a tap on AI 用量 left tab=%s level=%d", a.tab, a.currentLevel())
	}

	// 音乐: a tap must not toggle playback; its own buttons do.
	before := a.status
	p.Tapped("playing")
	if a.status != before {
		t.Fatalf("a tap on the music card acted: %q", a.status)
	}
}

// TestToolsDropBelowTheViewportPins: a card released below the rows the
// scroll shows is dragged out of the panel, not reordered into a row the
// user cannot see.
func TestToolsDropBelowTheViewportPins(t *testing.T) {
	pinCanvasDrag(t)
	a, _ := toolsFixture(t)
	a.settings = settingsForTest()
	a.x, a.y = 400, 0
	a.frame = mygo.Rectangle{X: a.x, Y: a.y, Width: sheetW, Height: sheetH}
	l := toolsOverflowLayout()
	a.toolsLay = &l
	p := a.toolsPage()
	p.EditingMode = true
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	if p.Viewport.H <= 0 || p.Scroll.MaxY() <= 0 {
		t.Fatalf("fixture is not scrollable: viewport=%+v scroll=%+v", p.Viewport, p.Scroll)
	}
	// Below the visible viewport, still inside the grid's total height.
	py := p.Scroll.Y() + p.Viewport.H + 40
	before := a.toolsLayout().Cards
	last := before[len(before)-1].ID
	d := &apptools.Press{ID: last, Dragging: true, PX: 60, PY: py, Index: 0, CardX: 0, CardY: 0}
	p.DropAt(d, mygo.Point{X: 60, Y: 2000}, time.Time{})
	if len(a.pins) != 1 || a.pins[0].cardID != last {
		t.Fatalf("a release below the viewport did not pin: %d pins", len(a.pins))
	}
	if got := a.toolsLayout().Cards; len(got) != len(before)-1 {
		t.Fatalf("the release also reordered the grid: %d -> %d cards", len(before), len(got))
	}
}

// TestPinnedWideWidgetsKeepTwoColumns: the desktop form of the music,
// recent-file and clipboard widgets is 278pt even when the card sits in one
// grid column; a card that fits 136pt stays 136.
func TestPinnedWideWidgetsKeepTwoColumns(t *testing.T) {
	if got := pinCardWidth("playing", 1); got != pinCardW2 {
		t.Fatalf("a one-column music card pins %d wide, want %d", got, pinCardW2)
	}
	if got := pinCardWidth("note", 1); got != pinCardW2 {
		t.Fatalf("a one-column note card pins %d wide, want %d", got, pinCardW2)
	}
	if got := pinCardWidth("board", 1); got != pinCardW2 {
		t.Fatalf("a one-column board card pins %d wide, want %d", got, pinCardW2)
	}
	if got := pinCardWidth("awake", 1); got != pinCardW {
		t.Fatalf("保持唤醒 pins %d wide, want %d", got, pinCardW)
	}
	if got := pinCardWidth("awake", 2); got != pinCardW2 {
		t.Fatalf("a two-column 保持唤醒 pins %d wide, want %d", got, pinCardW2)
	}
	// The pin from a 1 × 1 grid card is wide on the desktop but returns to
	// its single column.
	pinCanvasDrag(t)
	a, _ := toolsFixture(t)
	a.settings = settingsForTest()
	a.mutateTools(func(l *layout.Layout) { l.SetCardSize("playing", 1, 1) })
	a.x, a.y = 400, 0
	a.frame = mygo.Rectangle{X: a.x, Y: a.y, Width: sheetW, Height: sheetH}
	p := a.toolsPage()
	p.EditingMode = true
	p.DropAt(&apptools.Press{ID: "playing", Dragging: true, PX: 60, PY: 2000, GrabDX: 10, GrabDY: 10}, mygo.Point{X: 60, Y: 2000}, time.Time{})
	if len(a.pins) != 1 || a.pins[0].cardW != pinCardW2 {
		t.Fatalf("the pinned music card is %+v, want a %dpt window", a.pins, pinCardW2)
	}
	disk, err := layout.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(disk.Pins) != 1 || disk.Pins[0].Span != 1 || disk.Pins[0].Rows != 1 {
		t.Fatalf("the pin recorded %+v, want the card's 1 × 1 grid size", disk.Pins)
	}
}

// TestLegacyPinKeepsItsReturnRect: a pin written by the build before the
// grid union stored the window's span (widened to two columns) and the
// canvas rectangle; the rectangle is the return size, and it survives the
// first save.
func TestLegacyPinKeepsItsReturnRect(t *testing.T) {
	dir := t.TempDir()
	old := `{
  "version": 2,
  "cards": [{"id": "ocr"}],
  "pins": [{"id": "playing", "span": 2, "display": "1", "x": 10, "y": 20,
            "homeX": 1, "homeY": 0, "homeW": 1, "homeH": 2}]
}`
	if err := os.WriteFile(filepath.Join(dir, layout.FileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := layout.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Pins) != 1 {
		t.Fatalf("pins = %+v", l.Pins)
	}
	pin := l.Pins[0]
	if pin.Span != 1 || pin.Rows != 2 {
		t.Fatalf("legacy pin return size = %d × %d, want the recorded 1 × 2", pin.Span, pin.Rows)
	}
	if pin.HomeW != 0 || pin.HomeH != 0 {
		t.Fatal("the legacy rectangle is still applied after the migration")
	}
	// The first save keeps it: 放回刘海 returns the music card 1 × 2.
	if err := layout.Write(dir, l); err != nil {
		t.Fatal(err)
	}
	again, err := layout.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Pins[0].Span != 1 || again.Pins[0].Rows != 2 {
		t.Fatalf("after a save the pin returns %d × %d", again.Pins[0].Span, again.Pins[0].Rows)
	}
}

// TestReduceMotionHoverShapeNeverSprings: with Reduce Motion on, the peek
// shape takes its new width and height on the frame the state changes, and
// the following frame does not move it again; with the preference off the
// same change keeps springing. (mygo's AnimateTo also snaps under Reduce
// Motion, so the shell's explicit jumps and the engine agree here: the
// test pins the behaviour either way.)
func TestReduceMotionHoverShapeNeverSprings(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		name := "spring"
		if reduce {
			name = "reduce motion"
		}
		t.Run(name, func(t *testing.T) {
			a := motionWindow()
			mountPlayer(a, nil)
			a.visible, a.level = false, 1
			view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
			if reduce {
				view.SetPreferences(ui.Preferences{ReduceMotion: true})
			}
			// The plain chevron bulge, settled.
			a.peeking = true
			a.invalidatePanelView()
			for range 40 {
				view.Frame()
				view.Advance(16 * time.Millisecond)
			}
			// A track arrives: the wings replace the chevron's bulge, a
			// much wider shape.
			mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{
				Title: "夜曲", Playing: true, Duration: 200, Received: time.Now(),
			}))
			a.invalidatePanelView()
			view.Frame() // the frame the state changes on
			w0, h0 := a.fx.peekW, a.fx.peekH
			view.Advance(16 * time.Millisecond)
			view.Frame()
			w1, h1 := a.fx.peekW, a.fx.peekH
			if reduce {
				if w1 != w0 || h1 != h0 {
					t.Fatalf("reduce motion moved the shape after its first frame: %.1f×%.1f -> %.1f×%.1f",
						w0, h0, w1, h1)
				}
				return
			}
			if w1 == w0 && h1 == h0 {
				t.Fatalf("the spring never moved the shape (%.1f×%.1f): the fixture does not exercise it", w0, h0)
			}
		})
	}
}

// TestReduceMotionJumpsTheShell: with Reduce Motion the shell takes its
// size at once (no spring, no overshoot) and only the content fades; the
// spring still animates when the preference is off.
func TestReduceMotionJumpsTheShell(t *testing.T) {
	a := motionWindow()
	a.level, a.visible, a.jumpLevel = 1, true, true
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.SetPreferences(ui.Preferences{ReduceMotion: true})
	for range 40 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.w != homeShellW || a.fx.h != homeShellH {
		t.Fatalf("reduced overview shell = %.1f×%.1f", a.fx.w, a.fx.h)
	}
	// Switching to a page: the first frame after the switch is already the
	// page's size, with no intermediate heights.
	a.setLevel(2)
	view.Frame()
	if a.fx.h != sheetH {
		t.Fatalf("reduced level change drew %.0f tall, want the page at once", a.fx.h)
	}
	view.Advance(16 * time.Millisecond)
	view.Frame()
	if a.fx.h != sheetH {
		t.Fatalf("reduced level change overshot to %.0f", a.fx.h)
	}
}
