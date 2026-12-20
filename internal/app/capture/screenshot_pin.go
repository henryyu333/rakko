package capture

// A pinned screenshot: the annotated crop in a small borderless window on
// the desktop. It lives only for this launch (nothing is written to
// layout.json), drags with the pointer, zooms with the scroll wheel, and
// closes on a double click, Esc or its context menu. The window takes the
// keyboard when the user clicks it — unlike a tool-card pin, Esc must reach
// it — but opening it never steals focus from the app the user returns to.

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/theme"
)

// pinWindow is the window a pin owns. Production uses *mygo.Window; tests
// substitute a fake to watch the destroy/repaint order.
type pinWindow interface {
	Invalidate()
	Destroy()
	NativeHandle() uintptr
}

// shotPin is one pinned screenshot window.
type shotPin struct {
	f      *Feature
	win    pinWindow
	png    []byte
	bitmap *ui.Bitmap
	pixW   int
	pixH   int
	scale  float64
	frame  mygo.Rectangle
	zoom   float64

	pressed bool
	grab    mygo.Point
	from    mygo.Rectangle
}

// openShotPin shows png at frame. scale is the display's backing scale, so
// the pinned picture starts at the physical size the user selected.
func (f *Feature) openShotPin(png []byte, frame mygo.Rectangle, scale float64) {
	bm, err := ui.DecodeBitmap(png)
	if err != nil {
		f.host.Report(err)
		return
	}
	w, h := bm.Size()
	if scale <= 0 {
		scale = 1
	}
	baseW := float64(w) / scale
	zoom := 1.0
	if baseW > 0 && frame.Width > 0 {
		zoom = float64(frame.Width) / baseW
	}
	p := &shotPin{f: f, png: png, bitmap: bm, pixW: w, pixH: h, scale: scale, frame: frame, zoom: zoom}
	win := f.host.NewOverlayWindow(f.host.Loc().ShotPinTitle(), frame, 0, p.view)
	if win == nil {
		return
	}
	p.win = win
	hnd := win.NativeHandle()
	// The overlay policy gives a key-capable nonactivating panel; the
	// floating level keeps it over ordinary windows, under the menu bar.
	platform.ConfigureOverlayWindow(hnd)
	platform.DisableWindowAnimation(hnd)
	platform.SetWindowLayer(hnd, platform.LayerFloating)
	platform.SetWindowFrame(hnd, frame.X, frame.Y, frame.Width, frame.Height)
	win.OnClose(func(*mygo.CloseEvent) {
		p.windowClosed()
	})
	win.ShowInactive()
	f.shotPins = append(f.shotPins, p)
	// The first frame can reach the screen before the picture's texture is
	// uploaded; one repaint a moment after showing keeps the pin from
	// opening as an empty frame.
	f.seams.After(30*time.Millisecond, func() {
		f.seams.Dispatch(p.repaintIfAlive)
	})
}

// removeShotPin drops p from the launch's list.
func (f *Feature) removeShotPin(p *shotPin) {
	for i, other := range f.shotPins {
		if other == p {
			f.shotPins = append(f.shotPins[:i], f.shotPins[i+1:]...)
			return
		}
	}
}

// windowClosed is the window's own close: the pin forgets it at once, so
// the delayed repaint cannot touch a window that is already going away.
func (p *shotPin) windowClosed() {
	p.win = nil
	p.f.removeShotPin(p)
}

// repaintIfAlive runs the delayed first repaint; a pin closed in the
// meantime has forgotten its window and is skipped.
func (p *shotPin) repaintIfAlive() {
	if p.win != nil {
		p.win.Invalidate()
	}
}

// close destroys the pin. Idempotent: the window is forgotten first, so a
// second close, or the 30ms repaint, never touches a destroyed window.
func (p *shotPin) close() {
	w := p.win
	p.win = nil
	if w != nil {
		w.Destroy()
	}
	p.f.removeShotPin(p)
}

// view draws the picture inside the pin's 0.5pt edge.
func (p *shotPin) view(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	// Esc reaches the window once it is key; a click that made it key is
	// also the click that starts a drag.
	c.OnShortcut(0, ui.KeyEscape, p.close)
	root := ui.Box(c.Key("shot-pin")).Fill().Radius(10).Clip().Focusable().
		HandleInput(p.input).Draw(func(painter *ui.Painter, r ui.Rect) {
		painter.ImageRegion(p.bitmap, ui.Rect{W: float32(p.pixW), H: float32(p.pixH)}, r, ui.ImageOptions{})
		painter.Stroke(r, theme.PinEdge, 10, 0.5)
	})
	root.ContextMenu(p.menu)
}

// input drags the window and closes it on a double click.
func (p *shotPin) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if ev.Clicks >= 2 {
			p.close()
			return true
		}
		p.pressed = true
		p.grab = mygo.Point{X: p.frame.X + int(ev.X+0.5), Y: p.frame.Y + int(ev.Y+0.5)}
		p.from = p.frame
		return true
	case ui.InputPointerMove:
		if !p.pressed {
			return false
		}
		gx := p.frame.X + int(ev.X+0.5)
		gy := p.frame.Y + int(ev.Y+0.5)
		p.frame.X = p.from.X + gx - p.grab.X
		p.frame.Y = p.from.Y + gy - p.grab.Y
		area := p.f.workAreaOf(p.f.displayNear(p.frame))
		if area.Width > 0 {
			p.frame = shotClampRect(p.frame, area)
		}
		platform.SetWindowFrame(p.win.NativeHandle(), p.frame.X, p.frame.Y, p.frame.Width, p.frame.Height)
		return true
	case ui.InputPointerUp:
		if !p.pressed {
			return false
		}
		p.pressed = false
		return true
	case ui.InputScroll:
		p.zoomBy(pinZoomFactor(ev))
		return true
	case ui.InputZoom:
		p.zoomBy(float64(ev.Scale))
		return true
	case ui.InputKeyDown:
		if ev.Key == ui.KeyEscape {
			p.close()
			return true
		}
	}
	return false
}

// pinZoomFactor turns a scroll event into the zoom multiplier. A discrete
// wheel — Windows sends DY=-99 for one notch, where the exponential was
// ×380 — steps like the whiteboard's 1.2; a precise trackpad delta stays
// proportional to the distance scrolled.
func pinZoomFactor(ev ui.InputEvent) float64 {
	if ev.Precise {
		return math.Exp(-float64(ev.DY) * 0.06)
	}
	switch {
	case ev.DY < 0:
		return 1.2
	case ev.DY > 0:
		return 1 / 1.2
	}
	return 1
}

// displayNear is the display whose work area holds r's centre.
func (f *Feature) displayNear(r mygo.Rectangle) int64 {
	cx, cy := r.X+r.Width/2, r.Y+r.Height/2
	for _, d := range f.seams.Displays() {
		a := d.Bounds
		if cx >= a.X && cx < a.X+a.Width && cy >= a.Y && cy < a.Y+a.Height {
			return d.ID
		}
	}
	return 0
}

// zoomBy scales the picture around its centre, keeping the window on its
// display. The base size is the crop's own point size.
func (p *shotPin) zoomBy(k float64) {
	if k <= 0 || k == 1 {
		return
	}
	zoom := min(max(p.zoom*k, 0.1), 5)
	if zoom == p.zoom {
		return
	}
	baseW := float64(p.pixW) / p.scale
	baseH := float64(p.pixH) / p.scale
	w := max(1, int(math.Round(baseW*zoom)))
	h := max(1, int(math.Round(baseH*zoom)))
	cx, cy := p.frame.X+p.frame.Width/2, p.frame.Y+p.frame.Height/2
	f := mygo.Rectangle{X: cx - w/2, Y: cy - h/2, Width: w, Height: h}
	if area := p.f.workAreaOf(p.f.displayNear(f)); area.Width > 0 {
		f = shotClampRect(f, area)
	}
	p.zoom, p.frame = zoom, f
	platform.SetWindowFrame(p.win.NativeHandle(), f.X, f.Y, f.Width, f.Height)
}

// menu is the pin's context menu: copy, save, close.
func (p *shotPin) menu(m *ui.Menu) {
	l := p.f.host.Loc()
	if m.Item(l.ShotCopyButton()).Chosen() {
		p.f.copyShotPNG(p.png)
	}
	if m.Item(l.ShotSaveButton()).Chosen() {
		if _, err := p.f.saveShotPNG(p.png); err != nil {
			p.f.host.Report(err)
		} else {
			p.f.host.ToastOK(l.ShotSaved(), p.f.seams.Clock().Add(3*time.Second))
		}
	}
	m.Separator()
	if m.Item(l.NoteClose()).Chosen() {
		p.close()
	}
}
