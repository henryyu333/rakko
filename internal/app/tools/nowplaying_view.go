package tools

import (
	"image"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/textfit"
	"rakko/locales"
)

// The now-playing module's drawing lives here; nowplaying_module.go owns
// the helper's state. Two surfaces: the hover wings that grow out of the
// notch (a cover in the left wing, the equalizer in the right — nothing
// else) and the expanded panel's activity (36pt cover, title/「artist ·
// app」, ⏮ ⏯ ⏭, a hairline progress track). Transport stays in the panel:
// the wings only say what is playing.

// Hover wings geometry: the notch grows npWingsW to each side and
// NPWingsBody below it. The hardware notch hides the middle, so both
// pieces sit in the notch's own band and never grow down into the screen.
const (
	NPWingsW    = 82 // each wing beyond the notch: eq bars + the app entry sit in it
	npWingsPad  = 14 // content inset from the shell's outer edge
	npWingsArt  = 22
	npWingsArtR = 5
	eqBars      = 4
	eqBarW      = 3
	eqBarGap    = 2
	eqBarR      = 1.5
	eqMaxH      = 14
	eqPausedH   = 4 // 暂停时静止为低矮等高
	eqStillH    = 8 // 减少动态效果时的静止高度
)

// eqPeriods are the equalizer bars' loop periods, inside the design's
// 0.9–1.4s band; spread phases keep them unrelated.
var eqPeriods = []time.Duration{1300 * time.Millisecond, 940 * time.Millisecond, 1120 * time.Millisecond, 1380 * time.Millisecond}

// Now-playing glyphs, filled where the controls are solid and stroked
// where panel symbols are.
var (
	musicSymbol = symbol(`<path d="M9 18V6l10-2v12M9 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0zM19 16a3 3 0 1 1-6 0 3 3 0 0 1 6 0z"/>`)
	playFill    = fillSymbol(`<path d="M8 5.5 19 12 8 18.5z"/>`)
	pauseFill   = fillSymbol(`<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>`)
	prevFill    = fillSymbol(`<path d="M11 6v12l-8-6zM20 6v12l-8-6z"/>`)
	nextFill    = fillSymbol(`<path d="M13 6v12l8-6zM4 6v12l8-6z"/>`)
)

// showsPlayer reports whether hovering the notch shows the two wings rather
// than the plain bulge: a track is loaded and no file drag is asking for the
// notch's drop target.
func (m *NowPlaying) ShowsPlayer() bool {
	return m.HasTrack() && !m.host.Dragging()
}

// peekWings draws the hover wings at their final size w×h: the cover in
// the left wing, the equalizer in the right, both centered in the band the
// hardware notch occupies. The middle stays empty — the camera housing
// hides it. There are no controls: a press anywhere on the shell opens the
// search bar, and the page's left-ear chip keeps the transport. The
// caller clips the layout to the growing shell and passes the peek
// progress as k, so nothing squeezes while the notch opens. It reports
// whether it drew anything.
func (m *NowPlaying) PeekWings(w, h, k float32) bool {
	st, ok := m.Track()
	if !ok || !m.ShowsPlayer() {
		return false
	}
	l := l10n.Loc()
	label := l.PanelExpand()
	if st.Title != "" {
		label = l.NpPlayingExpand(st.Title)
	}
	wings := ui.Row().Key("np-wings").Style(s.Width(w), s.Height(h), s.Padding(0, npWingsPad, NPWingsBody, npWingsPad), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Opacity(min(max(k*k, 0), 1))).Label(label)
	wings.Children(func() {
		m.coverArt("np-wings-art", npWingsArt, npWingsArtR)
		// The wings draw no app-switch button any more: the panel's
		// navigation is the switcher's only entry.
		ui.Row().Key("np-right").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			m.eqBars(st.Playing)
		})
	})
	wings.OnClick(func() {
		// Expanding the notch always opens the search bar, music or not.
		m.host.GoHome()
	})
	return true
}

// eqBars draws the four equalizer bars: animated between 4 and 14pt while
// playing (each bar on its own period), a still low row while paused, and
// a still mid row when the desktop asks for less motion.
// The glyphs the home page's player shares with the cards.
var (
	MusicSymbol = musicSymbol
	PrevFill    = prevFill
	NextFill    = nextFill
	PlayFill    = playFill
	PauseFill   = pauseFill
)

// EqBars draws the four equalizer bars: animated between 4 and 14pt while
// playing, a still low row while paused, and a still mid row under Reduce
// Motion.
func (m *NowPlaying) EqBars(playing bool) { m.eqBars(playing) }

func (m *NowPlaying) eqBars(playing bool) {
	col := ink3
	if m.artColor.A > 0 {
		col = m.artColor
	}
	ui.Row().Key("np-eq").Style(s.Gap(eqBarGap), s.Align(s.Center), s.Height(eqMaxH)).Children(func() {
		for i := range eqPeriods {
			attrs := []s.Attr{s.Width(eqBarW), s.Radius(eqBarR), s.Background(col), s.AlignSelf(s.End)}
			switch {
			case playing && !reduceMotion():
				loop := ui.Loop(eqPeriods[i], ui.Bounce(ui.EaseInOut))
				phase := float64(float32(i) * 0.37)
				attrs = append(attrs, s.Height(func() float32 {
					wave := math.Sin((phase + float64(loop.Get())) * math.Pi)
					return 4 + float32(wave*wave)*float32(eqMaxH-4)
				}))
			case playing:
				attrs = append(attrs, s.Height(float32(eqStillH)))
			default:
				attrs = append(attrs, s.Height(float32(eqPausedH)))
			}
			ui.Box().Key(i).Style(attrs...)
		}
	})
}

// live reports whether the sheet's left-ear chip shows the player: the setting is
// on and the source names a track, playing or paused (the controls are
// most useful while paused).
func (m *NowPlaying) Live() bool { return m.HasTrack() }

// Chip is the sheet's now-playing capsule: 16pt cover, equalizer and
// play/pause. The track's name is its tooltip.
func (m *NowPlaying) Chip() ui.Element {
	st, ok := m.Track()
	if !ok {
		return ui.Box().Style(s.Width(0), s.Height(0))
	}
	l := l10n.Loc()
	tip := l.NpPlayingPause(st.Title)
	if !st.Playing {
		tip = l.NpPlayingPlay(st.Title)
	}
	chip := ui.Row().Key("np-chip").Style(s.Height(chipH), s.Radius(chipH/2), s.Background(fill1), s.Padding(0, 2, 0, 2), s.Gap(3), s.Align(s.Center)).Label(st.Title).Tooltip(tip)
	chip.Children(func() {
		m.coverArt("np-chip-art", 16, 4)
		m.eqBarsCompact(st.Playing)
		m.chipToggle("np-chip-toggle", st.Playing, 18, 10)
	})
	return chip
}

// chipToggle is the play/pause button used by the mini player and the
// chip; size is the hit box, glyph the icon's edge.
func (m *NowPlaying) chipToggle(key string, playing bool, size, glyph float32) {
	b := ui.ButtonBase().Key(key).Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center)).Label(playPauseText(l10n.Loc(), playing))
	b.Children(func() {
		ui.Icon(toggleSymbol(playing)).Style(s.Width(glyph), s.Height(glyph), s.TextColor(ink))
	})
	b.OnClick(func() {
		m.Send(platform.NPPlayPause)
	})
}

// eqBarsCompact is the chip's small equalizer: three 8pt bars, animated
// only while playing and only without Reduce Motion.
func (m *NowPlaying) eqBarsCompact(playing bool) {
	col := ink3
	if m.artColor.A > 0 {
		col = m.artColor
	}
	ui.Row().Key("np-eq-s").Style(s.Gap(2), s.Align(s.Center), s.Height(10)).Children(func() {
		for i := range 3 {
			attrs := []s.Attr{s.Width(2), s.Radius(1), s.Background(col), s.AlignSelf(s.End)}
			h := float32(3)
			if playing && !reduceMotion() {
				loop := ui.Loop(eqPeriods[i], ui.Bounce(ui.EaseInOut))
				phase := float64(float32(i) * 0.6)
				attrs = append(attrs, s.Height(func() float32 {
					wave := math.Sin((phase + float64(loop.Get())) * math.Pi)
					return 3 + float32(wave*wave)*7
				}))
			} else {
				if playing {
					h = 6
				}
				attrs = append(attrs, s.Height(h))
			}
			ui.Box().Key(i).Style(attrs...)
		}
	})
}

// coverArt draws the artwork rounded and shadowed, the app icon as-is when
// no cover exists, or a music glyph.
func (m *NowPlaying) CoverArt(key string, size, radius float32) {
	m.coverArt(key, size, radius)
}

func (m *NowPlaying) coverArt(key string, size, radius float32) {
	switch {
	case m.art != nil && !m.artIsIcon:
		ui.Image(m.art).Fit(ui.Cover).Key(key).Style(s.Width(size), s.Height(size), s.Radius(radius), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, 0.5)}))
	case m.art != nil:
		// The app icon already carries its own rounded shape.
		ui.Image(m.art).Key(key).Style(s.Width(size), s.Height(size))
	default:
		ui.Row().Key(key+"-icon").Style(s.Width(size), s.Height(size), s.Radius(radius), s.Align(s.Center), s.Justify(s.Center), s.Background(fill1)).Children(func() {
			ui.Icon(musicSymbol).Style(s.Width(size*0.43), s.Height(size*0.43), s.TextColor(ink3))
		})
	}
}

// cardMeta is the card's second line 「歌手 · 应用名」, either part alone
// when the other is unknown.
func (m *NowPlaying) cardMeta(st platform.NowPlayingState) string {
	app := ""
	if st.App != "" {
		app = m.host.AppName(st.App)
	}
	switch {
	case st.Artist != "" && app != "":
		return st.Artist + " · " + app
	case app != "":
		return app
	default:
		return st.Artist
	}
}

// controlButton is one transport button: a white glyph, no fill, fill2
// while hovered, and fill3 while pressed. Home uses 30/38, tools 2×2
// uses 26/30, and tools 2×1 uses 15/15 (with an out-of-layout hover circle).
func (m *NowPlaying) ControlButton(key string, icon *ui.SVG, label string, command platform.NowPlayingCommand, size, glyph float32) {
	m.controlButton(key, icon, label, command, size, glyph)
}

func (m *NowPlaying) controlButton(key string, icon *ui.SVG, label string, command platform.NowPlayingCommand, size, glyph float32) {
	bgSize := max(size, glyph+8)
	attrs := []s.Attr{s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center), s.Radius(size / 2)}
	if bgSize <= size {
		attrs = append(attrs, s.Hover(s.Background(fill2)), s.Pressed(s.Background(fill3)))
	} else {
		// The halo outside the button lights on hover; the button itself
		// carries the pressed fill so a press on its centre paints.
		attrs = append(attrs, s.Pressed(s.Background(fill3)))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label)
	b.Children(func() {
		if bgSize > size {
			off := (size - bgSize) / 2
			ui.Box().Key(key+"-bg").Style(
				s.Position(s.Absolute), s.Left(off), s.Top(off), s.Width(bgSize), s.Height(bgSize),
				s.Radius(bgSize/2), s.Align(s.Center), s.Justify(s.Center),
				s.Background(s.Transparent), s.Hover(s.Background(fill2)), s.Pressed(s.Background(fill3)),
			).Children(func() {
				ui.Icon(icon).Style(s.Width(glyph), s.Height(glyph), s.TextColor(ink))
			})
			return
		}
		ui.Icon(icon).Style(s.Width(glyph), s.Height(glyph), s.TextColor(ink))
	})
	b.OnClick(func() {
		m.Send(command)
	})
}

// toggleSymbol is the play/pause glyph matching the current state.
// ToggleSymbol is the play/pause glyph matching the current state.
func ToggleSymbol(playing bool) *ui.SVG { return toggleSymbol(playing) }

func toggleSymbol(playing bool) *ui.SVG {
	if playing {
		return pauseFill
	}
	return playFill
}

// playPauseText is playPauseLabel in the language of l.
// PlayPauseText is the action label in the language of l.
func PlayPauseText(l locales.Messages, playing bool) string { return playPauseText(l, playing) }

func playPauseText(l locales.Messages, playing bool) string {
	if playing {
		return l.NpPause()
	}
	return l.NpPlay()
}

// TallCard is the music card in its 2 × 2 form: the full player — cover and
// two lines, the seekable progress row, the transport and the volume row.
func (m *NowPlaying) TallCard(card ui.Element, surf Surface) {
	st, ok := m.Track()
	if !ok {
		card.Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
			ui.Icon(musicSymbol).Style(s.Width(24), s.Height(24), s.TextColor(ink3))
			m.host.PanelLabel(nil, l10n.Loc().NowPlaying(), 12, 600).Style(s.TextColor(ink3))
		})
		return
	}
	if surf == SurfaceDesktop {
		m.wideCard(card, st)
		return
	}
	// The editing chrome sits in the card's corners: the ⊖ badge at 2,2
	// and the size handle at the bottom right. The player keeps clear of
	// both, or the badge would sit on the cover and the handle on the
	// speaker.
	const padTop, padRight, padBottom, padLeft = 10, 12, 10, 12
	if surf == SurfaceEdit {
		card.Style(s.Padding(22, 20, 14, 20))
	} else {
		card.Style(s.Padding(padTop, padRight, padBottom, padLeft))
	}
	card.Style(s.Justify(s.SpaceBetween)).Children(func() {
		ui.Row().Key("tc-np-top").Style(s.Align(s.Center), s.Gap(9), s.Width(s.Fill)).Children(func() {
			m.coverArt("tc-np-art", 44, 10)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Justify(s.Center)).Children(func() {
				ui.Text(st.Title).Style(s.SingleLine(true), s.FontSize(12.5), s.FontWeight(600), s.TextColor(ink))
				if meta := m.cardMeta(st); meta != "" {
					ui.Text(meta).Style(s.SingleLine(true), s.FontSize(10.5), s.TextColor(ink3))
				}
			})
			m.cards.EqBars("tc-np-eq", st.Playing, 4, 12)
		})
		m.tallBars(st, 18)
	})
}

// wideCard is the same player in the pinned window: the cover and its two
// lines on the left, the seek / transport / volume column beside them, in
// the 84pt the pin gives every card.
func (m *NowPlaying) wideCard(card ui.Element, st platform.NowPlayingState) {
	card.Style(s.Padding(8, 10, 8, 10), s.Justify(s.Center)).Children(func() {
		ui.Row().Key("tc-np-wide").Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			m.coverArt("tc-np-w-art", 40, 9)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Justify(s.Center)).Children(func() {
				// The pin's window is the width the 2 × 1 card uses, so its
				// two lines keep that card's sizes: 12.5 would push 「歌手 ·
				// 应用」 into an ellipsis.
				ui.Text(st.Title).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(600), s.TextColor(ink))
				if meta := m.cardMeta(st); meta != "" {
					ui.Text(meta).Style(s.SingleLine(true), s.FontSize(10), s.TextColor(ink3))
				}
			})
			// 98pt of column keeps the two clocks and the transport, and
			// leaves the two lines the 104pt 「歌手 · 应用」 needs.
			ui.Column().Key("tc-np-w-bars").Style(s.Width(98), s.Gap(6)).Children(func() {
				m.tallBars(st, 8)
			})
		})
	})
}

// tallBars draws the player's three control rows — the progress row with its
// two clocks, the transport and the volume row — which the 2 × 2 card stacks
// and the pinned window's column holds. ctrlGap is the transport's spacing,
// tighter in the pin's column.
func (m *NowPlaying) tallBars(st platform.NowPlayingState, ctrlGap float32) {
	c := ui.Current()
	now := c.Now()
	dur := st.Duration
	pos := st.Position(now)
	if dur > 0 {
		pos = min(max(pos, 0), dur)
	}
	idleFrac := float32(0)
	if dur > 0 {
		idleFrac = float32(pos / dur)
	}
	if !st.HasClock() {
		ui.Box().Key("tc-np-track").Style(s.Height(12), s.Width(s.Fill))
	} else {
		ui.Row().Key("tc-np-track").Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			nowText := func() string {
				return FormatClock(m.music.SeekSeconds(c.Now(), pos, dur))
			}
			remText := func() string {
				return "-" + FormatClock(max(0, dur-m.music.SeekSeconds(c.Now(), pos, dur)))
			}
			// Full-track clock slots with tabular digits keep the rail
			// width fixed while the bound labels follow the drag revision.
			nowW := ClockTextW(FormatClock(dur), 9.5)
			remW := ClockTextW("-"+FormatClock(dur), 9.5)
			ui.Text(nowText).Style(s.SingleLine(true), s.FontSize(9.5), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(ink3), s.Width(nowW))
			m.music.SeekRail("tc-np-progress", idleFrac, dur, 12, 4).Style(s.Grow(1), s.MinWidth(0))
			ui.Text(remText).Style(s.SingleLine(true), s.FontSize(9.5), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(ink3), s.Width(remW))
		})
	}
	ui.Row().Key("tc-np-ctl-tall").Style(s.Justify(s.Center), s.Align(s.Center), s.Gap(ctrlGap), s.Width(s.Fill)).Children(func() {
		m.controlButton("tc-np-prev", prevFill, l10n.Loc().PreviousTrack(), platform.NPPrevious, 26, 15)
		m.controlButton("tc-np-toggle", toggleSymbol(st.Playing), playPauseText(l10n.Loc(), st.Playing), platform.NPPlayPause, 30, 19)
		m.controlButton("tc-np-next", nextFill, l10n.Loc().NextTrack(), platform.NPNext, 26, 15)
	})
	m.music.VolumeRow("tc-np-vol", 12, 6)
}

// Card is the 正在播放 widget. The 2 × 1 form is the cover, the title and
// meta, and the transport. The 1 × 1 form is the 32pt cover at the top left,
// the beat bars at the top right, the song title at the bottom left.
func (m *NowPlaying) Card(card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		st, ok := m.Track()
		if !ok {
			m.emptyCard(card, w, span)
			return
		}
		if span == 1 {
			ui.Box().Key("tc-np-art-box").Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad), s.Width(32), s.Height(32)).Children(func() {
				m.coverArt("tc-np-art", 32, 8)
			})
			m.cards.EqBars("tc-np-eq", st.Playing, 3, 10).Style(s.Position(s.Absolute), s.Right(CardPad), s.Top(12))
			textfit.FitText(st.Title, 11.5, 600, w-2*CardPad).Style(s.TextColor(ink), s.Position(s.Absolute), s.Left(CardPad), s.Bottom(CardPad))
			return
		}
		card.Style(s.Padding(0, 12, 0, 12), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
				m.coverArt("tc-np-art", 52, 10)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Justify(s.Center)).Children(func() {
					ui.Text(st.Title).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(600), s.TextColor(ink))
					if meta := m.cardMeta(st); meta != "" {
						ui.Text(meta).Style(s.SingleLine(true), s.FontSize(10), s.TextColor(ink3))
					}
				})
				ui.Row().Key("tc-np-ctl").Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					m.controlButton("tc-np-prev", prevFill, l10n.Loc().PreviousTrack(), platform.NPPrevious, 15, 15)
					m.controlButton("tc-np-toggle", toggleSymbol(st.Playing), playPauseText(l10n.Loc(), st.Playing), platform.NPPlayPause, 15, 15)
					m.controlButton("tc-np-next", nextFill, l10n.Loc().NextTrack(), platform.NPNext, 15, 15)
				})
			})
		})
	})
}

// emptyCard is the music card before any track: the skeleton's glyph and
// name.
func (m *NowPlaying) emptyCard(card ui.Element, w float32, span int) {
	card.Children(func() {
		if span == 1 {
			m.cards.GlyphLead(card, "np-lead", musicSymbol, 20, 20, ink3).Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad))
			textfit.FitText(l10n.Loc().NowPlaying(), 12, 600, w-2*CardPad).Style(s.TextColor(ink2), s.Position(s.Absolute), s.Left(CardPad), s.Bottom(CardPad))
			return
		}
		top := m.cards.Top(card, "np-top")
		top.Children(func() {
			m.cards.GlyphLead(card, "np-lead", musicSymbol, 20, 20, ink3)
			textfit.FitText(l10n.Loc().NowPlaying(), 12, 600, w-2*CardPad-27).Style(s.TextColor(ink2))
		})
		foot := m.cards.Foot(card, "np-foot")
		foot.Children(func() {
			ui.Text(l10n.Loc().NothingPlaying()).Style(s.SingleLine(true), s.FontSize(10), s.TextColor(ink3))
		})
	})
}

// rememberArt stores a freshly decoded cover (or app icon) along with its
// average colour (the equalizer bars' tint), computed once per artwork,
// never per frame. img is the decoded source; isIcon says the picture is
// the app's icon rather than album art.
func (m *NowPlaying) rememberArt(img image.Image, isIcon bool) {
	m.art = ui.NewBitmap(img)
	m.artIsIcon = isIcon
	m.artColor = averageColor(img)
}

// forgetArt drops the current track's picture and colour; a new ArtID
// starts art-less until its cover decodes.
func (m *NowPlaying) forgetArt() {
	m.art, m.artIsIcon = nil, false
	m.artColor = s.Color{}
}

// averageColor is the mean of the image's opaque pixels, premultiplied;
// a fully transparent image reports zero.
func averageColor(img image.Image) s.Color {
	b := img.Bounds()
	var r, g, bl, n uint64
	step := max(1, min(b.Dx(), b.Dy())/24)
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			cr, cg, cb, ca := img.At(x, y).RGBA()
			if ca == 0 {
				continue
			}
			// 未乘 alpha 的通道平均，半透明像素按其不透明度加权。
			r += uint64(cr) * uint64(ca)
			g += uint64(cg) * uint64(ca)
			bl += uint64(cb) * uint64(ca)
			n += uint64(ca)
		}
	}
	if n == 0 {
		return s.Color{}
	}
	return s.RGBA(uint8(r/n>>8), uint8(g/n>>8), uint8(bl/n>>8), 1)
}

// The wing geometry the shell tests measure.
const (
	NPWingsPad = npWingsPad
	NPWingsArt = npWingsArt
	EqBars     = eqBars
	EqBarW     = eqBarW
	EqBarGap   = eqBarGap
)
