//go:build darwin

package capture

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rakko/internal/store"
)

// testOCR builds a feature with a real clipboard store and synchronous
// recognition: one recognizer, one main-thread dispatch, no pacing.
func testOCR(t *testing.T) (*Feature, *testHost, *store.Store) {
	t.Helper()
	f, h := testFeature(t)
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	h.store = s
	h.visible = true
	f.ocr.interval = -1
	return f, h, s
}

func addClipImage(t *testing.T, s *store.Store, hue uint8) store.Item {
	t.Helper()
	if err := s.AddClipImage(testImagePNG(t, hue), "com.example.Shot"); err != nil {
		t.Fatal(err)
	}
	return s.Items[0]
}

// TestOCRBackfillRecognizesOnce covers the background pass: an old
// clipboard image is recognized on tick, the result is stored, and a
// recognized item is never asked again.
func TestOCRBackfillRecognizesOnce(t *testing.T) {
	f, _, s := testOCR(t)
	addClipImage(t, s, 30)
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) {
		calls++
		return []string{"货架 Hello"}, nil
	}
	f.ocr.tick(time.Now())
	if calls != 1 {
		t.Fatalf("tick should recognize the pending image once, got %d", calls)
	}
	if s.Items[0].OCRText != "货架 Hello" || !s.Items[0].OCRDone {
		t.Fatalf("result not stored: %+v", s.Items[0])
	}
	f.ocr.tick(time.Now())
	if calls != 1 {
		t.Fatalf("recognized image must not be re-recognized")
	}
}

// TestOCRNewestFirst: a fresh capture is recognized before older pending
// ones.
func TestOCRNewestFirst(t *testing.T) {
	f, _, s := testOCR(t)
	addClipImage(t, s, 30) // older
	addClipImage(t, s, 60) // newer ends up at Items[0]
	var order []string
	f.ocr.recognize = func(path string) ([]string, error) {
		order = append(order, path)
		return nil, nil
	}
	f.ocr.tick(time.Now())
	if len(order) != 1 {
		t.Fatalf("one image per tick, got %d", len(order))
	}
	if order[0] != s.Items[0].Path {
		t.Fatalf("newest item must be recognized first")
	}
	f.ocr.tick(time.Now())
	if len(order) != 2 || order[1] != s.Items[1].Path {
		t.Fatalf("then the older one: %v", order)
	}
}

// TestOCRGapPacesRecognition: without spacing a second tick in the same
// interval must not launch another worker.
func TestOCRGapPacesRecognition(t *testing.T) {
	f, _, s := testOCR(t)
	addClipImage(t, s, 30)
	addClipImage(t, s, 60)
	now := time.Now()
	f.ocr.interval = 2 * time.Second
	f.ocr.now = func() time.Time { return now }
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) { calls++; return nil, nil }
	f.ocr.tick(now)
	f.ocr.tick(now)
	if calls != 1 {
		t.Fatalf("the gap must hold the second image back, got %d", calls)
	}
	now = now.Add(3 * time.Second)
	f.ocr.tick(now)
	if calls != 2 {
		t.Fatalf("after the gap the next image runs, got %d", calls)
	}
}

// TestOCRRecognizeErrorSessionOnly: a failed recognition is not retried
// in the same session but the item stays un-done for the next launch.
func TestOCRRecognizeErrorSessionOnly(t *testing.T) {
	f, _, s := testOCR(t)
	addClipImage(t, s, 30)
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) { calls++; return nil, errors.New("vision down") }
	f.ocr.tick(time.Now())
	f.ocr.tick(time.Now())
	if calls != 1 {
		t.Fatalf("failure must not hot-retry, got %d", calls)
	}
	if s.Items[0].OCRDone {
		t.Fatal("a failed recognition must not be marked done")
	}
}

// TestOCRDeletedWhileRecognizing: the item is removed between start and
// finish; the result is dropped without error and without a crash.
func TestOCRDeletedWhileRecognizing(t *testing.T) {
	f, h, s := testOCR(t)
	it := addClipImage(t, s, 30)
	// dispatch is captured so the result lands after the removal.
	var pending func()
	f.ocr.dispatch = func(fn func()) { pending = fn }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"文字"}, nil }
	f.ocr.tick(time.Now())
	if err := s.Remove(it.ID); err != nil {
		t.Fatal(err)
	}
	pending()
	if len(s.Items) != 0 {
		t.Fatal("the removed item must stay removed")
	}
	if h.lastKind == "error" {
		t.Fatalf("a dropped result is not an error: %q", h.lastToast)
	}
}

// TestOCRSnippet covers hit position, ~12-rune context and ellipsis on
// both ends, including a CJK query.
func TestOCRSnippet(t *testing.T) {
	text := strings.Repeat("甲", 20) + "货架 Rakko" + strings.Repeat("乙", 20)
	before, hit, after, ok := ocrSnippet(text, "Rakko")
	if !ok || hit != "Rakko" {
		t.Fatalf("hit missed: %q %q %q", before, hit, after)
	}
	if !strings.HasPrefix(before, "…") || !strings.HasSuffix(after, "…") {
		t.Fatalf("long text must ellipsize both sides: %q / %q", before, after)
	}
	if len([]rune(before)) != 13 || len([]rune(after)) != 13 { // 12 runes + …
		t.Fatalf("context should be ~12 runes: %q / %q", before, after)
	}
	// Start of the text: no leading ellipsis.
	before, hit, after, ok = ocrSnippet("货架上的商品", "货架")
	if !ok || before != "" || hit != "货架" || !strings.HasPrefix(after, "上") {
		t.Fatalf("start hit: %q %q %q", before, hit, after)
	}
	// Case-insensitive on ASCII, unchanged for CJK.
	if _, hit, _, ok = ocrSnippet("TypeScript Notes", "types"); !ok || hit != "TypeS" {
		t.Fatalf("case-insensitive hit: %q", hit)
	}
	if _, _, _, ok = ocrSnippet("没有任何命中", "不存在"); ok {
		t.Fatal("a miss must report ok=false")
	}
	// Newlines flatten for the single-line row.
	before, hit, _, ok = ocrSnippet("第一行\n第二行 hit here", "hit")
	if !ok || !strings.HasSuffix(before, "二行 ") {
		t.Fatalf("multi-line flattening: %q %q", before, hit)
	}
	// A query with consecutive spaces hits the folded text and produces a
	// snippet, never an empty 「图中文字：」 row.
	if _, hit, _, ok := ocrSnippet("货架 图片    文字", "图片    文字"); !ok || hit == "" {
		t.Fatal("a matched query must produce a snippet, not an empty 「图中文字：」")
	}
}

// TestRecognizeCopyRunsRecognizer covers the cold path: the item is
// recognized on demand, copied, and the result persisted for next time.
func TestRecognizeCopyRunsRecognizer(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30)
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) { calls++; return []string{"新鲜识别 Fresh"}, nil }
	f.CopyRecognizedText(s.Items[0])
	if calls != 1 {
		t.Fatalf("recognizer should run once, got %d", calls)
	}
	if len(h.ocrCopied) != 1 || h.ocrCopied[0] != "新鲜识别 Fresh" {
		t.Fatalf("copied %v", h.ocrCopied)
	}
	// The recognized text is also a clipboard capture now, so it sits at
	// the front; the image keeps its written-back result below it.
	if got := s.Items[0]; got.Kind != store.KindText || got.Text != "新鲜识别 Fresh" || got.SourceApp != testClipSourceOCR {
		t.Fatalf("recognized text must land at the front of the clipboard page: %+v", got)
	}
	img := slices.IndexFunc(s.Items, func(x store.Item) bool { return x.Kind == store.KindImage })
	if img < 0 || s.Items[img].OCRText != "新鲜识别 Fresh" || !s.Items[img].OCRDone {
		t.Fatalf("menu recognition must persist: %+v", s.Items)
	}
}

// TestRecognizeCopyNoText shows the 「没有识别到文字」 toast and copies
// nothing when the recognizer finds nothing.
func TestRecognizeCopyNoText(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30)
	f.ocr.recognize = func(string) ([]string, error) { return nil, nil }
	f.CopyRecognizedText(s.Items[0])
	if len(h.ocrCopied) != 0 {
		t.Fatalf("nothing must be copied, got %v", h.ocrCopied)
	}
	if h.lastToast != "没有识别到文字" {
		t.Fatalf("toast: %q", h.lastToast)
	}
}

// TestOCRNeverTwoConcurrent: while one worker is still running the tick
// must not launch another, no matter how many images wait — a 30ms tick
// would otherwise stack every pending recognition at once.
func TestOCRNeverTwoConcurrent(t *testing.T) {
	f, _, s := testOCR(t)
	addClipImage(t, s, 30)
	addClipImage(t, s, 60)
	addClipImage(t, s, 90)
	// Capture the worker instead of running it: the item stays in flight.
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	for i := range 5 {
		f.ocr.tick(time.Now().Add(time.Duration(i) * 3 * time.Second))
	}
	if len(workers) != 1 {
		t.Fatalf("one worker may run at a time, got %d queued launches", len(workers))
	}
	workers[0]()
	if !s.Items[0].OCRDone {
		t.Fatal("the first worker must have recognized the newest image")
	}
	f.ocr.tick(time.Now().Add(30 * time.Second))
	if len(workers) != 2 {
		t.Fatalf("after the first finishes the next may start, got %d", len(workers))
	}
}

// TestOCRMenuWaitsForTheWorker: 「识别文字并复制」 while another
// recognition runs queues ahead of the background backlog, tells the
// user, and copies once its turn comes — never silently dropped.
func TestOCRMenuWaitsForTheWorker(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30)        // the background item (Items[1])
	it2 := addClipImage(t, s, 60) // the menu's item (Items[0])
	addClipImage(t, s, 90)        // more backlog (Items[0] after this)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	var order []string
	f.ocr.recognize = func(path string) ([]string, error) {
		order = append(order, path)
		return []string{"识别到的菜单文字"}, nil
	}
	f.ocr.tick(time.Now())
	if len(workers) != 1 {
		t.Fatalf("first tick starts the background worker, got %d", len(workers))
	}
	f.CopyRecognizedText(it2)
	if len(workers) != 1 {
		t.Fatalf("the menu request must queue behind the running worker, not start a second")
	}
	if !strings.Contains(h.lastToast, "正在识别") {
		t.Fatalf("a queued request must tell the user, status=%q", h.lastToast)
	}
	// The background worker finishes; the queued copy runs before the
	// backlog's next item and copies to the clipboard.
	workers[0]()
	f.ocr.tick(time.Now())
	if len(workers) != 2 {
		t.Fatalf("the queued item must be next, got %d workers", len(workers))
	}
	workers[1]()
	if order[1] != it2.Path {
		t.Fatalf("the queued request must precede the backlog: %v", order)
	}
	if len(h.ocrCopied) != 1 || h.ocrCopied[0] != "识别到的菜单文字" {
		t.Fatalf("the queued copy must land on the clipboard, got %v", h.ocrCopied)
	}
	if !strings.Contains(h.lastToast, "已复制识别出的文字") {
		t.Fatalf("completion toast missing: %q", h.lastToast)
	}
}

// TestOCRBusySaysSo: the same item asked while its own worker runs gets
// the busy toast instead of silence.
func TestOCRBusySaysSo(t *testing.T) {
	f, h, s := testOCR(t)
	it := addClipImage(t, s, 30)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	f.ocr.tick(time.Now())
	f.CopyRecognizedText(it)
	if h.lastToast != "正在识别，请稍候" {
		t.Fatalf("a busy item must show the busy hint, got %q", h.lastToast)
	}
	if len(h.ocrCopied) != 0 || len(workers) != 1 {
		t.Fatal("nothing may copy or run while the item is mid-recognition")
	}
}

// TestOCRAbortClearsInflight: a worker that sees the stop channel before
// recognizing releases the item's in-flight mark.
func TestOCRAbortClearsInflight(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30)
	close(h.stop)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) { calls++; return nil, nil }
	f.ocr.tick(time.Now())
	if len(workers) != 1 {
		t.Fatal("the worker must have been launched")
	}
	workers[0]()
	if calls != 0 {
		t.Fatal("a stopped app must not run the recognizer")
	}
	if f.ocr.inflight[s.Items[0].ID] {
		t.Fatal("an aborted worker must drop its in-flight mark")
	}
}

// TestOCRQueuedItemDeletedSaysCancelled: a queued 「识别文字并复制」 whose
// image is deleted before its turn must call the callback so the user
// hears a definite outcome — never the promised copy hanging forever.
func TestOCRQueuedItemDeletedSaysCancelled(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30) // background item, recognized first below
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	f.ocr.tick(time.Now()) // the background worker occupies the recognizer
	it2 := addClipImage(t, s, 60)
	f.CopyRecognizedText(it2) // queues behind the running worker
	if len(f.ocr.pending) != 1 {
		t.Fatalf("the request must queue, pending=%d", len(f.ocr.pending))
	}
	if err := s.Remove(it2.ID); err != nil {
		t.Fatal(err)
	}
	workers[0]()
	f.ocr.tick(time.Now())
	if !strings.Contains(h.lastToast, "未复制") {
		t.Fatalf("the queued request died silently: status=%q", h.lastToast)
	}
	if len(h.ocrCopied) != 0 {
		t.Fatalf("a deleted image's text must not be copied, got %v", h.ocrCopied)
	}
}

// TestOCRDeletedMidRecognitionDoesNotCopy: the image is removed while its
// worker runs; the callback must not fall through to the copy path with
// the dead item's text.
func TestOCRDeletedMidRecognitionDoesNotCopy(t *testing.T) {
	f, h, s := testOCR(t)
	addClipImage(t, s, 30)
	it := addClipImage(t, s, 60)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"不应复制的文字"}, nil }
	f.CopyRecognizedText(it)
	if len(workers) != 1 {
		t.Fatalf("the menu request starts one worker, got %d", len(workers))
	}
	if err := s.Remove(it.ID); err != nil {
		t.Fatal(err)
	}
	workers[0]()
	if len(h.ocrCopied) != 0 {
		t.Fatalf("a deleted image's text was copied anyway: %v", h.ocrCopied)
	}
	if !strings.Contains(h.lastToast, "未复制") {
		t.Fatalf("the deletion must be reported, not the success toast: %q", h.lastToast)
	}
	if _, err := os.Stat(it.Path); err == nil {
		t.Fatal("the managed file is gone with its item — the result path must not read it")
	}
}

// TestOCRDeletedItemIsNotRememberedFailed: deleting an image mid-run is a
// cancellation, not a failure — the next capture of the same bytes (same
// content id) must be recognized, not skipped for the rest of the session.
func TestOCRDeletedItemIsNotRememberedFailed(t *testing.T) {
	f, _, s := testOCR(t)
	it := addClipImage(t, s, 30)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	f.CopyRecognizedText(it)
	if err := s.Remove(it.ID); err != nil {
		t.Fatal(err)
	}
	workers[0]()
	if f.ocr.failed[it.ID] {
		t.Fatal("a deleted item is a cancellation, not a recognition failure")
	}
	// A new capture of the same content gets the same id; it must be picked up.
	if err := s.AddClipImage(testImagePNG(t, 30), "com.example.Shot"); err != nil {
		t.Fatal(err)
	}
	if len(s.Items) == 0 || !f.ocr.needs(s.Items[0]) {
		t.Fatal("the re-added image must need recognition again")
	}
}

// TestOCRDeletedAndErroredIsNotRememberedFailed: a recognition that errors
// AND finds its item gone must not poison the id either — only genuine
// failures on a live item belong in failed[].
func TestOCRDeletedAndErroredIsNotRememberedFailed(t *testing.T) {
	f, _, s := testOCR(t)
	it := addClipImage(t, s, 30)
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return nil, errors.New("vision lost") }
	f.CopyRecognizedText(it)
	if err := s.Remove(it.ID); err != nil {
		t.Fatal(err)
	}
	workers[0]()
	if f.ocr.failed[it.ID] {
		t.Fatal("a deleted item's failure is still a cancellation for retry purposes")
	}
}

// A menu request queued behind a worker still runs after the background
// pass went idle: idle means "history has nothing", not "nothing at all".
func TestOCRQueuedMenuRequestRunsAfterIdle(t *testing.T) {
	f, h, s := testOCR(t)
	// Tray images are never picked up by the background pass, so it goes
	// idle with them waiting for the menu.
	if err := s.AddImage(testImagePNG(t, 30)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddImage(testImagePNG(t, 60)); err != nil {
		t.Fatal(err)
	}
	first, second := s.Items[1], s.Items[0]
	f.ocr.tick(time.Now())
	if !f.ocr.idle {
		t.Fatal("an empty background scan did not go idle")
	}
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	f.CopyRecognizedText(first)
	f.CopyRecognizedText(second)
	if len(workers) != 1 {
		t.Fatalf("the first request starts one worker, got %d", len(workers))
	}
	if at := f.ocr.nextTick(time.Now()); at.IsZero() {
		t.Fatal("a queued request left the index with no deadline; the monitor will never tick it")
	}
	workers[0]()
	f.ocr.tick(time.Now())
	if len(workers) != 2 {
		t.Fatal("the queued request stayed stuck after the idle pass")
	}
	workers[1]()
	if len(h.ocrCopied) != 2 {
		t.Fatalf("copied %v, want both results", h.ocrCopied)
	}
}

// TestOCRIdleSkipsHistoryUntilWoken: once a full scan found nothing, a
// tick must not walk the history again; a new capture wakes the pass.
func TestOCRIdleSkipsHistoryUntilWoken(t *testing.T) {
	f, h, s := testOCR(t)
	h.visible = false
	f.ocr.tick(time.Now())
	if !f.ocr.idle {
		t.Fatal("an empty scan did not go idle")
	}
	addClipImage(t, s, 30)
	calls := 0
	f.ocr.recognize = func(string) ([]string, error) { calls++; return nil, nil }
	f.ocr.tick(time.Now())
	if calls != 0 {
		t.Fatal("idle tick walked the history")
	}
	f.WakeOCR()
	f.ocr.tick(time.Now())
	if calls != 1 {
		t.Fatalf("woken tick did not recognize the new image: %d calls", calls)
	}
}

// TestOCRQueuedMenuRequestWakesMonitor: a request queued while the
// background pass is idle must clear idle, wake the monitor and leave a
// deadline; otherwise it waits forever with the menu entry grey.
func TestOCRQueuedMenuRequestWakesMonitor(t *testing.T) {
	f, h, s := testOCR(t)
	if err := s.AddImage(testImagePNG(t, 30)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddImage(testImagePNG(t, 60)); err != nil {
		t.Fatal(err)
	}
	first, second := s.Items[1], s.Items[0]
	f.ocr.tick(time.Now())
	if !f.ocr.idle {
		t.Fatal("an empty background scan did not go idle")
	}
	var workers []func()
	f.ocr.run = func(fn func()) { workers = append(workers, fn) }
	f.ocr.recognize = func(string) ([]string, error) { return []string{"字"}, nil }
	f.CopyRecognizedText(first)
	if len(workers) != 1 {
		t.Fatalf("the first menu request did not start a worker: %d", len(workers))
	}
	f.CopyRecognizedText(second)
	if f.ocr.idle {
		t.Fatal("queuing the second request left the background pass idle")
	}
	if h.wakes != 1 {
		t.Fatalf("queuing a menu request woke the monitor %d time(s), want 1", h.wakes)
	}
	if at := f.ocr.nextTick(time.Now()); at.IsZero() {
		t.Fatal("a queued request left the index with no deadline; the monitor will never tick it")
	}
	workers[0]()
	f.ocr.tick(time.Now())
	if len(workers) != 2 {
		t.Fatalf("the queued request never got a worker: %d launches", len(workers))
	}
	workers[1]()
	if len(h.ocrCopied) != 2 {
		t.Fatalf("both menu requests must copy, got %v", h.ocrCopied)
	}
}
