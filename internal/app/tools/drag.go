package tools

// The tools page's drag-out gestures: the lifted card's visual, the
// transient preview window that takes over at the shell's edge, and the
// pin a release outside the panel commits. The window itself belongs to
// the shell; this file decides its pose and hands it the numbers.

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/layout"
)

const (
	// DurLift, DurSettle, DurLongPress and DurPinMorph are the page's
	// gesture timings; the shell's tests name them.
	DurLift      = 120 * time.Millisecond
	DurSettle    = 300 * time.Millisecond
	DurLongPress = 500 * time.Millisecond
	DurPinMorph  = 180 * time.Millisecond

	dragPreviewPadL = 32
	dragPreviewPadR = 32
	dragPreviewPadT = 20
	dragPreviewPadB = 48
)

// PinHeight is a desktop pin card's height.
const PinHeight = 84

var liftedCardFill = s.Hex("#3A3A3D")

// PinGrabOffset maps a grab offset inside a srcW × srcH grid card into the
// proportional point inside a cardW × PinHeight desktop pin. The shell's
// pin windows and the page's lifted card share the one formula.
func PinGrabOffset(grabDX, grabDY, srcW, srcH float32, cardW int) (gx, gy float32) {
	if srcW <= 0 {
		srcW = 1
	}
	if srcH <= 0 {
		srcH = 1
	}
	gx = float32(cardW) * min(max(grabDX, 0), srcW) / srcW
	gy = float32(PinHeight) * min(max(grabDY, 0), srcH) / srcH
	// A grab on the source's last point still lands on the card.
	gx = min(gx, float32(cardW)-1)
	gy = min(gy, float32(PinHeight)-1)
	return gx, gy
}

// PinFrameUnder puts a cardW × PinHeight pin card under the pointer,
// keeping the grab point the user took hold of.
func PinFrameUnder(cursor mygo.Point, grabDX, grabDY, srcW, srcH float32, cardW int) mygo.Rectangle {
	gx, gy := PinGrabOffset(grabDX, grabDY, srcW, srcH, cardW)
	return mygo.Rectangle{
		X: cursor.X - int(math.Round(float64(gx))), Y: cursor.Y - int(math.Round(float64(gy))),
		Width: cardW, Height: PinHeight,
	}
}

func (p *Page) dragSpec(id string) layout.Card {
	if p.Press != nil && p.Press.Fresh && p.Press.ID == id {
		return p.Press.Spec
	}
	for _, spec := range p.host.ToolsLayout().Cards {
		if spec.ID == id {
			return spec
		}
	}
	spec := layout.Card{ID: id, Span: 1}
	if def := p.card(id); def != nil {
		spec.Span = def.Span
	}
	return spec
}

// PreviewRef is one shell-owned preview window and the state the page put
// in it.
type PreviewRef struct {
	Item  PreviewItem
	State PreviewState
}

func (r *PreviewRef) morphVal(now time.Time) float32 {
	if r == nil || r.Item == nil {
		return 0
	}
	return r.Item.MorphAt(now)
}

// PreviewStack is the transient window a dragged card follows the pointer in
// once the pointer leaves the panel's drawn shape (with hysteresis). The
// preview is not a pin and never enters layout.json; a drop outside the
// panel hands its window to the committed pin instead of opening another.
//
// Armed is the same window at zero opacity while the pointer is still
// inside the shape. It follows the pointer invisibly, so crossing the edge
// only raises its opacity: creating and compositing a native window took
// macOS four frames, which left the card missing (a 67 ms hole at the
// handoff) before this. The panel still owns the visible card inside; the
// armed window is never hit-tested or counted as "the preview is up".
type PreviewStack struct {
	It    *PreviewRef
	Armed *PreviewRef
}

// window is the preview's item, nil while no preview is up.
func (p *PreviewStack) Window() *PreviewRef {
	if p == nil {
		return nil
	}
	return p.It
}

// promote turns the armed window into the visible preview.
func (p *PreviewStack) promote() {
	if p == nil || p.Armed == nil {
		return
	}
	p.It, p.Armed = p.Armed, nil
	p.It.Item.SetOpacity(1)
}

// demote hides an active preview again without destroying it: the window
// renders at zero opacity and is ready for the next crossing.
func (p *PreviewStack) demote() {
	if p == nil || p.It == nil {
		return
	}
	p.It, p.Armed = nil, p.It
	p.Armed.Item.SetOpacity(0)
}

// dropArmed destroys a prepared window that is no longer near the edge.
func (p *PreviewStack) dropArmed() {
	if p == nil || p.Armed == nil {
		return
	}
	p.Armed.Item.Close()
	p.Armed = nil
}

// close destroys the preview window now: a drag that returns to the page,
// or one that is cancelled, must not leave the copy on the desktop.
func (p *PreviewStack) close() {
	if p == nil || p.It == nil {
		return
	}
	p.It.Item.Close()
	p.It = nil
}

// closeAll ends a drag: the active preview and the armed window both go.
func (p *PreviewStack) closeAll() {
	p.close()
	p.dropArmed()
}

// Take hands the window over to a committed pin.
func (p *PreviewStack) Take() *PreviewRef {
	it := p.Window()
	p.It = nil
	if it != nil {
		it.Item.Take()
	}
	return it
}

func lerpF(a, b, t float32) float32 {
	return a + (b-a)*t
}

func lerpColor(a, b s.Color, t float32) s.Color {
	u := func(x, y uint8) uint8 {
		v := float32(x) + (float32(y)-float32(x))*t
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(math.Round(float64(v)))
	}
	return s.RGBA(u(a.R, b.R), u(a.G, b.G), u(a.B, b.B), lerpF(float32(a.A)/255, float32(b.A)/255, t))
}

// DragMorphValue is the morph value at now.
func DragMorphValue(from, to float32, at, now time.Time, reduce bool) float32 {
	if reduce || at.IsZero() || from == to {
		return to
	}
	p := float32(now.Sub(at)) / float32(DurPinMorph)
	if p <= 0 {
		return from
	}
	if p >= 1 {
		return to
	}
	// Smoothstep: the shape and colour leave the handoff pose with zero
	// velocity, so the first frame after the window switch does not grow the
	// card abruptly. (An ease-out grew a 100pt card 8.6pt in its first
	// frame, which read as a jump at the edge.)
	e := p * p * (3 - 2*p)
	return lerpF(from, to, e)
}

// DragMorphActive reports a morph still in flight at now.
func DragMorphActive(from, to float32, at, now time.Time, reduce bool) bool {
	if reduce || at.IsZero() || from == to {
		return false
	}
	return now.Sub(at) < DurPinMorph
}

// DragCardVisual is the lifted card's whole pose at one morph value.
type DragCardVisual struct {
	SrcW, SrcH float32
	W, H       float32
	Radius     float32
	Scale      float32
	CurGrabX   float32
	CurGrabY   float32
	ShadowA    float32
	BorderA    float32
	Bg         s.Color
}

// ComputeDragCardVisual is the pose shared by the panel's lifted card and
// the preview window, so the handoff frame matches exactly.
func ComputeDragCardVisual(spec layout.Card, cardW int, grabDX, grabDY, liftK, morph float32, reduceMotion bool) DragCardVisual {
	srcW, srcH := toolColW(spec.Cols()), toolRowH(spec.Height())
	gx, gy := PinGrabOffset(grabDX, grabDY, srcW, srcH, cardW)
	liftedScale := float32(1)
	if !reduceMotion {
		liftedScale = 1 + 0.04*liftK
	}
	return DragCardVisual{
		SrcW:     srcW,
		SrcH:     srcH,
		W:        lerpF(srcW, float32(cardW), morph),
		H:        lerpF(srcH, float32(PinHeight), morph),
		Radius:   lerpF(CardRadius, 18, morph),
		Scale:    lerpF(liftedScale, 1, morph),
		CurGrabX: lerpF(grabDX, gx, morph),
		CurGrabY: lerpF(grabDY, gy, morph),
		ShadowA:  0.42 * liftK * (1 - morph),
		BorderA:  0.14 * morph,
		Bg:       lerpColor(liftedCardFill, surface, morph),
	}
}

// DrawDragCard draws the lifted card at left/top with the pose v.
func (p *Page) DrawDragCard(spec layout.Card, key string, cardW int, left, top float32, v DragCardVisual, morph, tilt float32) ui.Element {
	attrs := []s.Attr{s.Position(s.Absolute), s.Left(left), s.Top(top), s.Width(v.W), s.Height(v.H), s.Radius(v.Radius), s.Background(v.Bg), s.Overflow(s.Clip)}
	if v.BorderA > 0.001 {
		attrs = append(attrs, s.BorderWidth(0.5), s.BorderColor(s.RGBA(255, 255, 255, v.BorderA)))
	}
	if v.ShadowA > 0.001 {
		attrs = append(attrs, s.Shadow(s.BoxShadow{X: 0, Y: 14 * (1 - morph), Blur: 28 * (1 - morph), Spread: 0, Color: s.RGBA(0, 0, 0, v.ShadowA)}))
	}
	if v.Scale != 1 || tilt != 0 {
		attrs = append(attrs, s.Scale(v.Scale), s.Rotate(tilt), s.Origin(0.5, 0.5))
	}
	card := ui.Column().Key(key).Style(attrs...).IgnoreInput(true)
	card.Children(func() {
		if morph < 0.999 {
			ex := (v.W - v.SrcW) / 2
			ey := (v.H - v.SrcH) / 2
			editWrap := ui.Column().Key("drag-edit").Style(s.Position(s.Absolute), s.Left(ex), s.Top(ey), s.Width(v.SrcW), s.Height(v.SrcH), s.Opacity(1-morph))
			p.CardDragBody(editWrap, spec, SurfaceEdit)
		}
		if morph > 0.001 {
			dx := (v.W - float32(cardW)) / 2
			dy := (v.H - float32(PinHeight)) / 2
			deskWrap := ui.Column().Key("drag-desk").Style(s.Position(s.Absolute), s.Left(dx), s.Top(dy), s.Width(float32(cardW)), s.Height(PinHeight), s.Background(fill1), s.Opacity(morph))
			p.CardDragBody(deskWrap, spec, SurfaceDesktop)
		}
	})
	return card
}

// PreviewFrameForVisual is the preview window's frame and the drawing
// padding inside it for a morphing card. The shell's preview view reads it
// on every frame it is visible.
func PreviewFrameForVisual(cursor mygo.Point, area mygo.Rectangle, v DragCardVisual, srcW, srcH float32, cardW int, morph, grabDX, grabDY float32) (frame mygo.Rectangle, padL, padT int, subX, subY float32) {
	if morph >= 0.999 {
		return geometry.Clamp(PinFrameUnder(cursor, grabDX, grabDY, srcW, srcH, cardW), area), 0, 0, 0, 0
	}
	cardLeft := float32(cursor.X) - v.CurGrabX
	cardTop := float32(cursor.Y) - v.CurGrabY
	clamped := geometry.Clamp(mygo.Rectangle{
		X:      int(math.Round(float64(cardLeft))),
		Y:      int(math.Round(float64(cardTop))),
		Width:  int(math.Ceil(float64(v.W))),
		Height: int(math.Ceil(float64(v.H))),
	}, area)
	subX = cardLeft - float32(int(math.Round(float64(cardLeft))))
	subY = cardTop - float32(int(math.Round(float64(cardTop))))
	if clamped.X != int(math.Round(float64(cardLeft))) {
		subX = 0
	}
	if clamped.Y != int(math.Round(float64(cardTop))) {
		subY = 0
	}
	padL, padT = dragPreviewPadL, dragPreviewPadT
	winW := int(math.Ceil(float64(max(srcW, float32(cardW))))) + dragPreviewPadL + dragPreviewPadR
	winH := int(math.Ceil(float64(max(srcH, float32(PinHeight))))) + dragPreviewPadT + dragPreviewPadB
	frame = mygo.Rectangle{
		X:      clamped.X - padL,
		Y:      clamped.Y - padT,
		Width:  winW,
		Height: winH,
	}
	return frame, padL, padT, subX, subY
}

// syncDragPreviewMorph places or closes the preview window at now: the
// morph phase is read on the caller's clock, so an event's own time decides
// the pose of the frame it produces instead of a second read of the wall
// clock (a test's clock stands still between Advances).
func (p *Page) syncDragPreviewMorph(pv *PreviewStack, spec layout.Card, cardW int, grabDX, grabDY, srcW, srcH float32, cursor mygo.Point, inside bool, tilt, morphFrom, morphTo float32, morphAt time.Time, liftK float32, reduceMotion bool, now time.Time) {
	pins := p.host.Pins()
	if inside || !p.host.HasNativeWindow() {
		pv.close()
		return
	}
	m := DragMorphValue(morphFrom, morphTo, morphAt, now, reduceMotion)
	v := ComputeDragCardVisual(spec, cardW, grabDX, grabDY, liftK, m, reduceMotion)
	display := pins.DisplayAt(cursor)
	area := pins.Area(display)
	frame, padL, padT, subX, subY := PreviewFrameForVisual(cursor, area, v, srcW, srcH, cardW, m, grabDX, grabDY)

	state := PreviewState{
		CardID: spec.ID, Span: spec.Cols(), Rows: spec.Height(), CardW: cardW,
		Display: display, Frame: frame,
		SrcW: srcW, SrcH: srcH, GrabDX: grabDX, GrabDY: grabDY,
		MorphFrom: morphFrom, MorphTo: morphTo, MorphAt: morphAt,
		LiftK: liftK, ReduceMotion: reduceMotion,
		PadL: padL, PadT: padT, SubX: subX, SubY: subY,
		Cursor: cursor, HasCursor: true, Tilt: tilt, Now: now,
	}
	if pv.It == nil {
		pv.It = &PreviewRef{Item: pins.NewPreview(state, true), State: state}
		return
	}
	pv.It.State = state
	pv.It.Item.Sync(state)
}

func (p *Page) closeDragPreview() { p.Preview.closeAll() }

// Events carry the pointer's actual location. A cursor poll can lag the
// event during fast direction changes, especially while a window is moving.
func (p *Page) toolPointer(ev ui.PointerEvent) mygo.Point {
	_ = ev
	d := p.Press
	if d == nil {
		return mygo.Point{}
	}
	x := p.Viewport.X + d.PX
	y := p.Viewport.Y + d.PY - p.Scroll.Y()
	frame := p.host.PanelFrame()
	return mygo.Point{
		X: frame.X + int(math.Round(float64(x))),
		Y: frame.Y + int(math.Round(float64(y))),
	}
}

// syncDragPreviewAt decides between the panel-drawn lifted card and the desktop
// preview window using the panel's drawn shell shape (with hysteresis on exit).
func (p *Page) syncDragPreviewAt(cursor mygo.Point, now time.Time) {
	pins := p.host.Pins()
	d := p.Press
	if d == nil || !d.Dragging || !p.host.HasNativeWindow() || (!p.host.HasWindow() && !p.headlessPreview) {
		p.Preview.closeAll()
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	if p.EditingMode && p.overLibrary() {
		if it := p.Preview.Window(); it != nil {
			d.setMorph(it.morphVal(now), 0, now)
			p.Preview.demote()
		} else if d.MorphTo != 0 {
			d.setMorph(d.DragMorphAt(now), 0, now)
		}
		if pins.NearShellEdge(cursor, pins.WarmDistance()) || !pins.PointerInPanel(cursor, 0) {
			p.armDragPreview(d, cursor, now)
		} else if p.Preview.Window() == nil {
			p.Preview.dropArmed()
		}
		return
	}
	wasOutside := p.Preview.Window() != nil
	pad := pins.Hysteresis()
	if wasOutside {
		pad = 0
	}
	inside := pins.PointerInPanel(cursor, pad)
	if inside {
		if wasOutside {
			d.setMorph(p.Preview.It.morphVal(now), 0, now)
			p.Preview.close()
		} else if d.MorphTo != 0 {
			d.setMorph(d.DragMorphAt(now), 0, now)
		}
		if pins.NearShellEdge(cursor, pins.WarmDistance()) || !pins.PointerInPanel(cursor, 0) {
			p.armDragPreview(d, cursor, now)
		} else if !wasOutside {
			p.Preview.dropArmed()
		}
		return
	}
	if !wasOutside {
		d.setMorph(d.DragMorphAt(now), 1, now)
		// Put the invisible window on this event's pointer before raising
		// its opacity, so the first composited frame is already here.
		p.armDragPreview(d, cursor, now)
		p.Preview.promote()
	}
	spec := p.dragSpec(d.ID)
	w, h := toolColW(spec.Cols()), toolRowH(spec.Height())
	cardW := pins.CardWidth(d.ID, spec.Cols())
	tilt := p.dragTilt(now)
	if p.ReduceMotion {
		tilt = 0
	}
	liftK := d.LiftProgress(now, p.ReduceMotion)
	p.syncDragPreviewMorph(&p.Preview, spec, cardW, d.GrabDX, d.GrabDY, w, h, cursor, false, tilt, d.MorphFrom, d.MorphTo, d.MorphAt, liftK, p.ReduceMotion, now)
	if pv := p.Preview.Window(); pv != nil {
		d.VisReady = true
		frame, padL, padT, subX, subY := pv.Item.Frame()
		panel := p.host.PanelFrame()
		d.VisWinX = float32(frame.X+padL-panel.X) + subX
		d.VisWinY = float32(frame.Y+padT-panel.Y) + subY
		v := ComputeDragCardVisual(spec, cardW, d.GrabDX, d.GrabDY, liftK, pv.morphVal(now), p.ReduceMotion)
		d.VisW, d.VisH, d.VisScale, d.VisRot = v.W, v.H, v.Scale, tilt
	}
}

// armDragPreview keeps the invisible preview window on the same card the
// panel is drawing, so crossing the edge only raises its opacity. The window
// renders at zero opacity throughout the panel phase and never takes input.
func (p *Page) armDragPreview(d *Press, cursor mygo.Point, now time.Time) {
	pins := p.host.Pins()
	if p.Preview.Armed == nil {
		it := pins.NewPreview(PreviewState{
			CardID: d.ID, CardW: pins.CardWidth(d.ID, 1), SrcW: 1, SrcH: 1,
			Frame: mygo.Rectangle{Width: pins.CardWidth(d.ID, 1), Height: pins.CardHeight()},
		}, false)
		p.Preview.Armed = &PreviewRef{Item: it}
	}
	spec := p.dragSpec(d.ID)
	w, h := toolColW(spec.Cols()), toolRowH(spec.Height())
	cardW := pins.CardWidth(d.ID, spec.Cols())
	tilt := p.dragTilt(now)
	if p.ReduceMotion {
		tilt = 0
	}
	liftK := d.LiftProgress(now, p.ReduceMotion)
	// syncDragPreviewMorph works on the active slot; lend it the armed item
	// and take it back afterwards.
	it := p.Preview.Armed
	p.Preview.It, p.Preview.Armed = it, nil
	p.syncDragPreviewMorph(&p.Preview, spec, cardW, d.GrabDX, d.GrabDY, w, h, cursor, false, tilt, d.MorphFrom, d.MorphTo, d.MorphAt, liftK, p.ReduceMotion, now)
	p.Preview.Armed, p.Preview.It = p.Preview.It, nil
	if p.Preview.Armed == nil {
		p.Preview.Armed = it
	}
	p.Preview.Armed.Item.SetOpacity(0)
}
