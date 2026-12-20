package tools

// Drawing for the clock: the two tool cards, the band chips, the closed
// notch's countdown wings and its unanswered 时间到 card. Sizes and
// colours follow design/explore/clock-v1.html; the shell itself grows
// around this content in panel.go and notch.go.

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/textfit"
	"rakko/locales"
)

const (
	// timerRing is the progress ring's thickness in the chip (13) and the
	// wings (18).
	timerRingChip = 2
	timerRingWing = 2.4
	// timerAlertH is the alert line below the notch band.
	timerAlertH = 46
	// timerIslandAlertW is the island alert's whole capsule.
	timerIslandAlertW = 340
	timerIslandAlertH = 52
	// timerSwingPeriod and timerSwingDeg are the ringing hourglass: ±14°
	// every 0.9 s.
	timerSwingPeriod = 900 * time.Millisecond
	timerSwingDeg    = 14
)

var (
	timerStopInk = ui.Hex("#140D02")

	timerGlyph = symbol(`<path d="M7 3.5h10M7 20.5h10"/><path d="M8.5 3.5V6c0 2.3 1.6 3.9 3.5 6 1.9-2.1 3.5-3.7 3.5-6V3.5M8.5 20.5V18c0-2.3 1.6-3.9 3.5-6 1.9 2.1 3.5 3.7 3.5 6v2.5"/>`)
	watchGlyph = symbol(`<circle cx="12" cy="13.5" r="7"/><path d="M12 13.5V10M10 3.5h4M12 3.5v3M17.6 7.4 19 6"/>`)

	clockPlaySym  = fillSymbol(`<path d="M7.5 4.8v14.4L19.2 12z"/>`)
	clockPauseSym = fillSymbol(`<rect x="6.2" y="4.8" width="4" height="14.4" rx="1.2"/><rect x="13.8" y="4.8" width="4" height="14.4" rx="1.2"/>`)
	clockResetSym = symbol(`<path d="M5.2 12.5A6.8 6.8 0 1 0 7.4 7"/><path d="M5 4.2V8h3.8"/>`)
	clockStopSym  = fillSymbol(`<rect x="6" y="6" width="12" height="12" rx="2.5"/>`)
	clockCloseSym = symbol(`<path d="M7.5 7.5l9 9M16.5 7.5l-9 9"/>`)
)

// timerPresets are the 2 × 1 card's minute choices.
var timerPresets = []int{1, 3, 5, 10, 15, 30, 60}

// clockReadingSize is the largest 600-weight tabular size whose reading
// fits avail: short readings keep base, long ones shrink a point at a time
// instead of taking an ellipsis. The card's buttons keep their fixed sizes
// because the reading gives up width first.
func clockReadingSize(c *ui.Context, text string, avail, base float32) float32 {
	if avail <= 0 {
		return base
	}
	size := base
	for ; size > 12; size-- {
		w, _ := c.MeasureText(0, ui.Span{Text: text, Size: size, Weight: 600, Features: "tnum"})
		if w <= avail {
			return size
		}
	}
	return size
}

// clockSwallow makes an element the press target of its own control: it
// keeps the down and the moves from starting a card press behind it, and
// leaves the release to Clicked, as the chips do.
func clockSwallow(el ui.Element) ui.Element {
	el.HandleInput(func(ev ui.InputEvent) bool {
		return ev.Button == 0 && ev.Kind >= ui.InputPointerDown && ev.Kind <= ui.InputPointerMove
	})
	return el
}

// clockRing is a progress ring: a fill3 track and col's share from 12
// o'clock, clockwise.
func clockRing(c *ui.Context, key string, size, stroke, frac float32, col, track ui.Color) ui.Element {
	box := ui.Box(c.Key(key)).Size(size, size)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		rad := size/2 - stroke/2
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		var tr ui.Path
		tr.Circle(cx, cy, rad)
		p.StrokePath(&tr, stroke, track)
		paint.ArcAt(p, cx, cy, rad, 0.75, frac, stroke, col)
	})
	return box
}

// cardTimerFrac is the countdown ring's share, quantized to the reading's
// seconds so the 450 ms linear advance plays once per second with the
// digits, as the design has it.
func cardTimerFrac(m *Clock, now time.Time) float32 {
	if m == nil || m.dur <= 0 {
		return 0
	}
	rem := m.timerRemainAt(now)
	secs := int64(math.Ceil(rem.Seconds()))
	return min(max(float32(secs)/float32(m.dur.Seconds()), 0), 1)
}

// cardWatchFrac is the stopwatch ring's minute share, quantized to whole
// seconds.
func cardWatchFrac(elapsed time.Duration) float32 {
	secs := int64(elapsed / time.Second)
	return float32(secs%60) / 60
}

// toolTimerBody draws the countdown card (v2 §2–3, v3 §5). The 2 × 1
// form: the ring and name on the header, the reading on its right, and
// the action row below. Idle shows the minute presets and a ▶; choosing
// a preset only selects it (accent chip, the reading rolls to it), and ▶
// starts. The 1 × 1 form keeps the last chosen length and puts ▶ in the
// corner.
func (f *Feature) TimerCard(c *ui.Context, card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		m := f.clock
		l := l10n.Loc(c)
		now := time.Now()
		if m != nil {
			now = m.Now()
		}
		if span == 1 {
			f.toolTimerNarrow(c, card, w, m, surf, now, l)
			return
		}
		if m != nil && m.edit != nil {
			f.timerEditCard(c, card, m, surf)
			return
		}
		phase := cardTimerPhase(m)
		frac := float32(1)
		text := clockText(timerDefaultDur)
		if m != nil {
			frac = cardTimerFrac(m, now)
			text = clockTextCeil(m.timerRemainAt(now))
		}
		top := f.cards.Top(c, card, "timer-top")
		top.Children(func() {
			if phase == Done {
				f.cards.SwingingGlyph(c, card, "timer-lead", timerGlyph, 18)
			} else {
				f.cards.RingLead(c, card, "timer-lead", 24, frac, phase, timerGlyph)
			}
			textfit.FitText(c, l.CardTimer(), 12, 600, 42).TextColor(ink2)
			ui.Box(c).Grow(1)
			f.cards.Hero(c, card, "timer-hero", text, 26, 22, w-2*CardPad-24-7-42-7,
				HeroColor(phase), phase == Paused)
		})
		foot := f.cards.Foot(c, card, "timer-foot")
		foot.Children(func() {
			switch phase {
			case Idle:
				chips := ui.Row(c.Key("timer-presets")).Grow(1).Gap(3).AlignItems(ui.Center)
				chips.Children(func() {
					for _, minutes := range timerPresets {
						d := time.Duration(minutes) * time.Minute
						on := m != nil && m.dur == d
						chip := f.cards.Chip(c, "timer-p"+strconv.Itoa(minutes),
							strconv.Itoa(minutes), on, false)
						if chip.Clicked() && m != nil {
							if m.edit != nil {
								m.EndEdit()
								f.host.LeaveFocusMode()
							}
							m.dur = d
							m.refresh()
						}
					}
				})
				start := f.cards.Round(c, "timer-start", CardCtrlH, ButtonPrimary,
					clockPlaySym, 12, l.TimerStart())
				if start.Clicked() && m != nil {
					m.startTimer(m.Now(), m.dur)
				}
			case Done:
				stop := f.cards.Pill(c, "timer-stop", l.TimerStop(), func(fg ui.Color) {
					ui.Icon(c, clockStopSym).Size(11, 11).TextColor(fg)
				}, ButtonSolid, true)
				if stop.Clicked() && m != nil {
					m.stopTimer(m.Now())
				}
				plus := f.cards.Pill(c, "timer-plus", l.TimerPlusOne(), nil, ButtonSecondary, false)
				if plus.Clicked() && m != nil {
					m.addMinute(m.Now())
				}
			default:
				resume := phase == Paused
				label := l.TimerPause()
				if resume {
					label = l.TimerResume()
				}
				toggle := f.cards.Pill(c, "timer-toggle", label, func(fg ui.Color) {
					f.cards.SwapIcon(c, card, "timer-swap", !resume, 12, fg)
				}, ButtonPrimary, false)
				if toggle.Clicked() && m != nil {
					if resume {
						m.resumeTimer(m.Now())
					} else {
						m.pauseTimer(m.Now())
					}
				}
				plus := f.cards.Pill(c, "timer-plus", l.TimerPlusOne(), nil, ButtonSecondary, false)
				if plus.Clicked() && m != nil {
					m.addMinute(m.Now())
				}
				ui.Box(c).Grow(1)
				cancel := f.cards.Round(c, "timer-cancel", CardCtrlH, ButtonSecondary,
					clockCloseSym, 12, l.TimerCancel())
				if cancel.Clicked() && m != nil {
					m.stopTimer(m.Now())
				}
			}
			f.cards.FootIn(c, card, "timer", phase, foot)
		})

	})
}

// timerEditRow is the three-field custom length editor.
func (f *Feature) timerEditRow(c *ui.Context, m *Clock) {
	e := m.edit
	l := l10n.Loc(c)
	row := ui.Row(c.Key("timer-segs")).Height(30).AlignItems(ui.Center)
	row.Children(func() {
		for i := range 3 {
			if i > 0 {
				ui.Text(c, ":").FontSize(26).FontWeight(600).FontFeatures("tnum").TextColor(ink3)
			}
			seg := ui.Box(c.Key("timer-seg-" + strconv.Itoa(i))).Height(30).Width(33).
				Radius(6).Center()
			focused := e.field == i
			if focused {
				seg.Background(accent24)
				seg.Draw(func(p *ui.Painter, r ui.Rect) {
					p.FillPath(paint.RoundPath(r.X, r.Y+r.H-2, r.W, 2, 1), accent)
				})
			} else {
				seg.Background(fill2)
			}
			seg.Children(func() {
				if focused {
					in := ui.TextInputBase(c.Key("timer-edit"), &e.raw).Width(33).Height(30).
						FontSize(24).FontWeight(600).FontFeatures("tnum").
						TextColor(ink).TextAlign(ui.Center).Label(l.TimerCustomLabel())
					in.Focus()
					if e.fresh {
						in.SetTextSelection(0, len(e.raw))
						e.fresh = false
					}
					in.OnChange(func() {
						e.typeDigits()
						m.refresh()
					})
					in.OnTextKey(func(k ui.TextKey) bool {
						switch k.Key {
						case ui.KeyUp:
							e.nudge(1)
						case ui.KeyDown:
							e.nudge(-1)
						case ui.KeyLeft:
							e.moveField(-1)
						case ui.KeyRight:
							e.moveField(1)
						case ui.KeyTab:
							e.moveField(1)
						case ui.KeyEnter:
							if d := e.value(); d > 0 {
								m.startTimer(m.Now(), d)
								f.host.LeaveFocusMode()
							}
						case ui.KeyEscape:
							m.EndEdit()
							f.host.LeaveFocusMode()
						default:
							return false
						}
						m.refresh()
						return true
					})
				} else {
					ui.Text(c, timerEditDigits(e, i)).SingleLine().FontSize(24).
						FontWeight(600).FontFeatures("tnum").TextColor(ink)
				}
			})
			if !focused {
				clockSwallow(seg)
				if seg.Clicked() {
					e.field = i
					e.raw, e.fresh = e.text(), true
					m.refresh()
				}
			}
		}
	})
	row.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DY == 0 {
			return false
		}
		if ev.DY > 0 {
			e.nudge(-1)
		} else {
			e.nudge(1)
		}
		m.refresh()
		return true
	})
}

// timerEditDigits is one segment's text: the digits typed so far, or the
// field's value padded to two.
func timerEditDigits(e *timerEdit, i int) string {
	if e.field == i && e.raw != "" {
		return e.raw
	}
	switch i {
	case 0:
		return pad2(e.h)
	case 1:
		return pad2(e.m)
	}
	return pad2(e.s)
}

func pad2(v int) string {
	if v < 10 {
		return "0" + strconv.Itoa(v)
	}
	return strconv.Itoa(v)
}

// timerEditCard puts the three-field custom length editor in the 2 × 1
// card: the reading itself was the way in (v3 §5).
func (f *Feature) timerEditCard(c *ui.Context, card ui.Element, m *Clock, surf Surface) {
	card.Children(func() {
		e := m.edit
		l := l10n.Loc(c)
		// The top row keeps the skeleton: the countdown's glyph, then the
		// three editable fields (v3 §5 keeps the old editor inside the new
		// card).
		f.cards.GlyphLead(c, card, "timer-edit-lead", timerGlyph, 16, 16, ink2).
			Absolute().Left(CardPad).Top(12)
		box := ui.Box(c.Key("timer-edit")).Absolute().Left(CardPad + 22).Right(CardPad).
			Top(8).Height(34)
		box.Children(func() {
			f.timerEditRow(c, m)
		})
		// The action row stays the idle card's: the presets select a
		// length into the editor and the warning play starts the typed
		// one. Before this, the edit state had no way to start with the
		// mouse at all.
		foot := f.cards.Foot(c, card, "timer-edit-foot")
		foot.Children(func() {
			chips := ui.Row(c.Key("timer-edit-presets")).Grow(1).Gap(3).AlignItems(ui.Center)
			chips.Children(func() {
				cur := e.value()
				for _, minutes := range timerPresets {
					d := time.Duration(minutes) * time.Minute
					chip := f.cards.Chip(c, "timer-p"+strconv.Itoa(minutes),
						strconv.Itoa(minutes), cur == d, false)
					if chip.Clicked() {
						e.h = int(d / time.Hour)
						e.m = int(d % time.Hour / time.Minute)
						e.s = int(d % time.Minute / time.Second)
						e.raw, e.fresh = e.text(), false
						m.refresh()
					}
				}
			})
			start := f.cards.Round(c, "timer-edit-start", CardCtrlH, ButtonPrimary,
				clockPlaySym, 12, l.TimerStart())
			if start.Clicked() {
				if d := e.value(); d > 0 {
					m.startTimer(m.Now(), d)
					f.host.LeaveFocusMode()
				}
			}
		})
	})
}

// addMinute extends the countdown by one minute; a finished alarm goes
// back to running (v2 §3's +1 分钟).
func (m *Clock) addMinute(now time.Time) {
	switch m.phase {
	case TimerRunning, TimerPaused:
		remain := m.timerRemainAt(now) + time.Minute
		if m.phase == TimerPaused {
			m.remain = remain
		} else {
			m.end = now.Add(remain)
		}
		m.dur = max(m.dur, remain)
		m.refresh()
	case TimerDone:
		m.stopAlert()
		m.phase = TimerRunning
		m.end = now.Add(time.Minute)
		m.dur = max(m.dur, time.Minute)
		m.refresh()
	}
}

// toolTimerNarrow is the 1 × 1 countdown: the 22pt ring at the top left,
// the value at the bottom left and one ▶/❙❙/stop button in the corner.
// Idle shows the last chosen length; the whole card starts it.
func (f *Feature) toolTimerNarrow(c *ui.Context, card ui.Element, w float32, m *Clock, surf Surface, now time.Time, l locales.Messages) {
	card.Children(func() {
		phase := cardTimerPhase(m)
		frac := float32(0)
		text := clockText(timerDefaultDur)
		if m != nil {
			frac = cardTimerFrac(m, now)
			text = clockTextCeil(m.timerRemainAt(now))
			if phase == Idle {
				text = clockText(m.dur)
			}
		}
		if phase == Done {
			f.cards.SwingingGlyph(c, card, "timer-lead", timerGlyph, 18).
				Absolute().Left(CardPad).Top(CardPad)
		} else {
			f.cards.RingLead(c, card, "timer-lead", 22, frac, phase, timerGlyph).
				Absolute().Left(CardPad).Top(CardPad)
		}
		f.cards.Hero(c, card, "timer-hero", text, 22, 16, w-2*CardPad, HeroColor(phase),
			phase == Paused).Absolute().Left(CardPad).Bottom(CardPad)
		tr := f.cards.TR(c, card, "timer-11-ctl")
		tr.Children(func() {
			switch phase {
			case Idle:
				btn := f.cards.Round(c, "timer-11-start", 22, ButtonPrimary,
					clockPlaySym, 10, l.TimerStart())
				if btn.Clicked() && m != nil {
					m.startTimer(m.Now(), m.dur)
				}
			case Running:
				btn := f.cards.SwapRound(c, card, "timer-11-toggle", true, 22, l.TimerPause())
				if btn.Clicked() && m != nil {
					m.pauseTimer(m.Now())
				}
			case Paused:
				btn := f.cards.SwapRound(c, card, "timer-11-toggle", false, 22, l.TimerResume())
				if btn.Clicked() && m != nil {
					m.resumeTimer(m.Now())
				}
			case Done:
				btn := f.cards.Round(c, "timer-11-stop", 22, ButtonSolid,
					clockStopSym, 10, l.TimerStop())
				if btn.Clicked() && m != nil {
					m.stopTimer(m.Now())
				}
			}
		})

	})
}

// toolStopwatchBody draws the stopwatch card (v2 §3). The 2 × 1 form has
// the ring and name on the header and the transport in the action row;
// the 1 × 1 form puts pause / reset / play in the corner.
func (f *Feature) StopwatchCard(c *ui.Context, card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		m := f.clock
		l := l10n.Loc(c)
		now := time.Now()
		if m != nil {
			now = m.Now()
		}
		if span == 1 {
			f.toolStopwatchNarrow(c, card, w, m, surf, now, l)
			return
		}
		phase := cardWatchPhase(m)
		elapsed := time.Duration(0)
		if m != nil {
			elapsed = m.watchElapsedAt(now)
		}
		frac := cardWatchFrac(elapsed)
		text := clockText(elapsed)
		// The header was drawn for names as short as 42pt. A longer one,
		// as English's "Stopwatch", takes the width it measures with the
		// ellipsis SingleLine would keep for itself, and the reading takes
		// the rest: the row must not squeeze the name short beside a long
		// reading.
		name := l.CardStopwatch()
		nameW, _ := c.MeasureText(0, ui.Span{Text: name, Size: 12, Weight: 600})
		markW, _ := c.MeasureText(0, ui.Span{Text: "…", Size: 12, Weight: 600})
		nameSlot := max(float32(42), nameW+markW+0.5)
		top := f.cards.Top(c, card, "watch-top")
		top.Children(func() {
			f.cards.RingLead(c, card, "watch-lead", 24, frac, phase, watchGlyph)
			textfit.FitText(c, name, 12, 600, nameSlot).TextColor(ink2)
			ui.Box(c).Grow(1)
			f.cards.Hero(c, card, "watch-hero", text, 26, 22, w-2*CardPad-24-7-nameSlot-7,
				HeroColor(phase), phase == Paused)
		})
		foot := f.cards.Foot(c, card, "watch-foot")
		foot.Children(func() {
			switch phase {
			case Idle:
				start := f.cards.Pill(c, "watch-start", l.TimerStart(), func(fg ui.Color) {
					ui.Icon(c, clockPlaySym).Size(12, 12).TextColor(fg)
				}, ButtonPrimary, false)
				if start.Clicked() && m != nil {
					m.startWatch(m.Now())
				}
			case Running:
				pause := f.cards.Pill(c, "watch-pause", l.TimerPause(), func(fg ui.Color) {
					f.cards.SwapIcon(c, card, "watch-swap", true, 12, fg)
				}, ButtonPrimary, false)
				if pause.Clicked() && m != nil {
					m.pauseWatch(m.Now())
				}
			case Paused:
				play := f.cards.Pill(c, "watch-resume", l.TimerResume(), func(fg ui.Color) {
					f.cards.SwapIcon(c, card, "watch-swap", false, 12, fg)
				}, ButtonPrimary, false)
				if play.Clicked() && m != nil {
					m.resumeWatch(m.Now())
				}
				reset := f.cards.Pill(c, "watch-reset", l.StopwatchReset(), func(fg ui.Color) {
					ui.Icon(c, clockResetSym).Size(12, 12).TextColor(fg)
				}, ButtonSecondary, false)
				if reset.Clicked() && m != nil {
					m.resetWatch()
				}
			}
			f.cards.FootIn(c, card, "watch", phase, foot)
		})

	})
}

// toolStopwatchNarrow is the 1 × 1 stopwatch: ring and value, and in the
// paused state ↺ beside ▶ in the corner.
func (f *Feature) toolStopwatchNarrow(c *ui.Context, card ui.Element, w float32, m *Clock, surf Surface, now time.Time, l locales.Messages) {
	card.Children(func() {
		phase := cardWatchPhase(m)
		elapsed := time.Duration(0)
		if m != nil {
			elapsed = m.watchElapsedAt(now)
		}
		frac := cardWatchFrac(elapsed)
		f.cards.RingLead(c, card, "watch-lead", 22, frac, phase, watchGlyph).
			Absolute().Left(CardPad).Top(CardPad)
		f.cards.Hero(c, card, "watch-hero", clockText(elapsed), 22, 16, w-2*CardPad,
			HeroColor(phase), phase == Paused).Absolute().Left(CardPad).Bottom(CardPad)
		tr := f.cards.TR(c, card, "watch-11-ctl")
		tr.Children(func() {
			switch phase {
			case Running:
				btn := f.cards.SwapRound(c, card, "watch-11-toggle", true, 22, l.TimerPause())
				if btn.Clicked() && m != nil {
					m.pauseWatch(m.Now())
				}
			case Paused:
				reset := f.cards.Round(c, "watch-11-reset", 22, ButtonSecondary,
					clockResetSym, 11, l.StopwatchReset())
				if reset.Clicked() && m != nil {
					m.resetWatch()
				}
				btn := f.cards.SwapRound(c, card, "watch-11-toggle", false, 22, l.TimerResume())
				if btn.Clicked() && m != nil {
					m.resumeWatch(m.Now())
				}
			}
		})

	})
}

// --- band chips ---

func (m *Clock) TimerChip(c *ui.Context) ui.Element {
	l := l10n.Loc(c)
	if !m.TimerLive() {
		return ui.Box(c).Size(0, 0)
	}
	now := m.Now()
	if m.phase == TimerDone {
		chip := ui.Row(c.Key("timer-chip")).Height(chipH).Radius(chipH/2).
			Padding(0, 9, 0, 9).Gap(5).AlignItems(ui.Center).
			Background(warning.Alpha(0.18)).Label(l.TimerChipDone()).Tooltip(l.TimerStop())
		chip.Children(func() {
			a := m.host
			glyph := ui.Icon(c, timerGlyph).Size(13, 13).TextColor(warning)
			if a != nil && !reduceMotion(c) && m.ringing {
				k := glyph.Loop("timer-chip-swing", timerSwingPeriod, ui.Linear)
				glyph.Rotate(float32(timerSwingDeg*math.Sin(2*math.Pi*float64(k)))).
					TransformOrigin(0.5, 0.12)
				c.AnimationFrame()
			}
			ui.Text(c, l.TimerStop()).SingleLine().FontSize(11.5).FontWeight(600).
				TextColor(CardWarnText)
		})
		if chip.Clicked() {
			m.stopTimer(now)
		}
		return chip
	}
	paused := m.phase == TimerPaused
	frac := m.timerFracAt(now)
	col, text := warning, ink
	if paused {
		col, text = warning.Alpha(0.45), ink3
	}
	remain := clockTextCeil(m.timerRemainAt(now))
	label := l.TimerChipLabel(remain)
	if paused {
		label = l.TimerChipPausedLabel(remain)
	}
	chip := ui.Row(c.Key("timer-chip")).Height(chipH).Radius(chipH/2).
		Padding(0, 9, 0, 6).Gap(5).AlignItems(ui.Center).Background(fill1).
		Label(label).Tooltip(label)
	chip.Children(func() {
		clockRing(c, "timer-chip-ring", 13, timerRingChip, frac, col, fill3)
		ui.Text(c, remain).SingleLine().FontSize(11.5).FontWeight(600).
			FontFeatures("tnum").TextColor(text)
	})
	if chip.Clicked() {
		m.ToggleTimer(now)
	}
	return chip
}

func (m *Clock) StopwatchChip(c *ui.Context) ui.Element {
	l := l10n.Loc(c)
	if !m.WatchLive() {
		return ui.Box(c).Size(0, 0)
	}
	now := m.Now()
	elapsed := clockText(m.watchElapsedAt(now))
	label := l.StopwatchElapsed(elapsed)
	col := ink
	if !m.watchRun {
		label = l.StopwatchPaused(elapsed)
		col = ink3
	}
	chip := ui.Row(c.Key("watch-chip")).Height(chipH).Radius(chipH/2).
		Padding(0, 8, 0, 5).Gap(5).AlignItems(ui.Center).Background(fill1).
		Label(label).Tooltip(label)
	chip.Children(func() {
		ui.Icon(c, watchGlyph).Size(13, 13).TextColor(col)
		ui.Text(c, elapsed).SingleLine().FontSize(11.5).FontWeight(600).
			FontFeatures("tnum").TextColor(ink)
	})
	if chip.Clicked() {
		m.ToggleWatch(now)
	}
	return chip
}

// --- closed notch ---

// timerWingsSize is the countdown wings' shell: the anchor plus a visible
// wing on each side, the same box charging and downloads use.
func (f *Feature) TimerWingsSize() (w, h float32) {
	baseW, baseH := f.host.AnchorSize()
	return baseW + 2*float32(f.host.LiveWingWidth()), baseH + NPWingsBody
}

// timerWings draws the countdown (running or paused) in the closed notch
// while the pointer rests on it: a ring on the left, the remaining time
// on the right. Paused dims both.
func (f *Feature) TimerWings(c *ui.Context, shellW, shellH, k float32) {
	m := f.clock
	if m == nil {
		return
	}
	now := m.Now()
	paused := m.phase == TimerPaused
	frac := m.timerFracAt(now)
	col := warning
	if paused {
		col = warning.Alpha(0.45)
	}
	remain := clockTextCeil(m.timerRemainAt(now))
	label := l10n.Loc(c).TimerChipLabel(remain)
	if paused {
		label = l10n.Loc(c).TimerChipPausedLabel(remain)
	}
	row := ui.Row(c.Key("timer-wings")).Width(shellW).Height(shellH).
		Padding(0, liveWingPad, NPWingsBody, liveWingPad).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Opacity(min(max(k*k, 0), 1)).Label(label)
	row.Children(func() {
		clockRing(c, "timer-wing-ring", 18, timerRingWing, frac, col, fill3)
		textCol := warning
		if paused {
			textCol = ink3
		}
		ui.Text(c, remain).SingleLine().FontSize(13).FontWeight(600).
			FontFeatures("tnum").TextColor(textCol)
	})
	if row.Clicked() {
		f.host.ShowPanel()
	}
}

// timerAlarmSize is the unanswered alert's shell: a 360pt card (never
// narrower than the notch plus 60) with a 46pt line below the band, or
// the island's one 340 × 52 capsule.
func (f *Feature) TimerAlarmSize() (w, h float32) {
	baseW, baseH := f.host.AnchorSize()
	if f.host.Island() {
		return timerIslandAlertW, timerIslandAlertH
	}
	return min(max(float32(360), baseW+60), f.host.MaxCardWidth()), baseH + timerAlertH
}

// timerAlarmView draws 时间到: a swinging hourglass, the words, 重复 and
// the orange 停止 button, hanging below the notch (or inside the island).
func (f *Feature) TimerAlarmView(c *ui.Context, shellW, shellH, k float32) {
	m := f.clock
	if m == nil || m.phase != TimerDone {
		return
	}
	l := l10n.Loc(c)
	now := m.Now()
	_, notchH := f.host.AnchorSize()
	top, padX := float32(notchH), float32(16)
	rowH := float32(timerAlertH)
	if f.host.Island() {
		top, padX, rowH = 0, 18, shellH
	}
	box := ui.Column(c.Key("timer-alarm")).Width(shellW).Height(shellH).
		Padding(top, padX, 0, padX).Clip().Opacity(min(max(k*k, 0), 1)).
		Label(l.TimerChipDone())
	box.Children(func() {
		row := ui.Row(c.Key("timer-alarm-row")).FillWidth().Height(rowH).Gap(9).AlignItems(ui.Center)
		row.Children(func() {
			glyph := ui.Icon(c, timerGlyph).Size(18, 18).TextColor(warning)
			if m.ringing && !reduceMotion(c) {
				phase := glyph.Loop("timer-alarm-swing", timerSwingPeriod, ui.Linear)
				glyph.Rotate(float32(timerSwingDeg*math.Sin(2*math.Pi*float64(phase)))).
					TransformOrigin(0.5, 0.12)
				c.AnimationFrame()
			}
			ui.Text(c, l.TimerTimeUp()).SingleLine().FontSize(13).FontWeight(600).
				TextColor(ink).Grow(1).MinWidth(0).Ellipsis("…")
			repeat := ui.Box(c.Key("timer-repeat")).Height(30).Padding(0, 10, 0, 10).
				Radius(9).Center().Label(l.TimerRepeat()).Tooltip(l.TimerRepeat())
			repeat.Children(func() {
				ui.Text(c, l.TimerRepeat()).SingleLine().FontSize(12.5).
					FontWeight(600).TextColor(ink2)
			})
			if repeat.Clicked() {
				m.repeatTimer(now)
			}
			stop := ui.Box(c.Key("timer-stop")).Height(30).MinWidth(72).
				Padding(0, 14, 0, 14).Radius(9).Center().
				Background(warning).Label(l.TimerStop()).Tooltip(l.TimerStop())
			stop.Children(func() {
				ui.Text(c, l.TimerStop()).SingleLine().FontSize(12.5).
					FontWeight(600).TextColor(timerStopInk)
			})
			if stop.Clicked() {
				m.stopTimer(now)
			}
		})
	})
}

// The clock glyphs the tool catalogue reuses.
var (
	TimerGlyph = timerGlyph
	WatchGlyph = watchGlyph
)

// TimerChipWidth estimates the countdown chip's drawn width before the font
// is measured; textW measures one label at a size.
func (m *Clock) TimerChipWidth(l locales.Messages, textW func(string, float32) float32) float32 {
	if m == nil {
		return 0
	}
	if m.phase == TimerDone {
		return 9 + 9 + 13 + 5 + textW(l.TimerStop(), 11.5) + 3
	}
	text := clockTextCeil(m.timerRemainAt(m.Now()))
	return 9 + 6 + 13 + 5 + textW(text, 11.5) + 3
}

// StopwatchChipWidth is TimerChipWidth for the stopwatch.
func (m *Clock) StopwatchChipWidth(textW func(string, float32) float32) float32 {
	if m == nil {
		return 0
	}
	text := clockText(m.watchElapsedAt(m.Now()))
	return 8 + 5 + 13 + 5 + textW(text, 11.5) + 3
}

// ClockSwallow makes an element the press target of its own control.
func ClockSwallow(el ui.Element) ui.Element { return clockSwallow(el) }
