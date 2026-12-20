package shell

// Parity between the closed shell and the platform that draws it. These
// tests run wherever the app runs, including Windows, because the simulated
// notch and the countdown wings are exactly the states a camera housing and
// a system-drawn black strip made invisible on macOS.

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	"rakko/internal/settings"
	"rakko/locales"
)

// parityRakko is a closed rakko with the hardware notch's measured box. A
// placeholder window keeps view() on its production path without a window
// server.
func parityRakko() *rakko {
	return &rakko{
		level:      2,
		notchX:     600,
		notchY:     0,
		notchW:     180,
		notchH:     32,
		x:          410,
		y:          0,
		dispBounds: mygo.Rectangle{Width: 1470, Height: 956},
		dispWork:   mygo.Rectangle{Width: 1470, Height: 956},
		settings:   settings.Default(),
		appNames:   map[string]string{},
	}
}

func parityWindow() *rakko {
	a := parityRakko()
	a.win = &mygo.Window{}
	return a
}

// flushToolsLayoutOnCleanup makes a test's data directory safe to delete: an
// interactive tools gesture (a drop that reorders, a resize, a library tile
// dragged into the grid) hands its durable layout.Write to layoutSaveQueue,
// which finishes on its own goroutine. A test that returned first would leave
// that write landing in the directory t.TempDir removes underneath it, so
// every test driving those gestures waits here, before the directory's own
// cleanup runs.
func flushToolsLayoutOnCleanup(t *testing.T, shelves ...*rakko) {
	t.Helper()
	t.Cleanup(func() {
		for _, a := range shelves {
			if a != nil {
				a.flushToolsLayout()
			}
		}
	})
}

// TestClosedCountdownShowsItsWings: the running (and paused) countdown
// shows a ring in the left wing and the remaining time in the right one
// only while the pointer rests on the closed notch, like the music
// wings: peekTarget asks for it through peeking alone, so an unhovered
// countdown leaves the shell at its idle size, and moving away folds
// it back to that size (the frameHold regression of clue #30).
func TestClosedCountdownShowsItsWings(t *testing.T) {
	a := parityWindow()
	a.playerFeature()
	a.clockWidget().SetSounds(func() {}, func() {})
	a.modules = []module{clockModule{host: a}}
	view := newRealTester(a.view, 640, 200)
	view.Frame() // the idle frame the wings grow out of
	baseW, baseH := a.anchorSize()
	if a.fx.peekK != 0 {
		t.Fatalf("the idle shell already peeks at %.2f", a.fx.peekK)
	}
	a.clockWidget().StartTimer(time.Now(), 5*time.Minute)
	for range 80 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.peekK >= 0.01 {
		t.Fatalf("the unhovered countdown opened the closed shell: peekK=%.2f", a.fx.peekK)
	}
	if _, ok := view.Find("5:00"); ok {
		t.Fatalf("the unhovered countdown drew its wings: %v", view.Texts())
	}

	a.peeking = true
	a.invalidatePanelView()
	for range 80 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if 0.99 > a.fx.peekK {
		t.Fatalf("the closed notch never opened for the hovered countdown: peekK=%.2f", a.fx.peekK)
	}
	if a.fx.peekKind != peekTimerWings {
		t.Fatalf("hovered countdown kind = %d, want timer wings", a.fx.peekKind)
	}
	if baseH >= a.fx.h {
		t.Fatalf("the shell did not grow past the anchor's %.0f: h=%.1f", baseH, a.fx.h)
	}
	wantW, _ := a.timerWingsSize()
	if wantW-1 > a.fx.w {
		t.Fatalf("the shell is %.1f wide, the wings need %.1f", a.fx.w, wantW)
	}
	if _, ok := view.Find("5:00"); !ok {
		t.Fatalf("the wings did not draw the remaining time: %v", view.Texts())
	}

	a.peeking = false
	a.invalidatePanelView()
	for range 80 {
		view.Frame()
		view.Advance(16 * time.Millisecond)
	}
	if a.fx.peekK > 0.01 {
		t.Fatalf("the shell stayed open after the hover left: peekK=%.2f", a.fx.peekK)
	}
	if a.fx.h > baseH+1 || a.fx.w > baseW+1 {
		t.Fatalf("the shell did not fold back to its idle size %.0fx%.0f: %.1fx%.1f", baseW, baseH, a.fx.w, a.fx.h)
	}
}

// Download and countdown wings are hover-only, like the music wings:
// unhovered they neither size the shell nor appear in its predicates,
// hovered they take the peek shape (download first), and the resident
// sysmon wings show through them. The one-shot notices (the countdown
// alert, a finished download) still take the shell unhovered.
func TestDownloadAndCountdownWingsShowOnlyOnHover(t *testing.T) {
	a := parityWindow()
	a.playerFeature()
	now := time.Now()
	mountDownloads(a, apptools.NewDownloadsForTest(a, []apptools.DownloadFile{{
		Temp: "/tmp/movie.bin.crdownload", Name: "movie.bin", Target: "/tmp/movie.bin",
		Done: 1024, Mod: now, Rate: 512 * 1024,
	}}))
	a.settings.LiveActivities.Downloads = true
	a.clockWidget().SetSounds(func() {}, func() {})
	view := newRealTester(a.view, 640, 200)

	if !a.downloadRunning() {
		t.Fatal("the fixture download is not running")
	}
	dw, dh := a.downloadShape()
	if w, h := a.peekSize(); w == dw && h == dh {
		t.Fatalf("unhovered download sized the shell to its wings: %.0fx%.0f", w, h)
	}
	if a.shellVisibleOnNotch(now) || a.closedPeekOut(now) || a.overlayWanted() {
		t.Fatalf("unhovered download holds the shell out: visible=%v peekOut=%v overlay=%v",
			a.shellVisibleOnNotch(now), a.closedPeekOut(now), a.overlayWanted())
	}
	view.Frame()
	view.Frame()
	if a.fx.peekKind == peekDownload {
		t.Fatal("unhovered download kind is peekDownload")
	}

	// With the resident sysmon wings on, the unhovered download no
	// longer preempts them (it did when it held the wings itself).
	a.settings.SysMon.WingsEnabled = true
	if !a.sysmonWingsShown() {
		t.Fatal("sysmon wings hidden behind an unhovered download")
	}
	sw, sh := a.sysmonWingsSize()
	if w, h := a.peekSize(); w != sw || h != sh {
		t.Fatalf("unhovered download preempts sysmon wings: peekSize %.0fx%.0f, want sysmon wings %.0fx%.0f", w, h, sw, sh)
	}

	a.peeking = true
	a.invalidatePanelView()
	if w, h := a.peekSize(); w != dw || h != dh {
		t.Fatalf("hovered peekSize %.0fx%.0f, want downloadShape %.0fx%.0f", w, h, dw, dh)
	}
	view.Frame()
	view.Frame()
	if a.fx.peekKind != peekDownload {
		t.Fatalf("hovered download kind = %d, want peekDownload", a.fx.peekKind)
	}
	a.peeking = false
	a.invalidatePanelView()

	a.clockWidget().StartTimer(now, 5*time.Minute)
	if w, h := a.peekSize(); w != sw || h != sh {
		t.Fatalf("unhovered countdown+download peekSize %.0fx%.0f, want sysmon wings through them", w, h)
	}
	a.peeking = true
	a.invalidatePanelView()
	if w, h := a.peekSize(); w != dw || h != dh {
		t.Fatalf("download+countdown hover peekSize %.0fx%.0f, want download wings first", w, h)
	}
	mountDownloads(a, apptools.NewDownloadsForTest(a, nil))
	tw, th := a.timerWingsSize()
	if w, h := a.peekSize(); w != tw || h != th {
		t.Fatalf("hovered countdown peekSize %.0fx%.0f, want timer wings %.0fx%.0f", w, h, tw, th)
	}
	a.clockWidget().PauseTimer(now)
	if w, h := a.peekSize(); w != tw || h != th {
		t.Fatalf("paused countdown peekSize %.0fx%.0f, want timer wings", w, h)
	}
	a.peeking = false
	a.invalidatePanelView()
	if a.timerWingsShown() {
		t.Fatal("an unhovered paused countdown shows its wings")
	}
}

// The alert and the finished-download notice are one-shot takes of the
// closed shell: they appear unhovered, and the notice folds away after
// its hold.
func TestNoticesStillShowUnhovered(t *testing.T) {
	a := parityRakko()
	a.playerFeature()
	now := time.Now()
	a.clockWidget().SetSounds(func() {}, func() {})
	a.clockWidget().StartTimer(now, time.Minute)
	a.clockWidget().Finish(now)
	aw, ah := a.timerAlarmSize()
	if w, h := a.peekSize(); w != aw || h != ah {
		t.Fatalf("countdown alert peekSize %.0fx%.0f unhovered, want %.0fx%.0f", w, h, aw, ah)
	}
	if !a.closedPeekOut(now) {
		t.Fatal("the countdown alert does not hold the closed shell out")
	}
	a.clockWidget().StopTimer(now)

	a.pushDownloaded([]string{"/tmp/movie.bin"}, now)
	ev, ok := a.liveNow(now, true)
	if !ok || ev.kind != liveDownloadDone {
		t.Fatalf("completion notice = %+v ok=%v", ev, ok)
	}
	cw, ch := a.liveShape(ev)
	if w, h := a.peekSize(); w != cw || h != ch {
		t.Fatalf("completion peekSize %.0fx%.0f unhovered, want capsule %.0fx%.0f", w, h, cw, ch)
	}
	if _, ok := a.liveNow(now.Add(30*time.Second), true); ok {
		t.Fatal("the completion notice outlived its hold")
	}
	if w, h := a.peekSize(); w == cw && h == ch {
		t.Fatalf("the completion capsule still sizes the shell after its hold: %.0fx%.0f", w, h)
	}
}

// TestHoverPeekDoesNotRepaintTheHiddenStopwatch: with the panel shut, the
// pointer over the notch opens the peek shell, whose peekView() draws at
// most the countdown's wings — never the stopwatch. Treating the peek as
// the cards being up put the hidden reading back into nextTick() and
// paintKey(), so the still wings repainted once a second under the cursor.
// The open panel's page is where the stopwatch really draws (the band's
// chip and the tools page's card), and there it must keep ticking.
func TestHoverPeekDoesNotRepaintTheHiddenStopwatch(t *testing.T) {
	a := parityRakko()
	a.playerFeature()
	a.clockWidget().SetSounds(func() {}, func() {})
	a.modules = []module{clockModule{host: a}, timerChip{a.clockWidget()}, stopwatchChip{a.clockWidget()}}
	now := time.Now()
	a.clockWidget().StartTimer(now, 5*time.Minute)
	a.clockWidget().PauseTimer(now)
	// 1:05 reads differently from the paused countdown's 5:00.
	a.clockWidget().StartWatch(now.Add(-65 * time.Second))
	a.peeking = true
	if due := a.clockWidget().NextTick(now); !due.IsZero() {
		t.Fatalf("the hovered peek asked for a frame at %v", due)
	}
	a.clockWidget().Tick(now)
	first := a.clockWidget().LastPaint()
	a.clockWidget().Tick(now.Add(time.Second))
	if a.clockWidget().LastPaint() != first {
		t.Fatalf("the hovered wings repainted for a hidden second: %q → %q", first, a.clockWidget().LastPaint())
	}

	// The peek draws the wings and nothing else; the same stopwatch draws
	// its chip once the panel's page is on screen.
	view := newRealTester(a.view, 640, 300)
	view.Frame()
	if texts := strings.Join(view.Texts(), " | "); !strings.Contains(texts, "5:00") {
		t.Fatalf("the hover peek did not draw the countdown's wings: %s", texts)
	} else if strings.Contains(texts, "1:05") {
		t.Fatalf("the hover peek drew the hidden stopwatch: %s", texts)
	}
	a.peeking = false
	a.visible = true
	a.invalidatePanelView()
	view.Frame()
	if texts := strings.Join(view.Texts(), " | "); !strings.Contains(texts, "1:05") {
		t.Fatalf("the open page did not draw the stopwatch's reading: %s", texts)
	}

	// No countdown at all: the peek is the chevron, so a running stopwatch
	// still asks for nothing while only the peek is up.
	b := parityRakko()
	b.playerFeature()
	b.clockWidget().StartWatch(now)
	b.peeking = true
	if due := b.clockWidget().NextTick(now); !due.IsZero() {
		t.Fatalf("the chevron peek asked for the stopwatch's second at %v", due)
	}
	b.clockWidget().Tick(now)
	chevron := b.clockWidget().LastPaint()
	b.clockWidget().Tick(now.Add(time.Second))
	if b.clockWidget().LastPaint() != chevron {
		t.Fatalf("the chevron peek repainted for its hidden second: %q → %q", chevron, b.clockWidget().LastPaint())
	}
}

// TestOpenPageRefreshesTheStopwatchEachSecond: the panel's page draws the
// stopwatch's chip (and the tools card), so its reading must move every
// second there — the page, not the peek, is what keeps the tick awake.
func TestOpenPageRefreshesTheStopwatchEachSecond(t *testing.T) {
	a := parityRakko()
	a.playerFeature()
	now := time.Now()
	a.clockWidget().StartWatch(now)
	a.visible = true
	due := a.clockWidget().NextTick(now)
	if due.IsZero() || due.After(now.Truncate(time.Second).Add(time.Second)) {
		t.Fatalf("the open page never asked for the stopwatch's next second: %v", due)
	}
	a.clockWidget().Tick(now)
	first := a.clockWidget().LastPaint()
	if !strings.Contains(first, "0:00") {
		t.Fatalf("the open page's key lacks the stopwatch's reading: %q", first)
	}
	a.clockWidget().Tick(now.Add(time.Second))
	if a.clockWidget().LastPaint() == first {
		t.Fatalf("the open page kept the stopwatch on %q across the next second", first)
	}
}

// TestClosedWingsAskForTheNextSecond: the wings' reading is a countdown, not
// a still. The monitor tick only repaints when the panel or the hover peek
// shows a clock; the closed notch's wings were not in that list, so the
// reading froze until some other event repainted the strip.
func TestClosedWingsAskForTheNextSecond(t *testing.T) {
	a := parityRakko()
	a.playerFeature()
	now := time.Now()
	a.clockWidget().StartTimer(now, 5*time.Minute)
	due := a.clockWidget().NextTick(now)
	if due.IsZero() || due.After(now.Truncate(time.Second).Add(time.Second)) {
		t.Fatalf("the running wings never ask for the next second: %v", due)
	}
	a.clockWidget().PauseTimer(now)
	if due := a.clockWidget().NextTick(now); !due.IsZero() && due.Before(a.clockWidget().EndsAt()) {
		t.Fatalf("the paused wings keep asking for frames: %v", due)
	}
}

// TestHiddenStopwatchDoesNotRepaintTheClosedWings: a paused countdown's
// wings are a still image, and the closed notch never shows the stopwatch.
// A running stopwatch still woke the tick every second — nextTick asked for
// the next boundary and paintKey carried the hidden reading — so the whole
// strip repainted once a second for a number nobody could see. A running
// countdown's wings must keep moving exactly as before.
func TestHiddenStopwatchDoesNotRepaintTheClosedWings(t *testing.T) {
	a := parityRakko()
	a.playerFeature()
	now := time.Now()
	a.clockWidget().StartTimer(now, 5*time.Minute)
	a.clockWidget().PauseTimer(now)
	a.clockWidget().StartWatch(now)
	if due := a.clockWidget().NextTick(now); !due.IsZero() {
		t.Fatalf("the hidden stopwatch asked for a frame at %v", due)
	}
	a.clockWidget().Tick(now)
	first := a.clockWidget().LastPaint()
	a.clockWidget().Tick(now.Add(time.Second))
	if a.clockWidget().LastPaint() != first {
		t.Fatalf("the closed wings repainted for a hidden second: %q → %q", first, a.clockWidget().LastPaint())
	}

	a.clockWidget().ResumeTimer(now.Add(2 * time.Second))
	at := now.Add(3 * time.Second)
	due := a.clockWidget().NextTick(at)
	if due.IsZero() || due.After(at.Truncate(time.Second).Add(time.Second)) {
		t.Fatalf("the running wings stopped asking for the next second: %v", due)
	}
	a.clockWidget().Tick(at)
	running := a.clockWidget().LastPaint()
	a.clockWidget().Tick(at.Add(time.Second))
	if a.clockWidget().LastPaint() == running {
		t.Fatalf("the running wings kept the reading %q across the next second", running)
	}
}

// TestCountdownReadingAsksForAFrameEachSecond: the drawn reading is a
// countdown, so the tick must ask for a new frame when the second changes.
// It compared a freshly computed key with itself and never asked, which left
// a running countdown (or stopwatch) frozen on screen until something else
// repainted the shell.
func TestCountdownReadingAsksForAFrameEachSecond(t *testing.T) {
	a := parityWindow()
	a.playerFeature()
	now := time.Now()
	a.clockWidget().StartTimer(now, 5*time.Minute)
	a.clockWidget().Tick(now)
	first := a.clockWidget().LastPaint()
	if first == "" {
		t.Fatal("the running countdown never asked for a frame")
	}
	a.clockWidget().Tick(now.Add(time.Second))
	if a.clockWidget().LastPaint() == first {
		t.Fatalf("the reading stayed on %q across the next second", first)
	}
}

// TestDownloadAndCountdownWingClicksOpenPanel: a press delivered to the
// hover wings' own window must open the panel — the wing rows carry
// Clicked -> show(false), so the press opens even when the island press
// path cannot claim it (the press travelled a few points, or landed
// while the wings were still growing past it). Already open, show()
// returns at once: the page never switches (the Mac notch style's
// behaviour, where the press-down already opened the panel).
func TestDownloadAndCountdownWingClicksOpenPanel(t *testing.T) {
	settle := func(view *ui.Tester) {
		for range 80 {
			view.Frame()
			view.Advance(16 * time.Millisecond)
		}
	}
	clickRow := func(t *testing.T, a *rakko, view *ui.Tester, r ui.Rect, what string) {
		t.Helper()
		for _, p := range []struct {
			name string
			x, y float32
		}{
			{"left wing", r.X + liveWingPad + 10, r.Y + r.H/2},
			{"centre", r.X + r.W/2, r.Y + r.H/2},
			{"right wing", r.X + r.W - liveWingPad - 10, r.Y + r.H/2},
		} {
			a.visible, a.focusMode, a.progress = false, false, 0
			a.invalidatePanelView()
			view.Frame()
			view.ClickAt(ui.Point{X: p.x, Y: p.y})
			if !a.visible {
				t.Fatalf("a press on the %s (%s) did not open the panel", what, p.name)
			}
			if a.tab != pageTray || a.currentLevel() != 1 {
				t.Fatalf("a press on the %s (%s) landed on %s (level %d): want the search bar",
					what, p.name, a.tab, a.currentLevel())
			}
		}
	}

	// Download wings.
	a := parityRakko()
	a.playerFeature()
	now := time.Now()
	dl := apptools.NewDownloadsForTest(a, []apptools.DownloadFile{{
		Temp: "/tmp/movie.bin.crdownload", Name: "movie.bin", Target: "/tmp/movie.bin",
		Done: 512, Total: 1024, Mod: now, Rate: 512 * 1024,
	}})
	mountDownloads(a, dl)
	a.settings.LiveActivities.Downloads = true
	view := newRealTester(a.view, 640, 200)
	view.SetLocale("zh-Hans")
	a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
	a.invalidatePanelView()
	settle(view)
	if a.fx.peekKind != peekDownload {
		t.Fatalf("hovered download kind = %d, want peekDownload", a.fx.peekKind)
	}
	dlLabel := apptools.DownloadLabel(locales.In("zh-Hans"), dl.Progress())
	r, ok := view.Find(dlLabel)
	if !ok {
		t.Fatalf("download wings label %q missing; texts=%v", dlLabel, view.Texts())
	}
	clickRow(t, a, view, r, "download wings")

	// Already open: show() is a no-op, so the press-down -> release
	// sequence stays on the page the press-down opened.
	a.level, a.tab = 2, pageTools
	a.show(false)
	if !a.visible || a.level != 2 || a.tab != pageTools {
		t.Fatalf("show on an open panel switched to level %d tab %s", a.level, a.tab)
	}
	a.visible, a.focusMode, a.progress = false, false, 0

	// Countdown wings.
	b := parityRakko()
	b.playerFeature()
	b.clockWidget().SetSounds(func() {}, func() {})
	b.clockWidget().StartTimer(now, 5*time.Minute)
	b.peeking, b.peekProgress, b.peekFrom = true, 1, 1
	bview := newRealTester(b.view, 640, 200)
	bview.SetLocale("zh-Hans")
	settle(bview)
	if b.fx.peekKind != peekTimerWings {
		t.Fatalf("hovered countdown kind = %d, want timer wings", b.fx.peekKind)
	}
	tLabel := locales.In("zh-Hans").TimerChipLabel("5:00")
	tr, ok := bview.Find(tLabel)
	if !ok {
		t.Fatalf("countdown wings label %q missing; texts=%v", tLabel, bview.Texts())
	}
	clickRow(t, b, bview, tr, "countdown wings")
}
