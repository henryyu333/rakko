package tools

// Charging, full and low-battery notices. The state comes from IOKit's
// power-source API on the shared 30 ms tick, gated to one dictionary copy
// every two seconds. IOKit's own run-loop source (platform.StartPowerObserver)
// wakes that gate, so a plug-in posts on the next tick instead of at the end
// of the poll interval; the poll stays as the fallback when the observer
// cannot be installed and covers a missed notification. The transitions are
// the events: plugging in, reaching 100% on the adapter, and each of the low
// thresholds once per discharge. A Mac without a battery never posts
// anything.

import (
	"sync/atomic"
	"time"

	"rakko/internal/platform"
)

const powerPollInterval = 2 * time.Second

// PowerSeams are the battery probe and the system's power-source observer;
// tests feed states and wake paths without IOKit.
type PowerSeams struct {
	Probe    func() (platform.BatteryStatus, bool)
	Observer func(func()) (uintptr, error)
}

func (s PowerSeams) withDefaults() PowerSeams {
	if s.Probe == nil {
		s.Probe = platform.Battery
	}
	if s.Observer == nil {
		s.Observer = platform.StartPowerObserver
	}
	return s
}

// Power posts the battery notices.
type Power struct {
	host  Host
	seams PowerSeams

	next time.Time
	// wake is set by the system's observer (from the main run loop) and
	// opened by the next tick, so a change probes without waiting for next.
	wake atomic.Bool

	seeded bool
	last   platform.BatteryStatus
	low20  bool
	low10  bool
	full   bool
}

// NewPower wires the battery notices into the shell.
func NewPower(host Host, seams PowerSeams) *Power {
	return &Power{host: host, seams: seams.withDefaults()}
}

// Watch asks the system to wake the poll on every power-source change. It
// reports whether the observer was installed; when it was not, the
// two-second poll is the whole path, exactly as before.
func (m *Power) Watch() bool {
	if m.seams.Observer == nil {
		return false
	}
	src, err := m.seams.Observer(func() {
		m.wake.Store(true)
		m.host.Wake()
	})
	return err == nil && src != 0
}

func (m *Power) Tick(now time.Time) {
	// A woken tick skips the gate: the system just said something changed,
	// so the state is read now rather than at the end of the interval.
	if !m.wake.Swap(false) && now.Before(m.next) {
		return
	}
	m.next = now.Add(powerPollInterval)
	st, ok := m.seams.Probe()
	if !ok {
		m.seeded = false
		return
	}
	if !m.seeded {
		m.adopt(st)
		return
	}
	prev := m.last
	m.last = st
	switch {
	case st.External && !prev.External:
		// Plugged in: a new charge cycle. Right at 100% the words are
		// 已充满 instead of 正在充电.
		m.resetCycle()
		if st.Percent >= 100 {
			m.fullNotice(st, now)
		} else {
			m.chargeNotice(st, now)
		}
	case st.External && st.Percent >= 100 && prev.Percent < 100 && !m.full:
		m.fullNotice(st, now)
	case !st.External:
		if prev.External {
			// A new discharge cycle starts where the battery is now.
			m.low20 = st.Percent <= 20
			m.low10 = st.Percent <= 10
			m.full = false
		}
		if st.Percent <= 20 && !m.low20 {
			m.low20 = true
			m.lowNotice(st, now)
		}
		if st.Percent <= 10 && !m.low10 {
			m.low10 = true
			m.lowNotice(st, now)
		}
	}
}

// adopt records the state the app started on without announcing it: an
// already-full battery or a low battery at launch is not a transition.
func (m *Power) adopt(st platform.BatteryStatus) {
	m.seeded = true
	m.last = st
	m.low20 = st.Percent <= 20
	m.low10 = st.Percent <= 10
	m.full = st.External && st.Percent >= 100
}

func (m *Power) resetCycle() {
	m.low20, m.low10, m.full = false, false, false
}

func (m *Power) chargeNotice(st platform.BatteryStatus, now time.Time) {
	m.host.LiveCharging(st.Percent, now)
}

func (m *Power) fullNotice(st platform.BatteryStatus, now time.Time) {
	m.full = true
	m.host.LiveCharged(st.Percent, now)
}

func (m *Power) lowNotice(st platform.BatteryStatus, now time.Time) {
	m.host.LiveLow(st.Percent, now)
}

// NextTick is the next battery probe; the IOKit observer wakes it earlier.
func (m *Power) NextTick(now time.Time) time.Time {
	if m.next.IsZero() {
		return now
	}
	return m.next
}
