package tools

// Test seams for the shell's integration tests: the shell uses these to
// drive a widget with the same commands the UI sends and to read the state
// its assertions name. Production code uses the controls themselves.

import (
	"image"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/platform"
	"rakko/internal/sysmon"
	"rakko/internal/weekly"
)

// StartTimer begins d from now, replacing whatever the countdown held.
func (m *Clock) StartTimer(now time.Time, d time.Duration) { m.startTimer(now, d) }

// PauseTimer freezes a running countdown.
func (m *Clock) PauseTimer(now time.Time) { m.pauseTimer(now) }

// ResumeTimer resumes a paused countdown.
func (m *Clock) ResumeTimer(now time.Time) { m.resumeTimer(now) }

// StopTimer closes the alert or cancels the countdown.
func (m *Clock) StopTimer(now time.Time) { m.stopTimer(now) }

// RepeatTimer starts the same length again.
func (m *Clock) RepeatTimer(now time.Time) { m.repeatTimer(now) }

// AddMinute extends the countdown by one minute.
func (m *Clock) AddMinute(now time.Time) { m.addMinute(now) }

// StartWatch starts the stopwatch.
func (m *Clock) StartWatch(now time.Time) { m.startWatch(now) }

// PauseWatch freezes the stopwatch.
func (m *Clock) PauseWatch(now time.Time) { m.pauseWatch(now) }

// ResumeWatch resumes the stopwatch.
func (m *Clock) ResumeWatch(now time.Time) { m.resumeWatch(now) }

// ResetWatch clears the stopwatch.
func (m *Clock) ResetWatch() { m.resetWatch() }

// Phase is the countdown's state.
func (m *Clock) Phase() TimerPhase { return m.phase }

// Ringing reports the unanswered alert's sound still looping.
func (m *Clock) Ringing() bool { return m.ringing }

// LastPaint is the second-granular reading the last frame drew.
func (m *Clock) LastPaint() string { return m.lastPaint }

// EndsAt is the running countdown's deadline.
func (m *Clock) EndsAt() time.Time { return m.end }

// TimerRemainAt is the countdown's remaining time at now.
func (m *Clock) TimerRemainAt(now time.Time) time.Duration { return m.timerRemainAt(now) }

// WatchElapsedAt is the stopwatch's elapsed time at now.
func (m *Clock) WatchElapsedAt(now time.Time) time.Duration { return m.watchElapsedAt(now) }

// SetNow replaces the alert's clock.
func (m *Clock) SetNow(now func() time.Time) { m.now = now }

// SetSounds replaces the alert's sound calls.
func (m *Clock) SetSounds(play, stop func()) {
	m.seams.PlaySound = play
	m.seams.StopSound = stop
}

// SetWatch sets the stopwatch's run state and start.
func (m *Clock) SetWatch(run bool, start time.Time) {
	m.watchRun, m.watchStart = run, start
}

// WatchRunning reports whether the stopwatch is running.
func (m *Clock) WatchRunning() bool { return m.watchRun }

// ClockText formats d as the stopwatch's reading.
func ClockText(d time.Duration) string { return clockText(d) }

// ClockTextCeil formats d as the countdown's reading.
func ClockTextCeil(d time.Duration) string { return clockTextCeil(d) }

// NowPlaying test seams.

// NewNowPlayingForTest is a player showing st, for a shell fixture that
// wants the wings and cards without a helper process.
func NewNowPlayingForTest(host Host, st platform.NowPlayingState) *NowPlaying {
	music := NewMusic(host, nil, MusicSeams{})
	m := NewNowPlaying(host, music, &Cards{}, NowPlayingSeams{})
	music.np = m
	m.Seed(st, true)
	return m
}

// Seed shows st as the current track (have false clears it).
func (m *NowPlaying) Seed(st platform.NowPlayingState, have bool) {
	m.last, m.have = st, have
	m.snap = npSnap{}
}

// SetArtwork replaces the picture and its equalizer tint.
func (m *NowPlaying) SetArtwork(art *ui.Bitmap, color style.Color) {
	m.art, m.artColor = art, color
}

// Started reports the helper process is running.
func (m *NowPlaying) Started() bool { return m.started }

// Helper is the running helper host, nil when none.
func (m *NowPlaying) Helper() *platform.NowPlayingHost { return m.np }

// SetRetryAt schedules the next start attempt.
func (m *NowPlaying) SetRetryAt(at time.Time) { m.retryAt = at }

// SetPositionNext schedules the visible card's next repaint.
func (m *NowPlaying) SetPositionNext(at time.Time) { m.posNext = at }

// SetNewHost replaces the helper constructor.
func (m *NowPlaying) SetNewHost(fn func() *platform.NowPlayingHost) { m.seams.NewHost = fn }

// CardMeta is the card's 「artist · app」 line.
func (m *NowPlaying) CardMeta(st platform.NowPlayingState) string { return m.cardMeta(st) }

// Awake test seams.

// NewAwakeForTest is a keep-awake widget for a shell fixture.
func NewAwakeForTest(host Host) *Awake {
	return NewAwake(host, &Cards{}, AwakeSeams{Create: func(platform.PowerAssertionKind) (platform.PowerAssertionID, error) { return 1, nil }, Release: func(platform.PowerAssertionID) {}})
}

// SetState places the hold in a state without touching IOKit.
func (a *Awake) SetState(id platform.PowerAssertionID, display bool, duration time.Duration, until time.Time) {
	a.id, a.display, a.duration, a.until = id, display, duration, until
}

// Remain is the last countdown text drawn.
func (a *Awake) Remain() string { return a.remain }

// Downloads test seams.

// NewDownloadsForTest is a download watcher with the given in-flight files.
func NewDownloadsForTest(host Host, items []DownloadFile) *Downloads {
	m := NewDownloads(host, DownloadsSeams{})
	m.items = items
	return m
}

// Items are the in-flight downloads.
func (m *Downloads) Items() []DownloadFile { return m.items }

// SetNext is the next folder scan.
func (m *Downloads) SetNext(at time.Time) { m.next = at }

// SysMon test seams.

// SetSyncSample makes sampling run inline.
func (m *SysMon) SetSyncSample(on bool) { m.syncSample = on }

// Retention test seam.

// NewRetentionAt is a retention schedule that last ran at.
func NewRetentionAt(host Host, last time.Time) *Retention { return &Retention{host: host, last: last} }

// Remain is the frozen remainder of a paused countdown.
func (m *Clock) Remain() time.Duration { return m.remain }

// Duration is the chosen countdown length.
func (m *Clock) Duration() time.Duration { return m.dur }

// WatchElapsed is the stopwatch's accumulated run time.
func (m *Clock) WatchElapsed() time.Duration { return m.watchElapsed }

// Finish turns a reached countdown into the alert.
func (m *Clock) Finish(now time.Time) { m.finish(now) }

// EditText is the focused field's input text.
func (m *Clock) EditText() string {
	if m.edit == nil {
		return ""
	}
	return m.edit.raw
}

// HasEdit reports the custom-length editor is open.
func (m *Clock) HasEdit() bool { return m.edit != nil }

// The clock constants the shell tests name.
const (
	TimerDefaultDur = timerDefaultDur
	TimerRingFor    = timerRingFor
)

// SetDuration chooses the countdown length without starting it.
func (m *Clock) SetDuration(d time.Duration) { m.dur = d }

// SetStateForTest places the countdown in a state without starting it.
func (m *Clock) SetStateForTest(phase TimerPhase, dur time.Duration, end time.Time) {
	m.phase, m.dur, m.end = phase, dur, end
}

// SetWatchElapsed replaces the stopwatch's accumulated run time.
func (m *Clock) SetWatchElapsed(d time.Duration) { m.watchElapsed = d }

// SetNow replaces the keep-awake clock.
func (a *Awake) SetNow(now func() time.Time) { a.seams.Now = now }

// SetVisualState places every countdown field a picture needs.
func (m *Clock) SetVisualState(phase TimerPhase, dur time.Duration, end time.Time, remain time.Duration, doneAt time.Time, ringing bool) {
	m.phase, m.dur, m.end, m.remain, m.doneAt, m.ringing = phase, dur, end, remain, doneAt, ringing
}

// SetEditForTest opens the custom-length editor on one field.
func (m *Clock) SetEditForTest(h, min, sec, field int) {
	e := &timerEdit{h: h, m: min, s: sec, field: field}
	e.raw = e.text()
	m.edit = e
}

// SetWatchState places the stopwatch's run segment.
func (m *Clock) SetWatchState(run bool, start time.Time, elapsed time.Duration) {
	m.watchRun, m.watchStart, m.watchElapsed = run, start, elapsed
}

// SetNext is the next audio-device scan.
func (m *Audio) SetNext(at time.Time) { m.next = at }

// SetNext is the next battery probe.
func (m *Power) SetNext(at time.Time) { m.next = at }

// SetNext is the next download scan.
// PowerPollInterval is the battery poll's fallback interval.
const PowerPollInterval = powerPollInterval

// SetTestState places the watcher's baseline without a scan.
func (m *Downloads) SetTestState(items, prev []DownloadFile, seeded bool) {
	m.items = items
	m.prev = map[string]DownloadFile{}
	for _, f := range prev {
		m.prev[f.Temp] = f
	}
	m.seeded = seeded
}

// SetBattery replaces the headphone battery lookup.
func (m *Audio) SetBattery(fn func(string) []platform.BatteryLevel) { m.seams.Battery = fn }

// SetDispatch replaces the main-thread hand-off.
func (m *Audio) SetDispatch(fn func(func())) { m.seams.Dispatch = fn }

// Seeded reports the watcher has a baseline.
func (m *Downloads) Seeded() bool { return m.seeded }

// Prev is the previous scan's baseline.
func (m *Downloads) Prev() map[string]DownloadFile { return m.prev }

// PausedAt is when the current string of failed scans began.
func (m *Downloads) PausedAt() time.Time { return m.pausedAt }

// The download limits the shell's tests name.
const (
	DownloadScanFailureLimit = downloadScanFailureLimit
	DownloadPauseMax         = downloadPauseMax
)

// SetStarted marks the helper process running in a fixture.
func (m *NowPlaying) SetStarted(on bool) { m.started = on }

// SetSamplerForTest replaces the weekly sampler.
func (f *Weekly) SetSamplerForTest(s *weekly.Sampler) { f.sampler = s }

// SetLastSampleForTest places the last app sample.
func (f *Weekly) SetLastSampleForTest(at time.Time) { f.lastSample = at }

// SetArtworkFromImage decodes a cover or app icon the way decodeArt does.
func (m *NowPlaying) SetArtworkFromImage(img image.Image, isIcon bool) { m.rememberArt(img, isIcon) }

// SetHost rebinds the keep-awake widget to a shell fixture.
func (a *Awake) SetHost(host Host) { a.host = host }

// SysMon test accessors.

// Snap is the last sample.
func (m *SysMon) Snap() sysmon.Snapshot { return m.snap }

// LastSample is when the last sample ran.
func (m *SysMon) LastSample() time.Time { return m.lastSample }

// SetReadBattery replaces the battery reading.
func (m *SysMon) SetReadBattery(fn func() sysmon.BatteryInfo) { m.seams.ReadBattery = fn }

// SetSampler replaces the sampler.
func (m *SysMon) SetSampler(s *sysmon.Sampler) { m.sampler = s }

// SetNow replaces the sampler clock.
func (m *SysMon) SetNow(fn func() time.Time) { m.seams.Now = fn }

// SetDispatch replaces the main-thread hand-off.
func (m *SysMon) SetDispatch(fn func(func())) { m.seams.Dispatch = fn }

// SysMonColdDelta is the first sample's quick re-sample gap.
const SysMonColdDelta = sysmonColdDelta

// CopyState copies another monitor's sample and history.
func (m *SysMon) CopyState(from *SysMon) { m.snap, m.hist = from.snap, from.hist }

// MutateSnapshot edits the last sample in place.
func (m *SysMon) MutateSnapshot(fn func(*sysmon.Snapshot)) { fn(&m.snap) }

// CardRollDirection compares two hero readings for the card roll.
func CardRollDirection(old, text string) int { return cardRollDirection(old, text) }

// EditValue is the custom editor's current duration.
func (m *Clock) EditValue() time.Duration {
	if m.edit == nil {
		return 0
	}
	return m.edit.value()
}

// Refresh asks for one more frame after a state change.
func (m *Clock) Refresh() { m.refresh() }

// Weekly test accessors.

// WeeklyPageW and WeeklyPageH are the report's reading size.
const (
	WeeklyPageW = weeklyPageW
	WeeklyPageH = weeklyPageH
)

// WeekFor is the week the page shows.
func (f *Weekly) WeekFor(now time.Time) time.Time { return f.weekFor(now) }

// OpenLastWeek opens the report on the previous week without a page switch.
func (f *Weekly) OpenLastWeek() { f.openLastWeek() }

// SetAITestState places an AI summary for the visible week.
func (f *Weekly) SetAITestState(have bool, week time.Time, sum aiusage.Summary, unreadable []aiusage.Tool) {
	f.aiHave, f.aiWeek, f.aiSummary, f.aiUnreadable = have, week, sum, unreadable
}

// SeedPlayerForTest shows st on the feature's own player.
func (f *Feature) SeedPlayerForTest(st platform.NowPlayingState) *NowPlaying {
	f.player.Seed(st, true)
	return f.player
}

// SetHelperForTest attaches a helper host directly.
func (m *NowPlaying) SetHelperForTest(h *platform.NowPlayingHost) { m.np = h }
