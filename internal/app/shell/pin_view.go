package shell

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/theme"
)

// The pinned card's look (design/tools-v1.html §4): pure black, radius 18,
// a 0.5pt white 14% edge so it reads on any wallpaper — the one difference
// from the same card inside the notch panel. The card itself draws as
// toolCard draws it on the tools page (apptools.SurfaceDesktop surface).
const (
	pinCardW  = 136 // one-column card; two-column cards are 278
	pinCardW2 = 278
)

// pinWide reports the cards whose desktop form needs two columns even when
// the card sits in one grid column: their bodies (the player's cover and
// transport, three file thumbnails, an icon plus two text lines) draw wider
// than a 136pt card's inner width. The grid keeps whatever size the user
// gave the card; only the pinned window is wider.
func pinWide(id string) bool {
	switch id {
	case "playing", "note", "board":
		return true
	}
	return false
}

// pinCardWidth is the pinned window's width: 278 for a two-column card and
// for the widgets whose content needs it, 136 otherwise.
func pinCardWidth(id string, span int) int {
	if span >= 2 || pinWide(id) {
		return pinCardW2
	}
	return pinCardW
}

var (
	pinStripMark  = s.RGBA(255, 255, 255, 0.40)
	pinEdgeStrip  = s.RGBA(255, 255, 255, 0.22)
	pinHotFill    = s.Hex("#06192E")
	pinExpandAnim = ui.Animation{Spring: ui.SpringOptions{Duration: pinExpand, Bounce: 0.12}}
)

// view draws the pinned window: the tool card while free or expanded,
// the narrow edge strip while collapsed. The mode branch follows the pin's
// state signal; a committed card keeps its root mounted while bindings
// follow repaints, so a press on the card keeps its pointer capture.
func (it *pinItem) view() {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	it.ensureViewSignals()
	host := ui.Column().Key("pin-host").Style(s.Width(s.Fill), s.Height(s.Fill))
	host.Children(func() {
		ui.DynamicOn(func() int { return it.viewMode.Get() }, func(int) {
			it.viewBody()
		})
	})
	it.trackPress(host)
	it.pinMenu(host)
}

func (it *pinItem) viewBody() {
	c := ui.Current()
	c.Root().Style(s.Background(s.Transparent))
	switch it.modeKey() {
	case 2:
		it.viewPreview()
	case 1:
		it.viewExpanded()
	default:
		it.viewStrip()
	}
}

func (it *pinItem) viewExpanded() {
	c := ui.Current()
	a := it.owner
	zone := ui.Column().Key("pin").Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Radius(18), s.Overflow(s.Clip),
		s.Background(surface),
		s.BorderWidth(func() float32 {
			it.viewRev.Get()
			if it.viewOver.Get() || time.Now().Before(it.dropAt) {
				return 1.5
			}
			return 0.5
		}),
		s.BorderColor(func() s.Color {
			it.viewRev.Get()
			if it.viewOver.Get() || time.Now().Before(it.dropAt) {
				return s.Palette.Accent
			}
			return theme.PinEdge
		}),
	)
	zone.OnDataDragOver(func(_ transfer.Offer, over bool) {
		it.viewOver.Set(over)
		it.bumpView()
	})
	zone.OnDataDrop(apptray.DropOptions, func(drop transfer.Drop) {
		a.pinReceive(it, drop.Data)
	})
	zone.Children(func() {
		ui.Dynamic(func() {
			it.viewRev.Get()
			_ = it.viewOver.Get()
			card := a.toolsPage().Card(layout.Card{ID: it.cardID, Span: it.span, Rows: it.rows}, apptools.SurfaceDesktop).Style(s.Width(s.Fill), s.Height(s.Fill))
			rot := float32(0)
			if it.preview && it.tilt != 0 {
				rot = it.tilt
			}
			if !it.jiggleAt.IsZero() && !c.Preferences().ReduceMotion {
				k := float64(c.Now().Sub(it.jiggleAt)) / float64(pinJiggle)
				if k < 1 {
					rot += float32(math.Sin(k*3*math.Pi) * 3 * (1 - k))
					it.afterFrame()
				}
			}
			if rot != 0 {
				card.Style(s.Rotate(rot), s.Origin(0.5, 0.5))
			}
		})
	})
	zone.OnClick(func() {
		if !it.pressWas || it.didMove {
			return
		}
		ok := false
		if it.cardID == "sysmon" {
			ok = a.runSysMonTap(it.span)
		} else {
			ok = a.runToolCard(it.cardID)
		}
		if !ok {
			it.jiggleAt = time.Now()
			it.bumpView()
			it.afterFrame()
			a.toolCardTapFeedback()
		}
	})
	it.trackPress(zone)
	it.pinMenu(zone)
}

func (it *pinItem) afterFrame() {
	c := ui.Current()
	if c == nil {
		return
	}
	c.After(16*time.Millisecond, func() {
		if it.viewRev != nil {
			it.bumpView()
		}
	})
}

// viewStrip draws the collapsed edge strip: an 8×56 black pill flush to
// the screen edge with the 2×16 grab mark the mock gives it.
func (it *pinItem) viewStrip() {
	root := ui.Column().Key("pin").Style(s.Width(s.Fill), s.Height(s.Fill))
	root.Children(func() {
		mark := ui.Column().Key("strip").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Background(surface), s.BorderWidth(0.5), s.BorderColor(pinEdgeStrip))
		mark.Children(func() {
			ui.Box().Key("mark").Style(s.Width(2), s.Height(16), s.Radius(1), s.Background(pinStripMark))
		})
	})
}

// trackPress wires the pin's pointer session to the real pointer
// events: a primary Down arms a fresh session (the previous gesture's
// move must not poison this tap), a Move past pinDragStart locks the
// press as a window move, and the Up ends the session — leaving the
// card's tap to the view's Clicked check, or settling a moved release
// from the release point itself. The 30 ms poll only follows the cursor
// with the window; it no longer decides when a press began or ended.
// The secondary button passes through: its press belongs to the
// context menu (pinMenu).
func (it *pinItem) trackPress(e ui.Element) {
	e.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			it.pressAt(float64(ev.X), float64(ev.Y))
			it.bumpView()
		case ui.PointerMove:
			if !it.pressed {
				return
			}
			it.lockMove(int(ev.X)-it.grabX, int(ev.Y)-it.grabY)
			it.bumpView()
		case ui.PointerCancel:
			if !it.pressed || ev.Button != 0 {
				return
			}
			it.pressed, it.moving, it.didMove = false, false, false
			it.expanded = it.pressWas
			it.frame = it.pressFrame
			it.applyFrame()
			it.bumpView()
		case ui.PointerRelease:
			if !it.pressed || ev.Button != 0 {
				return
			}
			it.lockMove(int(ev.X)-it.grabX, int(ev.Y)-it.grabY)
			it.pressed, it.moving = false, false
			if it.didMove {
				p := mygo.Point{X: it.frame.X + int(ev.X), Y: it.frame.Y + int(ev.Y)}
				it.owner.pinRelease(it, p)
			}
			it.bumpView()
		}
	})
}

// pressAt arms the session a Down began: the grab point is where it
// landed, and the previous gesture's move must not poison this tap,
// nor may this tap see its own drag.
func (it *pinItem) pressAt(px, py float64) {
	it.grabX, it.grabY = int(px+0.5), int(py+0.5)
	it.pressWas = it.expanded
	it.pressFrame = it.frame
	it.moving, it.didMove = false, false
	it.pressed = true
}

// pinMenu is the right-click menu (design §4): 始终展开 toggles the
// auto-collapse, 放回刘海 hands the card back to the tools page, 从桌面移除
// takes it off the desktop without putting it back on the page.
func (it *pinItem) pinMenu(e ui.Element) {
	a := it.owner
	l := a.appLoc()
	e.ContextMenu(func(m *ui.Menu) {
		if it.edge != pinFree {
			m.Item(l.PinAlways()).Checked(it.always).OnClick(func() {
				it.always = !it.always
				// Clearing it restarts the leave-delay rather than
				// collapsing the card under the cursor mid-hover.
				it.leftAt = time.Time{}
				a.savePins()
			})
			m.Separator()
		}
		m.Item(l10n.OSText(l.PinPutBack(), l.PinPutBackWin())).OnClick(func() {
			it.wantKill, it.putBack = true, true
		})
		m.Item(l.PinRemoveDesktop()).OnClick(func() {
			it.wantKill, it.putBack = true, false
		})
	})
}

// pinRevealKey keys the strip-to-card slide to this pin's window.
type pinRevealKey struct{ it *pinItem }

// viewPreview draws the transient drag preview window, matching the lifted
// panel card on the handoff frame and morphing to the desktop pin card over
// 180 ms.
func (it *pinItem) viewPreview() {
	ui.Dynamic(func() {
		it.viewRev.Get()
		it.viewPreviewContent()
	})
}

func (it *pinItem) viewPreviewContent() {
	c := ui.Current()
	a := it.owner
	now := c.Now()
	m := it.morphVal(now)
	if it.morphActive(now) || it.tilt != 0 {
		c.After(16*time.Millisecond, func() {
			if it.viewRev != nil && it.preview {
				it.bumpView()
			}
		})
	}
	if m >= 0.999 && (it.padL != 0 || it.padT != 0) && it.win != nil {
		it.win.Update(func() {
			if it.win != nil && it.preview {
				it.dropPreviewPaddingNow()
			}
		})
	}
	rows := max(it.rowsSpan, 1)
	spec := layout.Card{ID: it.cardID, Span: it.span, Rows: rows}
	if it.srcW <= 0 {
		zone := ui.Column().Key("pin").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(18), s.Overflow(s.Clip), s.Background(surface), s.BorderWidth(0.5), s.BorderColor(theme.PinEdge))
		zone.Children(func() {
			card := a.toolsPage().Card(layout.Card{ID: it.cardID, Span: it.span, Rows: it.rows}, apptools.SurfaceDesktop).Style(s.Width(s.Fill), s.Height(s.Fill))
			if it.tilt != 0 {
				card.Style(s.Rotate(it.tilt), s.Origin(0.5, 0.5))
			}
		})
		return
	}
	v := apptools.ComputeDragCardVisual(spec, it.cardW, it.grabDX, it.grabDY, it.liftK, m, it.reduceMotion)
	drawX := float32(it.padL) + it.subX
	drawY := float32(it.padT) + it.subY
	if it.hasCursor {
		targetFrame, padL, padT, subX, subY := apptools.PreviewFrameForVisual(it.cursor, pinArea(it.display, it.owner.pinDisplays()), v, it.srcW, it.srcH, it.cardW, m, it.grabDX, it.grabDY)
		drawX = float32(targetFrame.X+padL-it.frame.X) + subX
		drawY = float32(targetFrame.Y+padT-it.frame.Y) + subY
		if m < 0.999 && (targetFrame != it.frame || padL != it.padL || padT != it.padT || subX != it.subX || subY != it.subY) && it.win != nil {
			it.win.Update(func() {
				if it.win == nil || !it.preview || it.morphVal(time.Now()) >= 0.999 {
					return
				}
				moved := it.frame != targetFrame
				it.frame, it.padL, it.padT, it.subX, it.subY = targetFrame, padL, padT, subX, subY
				if moved {
					it.applyFrame()
				}
			})
		}
	}
	a.toolsPage().DrawDragCard(spec, "pin-preview", it.cardW, drawX, drawY, v, m, it.tilt)
}
