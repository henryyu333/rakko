package tools

// Drawing for the clock: the two tool cards, the band chips, the closed
// notch's countdown wings and its unanswered 时间到 card. Sizes and
// colours follow design/explore/clock-v1.html; the shell itself grows
// around this content in panel.go and notch.go.

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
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
	timerStopInk = style.Hex("#140D02")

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
func clockReadingSize(text string, avail, base float32) float32 {
	if avail <= 0 {
		return base
	}
	size := base
	for ; size > 12; size-- {
		l := ui.ShapeText(text, style.Of(style.FontSize(size), style.FontWeight(600), style.FontFeatures("tnum")), 0)
		if l.Width <= avail {
			return size
		}
	}
	return size
}

// clockSwallow makes an element the press target of its own control: it
// keeps the down and the moves from starting a card press behind it, and
// leaves the release to Clicked, as the chips do.
func clockSwallow(el ui.Element) ui.Element {
	// In 1.0 a control's own OnClick/OnPointer makes it the press target, so
	// the card behind it does not start its own press gesture.
	return el
}

// clockRing is a progress ring: a fill3 track and col's share from 12
// o'clock, clockwise.
func clockRing(key string, size, stroke, frac float32, col, track style.Color) ui.Element {
	box := ui.Box().Key(key).Style(style.Width(size), style.Height(size))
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
func (f *Feature) TimerCard(card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		m := f.clock
		l := l10n.Loc()
		now := time.Now()
		if m != nil {
			now = m.Now()
		}
		if span == 1 {
			f.toolTimerNarrow(card, w, m, surf, now, l)
			return
		}
		if m != nil && m.edit != nil {
			f.timerEditCard(card, m, surf)
			return
		}
		phase := cardTimerPhase(m)
		frac := float32(1)
		text := clockText(timerDefaultDur)
		if m != nil {
			frac = cardTimerFrac(m, now)
			text = clockTextCeil(m.timerRemainAt(now))
		}
		top := f.cards.Top(card, "timer-top")
		top.Children(func() {
			if phase == Done {
				f.cards.SwingingGlyph(card, "timer-lead", timerGlyph, 18)
			} else {
				f.cards.RingLead(card, "timer-lead", 24, frac, phase, timerGlyph)
			}
			textfit.FitText(l.CardTimer(), 12, 600, 42).Style(style.TextColor(ink2))
			ui.Box().Style(style.Grow(1))
			f.cards.Hero(card, "timer-hero", text, 26, 22, w-2*CardPad-24-7-42-7,
				HeroColor(phase), phase == Paused)
		})
		foot := f.cards.Foot(card, "timer-foot")
		foot.Children(func() {
			switch phase {
			case Idle:
				chips := ui.Row().Key("timer-presets").Style(style.Grow(1), style.Gap(3), style.Align(style.Center))
				chips.Children(func() {
					for _, minutes := range timerPresets {
						d := time.Duration(minutes) * time.Minute
						on := m != nil && m.dur == d
						chip := f.cards.Chip("timer-p"+strconv.Itoa(minutes),
							strconv.Itoa(minutes), on, false)
						chip.OnClick(func() {
							if m == nil {
								return
							}
							if m.edit != nil {
								m.EndEdit()
								f.host.LeaveFocusMode()
							}
							m.dur = d
							m.refresh()
						})
					}
				})
				start := f.cards.Round("timer-start", CardCtrlH, ButtonPrimary,
					clockPlaySym, 12, l.TimerStart())
				start.OnClick(func() {
					if m != nil {
						m.startTimer(m.Now(), m.dur)
					}
				})
			case Done:
				stop := f.cards.Pill("timer-stop", l.TimerStop(), func(fg style.Color) {
					ui.Icon(clockStopSym).Style(style.Width(11), style.Height(11), style.TextColor(fg))
				}, ButtonSolid, true)
				stop.OnClick(func() {
					if m != nil {
						m.stopTimer(m.Now())
					}
				})
				plus := f.cards.Pill("timer-plus", l.TimerPlusOne(), nil, ButtonSecondary, false)
				plus.OnClick(func() {
					if m != nil {
						m.addMinute(m.Now())
					}
				})
			default:
				resume := phase == Paused
				label := l.TimerPause()
				if resume {
					label = l.TimerResume()
				}
				toggle := f.cards.Pill("timer-toggle", label, func(fg style.Color) {
					f.cards.SwapIcon(card, "timer-swap", !resume, 12, fg)
				}, ButtonPrimary, false)
				toggle.OnClick(func() {
					if m == nil {
						return
					}
					if resume {
						m.resumeTimer(m.Now())
					} else {
						m.pauseTimer(m.Now())
					}
				})
				plus := f.cards.Pill("timer-plus", l.TimerPlusOne(), nil, ButtonSecondary, false)
				plus.OnClick(func() {
					if m != nil {
						m.addMinute(m.Now())
					}
				})
				ui.Box().Style(style.Grow(1))
				cancel := f.cards.Round("timer-cancel", CardCtrlH, ButtonSecondary,
					clockCloseSym, 12, l.TimerCancel())
				cancel.OnClick(func() {
					if m != nil {
						m.stopTimer(m.Now())
					}
				})
			}
			f.cards.FootIn(card, "timer", phase, foot)
		})
	})
}

// timerEditRow is the three-field custom length editor.
func (f *Feature) timerEditRow(m *Clock) {
	e := m.edit
	l := l10n.Loc()
	row := ui.Row().Key("timer-segs").Style(style.Height(30), style.Align(style.Center))
	row.Children(func() {
		for i := range 3 {
			if i > 0 {
				ui.Text(":").Style(style.FontSize(26), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(ink3))
			}
			seg := ui.Box().Key("timer-seg-"+strconv.Itoa(i)).Style(style.Height(30), style.Width(33), style.Radius(6), style.Align(style.Center), style.Justify(style.Center))
			focused := e.field == i
			if focused {
				seg.Style(style.Background(accent24))
				seg.Draw(func(p *ui.Painter, r ui.Rect) {
					p.FillPath(paint.RoundPath(r.X, r.Y+r.H-2, r.W, 2, 1), accent)
				})
			} else {
				seg.Style(style.Background(fill2))
			}
			seg.Children(func() {
				if focused {
					raw := ui.NewSignal(e.raw)
					in := ui.TextInputBase(raw)
					in.OnChange(func() {
						e.raw = raw.Peek()
						e.typeDigits()
						raw.Set(e.raw)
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
					in.Style(style.Width(33), style.Height(30), style.FontSize(24), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(ink), style.TextAlign(style.Center), style.CaretColor(accent)).Label(l.TimerCustomLabel())
					in.AutoFocus()
					if e.fresh {
						in.SetTextSelection(0, len(e.raw))
						e.fresh = false
					}
				} else {
					ui.Text(timerEditDigits(e, i)).Style(style.SingleLine(true), style.FontSize(24), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(ink))
				}
			})
			if !focused {
				clockSwallow(seg)
				seg.OnClick(func() {
					e.field = i
					e.raw, e.fresh = e.text(), true
					m.refresh()
				})
			}
		}
	})
	row.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DY == 0 {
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
func (f *Feature) timerEditCard(card ui.Element, m *Clock, surf Surface) {
	card.Children(func() {
		e := m.edit
		l := l10n.Loc()
		// The top row keeps the skeleton: the countdown's glyph, then the
		// three editable fields (v3 §5 keeps the old editor inside the new
		// card).
		f.cards.GlyphLead(card, "timer-edit-lead", timerGlyph, 16, 16, ink2).
			Style(style.Position(style.Absolute), style.Left(CardPad), style.Top(12))
		box := ui.Box().Key("timer-edit").Style(style.Position(style.Absolute), style.Left(CardPad+22), style.Right(CardPad), style.Top(8), style.Height(34))
		box.Children(func() {
			f.timerEditRow(m)
		})
		// The action row stays the idle card's: the presets select a
		// length into the editor and the warning play starts the typed
		// one. Before this, the edit state had no way to start with the
		// mouse at all.
		foot := f.cards.Foot(card, "timer-edit-foot")
		foot.Children(func() {
			chips := ui.Row().Key("timer-edit-presets").Style(style.Grow(1), style.Gap(3), style.Align(style.Center))
			chips.Children(func() {
				cur := e.value()
				for _, minutes := range timerPresets {
					d := time.Duration(minutes) * time.Minute
					chip := f.cards.Chip("timer-p"+strconv.Itoa(minutes),
						strconv.Itoa(minutes), cur == d, false)
					chip.OnClick(func() {
						e.h = int(d / time.Hour)
						e.m = int(d % time.Hour / time.Minute)
						e.s = int(d % time.Minute / time.Second)
						e.raw, e.fresh = e.text(), false
						m.refresh()
					})
				}
			})
			start := f.cards.Round("timer-edit-start", CardCtrlH, ButtonPrimary,
				clockPlaySym, 12, l.TimerStart())
			start.OnClick(func() {
				if d := e.value(); d > 0 {
					m.startTimer(m.Now(), d)
					f.host.LeaveFocusMode()
				}
			})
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
func (f *Feature) toolTimerNarrow(card ui.Element, w float32, m *Clock, surf Surface, now time.Time, l locales.Messages) {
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
			f.cards.SwingingGlyph(card, "timer-lead", timerGlyph, 18).
				Style(style.Position(style.Absolute), style.Left(CardPad), style.Top(CardPad))
		} else {
			f.cards.RingLead(card, "timer-lead", 22, frac, phase, timerGlyph).
				Style(style.Position(style.Absolute), style.Left(CardPad), style.Top(CardPad))
		}
		f.cards.Hero(card, "timer-hero", text, 22, 16, w-2*CardPad, HeroColor(phase),
			phase == Paused).Style(style.Position(style.Absolute), style.Left(CardPad), style.Bottom(CardPad))
		tr := f.cards.TR(card, "timer-11-ctl")
		tr.Children(func() {
			switch phase {
			case Idle:
				btn := f.cards.Round("timer-11-start", 22, ButtonPrimary,
					clockPlaySym, 10, l.TimerStart())
				btn.OnClick(func() {
					if m != nil {
						m.startTimer(m.Now(), m.dur)
					}
				})
			case Running:
				btn := f.cards.SwapRound(card, "timer-11-toggle", true, 22, l.TimerPause())
				btn.OnClick(func() {
					if m != nil {
						m.pauseTimer(m.Now())
					}
				})
			case Paused:
				btn := f.cards.SwapRound(card, "timer-11-toggle", false, 22, l.TimerResume())
				btn.OnClick(func() {
					if m != nil {
						m.resumeTimer(m.Now())
					}
				})
			case Done:
				btn := f.cards.Round("timer-11-stop", 22, ButtonSolid,
					clockStopSym, 10, l.TimerStop())
				btn.OnClick(func() {
					if m != nil {
						m.stopTimer(m.Now())
					}
				})
			}
		})
	})
}

// toolStopwatchBody draws the stopwatch card (v2 §3). The 2 × 1 form has
// the ring and name on the header and the transport in the action row;
// the 1 × 1 form puts pause / reset / play in the corner.
func (f *Feature) StopwatchCard(card ui.Element, w float32, span int, surf Surface) {
	card.Children(func() {
		m := f.clock
		l := l10n.Loc()
		now := time.Now()
		if m != nil {
			now = m.Now()
		}
		if span == 1 {
			f.toolStopwatchNarrow(card, w, m, surf, now, l)
			return
		}
		phase := cardWatchPhase(m)
		elapsed := time.Duration(0)
		if m != nil {
			elapsed = m.watchElapsedAt(now)
		}
		frac := cardWatchFrac(elapsed)
		text := clockText(elapsed)
		name := l.CardStopwatch()
		nameW := ui.ShapeText(name, style.Of(style.FontSize(12), style.FontWeight(600)), 0).Width
		markW := ui.ShapeText("…", style.Of(style.FontSize(12), style.FontWeight(600)), 0).Width
		nameSlot := max(float32(42), nameW+markW+0.5)
		top := f.cards.Top(card, "watch-top")
		top.Children(func() {
			f.cards.RingLead(card, "watch-lead", 24, frac, phase, watchGlyph)
			textfit.FitText(name, 12, 600, nameSlot).Style(style.TextColor(ink2))
			ui.Box().Style(style.Grow(1))
			f.cards.Hero(card, "watch-hero", text, 26, 22, w-2*CardPad-24-7-nameSlot-7,
				HeroColor(phase), phase == Paused)
		})
		foot := f.cards.Foot(card, "watch-foot")
		foot.Children(func() {
			switch phase {
			case Idle:
				start := f.cards.Pill("watch-start", l.TimerStart(), func(fg style.Color) {
					ui.Icon(clockPlaySym).Style(style.Width(12), style.Height(12), style.TextColor(fg))
				}, ButtonPrimary, false)
				start.OnClick(func() {
					if m != nil {
						m.startWatch(m.Now())
					}
				})
			case Running:
				pause := f.cards.Pill("watch-pause", l.TimerPause(), func(fg style.Color) {
					f.cards.SwapIcon(card, "watch-swap", true, 12, fg)
				}, ButtonPrimary, false)
				pause.OnClick(func() {
					if m != nil {
						m.pauseWatch(m.Now())
					}
				})
			case Paused:
				play := f.cards.Pill("watch-resume", l.TimerResume(), func(fg style.Color) {
					f.cards.SwapIcon(card, "watch-swap", false, 12, fg)
				}, ButtonPrimary, false)
				play.OnClick(func() {
					if m != nil {
						m.resumeWatch(m.Now())
					}
				})
				reset := f.cards.Pill("watch-reset", l.StopwatchReset(), func(fg style.Color) {
					ui.Icon(clockResetSym).Style(style.Width(12), style.Height(12), style.TextColor(fg))
				}, ButtonSecondary, false)
				reset.OnClick(func() {
					if m != nil {
						m.resetWatch()
					}
				})
			}
			f.cards.FootIn(card, "watch", phase, foot)
		})
	})
}

// toolStopwatchNarrow is the 1 × 1 stopwatch: ring and value, and in the
// paused state ↺ beside ▶ in the corner.
func (f *Feature) toolStopwatchNarrow(card ui.Element, w float32, m *Clock, surf Surface, now time.Time, l locales.Messages) {
	card.Children(func() {
		phase := cardWatchPhase(m)
		elapsed := time.Duration(0)
		if m != nil {
			elapsed = m.watchElapsedAt(now)
		}
		frac := cardWatchFrac(elapsed)
		f.cards.RingLead(card, "watch-lead", 22, frac, phase, watchGlyph).
			Style(style.Position(style.Absolute), style.Left(CardPad), style.Top(CardPad))
		f.cards.Hero(card, "watch-hero", clockText(elapsed), 22, 16, w-2*CardPad,
			HeroColor(phase), phase == Paused).Style(style.Position(style.Absolute), style.Left(CardPad), style.Bottom(CardPad))
		tr := f.cards.TR(card, "watch-11-ctl")
		tr.Children(func() {
			switch phase {
			case Running:
				btn := f.cards.SwapRound(card, "watch-11-toggle", true, 22, l.TimerPause())
				btn.OnClick(func() {
					if m != nil {
						m.pauseWatch(m.Now())
					}
				})
			case Paused:
				reset := f.cards.Round("watch-11-reset", 22, ButtonSecondary,
					clockResetSym, 11, l.StopwatchReset())
				reset.OnClick(func() {
					if m != nil {
						m.resetWatch()
					}
				})
				btn := f.cards.SwapRound(card, "watch-11-toggle", false, 22, l.TimerResume())
				btn.OnClick(func() {
					if m != nil {
						m.resumeWatch(m.Now())
					}
				})
			}
		})
	})
}

// --- band chips ---

func (m *Clock) TimerChip() ui.Element {
	l := l10n.Loc()
	if !m.TimerLive() {
		return ui.Box().Style(style.Width(0), style.Height(0))
	}
	now := m.Now()
	if m.phase == TimerDone {
		chip := ui.Row().Key("timer-chip").Style(style.Height(chipH), style.Radius(chipH/2), style.Padding(0, 9, 0, 9), style.Gap(5), style.Align(style.Center), style.Background(warning.Alpha(0.18))).Label(l.TimerChipDone()).Tooltip(l.TimerStop())
		chip.Children(func() {
			a := m.host
			glyph := ui.Icon(timerGlyph).Style(style.Width(13), style.Height(13), style.TextColor(warning))
			if a != nil && !reduceMotion() && m.ringing {
				swing := ui.Loop(timerSwingPeriod, ui.Linear)
				glyph.Style(style.Origin(0.5, 0.12), style.Rotate(func() float32 {
					return float32(timerSwingDeg * math.Sin(2*math.Pi*float64(swing.Get())))
				}))
			}
			ui.Text(l.TimerStop()).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(CardWarnText))
		})
		chip.OnClick(func() {
			m.stopTimer(now)
		})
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
	chip := ui.Row().Key("timer-chip").Style(style.Height(chipH), style.Radius(chipH/2), style.Padding(0, 9, 0, 6), style.Gap(5), style.Align(style.Center), style.Background(fill1)).
		Label(label).Tooltip(label)
	chip.Children(func() {
		clockRing("timer-chip-ring", 13, timerRingChip, frac, col, fill3)
		ui.Text(remain).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(text))
	})
	chip.OnClick(func() {
		m.ToggleTimer(now)
	})
	return chip
}

func (m *Clock) StopwatchChip() ui.Element {
	l := l10n.Loc()
	if !m.WatchLive() {
		return ui.Box().Style(style.Width(0), style.Height(0))
	}
	now := m.Now()
	elapsed := clockText(m.watchElapsedAt(now))
	label := l.StopwatchElapsed(elapsed)
	col := ink
	if !m.watchRun {
		label = l.StopwatchPaused(elapsed)
		col = ink3
	}
	chip := ui.Row().Key("watch-chip").Style(style.Height(chipH), style.Radius(chipH/2), style.Padding(0, 8, 0, 5), style.Gap(5), style.Align(style.Center), style.Background(fill1)).
		Label(label).Tooltip(label)
	chip.Children(func() {
		ui.Icon(watchGlyph).Style(style.Width(13), style.Height(13), style.TextColor(col))
		ui.Text(elapsed).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(ink))
	})
	chip.OnClick(func() {
		m.ToggleWatch(now)
	})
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
func (f *Feature) TimerWings(shellW, shellH, k float32) {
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
	label := l10n.Loc().TimerChipLabel(remain)
	if paused {
		label = l10n.Loc().TimerChipPausedLabel(remain)
	}
	row := ui.Row().Key("timer-wings").Style(style.Width(shellW), style.Height(shellH), style.Padding(0, liveWingPad, NPWingsBody, liveWingPad), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Opacity(min(max(k*k, 0), 1))).Label(label)
	row.Children(func() {
		clockRing("timer-wing-ring", 18, timerRingWing, frac, col, fill3)
		textCol := warning
		if paused {
			textCol = ink3
		}
		ui.Text(remain).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(textCol))
	})
	row.OnClick(func() {
		f.host.ShowPanel()
	})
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
func (f *Feature) TimerAlarmView(shellW, shellH, k float32) {
	m := f.clock
	if m == nil || m.phase != TimerDone {
		return
	}
	l := l10n.Loc()
	now := m.Now()
	_, notchH := f.host.AnchorSize()
	top, padX := float32(notchH), float32(16)
	rowH := float32(timerAlertH)
	if f.host.Island() {
		top, padX, rowH = 0, 18, shellH
	}
	box := ui.Column().Key("timer-alarm").Style(style.Width(shellW), style.Height(shellH), style.Padding(top, padX, 0, padX), style.Overflow(style.Clip), style.Opacity(min(max(k*k, 0), 1))).
		Label(l.TimerChipDone())
	box.Children(func() {
		row := ui.Row().Key("timer-alarm-row").Style(style.Width(style.Fill), style.Height(rowH), style.Gap(9), style.Align(style.Center))
		row.Children(func() {
			glyph := ui.Icon(timerGlyph).Style(style.Width(18), style.Height(18), style.TextColor(warning))
			if m.ringing && !reduceMotion() {
				swing := ui.Loop(timerSwingPeriod, ui.Linear)
				glyph.Style(style.Origin(0.5, 0.12), style.Rotate(func() float32 {
					return float32(timerSwingDeg * math.Sin(2*math.Pi*float64(swing.Get())))
				}))
			}
			ui.Text(l.TimerTimeUp()).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"))
			repeat := ui.Box().Key("timer-repeat").Style(style.Height(30), style.Padding(0, 10, 0, 10), style.Radius(9), style.Align(style.Center), style.Justify(style.Center)).Label(l.TimerRepeat()).Tooltip(l.TimerRepeat())
			repeat.Children(func() {
				ui.Text(l.TimerRepeat()).Style(style.SingleLine(true), style.FontSize(12.5), style.FontWeight(600), style.TextColor(ink2))
			})
			repeat.OnClick(func() {
				m.repeatTimer(now)
			})
			stop := ui.Box().Key("timer-stop").Style(style.Height(30), style.MinWidth(72), style.Padding(0, 14, 0, 14), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Background(warning)).Label(l.TimerStop()).Tooltip(l.TimerStop())
			stop.Children(func() {
				ui.Text(l.TimerStop()).Style(style.SingleLine(true), style.FontSize(12.5), style.FontWeight(600), style.TextColor(timerStopInk))
			})
			stop.OnClick(func() {
				m.stopTimer(now)
			})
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
