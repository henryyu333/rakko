//go:build darwin

package shell

// Evidence for the stage-review repairs that only a real window can show:
// a 1 × 1 music widget pinned to the desktop at the wide card size.
// Run with RAKKO_BASKET_SMOKE=1; everything lands in /tmp/rakko-stagef-A.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	apptools "rakko/internal/app/tools"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/layout"
	"rakko/internal/platform"
)

// TestSmokePinnedOneColumnMusic: a music widget shrunk to 1 × 1 pins as a
// 278pt desktop card (its player needs the width) while the grid keeps the
// 1 × 1 tile for 放回刘海.
func TestSmokePinnedOneColumnMusic(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to capture the pinned card")
	}
	withPinDisplays(t, pinTestDisplays)
	oldOpen, oldCursor := launchSeams.PinOpenWindow, launchSeams.CursorPoint
	t.Cleanup(func() { launchSeams.PinOpenWindow = oldOpen; launchSeams.CursorPoint = oldCursor })

	a := stageARakko(t)
	fillRakko(t, a)
	a.x, a.y = 400, 0
	a.mutateTools(func(l *layout.Layout) { l.SetCardSize("playing", 1, 1) })
	onMain(func() {
		a.frame = mygo.Rectangle{X: a.x, Y: a.y, Width: sheetW, Height: sheetH}
		a.openPage(pageTools)
		if p := a.toolsPage(); p != nil {
			p.EditingMode = true
		}
		a.win.Invalidate()
	})
	time.Sleep(300 * time.Millisecond)
	onMain(func() {
		p := a.toolsPage()
		p.DropAt(&apptools.Press{ID: "playing", Dragging: true, PX: 60, PY: 2000, GrabDX: 10, GrabDY: 10},
			mygo.Point{X: 60, Y: 2000}, time.Time{})
	})
	time.Sleep(400 * time.Millisecond)
	var num int
	var frame mygo.Rectangle
	if problem := onMainProblem(func() string {
		if len(a.pins) != 1 {
			return fmt.Sprintf("pins = %+v", a.pins)
		}
		frame = a.pins[0].frame
		num = platform.WindowNumber(a.pins[0].win.NativeHandle())
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}
	if frame.Width != pinCardW2 {
		t.Fatalf("the pinned 1 × 1 music card is %d wide, want %d", frame.Width, pinCardW2)
	}
	time.Sleep(300 * time.Millisecond)
	dir := stageADir(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "pin-music-1x1.png")
	shot := fmt.Sprintf("-l%d", num)
	if num == 0 {
		t.Fatal("the pin window has no number")
	}
	if b, err := exec.Command("screencapture", "-x", "-o", shot, out).CombinedOutput(); err != nil {
		t.Fatalf("screencapture: %v: %s", err, b)
	}
	t.Logf("pinned card -> %s", out)
	onMain(func() {
		for _, it := range a.pins {
			if it.win != nil {
				it.win.Destroy()
			}
		}
	})
}
