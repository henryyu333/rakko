package tools

// The shared card skeleton (design/explore/tools-v2.html §2): a status
// graphic at the top left, one hero value, and the actions on a 24pt
// bottom row. Every widget draws through these helpers so the four sizes
// keep the same margins, type sizes and state colours.
//
// The hero value rolls per digit: only the characters that changed move,
// a falling value brings the new digit down from above, a rising value
// lifts it from below. The design's 1.5pt motion blur is not drawn —
// mygo has no text blur; the digits cross-fade instead (see cardHero).

import (
	"math"
	"strconv"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/paint"
)

const (
	CardPad     = 10 // content inset, same as the design's 10
	CardRowH    = 28 // the header row (graphic, name, hero)
	CardCtrlH   = 24 // the action row
	CardHeroBig = 40 // 2 × 2 hero
	CardRadius  = 14
)

var (
	// CardWarnText is the warning tone on the 18% orange primary button
	// and on the finished hero (@warnText).
	CardWarnText = mygostyle.Hex("#FFB340")
	// CardAccentText is the hot action glyph's blue (@accText).
	CardAccentText = mygostyle.Hex("#4BA3FF")
	// CardHover is the card's hover fill (the design's white 8.5%).
	CardHover = mygostyle.RGBA(255, 255, 255, 0.085)
	// CardWarn18 is the primary button's fill.
	CardWarn18 = warning.Alpha(0.18)
)

// Cards owns the hero values' roll state for one shell: the panel card and
// its desktop pin keep separate animations through the keys their surfaces
// pass.
type Cards struct {
	rolls map[string]*cardRoll
	feet  map[string]Phase
}

// Phase is the five-state vocabulary of the cards (v2 §2): idle,
// running, paused, finished and switched off. Widgets without a clock
// use Idle.
type Phase int

const (
	Idle Phase = iota
	Running
	Paused
	Done
	Off
)

// cardLeadColor is the state graphic's colour: orange while running or
// finished, the dimmed ink otherwise.
func leadColor(phase Phase) mygostyle.Color {
	switch phase {
	case Running, Done:
		return warning
	}
	return ink2
}

// cardHeroColor follows the design's state colours: the restful value is
// ink2, a running one is ink, a finished one the warning tone, and a
// switched-off one ink3.
func HeroColor(phase Phase) mygostyle.Color {
	switch phase {
	case Running:
		return ink
	case Done:
		return CardWarnText
	case Off:
		return ink3
	}
	return ink2 // idle and paused
}

// cardRingAlpha is how present the progress arc is: hidden at rest and
// when switched off, 45% while paused, full while running.
func ringAlpha(phase Phase) float32 {
	switch phase {
	case Running, Done:
		return 1
	case Paused:
		return 0.45
	}
	return 0
}

// cardTimerPhase maps the countdown's state.
func cardTimerPhase(m *Clock) Phase {
	if m == nil {
		return Idle
	}
	switch m.phase {
	case TimerRunning:
		return Running
	case TimerPaused:
		return Paused
	case TimerDone:
		return Done
	}
	return Idle
}

// cardWatchPhase maps the stopwatch's state: no run and no elapsed time
// is idle, the frozen elapsed time is paused.
func cardWatchPhase(m *Clock) Phase {
	if m == nil {
		return Idle
	}
	switch {
	case m.watchRun:
		return Running
	case m.watchElapsed > 0:
		return Paused
	}
	return Idle
}

// cardAwakePhase maps the keep-awake widget.
func cardAwakePhase(m *Awake) Phase {
	if m == nil || !m.Active() {
		return Off
	}
	return Running
}

// cardTop is the header row: 10pt in from the card's edges, 28 high.
func (s *Cards) Top(card ui.Element, key string) ui.Element {
	return ui.Row().Key(key).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(CardPad), mygostyle.Right(CardPad), mygostyle.Top(CardPad), mygostyle.Height(CardRowH), mygostyle.Align(mygostyle.Center), mygostyle.Gap(7))
}

// cardFoot is the action row: 10pt up from the bottom, 24 high.
func (s *Cards) Foot(card ui.Element, key string) ui.Element {
	return ui.Row().Key(key).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Left(CardPad), mygostyle.Right(CardPad), mygostyle.Bottom(CardPad), mygostyle.Height(CardCtrlH), mygostyle.Align(mygostyle.Center), mygostyle.Gap(5))
}

// cardTR is the 1-column control slot at the top right: 8 / 8.
func (s *Cards) TR(card ui.Element, key string) ui.Element {
	return ui.Row().Key(key).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(8), mygostyle.Top(8), mygostyle.Height(22), mygostyle.Gap(4), mygostyle.Align(mygostyle.Center))
}

// cardRingLead draws the status graphic inside a progress ring: a fill3
// track, the warning arc and the glyph. size is 24 in the two-column
// cards and 22 in the 1 × 1 ones; stroke 2.4 and glyph 12 throughout
// (v2 §2).
func (s *Cards) RingLead(card ui.Element, key string, size, frac float32, phase Phase, glyph *ui.SVG) ui.Element {
	box := ui.Box().Key(key).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	alpha := ringAlpha(phase)
	shownFrac := frac
	col := leadColor(phase)
	if !reduceMotion() {
		fa := ui.AnimateTo(func() float32 { return alpha }, ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut})
		ff := ui.AnimateTo(func() float32 { return frac }, ui.Animation{Duration: 450 * time.Millisecond, Ease: ui.Linear})
		fc := ui.AnimateColorTo(func() mygostyle.Color { return col }, ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut})
		ui.Watch(func() float32 { return fa.Get() + ff.Get() }, func(_, _ float32) { box.Repaint() })
		col = fc.Target()
		ui.Watch(func() mygostyle.Color { return fc.Get() }, func(_, _ mygostyle.Color) { box.Repaint() })
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := size/2 - 1.2 // the 2.4pt stroke centred on the radius
		var track ui.Path
		track.Circle(cx, cy, rad)
		p.StrokePath(&track, 2.4, fill3)
		if alpha > 0.01 {
			paint.ArcAt(p, cx, cy, rad, 0.75, shownFrac, 2.4, warning.Alpha(alpha))
		}
	})
	box.Children(func() {
		ui.Icon(glyph).Style(mygostyle.Width(12), mygostyle.Height(12), mygostyle.TextColor(col))
	})
	if !reduceMotion() {
		// The arc is painted, not styled, so the animated values schedule
		// a repaint while they move; the target values above settle at once
		// for the default card and the watched values follow changes.
		ui.Watch(func() float32 { return 0 }, func(_, _ float32) {})
	}
	return box
}

// cardGlyphLead draws a state graphic without a ring (finished cards and
// action cards). size and glyph size differ per card, so the caller
// decides them.
func (s *Cards) GlyphLead(card ui.Element, key string, glyph *ui.SVG, size, glyphSize float32, col mygostyle.Color) ui.Element {
	box := ui.Box().Key(key).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	box.Children(func() {
		ui.Icon(glyph).Style(mygostyle.Width(glyphSize), mygostyle.Height(glyphSize), mygostyle.TextColor(col))
	})
	return box
}

// cardSwingingGlyph is the finished countdown's hourglass: ±14° every
// 900 ms (v2 §7), still under Reduce Motion.
func (s *Cards) SwingingGlyph(card ui.Element, key string, glyph *ui.SVG, size float32) ui.Element {
	box := ui.Box().Key(key).Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	var swing *ui.Animated
	if !reduceMotion() {
		swing = ui.Loop(900*time.Millisecond, ui.Linear)
	}
	box.Children(func() {
		icon := ui.Icon(glyph).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.TextColor(warning))
		if swing != nil {
			icon.Style(
				mygostyle.Origin(0.5, 0.12),
				mygostyle.Rotate(func() float32 {
					return float32(14 * math.Sin(2*math.Pi*float64(swing.Get())))
				}),
			)
		}
	})
	return box
}

// ButtonStyle is the three button fills of the design: the warning
// primary, the neutral secondary and the solid warning stop.
type ButtonStyle int

const (
	ButtonPrimary ButtonStyle = iota
	ButtonSecondary
	ButtonSolid
)

func buttonColors(style ButtonStyle) (bg, fg mygostyle.Color) {
	switch style {
	case ButtonPrimary:
		return CardWarn18, CardWarnText
	case ButtonSolid:
		return warning, timerStopInk
	}
	return fill2, ink
}

// cardPill is a 24pt capsule button: 11.5 semibold, 12pt side padding.
// grow lets the stop button fill the row. icon, when set, draws the
// button's leading glyph in the button's own ink.
func (s *Cards) Pill(key string, label string, icon func(fg mygostyle.Color), style ButtonStyle, grow bool) ui.Element {
	bg, fg := buttonColors(style)
	left := float32(10)
	if icon != nil {
		left = 8
	}
	attrs := []mygostyle.Attr{mygostyle.Height(CardCtrlH), mygostyle.Radius(CardCtrlH / 2), mygostyle.Padding(0, 10, 0, left), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center), mygostyle.Background(bg), mygostyle.Pressed(mygostyle.Scale(0.94))}
	if grow {
		attrs = append(attrs, mygostyle.Grow(1))
	}
	b := ui.Row().Key(key).Style(attrs...).Label(label).Tooltip(label)
	b.Children(func() {
		if icon != nil {
			icon(fg)
		}
		ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.FontSize(11.5), mygostyle.FontWeight(600), mygostyle.TextColor(fg))
	})
	return clockSwallow(b)
}

// cardRound is a circular button: 24pt in the action row, 22 in a 1 × 1
// card's corner.
func (s *Cards) Round(key string, size float32, style ButtonStyle, glyph *ui.SVG, glyphSize float32, label string) ui.Element {
	bg, fg := buttonColors(style)
	b := ui.Box().Key(key).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(bg), mygostyle.Pressed(mygostyle.Scale(0.9))).Label(label).Tooltip(label)
	b.Children(func() {
		ui.Icon(glyph).Style(mygostyle.Width(glyphSize), mygostyle.Height(glyphSize), mygostyle.TextColor(fg))
	})
	return clockSwallow(b)
}

// cardSwapRound is a 1 × 1 card's corner toggle: a 22pt warning circle
// whose ▶ and ❙❙ cross over in 160 ms.
func (s *Cards) SwapRound(card ui.Element, key string, playing bool, size float32, label string) ui.Element {
	b := ui.Box().Key(key).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(CardWarn18), mygostyle.Pressed(mygostyle.Scale(0.9))).Label(label).Tooltip(label)
	b.Children(func() {
		s.SwapIcon(card, key+"-icon", playing, 11, CardWarnText)
	})
	return clockSwallow(b)
}

// cardSwapIcon is the ▶ / ❙❙ pair: the two glyphs cross over in 160 ms by
// scaling and rotating, as the design's .icoswap. playing true shows the
// pause glyph.
func (s *Cards) SwapIcon(card ui.Element, key string, playing bool, glyph float32, col mygostyle.Color) ui.Element {
	target := float32(0)
	if playing {
		target = 1
	}
	k := target
	var anim *ui.Animated
	if !reduceMotion() {
		anim = ui.AnimateTo(func() float32 { return target }, ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
		k = anim.Target()
	}
	box := ui.Box().Key("swap-"+key).Style(mygostyle.Width(glyph+2), mygostyle.Height(glyph+2))
	box.Children(func() {
		play := ui.Icon(clockPlaySym).Style(mygostyle.Width(glyph), mygostyle.Height(glyph), mygostyle.TextColor(col), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(1), mygostyle.Top(1), mygostyle.Opacity(1-k), mygostyle.Scale(0.4+0.6*(1-k)), mygostyle.Rotate(60*k), mygostyle.Origin(0.5, 0.5))
		pause := ui.Icon(clockPauseSym).Style(mygostyle.Width(glyph), mygostyle.Height(glyph), mygostyle.TextColor(col), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(1), mygostyle.Top(1), mygostyle.Opacity(k), mygostyle.Scale(0.4+0.6*k), mygostyle.Rotate(-60*(1-k)), mygostyle.Origin(0.5, 0.5))
		_ = play
		_ = pause
	})
	if anim != nil {
		ui.Watch(func() float32 { return anim.Get() }, func(_, _ float32) { box.Repaint() })
	}
	return box
}

// cardCountBadge is the drag count: an 18pt accent capsule on the card's
// top right, replacing the old "N 张图片" subtitle.
func (s *Cards) CountBadge(key string, n int) ui.Element {
	b := ui.Row().Key(key).Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Right(7), mygostyle.Top(7), mygostyle.Height(18), mygostyle.MinWidth(18), mygostyle.Padding(0, 5, 0, 5), mygostyle.Radius(9), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(accent)).Label(strconv.Itoa(n))
	b.Children(func() {
		ui.Text(strconv.Itoa(n)).Style(mygostyle.SingleLine(true), mygostyle.FontSize(10.5), mygostyle.FontWeight(700), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(mygostyle.Hex("#FFFFFF")))
	})
	return b
}

// cardSpinner is the busy action graphic: the glyph shrinks to 14 inside
// a 1-second rotating accent arc (v2 §4 "正在转换").
func (s *Cards) Spinner(key string, glyph *ui.SVG) ui.Element {
	box := ui.Box().Key(key).Style(mygostyle.Width(24), mygostyle.Height(24), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	var spin *ui.Animated
	if !reduceMotion() {
		spin = ui.Loop(time.Second, ui.Linear)
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		k := float32(0)
		if spin != nil {
			k = spin.Peek()
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := float32(10.5)
		var arc ui.Path
		arc.Circle(cx, cy, rad).Trim(k, k+0.22)
		p.StrokePath(&arc, 2, accent)
		if spin != nil {
			p.RepaintNext()
		}
	})
	box.Children(func() {
		ui.Icon(glyph).Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(ink2))
	})
	return box
}

// cardEqBars is the small animated equalizer beside a track title: n
// bars of h height, moving only while the track plays (and never under
// Reduce Motion).
func (s *Cards) EqBars(key string, playing bool, n int, h float32) ui.Element {
	row := ui.Row().Key(key).Style(mygostyle.Height(h), mygostyle.Gap(2), mygostyle.Align(mygostyle.End))
	row.Children(func() {
		for i := range n {
			barAttrs := []mygostyle.Attr{mygostyle.Width(2.5), mygostyle.Radius(1), mygostyle.Background(ink2), mygostyle.AlignSelf(mygostyle.End)}
			barH := h * 0.35
			if playing && !reduceMotion() {
				ph := float64(float32(i) * 0.6)
				loop := ui.Loop(eqPeriods[i%len(eqPeriods)], ui.Bounce(ui.EaseInOut))
				barAttrs = append(barAttrs, mygostyle.Height(func() float32 {
					wave := math.Sin((ph + float64(loop.Get())) * math.Pi)
					return h * (0.25 + 0.75*float32(wave*wave))
				}))
			} else {
				if playing {
					barH = h * 0.6
				}
				barAttrs = append(barAttrs, mygostyle.Height(barH))
			}
			ui.Box().Key(i).Style(barAttrs...)
		}
	})
	return row
}

// cardRoll is one hero value's roll state: the text before the change,
// the text drawn now, when it changed and which way it moved.
type cardRoll struct {
	prev string
	text string
	at   time.Time
	dir  int
}

// cardRolls stores each hero's roll state on the rakko (main thread).
// The key carries the surface, so the panel card and its desktop pin do
// not share an animation.
func (s *Cards) rollsFor(key string) *cardRoll {
	if s.rolls == nil {
		s.rolls = map[string]*cardRoll{}
	}
	r := s.rolls[key]
	if r == nil {
		r = &cardRoll{}
		s.rolls[key] = r
	}
	return r
}

// cardRollDirection compares the numeric content of two readings: a
// smaller new value falls in from above, a larger one rises from below.
// Non-numeric or equal readings cross-fade instead.
func cardRollDirection(old, text string) int {
	a, okA := cardRollNumber(old)
	b, okB := cardRollNumber(text)
	if !okA || !okB || a == b {
		return 0
	}
	if b > a {
		return 1
	}
	return -1
}

// cardRollNumber reads the digits of a reading as one number ("1:02:03"
// → 10203), so the comparison ignores the punctuation.
func cardRollNumber(s string) (int, bool) {
	v, seen := 0, false
	for _, r := range s {
		if r < '0' || r > '9' {
			continue
		}
		v = v*10 + int(r-'0')
		seen = true
	}
	return v, seen
}

func cardDigitWidth(ch rune, size float32) float32 {
	l := ui.ShapeText(string(ch), mygostyle.Of(mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum")), 0)
	return l.Width
}

// Hero draws one hero value: 26pt when there is room, 22 for readings
// over five characters (both shrinking further to fit), with the design's
// per-digit roll. avail is the width the value may use. key must be
// unique to this card and surface.
func (s *Cards) Hero(card ui.Element, key, text string, base, small, avail float32, col mygostyle.Color, blink bool) ui.Element {
	c := ui.Current()
	size := base
	if len([]rune(text)) > 5 {
		size = small
	}
	size = clockReadingSize(text, avail, size)

	now := c.Now()
	state := s.rollsFor(key)
	if state.text != text {
		fresh := state.text == ""
		state.prev = state.text
		state.dir = cardRollDirection(state.text, text)
		state.at = now
		if fresh {
			state.at = now.Add(-time.Second)
		}
		state.text = text
	}
	rollDur := 280 * time.Millisecond
	if reduceMotion() || state.dir == 0 || len([]rune(state.prev)) != len([]rune(text)) {
		rollDur = 150 * time.Millisecond
	}
	elapsed := now.Sub(state.at)
	if elapsed < 0 {
		elapsed = 0
	}
	startP := float32(1)
	if rollDur > 0 && elapsed < rollDur {
		startP = float32(elapsed) / float32(rollDur)
	}
	activeRoll := startP < 1
	var progress *ui.Animated
	if activeRoll {
		remaining := time.Duration(float32(rollDur) * (1 - startP))
		if remaining <= 0 {
			remaining = time.Millisecond
		}
		progress = ui.Keyframes([]ui.Keyframe{
			{Value: startP},
			{At: remaining, Value: 1, Ease: ui.EaseOut},
		})
	}
	var blinkAnim *ui.Animated
	if blink && !reduceMotion() {
		blinkAnim = ui.Loop(1600*time.Millisecond, ui.Linear)
	}
	line := size * 1.1
	row := ui.Row().Key("hero-"+key).Style(mygostyle.Height(line), mygostyle.Align(mygostyle.Center), mygostyle.Gap(0)).Label(text)

	// A paused reading's colons blink on a 1.6 s step (v2 §2), unless the
	// desktop asks for less motion: the digits stay at full weight and only
	// the punctuation dims (0.9, or 0.25 while the blink is off).
	blinkOff := func() bool { return blinkAnim != nil && blinkAnim.Get() >= 0.5 }
	punctOpacity := func() float32 {
		if blinkOff() {
			return 0.25
		}
		return 0.9
	}
	canRoll := state.dir != 0 && state.prev != "" &&
		len([]rune(state.prev)) == len([]rune(text)) && !reduceMotion()
	buildPlain := func() {
		// The settled reading keeps one text node so the accessible string
		// and glyph shaping stay whole; runs split only where punctuation
		// needs a blink opacity of its own.
		nonDigit := false
		for _, ch := range text {
			if ch < '0' || ch > '9' {
				nonDigit = true
				break
			}
		}
		if !nonDigit {
			ui.Text(text).Style(mygostyle.SingleLine(true), mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col))
			return
		}
		ui.RichText(func() {
			runes := []rune(text)
			for i := 0; i < len(runes); {
				digit := runes[i] >= '0' && runes[i] <= '9'
				j := i + 1
				for j < len(runes) {
					d := runes[j] >= '0' && runes[j] <= '9'
					if d != digit {
						break
					}
					j++
				}
				run := ui.Text(string(runes[i:j]))
				if !digit {
					run.Style(mygostyle.Opacity(punctOpacity))
				}
				i = j
			}
		}).Style(mygostyle.SingleLine(true), mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col))
	}
	buildRolling := func(p float32) {
		eased := ui.EaseOut(p)
		prevRunes, newRunes := []rune(state.prev), []rune(text)
		for i, ch := range newRunes {
			c := ch
			digit := c >= '0' && c <= '9'
			w := cardDigitWidth(c, size)
			box := ui.Box().Key("d"+strconv.Itoa(i)).Style(mygostyle.Width(w), mygostyle.Height(line), mygostyle.Overflow(mygostyle.Clip))
			box.Children(func() {
				if canRoll && i < len(prevRunes) && prevRunes[i] != c {
					oldY, newY := float32(0), float32(0)
					if state.dir > 0 {
						newY = line * (1 - eased)
						oldY = -line * eased
					} else {
						newY = -line * (1 - eased)
						oldY = line * eased
					}
					ui.Text(string(prevRunes[i])).Style(mygostyle.SingleLine(true), mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col), mygostyle.Opacity(1-eased), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(oldY))
					ui.Text(string(c)).Style(mygostyle.SingleLine(true), mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col), mygostyle.Opacity(eased), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(newY))
					return
				}
				op := 0.3 + 0.7*eased
				if !digit {
					if blinkOff() {
						op *= 0.25
					} else {
						op *= 0.9
					}
				}
				ui.Text(string(c)).Style(mygostyle.SingleLine(true), mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.LineHeight(1), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col), mygostyle.Opacity(op), mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Top(0))
			})
		}
	}
	row.Children(func() {
		if progress == nil {
			buildPlain()
			return
		}
		ui.Dynamic(func() {
			p := progress.Get()
			if p >= 1 {
				buildPlain()
				return
			}
			buildRolling(p)
		})
	})
	return row
}

// Rail is a thin meter: a fill3 track and col's share from the left.
func Rail(key string, frac float32, col mygostyle.Color) ui.Element {
	box := ui.Box().Key(key).Style(mygostyle.Height(4), mygostyle.Radius(2))
	shown := frac
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillPath(paint.RoundPath(r.X, r.Y, r.W, r.H, 2), fill3)
		if shown > 0 {
			p.FillPath(paint.RoundPath(r.X, r.Y, max(2, r.W*min(shown, 1)), r.H, 2), col)
		}
	})
	return box
}

// cardTicks is the 2 × 2 keep-awake scale: 24 thin bars, the first lit
// ones at 18pt in the warning tone.
func (s *Cards) Ticks(key string, frac float32) ui.Element {
	row := ui.Row().Key(key).Style(mygostyle.Height(22), mygostyle.Gap(2), mygostyle.Align(mygostyle.End), mygostyle.Width(mygostyle.Fill))
	lit := int(math.Round(float64(min(max(frac, 0), 1)) * 24))
	row.Children(func() {
		for i := range 24 {
			h := float32(12)
			col := fill3
			if i < lit {
				h, col = 18, warning
			}
			ui.Box().Key(i).Style(mygostyle.Grow(1), mygostyle.Height(h), mygostyle.Radius(1.5), mygostyle.Background(col))
		}
	})
	return row
}

// cardChip is one small choice chip (timer presets, awake durations):
// 22 high, radius 7, the selected one in its accent.
func (s *Cards) Chip(key, label string, on bool, warm bool) ui.Element {
	chip := ui.Row().Key(key).Style(mygostyle.Height(22), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Radius(7), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Label(label)
	fg := ink2
	switch {
	case on && warm:
		chip.Style(mygostyle.Background(CardWarn18))
		fg = CardWarnText
	case on:
		chip.Style(mygostyle.Background(accent))
		fg = ink
	default:
		chip.Style(mygostyle.Background(fill1))
	}
	chip.Style(mygostyle.Pressed(mygostyle.Scale(0.92)))
	chip.Children(func() {
		ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.FontSize(10.5), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(fg))
	})
	return clockSwallow(chip)
}

// cardFootIn fades a freshly rebuilt action row in and lifts it 6pt over
// 240 ms when the card's state changes (v2 §7). The phase index is kept
// for the card's own state; a row first seen starts at its target, so it
// draws without an intro; a phase change moves the value from the old
// index and the distance is the row's offset and transparency. Reduce
// Motion only swaps the row.
func (s *Cards) FootIn(card ui.Element, key string, phase Phase, row ui.Element) {
	_ = card
	if reduceMotion() {
		if s.feet != nil {
			s.feet[key] = phase
		}
		return
	}
	if s.feet == nil {
		s.feet = map[string]Phase{}
	}
	prev, seen := s.feet[key]
	s.feet[key] = phase
	if !seen || prev == phase {
		return
	}
	// The row is newly made inside the card's tick-driven branch; run its
	// 240 ms fade/lift locally because its fresh parent cannot inherit an
	// engine Enter transition.
	a := ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}
	k := ui.NewAnimated(0, a)
	k.Animate(1, a)
	row.Style(
		mygostyle.Opacity(func() float32 { return k.Get() }),
		mygostyle.Y(func() float32 { return 6 * (1 - k.Get()) }),
	)
}
