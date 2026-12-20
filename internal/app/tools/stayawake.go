package tools

import (
	"fmt"
	"math"
	"rakko/internal/icons"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/textfit"
	"rakko/locales"
)

// Awake keeps the Mac from idle-sleeping for a chosen span, meant for
// letting a long task finish. One named IOKit power assertion (「Rakko Stay
// Awake」) holds while the feature is on: PreventUserIdleSystemSleep by
// default — the screen may still dim and turn off — or
// PreventUserIdleDisplaySleep while 「屏幕也保持亮着」 is chosen. Timed holds
// release on their deadline, on 关闭, and when Rakko quits; 一直 never
// expires. Nothing is persisted: a relaunch starts off.
//
// The widget runs off the shared monitoring tick and throttles itself to a
// second-granularity countdown redraw; it owns no goroutine. The power calls
// are seams so tests never touch IOKit.
type Awake struct {
	host  Host
	seams AwakeSeams
	cards *Cards

	// State: id 0 means off; duration 0 with an id means 「一直」.
	id       platform.PowerAssertionID
	display  bool // 「屏幕也保持亮着」
	duration time.Duration
	until    time.Time // deadline for timed holds; zero for 「一直」
	remain   string    // last countdown text drawn, to redraw on change
}

// AwakeSeams are the power-assertion calls; a headless test replaces them.
type AwakeSeams struct {
	Now     func() time.Time
	Create  func(platform.PowerAssertionKind) (platform.PowerAssertionID, error)
	Release func(platform.PowerAssertionID)
}

func (s AwakeSeams) withDefaults() AwakeSeams {
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Create == nil {
		s.Create = func(kind platform.PowerAssertionKind) (platform.PowerAssertionID, error) {
			return platform.NewPowerAssertion(kind, awakeAssertionName)
		}
	}
	if s.Release == nil {
		s.Release = platform.ReleasePowerAssertion
	}
	return s
}

// Duration is one choice of the 保持唤醒 submenu: its label and the span it
// holds, 0 for 一直.
type Duration struct {
	Label string
	D     time.Duration
}

// Durations are the timed choices of the 保持唤醒 submenu, in order.
func Durations(l locales.Messages) []Duration {
	return []Duration{
		{l.AwakeMinutes(30), 30 * time.Minute},
		{l.AwakeHours(1), time.Hour},
		{l.AwakeHours(2), 2 * time.Hour},
		{l.AwakeHours(4), 4 * time.Hour},
		{l.AwakeForever(), 0},
	}
}

// NewAwake wires the feature into the shell; the quit handler makes sure a
// held assertion is released even when the deadline never comes — the OS
// would drop it at exit anyway, this just keeps pmset honest.
func NewAwake(host Host, cards *Cards, seams AwakeSeams) *Awake {
	a := &Awake{host: host, cards: cards, seams: seams.withDefaults()}
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.Stop(time.Now()) })
	return a
}

// awakeAssertionName is the name powerd records for the hold (AssertName).
// ASCII only: `pmset -g assertions` prints an empty `named:` for any
// non-ASCII name, so this keeps the hold visible in that listing.
const awakeAssertionName = "Rakko Stay Awake"

func (a *Awake) Active() bool { return a != nil && a.id != 0 }

// Duration is the chosen hold's span; 0 means 一直.
func (a *Awake) Duration() time.Duration { return a.duration }

// WantsDisplay reads 屏幕也保持亮着; nil-safe like Active, for menu
// building before the widget ever started.
func (a *Awake) WantsDisplay() bool { return a != nil && a.display }

// Start turns the feature on for d (0 = 一直); a fresh pick while on just
// re-arms the timer — the same assertion type stays held, so there is no
// sleep gap.
func (a *Awake) Start(now time.Time, d time.Duration) {
	a.duration, a.until = d, time.Time{}
	if d > 0 {
		a.until = now.Add(d)
	}
	if a.Active() {
		a.refresh(now)
		a.host.Wake()
		return
	}
	if err := a.reassert(); err != nil {
		a.duration, a.until = 0, time.Time{}
		a.fail(err)
	}
	a.refresh(now)
	a.host.Wake()
}

// Stop releases the assertion, if any.
func (a *Awake) Stop(now time.Time) {
	if !a.Active() {
		return
	}
	a.seams.Release(a.id)
	a.id = 0
	a.duration, a.until = 0, time.Time{}
	a.refresh(now)
	a.host.Wake()
}

// SetDisplay flips 屏幕也保持亮着. While the feature is on it swaps the held
// assertion for the other type, creating the new one first so a failure
// never leaves a gap; on failure the toggle rolls back.
func (a *Awake) SetDisplay(now time.Time, on bool) {
	if a.display == on {
		return
	}
	a.display = on
	if a.Active() {
		if err := a.reassert(); err != nil {
			a.display = !on
			a.fail(err)
		}
	}
	a.refresh(now)
	a.host.InvalidatePins("awake")
}

// reassert replaces the held assertion with one matching a.display. The new
// assertion is created before the old id is released, so a failed create
// keeps the old hold and reports an error instead.
func (a *Awake) reassert() error {
	id, err := a.seams.Create(a.wantKind())
	if err != nil {
		return err
	}
	if a.id != 0 {
		a.seams.Release(a.id)
	}
	a.id = id
	return nil
}

// wantKind is the assertion type the current display flag asks for.
func (a *Awake) wantKind() platform.PowerAssertionKind {
	if a.display {
		return platform.PowerAssertDisplaySleep
	}
	return platform.PowerAssertSystemSleep
}

// fail reports a user-requested assertion failure in the panel's toast
// without opening the panel over another app.
func (a *Awake) fail(err error) {
	a.host.ToastError(a.host.Loc().AwakeFailed(err.Error()), a.Now().Add(4*time.Second))
}

func (a *Awake) showingCountdown() bool {
	return a.host.PanelVisible() || a.host.HasExpandedPin("awake")
}

// Tick releases a timed hold at its deadline and keeps the countdown moving
// at second granularity — only while the panel or an awake pin shows it.
func (a *Awake) Tick(now time.Time) {
	if !a.Active() {
		return
	}
	if !a.until.IsZero() && !now.Before(a.until) {
		a.Stop(now)
		return
	}
	if a.showingCountdown() {
		a.refresh(now)
	}
}

// Live reports whether the sheet's left ear shows the awake chip.
func (a *Awake) Live() bool { return a.Active() }

// refresh redraws the panel and awake pins when the countdown text changed.
func (a *Awake) refresh(now time.Time) {
	next := a.remainText(now)
	if next == a.remain {
		return
	}
	a.remain = next
	if a.host.HasWindow() {
		a.host.InvalidatePanel()
	}
	a.host.InvalidatePins("awake")
}

// remainText is the chip's tooltip line: a m:ss / h:mm:ss countdown for
// timed holds, 「直到关闭」 for 一直.
func (a *Awake) remainText(now time.Time) string {
	if !a.Active() {
		return ""
	}
	return a.RemainTextIn(a.host.Loc(), now)
}

func (a *Awake) RemainTextIn(l locales.Messages, now time.Time) string {
	if a.until.IsZero() {
		return l.AwakeUntilOff()
	}
	rem := a.until.Sub(now)
	if rem < 0 {
		rem = 0
	}
	return l.AwakeRemaining(FormatClock(rem.Seconds()))
}

func (a *Awake) Now() time.Time { return a.seams.Now() }

// cupSymbol is the keep-awake card's mark.
var cupSymbol = icons.Cup

// awakeSymbol is the design's slashed-moon glyph.
var awakeSymbol = symbol(`<path d="M20.2 14.5A8.5 8.5 0 0 1 9.5 3.8a8.5 8.5 0 1 0 10.7 10.7z"/><path d="m4.5 19.5 15-15"/>`)

// Chip is the keep-awake capsule: a moon glyph whose tooltip carries the
// remaining time. Tapping stops the hold.
func (a *Awake) Chip() ui.Element {
	if !a.Active() {
		return ui.Box().Style(style.Width(0), style.Height(0))
	}
	now := a.Now()
	remain := a.remainText(now)
	l := l10n.Loc()
	chip := ui.Row().Key("awake-chip").Style(style.Width(chipH), style.Height(chipH), style.Radius(chipH/2), style.Background(fill1), style.Align(style.Center), style.Justify(style.Center)).Label(l.AwakeTitle()).Tooltip(l.AwakeChipTooltip(remain))
	chip.Children(func() {
		ui.Icon(awakeSymbol).Style(style.Width(13), style.Height(13), style.TextColor(ink))
	})
	chip.OnClick(func() {
		a.Stop(now)
	})
	return chip
}

// NextTick is the hold's expiry, or the next countdown repaint while the
// panel or an expanded desktop awake pin shows it.
func (a *Awake) NextTick(now time.Time) time.Time {
	if !a.Active() {
		return time.Time{}
	}
	if a.showingCountdown() {
		sec := now.Add(time.Second)
		if !a.until.IsZero() && a.until.Before(sec) {
			return a.until
		}
		return sec
	}
	return a.until
}

// awakeFrac is the keep-awake ring's remaining share.
func (a *Awake) awakeFrac(now time.Time) float32 {
	if !a.Active() || a.duration <= 0 {
		if a.Active() {
			return 1
		}
		return 0
	}
	// Quantize to whole seconds like the countdown and stopwatch rings: a
	// continuous target restarts the 450ms interpolation every frame and
	// keeps a visible card repainting forever.
	secs := int64(math.Ceil(a.until.Sub(now).Seconds()))
	if secs < 0 {
		secs = 0
	}
	return min(max(float32(secs)/float32(a.duration.Seconds()), 0), 1)
}

// awakeHero is the keep-awake main value: the time left on a timed hold, ∞
// for the open-ended one, and the off word.
func (a *Awake) awakeHero(now time.Time, l locales.Messages) string {
	if !a.Active() {
		return l.AwakeOff()
	}
	if a.until.IsZero() {
		return "∞"
	}
	rem := a.until.Sub(now)
	if rem < 0 {
		rem = 0
	}
	return FormatClock(rem.Seconds())
}

// Hero is the keep-awake main value for the card's accessible name.
func (a *Awake) Hero(now time.Time, l locales.Messages) string { return a.awakeHero(now, l) }

// awakeChipSpans are the 保持唤醒 cards' duration choices, shortest first;
// 0 is 一直.
var awakeChipSpans = []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 0}

// awakeChipLabel is the chip name of span d.
func awakeChipLabel(l locales.Messages, d time.Duration) string {
	switch d {
	case 30 * time.Minute:
		return l.AwakeChip30m()
	case time.Hour:
		return l.AwakeChip1h()
	case 2 * time.Hour:
		return l.AwakeChip2h()
	case 4 * time.Hour:
		return l.AwakeChip4h()
	}
	return "∞" // the design's open-ended chip; the card label names the state
}

// Card is the 保持唤醒 widget in its three forms: 1 × 1 is the ring and the
// remaining time, 2 × 1 adds the duration chips, and 2 × 2 is the big
// reading over the 24-cell scale with the chips below.
func (a *Awake) Card(card ui.Element, w float32, span, rows int, surf Surface) {
	card.Children(func() {
		l := l10n.Loc()
		now := time.Now()
		if a != nil {
			now = a.Now()
		}
		phase := cardAwakePhase(a)
		text := a.awakeHero(now, l)
		frac := a.awakeFrac(now)

		if span < 2 {
			a.cards.RingLead(card, "awake-lead", 22, frac, phase, cupSymbol).
				Style(style.Position(style.Absolute), style.Left(CardPad), style.Top(CardPad))
			a.cards.Hero(card, "awake-hero", text, 22, 16, w-2*CardPad, HeroColor(phase), false).
				Style(style.Position(style.Absolute), style.Left(CardPad), style.Bottom(CardPad))
			return
		}
		if surf == SurfaceDesktop {
			// The pinned card is one 84pt row: the 2 × 2 grid offsets (a
			// 52pt reading and a separate tick strip) would collide with
			// the chip row. Use the 2 × 1 header + chips instead.
			top := a.cards.Top(card, "awake-top")
			top.Children(func() {
				a.cards.RingLead(card, "awake-lead", 24, frac, phase, cupSymbol)
				textfit.FitText(l.KeepAwake(), 12, 600, 70).Style(style.TextColor(ink2))
				ui.Box().Style(style.Grow(1))
				a.cards.Hero(card, "awake-hero", text, 26, 22, w-2*CardPad-24-7-70-7, HeroColor(phase), false)
			})
			a.awakeChips(card, now)
			return
		}

		top := a.cards.Top(card, "awake-top")
		top.Children(func() {
			a.cards.RingLead(card, "awake-lead", 24, frac, phase, cupSymbol)
			textfit.FitText(l.KeepAwake(), 12, 600, 70).Style(style.TextColor(ink2))
			if rows < 2 {
				ui.Box().Style(style.Grow(1))
				a.cards.Hero(card, "awake-hero", text, 26, 22, w-2*CardPad-24-7-70-7, HeroColor(phase), false)
			}
		})
		if rows > 1 {
			a.cards.Hero(card, "awake-hero", text, CardHeroBig, CardHeroBig, w-24, HeroColor(phase), false).
				Style(style.Position(style.Absolute), style.Left(12), style.Top(52))
			a.cards.Ticks("awake-ticks", frac).Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Bottom(44))
		}
		a.awakeChips(card, now)
	})
}

// awakeChips is the duration row: 30 分 / 1、2、4 时 / 一直, the held span in
// the warning tone. The row is the card's action row.
func (a *Awake) awakeChips(card ui.Element, now time.Time) {
	card.Children(func() {
		on := a.Active()
		foot := a.cards.Foot(card, "awake-chips-row")
		foot.Children(func() {
			row := ui.Row().Key("awake-chips").Style(style.Grow(1), style.Gap(3), style.Align(style.Center))
			row.Children(func() {
				for _, d := range awakeChipSpans {
					label := awakeChipLabel(l10n.Loc(), d)
					spans := d
					chip := a.cards.Chip(fmt.Sprintf("awake-chip-%d", d/time.Minute), label,
						on && a.duration == spans, true)
					chip.OnClick(func() {
						if on && a.duration == spans {
							a.Stop(time.Now())
						} else {
							a.Start(now, spans)
						}
					})
				}
			})
		})
	})
}
