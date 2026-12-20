//go:build darwin

package shell

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"

	appnote "rakko/internal/app/note"
	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
	"rakko/internal/platform"
)

func seg2WarpCursor(x, y float64) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		return
	}
	var warp func(p platform.CGPoint) int32
	purego.RegisterLibFunc(&warp, lib, "CGWarpMouseCursorPosition")
	warp(platform.CGPoint{X: x, Y: y})
}

func seg2ShotPath(name string) string {
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return ""
	}
	return filepath.Join(root, "seg2", name)
}

func seg2CaptureRegion(t *testing.T, r mygo.Rectangle, name string) {
	t.Helper()
	outPath := seg2ShotPath(name)
	if outPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("screencapture", "-x", "-R", fmt.Sprintf("%d,%d,%d,%d", r.X, r.Y, r.Width, r.Height), outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("screencapture %s failed: %v (%s)", name, err, out)
	}
	t.Logf("saved %s", outPath)
}

func seg2CaptureWindow(t *testing.T, win *mygo.Window, name string) {
	t.Helper()
	if win == nil {
		t.Fatalf("%s: nil window", name)
	}
	var num int
	onMain(func() { num = platform.WindowNumber(win.NativeHandle()) })
	if num == 0 {
		t.Fatalf("%s: zero CGWindowID", name)
	}
	outPath := seg2ShotPath(name)
	if outPath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("screencapture -l %s failed: %v (%s)", name, err, out)
	}
	t.Logf("saved %s", outPath)
}

func TestWindowButtonsSmokeShotPathUsesEnv(t *testing.T) {
	t.Setenv("RAKKO_SHOTS", "")
	if got := seg2ShotPath("shot.png"); got != "" {
		t.Fatalf("seg2ShotPath without RAKKO_SHOTS = %q, want empty", got)
	}
	t.Setenv("RAKKO_SHOTS", "/tmp/custom-shots")
	want := filepath.Join("/tmp/custom-shots", "seg2", "shot.png")
	if got := seg2ShotPath("shot.png"); got != want {
		t.Fatalf("seg2ShotPath with RAKKO_SHOTS = %q, want %q", got, want)
	}
}

func TestWindowButtonsMacSmokeAndScreenshots(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run native window button smoke tests")
	}
	origCursor := mygo.Screen.CursorScreenPoint()
	t.Cleanup(func() {
		seg2WarpCursor(float64(origCursor.X), float64(origCursor.Y))
	})

	a := resetShellFixture(t)
	work := mygo.Screen.DisplayNearestPoint(origCursor).WorkArea

	// 1. Sticky note: traffic lights, green button hover menu (Move & Resize / Fill & Arrange), red close saves draft.
	var noteBounds mygo.Rectangle
	onMainCheck(t, func() string {
		a.note = nil
		n := a.noteSession()
		if n == nil {
			return "no note session"
		}
		n.SeedText("# 便利贴系统按钮验收\n第一行内容\n")
		n.SetFrame(mygo.Rectangle{X: work.X + 160, Y: work.Y + 120, Width: appnote.Width, Height: appnote.Height})
		if !n.Open() {
			return "note open failed"
		}
		noteBounds = n.Window().Bounds()
		return ""
	})
	t.Cleanup(func() {
		onMain(func() {
			if a.note != nil {
				if a.note.Window() != nil {
					a.note.Close()
				}
				a.note.Shutdown()
				a.note = nil
			}
		})
	})
	time.Sleep(500 * time.Millisecond)
	onMain(func() { noteBounds = a.note.Window().Bounds() })
	seg2CaptureWindow(t, a.note.Window(), "mac-note-traffic-lights.png")

	// Hover green button (X=12, Y=8 -> close ~19, min ~39, green ~59, y ~15).
	ngx := float64(noteBounds.X) + 59
	ngy := float64(noteBounds.Y) + 15
	postMouse(t, ngx-20, ngy+40, 5)
	time.Sleep(150 * time.Millisecond)
	postMouse(t, ngx, ngy, 5)
	time.Sleep(1600 * time.Millisecond)
	seg2CaptureRegion(t, mygo.Rectangle{
		X: max(0, noteBounds.X-40), Y: max(0, noteBounds.Y-30),
		Width: noteBounds.Width + 240, Height: noteBounds.Height + 180,
	}, "mac-note-green-hover.png")

	// Move off green button (click bottom-right of note body, well clear of the popover), edit draft, click red close button.
	postMouse(t, float64(noteBounds.X+noteBounds.Width-24), float64(noteBounds.Y+noteBounds.Height-24), 5, 1, 2)
	time.Sleep(200 * time.Millisecond)
	wantNote := "# 便利贴系统按钮验收\n红色按钮关窗保存的内容\n"
	onMain(func() {
		a.note.SetDraft(wantNote)
	})
	nrx := float64(noteBounds.X) + 19
	nry := float64(noteBounds.Y) + 15
	postMouse(t, nrx, nry, 5, 1, 2)
	time.Sleep(400 * time.Millisecond)
	onMainCheck(t, func() string {
		if a.note.Window() != nil {
			return "note window stayed open after clicking red close button"
		}
		raw, err := os.ReadFile(a.note.Path())
		if err != nil {
			return err.Error()
		}
		if got := string(raw); got != wantNote {
			return fmt.Sprintf("note disk = %q, want %q", got, wantNote)
		}
		return ""
	})

	// 2. Whiteboard: traffic lights, green button hover menu (with Full Screen), fullscreen layout, half-screen tiled layout, red close saves.
	var boardBounds mygo.Rectangle
	onMainCheck(t, func() string {
		a.board = nil
		b := a.boardSession()
		if b == nil {
			return "no board session"
		}
		b.Editor().SetGeoTool("rectangle")
		b.Editor().PointerDown(160, 140, 0, 1, editor.Mods{}, 0.1)
		b.Editor().PointerMove(360, 260, editor.Mods{}, 0.2)
		b.Editor().PointerUp(360, 260, editor.Mods{}, 0.3)
		b.Editor().SetTool(editor.ToolSelect)
		b.Editor().SelectNone()
		b.SetFrame(mygo.Rectangle{X: work.X + 100, Y: work.Y + 80, Width: 960, Height: 620})
		if !b.Open() {
			return "board open failed"
		}
		boardBounds = b.Window().Bounds()
		return ""
	})
	t.Cleanup(func() {
		onMain(func() {
			if a.board != nil && a.board.Window() != nil {
				if a.board.Window().IsFullScreen() {
					a.board.Window().SetFullScreen(false)
				}
				a.board.Close()
			}
			a.board = nil
		})
	})
	time.Sleep(600 * time.Millisecond)
	onMain(func() { boardBounds = a.board.Window().Bounds() })
	seg2CaptureWindow(t, a.board.Window(), "mac-board-traffic-lights.png")

	// Hover green button on whiteboard.
	bgx := float64(boardBounds.X) + 59
	bgy := float64(boardBounds.Y) + 15
	postMouse(t, bgx-20, bgy+40, 5)
	time.Sleep(150 * time.Millisecond)
	postMouse(t, bgx, bgy, 5)
	time.Sleep(1600 * time.Millisecond)
	seg2CaptureRegion(t, mygo.Rectangle{
		X: max(0, boardBounds.X-40), Y: max(0, boardBounds.Y-30),
		Width: 420, Height: 420,
	}, "mac-board-green-hover.png")

	// Enter macOS full screen, verify IsFullScreen + stage adapts, capture full display, exit full screen.
	postMouse(t, float64(boardBounds.X+boardBounds.Width-40), float64(boardBounds.Y+boardBounds.Height-40), 5, 1, 2)
	time.Sleep(200 * time.Millisecond)
	onMain(func() {
		a.board.Window().SetFullScreen(true)
	})
	for i := 0; i < 30; i++ {
		var fs bool
		onMain(func() { fs = a.board.Window() != nil && a.board.Window().IsFullScreen() })
		if fs {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(800 * time.Millisecond)
	var fsVW, fsVH float64
	onMain(func() {
		fsVW, fsVH = a.board.Editor().VW, a.board.Editor().VH
		t.Logf("board fullscreen VW=%.0f VH=%.0f", fsVW, fsVH)
	})
	if fsVW <= float64(boardBounds.Width) {
		t.Errorf("board fullscreen viewport did not expand: VW=%.0f <= prev=%d", fsVW, boardBounds.Width)
	}
	seg2CaptureWindow(t, a.board.Window(), "mac-board-fullscreen.png")

	onMain(func() {
		a.board.Window().SetFullScreen(false)
	})
	for i := 0; i < 30; i++ {
		var fs bool
		onMain(func() { fs = a.board.Window() != nil && a.board.Window().IsFullScreen() })
		if !fs {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(800 * time.Millisecond)

	// Tile to half-screen width and capture layout.
	halfRect := mygo.Rectangle{X: work.X, Y: work.Y, Width: work.Width / 2, Height: work.Height}
	onMain(func() {
		a.board.Window().SetBounds(halfRect)
	})
	time.Sleep(500 * time.Millisecond)
	onMain(func() {
		boardBounds = a.board.Window().Bounds()
		t.Logf("board half-tiled bounds=%+v VW=%.0f VH=%.0f", boardBounds, a.board.Editor().VW, a.board.Editor().VH)
	})
	seg2CaptureWindow(t, a.board.Window(), "mac-board-half-tiled.png")

	// Add an inline text shape, click red close button, verify disk save.
	var textID string
	onMain(func() {
		textID = string(a.board.Editor().CreateText(geo.V(240, 220), "红按钮关窗保存"))
	})
	brx := float64(boardBounds.X) + 19
	bry := float64(boardBounds.Y) + 15
	postMouse(t, brx, bry, 5, 1, 2)
	time.Sleep(500 * time.Millisecond)
	onMainCheck(t, func() string {
		if a.board.Window() != nil {
			return "board window stayed open after clicking red close button"
		}
		d, err := a.board.Store().Read()
		if err != nil {
			return err.Error()
		}
		if d.Shapes[doc.ID(textID)] == nil {
			return "new shape missing on disk after red close"
		}
		return ""
	})
}
