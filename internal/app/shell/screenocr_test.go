//go:build darwin

package shell

// 「框选文字」 as the shell sees it: the permission card on the page, the
// capture round's status lines, the clipboard copy, and the relaunch step.
// The recognizer's own queue lives in internal/app/capture.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appcapture "rakko/internal/app/capture"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
	"rakko/locales"
)

func writePixelPNG(t *testing.T, path string) {
	t.Helper()
	// The recognizer is stubbed in these tests; the file only has to exist
	// and be non-empty for the flow to read it as a captured region.
	if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// recordClipFunc adapts a func to the clipWriter seam.
type recordClipFunc func(text string) error

func (f recordClipFunc) writeText(text string) error { return f(text) }
func (f recordClipFunc) writeImage([]byte) error     { return nil }

// 无权限 → 说明卡：预检 false 时展开面板、出说明卡，绝不调用截屏或申请。
func TestScreenOCRWithoutPermissionShowsSheet(t *testing.T) {
	called := false
	a := &rakko{store: nil}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
		s.OCRCapture = func(string) error { called = true; return nil }
	})
	f.StartScreenOCR()
	if !f.SheetUp() {
		t.Fatal("permission card not armed")
	}
	if !a.visible {
		t.Fatal("panel did not open for the permission card")
	}
	if called {
		t.Fatal("capture ran without permission")
	}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	for _, want := range []string{"屏幕录制", "打开系统设置", "取消"} {
		if !view.HasText(want) {
			t.Fatalf("sheet missing %q", want)
		}
	}
}

// A hover peek or a fold in flight is not an open panel: the permission
// card still needs the real panel to show on.
func TestScreenOCRWithoutPermissionOpensAPeekingPanel(t *testing.T) {
	a := &rakko{peeking: true}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
	})
	f.StartScreenOCR()
	if !f.SheetUp() {
		t.Fatal("permission card not armed")
	}
	if !a.visible {
		t.Fatal("a peeking notch kept the permission card from opening the panel")
	}
}

// 「取消」关掉说明卡；再次触发仍是无权限路径，重新出卡。
func TestScreenOCRSheetCancel(t *testing.T) {
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
	})
	f.StartScreenOCR()
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if err := view.Click("取消"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	if f.SheetUp() {
		t.Fatal("cancel left the card up")
	}
}

// 「打开系统设置」走到用户主动申请那一处；授权前卡不消失。
func TestScreenOCRSheetGrantButton(t *testing.T) {
	asked := false
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
		s.OCRGrant = func() bool { asked = true; return false }
	})
	f.StartScreenOCR()
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if err := view.Click("打开系统设置"); err != nil {
		t.Fatalf("grant click: %v", err)
	}
	if !asked {
		t.Fatal("grant button did not request the permission")
	}
	if !f.SheetUp() {
		t.Fatal("card dismissed before the grant actually landed")
	}
}

// 有权限 → 收起面板（若开着）→ 系统框选 → 识别 → 复制，胶囊文案带字数。
func TestScreenOCRCopiesRecognizedText(t *testing.T) {
	var copied atomic.Value
	a := &rakko{visible: true, tab: pageTray}
	a.write = recordClipFunc(func(text string) error { copied.Store(text); return nil })
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error {
			writePixelPNG(t, path)
			return nil
		}
		s.OCRRecognize = func(string) ([]string, error) { return []string{"会议纪要", "第二阶段"}, nil }
	})
	f.StartScreenOCR()
	if a.visible {
		t.Fatal("panel stayed open over the region pick")
	}
	if f.Scanning() {
		t.Fatal("round did not finish")
	}
	if got, _ := copied.Load().(string); got != "会议纪要\n第二阶段" {
		t.Fatalf("clipboard got %q", got)
	}
	if a.status != "已复制识别出的文字 · 9 字" {
		t.Fatalf("status = %q", a.status)
	}
	if a.statusKind != statusOK {
		t.Fatalf("status kind = %v", a.statusKind)
	}
}

func TestScreenOCRCancelStaysSilent(t *testing.T) {
	for name, capture := range map[string]func(string) error{
		"no file":      func(string) error { return nil },
		"capture fail": func(string) error { return errors.New("denied") },
		"empty file": func(path string) error {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := &rakko{}
			f := captureTestFeature(t, a, func(s *appcapture.Seams) {
				s.OCRPreflight = func() bool { return true }
				s.OCRCapture = capture
			})
			f.StartScreenOCR()
			if a.status != "" {
				t.Fatalf("cancel reported %q", a.status)
			}
			if f.Scanning() {
				t.Fatalf("round stuck busy")
			}
		})
	}
}

// 识别不出文字 → 白点「没有识别到文字」，剪贴板不动。
func TestScreenOCRNoText(t *testing.T) {
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) { return nil, nil }
	})
	f.StartScreenOCR()
	if a.status != "没有识别到文字" || a.statusKind != statusInfo {
		t.Fatalf("status = %q kind %v", a.status, a.statusKind)
	}
}

func TestScreenOCRRecognizeError(t *testing.T) {
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) { return nil, errors.New("vision busy") }
	})
	f.StartScreenOCR()
	if !strings.Contains(a.status, "vision busy") || a.statusKind != statusErr {
		t.Fatalf("status = %q kind %v", a.status, a.statusKind)
	}
}

// 同一时间只跑一轮：第二次触发被吞掉。说明卡在场时也不起新一轮，
// 即使权限已经到手。
func TestScreenOCRIgnoresReentrancy(t *testing.T) {
	var runs atomic.Int32
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRWork = func(func()) { runs.Add(1) /* worker never runs: round stays busy */ }
	})
	f.StartScreenOCR()
	f.StartScreenOCR()
	if got := runs.Load(); got != 1 {
		t.Fatalf("second trigger started another round: %d workers", got)
	}

	// The permission card owns the key: it switches steps, never starts a
	// round even when the preflight now says yes.
	granted := false
	b := &rakko{}
	g := captureTestFeature(t, b, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return granted }
		s.OCRWork = func(func()) { runs.Add(1) }
	})
	g.StartScreenOCR()
	if !g.SheetUp() {
		t.Fatal("the permission card did not arm")
	}
	granted = true
	g.StartScreenOCR()
	if got := runs.Load(); got != 1 {
		t.Fatalf("a trigger with the card up started a round: %d workers", got)
	}
	if !g.SheetUp() {
		t.Fatal("the trigger closed the permission card")
	}
}

// follow() 的进行中胶囊：排队超过 250ms 的框选让刘海长出橙点呼吸行；
// 结果落地后 live 清空，判定胶囊不受影响。
func TestScreenOCRCapsuleFollowsTheRound(t *testing.T) {
	start := time.Now()
	a := &rakko{}
	var run func()
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) { return nil, nil }
		s.OCRWork = func(fn func()) { run = fn }
	})
	now := start.Add(appcapture.OCRProgressDelay + time.Millisecond)
	a.fb.follow(a, now) // nothing running: capsule empty
	if a.fb.text != "" {
		t.Fatalf("idle follow said %q", a.fb.text)
	}
	f.StartScreenOCR()
	if run == nil {
		t.Fatal("the round did not start its worker")
	}
	now = time.Now().Add(appcapture.OCRProgressDelay + time.Millisecond)
	a.fb.follow(a, now)
	if !a.fb.live || a.fb.text != a.appLoc().OcrProgress() {
		t.Fatalf("progress not live: %q live=%v", a.fb.text, a.fb.live)
	}
	if a.fb.color() != fbOrange || a.fb.glyph() != "…" {
		t.Fatalf("progress not the breathing orange dot")
	}
	// A toast already up keeps the capsule for its span.
	b := &rakko{capture: f}
	b.fb.show("已复制", statusOK, now.Add(3*time.Second), now)
	b.fb.follow(b, now)
	if b.fb.text != "已复制" || b.fb.live {
		t.Fatalf("toast lost the capsule: %q live=%v", b.fb.text, b.fb.live)
	}
	// Round over → the live line clears; the result toast may take its
	// place.
	run()
	a.fb.follow(a, now.Add(time.Second))
	if a.fb.live || a.fb.text == a.appLoc().OcrProgress() {
		t.Fatalf("progress outlived the round: %q live=%v", a.fb.text, a.fb.live)
	}
}

// 后台索引占着识别锁时框选照样排队：worker 真的并发跑，识别桩在锁内
// 阻塞 → 结果照旧落到剪贴板。
func TestScreenOCRQueuesBehindTheIndex(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	dispatch := make(chan func(), 8)
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) {
			close(entered)
			<-release
			return []string{"排队也到"}, nil
		}
		s.OCRWork = func(fn func()) { go fn() }
		s.OCRDispatch = func(fn func()) { dispatch <- fn }
	})
	done := make(chan struct{})
	var copied atomic.Value
	a.write = recordClipFunc(func(text string) error { copied.Store(text); close(done); return nil })
	f.StartScreenOCR()
	select {
	case fn := <-dispatch:
		fn() // the start itself is dispatched; its worker then blocks in recognition
	case <-time.After(3 * time.Second):
		t.Fatal("the start never reached the main thread")
	}
	<-entered
	select {
	case <-done:
		t.Fatal("recognition result raced ahead of the lock holder")
	case <-time.After(80 * time.Millisecond):
	}
	close(release)
	deadline := time.After(3 * time.Second)
	for {
		select {
		case fn := <-dispatch:
			fn()
		case <-done:
			if got, _ := copied.Load().(string); got != "排队也到" {
				t.Fatalf("clipboard got %q", got)
			}
			wait := time.After(3 * time.Second)
			for f.Scanning() {
				select {
				case <-wait:
					t.Fatal("round stuck busy")
				case <-time.After(5 * time.Millisecond):
				}
			}
			return
		case <-deadline:
			t.Fatal("queued round never finished")
		}
	}
}

// 截屏的临时文件用完即删。
func TestScreenOCRCleansTheShot(t *testing.T) {
	var seen string
	a := &rakko{}
	a.write = recordClipFunc(func(string) error { return nil })
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error {
			seen = path
			writePixelPNG(t, path)
			return nil
		}
		s.OCRRecognize = func(string) ([]string, error) { return []string{"x"}, nil }
	})
	f.StartScreenOCR()
	if seen == "" || !strings.HasPrefix(seen, filepath.Join(os.TempDir(), "rakko-ocr-")) {
		t.Fatalf("shot path = %q", seen)
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Fatalf("shot file left behind: %v", err)
	}
}

// 框选进行中把图片拖到「框选文字」卡：不开第二轮、不把进行中的
// 标志提前清掉。
func TestCopyDroppedTextDuringScanIsRefused(t *testing.T) {
	var workers []func()
	a := &rakko{}
	a.write = recordClipFunc(func(string) error { return nil })
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRWork = func(fn func()) { workers = append(workers, fn) }
		s.OCRCapture = func(path string) error {
			writePixelPNG(t, path)
			return nil
		}
		s.OCRRecognize = func(string) ([]string, error) { return []string{"字"}, nil }
	})
	f.StartScreenOCR() // 第一轮框选：worker 被扣住
	if len(workers) != 1 || !f.Scanning() {
		t.Fatalf("first round did not arm: workers=%d scan=%v", len(workers), f.Scanning())
	}
	_, firstRun, live := f.LiveStatus(time.Now().Add(appcapture.OCRProgressDelay))
	if !live || firstRun == nil {
		t.Fatal("first round has no live progress token")
	}
	f.CopyDroppedText([]string{"/tmp/drop.png"})
	if len(workers) != 1 {
		t.Fatalf("a dropped image started a second round: workers=%d", len(workers))
	}
	if _, afterDrop, live := f.LiveStatus(time.Now().Add(appcapture.OCRProgressDelay)); !live || afterDrop != firstRun {
		t.Fatalf("a refused drop changed the round: token %v -> %v live=%v", firstRun, afterDrop, live)
	}
	if !f.Scanning() {
		t.Fatal("the in-flight round lost its busy flag")
	}
	if a.status != "正在识别，请稍候" {
		t.Fatalf("refused drop gave %q, want the busy hint", a.status)
	}
	// 放行第一轮：旧代码下被拖入起出的第二个 worker 此时仍排队，
	// finishScreenOCR 会把标志清掉而留下一个在跑的轮次。
	workers[0]()
	if len(workers) != 1 {
		t.Fatalf("refused drop still queued a worker: %d", len(workers))
	}
	if f.Scanning() {
		t.Fatal("the one round that ran could not finish")
	}
}

// The card's second step: after 打开系统设置 the same card says the grant
// needs a relaunch, offers the Settings page's own button, and keeps the
// cancel. The card keeps its shape — one title line and one button row.
func TestScreenOCRSheetRelaunchStep(t *testing.T) {
	a := &rakko{dataDir: t.TempDir(), settings: settings.Default()}
	seams := appprefs.DefaultSeams()
	seams.RelaunchExecutable = func() (string, error) { return "/tmp/Rakko", nil }
	seams.RelaunchStart = func(appprefs.RelaunchPlan) error { return nil }
	quit := false
	seams.RelaunchQuit = func() { quit = true }
	a.prefsFeature().SetSeamsForTest(seams)
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
		s.OCRGrant = func() bool { return false }
	})
	f.StartScreenOCR()
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	l := locales.In("")
	before, okBefore := view.Find(l.Cancel())
	if err := view.Click(l.OcrOpenSettings()); err != nil {
		t.Fatalf("grant click: %v", err)
	}
	view.Frame()
	if !view.HasText(l.PermRelaunchStep()) || !view.HasText(l.PermRelaunchButton()) {
		t.Fatalf("the second step is missing; texts=%v", view.Texts())
	}
	if view.HasText(l.OcrOpenSettings()) {
		t.Fatalf("the first step is still drawn; texts=%v", view.Texts())
	}
	after, okAfter := view.Find(l.Cancel())
	if okBefore && okAfter && (before.Y != after.Y || before.H != after.H) {
		t.Fatalf("the card grew between its steps: cancel %+v -> %+v", before, after)
	}
	if err := view.Click(l.PermRelaunchButton()); err != nil {
		t.Fatalf("relaunch click: %v", err)
	}
	if !quit {
		t.Fatal("the relaunch button did not restart the app")
	}
}

// The capture keys are not swallowed while the card is up: a new attempt
// updates which permission the card explains.
func TestScreenOCRSheetFollowsNewAttempts(t *testing.T) {
	a := &rakko{}
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return false }
		s.OCRGrant = func() bool { return false }
	})
	f.StartScreenOCR()
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	l := locales.In("")
	if !view.HasText(l.OcrPermissionTitle()) {
		t.Fatalf("first card is not the capture-text one; texts=%v", view.Texts())
	}
	f.StartScreenshotNow()
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if !f.SheetUp() || !view.HasText(l.ShotPermissionTitle()) {
		t.Fatalf("the screenshot key did not switch the card; texts=%v", view.Texts())
	}
	a.startScreenOCR()
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if !f.SheetUp() || !view.HasText(l.OcrPermissionTitle()) {
		t.Fatalf("the capture-text key did not switch the card back; texts=%v", view.Texts())
	}
	// 打开系统设置 moves the card to its relaunch step; the capture-text
	// key must start it over at the first step, not leave it saying
	// 「重新打开」.
	if err := view.Click(l.OcrOpenSettings()); err != nil {
		t.Fatalf("grant click: %v", err)
	}
	view.Frame()
	if !view.HasText(l.PermRelaunchStep()) {
		t.Fatalf("the card did not reach its relaunch step; texts=%v", view.Texts())
	}
	a.startScreenOCR()
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if !f.SheetUp() || !view.HasText(l.OcrPermissionTitle()) || view.HasText(l.PermRelaunchStep()) {
		t.Fatalf("the capture-text key kept the relaunch step; texts=%v", view.Texts())
	}
}

// The progress timer fires off the main thread; its wake reaches the
// monitor through the shell. The repaint inside the same dispatched
// callback is counted in internal/app/capture's status test.
func TestScreenOCRProgressTimerDispatchesTheWake(t *testing.T) {
	var fire func()
	a := &rakko{}
	a.monitorStarted.Store(true)
	a.wakeMainFn = func(fn func()) { fn() }
	var wakes, dispatches int
	a.monitorRunFn = func() { wakes++ }
	f := captureTestFeature(t, a, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRWork = func(func()) {}
		s.OCRDispatch = func(fn func()) { dispatches++; fn() }
		s.OCRAfter = func(_ time.Duration, fn func()) *time.Timer {
			fire = fn
			return time.NewTimer(time.Hour)
		}
	})
	f.StartScreenOCR()
	if fire == nil {
		t.Fatal("the round armed no progress timer")
	}
	before := dispatches
	fire()
	if dispatches != before+1 || wakes != 1 {
		t.Fatalf("timer dispatched %d times and woke the monitor %d times, want 1 and 1",
			dispatches-before, wakes)
	}
}
