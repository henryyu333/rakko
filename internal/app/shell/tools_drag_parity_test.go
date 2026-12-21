package shell

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
	"rakko/internal/settings"
)

func TestToolsDragActiveKeepsOverlayAcceptsMouse(t *testing.T) {
	a := parityWindow()
	oldCursor := launchSeams.CursorPoint
	defer func() { launchSeams.CursorPoint = oldCursor }()

	// Park pointer outside the panel shell.
	far := mygo.Point{X: a.dispBounds.Width - 5, Y: a.dispBounds.Height - 5}
	launchSeams.CursorPoint = func() mygo.Point { return far }

	a.setTab(pageTools)
	a.ensurePages()
	a.winH = 1
	a.visible = true
	a.fx.openK = 1
	a.fx.w, a.fx.h = a.shellSize(1, 0, 0, 0, 0)
	p := a.toolsPage()

	if a.overlayAcceptsMouse() {
		t.Fatal("idle panel outside shell unexpectedly accepts mouse")
	}

	p.Press = &apptools.Press{ID: "zip", Dragging: true}
	if got := a.overlayAcceptsMouse(); got != toolsDragKeepsMouse {
		t.Fatalf("during active card drag outside panel: overlayAcceptsMouse=%v, want %v", got, toolsDragKeepsMouse)
	}

	p.Press = nil
	p.RS = &apptools.Resize{ID: "playing"}
	if got := a.overlayAcceptsMouse(); got != toolsDragKeepsMouse {
		t.Fatalf("during active resize outside panel: overlayAcceptsMouse=%v, want %v", got, toolsDragKeepsMouse)
	}

	p.RS = nil
	if a.overlayAcceptsMouse() {
		t.Fatal("after drag ended outside panel: overlayAcceptsMouse stayed true")
	}
}

func TestSyncDragPreviewSkipsRedundantFrameUpdates(t *testing.T) {
	a := parityWindow()
	a.winH = 1
	oldDisplays := launchSeams.PinDisplays
	oldFrame := launchSeams.SetNativeWindowFrame
	defer func() {
		launchSeams.PinDisplays = oldDisplays
		launchSeams.SetNativeWindowFrame = oldFrame
	}()
	launchSeams.PinDisplays = func() []mygo.Display {
		return []mygo.Display{{ID: 1, Primary: true, Bounds: a.dispBounds, WorkArea: a.dispBounds}}
	}
	var frameCalls int
	launchSeams.SetNativeWindowFrame = func(uintptr, int, int, int, int) { frameCalls++ }

	page := a.toolsPage()
	page.Preview.It = &apptools.PreviewRef{Item: shellPreview{it: &pinItem{owner: a, cardID: "zip", span: 1, cardW: pinCardW, frame: mygo.Rectangle{X: 100, Y: 100, Width: pinCardW, Height: pinCardH}}}}
	cursor := mygo.Point{X: 300, Y: 300}
	page.SyncPreviewForTest(layout.Card{ID: "zip", Span: 1, Rows: 1}, pinCardW, 20, 20, 100, 84, cursor, false, 2.31, 1, 1, time.Time{}, 1, false, time.Now())
	if it := page.Preview.It.Item.(shellPreview).it; it.tilt != 2.31 {
		t.Fatalf("syncDragPreviewMorph tilt=%v, want 2.31", it.tilt)
	}
	callsAfterFirst := frameCalls
	// Calling again with identical cursor and tilt must not issue another SetWindowFrame.
	page.SyncPreviewForTest(layout.Card{ID: "zip", Span: 1, Rows: 1}, pinCardW, 20, 20, 100, 84, cursor, false, 2.31, 1, 1, time.Time{}, 1, false, time.Now())
	if frameCalls != callsAfterFirst {
		t.Fatalf("redundant syncDragPreviewMorph called SetWindowFrame %d -> %d times", callsAfterFirst, frameCalls)
	}
}

func TestToolsDeferredWriteCoalescesAndFlushesLatest(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var writes []string
	var q layoutSaveQueue
	q.write = func(d string, l layout.Layout) error {
		writes = append(writes, l.Cards[0].ID)
		if len(writes) == 1 {
			close(started)
			<-release
		}
		return layout.Write(d, l)
	}

	a := parityWindow()
	a.dataDir = dir
	a.toolsSave = &q

	cards := slices.Clone(a.toolsLayout().Cards)
	if len(cards) < 3 {
		t.Fatalf("need at least 3 default cards, got %d", len(cards))
	}
	firstMove := cards[len(cards)-1].ID
	secondMove := cards[1].ID
	lastMove := cards[2].ID

	// Start write 1 and block inside it while two rapid reorders follow.
	a.mutateToolsWrite(func(l *layout.Layout) bool {
		l.MoveCard(firstMove, 0)
		return true
	}, true)
	<-started

	a.mutateToolsWrite(func(l *layout.Layout) bool {
		l.MoveCard(secondMove, 0)
		return true
	}, true)
	a.mutateToolsWrite(func(l *layout.Layout) bool {
		l.MoveCard(lastMove, 0)
		return true
	}, true)
	close(release)
	a.flushToolsLayout()

	// Write 2 must have been coalesced into write 3, and layout.json on disk must match the final order.
	if len(writes) != 2 || writes[0] != firstMove || writes[1] != lastMove {
		t.Fatalf("coalesced write sequence = %v, want [%s %s]", writes, firstMove, lastMove)
	}
	disk, err := layout.Load(dir)
	if err != nil {
		t.Fatalf("layout.Load after flush: %v", err)
	}
	if len(disk.Cards) == 0 || disk.Cards[0].ID != lastMove {
		t.Fatalf("persisted first card = %+v, want %q", disk.Cards, lastMove)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, layout.FileName))
		if err != nil {
			t.Fatalf("stat layout.json: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("layout.json perm = %o, want 0600", mode)
		}
	}
}

func TestToolsDeferredWriteReportsErrorOnMain(t *testing.T) {
	oldDispatch := launchSeams.RunOnMain
	var dispatched bool
	mainQ := make(chan func(), 4)
	stop := make(chan struct{})
	launchSeams.RunOnMain = func(fn func()) {
		dispatched = true
		done := make(chan struct{})
		mainQ <- func() {
			defer close(done)
			fn()
		}
		select {
		case <-done:
		case <-stop:
		}
	}
	t.Cleanup(func() {
		close(stop)
		launchSeams.RunOnMain = oldDispatch
	})

	a := parityWindow()
	a.setTab(pageTools)
	a.dataDir = t.TempDir()
	wantErr := errors.New("disk full")
	a.toolsSave = &layoutSaveQueue{
		write: func(string, layout.Layout) error { return wantErr },
	}

	cards := a.toolsLayout().Cards
	if len(cards) < 2 {
		t.Fatalf("need at least 2 default cards, got %d", len(cards))
	}
	a.mutateToolsWrite(func(l *layout.Layout) bool {
		l.MoveCard(cards[len(cards)-1].ID, 0)
		return true
	}, true)
	a.flushToolsLayout()

	select {
	case run := <-mainQ:
		run()
	case <-time.After(2 * time.Second):
		t.Fatal("failed deferred write did not dispatch to main thread")
	}
	if !dispatched {
		t.Fatal("failed deferred write did not dispatch to main thread")
	}
	if a.statusKind != statusErr || !strings.Contains(a.status, "tools layout: disk full") {
		t.Fatalf("a.report status = (kind=%v, msg=%q), want statusErr containing %q", a.statusKind, a.status, "tools layout: disk full")
	}
}

func TestToolsFlushDoesNotDeadlockWhenDeferredWriteFails(t *testing.T) {
	mainExec := make(chan func(), 4)
	oldRunOnMain := launchSeams.RunOnMain
	launchSeams.RunOnMain = func(fn func()) {
		done := make(chan struct{})
		mainExec <- func() {
			defer close(done)
			fn()
		}
		<-done
	}
	t.Cleanup(func() { launchSeams.RunOnMain = oldRunOnMain })

	started := make(chan struct{})
	release := make(chan struct{})
	a := parityWindow()
	a.setTab(pageTools)
	a.dataDir = t.TempDir()
	a.toolsSave = &layoutSaveQueue{
		write: func(string, layout.Layout) error {
			close(started)
			<-release
			return errors.New("disk full")
		},
	}

	cards := a.toolsLayout().Cards
	if len(cards) < 2 {
		t.Fatalf("need at least 2 default cards, got %d", len(cards))
	}
	a.mutateToolsWrite(func(l *layout.Layout) bool {
		l.MoveCard(cards[len(cards)-1].ID, 0)
		return true
	}, true)
	<-started

	flushed := make(chan struct{})
	go func() {
		a.flushToolsLayout()
		close(flushed)
	}()
	close(release)

	select {
	case <-flushed:
	case <-time.After(500 * time.Millisecond):
		// Drain mainExec so the test goroutine exits cleanly after failing.
		select {
		case fn := <-mainExec:
			fn()
		default:
		}
		t.Fatal("flushToolsLayout deadlocked while deferred write reported an error to main thread")
	}

	// Now that flushToolsLayout returned, the main loop is free to run posted callbacks.
	select {
	case fn := <-mainExec:
		fn()
	case <-time.After(500 * time.Millisecond):
		t.Fatal("deferred write error was never posted to main thread")
	}
	if a.statusKind != statusErr || !strings.Contains(a.status, "tools layout: disk full") {
		t.Fatalf("a.report status = (kind=%v, msg=%q), want statusErr containing %q", a.statusKind, a.status, "tools layout: disk full")
	}
}

func TestToolsLibraryDragCancelClearsPointerSessionAndOverlayMouse(t *testing.T) {
	oldCursor := launchSeams.CursorPoint
	defer func() { launchSeams.CursorPoint = oldCursor }()

	setup := func(t *testing.T) (*rakko, *apptools.Page, *ui.Tester, ui.Rect) {
		t.Helper()
		a := parityRakko()
		a.dataDir = t.TempDir()
		a.settings = settings.Default()
		a.tab = pageTools
		a.level = 2
		a.visible = true
		a.progress = 1
		a.fx.openK = 1
		a.winH = 1
		a.ensurePages()
		a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "ocr"}, {ID: "zip"}}}
		p := a.toolsPage()
		p.EditingMode = true

		far := mygo.Point{X: a.dispBounds.Width - 5, Y: a.dispBounds.Height - 5}
		launchSeams.CursorPoint = func() mygo.Point { return far }

		w := int(math.Ceil(float64(a.pageShellW()))) + 2*earR
		h := int(math.Ceil(float64(a.pageShellH()))) + navGap + navH + 2
		view := newRealTester(a.view, float32(w), float32(h))
		view.Frame()
		view.Frame()
		a.fx.w, a.fx.h = a.shellSize(1, 0, 0, 0, 0)

		shotName := testToolCard("shot").Title(a.appLoc())
		tile, ok := view.Find(shotName)
		if !ok {
			t.Fatalf("library tile %q not found; texts=%v", shotName, view.Texts())
		}
		view.PressButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2}, 0, 1)
		view.MoveTo(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30})
		view.Frame()
		if p.LP == nil || !p.LP.Started || p.Press == nil || !p.Press.Fresh {
			t.Fatalf("library drag did not start: lp=%+v press=%+v", p.LP, p.Press)
		}
		if !a.toolsDragActive() {
			t.Fatal("toolsDragActive() = false during active library drag")
		}
		if got := a.overlayAcceptsMouse(); got != toolsDragKeepsMouse {
			t.Fatalf("during library drag outside shell: overlayAcceptsMouse=%v, want %v", got, toolsDragKeepsMouse)
		}
		return a, p, view, tile
	}

	assertCleared := func(t *testing.T, a *rakko, p *apptools.Page) {
		t.Helper()
		if p.LP != nil {
			t.Fatalf("p.LP stayed non-nil: %+v", p.LP)
		}
		if p.Press != nil {
			t.Fatalf("p.Press stayed non-nil: %+v", p.Press)
		}
		if p.RS != nil {
			t.Fatalf("p.RS stayed non-nil: %+v", p.RS)
		}
		if a.toolsDragActive() {
			t.Fatal("toolsDragActive() stayed true")
		}
		if a.overlayAcceptsMouse() {
			t.Fatal("overlayAcceptsMouse() stayed true outside shell")
		}
	}

	t.Run("escape-then-release-and-hide", func(t *testing.T) {
		a, p, view, tile := setup(t)
		a.escape()
		// Checked before the next frame: the engine also ends the press of
		// a tile that leaves the tree (a canceled release), but the page
		// must not depend on that frame being built — a folded or idle
		// overlay may never build it.
		assertCleared(t, a, p)
		view.Frame()
		assertCleared(t, a, p)
		view.ReleaseButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30}, 0)
		view.Frame()
		a.hide(hideExplicit)
		a.fx.openK = 0
		a.progress = 0
		a.finishClose()
		assertCleared(t, a, p)
	})

	t.Run("leave-via-setTab", func(t *testing.T) {
		a, p, view, tile := setup(t)
		a.setTab(pageHome)
		view.Frame()
		assertCleared(t, a, p)
		view.ReleaseButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30}, 0)
		a.hide(hideExplicit)
		a.fx.openK = 0
		a.progress = 0
		a.finishClose()
		assertCleared(t, a, p)
	})

	t.Run("leave-via-switchTab", func(t *testing.T) {
		a, p, view, tile := setup(t)
		a.switchTab(pageClipboard)
		view.Frame()
		assertCleared(t, a, p)
		view.ReleaseButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30}, 0)
		assertCleared(t, a, p)
	})

	t.Run("hide-directly", func(t *testing.T) {
		a, p, view, tile := setup(t)
		a.hide(hideExplicit)
		a.fx.openK = 0
		a.progress = 0
		assertCleared(t, a, p)
		view.ReleaseButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30}, 0)
		a.finishClose()
		assertCleared(t, a, p)
	})

	t.Run("done-button", func(t *testing.T) {
		a, p, view, tile := setup(t)
		done, ok := view.Find(a.appLoc().Done())
		if !ok {
			t.Fatalf("done button %q not found", a.appLoc().Done())
		}
		view.ReleaseButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30}, 0)
		// Re-start library drag and click Done without releasing first.
		view.PressButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2}, 0, 1)
		view.MoveTo(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2 - 30})
		view.Frame()
		if p.LP == nil || !p.LP.Started {
			t.Fatalf("re-started library drag failed: lp=%+v", p.LP)
		}
		view.ClickAt(ui.Point{X: done.X + done.W/2, Y: done.Y + done.H/2})
		view.Frame()
		assertCleared(t, a, p)
	})
}

func setupToolsDragTester(t *testing.T, cards []layout.Card) (*rakko, *apptools.Page, *ui.Tester) {
	t.Helper()
	oldDisplays := launchSeams.PinDisplays
	oldPreview := launchSeams.PinOpenPreview
	oldInvisible := launchSeams.PinOpenPreviewInvisible
	oldCursor := launchSeams.CursorPoint
	oldDown := launchSeams.DragLeftDown
	launchSeams.PinDisplays = func() []mygo.Display {
		return []mygo.Display{{
			ID:       1,
			Primary:  true,
			Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1080},
			WorkArea: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040},
		}}
	}
	launchSeams.PinOpenPreview = func(it *pinItem) {}
	launchSeams.PinOpenPreviewInvisible = func(it *pinItem) {}
	var a *rakko
	launchSeams.CursorPoint = func() mygo.Point {
		if a == nil {
			return mygo.Point{X: 960, Y: 80}
		}
		return mygo.Point{X: a.stripCenter(), Y: 80}
	}
	launchSeams.DragLeftDown = func() bool { return false }
	t.Cleanup(func() {
		launchSeams.PinDisplays = oldDisplays
		launchSeams.PinOpenPreview = oldPreview
		launchSeams.PinOpenPreviewInvisible = oldInvisible
		launchSeams.CursorPoint = oldCursor
		launchSeams.DragLeftDown = oldDown
	})

	a = parityRakko()
	a.dataDir = t.TempDir()
	flushToolsLayoutOnCleanup(t, a)
	a.settings = settings.Default()
	a.tab = pageTools
	a.level = 2
	a.visible = true
	a.progress = 1
	a.fx.openK = 1
	a.fx.levelK = 1
	a.fx.w, a.fx.h = a.pageShellW(), a.pageShellH()
	a.winH = 1
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: cards}
	p := a.toolsPage()
	p.SetHeadlessPreview(true)
	p.EditingMode = true

	w := int(math.Ceil(float64(a.pageShellW()))) + 2*earR
	h := int(math.Ceil(float64(a.pageShellH()))) + navGap + navH + 2
	a.frame = mygo.Rectangle{X: a.stripCenter() - w/2, Y: 0, Width: w, Height: h}
	view := newRealTester(a.view, float32(w), float32(h))
	view.Frame()
	view.Frame()
	return a, p, view
}

func TestToolsDragInsidePanelShapeKeepsNoPreviewWindow(t *testing.T) {
	cards := []layout.Card{
		{ID: "playing", Span: 2, Rows: 2},
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "zip", Span: 1, Rows: 1},
		{ID: "stopwatch", Span: 1, Rows: 1},
		{ID: "timer", Span: 2, Rows: 1},
	}
	a, p, view := setupToolsDragTester(t, cards)

	// 1. Drag first-row card ("ocr") upward into the top bandRow (y=12), still inside panel shape.
	ocr, ok := view.Find("框选文字")
	if !ok {
		t.Fatal("ocr card missing")
	}
	cx, cy := ocr.X+ocr.W/2, ocr.Y+ocr.H/2
	view.PressButton(ui.Point{X: cx, Y: cy}, 0, 1)
	view.MoveTo(ui.Point{X: cx, Y: 12})
	view.Frame()
	if p.Preview.Window() != nil {
		t.Fatal("preview window opened while dragging first-row card up inside panel")
	}
	if !p.SlotShows() {
		t.Fatal("landing slot hid while dragging inside panel")
	}
	if p.Press == nil || !p.Press.VisReady || p.Press.DragMorphAt(time.Now()) != 0 {
		t.Fatalf("unexpected lifted card state inside panel: %+v", p.Press)
	}
	view.ReleaseButton(ui.Point{X: cx, Y: cy}, 0)
	view.Advance(400 * time.Millisecond)
	view.Frame()

	// 2. Drag rightmost-column card ("stopwatch") right to 2pt inside the panel's right edge.
	sw, ok := view.Find("秒表")
	if !ok {
		t.Fatal("stopwatch card missing")
	}
	sx, sy := sw.X+sw.W/2, sw.Y+sw.H/2
	shellRight := float32(a.stripCenter()-a.frame.X) + a.fx.w/2
	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	view.MoveTo(ui.Point{X: shellRight - 2, Y: sy})
	view.Frame()
	if p.Preview.Window() != nil {
		t.Fatal("preview window opened while pointer was still inside panel right edge")
	}
	if !p.SlotShows() {
		t.Fatal("landing slot hid near panel right edge")
	}
	view.ReleaseButton(ui.Point{X: sx, Y: sy}, 0)
}

func TestToolsDragHandoffAndReverseMorph(t *testing.T) {
	cards := []layout.Card{
		{ID: "playing", Span: 2, Rows: 2},
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "zip", Span: 1, Rows: 1},
	}
	a, p, view := setupToolsDragTester(t, cards)
	ocr, ok := view.Find("框选文字")
	if !ok {
		t.Fatal("ocr card missing")
	}
	sx, sy := ocr.X+ocr.W/2, ocr.Y+ocr.H/2
	shellRight := float32(a.stripCenter()-a.frame.X) + a.fx.w/2

	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	// Inside the shell but near its edge: the window is armed invisibly.
	view.MoveTo(ui.Point{X: shellRight - 10, Y: sy})
	view.Frame()
	if p.Preview.Window() != nil || p.Preview.Armed == nil {
		t.Fatal("preview was not armed invisibly near the panel edge")
	}
	// Within the 6pt hysteresis band outside the panel: still no visible preview.
	view.MoveTo(ui.Point{X: shellRight + 3, Y: sy})
	view.Frame()
	if p.Preview.Window() != nil {
		t.Fatal("preview window opened inside 6pt hysteresis band")
	}
	if p.Preview.Armed == nil {
		t.Fatal("no preview window was armed before the handoff (creation latency would show as a gap)")
	}

	// Cross past hysteresis: preview window opens at morph=0, matching panel lift size/color.
	view.MoveTo(ui.Point{X: shellRight + 14, Y: sy})
	view.Frame()
	pv := p.Preview.Window()
	if pv == nil {
		t.Fatal("preview window did not open outside panel + hysteresis")
	}
	if p.SlotShows() {
		t.Fatal("landing slot remained visible after preview window opened")
	}
	if p.Preview.Armed != nil {
		t.Fatal("the armed window stayed armed after promotion")
	}
	it := pv.Item.(shellPreview).it
	if it.padL == 0 || pv.State.MorphFrom != 0 || pv.State.MorphTo != 1 {
		t.Fatalf("handoff morph state mismatch: padL=%d from=%v to=%v", it.padL, pv.State.MorphFrom, pv.State.MorphTo)
	}
	// Right at handoff, morphVal is near 0 so rendered box matches srcW×srcH before 180ms morph completes.
	m0 := apptools.DragMorphValue(pv.State.MorphFrom, pv.State.MorphTo, pv.State.MorphAt, pv.State.MorphAt, pv.State.ReduceMotion)
	if m0 != 0 {
		t.Fatalf("at exact handoff frame morphVal=%v, want 0", m0)
	}
	// After apptools.DurPinMorph (180ms), morphVal reaches 1 and dropPreviewPaddingNow strips shadow padding.
	m1 := apptools.DragMorphValue(pv.State.MorphFrom, pv.State.MorphTo, pv.State.MorphAt, pv.State.MorphAt.Add(apptools.DurPinMorph+10*time.Millisecond), pv.State.ReduceMotion)
	if m1 != 1 {
		t.Fatalf("after 180ms morphVal=%v, want 1", m1)
	}
	pv.Item.DropPaddingNow()
	if it.padL != 0 || it.frame.Width != pinCardW || it.frame.Height != pinCardH {
		t.Fatalf("post-morph preview frame = %+v (padL=%d), want %dx%d", it.frame, it.padL, pinCardW, pinCardH)
	}

	// Drag back inside the panel shape: preview closes immediately and reverse morph starts (1 -> 0).
	view.MoveTo(ui.Point{X: shellRight - 20, Y: sy})
	view.Frame()
	if p.Preview.Window() != nil {
		t.Fatal("preview window stayed open after returning inside panel")
	}
	if !p.SlotShows() {
		t.Fatal("landing slot did not return after dragging back inside panel")
	}
	if p.Press.MorphTo != 0 {
		t.Fatalf("reverse morph target = %v, want 0", p.Press.MorphTo)
	}
	if p.Preview.Armed == nil {
		t.Fatal("the preview window was not demoted to an invisible armed window on return")
	}
	view.ReleaseButton(ui.Point{X: sx, Y: sy}, 0)
}

func TestToolsDropDoesNotWriteSynchronouslyAndFlushesOnQuit(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var writes int
	a, _, view := setupToolsDragTester(t, []layout.Card{{ID: "ocr"}, {ID: "zip"}, {ID: "shot"}})
	a.dataDir = dir
	a.toolsSave = &layoutSaveQueue{
		write: func(d string, l layout.Layout) error {
			writes++
			close(started)
			<-release
			return layout.Write(d, l)
		},
	}

	ocr, _ := view.Find("框选文字")
	shot, _ := view.Find("截图")
	view.PressButton(ui.Point{X: ocr.X + ocr.W/2, Y: ocr.Y + ocr.H/2}, 0, 1)
	view.MoveTo(ui.Point{X: shot.X + shot.W/2, Y: shot.Y + shot.H/2})
	view.Frame()

	done := make(chan struct{})
	go func() {
		view.ReleaseButton(ui.Point{X: shot.X + shot.W/2, Y: shot.Y + shot.H/2}, 0)
		close(done)
	}()

	// Drop must return immediately while the disk write is still blocked.
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("toolCardDrop blocked on synchronous disk write")
	}
	if a.toolsLayout().Cards[0].ID == "ocr" {
		t.Fatalf("in-memory layout did not update on drop: %v", a.toolsLayout().Cards)
	}
	<-started
	if _, err := os.Stat(filepath.Join(dir, layout.FileName)); !os.IsNotExist(err) {
		t.Fatalf("layout.json already exists before background write finished: %v", err)
	}
	close(release)
	a.flushToolsLayout()
	if writes != 1 {
		t.Fatalf("write count = %d, want 1", writes)
	}
	disk, err := layout.Load(dir)
	if err != nil {
		t.Fatalf("layout.Load after flush: %v", err)
	}
	if disk.Cards[0].ID == "ocr" {
		t.Fatalf("persisted layout did not reflect drop: %v", disk.Cards)
	}
}

func TestToolsSlotHysteresisStopsMixedGridPingPong(t *testing.T) {
	cards := []layout.Card{
		{ID: "playing", Span: 2, Rows: 2},
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "zip", Span: 1, Rows: 1},
	}
	pitch := apptools.CellW + apptools.CellGap
	// Boundary between slot 1 and slot 2 for "ocr" is at x = 2.5*pitch + colW/2 ≈ 313.
	// Find the midpoint between slot 1 and slot 2 centers.
	c1 := apptools.PackCards(apptools.VirtualCards(cards, "ocr", 1), 4, nil)
	c2 := apptools.PackCards(apptools.VirtualCards(cards, "ocr", 2), 4, nil)
	var x1, y1, x2, y2 float32
	for _, c := range c1 {
		if c.ID == "ocr" {
			x1, y1 = c.X+c.W/2, c.Y+c.H/2
		}
	}
	for _, c := range c2 {
		if c.ID == "ocr" {
			x2, y2 = c.X+c.W/2, c.Y+c.H/2
		}
	}
	midX, midY := (x1+x2)/2, (y1+y2)/2
	var candIdx int = -1
	var candSince time.Time
	t0 := time.Now()

	// Oscillating ±4pt around the midpoint must NOT ping-pong away from current=1.
	got := apptools.InsertIndexStable(cards, 4, "ocr", 1, midX+4, midY, nil, &candIdx, &candSince, t0)
	if got != 1 {
		t.Fatalf("small 4pt step past midpoint switched prematurely: got %d, want 1", got)
	}
	got = apptools.InsertIndexStable(cards, 4, "ocr", 1, midX-4, midY, nil, &candIdx, &candSince, t0.Add(20*time.Millisecond))
	if got != 1 {
		t.Fatalf("oscillation switched: got %d, want 1", got)
	}
	// Dwelling >= 100ms just past midpoint switches cleanly.
	_ = apptools.InsertIndexStable(cards, 4, "ocr", 1, midX+4, midY, nil, &candIdx, &candSince, t0.Add(40*time.Millisecond))
	got = apptools.InsertIndexStable(cards, 4, "ocr", 1, midX+4, midY, nil, &candIdx, &candSince, t0.Add(150*time.Millisecond))
	if got != 2 {
		t.Fatalf("dwell past midpoint did not switch: got %d, want 2", got)
	}
	// Moving well past margin (16pt advantage -> >8pt past midpoint) switches immediately.
	candIdx, candSince = -1, time.Time{}
	got = apptools.InsertIndexStable(cards, 4, "ocr", 1, midX+float32(pitch)*0.25, midY, nil, &candIdx, &candSince, t0.Add(200*time.Millisecond))
	if got != 2 {
		t.Fatalf("clear move past margin did not switch immediately: got %d, want 2", got)
	}
}

func TestToolsDropTargetMatchesShownSlot(t *testing.T) {
	// Start in a 5-column packing: [timer(2x1), ocr, playing(2x2), zip].
	// Moving "ocr" to the end makes unlocked apptools.GridFor shrink to 4 columns
	// where "ocr" wraps to row 1 col 0, whereas during the 5-col drag the dashed
	// slot sits at row 0 col 4. Releasing inside the panel must settle to the
	// shown 5-col slot before unlocking columns.
	cards := []layout.Card{
		{ID: "timer", Span: 2, Rows: 1},
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "playing", Span: 2, Rows: 2},
		{ID: "zip", Span: 1, Rows: 1},
	}
	a, p, view := setupToolsDragTester(t, cards)
	if g := p.Grid(); g.Cols != 5 {
		t.Fatalf("expected 5-col starting grid, got %d", g.Cols)
	}
	ocr, ok := view.Find("框选文字")
	if !ok {
		t.Fatal("ocr missing")
	}
	// Drag "ocr" to the top-right slot (row 0, col 4 in 5 cols).
	targetX := p.Viewport.X + 4*(apptools.CellW+apptools.CellGap) + apptools.ColW(1)/2
	targetY := p.Viewport.Y + apptools.RowH(1)/2
	view.PressButton(ui.Point{X: ocr.X + ocr.W/2, Y: ocr.Y + ocr.H/2}, 0, 1)
	view.MoveTo(ui.Point{X: targetX + 18, Y: targetY})
	view.Advance(130 * time.Millisecond)
	view.Frame()
	var shown apptools.Cell
	for _, cell := range p.Grid().Cells {
		if cell.ID == "ocr" {
			shown = cell
		}
	}
	view.ReleaseButton(ui.Point{X: targetX + 18, Y: targetY}, 0)
	if p.Press == nil || !p.Press.Settling {
		t.Fatalf("expected active settle after drop, got %+v", p.Press)
	}
	if p.Press.SettleX != shown.X || p.Press.SettleY != shown.Y {
		t.Fatalf("drop settle target (%v,%v) != shown drag slot (%v,%v)",
			p.Press.SettleX, p.Press.SettleY, shown.X, shown.Y)
	}
	if p.DragCols != 5 {
		t.Fatalf("dragCols unlocked prematurely during settle: got %d, want 5", p.DragCols)
	}
	for range 70 {
		view.Advance(16 * time.Millisecond)
		view.Frame()
		if p.DragCols == 0 {
			break
		}
	}
	if p.DragCols != 0 {
		t.Fatalf("dragCols did not unlock after settle: got %d", p.DragCols)
	}
	_ = a
}

func TestToolsLibraryDragFollowsOutsideAndFliesBackOnCancel(t *testing.T) {
	a, p, view := setupToolsDragTester(t, []layout.Card{{ID: "ocr"}, {ID: "zip"}})
	tile, ok := view.Find("截图")
	if !ok {
		t.Fatal("library tile missing")
	}
	shellRight := float32(a.stripCenter()-a.frame.X) + a.fx.w/2
	view.PressButton(ui.Point{X: tile.X + tile.W/2, Y: tile.Y + tile.H/2}, 0, 1)
	view.MoveTo(ui.Point{X: shellRight + 24, Y: tile.Y + tile.H/2 - 40})
	view.Frame()
	if p.Preview.Window() == nil {
		t.Fatal("library drag outside panel did not open preview window")
	}
	view.ReleaseButton(ui.Point{X: shellRight + 24, Y: tile.Y + tile.H/2 - 40}, 0)
	if p.Preview.Window() != nil {
		t.Fatal("preview window stayed open after cancelled library drop")
	}
	if p.Press == nil || !p.Press.FreshCancel || !p.Press.Settling {
		t.Fatalf("cancelled library drag did not start fly-back animation: %+v", p.Press)
	}
	if slices.ContainsFunc(a.toolsLayout().Cards, func(c layout.Card) bool { return c.ID == "shot" }) {
		t.Fatal("cancelled library drag added card to layout")
	}
	for range 70 {
		view.Advance(16 * time.Millisecond)
		view.Frame()
		if p.Press == nil {
			break
		}
	}
	if p.Press != nil {
		t.Fatalf("fly-back animation did not clear press after settling: %+v", p.Press)
	}
}

func TestToolsLiftTransitionAndVelocitySettle(t *testing.T) {
	cards := []layout.Card{{ID: "ocr"}, {ID: "zip"}, {ID: "shot"}}
	_, p, view := setupToolsDragTester(t, cards)
	ocr, _ := view.Find("框选文字")
	sx, sy := ocr.X+ocr.W/2, ocr.Y+ocr.H/2

	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	view.MoveTo(ui.Point{X: sx + 20, Y: sy})
	view.Frame()
	if p.Press == nil || !p.Press.Dragging {
		t.Fatal("drag did not start")
	}
	// Right at lift start, liftProgress is 0 (scale=1.0), reaching 1 (scale=1.04) by 120ms.
	if got := p.Press.LiftProgress(p.Press.LiftAt, false); got != 0 {
		t.Fatalf("liftProgress at t=0 = %v, want 0", got)
	}
	if got := p.Press.LiftProgress(p.Press.LiftAt.Add(60*time.Millisecond), false); got <= 0 || got >= 1 {
		t.Fatalf("liftProgress at 60ms = %v, want (0,1)", got)
	}
	if got := p.Press.LiftProgress(p.Press.LiftAt.Add(apptools.DurLift), false); got != 1 {
		t.Fatalf("liftProgress at 120ms = %v, want 1", got)
	}

	view.Advance(16 * time.Millisecond)
	view.MoveTo(ui.Point{X: sx + 60, Y: sy + 12})
	view.Frame()
	visX, visY := p.Press.VisWinX-p.Viewport.X, p.Press.VisWinY-p.Viewport.Y+p.Scroll.Y()
	view.ReleaseButton(ui.Point{X: sx + 60, Y: sy + 12}, 0)
	if p.Press == nil || !p.Press.Settling {
		t.Fatal("expected settle after release")
	}
	if math.Abs(float64(p.Press.SettleStartX-visX)) > 0.5 || math.Abs(float64(p.Press.SettleStartY-visY)) > 0.5 {
		t.Fatalf("settle started at (%v,%v), want visual (%v,%v)",
			p.Press.SettleStartX, p.Press.SettleStartY, visX, visY)
	}
	if p.Press.SettleVX <= 0 || p.Press.SettleVY <= 0 {
		t.Fatalf("settle dropped pointer velocity: (%v,%v)", p.Press.SettleVX, p.Press.SettleVY)
	}
}

func TestPreviewMorphKeepsGrabPointSteadyWhenPointerIdle(t *testing.T) {
	spec := layout.Card{ID: "playing", Span: 2, Rows: 2}
	srcW, srcH := apptools.ColW(spec.Cols()), apptools.RowH(spec.Height())
	cardW := pinCardWidth(spec.ID, spec.Cols())
	grabDX, grabDY := float32(40), srcH-20
	cursor := mygo.Point{X: 400, Y: 500}
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}

	for _, m := range []float32{0, 0.25, 0.5, 0.75, 1} {
		v := apptools.ComputeDragCardVisual(spec, cardW, grabDX, grabDY, 1, m, false)
		frame, padL, padT, subX, subY := apptools.PreviewFrameForVisual(cursor, area, v, srcW, srcH, cardW, m, grabDX, grabDY)
		cardScreenX := float32(frame.X+padL) + subX
		cardScreenY := float32(frame.Y+padT) + subY
		gotGrabX := float32(cursor.X) - cardScreenX
		gotGrabY := float32(cursor.Y) - cardScreenY
		if math.Abs(float64(gotGrabX-v.CurGrabX)) > 0.6 || math.Abs(float64(gotGrabY-v.CurGrabY)) > 0.6 {
			t.Fatalf("morph=%v: screen grab=(%.2f,%.2f), want curGrab=(%.2f,%.2f)",
				m, gotGrabX, gotGrabY, v.CurGrabX, v.CurGrabY)
		}
	}
}

func TestPartialReverseMorphSettlesSmoothly(t *testing.T) {
	cards := []layout.Card{{ID: "ocr", Span: 2, Rows: 2}, {ID: "zip"}}
	_, p, view := setupToolsDragTester(t, cards)
	ocr, _ := view.Find("框选文字")
	sx, sy := ocr.X+ocr.W/2, ocr.Y+ocr.H/2

	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	view.MoveTo(ui.Point{X: sx + 12, Y: sy + 12})
	view.Frame()
	if p.Press == nil {
		t.Fatal("press not started")
	}
	// Simulate partial reverse morph: visW/visH between desktop pin (278x136) and 2x2 grid card.
	p.Press.VisReady = true
	p.Press.VisW = 240
	p.Press.VisH = 160
	view.ReleaseButton(ui.Point{X: sx + 12, Y: sy + 12}, 0)
	if p.Press == nil || !p.Press.Settling {
		t.Fatal("expected settle after release")
	}
	if p.Press.SettleStartW != 240 || p.Press.SettleStartH != 160 {
		t.Fatalf("settle start size = %vx%v, want 240x160", p.Press.SettleStartW, p.Press.SettleStartH)
	}
}

func TestFreshDragZeroVelocityWhenPausedBeforeRelease(t *testing.T) {
	cards := []layout.Card{{ID: "ocr"}}
	_, p, view := setupToolsDragTester(t, cards)
	lib, ok := view.Find("截图")
	if !ok {
		t.Fatal("missing 截图 in library")
	}
	sx, sy := lib.X+lib.W/2, lib.Y+lib.H/2
	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	view.MoveTo(ui.Point{X: sx + 40, Y: sy - 80})
	view.Advance(16 * time.Millisecond)
	view.MoveTo(ui.Point{X: sx + 80, Y: sy - 140})
	view.Frame()
	// Pause for >60ms before releasing at the same point.
	view.Advance(80 * time.Millisecond)
	view.ReleaseButton(ui.Point{X: sx + 80, Y: sy - 140}, 0)
	if p.Press != nil && (p.Press.SettleVX != 0 || p.Press.SettleVY != 0) {
		t.Fatalf("paused fresh drag retained velocity on release: (%v,%v)", p.Press.SettleVX, p.Press.SettleVY)
	}
}

func TestFreshDragReleaseOverLibraryCancels(t *testing.T) {
	cards := []layout.Card{{ID: "ocr"}}
	a, p, view := setupToolsDragTester(t, cards)
	lib, ok := view.Find("截图")
	if !ok {
		t.Fatal("missing 截图 in library")
	}
	ocr, ok := view.Find("框选文字")
	if !ok {
		t.Fatal("missing 框选文字 in grid")
	}
	sx, sy := lib.X+lib.W/2, lib.Y+lib.H/2
	gx, gy := ocr.X+ocr.W/2, ocr.Y+ocr.H/2

	view.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
	view.MoveTo(ui.Point{X: gx, Y: gy})
	view.Frame()
	if p.Press == nil || !p.Press.Fresh || p.Press.Index < 0 {
		t.Fatalf("expected fresh drag hovering grid, got press=%+v", p.Press)
	}
	// Release directly over the library without an intermediate Move.
	view.ReleaseButton(ui.Point{X: sx, Y: sy}, 0)
	if got := len(a.toolsLayoutNow().Cards); got != 1 {
		t.Fatalf("cards count = %d, want 1 (release over library must cancel)", got)
	}
	if p.Press != nil && !p.Press.FreshCancel {
		t.Fatalf("expected freshCancel on release over library, got press=%+v", p.Press)
	}
}
