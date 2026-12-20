package tools

// The widget test seams only this package's tests use; they leave the
// shipped binary. Cross-package seams stay in testseams.go.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/sysmon"
)

// Artwork is the decoded cover or app icon.
func (m *NowPlaying) Artwork() *ui.Bitmap { return m.art }

// EditField is the focused custom-length field.
func (m *Clock) EditField() int {
	if m.edit == nil {
		return -1
	}
	return m.edit.field
}

// Hist is the sample history.
func (m *SysMon) Hist() sysmon.History { return m.hist }

// PositionNext is the visible card's next whole-second repaint.
func (m *NowPlaying) PositionNext() time.Time { return m.posNext }

// RetryAt is the next helper start attempt after a failure.
func (m *NowPlaying) RetryAt() time.Time { return m.retryAt }

// SetLastInfoAt clears the helper's position anchor.
func (m *NowPlaying) SetLastInfoAt(at time.Time) { m.last.InfoAt = at }

// SetPlaying flips the shown state without a helper line.
func (m *NowPlaying) SetPlaying(playing bool) { m.last.Playing = playing }

// SetSnapshot places a sample without a sampler.
func (m *SysMon) SetSnapshot(snap sysmon.Snapshot, hist sysmon.History) { m.snap, m.hist = snap, hist }

// SnapPtr is the last sample for a fixture that mutates it directly.
func (m *SysMon) SnapPtr() *sysmon.Snapshot { return &m.snap }

// WatchStartedAt is the current run segment's start.
func (m *Clock) WatchStartedAt() time.Time { return m.watchStart }

// Until is the timed hold's deadline.
func (a *Awake) Until() time.Time { return a.until }
