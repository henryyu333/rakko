package tools

// The clock: one countdown timer and one stopwatch, both widgets on the
// 工具 page. They run off the shared monitoring tick (no goroutine), keep
// no persisted state, and are driven by wall-clock deadlines so a sleeping
// Mac still reaches its deadline. The timer's expiry is not a live event:
// it owns the closed notch until the user answers 停止 or 重复, while the
// panel's band shows a 停止 chip instead.
//
// Time calculation is the methods' `now` argument; the drawing code reads
// m.Now(), whose seam tests replace with a fake clock.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"rakko/locales"
)

const (
	// timerDefaultDur is the first 1 × 1 start and the card's first value.
	timerDefaultDur = 5 * time.Minute
	// timerMaxDur is the custom editor's cap: 23:59:59.
	timerMaxDur = 23*time.Hour + 59*time.Minute + 59*time.Second
	// timerRingFor is how long the alert sound loops before it mutes
	// itself; the card stays until answered.
	timerRingFor = time.Minute
)

// TimerPhase is the countdown's state. done is the unanswered 时间到 alert.
type TimerPhase int

const (
	TimerIdle TimerPhase = iota
	TimerRunning
	TimerPaused
	TimerDone
)

// timerEdit is the custom-duration editor: three fields and the digits
// typed into the focused one.
type timerEdit struct {
	h, m, s int
	field   int    // 0 hours, 1 minutes, 2 seconds
	raw     string // the focused field's input text
	fresh   bool   // select raw on the next frame, so typing replaces it
}

// ClockSeams are the alert's calls. NewClock fills them with NSSound; a
// headless test replaces them so no sound plays.
type ClockSeams struct {
	Now       func() time.Time
	PlaySound func()
	StopSound func()
}

func (s ClockSeams) withDefaults() ClockSeams {
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.PlaySound == nil {
		s.PlaySound = func() {}
	}
	if s.StopSound == nil {
		s.StopSound = func() {}
	}
	return s
}

// Clock owns both clocks. stopwatch keeps the elapsed time before the
// current run segment; timer stores the deadline, never a count.
type Clock struct {
	host  Host
	now   func() time.Time
	seams ClockSeams

	phase   TimerPhase
	dur     time.Duration
	end     time.Time
	remain  time.Duration // the frozen remainder while paused
	doneAt  time.Time     // when the countdown reached zero
	ringing bool          // the sound still loops

	edit *timerEdit

	watchRun     bool
	watchStart   time.Time
	watchElapsed time.Duration

	lastPaint string
}

// NewClock wires the clocks into the shell.
func NewClock(host Host, seams ClockSeams) *Clock {
	return &Clock{host: host, seams: seams.withDefaults(), dur: timerDefaultDur}
}

func (m *Clock) Now() time.Time {
	if m != nil && m.now != nil {
		return m.now()
	}
	if m != nil {
		return m.seams.Now()
	}
	return time.Now()
}

// refresh asks for one more frame after a state change.
func (m *Clock) refresh() {
	if m == nil || m.host == nil {
		return
	}
	m.host.InvalidatePanel()
	m.host.InvalidatePins("timer", "stopwatch")
}

func (m *Clock) playing() { m.seams.PlaySound() }

func (m *Clock) mute() { m.seams.StopSound() }

// --- countdown ---

// startTimer begins d from now, replacing whatever the countdown held.
func (m *Clock) startTimer(now time.Time, d time.Duration) {
	if d <= 0 {
		return
	}
	d = min(d, timerMaxDur)
	m.stopAlert()
	m.edit = nil
	m.phase, m.dur, m.end = TimerRunning, d, now.Add(d)
	m.remain = 0
	m.refresh()
}

// toggleTimer is a tap on the card or the chip: idle starts the length
// the card shows, running pauses, paused resumes, and the unanswered alert
// stops.
func (m *Clock) ToggleTimer(now time.Time) {
	switch m.phase {
	case TimerIdle:
		m.startTimer(now, m.dur)
	case TimerRunning:
		m.pauseTimer(now)
	case TimerPaused:
		m.resumeTimer(now)
	case TimerDone:
		m.stopTimer(now)
	}
}

func (m *Clock) pauseTimer(now time.Time) {
	if m.phase != TimerRunning {
		return
	}
	rem := m.end.Sub(now)
	if !now.Before(m.end) {
		m.finish(now)
		return
	}
	m.phase, m.remain = TimerPaused, rem
	m.refresh()
}

func (m *Clock) resumeTimer(now time.Time) {
	if m.phase != TimerPaused {
		return
	}
	m.phase, m.end = TimerRunning, now.Add(m.remain)
	m.refresh()
}

// stopTimer closes the alert, or cancels a running countdown, back to idle.
func (m *Clock) stopTimer(now time.Time) {
	m.stopAlert()
	m.phase, m.end, m.remain = TimerIdle, time.Time{}, 0
	m.refresh()
}

// repeatTimer starts the same length again from now.
func (m *Clock) repeatTimer(now time.Time) {
	m.startTimer(now, m.dur)
}

// stopAlert silences the sound but keeps the timer's state.
func (m *Clock) stopAlert() {
	if m.ringing {
		m.ringing = false
		m.mute()
	}
}

// finish turns a running countdown that reached zero into the alert.
func (m *Clock) finish(now time.Time) {
	if m.phase == TimerDone {
		return
	}
	m.phase, m.remain = TimerDone, 0
	m.doneAt, m.ringing = now, true
	m.playing()
	m.refresh()
}

// tick advances the deadline and the one-minute mute; the panel redraws
// when its second changed.
func (m *Clock) Tick(now time.Time) {
	if m.phase == TimerRunning && !now.Before(m.end) {
		m.finish(now)
	}
	if m.phase == TimerDone && m.ringing && !now.Before(m.doneAt.Add(timerRingFor)) {
		m.stopAlert()
		m.refresh()
	}
	if !m.timerReadingShown() && !m.watchReadingShown() {
		return
	}
	// lastPaint is the reading the previous frame was asked to draw. The
	// comparison used to compute a fresh key from this same now, which is
	// equal to itself by definition: a running countdown or stopwatch sat
	// frozen on screen until some other event happened to repaint it.
	if key := m.paintKey(now); key != m.lastPaint {
		m.lastPaint = key
		m.refresh()
	}
}

// pageShown reports whether the open panel's page is on screen: the band's
// clock chips draw on any page there, and the tools page's two cards too.
// The hover peek never draws either — peekView() shows the countdown's
// wings, the player, a capsule or a glyph, and the search bar's level has
// no band — so a peek must not count as the cards being up.
func (m *Clock) pageShown() bool {
	if m == nil || m.host == nil {
		return false
	}
	h := m.host
	return h.PanelVisible() && h.PanelLevel() == 2
}

// timerReadingShown reports whether the countdown's reading is on screen:
// the open panel's page, the closed notch's wings, or an expanded desktop pin.
func (m *Clock) timerReadingShown() bool {
	return m.pageShown() || m.TimerWingsUp() || m.host.HasExpandedPin("timer")
}

// watchReadingShown reports whether the stopwatch's reading is on screen:
// the open panel's page or an expanded desktop pin.
func (m *Clock) watchReadingShown() bool {
	return m.pageShown() || m.host.HasExpandedPin("stopwatch")
}

// paintKey is the second-granular text the screen shows, so tick repaints
// only when a drawn number moved. Only readings that are actually up count:
// the peek draws at most the countdown's wings, never the stopwatch, so its
// seconds must not ask for a frame while the panel only peeks.
func (m *Clock) paintKey(now time.Time) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(int(m.phase)))
	if m.phase != TimerIdle && m.timerReadingShown() {
		b.WriteString(clockTextCeil(m.timerRemainAt(now)))
	}
	if (m.watchRun || m.watchElapsed > 0) && m.watchReadingShown() {
		b.WriteString(clockText(m.watchElapsedAt(now)))
	}
	if m.edit != nil {
		b.WriteString("e")
		b.WriteString(strconv.Itoa(m.edit.field))
	}
	return b.String()
}

// nextTick is the countdown's deadline, the alert's mute, or the next
// second boundary while a reading that changes is on screen.
func (m *Clock) NextTick(now time.Time) time.Time {
	var next time.Time
	add := func(at time.Time) {
		if at.IsZero() {
			return
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	if m.phase == TimerRunning {
		add(m.end)
	}
	if m.phase == TimerDone && m.ringing {
		add(m.doneAt.Add(timerRingFor))
	}
	// The closed notch's wings and expanded desktop pins keep counting too.
	if m.phase == TimerRunning && m.timerReadingShown() || m.watchRun && m.watchReadingShown() {
		add(now.Truncate(time.Second).Add(time.Second))
	}
	return next
}

// timerRemainAt is the countdown's remaining time in each phase: fresh
// from the deadline while running, the frozen remainder while paused.
func (m *Clock) timerRemainAt(now time.Time) time.Duration {
	switch m.phase {
	case TimerRunning:
		rem := m.end.Sub(now)
		if rem < 0 {
			return 0
		}
		return rem
	case TimerPaused:
		return m.remain
	case TimerDone:
		return 0
	}
	return m.dur
}

// timerFracAt is the remaining share of the chosen length, for the rail
// and the rings.
func (m *Clock) timerFracAt(now time.Time) float32 {
	if m.dur <= 0 {
		return 0
	}
	frac := float32(m.timerRemainAt(now)) / float32(m.dur)
	return min(max(frac, 0), 1)
}

// timerLive is whether the band shows the countdown chip: running, paused
// or waiting to be answered.
func (m *Clock) TimerLive() bool {
	return m != nil && (m.phase == TimerRunning || m.phase == TimerPaused || m.phase == TimerDone)
}

// timerWingsUp is whether the closed notch shows the countdown's wings.
func (m *Clock) TimerWingsUp() bool {
	return m != nil && (m.phase == TimerRunning || m.phase == TimerPaused)
}

// TimerChipKey identifies the countdown chip's visible snapshot for a
// retained band that only remounts a chip when its content really changes.
func (m *Clock) TimerChipKey() string {
	if m == nil || !m.TimerLive() {
		return ""
	}
	now := m.Now()
	if m.phase == TimerDone {
		return fmt.Sprintf("%d|%v", m.phase, m.ringing)
	}
	return fmt.Sprintf("%d|%s", m.phase, clockTextCeil(m.timerRemainAt(now)))
}

// alarmUp is whether the unanswered alert owns the closed shell.
func (m *Clock) AlarmUp() bool { return m != nil && m.phase == TimerDone }

// --- stopwatch ---

func (m *Clock) startWatch(now time.Time) {
	if m.watchRun {
		return
	}
	m.watchRun, m.watchStart = true, now
	m.refresh()
}

func (m *Clock) pauseWatch(now time.Time) {
	if !m.watchRun {
		return
	}
	m.watchElapsed += now.Sub(m.watchStart)
	m.watchRun = false
	m.refresh()
}

func (m *Clock) resumeWatch(now time.Time) {
	if m.watchRun {
		return
	}
	m.watchRun, m.watchStart = true, now
	m.refresh()
}

// toggleWatch is a card tap: idle starts, running pauses, paused resumes.
func (m *Clock) ToggleWatch(now time.Time) {
	switch {
	case m.watchRun:
		m.pauseWatch(now)
	case m.watchElapsed > 0:
		m.resumeWatch(now)
	default:
		m.startWatch(now)
	}
}

func (m *Clock) resetWatch() {
	m.watchRun, m.watchElapsed = false, 0
	m.refresh()
}

func (m *Clock) watchElapsedAt(now time.Time) time.Duration {
	if m.watchRun {
		return m.watchElapsed + now.Sub(m.watchStart)
	}
	return m.watchElapsed
}

// watchLive is whether the band shows the stopwatch chip.
func (m *Clock) WatchLive() bool {
	return m != nil && (m.watchRun || m.watchElapsed > 0)
}

// WatchChipKey identifies the stopwatch chip's visible snapshot.
func (m *Clock) WatchChipKey() string {
	if m == nil || !m.WatchLive() {
		return ""
	}
	return fmt.Sprintf("%v|%s", m.watchRun, clockText(m.watchElapsedAt(m.Now())))
}

// --- custom duration editor ---

// value is the edited duration; 0 is not a valid start.
func (e *timerEdit) value() time.Duration {
	return time.Duration(e.h)*time.Hour + time.Duration(e.m)*time.Minute + time.Duration(e.s)*time.Second
}

// beginEdit opens the three-field editor with the countdown's current
// length and takes the keyboard, like the clipboard's search field.
func (m *Clock) BeginEdit(now time.Time) {
	if m.phase != TimerIdle || m.edit != nil {
		return
	}
	d := m.dur
	h := int(d / time.Hour)
	mi := int(d % time.Hour / time.Minute)
	s := int(d % time.Minute / time.Second)
	field := 1
	if h > 0 {
		field = 0
	}
	e := &timerEdit{h: h, m: mi, s: s, field: field, fresh: true}
	e.raw = e.text()
	m.edit = e
	if m.host != nil {
		m.host.TakeKeyboard()
	}
	m.refresh()
}

// endEdit closes the editor without starting anything.
func (m *Clock) EndEdit() {
	if m.edit == nil {
		return
	}
	m.edit = nil
	m.refresh()
}

func (m *Clock) Editing() bool { return m != nil && m.edit != nil }

// editField returns a pointer to the focused field, with its maximum.
func (e *timerEdit) fieldValue() (val, maxv int) {
	switch e.field {
	case 0:
		return e.h, 23
	case 1:
		return e.m, 59
	}
	return e.s, 59
}

func (e *timerEdit) setField(v int) {
	switch e.field {
	case 0:
		e.h = v
	case 1:
		e.m = v
	default:
		e.s = v
	}
}

// text is the focused field as two digits.
func (e *timerEdit) text() string {
	v, _ := e.fieldValue()
	return pad2(v)
}

// nudge moves the focused field by delta, wrapping round its range.
func (e *timerEdit) nudge(delta int) {
	v, maxv := e.fieldValue()
	v = (v + delta) % (maxv + 1)
	if v < 0 {
		v += maxv + 1
	}
	e.setField(v)
	e.raw, e.fresh = e.text(), true
}

// moveField shifts the focus left or right (or wraps with Tab).
func (e *timerEdit) moveField(delta int) {
	e.field = (e.field + delta + 3) % 3
	e.raw, e.fresh = e.text(), true
}

// typeDigits applies the digits in raw to the focused field. A third
// digit replaces the value with the last one typed, and an out-of-range
// value falls back to its last digit (9 then 9 makes 9, not 59).
func (e *timerEdit) typeDigits() {
	digits := e.raw
	var b strings.Builder
	for _, r := range digits {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	digits = b.String()
	if digits == "" {
		e.setField(0)
		return
	}
	if len(digits) > 2 {
		digits = digits[len(digits)-2:]
		e.raw = digits
	}
	v, _ := strconv.Atoi(digits)
	_, maxv := e.fieldValue()
	if v > maxv {
		v = int(digits[len(digits)-1] - '0')
		e.raw = strconv.Itoa(v)
	}
	e.setField(v)
	e.fresh = false
}

// --- display ---

// clockText writes m:ss below an hour and h:mm:ss above it, rounding the
// fraction down (the stopwatch's elapsed time).
func clockText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	return clockSeconds(int(d / time.Second))
}

// clockTextCeil rounds up: a countdown still shows 5:00 for its first
// fraction of a second and reaches 0:00 only at the deadline.
func clockTextCeil(d time.Duration) string {
	if d <= 0 {
		return "0:00"
	}
	s := int(d / time.Second)
	if d%time.Second != 0 {
		s++
	}
	return clockSeconds(s)
}

func clockSeconds(s int) string {
	h, m, x := s/3600, s%3600/60, s%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, x)
	}
	return fmt.Sprintf("%d:%02d", m, x)
}

// timerCardTitle is the countdown card's accessible name.
func (m *Clock) TimerCardTitle(l locales.Messages) string {
	if m == nil {
		return l.CardTimer()
	}
	now := m.Now()
	switch m.phase {
	case TimerRunning:
		return l.TimerChipLabel(clockTextCeil(m.timerRemainAt(now)))
	case TimerPaused:
		return l.TimerChipPausedLabel(clockTextCeil(m.timerRemainAt(now)))
	case TimerDone:
		return l.TimerChipDone()
	}
	return l.CardTimer()
}

// watchCardTitle is the stopwatch card's accessible name.
func (m *Clock) WatchCardTitle(l locales.Messages) string {
	if m == nil {
		return l.CardStopwatch()
	}
	now := m.Now()
	if m.watchRun {
		return l.StopwatchElapsed(clockText(m.watchElapsedAt(now)))
	}
	if m.watchElapsed > 0 {
		return l.StopwatchPaused(clockText(m.watchElapsedAt(now)))
	}
	return l.CardStopwatch()
}

// Idle reports the countdown has not started: the card's reading opens the
// custom length editor then.
func (m *Clock) Idle() bool { return m != nil && m.phase == TimerIdle }
