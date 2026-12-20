package capture

// How the screenshot overlay paints itself: the frozen picture, the veil,
// the selection, the marks, the toolbar and the magnifier. Everything is
// drawn in the display's local points; the session's geometry stays global.

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/theme"
)

// draw paints one display: the frozen picture, the veil, the selection,
// the marks, the toolbar and the magnifier.
func (s *shotSession) draw(p *ui.Painter, r ui.Rect, di int) {
	d := s.displays[di]
	p.ImageRegion(d.bitmap, ui.Rect{W: float32(d.pixW), H: float32(d.pixH)}, r, ui.ImageOptions{})
	if s.hasSel {
		if di != s.owner {
			p.Fill(r, shotDim, 0)
		} else {
			s.drawVeil(p, d)
			// Marks stay inside the selection; the border and handles
			// paint over them so a mark at the edge cannot break it.
			s.drawAnnotations(p, d)
			s.drawSelection(p, d)
			s.drawSizeBadge(p, d)
			s.drawTextFrame(p, d)
		}
	} else if s.hoverOK && di == s.cursorDpy && shotRectsIntersect(s.hover, d.Bounds) {
		s.drawWindowHint(p, d)
	}
	if di == s.cursorDpy && s.magnifierVisible() {
		s.drawMagnifier(p, d)
	}
}

// magnifierVisible reports whether the pixel magnifier belongs on screen:
// only while choosing (no selection yet, dragging a new one, or dragging a
// handle). Once the selection is settled, while it is moved whole, and
// while an annotation is being drawn it would cover the very pixels the
// user is working on.
func (s *shotSession) magnifierVisible() bool {
	switch s.mode {
	case shotModeSelect, shotModeResize:
		return true
	case shotModeMove, shotModeDraw:
		return false
	}
	return !s.hasSel
}

// drawVeil darkens everything outside the selection on its display.
func (s *shotSession) drawVeil(p *ui.Painter, d *shotDisplay) {
	local := shotLocalRect(s.sel, d.shotTarget)
	if local.X > 0 {
		p.Fill(ui.Rect{Y: 0, W: float32(local.X), H: float32(d.Bounds.Height)}, shotDim, 0)
	}
	if x := local.X + local.Width; x < d.Bounds.Width {
		p.Fill(ui.Rect{X: float32(x), Y: 0, W: float32(d.Bounds.Width - x), H: float32(d.Bounds.Height)}, shotDim, 0)
	}
	if local.Y > 0 {
		p.Fill(ui.Rect{X: float32(local.X), Y: 0, W: float32(local.Width), H: float32(local.Y)}, shotDim, 0)
	}
	if y := local.Y + local.Height; y < d.Bounds.Height {
		p.Fill(ui.Rect{X: float32(local.X), Y: float32(y), W: float32(local.Width), H: float32(d.Bounds.Height - y)}, shotDim, 0)
	}
}

// drawSelection draws the accent edge and the eight round handles, each
// with the faint drop shadow the design gives controls that float on the
// picture.
func (s *shotSession) drawSelection(p *ui.Painter, d *shotDisplay) {
	local := shotLocalRect(s.sel, d.shotTarget)
	r := ui.Rect{X: float32(local.X), Y: float32(local.Y), W: float32(local.Width), H: float32(local.Height)}
	p.Border(r, theme.Accent, 1.5, 0)
	const hs = 4.5
	for _, c := range [][2]float32{
		{r.X, r.Y}, {r.X + r.W/2, r.Y}, {r.X + r.W, r.Y},
		{r.X, r.Y + r.H/2}, {r.X + r.W, r.Y + r.H/2},
		{r.X, r.Y + r.H}, {r.X + r.W/2, r.Y + r.H}, {r.X + r.W, r.Y + r.H},
	} {
		box := ui.Rect{X: c[0] - hs, Y: c[1] - hs, W: 2 * hs, H: 2 * hs}
		p.Shadow(box, hs, 0, 1, 4, 0, style.RGBA(0, 0, 0, 0.45))
		p.Fill(box, style.Hex("#FFFFFF"), hs)
		p.Border(box, theme.Accent, 1.5, hs)
	}
}

// drawSizeBadge prints the selection's real output pixels as a W × H pill
// above its top-left, inside the picture when the display's edge is near.
func (s *shotSession) drawSizeBadge(p *ui.Painter, d *shotDisplay) {
	local := shotLocalRect(s.sel, d.shotTarget)
	scale := d.Scale
	if scale <= 0 {
		scale = 1
	}
	wpx := int(math.Round(float64(local.Width) * scale))
	hpx := int(math.Round(float64(local.Height) * scale))
	label := fmt.Sprintf("%d × %d", wpx, hpx)
	layout := ui.ShapeText(label, style.FontSize(11), 0)
	tw, th := layout.Width, layout.Height
	bw := int(math.Ceil(float64(tw))) + 16
	bh := 22
	bars := []mygo.Rectangle{s.bar.rect}
	if s.bar.hasProps {
		bars = append(bars, s.bar.props.rect)
	}
	// The placement works in global points, like s.sel and the toolbar; the
	// result is converted back to this display's local points for painting.
	// Mixing local sel with global d.Bounds would clamp the pill against the
	// secondary display's origin and paint it off its window.
	r := shotSizeBadgeRect(s.sel, d.Bounds, bars, bw, bh)
	localPill := shotLocalRect(r, d.shotTarget)
	box := ui.Rect{X: float32(localPill.X), Y: float32(localPill.Y),
		W: float32(localPill.Width), H: float32(localPill.Height)}
	p.Shadow(box, 6, 0, 4, 12, 0, style.RGBA(0, 0, 0, 0.35))
	p.Fill(box, style.RGBA(18, 18, 20, 0.86), 6)
	p.Border(box, style.RGBA(255, 255, 255, 0.16), 0.5, 6)
	p.Text(layout, box.X+(box.W-tw)/2, box.Y+(box.H-th)/2, style.RGBA(255, 255, 255, 0.88))
}

// drawWindowHint outlines the window under the pointer.
func (s *shotSession) drawWindowHint(p *ui.Painter, d *shotDisplay) {
	local := shotLocalRect(s.hover, d.shotTarget)
	r := ui.Rect{X: float32(local.X), Y: float32(local.Y), W: float32(local.Width), H: float32(local.Height)}
	p.Fill(r, theme.Accent.Alpha(0.06), 6)
	p.Border(r, theme.Accent, 2, 6)
}

// drawAnnotations paints every committed mark, the live one and the text
// line being typed.
func (s *shotSession) drawAnnotations(p *ui.Painter, d *shotDisplay) {
	origin := mygo.Point{X: d.Bounds.X, Y: d.Bounds.Y}
	sel := shotLocalRect(s.sel, d.shotTarget)
	clip := ui.Rect{X: float32(sel.X), Y: float32(sel.Y), W: float32(sel.Width), H: float32(sel.Height)}
	p.Clip(clip, 0, func() {
		for i, an := range s.hist.annots {
			if s.text != nil && s.text.index == i+1 {
				continue // the live control draws it
			}
			shotDrawAnnotation(p, an, origin, 1)
		}
		if s.pre.on {
			shotDrawAnnotation(p, s.pre.ann, origin, 1)
		}
	})
}

// buildBar builds the selection's toolbar as real elements over the frozen
// canvas, so hover fills, tooltips and clicks are the app's own controls.
func (s *shotSession) buildBar(d *shotDisplay) {
	tb := s.bar
	if tb.rect.Width == 0 {
		return
	}
	s.buildBarStrip("main", tb.shotBarStrip, d)
	if tb.hasProps {
		s.buildBarStrip("props", tb.props, d)
	}
}

// buildBarStrip builds one row's frame, its group dividers and its buttons.
func (s *shotSession) buildBarStrip(group string, strip shotBarStrip, d *shotDisplay) {
	ox, oy := d.Bounds.X, d.Bounds.Y
	bg := ui.Box().Key("shotbar-"+group).Style(
		style.Position(style.Absolute),
		style.Left(float32(strip.rect.X-ox)), style.Top(float32(strip.rect.Y-oy)),
		style.Width(float32(strip.rect.Width)), style.Height(float32(strip.rect.Height)),
		style.Radius(11), style.Background(shotBarFill),
		style.BorderWidth(0.5), style.BorderColor(shotBarEdge),
		style.Shadow(
			style.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: 0, Color: style.RGBA(0, 0, 0, 0.52)},
			style.BoxShadow{X: 0, Y: 0.5, Blur: 0, Spread: 0, Color: style.RGBA(255, 255, 255, 0.14), Inset: true},
		),
	).KeepFocus()

	// A Draw callback paints in window coordinates: r is where the bar is.
	bg.Draw(func(p *ui.Painter, r ui.Rect) {
		for _, gx := range strip.seps {
			p.Fill(ui.Rect{X: r.X + float32(gx-strip.rect.X), Y: r.Y + 10, W: 1, H: r.H - 20}, shotBarEdge, 0)
		}
	})
	for _, it := range strip.items {
		s.buildBarButton(group, it, d)
	}
}

// buildBarButton builds one toolbar control with its state: the selected
// tool's accent, hover's fill, a disabled action's dimmed glyph, and the
// tooltip with the control's name and shortcut.
func (s *shotSession) buildBarButton(group string, it shotBarItem, d *shotDisplay) {
	key := fmt.Sprintf("shotbar-%s-%d-%d-%d", group, it.kind, it.tool, it.index)
	attrs := []style.Attr{
		style.Position(style.Absolute),
		style.Left(float32(it.rect.X - d.Bounds.X)),
		style.Top(float32(it.rect.Y - d.Bounds.Y)),
		style.Width(float32(it.rect.Width)), style.Height(float32(it.rect.Height)),
		style.Radius(7), style.Align(style.Center), style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
	}
	disabled := false
	switch it.kind {
	case shotBarTool:
		active := s.tool == it.tool
		if active {
			attrs = append(attrs, style.Background(theme.Accent.Alpha(0.22)), style.Hover(style.Background(theme.Accent.Alpha(0.22))))
		} else {
			attrs = append(attrs, style.Hover(style.Background(shotBarHot)))
		}
	case shotBarColor:
		attrs = append(attrs, style.Radius(shotButtonSize/2), style.Hover(style.Background(shotBarHot)))
	case shotBarWidth:
		w := shotAnnotationWidths[it.index]
		if s.width == w {
			attrs = append(attrs, style.Background(theme.Accent.Alpha(0.22)), style.Hover(style.Background(theme.Accent.Alpha(0.22))))
		} else {
			attrs = append(attrs, style.Hover(style.Background(shotBarHot)))
		}
	case shotBarUndo, shotBarRedo:
		can := s.hist.canUndo()
		if it.kind == shotBarRedo {
			can = s.hist.canRedo()
		}
		disabled = !can
		if can {
			attrs = append(attrs, style.Hover(style.Background(shotBarHot)))
		}
	case shotBarOCR, shotBarPin, shotBarSave, shotBarCancel:
		attrs = append(attrs, style.Hover(style.Background(shotBarHot)))
	case shotBarCopy:
		attrs = append(attrs, style.Background(theme.Accent))
	}
	b := ui.Box().Key(key).Style(attrs...).KeepFocus().Role(ui.RoleButton)
	if name, keys := shotBarTip(it); name != "" {
		tip := name
		if keys != "" {
			tip += " · " + keys
		}
		b.Tooltip(tip).Label(name)
	}
	if disabled {
		b.Disabled(true)
	}
	switch it.kind {
	case shotBarTool:
		col := theme.Ink
		if s.tool == it.tool {
			col = theme.Accent
		}
		b.Children(func() { ui.Icon(shotToolIcon(it.tool)).Style(style.Width(17), style.Height(17), style.TextColor(col)) })
	case shotBarColor:
		col := shotAnnotationColors[it.index]
		b.Children(func() {
			if s.color == col {
				// A 20pt inner ring hugs the 12pt dot; the ring belongs to
				// the dot, not the 28pt hit area, so the selected swatch
				// stays the same visual weight as its neighbours.
				ring := ui.Box().Key(key+"-ring").Style(style.Width(20), style.Height(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.BorderWidth(1.5), style.BorderColor(style.RGBA(255, 255, 255, 0.92)))
				ring.Children(func() {
					ui.Box().Key(key+"-swatch").Style(style.Width(12), style.Height(12), style.Radius(6), style.Background(col))
				})
				return
			}
			ui.Box().Key(key+"-swatch").Style(style.Width(14), style.Height(14), style.Radius(7), style.Background(col))
		})
	case shotBarWidth:
		w := float32(shotAnnotationWidths[it.index])
		b.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-w)/2, W: w, H: w}, theme.Ink, w/2)
		})
	case shotBarUndo, shotBarRedo:
		col := theme.Ink
		if disabled {
			col = theme.Ink3
		}
		icon := shotUndoSymbol
		if it.kind == shotBarRedo {
			icon = shotRedoSymbol
		}
		b.Children(func() { ui.Icon(icon).Style(style.Width(17), style.Height(17), style.TextColor(col)) })
	case shotBarOCR, shotBarPin, shotBarSave, shotBarCancel:
		icon := map[shotBarKind]*ui.SVG{
			shotBarOCR: icons.OCR, shotBarPin: shotPinSymbol,
			shotBarSave: shotSaveSymbol, shotBarCancel: shotCloseSymbol,
		}[it.kind]
		b.Children(func() { ui.Icon(icon).Style(style.Width(17), style.Height(17), style.TextColor(theme.Ink)) })
	case shotBarCopy:
		label := l10n.Loc().ShotCopyButton()
		b.Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Hex("#FFFFFF")), style.SingleLine(true))
		})
	}
	if !disabled {
		b.OnClick(func() { s.actBar(it) })
	}
}

// shotBarTip is a control's name and its shortcut, for the tooltip.
func shotBarTip(it shotBarItem) (name, keys string) {
	l := l10n.Loc()
	switch it.kind {
	case shotBarTool:
		switch it.tool {
		case shotToolRect:
			return l.ShotToolRect(), ""
		case shotToolArrow:
			return l.ShotToolArrow(), ""
		case shotToolPen:
			return l.ShotToolPen(), ""
		case shotToolMosaic:
			return l.ShotToolMosaic(), ""
		case shotToolText:
			return l.ShotToolText(), ""
		case shotToolNumber:
			return l.ShotToolNumber(), ""
		}
	case shotBarUndo:
		return l.ShotActionUndo(), l10n.OSText("⌘Z", l10n.ShortcutLabel("Cmd+Z"))
	case shotBarRedo:
		return l.ShotActionRedo(), l10n.OSText("⇧⌘Z", l10n.ShortcutLabel("Cmd+Shift+Z"))
	case shotBarOCR:
		return l.ShotActionOCR(), ""
	case shotBarPin:
		return l.ShotActionPin(), ""
	case shotBarSave:
		return l.ShotActionSave(), l10n.OSText("⌘S", l10n.ShortcutLabel("Cmd+S"))
	case shotBarCancel:
		return l.ShotActionCancel(), ""
	case shotBarCopy:
		return l.ShotCopyButton(), l10n.OSText("⌘C", l10n.ShortcutLabel("Cmd+C"))
	case shotBarColor:
		names := []string{l.ShotColorRed(), l.ShotColorYellow(), l.ShotColorGreen(), l.ShotColorBlue(), l.ShotColorWhite()}
		if it.index >= 0 && it.index < len(names) {
			return names[it.index], ""
		}
	case shotBarWidth:
		names := []string{l.ShotWidthThin(), l.ShotWidthMedium(), l.ShotWidthThick()}
		if it.index >= 0 && it.index < len(names) {
			return names[it.index], ""
		}
	}
	return "", ""
}

// shotMagnifierAt places the magnifier beside the cursor and keeps it off
// the toolbar: below-right, then above, then left, then right, always
// clamped onto the display.
func shotMagnifierAt(cx, cy, dw, dh, bw, bh int, avoid mygo.Rectangle) (int, int) {
	const gap = 18
	try := func(x, y int) (int, int, bool) {
		x = clampInt(x, 6, max(6, dw-bw-6))
		y = clampInt(y, 6, max(6, dh-bh-6))
		r := mygo.Rectangle{X: x, Y: y, Width: bw, Height: bh}
		return x, y, !shotRectsIntersect(r, avoid)
	}
	for _, p := range [][2]int{
		{cx + gap, cy + gap},
		{cx + gap, cy - gap - bh},
		{cx - gap - bw, cy + gap},
		{cx - gap - bw, cy - gap - bh},
	} {
		if x, y, ok := try(p[0], p[1]); ok {
			return x, y
		}
	}
	x, y, _ := try(cx+gap, cy+gap)
	return x, y
}

// drawMagnifier paints the pixel magnifier and the coordinates under the
// pointer. The zoomed part is the frozen image itself, so it shows exactly
// what the crop will contain.
func (s *shotSession) drawMagnifier(p *ui.Painter, d *shotDisplay) {
	c := s.cursor
	if !geometry.Contains(c, d.Bounds) {
		return
	}
	const (
		boxW, boxH = 156, 108
		imgH       = 72
		pad        = 8
		zoom       = 8
	)
	cx0, cy0 := c.X-d.Bounds.X, c.Y-d.Bounds.Y
	avoid := mygo.Rectangle{}
	if s.bar.rect.Width > 0 {
		avoid = shotLocalRect(s.bar.rect, d.shotTarget)
	}
	x, y := shotMagnifierAt(cx0, cy0, d.Bounds.Width, d.Bounds.Height, boxW, boxH, avoid)
	r := ui.Rect{X: float32(x), Y: float32(y), W: boxW, H: boxH}
	p.Shadow(r, 10, 0, 4, 16, 0, style.RGBA(0, 0, 0, 0.45))
	p.Fill(r, style.RGBA(16, 16, 18, 0.96), 10)
	p.Border(r, shotBarEdge, 0.5, 10)

	// The part of the frozen picture around the pointer, scaled up.
	cx, cy := c.X-d.Bounds.X, c.Y-d.Bounds.Y
	srcW, srcH := float32(boxW-2*pad)/zoom, float32(imgH-2*pad)/zoom
	src := ui.Rect{X: float32(cx) - srcW/2, Y: float32(cy) - srcH/2, W: srcW, H: srcH}
	dst := ui.Rect{X: r.X + pad, Y: r.Y + pad, W: boxW - 2*pad, H: imgH - 2*pad}
	p.Clip(dst, 0, func() {
		p.ImageRegion(d.bitmap, src, dst, ui.ImageOptions{})
	})
	p.Border(dst, style.RGBA(255, 255, 255, 0.18), 0.5, 0)
	p.Line(dst.X+dst.W/2, dst.Y, dst.X+dst.W/2, dst.Y+dst.H, 1, theme.Accent)
	p.Line(dst.X, dst.Y+dst.H/2, dst.X+dst.W, dst.Y+dst.H/2, 1, theme.Accent)

	w, h := 0, 0
	if s.hasSel {
		if o := s.ownerDisplay(); o != nil {
			w, h = shotPixelSize(s.sel, o.shotTarget, o.pixW, o.pixH)
		}
	}
	label := fmt.Sprintf("%d, %d", c.X, c.Y)
	if s.hasSel {
		label = fmt.Sprintf("%d, %d · %d × %d", c.X, c.Y, w, h)
	}
	layout := p.ShapeText(label, style.FontSize(10.5), 0)
	p.Text(layout, r.X+pad, r.Y+imgH+4, theme.Ink2)
}

// shotToolIcon is the toolbar's glyph for a tool.
func shotToolIcon(t shotTool) *ui.SVG {
	switch t {
	case shotToolRect:
		return shotRectSymbol
	case shotToolArrow:
		return shotArrowSymbol
	case shotToolPen:
		return icons.Pencil
	case shotToolMosaic:
		return shotMosaicSymbol
	case shotToolText:
		return shotTextSymbol
	case shotToolNumber:
		return shotNumberSymbol
	}
	return shotRectSymbol
}

// Toolbar glyphs.
var (
	shotRectSymbol   = icons.ShotRect
	shotArrowSymbol  = icons.Symbol(`<path d="M5 19L19 5M19 5h-6M19 5v6"/>`)
	shotTextSymbol   = icons.Symbol(`<path d="M5 6h14M12 6v13M8 19h8"/>`)
	shotNumberSymbol = icons.Symbol(`<circle cx="12" cy="12" r="8"/><path d="M10 10l2-1v7"/>`)
	shotUndoSymbol   = icons.ShotUndo
	shotRedoSymbol   = icons.ShotRedo
	shotPinSymbol    = icons.Symbol(`<path d="M9 3h6l-1 6 3 3v2H7v-2l3-3z"/><path d="M12 14v7"/>`)
	shotSaveSymbol   = icons.Symbol(`<path d="M5 4h11l3 3v13H5z"/><path d="M8 4v5h7V4M8 20v-6h8v6"/>`)
	shotCloseSymbol  = icons.Symbol(`<path d="M6 6l12 12M18 6L6 18"/>`)
)

// shotMosaicSymbol is a rounded frame holding a 2×2 checker, the same
// stroke weight as the other tools' glyphs.
var shotMosaicSymbol = icons.Symbol(`<rect x="4" y="4" width="16" height="16" rx="2.5"/><path d="M5 5h7v7H5zM12 12h7v7h-7z" fill="currentColor" stroke="none"/>`)
