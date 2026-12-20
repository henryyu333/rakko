package tools

// Retention schedules the shell's store cleanup: items older than the
// retentionDays setting are removed. The shell owns the store and the
// thumbnails; this only decides when the next pass is due, and reads the
// setting on every check so a change from the menu applies at once.

import "time"

// RetentionCheck is how often old items are looked for; the first check runs
// on the first tick after launch.
const RetentionCheck = time.Hour

// Retention removes items older than the retentionDays setting.
type Retention struct {
	host Host
	last time.Time
}

// NewRetention wires the cleanup schedule.
func NewRetention(host Host) *Retention { return &Retention{host: host} }

func (m *Retention) Tick(now time.Time) {
	if !m.last.IsZero() && now.Sub(m.last) < RetentionCheck {
		return
	}
	m.last = now
	m.host.RemoveExpired(now)
}

// NextTick is the next retention pass.
func (m *Retention) NextTick(now time.Time) time.Time {
	if m.last.IsZero() {
		return now
	}
	return m.last.Add(RetentionCheck)
}
