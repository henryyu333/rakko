package clipboard

// The clipboard recorder and the one-key paste flow. The feature owns what
// the pasteboard history records, where a copy came from and the hand-off
// that sends ⌘V back to the app the panel was opened from; the shell owns
// the page, the store, the panel and the status surfaces.

import (
	"sync"
	"sync/atomic"
	"time"
)

// Feature records copied text and images throughout the app session and
// pastes a chosen item back into the app the panel came from.
type Feature struct {
	host  Host
	seams Seams

	count    int64 // pasteboard changeCount seen; pending may still be unreadable
	pending  *pending
	lastPoll time.Time
	front    string
	active   []activation
	// stopObserve ends the activation observer; nil when none was installed
	// (tests build the feature without AppKit).
	stopObserve func()
	// background is set when the app's poller goroutine owns changeCount;
	// tests drive Tick directly and keep the every-call semantics.
	background bool
	bgStop     chan struct{}
	bgMu       sync.Mutex
	bgCount    int64
	bgAt       time.Time
	bgPending  bool
	// halted is the 设置 → 剪贴板 switch being off: the feature neither
	// polls nor reads the pasteboard until Resume resets its baseline.
	halted bool
	// tracked is true when the activation observer installed. Without it
	// (headless shells, tests) the source is read at each copy.
	tracked bool

	// pasteSeq makes rapid selections, closing and reopening cancel an
	// earlier paste: keys never land in another app.
	pasteSeq atomic.Int64
}

// pending is one counted but not yet readable change.
type pending struct {
	source string
	seen   time.Time
}

// activation is one app switch seen between two polls. prev is the app that
// was frontmost before it: a copy in that window belongs to prev, because the
// user switched after copying.
type activation struct {
	at         time.Time
	prev, next string
}

// New is the recorder and paste flow with the real OS calls.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with the OS calls replaced, for headless tests.
func NewWithSeams(host Host, seams Seams) *Feature {
	seams = seams.withDefaults()
	f := &Feature{host: host, seams: seams}
	f.reset()
	return f
}

// reset starts from the current clipboard, so whatever was copied before
// launch is not recorded. With the switch off nothing is observed at all.
func (f *Feature) reset() {
	now := time.Now()
	f.count = f.seams.Reader.ChangeCount()
	f.lastPoll = now
	f.bgCount = f.count
	if !f.host.ClipboardOn() {
		f.halted = true
		return
	}
	f.beginTracking()
}

// beginTracking installs the app-switch observer, which is how a copy is
// attributed to the app it came from. Without a window (tests, headless
// shells) the source is read directly at each copy instead.
func (f *Feature) beginTracking() {
	if f.stopObserve != nil || !f.host.HasWindow() {
		return
	}
	f.tracked = true
	f.front = f.seams.Reader.SourceApp()
	f.stopObserve = f.seams.ObserveActiveApp(func() { f.noteActivation(time.Now()) })
}

// endTracking removes the app-switch observer; the next resume installs it
// again.
func (f *Feature) endTracking() {
	if f.stopObserve != nil {
		f.stopObserve()
		f.stopObserve = nil
	}
	f.tracked = false
}

// Pause is 设置 → 剪贴板 switched off: the poller and the observer stop,
// and any change seen but not yet read is dropped. The feature stays
// allocated so switching back on needs no new registration.
func (f *Feature) Pause() {
	if f.halted {
		return
	}
	f.halted = true
	f.stopBackground()
	f.endTracking()
	f.pending = nil
	f.active = nil
	f.bgMu.Lock()
	f.bgPending = false
	f.bgMu.Unlock()
}

// Resume is the switch turned back on. The baseline moves to the live
// pasteboard: copies made while off are never backfilled.
func (f *Feature) Resume() {
	f.halted = false
	count := f.seams.Reader.ChangeCount()
	now := time.Now()
	f.count, f.lastPoll = count, now
	f.pending = nil
	f.active = nil
	f.bgMu.Lock()
	f.bgCount, f.bgAt, f.bgPending = count, now, false
	f.bgMu.Unlock()
	f.beginTracking()
}

// Stop ends the module's system observer and poller. Called as the app
// quits and when the settings switch turns the recorder off.
func (f *Feature) Stop() { f.Pause() }

// Pending reports a change whose content the pasteboard has not published
// yet: the monitor keeps its fast cadence while one is waiting.
func (f *Feature) Pending() bool { return f.pending != nil }

// State is the recorder's live flags, for diagnostics and the switch
// tests: paused is the settings switch off, polling the background
// poller, observing the app-switch observer, and the pending flags the
// changes a tick has seen but not read.
type State struct {
	Paused            bool
	Polling           bool
	Observing         bool
	Pending           bool
	BackgroundPending bool
}

// State returns the recorder's live flags.
func (f *Feature) State() State {
	f.bgMu.Lock()
	bgPending := f.bgPending
	f.bgMu.Unlock()
	return State{
		Paused:            f.halted,
		Polling:           f.background,
		Observing:         f.stopObserve != nil,
		Pending:           f.pending != nil,
		BackgroundPending: bgPending,
	}
}

// noteActivation records one app switch with the app that was frontmost
// before it. Runs on the main thread from NSWorkspace's notification.
func (f *Feature) noteActivation(now time.Time) {
	bundleID, _ := f.seams.FrontmostApp()
	bundleID = captureSource(f.seams.FrontmostPID(), f.seams.OwnPID(), bundleID)
	if bundleID == f.front {
		return
	}
	f.active = append(f.active, activation{at: now, prev: f.front, next: bundleID})
	if len(f.active) > clipActivationHistory {
		f.active = f.active[len(f.active)-clipActivationHistory:]
	}
	f.front = bundleID
}

// sourceFor answers which app owned the copy discovered at now. An
// activation since the previous poll means the user switched after
// copying, so the app before the first such switch owns it; otherwise the
// frontmost app does. The board fallback keeps a feature built without the
// observer (tests, early launch) on the old behaviour.
func (f *Feature) sourceFor(now time.Time) string {
	if !f.tracked {
		return f.seams.Reader.SourceApp()
	}
	for _, ev := range f.active {
		if ev.at.After(f.lastPoll) && !ev.at.After(now) {
			// prev may be "" when Rakko itself was frontmost: the copy
			// then has no source app, exactly like the old direct read.
			return ev.prev
		}
	}
	if f.front != "" {
		return f.front
	}
	return f.seams.Reader.SourceApp()
}

// advancePoll closes the current observation window: later switches belong
// to the next copy. Events at or before now can no longer describe one.
func (f *Feature) advancePoll(now time.Time) {
	f.lastPoll = now
	kept := f.active[:0]
	for _, ev := range f.active {
		if ev.at.After(now) {
			kept = append(kept, ev)
		}
	}
	f.active = kept
}

// NextTick is a pending change's retry deadline. With the background poller
// there is no main-thread poll clock at all.
func (f *Feature) NextTick(now time.Time) time.Time {
	if f.halted {
		return time.Time{}
	}
	if p := f.pending; p != nil {
		return p.seen.Add(clipPollInterval)
	}
	return time.Time{}
}

// StartBackground starts the 100 ms changeCount poller. Only the general
// pasteboard's change counter is read off the main thread; types, text,
// images and source attribution are still handled on the main thread.
func (f *Feature) StartBackground() {
	if f.background || f.halted {
		return
	}
	f.background = true
	if _, ok := f.seams.Reader.(systemReader); ok {
		f.seams.PrimeChangeCount()
	}
	stop := make(chan struct{})
	f.bgStop = stop
	quit := f.host.Stop()
	go func() {
		t := time.NewTicker(clipPollInterval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-quit:
				return
			case now := <-t.C:
				// The read is inside the lock: SkipCurrent sets the same
				// fields after Rakko writes the pasteboard, and an older
				// read taken outside could land afterwards and roll the
				// count back, recording Rakko's own copy on the next tick.
				f.bgMu.Lock()
				count := f.backgroundCount()
				changed := count != f.bgCount
				if changed {
					f.bgCount, f.bgAt, f.bgPending = count, now, true
				}
				f.bgMu.Unlock()
				if changed {
					f.host.Wake()
				}
			}
		}
	}()
}

// stopBackground ends the poller goroutine and drops an observation it had
// not handed over yet. The main thread starts and stops it.
func (f *Feature) stopBackground() {
	if !f.background {
		return
	}
	f.background = false
	if f.bgStop != nil {
		close(f.bgStop)
		f.bgStop = nil
	}
	f.bgMu.Lock()
	f.bgPending = false
	f.bgMu.Unlock()
}

// backgroundCount is the worker-thread counter read. The system pasteboard
// scalar needs no autorelease pool; the stress run in phase3 covers it.
func (f *Feature) backgroundCount() int64 {
	if _, ok := f.seams.Reader.(systemReader); ok {
		return f.seams.ChangeCountFast()
	}
	return f.seams.Reader.ChangeCount()
}

// takeBackground hands the latest background observation to the main
// thread, if one is waiting.
func (f *Feature) takeBackground() (int64, time.Time, bool) {
	f.bgMu.Lock()
	defer f.bgMu.Unlock()
	if !f.bgPending {
		return 0, time.Time{}, false
	}
	f.bgPending = false
	return f.bgCount, f.bgAt, true
}

// Tick reads the pasteboard on the 100 ms clock. The changeCount read is
// cheap, and the activation history attributes a copy to the app that was
// frontmost when it happened even if the user switched immediately after.
//
// A tick can land in the gap between the changeCount bump and the
// pasteboard publishing its types (see clipPublishWait). Such a change is
// kept pending and retried on later ticks instead of being marked handled
// as an empty copy, so a screenshot whose bytes arrive two ticks after the
// bump is still recorded exactly once. A newer change supersedes a pending
// one and is attributed to the app frontmost at its own bump.
func (f *Feature) Tick(now time.Time) {
	if f.halted {
		return
	}
	var count int64
	var changeAt time.Time
	if f.background {
		var ok bool
		count, changeAt, ok = f.takeBackground()
		if !ok {
			if p := f.pending; p != nil && now.Sub(p.seen) < clipPublishWait {
				f.record(now, p.source)
			} else if p != nil {
				f.pending = nil
			}
			return
		}
	} else {
		count, changeAt = f.seams.Reader.ChangeCount(), now
	}
	source := f.sourceFor(changeAt)
	f.advancePoll(changeAt)
	if count != f.count {
		f.pending = nil
		f.count = count
		if f.host.Store() == nil {
			return
		}
		// 记录复制发生的瞬间哪个应用在最前。Rakko 自己处于前台（搜索面板
		// 拿了键盘）时不记来源；被用户排除的应用整条跳过。
		f.record(now, source)
		return
	}
	if p := f.pending; p != nil {
		if now.Sub(p.seen) >= clipPublishWait {
			f.pending = nil
			return
		}
		f.record(now, p.source)
	}
}

// record handles one clipboard change: it adds the copy once the pasteboard
// has published it, and otherwise keeps the change pending (with the source
// app captured at the change itself) until clipPublishWait runs out.
func (f *Feature) record(now time.Time, source string) {
	types := f.seams.Reader.Types()
	// 每次变化只收一条：按来源声明的首选表示取文字或图片，避免双条目。
	switch captureKind(types, source, f.host.ExcludedApps()) {
	case clipNotReady:
		// No declared type yet: the content is still on its way, and reading
		// it — above all the image bytes — would only be wasted work.
		f.await(now, source)
	case clipText:
		text := f.seams.Reader.Text()
		if text == "" {
			f.await(now, source)
			return
		}
		f.pending = nil
		f.host.Changed(f.host.Store().AddClipText(text, source))
		f.host.WarmSource(source)
	case clipImage:
		png := f.seams.Reader.Image()
		if len(png) == 0 {
			f.await(now, source)
			return
		}
		f.pending = nil
		f.host.Changed(f.host.Store().AddClipImage(png, source))
		f.host.WakeOCR()
		f.host.WarmSource(source)
	default:
		// Private or concealed markers, Finder files, unknown types, or an
		// excluded app: nothing will ever be recorded, so handle it now.
		f.pending = nil
	}
}

// await keeps the change pending for the next tick; only the first sighting
// fixes the deadline, so retries cannot extend the wait.
func (f *Feature) await(now time.Time, source string) {
	if f.pending == nil {
		f.pending = &pending{source: source, seen: now}
	}
}

// SkipCurrent marks the clipboard's current contents as handled; used after
// Rakko itself writes to the clipboard so the copy is not recorded again.
// A change still pending from before the write is dropped with it, and so is
// the poller's older observation: otherwise the next tick would take that
// count, roll f.count back and record the copy Rakko just wrote.
// Safe on a nil feature in shells that have not started monitoring yet, and
// on a paused one: with the recorder off there is no count to skip.
func (f *Feature) SkipCurrent() {
	if f == nil || f.halted {
		return
	}
	f.pending = nil
	if f.background {
		// Read and publish the baseline under the same lock the poller
		// holds across its read, so a stale observation can never be
		// written after this skip.
		f.bgMu.Lock()
		f.count = f.seams.Reader.ChangeCount()
		f.bgCount, f.bgPending = f.count, false
		f.bgMu.Unlock()
		return
	}
	f.count = f.seams.Reader.ChangeCount()
}

// clipPublishWait bounds how long a change may stay unreadable before the
// recorder gives up on it. macOS bumps the changeCount before it publishes
// the representations: measured with a 1 ms read-only probe, the clipboard
// showed no declared types at the bump and gained them 20-54 ms later, with
// the PNG bytes of a screenshot arriving still later and without another
// bump. The gap is far below this bound, so a normal copy costs a couple of
// retries while a change that never fills in is dropped within ~1 s.
const clipPublishWait = time.Second

// clipPollInterval is the pasteboard poll. macOS has no change
// notification for the general pasteboard, so the recorder reads
// changeCount on a timer; an idle wake every 100 ms is far cheaper than
// the 30 ms monitoring wake it replaces, and content still lands within
// one poll.
const clipPollInterval = 100 * time.Millisecond

// clipActivationHistory bounds what a source decision has to consider. A
// burst of app switches is enough to find the app before the first one;
// older events cannot describe a copy this poll has not seen yet.
const clipActivationHistory = 16
