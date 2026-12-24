package shell

// Drawing for the realtime activities: the charging wings (icon + words on
// the left, the 36×6 level bar and its number on the right, Droppy's
// shape), the download wings (ring + percent or megabytes), and the
// capsule under the notch for headphones and a finished download. Every
// line is laid out at the shell's final size and uncovered by the growing
// shell, exactly like the now-playing wings and the completion capsule.

import (
	"bytes"

	"image"
	"image/color"
	"image/png"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/platform"
)

// Activity glyphs, scaled from the design preview: the lightning bolt, the
// low-battery outline (drawn by hand so one cell can be red), earbuds, a
// pair of headphones, and a document.
var (
	liveBoltSym   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 11 14" xmlns="http://www.w3.org/2000/svg"><path d="M6.5 0 0 8h4.5L3.8 14 11 5.5H6.3z" fill="currentColor"/></svg>`))
	livePhonesSym = ui.MustParseSVG([]byte(`<svg viewBox="0 0 17 16" xmlns="http://www.w3.org/2000/svg"><path d="M2 10V8.5a6.5 6.5 0 0 1 13 0V10" stroke="currentColor" stroke-width="1.6" fill="none"/><rect x="1" y="9" width="4" height="6" rx="1.5" fill="currentColor"/><rect x="12" y="9" width="4" height="6" rx="1.5" fill="currentColor"/></svg>`))
	liveFileSym   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 13 16" xmlns="http://www.w3.org/2000/svg"><path d="M1.5 0h6.6L13 4.9v9.6A1.5 1.5 0 0 1 11.5 16h-10A1.5 1.5 0 0 1 0 14.5v-13A1.5 1.5 0 0 1 1.5 0z" fill="#D1D1D6"/><path d="M8 0v5h5" fill="#A1A1A6"/></svg>`))
	// livePodSym / livePodRightSym are one earbud each, the fallback inside a
	// battery ring when the system symbol is unavailable (headless
	// rendering, unusual model).
	livePodSym      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 10 16" xmlns="http://www.w3.org/2000/svg"><circle cx="4.2" cy="4.4" r="3.2" fill="currentColor"/><rect x="3" y="6.2" width="2.6" height="8.4" rx="1.3" fill="currentColor"/></svg>`))
	livePodRightSym = ui.MustParseSVG([]byte(`<svg viewBox="0 0 10 16" xmlns="http://www.w3.org/2000/svg"><circle cx="5.8" cy="4.4" r="3.2" fill="currentColor"/><rect x="4.4" y="6.2" width="2.6" height="8.4" rx="1.3" fill="currentColor"/></svg>`))
)

// liveView draws the event the queue is showing at the shell's final size.
func (a *rakko) liveView(shellW, shellH, peekK float32, ev liveEvent) {
	if ev.kind == liveAgentAsk && ev.card != nil {
		ev.card.Draw(shellW, shellH, peekK)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if ev.kind == liveAgentDone && ev.card != nil {
		// TODO(mygo 1.0): .Margin(float32(a.sheetTop())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		clip := ui.Column().Key("live-capsule").Style(style.Width(shellW), style.Height(shellH), style.Overflow(style.Clip), style.Align(style.Center), style.Margin(float32(a.sheetTop()), 0, 0, 0))
		clip.Children(func() {
			// The card has said what it came to say; a click folds it.
			ev.card.Draw(shellW, shellH, peekK).OnClick(func() {
				a.clearLive()
			})
		})
		return
	}
	if ev.kind.wings() {
		a.powerWings(shellW, shellH, peekK, ev)
		return
	}
	a.liveCapsule(shellW, shellH, peekK, ev)
}

// powerWings draws the charging wings: the icon and words on the left, the
// level bar and its number on the right, both in the notch's band.
func (a *rakko) powerWings(shellW, shellH, k float32, ev liveEvent) {
	col := liveGreen
	if ev.kind == liveLow {
		col = liveRed
	}
	row := ui.Row().Key("live-power").Style(style.Width(shellW), style.Height(shellH), style.Padding(0, liveWingPad, apptools.NPWingsBody, liveWingPad), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Opacity(min(max(k*k, 0), 1))).Label(ev.statusLineIn(l10n.Loc()))
	row.Children(func() {
		left := ui.Row().Key("live-power-left").Style(style.Gap(9), style.Align(style.Center))
		left.Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch ev.kind {
			case liveLow:
				lowBatteryIcon()
			default:
				ui.Icon(liveBoltSym).Style(style.Width(11), style.Height(14), style.TextColor(ink))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ev.kind != liveCharging {
				ui.Text(ev.label).Style(style.SingleLine(true), style.FontSize(12.5), style.FontWeight(500), style.TextColor(ink))
			}
		})
		right := ui.Row().Key("live-power-right").Style(style.Gap(10), style.Align(style.Center))
		right.Children(func() {
			levelBar(ev.pct, col)
			ui.Text(strconv.Itoa(ev.pct)).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"), style.TextAlign(style.End), style.MinWidth(22), style.TextColor(ink))
		})
	})
}

// levelBar is the 36 × 6 charge track: the tone at 20% for the track, and
// the solid tone for the fill inside a real blurred box shadow (6pt, half
// opacity) — the design's soft halo, not a stack of outlines.
func levelBar(pct int, col style.Color) {
	// TODO(mygo 1.0): .Background(col.Alpha(0.2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	track := ui.Box().Key("live-level").Style(style.Width(liveBarW), style.Height(liveBarH), style.Radius(liveBarH/2), style.Background(col.Alpha(0.2)))
	track.Children(func() {
		frac := min(max(float32(pct)/100, 0), 1)
		if frac <= 0 {
			return
		}
		// TODO(mygo 1.0): .Width(max(1.5, liveBarW*frac)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Shadow(col.Alpha(0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("live-level-fill").Style(style.Width(max(1.5, liveBarW*frac)), style.Height(liveBarH), style.Radius(liveBarH/2), style.Background(col), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 6, Spread: 0, Color: col.Alpha(0.5)}))
	})
}

// lowBatteryIcon is the small outline with one red cell inside.
func lowBatteryIcon() {
	box := ui.Box().Key("live-lowbat").Style(style.Width(18), style.Height(11))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		body := paint.RoundPath(r.X+0.75, r.Y+0.75, 14.5, 9.5, 2.5)
		p.StrokePath(body, 1.5, ink)
		p.FillPath(paint.RoundPath(r.X+16.2, r.Y+3.5, 1.5, 4, 0.7), ink)
		p.FillPath(paint.RoundPath(r.X+2.5, r.Y+2.5, 2.6, 6, 1), liveRed)
	})
}

// downloadWings draws a running download: the blue ring with a down arrow
// (percent inside a determinate arc, a spinning arc when the browser hides
// the total), the smoothed rate beside the ring when it is known, and the
// number or megabytes on the right, plus +N when more downloads run
// behind the newest.
func (a *rakko) downloadWings(shellW, shellH, k float32, dl apptools.DownloadProgress) {
	f := dl.File
	row := ui.Row().Key("live-download").Style(style.Width(shellW), style.Height(shellH), style.Padding(0, liveWingPad, apptools.NPWingsBody, liveWingPad), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Opacity(min(max(k*k, 0), 1))).Label(apptools.DownloadLabel(l10n.Loc(), dl))
	row.Children(func() {
		left := ui.Row().Key("live-dl-left").Style(style.Gap(6), style.Align(style.Center))
		left.Children(func() {
			ring := ui.Box().Key("live-dl-ring").Style(style.Width(20), style.Height(20))
			var spin *ui.Animated
			if f.Total <= 0 && !reduceMotion() {
				spin = ui.Loop(time.Second, ui.Linear)
			}
			ring.Draw(func(p *ui.Painter, r ui.Rect) {
				cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, float32(7.5)
				var track ui.Path
				track.Circle(cx, cy, rad)
				p.StrokePath(&track, 2.2, style.RGBA(255, 255, 255, 0.16))
				if f.Total > 0 {
					frac := min(max(float32(f.Done)/float32(f.Total), 0), 1)
					liveArc(p, cx, cy, rad, 0.75, frac, 2.2, liveBlue)
				} else {
					// The design rotates a 28% arc from the top.
					k := float32(0)
					if spin != nil {
						k = spin.Peek()
						p.RepaintNext()
					}
					liveArc(p, cx, cy, rad, k, 0.28, 2.2, liveBlue)
				}
				// The down arrow stays upright inside the ring.
				var arrow ui.Path
				arrow.MoveTo(cx, cy-3.6).LineTo(cx, cy+3.4)
				arrow.MoveTo(cx-2.6, cy+1).LineTo(cx, cy+3.6).LineTo(cx+2.6, cy+1)
				p.StrokePath(&arrow, 1.5, ink)
			})
			if f.Rate > 0 {
				ui.Text(apptools.DownloadMegabytes(int64(f.Rate))+"/s").Style(style.SingleLine(true), style.FontSize(10.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(ink2))
			}
		})
		right := ui.Row().Key("live-dl-right").Style(style.Gap(6), style.Align(style.Center))
		right.Children(func() {
			if f.Total > 0 {
				ui.Text(apptools.DownloadPercent(f)).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"), style.TextAlign(style.End), style.MinWidth(32), style.TextColor(ink))
			} else {
				ui.Text(apptools.DownloadMegabytes(f.Done)).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"), style.TextAlign(style.End), style.MinWidth(32), style.TextColor(ink))
			}
			if dl.Count > 0 {
				ui.Textf("+%d", dl.Count).Style(style.SingleLine(true), style.FontSize(10.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(ink2))
			}
		})
	})
	row.OnClick(func() {
		a.show(false)
	})
}

// headphoneKey identifies one cached icon: the device and the part drawn.
type headphoneKey struct {
	model string
	part  platform.HeadphonePart
}

var headphoneIcons = map[headphoneKey]*ui.Bitmap{}

// headphoneBitmap caches a white template raster of the device's icon.
func headphoneBitmap(model string, part platform.HeadphonePart) *ui.Bitmap {
	key := headphoneKey{model, part}
	if b, ok := headphoneIcons[key]; ok {
		return b
	}
	data := platform.HeadphoneIcon(model, part, 24)
	var b *ui.Bitmap
	if src, err := png.Decode(bytes.NewReader(data)); err == nil {
		dst := image.NewNRGBA(src.Bounds())
		for y := dst.Bounds().Min.Y; y < dst.Bounds().Max.Y; y++ {
			for x := dst.Bounds().Min.X; x < dst.Bounds().Max.X; x++ {
				_, _, _, alpha := src.At(x, y).RGBA()
				dst.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: uint8(alpha >> 8)})
			}
		}
		b = ui.NewBitmap(dst)
	}
	headphoneIcons[key] = b
	return b
}

// headsetGlyph draws the device's own icon; the generic headphones is the
// last resort when the model's icon or the window is unavailable.
func (a *rakko) headsetGlyph(label string) {
	var glyph *ui.Bitmap
	if a.win != nil {
		glyph = headphoneBitmap(label, platform.HeadphoneWhole)
	}
	if glyph != nil {
		ui.Image(glyph).Fit(ui.Contain).Key("headset-symbol").Style(style.Width(18), style.Height(18))
	} else {
		ui.Icon(livePhonesSym).Style(style.Width(17), style.Height(16), style.TextColor(ink))
	}
}

// headphonePart maps the battery part onto the platform's part vocabulary.
func headphonePart(part batteryPart) platform.HeadphonePart {
	switch part {
	case batteryLeft:
		return platform.HeadphoneLeft
	case batteryRight:
		return platform.HeadphoneRight
	case batteryCase:
		return platform.HeadphoneCase
	}
	return platform.HeadphoneWhole
}

// batteryBadge is one part: its glyph inside a charge ring, the percentage
// beside it. The ring tracks fill3 and fills white, turning red at 20% or
// less; the capsule's height never changes.
func (a *rakko) batteryBadge(model string, lv batteryLevel) {
	col := style.RGB(255, 255, 255)
	if lv.pct <= 20 {
		col = danger
	}
	key := "live-" + strconv.Itoa(int(lv.part))
	group := ui.Row().Key(key).Style(style.Gap(3), style.Align(style.Center))
	group.Children(func() {
		ring := ui.Box().Key("ring").Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center))
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			var track ui.Path
			track.Circle(cx, cy, 8.5)
			p.StrokePath(&track, 2, fill3)
			paint.RingArc(p, cx, cy, 8.5, 2, float32(max(lv.pct, 0))/100, col)
		})
		ring.Children(func() {
			var glyph *ui.Bitmap
			if a.win != nil {
				glyph = headphoneBitmap(model, headphonePart(lv.part))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if glyph != nil {
				ui.Image(glyph).Fit(ui.Contain).Key("part").Style(style.Width(11), style.Height(11))
			} else if lv.part == batteryCase {
				ui.Box().Key("case").Style(style.Width(9), style.Height(7), style.Radius(2), style.BorderWidth(1.1), style.BorderColor(ink))
			} else if lv.part == batteryRight {
				ui.Icon(livePodRightSym).Style(style.Width(7), style.Height(9), style.TextColor(ink))
			} else {
				ui.Icon(livePodSym).Style(style.Width(7), style.Height(9), style.TextColor(ink))
			}
		})
		ui.Text(strconv.Itoa(lv.pct)+"%").Style(style.SingleLine(true), style.FontSize(10.5), style.TextColor(ink2), style.FontFeatures("tnum"))
	})
}

// liveCapsule draws the headphone / download-done notice in the band under
// the notch. The completion capsule's body is clickable: it drops the file
// into the tray and opens the tray page.
func (a *rakko) liveCapsule(shellW, shellH, k float32, ev liveEvent) {
	l := l10n.Loc()
	w := ev.width
	if w <= 0 {
		baseW, _ := a.anchorSize()
		w = liveCapsuleWidth(l, ev, baseW)
	}
	// 刘海的提示条长在下沿 22pt 的带里；灵动岛是完整的 36 高胶囊，
	// 内容垂直居中（没有摄像头要避让）。
	_, justify := float32(fbBody), style.End
	if a.island {
		_, justify = float32(a.capsuleBodyH()), style.Center
	}
	clip := ui.Column().Key("live-capsule").Style(style.Width(shellW), style.Height(shellH), style.Overflow(style.Clip), style.Justify(justify), style.Align(style.Center), style.Margin(float32(a.sheetTop()), 0, 0, 0))
	clip.Children(func() {
		a.liveCapsuleBody(ev, w, k)
	})
}

// liveCapsuleBody is the live capsule's content row at its final width.
func (a *rakko) liveCapsuleBody(ev liveEvent, w, k float32) ui.Element {
	l := l10n.Loc()
	rowH := float32(fbBody)
	if a.island {
		rowH = float32(a.capsuleBodyH())
	}
	body := ui.Row().Key("live-cap-body").Style(style.Width(w), style.Height(rowH), style.Gap(fbGap), style.Justify(style.Center), style.Align(style.Center), style.Opacity(min(max(k*k, 0), 1))).
		Label(ev.statusLineIn(l))
	body.Children(func() {
		switch ev.kind {
		case liveHeadset:
			ui.Text(ev.label).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600), style.TextColor(ink), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			if len(ev.levels) == 0 {
				a.headsetGlyph(ev.label)
				ui.Text(l.LiveConnected()).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(500), style.TextColor(ink2))
			}
			for _, lv := range ev.levels {
				a.batteryBadge(ev.label, lv)
			}
		case liveHeadsetOff:
			ui.Box().Key("live-off-dot").Style(style.Width(7), style.Height(7), style.Radius(3.5), style.Background(ink))
			ui.Text(ev.label).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600), style.TextColor(ink))
			ui.Text(l.LiveDisconnected()).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(500), style.TextColor(ink2))
		case liveDownloadDone:
			ui.Icon(liveFileSym).Style(style.Width(13), style.Height(16))
			ui.Text(l.LiveDownloaded()).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600), style.TextColor(ink))
			verbW := ui.ShapeText(l.LiveDownloaded(), style.Of(style.FontSize(12), style.FontWeight(600)), 0).Width
			ui.Text(middleEllipsis(ev.label, w-13-2*fbPadX-verbW-7-fbGap*3-7)).
				Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(500), style.TextColor(ink2))
			ui.Box().Key("live-done-dot").Style(style.Width(7), style.Height(7), style.Radius(3.5), style.Background(liveGreen))
		case liveAgentBack:
			// One quiet line: requests the queue could not show were
			// answered back in the terminal, and that is the whole of
			// the news.
			ui.Text(l.LiveAgentBack(ev.pct)).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600), style.TextColor(ink))
		}
	})
	if ev.kind == liveDownloadDone {
		body.OnClick(func() { a.openDownloaded(ev) })
	}
	return body
}

// liveClip pins a live card to the animated shell box: the content is laid
// out at its final shape and clipped to the shell as it grows.
func (a *rakko) liveClip(geom *ui.Memo[panelGeom], justify style.Alignment, children func()) {
	wrap := ui.Column().Key("live-capsule-wrap").Style(style.Dynamic(func() style.Attr {
		g := geom.Get()
		return style.Of(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(g.top), style.Height(g.shellH), style.Align(style.Center), style.Justify(justify))
	})).PassThrough(true)
	wrap.Children(func() {
		clip := ui.Column().Key("live-capsule").Style(style.Dynamic(func() style.Attr {
			g := geom.Get()
			return style.Of(style.Width(g.shellW), style.Height(g.shellH), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(justify))
		}))
		clip.Children(children)
	})
}

// liveRetainedView draws a live capsule event at its final shape inside the
// dynamic shell clip of the retained tree.
func (a *rakko) liveRetainedView(w, h float32, ev liveEvent) ui.Element {
	var el ui.Element
	switch {
	case ev.kind == liveAgentAsk && ev.card != nil:
		el = ev.card.Draw(w, h, 1)
	case ev.kind == liveAgentDone && ev.card != nil:
		el = ev.card.Draw(w, h, 1).OnClick(func() { a.clearLive() })
	default:
		baseW, _ := a.anchorSize()
		width := ev.width
		if width <= 0 {
			width = liveCapsuleWidth(l10n.Loc(), ev, baseW)
		}
		el = a.liveCapsuleBody(ev, width, 1)
	}
	return el.IgnoreInput(func() bool {
		_ = a.panelEpoch.Get()
		return !a.panelD.liveUp // kept only while the shell shrinks
	})
}

// middleEllipsis shortens a file name in the middle, keeping both ends.
func middleEllipsis(name string, maxW float32) string {
	if maxW <= 0 {
		return name
	}
	measure := func(s string) float32 {
		return ui.ShapeText(s, style.Of(style.FontSize(12), style.FontWeight(500)), 0).Width
	}
	if measure(name) <= maxW {
		return name
	}
	runes := []rune(name)
	for keep := len(runes) - 1; keep >= 2; keep-- {
		head := keep - keep/2
		tail := keep / 2
		cand := string(runes[:head]) + "…" + string(runes[len(runes)-tail:])
		if measure(cand) <= maxW {
			return cand
		}
	}
	return "…"
}

// liveArc strokes a fraction of a circle starting at start (0.75 is the
// top) and wraps past 12 o'clock instead of clamping at a full turn.
func liveArc(p *ui.Painter, cx, cy, rad, start, frac, width float32, col style.Color) {
	frac = min(max(frac, 0), 1)
	if frac <= 0 {
		return
	}
	end := start + frac
	if end <= 1 {
		var arc ui.Path
		arc.Circle(cx, cy, rad).Trim(start, end)
		p.StrokePath(&arc, width, col)
		return
	}
	var head ui.Path
	head.Circle(cx, cy, rad).Trim(start, 1)
	p.StrokePath(&head, width, col)
	var tail ui.Path
	tail.Circle(cx, cy, rad).Trim(0, end-1)
	p.StrokePath(&tail, width, col)
}
