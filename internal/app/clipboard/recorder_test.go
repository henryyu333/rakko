package clipboard

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"rakko/internal/store"
	"rakko/locales"
)

// fakeHost is the shell side of the feature for tests: a temporary store and
// the calls the recorder makes, recorded instead of drawn.
type fakeHost struct {
	st       *store.Store
	excluded []string
	window   bool
	stop     chan struct{}
	changed  int
	warmed   []string
	wokeOCR  bool
	reported []error
}

func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &fakeHost{st: s, stop: make(chan struct{})}
}

func (h *fakeHost) Store() *store.Store       { return h.st }
func (h *fakeHost) ExcludedApps() []string    { return h.excluded }
func (h *fakeHost) ClipboardOn() bool         { return true }
func (h *fakeHost) HasWindow() bool           { return h.window }
func (h *fakeHost) Stop() <-chan struct{}     { return h.stop }
func (h *fakeHost) Wake()                     {}
func (h *fakeHost) Loc() locales.Messages     { return locales.In("zh-Hans") }
func (h *fakeHost) Report(err error)          { h.reported = append(h.reported, err) }
func (h *fakeHost) WarmSource(bundle string)  { h.warmed = append(h.warmed, bundle) }
func (h *fakeHost) WakeOCR()                  { h.wokeOCR = true }
func (h *fakeHost) CopyText(string) bool      { return true }
func (h *fakeHost) CopyItem(store.Item) bool  { return true }
func (h *fakeHost) Hide()                     {}
func (h *fakeHost) PrevApp() int              { return 0 }
func (h *fakeHost) ToastOK(string, time.Time) {}
func (h *fakeHost) Changed(err error) {
	h.changed++
	if err != nil {
		h.reported = append(h.reported, err)
	}
}

// copyEventReader models the pasteboard: changing the reader between ticks
// is macOS publishing a change's types and bytes after its changeCount bump.
type copyEventReader struct {
	serial  int64
	formats []string
	app     string
	value   string
	png     []byte
}

func (b *copyEventReader) ChangeCount() int64 { return b.serial }
func (b *copyEventReader) SourceApp() string  { return b.app }
func (b *copyEventReader) Types() []string    { return b.formats }
func (b *copyEventReader) Text() string       { return b.value }
func (b *copyEventReader) Image() []byte      { return b.png }

// pasteboard types are the platform's own: the recorder hands them to
// platform.ClassifyClipboard, which knows the Mac UTIs and the Windows
// formats by name.
func textTypes() []string {
	if runtime.GOOS == "windows" {
		return []string{"CF_UNICODETEXT"}
	}
	return []string{"public.utf8-plain-text"}
}

func imageTypes() []string {
	if runtime.GOOS == "windows" {
		return []string{"CF_DIB"}
	}
	return []string{"public.png"}
}

func privateTypes() []string {
	if runtime.GOOS == "windows" {
		return []string{"ExcludeClipboardContentFromMonitorProcessing", "CF_UNICODETEXT"}
	}
	return []string{"org.nspasteboard.ConcealedType", "public.utf8-plain-text"}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// newRecorder builds a headless recorder over the fake pasteboard.
func newRecorder(t *testing.T) (*Feature, *fakeHost, *copyEventReader) {
	t.Helper()
	host := newFakeHost(t)
	board := &copyEventReader{app: "com.example.Source"}
	f := NewWithSeams(host, Seams{Reader: board})
	return f, host, board
}

func TestClipboardExcluded(t *testing.T) {
	if excludedApp("", []string{"com.example.App"}) {
		t.Error("an unknown source is never excluded")
	}
	if !excludedApp("com.example.App", []string{"com.example.app"}) {
		t.Error("exclusion matches the bundle id without case")
	}
	if !excludedApp("com.example.App", []string{"  com.example.App "}) {
		t.Error("exclusion ignores padding in the setting")
	}
	if excludedApp("com.example.App", nil) || excludedApp("com.example.Other", []string{"com.example.App"}) {
		t.Error("unlisted apps must not be excluded")
	}
}

func TestClipCaptureHonoursExclusions(t *testing.T) {
	types := textTypes()
	if got := captureKind(types, "com.example.App", []string{"com.example.app"}); got != clipSkip {
		t.Fatalf("excluded app still recorded: %v", got)
	}
	if got := captureKind(types, "com.example.Other", []string{"com.example.app"}); got != clipText {
		t.Fatalf("unlisted app was skipped: %v", got)
	}
	if got := captureKind(imageTypes(), "", nil); got != clipImage {
		t.Fatalf("unknown source image was skipped: %v", got)
	}
}

// Rakko 自己在前台（键盘搜索开着）时，复制不记来源。
func TestCaptureSourceSkipsRakkoItself(t *testing.T) {
	if got := captureSource(42, 42, "local.y3u.rakko"); got != "" {
		t.Fatalf("Rakko frontmost recorded a source: %q", got)
	}
	if got := captureSource(10, 42, "com.example.App"); got != "com.example.App" {
		t.Fatalf("real source dropped: %q", got)
	}
}

// TestClipboardSourceBeforeFirstSwitch: a copy followed by an app switch
// before the next poll belongs to the app the user copied from.
func TestClipboardSourceBeforeFirstSwitch(t *testing.T) {
	now := time.Now()
	m := &Feature{
		tracked:  true,
		front:    "com.example.Editor",
		lastPoll: now.Add(-100 * time.Millisecond),
		active:   []activation{{at: now.Add(-40 * time.Millisecond), prev: "com.example.Editor", next: "com.example.Browser"}},
	}
	m.front = "com.example.Browser"
	if got := m.sourceFor(now); got != "com.example.Editor" {
		t.Fatalf("source = %q, want the app before the switch", got)
	}
}

// TestClipboardSourceWithoutSwitch: no activation in the window leaves the
// frontmost app as the source.
func TestClipboardSourceWithoutSwitch(t *testing.T) {
	now := time.Now()
	m := &Feature{tracked: true, front: "com.example.Editor", lastPoll: now.Add(-100 * time.Millisecond)}
	if got := m.sourceFor(now); got != "com.example.Editor" {
		t.Fatalf("source = %q, want the frontmost app", got)
	}
}

// TestClipboardSourceSwitchBeforePollWindow: a switch seen by an earlier
// poll is already attributed; the next copy belongs to the current app.
func TestClipboardSourceSwitchBeforePollWindow(t *testing.T) {
	now := time.Now()
	m := &Feature{
		tracked:  true,
		front:    "com.example.Browser",
		lastPoll: now.Add(-10 * time.Millisecond),
		active:   []activation{{at: now.Add(-500 * time.Millisecond), prev: "com.example.Editor", next: "com.example.Browser"}},
	}
	if got := m.sourceFor(now); got != "com.example.Browser" {
		t.Fatalf("source = %q, want the current app", got)
	}
}

// TestClipboardSourceConsecutiveSwitches: the app before the first switch
// in the window owns the copy, even when the user kept switching.
func TestClipboardSourceConsecutiveSwitches(t *testing.T) {
	now := time.Now()
	m := &Feature{
		tracked:  true,
		front:    "com.example.Terminal",
		lastPoll: now.Add(-100 * time.Millisecond),
		active: []activation{
			{at: now.Add(-60 * time.Millisecond), prev: "com.example.Editor", next: "com.example.Browser"},
			{at: now.Add(-30 * time.Millisecond), prev: "com.example.Browser", next: "com.example.Terminal"},
		},
	}
	if got := m.sourceFor(now); got != "com.example.Editor" {
		t.Fatalf("source = %q, want the first app before the switches", got)
	}
}

// TestClipboardSourceAdvanceDropsSeenSwitches: once a poll closes the
// window, its activations cannot attribute a later copy.
func TestClipboardSourceAdvanceDropsSeenSwitches(t *testing.T) {
	now := time.Now()
	m := &Feature{
		tracked:  true,
		front:    "com.example.Browser",
		lastPoll: now.Add(-100 * time.Millisecond),
		active:   []activation{{at: now.Add(-50 * time.Millisecond), prev: "com.example.Editor", next: "com.example.Browser"}},
	}
	m.advancePoll(now)
	if len(m.active) != 0 {
		t.Fatalf("old activations survived: %v", m.active)
	}
	if got := m.sourceFor(now.Add(time.Millisecond)); got != "com.example.Browser" {
		t.Fatalf("source = %q, want the current app", got)
	}
}

// TestClipboardSourceSelfCopyHasNoSource: a copy made while Rakko itself
// was frontmost records no source, matching the old direct comparison.
func TestClipboardSourceSelfCopyHasNoSource(t *testing.T) {
	now := time.Now()
	m := &Feature{
		tracked:  true,
		front:    "com.example.Editor",
		lastPoll: now.Add(-100 * time.Millisecond),
		active:   []activation{{at: now.Add(-40 * time.Millisecond), prev: "", next: "com.example.Editor"}},
	}
	if got := m.sourceFor(now); got != "" {
		t.Fatalf("source = %q, want empty for a self copy", got)
	}
}

// TestClipboardBackgroundChangeIsProcessedOnce: the poller only reads the
// counter; the main-thread tick drains one observation, records it, and
// clears the pending flag so the same change is not recorded twice.
func TestClipboardBackgroundChangeIsProcessedOnce(t *testing.T) {
	host := newFakeHost(t)
	board := &copyEventReader{app: "com.example.Source", formats: textTypes(), value: "from background", serial: 1}
	f := NewWithSeams(host, Seams{Reader: board})
	f.count = 0
	f.background, f.bgCount, f.bgAt, f.bgPending = true, 1, time.Now(), true
	f.Tick(time.Now())
	if len(host.st.Items) != 1 || host.st.Items[0].Text != "from background" {
		t.Fatalf("background change not recorded: %+v", host.st.Items)
	}
	if f.bgPending {
		t.Fatal("background observation was not consumed")
	}
	f.Tick(time.Now())
	if len(host.st.Items) != 1 {
		t.Fatalf("the same change was recorded twice: %+v", host.st.Items)
	}
}

// 截图等复制会在 changeCount 跳变后 20-54ms 才公布类型和字节：落在间隙里的
// tick 必须等后续 tick 再读，并记在这次变化发生瞬间的前台应用名下。
func TestClipboardTickWaitsForLateRepresentations(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	board.app = "com.example.Screenshots"
	board.serial++
	f.Tick(now)
	if len(host.st.Items) != 0 {
		t.Fatal("recorded a change whose types had not been published")
	}
	now = now.Add(30 * time.Millisecond)
	f.Tick(now) // still unpublished
	if len(host.st.Items) != 0 {
		t.Fatal("recorded a change without types")
	}
	// The types and PNG bytes arrive without another bump, and the frontmost
	// app has changed meanwhile: the copy still belongs to the bump's app.
	board.formats, board.png = imageTypes(), testPNG(t)
	board.app = "com.example.Other"
	now = now.Add(24 * time.Millisecond)
	f.Tick(now)
	items := host.st.Items
	if len(items) != 1 || items[0].Kind != store.KindImage || items[0].SourceApp != "com.example.Screenshots" {
		t.Fatalf("late screenshot not recorded once with its own source: %+v", items)
	}
	if f.pending != nil {
		t.Fatal("pending change survived being recorded")
	}
	if !host.wokeOCR {
		t.Fatal("the new picture did not wake the screen-text index")
	}
}

// 内容一直不出现时，等待到期就放弃这条变化；之后真正的复制照常记录。
func TestClipboardTickDropsUnreadableChangeAfterDeadline(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	board.serial++
	f.Tick(now)
	if f.pending == nil {
		t.Fatal("an unreadable change was not kept pending")
	}
	now = now.Add(clipPublishWait - 30*time.Millisecond)
	f.Tick(now)
	if f.pending == nil {
		t.Fatal("gave up before the wait ran out")
	}
	now = now.Add(30 * time.Millisecond)
	f.Tick(now)
	if f.pending != nil {
		t.Fatal("pending change outlived the deadline")
	}
	board.serial++
	board.formats, board.value, board.app = textTypes(), "later real copy", "com.example.Editor"
	f.Tick(now.Add(30 * time.Millisecond))
	if len(host.st.Items) != 1 || host.st.Items[0].Text != "later real copy" || host.st.Items[0].SourceApp != "com.example.Editor" {
		t.Fatalf("a real copy after the drop was not recorded: %+v", host.st.Items)
	}
}

// 隐藏/临时类型当场跳过，不进入等待：同一 changeCount 之后出现的文字也不收。
func TestClipboardPrivateTypesHandledWithoutWaiting(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	board.formats, board.value = privateTypes(), "private fixture"
	board.serial++
	f.Tick(now)
	if f.pending != nil {
		t.Fatal("a concealed copy was kept pending")
	}
	board.formats = textTypes()
	f.Tick(now.Add(30 * time.Millisecond))
	if len(host.st.Items) != 0 {
		t.Fatalf("private copy recorded: %+v", host.st.Items)
	}
}

// 等待期间 changeCount 再次跳变：丢掉旧变化，只收新的那份，来源重新取。
func TestClipboardNewerChangeSupersedesPending(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	board.app = "com.example.First"
	board.serial++
	f.Tick(now)
	board.serial++
	board.app = "com.example.Second"
	board.formats, board.value = textTypes(), "second copy"
	f.Tick(now.Add(30 * time.Millisecond))
	items := host.st.Items
	if len(items) != 1 || items[0].Text != "second copy" || items[0].SourceApp != "com.example.Second" {
		t.Fatalf("newer change not recorded alone: %+v", items)
	}
	if f.pending != nil {
		t.Fatal("pending change survived a newer change")
	}
}

// 审查复现：后台轮询已记下更旧的 changeCount（bgPending）而主线程还没取走时，
// Rakko 自己写剪贴板并 SkipCurrent；下一次 tick 不能拿那个旧计数把 f.count
// 退回，再把自己刚写的内容收进历史。
func TestClipboardSkipCurrentDropsStaleBackgroundCount(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	f.background = true
	// The poller saw a change just before Rakko's own write.
	board.serial++
	f.bgMu.Lock()
	f.bgCount, f.bgAt, f.bgPending = board.serial, now, true
	f.bgMu.Unlock()

	// Rakko writes the pasteboard itself, then marks it handled.
	board.serial++
	board.formats, board.value = textTypes(), "written by Rakko"
	f.SkipCurrent()
	f.Tick(now.Add(30 * time.Millisecond))
	if len(host.st.Items) != 0 {
		t.Fatalf("Rakko's own write was recorded: %+v", host.st.Items)
	}
	if f.bgPending {
		t.Fatal("SkipCurrent left the poller's stale observation pending")
	}
}

// staleBackgroundReader is a clipboard whose worker-side changeCount read
// can be held: the poller captures a value, then the main thread writes and
// skips, then the poller delivers its stale observation.
type staleBackgroundReader struct {
	serial    atomic.Int64
	firstRead atomic.Bool
	entered   chan struct{}
	release   chan struct{}
	formats   []string
	value     string
}

// ChangeCount blocks the poller's first read only: SkipCurrent's later read
// must not join that wait, or the two would wake together and hide the
// order the test is about.
func (b *staleBackgroundReader) ChangeCount() int64 {
	n := b.serial.Load()
	if b.firstRead.CompareAndSwap(false, true) {
		select {
		case b.entered <- struct{}{}:
		default:
		}
		<-b.release
	}
	return n
}
func (b *staleBackgroundReader) SourceApp() string { return "com.example.Source" }
func (b *staleBackgroundReader) Types() []string   { return b.formats }
func (b *staleBackgroundReader) Text() string      { return b.value }
func (b *staleBackgroundReader) Image() []byte     { return nil }

// TestClipboardSkipCurrentBeatsThePollersStaleRead: the poller reads the
// change counter before taking bgMu, so its older value can arrive after
// Rakko wrote the pasteboard and SkipCurrent marked it handled. The next
// tick must not roll the count back and record Rakko's own copy.
func TestClipboardSkipCurrentBeatsThePollersStaleRead(t *testing.T) {
	f, host, _ := newRecorder(t)
	board := &staleBackgroundReader{entered: make(chan struct{}, 1), release: make(chan struct{}),
		formats: textTypes(), value: "written by Rakko"}
	board.serial.Store(1)
	f.seams.Reader = board
	f.count, f.bgCount = 1, 1
	f.StartBackground()
	t.Cleanup(f.stopBackground)
	select {
	case <-board.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the background poller never read the clipboard")
	}
	// Stop the ticker after this read: a later poll would read the new
	// count and hide the stale observation this test is about.
	close(f.bgStop)
	f.bgStop = nil

	// Rakko writes the pasteboard itself and marks the result handled.
	board.serial.Store(2)
	done := make(chan struct{})
	go func() {
		f.SkipCurrent()
		close(done)
	}()
	// Let SkipCurrent try to take bgMu; with the fix the poller holds it
	// across the read, so SkipCurrent waits and lands last.
	time.Sleep(50 * time.Millisecond)
	close(board.release)
	<-done
	// The older poller may still be between its read and its lock without
	// the fix; wait for its stale write to show up before ticking.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		f.bgMu.Lock()
		stale := f.bgPending && f.bgCount == 1
		f.bgMu.Unlock()
		if stale {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.Tick(time.Now().Add(30 * time.Millisecond))
	if len(host.st.Items) != 0 {
		t.Fatalf("Rakko's own write was recorded: %+v", host.st.Items)
	}
}

// SkipCurrent 连等待中的变化一起清掉：Rakko 自己写剪贴板后不再回头收它。
func TestClipboardSkipCurrentClearsPending(t *testing.T) {
	f, host, board := newRecorder(t)
	now := time.Unix(1_700_000_000, 0)
	board.serial++
	f.Tick(now)
	if f.pending == nil {
		t.Fatal("an unreadable change was not kept pending")
	}
	f.SkipCurrent()
	if f.pending != nil {
		t.Fatal("SkipCurrent left the pending change behind")
	}
	board.formats, board.png = imageTypes(), testPNG(t)
	f.Tick(now.Add(30 * time.Millisecond))
	if len(host.st.Items) != 0 {
		t.Fatalf("a skipped change was recorded: %+v", host.st.Items)
	}
}

// 纯函数：选择内容到可粘贴内容的映射。
func TestPasteContent(t *testing.T) {
	if _, _, ok := pasteContent(nil); ok {
		t.Fatal("an empty selection is pasteable")
	}
	texts := []store.Item{{Kind: store.KindText, Text: "a"}, {Kind: store.KindText, Text: "b"}}
	joined, many, ok := pasteContent(texts)
	if !ok || !many || joined != "a\nb" {
		t.Fatalf("two texts → %q many=%v ok=%v", joined, many, ok)
	}
	mixed := []store.Item{{Kind: store.KindText, Text: "a"}, {Kind: store.KindImage}}
	if _, _, ok := pasteContent(mixed); ok {
		t.Fatal("a text and an image are pasteable together")
	}
	if _, many, ok := pasteContent(mixed[:1]); !ok || many {
		t.Fatal("one item must pass through untouched")
	}
}

// Pause stops every live part of the recorder at once: the observer goes
// away, the background poller ends, and a change seen but not read is
// dropped. Resume installs the observer again and keeps the switch's off
// period out of the history baseline.
func TestClipboardPauseStopsObserverPollerAndPending(t *testing.T) {
	h := newFakeHost(t)
	h.window = true
	board := &copyEventReader{app: "com.example.Source"}
	observed, stopped := 0, 0
	f := NewWithSeams(h, Seams{
		Reader: board,
		ObserveActiveApp: func(func()) func() {
			observed++
			return func() { stopped++ }
		},
	})
	if !f.tracked || f.stopObserve == nil || observed != 1 {
		t.Fatalf("launch observer = tracked %v stop %v installed %d", f.tracked, f.stopObserve != nil, observed)
	}
	f.StartBackground()
	f.pending = &pending{source: "com.example.Source", seen: time.Now()}
	f.bgMu.Lock()
	f.bgPending = true
	f.bgMu.Unlock()

	f.Pause()
	st := f.State()
	if !st.Paused || st.Polling || st.Observing || st.Pending || st.BackgroundPending {
		t.Fatalf("paused feature still live: %+v", st)
	}
	if f.tracked || stopped != 1 {
		t.Fatalf("pause left the observer: tracked=%v stopped=%d", f.tracked, stopped)
	}
	if !f.NextTick(time.Now()).IsZero() {
		t.Fatal("a paused feature still asked for a tick")
	}

	// A copy made while off moves the pasteboard count; resume takes that
	// count as the baseline instead of backfilling it.
	board.formats, board.value = textTypes(), "during off"
	board.serial = 9
	f.Resume()
	st = f.State()
	if st.Paused || !st.Observing || observed != 2 {
		t.Fatalf("resume did not install the observer: %+v observed=%d", st, observed)
	}
	now := time.Now()
	f.Tick(now)
	if slices.ContainsFunc(h.st.Items, func(it store.Item) bool { return it.Text == "during off" }) {
		t.Fatal("resume backfilled a copy made while off")
	}
	board.formats, board.value = textTypes(), "after on"
	board.serial = 10
	f.Tick(now.Add(time.Second))
	if !slices.ContainsFunc(h.st.Items, func(it store.Item) bool { return it.Text == "after on" }) {
		t.Fatal("a copy after resume was not recorded")
	}
}
