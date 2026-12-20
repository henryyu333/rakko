//go:build windows

package platform

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newPickerEventTest(t *testing.T) (*picker, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "region.png")
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	p := &picker{path: path, done: make(chan error, 1), owner: -1}
	p.displays = []*pickDisplay{{
		bounds: mygo.Rectangle{X: 0, Y: 0, Width: 100, Height: 100},
		img:    img,
		pixW:   100,
		pixH:   100,
	}}
	return p, path
}

func pickerPointerEvent(kind ui.PointerEventKind, x, y float32, button int) ui.PointerEvent {
	return ui.PointerEvent{
		Kind:   kind,
		X:      x,
		Y:      y,
		Window: ui.Point{X: x, Y: y},
		Button: button,
	}
}

func assertPickerNotCommitted(t *testing.T, p *picker, path string) {
	t.Helper()
	select {
	case err := <-p.done:
		t.Fatalf("picker committed unexpectedly: err=%v", err)
	default:
	}
	if p.finished {
		t.Fatal("picker finished without a new committed selection")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("picker wrote %s without a committed selection", path)
	}
}

func TestCapturePickerCancelReleasesOwner(t *testing.T) {
	p, path := newPickerEventTest(t)

	// A move with no active press is not a drag.
	p.pointer(pickerPointerEvent(ui.PointerMove, 0, 0, 0), 0)
	if p.owner != -1 || p.dragging || p.hasSel {
		t.Fatalf("unowned move started a drag: owner=%d dragging=%v hasSel=%v", p.owner, p.dragging, p.hasSel)
	}

	// Press at (0,0), drag to (20,20), then cancel.
	p.pointer(pickerPointerEvent(ui.PointerPress, 0, 0, 0), 0)
	if p.owner != 0 {
		t.Fatalf("press owner = %d, want 0", p.owner)
	}
	p.pointer(pickerPointerEvent(ui.PointerMove, 20, 20, 0), 0)
	if !p.dragging || !p.hasSel || p.sel != (mygo.Rectangle{X: 0, Y: 0, Width: 20, Height: 20}) {
		t.Fatalf("drag state = dragging=%v hasSel=%v sel=%+v", p.dragging, p.hasSel, p.sel)
	}
	p.pointer(pickerPointerEvent(ui.PointerCancel, 20, 20, 0), 0)
	if p.owner != -1 {
		t.Fatalf("cancel left owner = %d, want -1", p.owner)
	}
	if p.dragging || p.hasSel || p.sel != (mygo.Rectangle{}) {
		t.Fatalf("cancel left selection: dragging=%v hasSel=%v sel=%+v", p.dragging, p.hasSel, p.sel)
	}
	assertPickerNotCommitted(t, p, path)

	// Stale moves and releases after cancel must neither select nor commit.
	p.pointer(pickerPointerEvent(ui.PointerMove, 40, 40, 0), 0)
	p.pointer(pickerPointerEvent(ui.PointerRelease, 40, 40, 0), 0)
	if p.owner != -1 || p.dragging || p.hasSel || p.sel != (mygo.Rectangle{}) {
		t.Fatalf("post-cancel event changed selection: owner=%d dragging=%v hasSel=%v sel=%+v",
			p.owner, p.dragging, p.hasSel, p.sel)
	}
	assertPickerNotCommitted(t, p, path)

	// A fresh press can select and commit again.
	p.pointer(pickerPointerEvent(ui.PointerPress, 10, 10, 0), 0)
	if p.owner != 0 {
		t.Fatalf("new press owner = %d, want 0", p.owner)
	}
	p.pointer(pickerPointerEvent(ui.PointerMove, 30, 30, 0), 0)
	if !p.dragging || !p.hasSel || p.sel != (mygo.Rectangle{X: 10, Y: 10, Width: 20, Height: 20}) {
		t.Fatalf("new drag state = dragging=%v hasSel=%v sel=%+v", p.dragging, p.hasSel, p.sel)
	}
	p.pointer(pickerPointerEvent(ui.PointerRelease, 30, 30, 0), 0)
	select {
	case err := <-p.done:
		if err != nil {
			t.Fatalf("commit after new press: %v", err)
		}
	default:
		t.Fatal("release after a new press did not commit")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open committed selection: %v", err)
	}
	defer f.Close()
	got, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode committed selection: %v", err)
	}
	if got.Bounds().Dx() != 20 || got.Bounds().Dy() != 20 {
		t.Fatalf("committed selection size = %dx%d, want 20x20", got.Bounds().Dx(), got.Bounds().Dy())
	}
}
