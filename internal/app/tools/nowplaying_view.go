package tools

import (
	"image"
	"math"
	"time"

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
func (m *NowPlaying) PeekWings(c *ui.Context, w, h, k float32) bool {
	st, ok := m.Track()
	if !ok || !m.ShowsPlayer() {
		return false
	}
	l := l10n.Loc(c)
	label := l.PanelExpand()
	if st.Title != "" {
		label = l.NpPlayingExpand(st.Title)
	}
	wings := ui.Row(c.Key("np-wings")).Width(w).Height(h).
		Padding(0, npWingsPad, NPWingsBody, npWingsPad).AlignItems(ui.Center).
		Justify(ui.SpaceBetween).Opacity(min(max(k*k, 0), 1)).Label(label)
	wings.Children(func() {
		m.coverArt(c, "np-wings-art", npWingsArt, npWingsArtR)
		// The wings draw no app-switch button any more: the panel's
		// navigation is the switcher's only entry.
		ui.Row(c.Key("np-right")).Gap(6).AlignItems(ui.Center).Children(func() {
			m.eqBars(c, st.Playing)
		})
	})
	if wings.Clicked() {
		// Expanding the notch always opens the search bar, music or not.
		m.host.GoHome()
	}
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
func (m *NowPlaying) EqBars(c *ui.Context, playing bool) { m.eqBars(c, playing) }

func (m *NowPlaying) eqBars(c *ui.Context, playing bool) {
	col := ink3
	if m.artColor.A > 0 {
		col = m.artColor
	}
	ui.Row(c.Key("np-eq")).Gap(eqBarGap).AlignItems(ui.Center).Height(eqMaxH).Children(func() {
		for i := range eqPeriods {
			bar := ui.Box(c.Key(i)).Width(eqBarW).Radius(eqBarR).Background(col).AlignSelf(ui.End)
			h := float32(eqPausedH)
			switch {
			case playing && !c.Preferences().ReduceMotion:
				k := bar.Loop("eq", eqPeriods[i], ui.Bounce(ui.EaseInOut))
				// 与循环进度混合一个固定相位，让四根条不在同一起伏。
				wave := math.Sin(float64(float32(i)*0.37+k) * math.Pi)
				h = 4 + float32(wave*wave)*float32(eqMaxH-4)
			case playing:
				h = eqStillH
			}
			bar.Height(h)
		}
	})
}

// live reports whether the sheet's left-ear chip shows the player: the setting is
// on and the source names a track, playing or paused (the controls are
// most useful while paused).
func (m *NowPlaying) Live() bool { return m.HasTrack() }

// Chip is the sheet's now-playing capsule: 16pt cover, equalizer and
// play/pause. The track's name is its tooltip.
func (m *NowPlaying) Chip(c *ui.Context) ui.Element {
	st, ok := m.Track()
	if !ok {
		return ui.Box(c).Size(0, 0)
	}
	l := l10n.Loc(c)
	tip := l.NpPlayingPause(st.Title)
	if !st.Playing {
		tip = l.NpPlayingPlay(st.Title)
	}
	chip := ui.Row(c.Key("np-chip")).Height(chipH).Radius(chipH/2).Background(fill1).
		Padding(0, 2, 0, 2).Gap(3).AlignItems(ui.Center).Label(st.Title).Tooltip(tip)
	chip.Children(func() {
		m.coverArt(c, "np-chip-art", 16, 4)
		m.eqBarsCompact(c, st.Playing)
		m.chipToggle(c, "np-chip-toggle", st.Playing, 18, 10)
	})
	return chip
}

// chipToggle is the play/pause button used by the mini player and the
// chip; size is the hit box, glyph the icon's edge.
func (m *NowPlaying) chipToggle(c *ui.Context, key string, playing bool, size, glyph float32) {
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(size / 2).Center().Label(playPauseText(l10n.Loc(c), playing))
	b.Children(func() {
		ui.Icon(c, toggleSymbol(playing)).Size(glyph, glyph).TextColor(ink)
	})
	if b.Clicked() {
		m.Send(platform.NPPlayPause)
	}
}

// eqBarsCompact is the chip's small equalizer: three 8pt bars, animated
// only while playing and only without Reduce Motion.
func (m *NowPlaying) eqBarsCompact(c *ui.Context, playing bool) {
	col := ink3
	if m.artColor.A > 0 {
		col = m.artColor
	}
	ui.Row(c.Key("np-eq-s")).Gap(2).AlignItems(ui.Center).Height(10).Children(func() {
		for i := range 3 {
			bar := ui.Box(c.Key(i)).Width(2).Radius(1).Background(col).AlignSelf(ui.End)
			h := float32(3)
			if playing && !c.Preferences().ReduceMotion {
				k := bar.Loop("eq", eqPeriods[i], ui.Bounce(ui.EaseInOut))
				wave := math.Sin(float64(float32(i)*0.6+k) * math.Pi)
				h = 3 + float32(wave*wave)*7
			} else if playing {
				h = 6
			}
			bar.Height(h)
		}
	})
}

// coverArt draws the artwork rounded and shadowed, the app icon as-is when
// no cover exists, or a music glyph.
func (m *NowPlaying) CoverArt(c *ui.Context, key string, size, radius float32) {
	m.coverArt(c, key, size, radius)
}

func (m *NowPlaying) coverArt(c *ui.Context, key string, size, radius float32) {
	switch {
	case m.art != nil && !m.artIsIcon:
		ui.Image(c.Key(key), m.art).Size(size, size).Radius(radius).Fit(ui.Cover).
			Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.5))
	case m.art != nil:
		// The app icon already carries its own rounded shape.
		ui.Image(c.Key(key), m.art).Size(size, size)
	default:
		ui.Row(c.Key(key+"-icon")).Size(size, size).Radius(radius).Center().Background(fill1).Children(func() {
			ui.Icon(c, musicSymbol).Size(size*0.43, size*0.43).TextColor(ink3)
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
func (m *NowPlaying) ControlButton(c *ui.Context, key string, icon *ui.SVG, label string, command platform.NowPlayingCommand, size, glyph float32) {
	m.controlButton(c, key, icon, label, command, size, glyph)
}

func (m *NowPlaying) controlButton(c *ui.Context, key string, icon *ui.SVG, label string, command platform.NowPlayingCommand, size, glyph float32) {
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Center().Radius(size / 2).Label(label)
	var bg ui.Color
	active := false
	switch {
	case b.Pressed():
		bg, active = fill3, true
	case b.Hovered():
		bg, active = fill2, true
	}
	bgSize := max(size, glyph+8)
	if active && bgSize <= size {
		b.Background(bg)
	}
	b.HandleInput(func(ev ui.InputEvent) bool {
		// Claim the button's own pointer events: a card-level
		// HandleInput (tools page's press/reorder) would otherwise be
		// the innermost handler and swallow the press, so Clicked
		// would never fire. Keys stay free for ButtonBase's own
		// Enter/Space activation.
		return ev.Button == 0 && ev.Kind >= ui.InputPointerDown && ev.Kind <= ui.InputPointerMove
	})
	b.Children(func() {
		if active && bgSize > size {
			off := (size - bgSize) / 2
			ui.Box(c.Key(key+"-bg")).Absolute().Left(off).Top(off).
				Size(bgSize, bgSize).Radius(bgSize / 2).Background(bg).
				Center().Children(func() {
				ui.Icon(c, icon).Size(glyph, glyph).TextColor(ink)
			})
			return
		}
		ui.Icon(c, icon).Size(glyph, glyph).TextColor(ink)
	})
	if b.Clicked() {
		m.Send(command)
	}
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
func (m *NowPlaying) TallCard(c *ui.Context, card ui.Element, surf Surface) {
	st, ok := m.Track()
	if !ok {
		card.Center().Gap(6).Children(func() {
			ui.Icon(c, musicSymbol).Size(24, 24).TextColor(ink3)
			m.host.PanelLabel(c, nil, l10n.Loc(c).NowPlaying(), 12, 600).TextColor(ink3)
		})
		return
	}
	if surf == SurfaceDesktop {
		m.wideCard(c, card, st)
		return
	}
	// The editing chrome sits in the card's corners: the ⊖ badge at 2,2
	// and the size handle at the bottom right. The player keeps clear of
	// both, or the badge would sit on the cover and the handle on the
	// speaker.
	const padTop, padRight, padBottom, padLeft = 10, 12, 10, 12
	if surf == SurfaceEdit {
		card.Padding(22, 20, 14, 20)
	} else {
		card.Padding(padTop, padRight, padBottom, padLeft)
	}
	card.Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c.Key("tc-np-top")).AlignItems(ui.Center).Gap(9).FillWidth().Children(func() {
			m.coverArt(c, "tc-np-art", 44, 10)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.Center).Children(func() {
				ui.Text(c, st.Title).SingleLine().FontSize(12.5).FontWeight(600).TextColor(ink)
				if meta := m.cardMeta(st); meta != "" {
					ui.Text(c, meta).SingleLine().FontSize(10.5).TextColor(ink3)
				}
			})
			m.cards.EqBars(c, "tc-np-eq", st.Playing, 4, 12)
		})
		m.tallBars(c, st, 18)
	})
}

// wideCard is the same player in the pinned window: the cover and its two
// lines on the left, the seek / transport / volume column beside them, in
// the 84pt the pin gives every card.
func (m *NowPlaying) wideCard(c *ui.Context, card ui.Element, st platform.NowPlayingState) {
	card.Padding(8, 10, 8, 10).Justify(ui.Center).Children(func() {
		ui.Row(c.Key("tc-np-wide")).AlignItems(ui.Center).Gap(8).FillWidth().Children(func() {
			m.coverArt(c, "tc-np-w-art", 40, 9)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.Center).Children(func() {
				// The pin's window is the width the 2 × 1 card uses, so its
				// two lines keep that card's sizes: 12.5 would push 「歌手 ·
				// 应用」 into an ellipsis.
				ui.Text(c, st.Title).SingleLine().FontSize(12).FontWeight(600).TextColor(ink)
				if meta := m.cardMeta(st); meta != "" {
					ui.Text(c, meta).SingleLine().FontSize(10).TextColor(ink3)
				}
			})
			// 98pt of column keeps the two clocks and the transport, and
			// leaves the two lines the 104pt 「歌手 · 应用」 needs.
			ui.Column(c.Key("tc-np-w-bars")).Width(98).Gap(6).Children(func() {
				m.tallBars(c, st, 8)
			})
		})
	})
}

// tallBars draws the player's three control rows — the progress row with its
// two clocks, the transport and the volume row — which the 2 × 2 card stacks
// and the pinned window's column holds. ctrlGap is the transport's spacing,
// tighter in the pin's column.
func (m *NowPlaying) tallBars(c *ui.Context, st platform.NowPlayingState, ctrlGap float32) {
	now := c.Now()
	dur := st.Duration
	pos := st.Position(now)
	if dur > 0 {
		pos = min(max(pos, 0), dur)
	}
	frac := float32(0)
	if dur > 0 {
		frac = float32(pos / dur)
	}
	seekFrac, seekDrag := m.music.SeekDrag()
	if seekDrag && dur > 0 {
		frac = seekFrac
		pos = float64(frac) * dur
	}
	if !st.HasClock() && !seekDrag {
		ui.Box(c.Key("tc-np-track")).Height(12).FillWidth()
	} else {
		ui.Row(c.Key("tc-np-track")).AlignItems(ui.Center).Gap(6).FillWidth().Children(func() {
			rem := float64(0)
			if dur > 0 {
				rem = max(0, dur-pos)
			}
			// The labels are as wide as their own text at this font: a fixed
			// width would cut -10:00 and 1:02:03.
			nowLabel, remLabel := FormatClock(pos), "-"+FormatClock(rem)
			nw, rw := ClockLabelW(c, nowLabel, 9.5), ClockLabelW(c, remLabel, 9.5)
			m.host.PanelLabel(c, nil, nowLabel, 9.5, 500).TextColor(ink3).Width(nw)
			m.music.SeekRail(c, "tc-np-progress", frac, dur, 12, 4).Grow(1).MinWidth(0)
			m.host.PanelLabel(c, nil, remLabel, 9.5, 500).TextColor(ink3).Width(rw)
		})
	}
	ui.Row(c.Key("tc-np-ctl-tall")).Justify(ui.Center).AlignItems(ui.Center).Gap(ctrlGap).FillWidth().Children(func() {
		m.controlButton(c, "tc-np-prev", prevFill, l10n.Loc(c).PreviousTrack(), platform.NPPrevious, 26, 15)
		m.controlButton(c, "tc-np-toggle", toggleSymbol(st.Playing), playPauseText(l10n.Loc(c), st.Playing), platform.NPPlayPause, 30, 19)
		m.controlButton(c, "tc-np-next", nextFill, l10n.Loc(c).NextTrack(), platform.NPNext, 26, 15)
	})
	m.music.VolumeRow(c, "tc-np-vol", 12, 6)
}

// Card is the 正在播放 widget. The 2 × 1 form is the cover, the title and
// meta, and the transport. The 1 × 1 form is the 32pt cover at the top left,
// the beat bars at the top right, the song title at the bottom left.
func (m *NowPlaying) Card(c *ui.Context, card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		st, ok := m.Track()
		if !ok {
			m.emptyCard(c, card, w, span)
			return
		}
		if span == 1 {
			ui.Box(c.Key("tc-np-art-box")).Absolute().Left(CardPad).Top(CardPad).Size(32, 32).Children(func() {
				m.coverArt(c, "tc-np-art", 32, 8)
			})
			m.cards.EqBars(c, "tc-np-eq", st.Playing, 3, 10).Absolute().Right(CardPad).Top(12)
			textfit.FitText(c, st.Title, 11.5, 600, w-2*CardPad).TextColor(ink).
				Absolute().Left(CardPad).Bottom(CardPad)
			return
		}
		card.Padding(0, 12, 0, 12).Justify(ui.Center).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).FillWidth().Children(func() {
				m.coverArt(c, "tc-np-art", 52, 10)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.Center).Children(func() {
					ui.Text(c, st.Title).SingleLine().FontSize(12).FontWeight(600).TextColor(ink)
					if meta := m.cardMeta(st); meta != "" {
						ui.Text(c, meta).SingleLine().FontSize(10).TextColor(ink3)
					}
				})
				ui.Row(c.Key("tc-np-ctl")).Gap(10).AlignItems(ui.Center).Children(func() {
					m.controlButton(c, "tc-np-prev", prevFill, l10n.Loc(c).PreviousTrack(), platform.NPPrevious, 15, 15)
					m.controlButton(c, "tc-np-toggle", toggleSymbol(st.Playing), playPauseText(l10n.Loc(c), st.Playing), platform.NPPlayPause, 15, 15)
					m.controlButton(c, "tc-np-next", nextFill, l10n.Loc(c).NextTrack(), platform.NPNext, 15, 15)
				})
			})
		})
	})
}

// emptyCard is the music card before any track: the skeleton's glyph and
// name.
func (m *NowPlaying) emptyCard(c *ui.Context, card ui.Element, w float32, span int) {
	card.Children(func() {
		if span == 1 {
			m.cards.GlyphLead(c, card, "np-lead", musicSymbol, 20, 20, ink3).Absolute().Left(CardPad).Top(CardPad)
			textfit.FitText(c, l10n.Loc(c).NowPlaying(), 12, 600, w-2*CardPad).TextColor(ink2).
				Absolute().Left(CardPad).Bottom(CardPad)
			return
		}
		top := m.cards.Top(c, card, "np-top")
		top.Children(func() {
			m.cards.GlyphLead(c, card, "np-lead", musicSymbol, 20, 20, ink3)
			textfit.FitText(c, l10n.Loc(c).NowPlaying(), 12, 600, w-2*CardPad-27).TextColor(ink2)
		})
		foot := m.cards.Foot(c, card, "np-foot")
		foot.Children(func() {
			ui.Text(c, l10n.Loc(c).NothingPlaying()).SingleLine().FontSize(10).TextColor(ink3)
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
	m.artColor = ui.Color{}
}

// averageColor is the mean of the image's opaque pixels, premultiplied;
// a fully transparent image reports zero.
func averageColor(img image.Image) ui.Color {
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
		return ui.Color{}
	}
	return ui.Color{
		R: uint8(r / n >> 8),
		G: uint8(g / n >> 8),
		B: uint8(bl / n >> 8),
		A: 255,
	}
}

// The wing geometry the shell tests measure.
const (
	NPWingsPad = npWingsPad
	NPWingsArt = npWingsArt
	EqBars     = eqBars
	EqBarW     = eqBarW
	EqBarGap   = eqBarGap
)
