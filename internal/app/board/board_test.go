package board

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
	"rakko/internal/l10n"
	"rakko/locales"
)

// chooseMenu picks an item from a menu drawn in the window: drawn menu rows
// are elements, so the last accessible node carrying the label is the row.
func chooseMenu(v *ui.Tester, path ...string) error {
	for step, label := range path {
		nodes := v.AccessAll()
		idx := -1
		for i := len(nodes) - 1; i >= 0; i-- {
			if nodes[i].Name == label && nodes[i].Bounds.W > 0 && nodes[i].Bounds.H > 0 {
				idx = i
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("ui: no menu item %q (texts=%v)", label, v.Texts())
		}
		n := nodes[idx]
		p := ui.Point{X: float32(n.Bounds.X + n.Bounds.W/2), Y: float32(n.Bounds.Y + n.Bounds.H/2)}
		v.MoveTo(p)
		v.ClickAt(p)
		v.Frame()
		if step < len(path)-1 {
			v.Frame()
		}
	}
	return nil
}

// saveTestShot writes a headless screenshot under RAKKO_SHOTS/<seg>/ when the
// environment asks for it, and writes nothing otherwise.
func saveTestShot(t *testing.T, seg, name string, img image.Image) {
	t.Helper()
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return
	}
	dir := filepath.Join(root, seg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func boardTestRakko(t *testing.T) (*testHost, *Feature) {
	t.Helper()
	return newTestBoard(t)
}

func TestBoardSaveDebounceAndFlush(t *testing.T) {
	_, b := boardTestRakko(t)
	base := time.Now()

	b.ed.SetPaper(doc.PaperGrid)
	if !b.dirtyFlag {
		t.Fatal("expected board to be dirty after SetPaper")
	}
	if b.tick(base) {
		t.Fatal("wrote on first tick before debounce elapsed")
	}
	if b.tick(base.Add(300 * time.Millisecond)) {
		t.Fatal("wrote at 300ms before 400ms debounce")
	}

	// Another change resets the 400ms timer.
	b.ed.SetDarkMode(false)
	b.tick(base.Add(350 * time.Millisecond))
	if b.tick(base.Add(650 * time.Millisecond)) {
		t.Fatal("wrote 300ms after second change")
	}
	if !b.tick(base.Add(800 * time.Millisecond)) {
		t.Fatal("did not write 450ms after last change")
	}
	if err := b.WaitSaves(); err != nil {
		t.Fatal(err)
	}
	if b.dirtyFlag {
		t.Fatal("board remained dirty after debounced save")
	}

	// Reload from disk verifies persistence.
	reloaded, err := b.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Paper != doc.PaperGrid || reloaded.Theme != doc.ThemeLight {
		t.Fatalf("persisted paper=%q theme=%q, want grid/light", reloaded.Paper, reloaded.Theme)
	}

	// Flush on blur/close writes immediately without waiting 400ms.
	b.ed.SetPaper(doc.PaperLines)
	b.onBlur()
	if b.dirtyFlag {
		t.Fatal("onBlur left dirty changes")
	}
	reloaded, err = b.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Paper != doc.PaperLines {
		t.Fatalf("after onBlur paper=%q, want lines", reloaded.Paper)
	}
}

// waitBackgroundSaveError blocks until the save worker records a failed
// background write, without consuming the error the next tick must report.
func waitBackgroundSaveError(t *testing.T, b *Feature) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.saveMu.Lock()
		err := b.saveErr
		b.saveMu.Unlock()
		if err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("background save did not fail")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestBoardSaveFailureBacksOffAndRetries: a failed background save reports
// once and waits boardSaveRetryDelay before trying again; ticks inside the
// window neither write nor report, a new edit clears the backoff and follows
// the normal debounce, and the retry at the deadline lands the board.
func TestBoardSaveFailureBacksOffAndRetries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod does not make a directory unwritable on Windows")
	}
	h, b := boardTestRakko(t)
	dir := b.store.Dir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	base := time.Now()
	b.ed.CreateText(geo.Vec{X: 10, Y: 10}, "退避测试")
	if !b.dirtyFlag || b.ed.ItemCount() != 1 {
		t.Fatalf("edit marked dirty=%v count=%d, want true/1", b.dirtyFlag, b.ed.ItemCount())
	}
	if b.tick(base) {
		t.Fatal("wrote before the debounce elapsed")
	}
	due := base.Add(boardSaveDelay)
	if got := b.NextTick(base); !got.Equal(due) {
		t.Fatalf("NextTick before failure = %v, want %v", got, due)
	}
	if !b.tick(due) {
		t.Fatal("debounced save did not enqueue")
	}
	waitBackgroundSaveError(t, b)
	if b.tick(due) {
		t.Fatal("failed save reported success")
	}
	if len(h.reported) != 1 {
		t.Fatalf("reported %d failures, want 1", len(h.reported))
	}
	retryAt := due.Add(boardSaveRetryDelay)
	if got := b.NextTick(due); !got.Equal(retryAt) {
		t.Fatalf("NextTick after failure = %v, want %v", got, retryAt)
	}

	// Inside the backoff window nothing retries, writes or reports again.
	mid := due.Add(10 * time.Second)
	if b.tick(mid) {
		t.Fatal("wrote inside the backoff window")
	}
	if len(h.reported) != 1 {
		t.Fatalf("backoff retried early: %d reports", len(h.reported))
	}
	if got := b.NextTick(mid); !got.Equal(retryAt) {
		t.Fatalf("NextTick inside backoff = %v, want %v", got, retryAt)
	}
	if d, err := b.store.Read(); err != nil || len(d.Shapes) != 0 {
		t.Fatalf("backoff wrote the board early: shapes=%d err=%v", len(d.Shapes), err)
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if b.tick(retryAt.Add(-time.Millisecond)) {
		t.Fatal("wrote before the backoff deadline")
	}
	if !b.tick(retryAt) {
		t.Fatal("retry at the backoff deadline did not save")
	}
	if err := b.WaitSaves(); err != nil {
		t.Fatalf("WaitSaves after retry: %v", err)
	}
	if b.dirtyFlag {
		t.Fatal("successful retry left the board dirty")
	}
	if got := b.NextTick(retryAt); !got.IsZero() {
		t.Fatalf("NextTick after successful retry = %v, want zero", got)
	}
	if len(h.reported) != 1 {
		t.Fatalf("successful retry reported again: %d", len(h.reported))
	}
	reloaded, err := b.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Shapes) != 1 {
		t.Fatalf("reloaded shapes after retry = %d, want 1", len(reloaded.Shapes))
	}

	// A new edit inside a later backoff clears the wait and follows the
	// normal debounce again.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	b.ed.CreateText(geo.Vec{X: 40, Y: 40}, "第二次失败")
	t1 := retryAt.Add(time.Second)
	if b.tick(t1) {
		t.Fatal("wrote before the second debounce elapsed")
	}
	t2 := t1.Add(boardSaveDelay)
	if !b.tick(t2) {
		t.Fatal("second debounced save did not enqueue")
	}
	waitBackgroundSaveError(t, b)
	if b.tick(t2) {
		t.Fatal("failed second save reported success")
	}
	if len(h.reported) != 2 {
		t.Fatalf("reported %d failures after second failure, want 2", len(h.reported))
	}
	secondRetry := t2.Add(boardSaveRetryDelay)
	if got := b.NextTick(t2); !got.Equal(secondRetry) {
		t.Fatalf("NextTick after second failure = %v, want %v", got, secondRetry)
	}

	b.ed.CreateText(geo.Vec{X: 80, Y: 80}, "退避期内新编辑")
	newInputAt := t2.Add(5 * time.Second)
	if b.tick(newInputAt) {
		t.Fatal("wrote on new input inside backoff")
	}
	if got := b.NextTick(newInputAt); !got.Equal(newInputAt.Add(boardSaveDelay)) {
		t.Fatalf("new input did not reset the debounce: NextTick = %v, want %v",
			got, newInputAt.Add(boardSaveDelay))
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if !b.tick(newInputAt.Add(boardSaveDelay)) {
		t.Fatal("new input did not save after its own debounce")
	}
	if err := b.WaitSaves(); err != nil {
		t.Fatalf("WaitSaves after new input: %v", err)
	}
	if b.dirtyFlag {
		t.Fatal("new-input save left the board dirty")
	}
	if len(h.reported) != 2 {
		t.Fatalf("reports after successful new-input save = %d, want 2", len(h.reported))
	}
	reloaded, err = b.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Shapes) != 3 {
		t.Fatalf("reloaded shapes after new input = %d, want 3", len(reloaded.Shapes))
	}
}

// TestBoardShutdownLandsTheLastEdit stops the writer the way quit does: the
// pending change reaches disk, the channel is closed, and a second shutdown
// is harmless.
func TestBoardShutdownLandsTheLastEdit(t *testing.T) {
	_, b := boardTestRakko(t)
	b.ed.SetPaper(doc.PaperGrid)
	if !b.dirtyFlag {
		t.Fatal("the edit did not mark the board dirty")
	}
	if err := b.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if b.saveCh != nil || !b.saverClosed {
		t.Fatalf("shutdown left the writer running: ch=%v closed=%v", b.saveCh != nil, b.saverClosed)
	}
	if b.dirtyFlag {
		t.Fatal("the last edit was not landed")
	}
	reloaded, err := b.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Paper != doc.PaperGrid {
		t.Fatalf("last edit lost: paper=%q, want %q", reloaded.Paper, doc.PaperGrid)
	}
	if err := b.Shutdown(); err != nil {
		t.Fatalf("a second shutdown failed: %v", err)
	}
}

// TestBoardSaveAfterShutdownStaysDirty: once the writer is stopped, later
// edits stay dirty instead of reaching disk through the closed channel.
func TestBoardSaveAfterShutdownStaysDirty(t *testing.T) {
	_, b := boardTestRakko(t)
	b.ed.SetPaper(doc.PaperGrid)
	if err := b.Shutdown(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(b.store.Path())
	if err != nil {
		t.Fatal(err)
	}

	b.ed.SetPaper(doc.PaperLines)
	if !b.dirtyFlag {
		t.Fatal("the edit after shutdown did not mark the board dirty")
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if !b.dirtyFlag {
		t.Fatal("a save after shutdown landed instead of staying dirty")
	}
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if !b.dirtyFlag {
		t.Fatal("a flush after shutdown landed instead of staying dirty")
	}
	after, err := os.ReadFile(b.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("the stopped writer changed the board file")
	}
}

// TestBoardShutdownStopsTheSaverGoroutines opens and closes boards the way a
// launch does; every shutdown must end its saver goroutine.
func TestBoardShutdownStopsTheSaverGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 10 {
		h := &testHost{dir: t.TempDir(), lang: "zh-Hans", pins: map[string]mygo.Rectangle{}}
		b, err := New(h)
		if err != nil {
			t.Fatal(err)
		}
		if b == nil {
			t.Fatal("New returned no board")
		}
		b.ed.SetPaper(doc.PaperGrid)
		if err := b.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before+1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > before+1 {
		t.Fatalf("ten closed boards left %d extra goroutine(s)", got-before)
	}
}

func TestBoardCorruptFileLocksEditing(t *testing.T) {
	_, b := boardTestRakko(t)
	corrupt := []byte("{not-json")
	if err := os.WriteFile(b.store.Path(), corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.load(); err == nil {
		t.Fatal("expected error loading corrupt board")
	}
	if !b.locked {
		t.Fatal("expected board to be locked on read failure")
	}
	view := ui.NewTester(b.boardView, 800, 500)
	view.Frame()
	if !view.HasText(locales.In("").BoardUnreadable()) {
		t.Fatalf("locked view missing unreadable notice; texts=%v", view.Texts())
	}
	got, _ := os.ReadFile(b.store.Path())
	if !bytes.Equal(got, corrupt) {
		t.Fatal("corrupt board file was overwritten")
	}
}

func TestBoardSwitcherNewRenameAndTrash(t *testing.T) {
	_, b := boardTestRakko(t)
	origTrash := b.seams.Trash
	var trashed []string
	b.seams.Trash = func(p string) (string, error) {
		trashed = append(trashed, p)
		return p, os.Remove(p)
	}
	t.Cleanup(func() { b.seams.Trash = origTrash })
	firstID := b.store.ID()
	l := locales.In("")

	// Create a second board via UI / store flow.
	if err := b.NewBoardDoc(); err != nil {
		t.Fatal(err)
	}
	secondID := b.store.ID()
	if secondID == firstID {
		t.Fatal("newBoardDoc did not switch to a new board")
	}
	if len(b.boards) != 2 {
		t.Fatalf("boards len = %d, want 2", len(b.boards))
	}

	view := ui.NewTester(b.boardView, 900, 600)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// Rename via startRename + typing Enter.
	b.startRename()
	view.Frame()
	view.Frame()
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("架构草图")
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if b.ed.Doc.Name != "架构草图" {
		t.Fatalf("renamed board = %q, want 架构草图", b.ed.Doc.Name)
	}
	reloaded, err := b.store.Read()
	if err != nil || reloaded.Name != "架构草图" {
		t.Fatalf("saved board name = %q, err=%v", reloaded.Name, err)
	}

	// Switch back to first board via switcher dropdown.
	if err := view.Click("架构草图"); err != nil {
		t.Fatalf("open switcher menu: %v", err)
	}
	view.Frame()
	if err := chooseMenu(view, l.BoardDefaultName()); err != nil {
		t.Fatalf("choose first board in menu: %v (texts=%v)", err, view.Texts())
	}
	view.Frame()
	if b.store.ID() != firstID {
		t.Fatalf("active board after menu switch = %s, want %s", b.store.ID(), firstID)
	}

	// Delete first board via switcher menu + confirmation modal.
	if err := view.Click(l.BoardDefaultName()); err != nil {
		t.Fatalf("reopen switcher menu: %v", err)
	}
	view.Frame()
	if err := chooseMenu(view, l.BoardDelete(l.BoardDefaultName())); err != nil {
		t.Fatalf("choose delete in menu: %v", err)
	}
	view.Frame()
	if !b.confirmDelete {
		t.Fatal("expected delete confirmation modal to open")
	}
	if err := view.Click(l10n.OSText(l.BoardMoveToTrash(), l.BoardMoveToTrashWin())); err != nil {
		t.Fatalf("confirm trash: %v", err)
	}
	view.Frame()
	if len(trashed) != 1 || filepath.Base(trashed[0]) != firstID+doc.FileExt {
		t.Fatalf("trashed = %v, want %s", trashed, firstID)
	}
	if b.store.ID() != secondID {
		t.Fatalf("after trash active board = %s, want %s", b.store.ID(), secondID)
	}
}

func TestBoardPanAndZoomInput(t *testing.T) {
	_, b := boardTestRakko(t)
	view := ui.NewTester(b.boardView, 960, 640)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// Scroll pans the canvas.
	view.Scroll(ui.Point{X: 480, Y: 320}, 80, 60)
	view.Frame()
	camAfterPan := b.ed.Cam()
	if camAfterPan.X == 0 || camAfterPan.Y == 0 {
		t.Fatalf("Scroll did not pan camera: %+v", camAfterPan)
	}

	// Pinch (macOS trackpad / touchscreen InputZoom) zooms around pointer.
	view.Pinch(ui.Point{X: 480, Y: 320}, 1.5)
	view.Frame()
	if math.Abs(b.ed.Cam().Z-1.5) > 0.02 {
		t.Fatalf("Pinch zoom = %v, want ~1.5", b.ed.Cam().Z)
	}

	// Ctrl+Wheel (Windows zoom gesture via InputScroll with Ctrl modifier) zooms around pointer.
	zBefore := b.ed.Cam().Z
	if !b.handleBoardScroll(ui.ScrollEvent{Mods: ui.Ctrl, X: 480, Y: 320, DY: -40}) {
		t.Fatal("handleCanvasInput did not consume Ctrl+InputScroll")
	}
	view.Frame()
	if b.ed.Cam().Z <= zBefore {
		t.Fatalf("Ctrl+Wheel zoom did not zoom in: before=%v after=%v", zBefore, b.ed.Cam().Z)
	}

	// Plain mouse wheel without modifier pans vertically.
	cWheelBefore := b.ed.Cam()
	view.Wheel(ui.Point{X: 480, Y: 320}, 0, 50, false, 0)
	view.Frame()
	if b.ed.Cam().Y == cWheelBefore.Y {
		t.Fatalf("Wheel did not pan camera: %+v", b.ed.Cam())
	}

	// Space + drag pans the canvas.
	cBefore := b.ed.Cam()
	view.KeyPress(0, ui.KeySpace)
	view.PressButton(ui.Point{X: 400, Y: 300}, 0, 1)
	view.MoveTo(ui.Point{X: 460, Y: 340})
	view.ReleaseButton(ui.Point{X: 460, Y: 340}, 0)
	view.KeyRelease(0, ui.KeySpace)
	view.Frame()
	if b.ed.Cam().X == cBefore.X || b.ed.Cam().Y == cBefore.Y {
		t.Fatalf("Space+drag did not pan: before=%+v after=%+v", cBefore, b.ed.Cam())
	}

	// Zoom reset button / menu resets to 100%.
	if err := view.Click(locales.In("").BoardZoomLabel()); err != nil {
		t.Fatalf("click zoom pill: %v", err)
	}
	view.Frame()
	if err := chooseMenu(view, locales.In("").BoardZoomReset()); err != nil {
		t.Fatalf("choose zoom reset: %v", err)
	}
	view.Frame()
	if b.ed.Cam().Z != 1.0 {
		t.Fatalf("zoom after reset = %v, want 1.0", b.ed.Cam().Z)
	}
}

// TestBoardModifiedKeysDoNotSwitchTools covers the Ctrl/Cmd pass-through:
// a shortcut the canvas has no action for (Ctrl+S, Ctrl+F, Ctrl+R, Ctrl+T,
// Ctrl+Q) and a Ctrl+D with nothing selected used to fall through into the
// bare-key branch and switch the tool, so a half-learned shortcut changed
// what the next click drew.
func TestBoardModifiedKeysDoNotSwitchTools(t *testing.T) {
	for _, mods := range []ui.Modifiers{ui.Cmd, ui.Ctrl} {
		for _, key := range []ui.Key{ui.KeyS, ui.KeyF, ui.KeyR, ui.KeyT, ui.KeyQ, ui.KeyD} {
			t.Run(fmt.Sprintf("mods-%d-key-%d", mods, key), func(t *testing.T) {
				_, b := boardTestRakko(t)
				b.ed.SetTool(editor.ToolSelect)
				ev := ui.KeyEvent{Key: key, Mods: mods}
				if !b.handleBoardKey(ev) {
					t.Fatalf("modified key %v fell through", key)
				}
				if b.ed.Tool != editor.ToolSelect {
					t.Fatalf("modified key %v switched the tool to %v", key, b.ed.Tool)
				}
			})
		}
	}
}

// TestBoardEditingKeysKeepTheirMeaningWithModifiers is the other half of
// the modifier guard: deleting, nudging, editing and dismissing are not
// tool letters, so Cmd/Ctrl must not swallow them like it does Ctrl+S.
func TestBoardEditingKeysKeepTheirMeaningWithModifiers(t *testing.T) {
	for _, mods := range []ui.Modifiers{ui.Cmd, ui.Ctrl} {
		t.Run(fmt.Sprintf("mods-%d", mods), func(t *testing.T) {
			_, b := boardTestRakko(t)
			rect := func() doc.ID {
				b.ed.SetGeoTool("rectangle")
				b.ed.PointerDown(200, 120, 0, 1, editor.Mods{}, 0.1)
				b.ed.PointerMove(320, 260, editor.Mods{}, 0.12)
				b.ed.PointerUp(320, 260, editor.Mods{}, 0.14)
				sel := b.ed.Selection()
				if len(sel) != 1 {
					t.Fatalf("the rectangle was not selected: %v", sel)
				}
				return sel[0]
			}

			// Cmd/Ctrl+Delete removes the selection the way Delete does.
			rect()
			if !b.handleBoardKey(ui.KeyEvent{Key: ui.KeyDelete, Mods: mods}) {
				t.Fatalf("mods %d + Delete fell through", mods)
			}
			if len(b.ed.Selection()) != 0 || len(b.ed.Children(b.ed.Page)) != 0 {
				t.Fatalf("mods %d + Delete left %d selected of %d shapes",
					mods, len(b.ed.Selection()), len(b.ed.Children(b.ed.Page)))
			}

			// An arrow still nudges the selection.
			rect()
			before, ok := b.ed.SelectionBox()
			if !ok {
				t.Fatal("the rectangle has no box")
			}
			if !b.handleBoardKey(ui.KeyEvent{Key: ui.KeyRight, Mods: mods}) {
				t.Fatalf("mods %d + Right fell through", mods)
			}
			after, ok := b.ed.SelectionBox()
			if !ok || after.X <= before.X {
				t.Fatalf("mods %d + Right did not nudge: %+v -> %+v", mods, before, after)
			}

			// Enter opens the shape's text for editing.
			if !b.handleBoardKey(ui.KeyEvent{Key: ui.KeyEnter, Mods: mods}) {
				t.Fatalf("mods %d + Enter fell through", mods)
			}
			if b.ed.Editing == "" {
				t.Fatalf("mods %d + Enter did not start editing", mods)
			}

			// Escape dismisses the edit; the shape it was made on stays
			// selected, as it does without a modifier.
			if !b.handleBoardKey(ui.KeyEvent{Key: ui.KeyEscape, Mods: mods}) {
				t.Fatalf("mods %d + Escape fell through", mods)
			}
			if b.ed.Editing != "" {
				t.Fatalf("mods %d + Escape left editing=%q", mods, b.ed.Editing)
			}
		})
	}
}

func TestBoardPapersThemesAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	view := ui.NewTester(b.boardView, 960, 620)
	view.SetLocale("zh-Hans")

	papers := []string{doc.PaperDots, doc.PaperGrid, doc.PaperLines, doc.PaperBlank}
	themes := []struct {
		name string
		dark bool
	}{
		{"dark", true},
		{"light", false},
	}

	pixMap := map[string][]byte{}
	for _, th := range themes {
		b.SetDarkMode(th.dark)
		for _, p := range papers {
			b.ed.SetPaper(p)
			b.invalidate()
			view.Frame()
			view.Frame()
			img := view.Image()
			key := th.name + "-" + p
			pixMap[key] = bytes.Clone(img.Pix)
			saveTestShot(t, "seg1", "board-"+key+".png", img)
		}
	}

	// All 4 papers in dark theme must produce distinct pixels, and dark != light.
	for i := 0; i < len(papers); i++ {
		for j := i + 1; j < len(papers); j++ {
			aKey := "dark-" + papers[i]
			bKey := "dark-" + papers[j]
			if bytes.Equal(pixMap[aKey], pixMap[bKey]) {
				t.Fatalf("dark papers %s and %s rendered identical pixels", papers[i], papers[j])
			}
		}
		if bytes.Equal(pixMap["dark-"+papers[i]], pixMap["light-"+papers[i]]) {
			t.Fatalf("paper %s dark and light rendered identical pixels", papers[i])
		}
	}

	// Capture titlebar switcher dropdown menu screenshot.
	b.SetDarkMode(true)
	b.ed.SetPaper(doc.PaperDots)
	b.invalidate()
	view.Frame()
	if err := view.Click(b.currentTitle(locales.In("zh-Hans"))); err != nil {
		t.Fatalf("open title switcher: %v", err)
	}
	view.Frame()
	saveTestShot(t, "seg1", "board-title-menu.png", view.Image())
	view.Key(0, ui.KeyEscape)
	view.Frame()

}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: 59, G: 130, B: 246, A: 255}
			if (x/16+y/16)%2 == 0 {
				c = color.RGBA{R: 96, G: 165, B: 250, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBoardSeg2ToolsUndoImageAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// 1. Click Draw toolbar button, switch pen kind in sub-bar, and draw a stroke.
	if err := view.Click(l.BoardToolDraw()); err != nil {
		t.Fatalf("click Draw tool: %v", err)
	}
	view.Frame()
	if b.ed.Tool != editor.ToolDraw {
		t.Fatalf("tool after Draw click = %s", b.ed.Tool)
	}
	if err := view.Click(l.BoardPenFountain()); err != nil {
		t.Fatalf("click PenFountain: %v", err)
	}
	view.Frame()
	if b.ed.Next.PenKind != "pen" {
		t.Fatalf("PenKind = %q, want pen", b.ed.Next.PenKind)
	}
	view.PressButton(ui.Point{X: 200, Y: 260}, 0, 1)
	view.MoveTo(ui.Point{X: 300, Y: 260})
	view.MoveTo(ui.Point{X: 420, Y: 260})
	view.ReleaseButton(ui.Point{X: 420, Y: 260}, 0)
	view.Frame()
	if b.ed.ItemCount() != 1 {
		t.Fatalf("ItemCount after stroke = %d, want 1", b.ed.ItemCount())
	}

	// Capture Draw sub-bar screenshot while visible before undo/erase test.
	saveTestShot(t, "seg2", "board-tools-draw-subbar.png", view.Image())

	// 2. Eraser Partial mode splits the horizontal stroke in two, Undo/Redo restores/re-applies.
	if err := view.Click(l.BoardToolEraser()); err != nil {
		t.Fatalf("click Eraser tool: %v", err)
	}
	view.Frame()
	if err := view.Click(l.BoardEraserPartial()); err != nil {
		t.Fatalf("click Partial eraser: %v", err)
	}
	view.Frame()
	view.PressButton(ui.Point{X: 310, Y: 220}, 0, 1)
	view.MoveTo(ui.Point{X: 310, Y: 300})
	view.ReleaseButton(ui.Point{X: 310, Y: 300}, 0)
	view.Frame()
	if b.ed.ItemCount() != 2 {
		t.Fatalf("ItemCount after partial erase split = %d, want 2", b.ed.ItemCount())
	}
	if err := view.Click(l.BoardUndo()); err != nil {
		t.Fatalf("click Undo: %v", err)
	}
	view.Frame()
	if b.ed.ItemCount() != 1 {
		t.Fatalf("ItemCount after Undo button = %d, want 1", b.ed.ItemCount())
	}
	if err := view.Click(l.BoardRedo()); err != nil {
		t.Fatalf("click Redo: %v", err)
	}
	view.Frame()
	if b.ed.ItemCount() != 2 {
		t.Fatalf("ItemCount after Redo button = %d, want 2", b.ed.ItemCount())
	}

	// 3. Shape picker popover lists and chooses among all 27 geometry shapes.
	if err := view.Click(l.BoardToolShape()); err != nil {
		t.Fatalf("open Shape popover: %v", err)
	}
	view.Frame()
	if !b.shapeMenu {
		t.Fatal("expected shapeMenu popover to open")
	}
	saveTestShot(t, "seg2", "board-tools-shape-menu.png", view.Image())
	if err := view.Click(l.BoardShapeDiamond()); err != nil {
		t.Fatalf("choose Diamond: %v", err)
	}
	view.Frame()
	if b.ed.Tool != editor.ToolGeo || b.ed.Next.Geo != "diamond" {
		t.Fatalf("tool=%s geo=%s after picking diamond", b.ed.Tool, b.ed.Next.Geo)
	}
	view.PressButton(ui.Point{X: 520, Y: 200}, 0, 1)
	view.MoveTo(ui.Point{X: 640, Y: 300})
	view.ReleaseButton(ui.Point{X: 640, Y: 300}, 0)
	view.Frame()
	if b.ed.ItemCount() != 3 {
		t.Fatalf("ItemCount after creating diamond = %d, want 3", b.ed.ItemCount())
	}

	// 4. Keyboard shortcuts (Shift+D highlight, R rect, Cmd+Z undo, Cmd+V image paste, Cmd+U file dialog).
	view.Key(ui.Shift, ui.KeyD)
	view.Frame()
	if b.ed.Tool != editor.ToolHighlight {
		t.Fatalf("Shift+D tool = %s, want highlight", b.ed.Tool)
	}

	pngBytes := makeTestPNG(t, 128, 96)
	origClip := b.seams.ReadClipboardImage
	b.seams.ReadClipboardImage = func() []byte { return pngBytes }
	t.Cleanup(func() { b.seams.ReadClipboardImage = origClip })
	view.Key(ui.Cmd, ui.KeyV)
	view.Frame()
	if b.ed.ItemCount() != 4 {
		t.Fatalf("ItemCount after Cmd+V image paste = %d, want 4", b.ed.ItemCount())
	}

	tmpImg := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(tmpImg, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	origPick := b.seams.OpenImageDialog
	b.seams.OpenImageDialog = func(*mygo.Window) ([]string, error) { return []string{tmpImg}, nil }
	t.Cleanup(func() { b.seams.OpenImageDialog = origPick })
	view.Key(ui.Cmd, ui.KeyU)
	view.Frame()
	if b.ed.ItemCount() != 5 {
		t.Fatalf("ItemCount after Cmd+U image insert = %d, want 5", b.ed.ItemCount())
	}
	if len(b.ed.Doc.Assets) != 1 {
		t.Fatalf("identical pasted & opened image should deduplicate to 1 asset, got %d", len(b.ed.Doc.Assets))
	}

	// 5. Render Seg 2 showcase screenshots if requested.
	if os.Getenv("RAKKO_SHOTS") != "" {
		// Showcase A: All 27 geometry shapes laid out cleanly in a 7x4 grid.
		_, b2 := boardTestRakko(t)
		v2 := ui.NewTester(b2.boardView, 1040, 680)
		v2.SetLocale("zh-Hans")
		const cols = 7
		const cellW, cellH = 128.0, 122.0
		const padX, padY = 66.0, 56.0
		fills := []string{"semi", "solid", "pattern", "none"}
		strokes := []string{"#60A5FA", "#34D399", "#F59E0B", "#EC4899", "#A78BFA"}
		for i, kind := range editor.GeoKinds {
			col := i % cols
			row := i / cols
			x := padX + float64(col)*cellW
			y := padY + float64(row)*cellH
			b2.ed.SetGeoTool(kind)
			b2.ed.Next.Fill = fills[i%len(fills)]
			b2.ed.Next.FillColor = strokes[i%len(strokes)]
			b2.ed.Next.Stroke = strokes[i%len(strokes)]
			b2.ed.Next.Size = "m"
			b2.ed.PointerDown(x, y, 0, 1, editor.Mods{}, float64(i)*0.1)
			b2.ed.PointerMove(x+96, y+68, editor.Mods{}, float64(i)*0.1+0.02)
			b2.ed.PointerUp(x+96, y+68, editor.Mods{}, float64(i)*0.1+0.04)
		}
		b2.ed.SelectNone()
		b2.ed.SetTool(editor.ToolSelect)
		v2.Frame()
		v2.Frame()
		saveTestShot(t, "seg2", "board-all-27-shapes.png", v2.Image())

		// Showcase B: Brushes, highlight layer order, partial erase split, frame clip, sticky note, text, image.
		_, b3 := boardTestRakko(t)
		v3 := ui.NewTester(b3.boardView, 1040, 680)
		v3.SetLocale("zh-Hans")

		// Frame with overflowing clipped child.
		b3.ed.SetTool(editor.ToolFrame)
		b3.ed.PointerDown(60, 70, 0, 1, editor.Mods{}, 0.1)
		b3.ed.PointerMove(390, 290, editor.Mods{}, 0.2)
		b3.ed.PointerUp(390, 290, editor.Mods{}, 0.3)

		b3.ed.SetGeoTool("rounded-rect")
		b3.ed.Next.Fill = "semi"
		b3.ed.PointerDown(250, 130, 0, 1, editor.Mods{}, 0.4)
		b3.ed.PointerMove(440, 240, editor.Mods{}, 0.5)
		b3.ed.PointerUp(440, 240, editor.Mods{}, 0.6)

		// Inserted image inside Frame.
		b3.insertImageBytes(pngBytes, "png", "badge.png", geo.V(160, 175))

		// Highlight under a star shape.
		b3.ed.Next.Fill = "solid"
		b3.ed.SetGeoTool("star")
		b3.ed.PointerDown(520, 100, 0, 1, editor.Mods{}, 0.7)
		b3.ed.PointerMove(640, 220, editor.Mods{}, 0.8)
		b3.ed.PointerUp(640, 220, editor.Mods{}, 0.9)

		b3.ed.SetTool(editor.ToolHighlight)
		b3.ed.PointerDown(490, 160, 0, 1, editor.Mods{}, 1.0)
		b3.ed.PointerMove(670, 160, editor.Mods{}, 1.1)
		b3.ed.PointerUp(670, 160, editor.Mods{}, 1.2)

		// Sticky Note + Text.
		b3.ed.CreateNote(geo.V(820, 165), "Frame & Highlight & Partial Erase")
		b3.ed.CreateText(geo.V(720, 320), "Rakko v1186 Canvas")

		// 3 Pen kinds + Shift straight polyline + auto-closed loop.
		pens := []string{"normal", "pen", "marker"}
		for pi, pk := range pens {
			y0 := 370.0 + float64(pi)*55.0
			b3.ed.SetTool(editor.ToolDraw)
			b3.ed.SetPenKind(pk)
			b3.ed.PointerDownPressure(90, y0, 0, 1, 0.3, true, editor.Mods{}, 2.0+float64(pi))
			b3.ed.PointerMovePressure(220, y0-18, 0.9, true, editor.Mods{}, 2.1+float64(pi))
			b3.ed.PointerMovePressure(360, y0+14, 0.5, true, editor.Mods{}, 2.2+float64(pi))
			b3.ed.PointerUp(360, y0+14, editor.Mods{}, 2.3+float64(pi))
		}
		// Partial erase splits the marker & pen strokes vertically.
		b3.ed.SetTool(editor.ToolEraser)
		b3.ed.SetEraserMode(editor.EraserPartial)
		b3.ed.PointerDown(225, 340, 0, 1, editor.Mods{}, 5.0)
		b3.ed.PointerMove(225, 510, editor.Mods{}, 5.1)
		b3.ed.PointerUp(225, 510, editor.Mods{}, 5.2)

		b3.ed.SetTool(editor.ToolSelect)
		b3.ed.AgeTrails(6.0)
		v3.Frame()
		v3.Frame()
		saveTestShot(t, "seg2", "board-brushes-partial-erase.png", v3.Image())
	}
}

func TestBoardSeg3SelectionSnapLabelsAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// 1. Create two rectangles, click Lasso button & verify S shortcut, select via Lasso.
	b.ed.SetGeoTool("rectangle")
	b.ed.PointerDown(120, 140, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(260, 230, editor.Mods{}, 0.2)
	b.ed.PointerUp(260, 230, editor.Mods{}, 0.3)
	rectA := b.ed.Selection()[0]

	b.ed.SetGeoTool("arrow-right")
	b.ed.PointerDown(420, 140, 0, 1, editor.Mods{}, 0.4)
	b.ed.PointerMove(540, 230, editor.Mods{}, 0.5)
	b.ed.PointerUp(540, 230, editor.Mods{}, 0.6)
	arrowShape := b.ed.Selection()[0]

	view.Key(0, ui.KeyS)
	view.Frame()
	if b.ed.Tool != editor.ToolLasso {
		t.Fatalf("S shortcut tool = %s, want lasso", b.ed.Tool)
	}

	// Sweep lasso around arrowShape while capturing mid-drag lasso screenshot.
	view.PressButton(ui.Point{X: 400, Y: 120}, 0, 1)
	view.MoveTo(ui.Point{X: 560, Y: 120})
	view.MoveTo(ui.Point{X: 560, Y: 250})
	view.MoveTo(ui.Point{X: 400, Y: 250})
	view.Frame()
	saveTestShot(t, "seg3", "board-lasso.png", view.Image())
	view.ReleaseButton(ui.Point{X: 400, Y: 250}, 0)
	view.Frame()
	if !b.ed.IsSelected(arrowShape) || b.ed.Tool != editor.ToolSelect {
		t.Fatalf("after lasso sel=%v tool=%s", b.ed.Selection(), b.ed.Tool)
	}

	// 2. Press Enter to edit arrowShape label inline via TextAreaBase, type text, commit with Cmd+Enter.
	view.Key(0, ui.KeyEnter)
	view.Frame()
	view.Frame()
	if b.ed.Editing != arrowShape {
		t.Fatalf("Enter did not start editing arrowShape: Editing=%s", b.ed.Editing)
	}
	view.Type("Flow Step")
	view.Frame()
	saveTestShot(t, "seg3", "board-inline-edit.png", view.Image())
	view.Key(ui.Cmd, ui.KeyEnter)
	view.Frame()
	if b.ed.Editing != "" || b.ed.Doc.Shapes[arrowShape].Text != "Flow Step" {
		t.Fatalf("Cmd+Enter did not commit edit: Editing=%q Text=%q", b.ed.Editing, b.ed.Doc.Shapes[arrowShape].Text)
	}

	// 3. Arrow key nudge (1px and Shift 10px) + Escape layered exit.
	x0, y0 := b.ed.Doc.Shapes[arrowShape].X, b.ed.Doc.Shapes[arrowShape].Y
	view.Key(ui.Shift, ui.KeyRight)
	view.Key(0, ui.KeyDown)
	view.Frame()
	if b.ed.Doc.Shapes[arrowShape].X != x0+10 || b.ed.Doc.Shapes[arrowShape].Y != y0+1 {
		t.Fatalf("Arrow nudge pos = (%v,%v), want (%v,%v)", b.ed.Doc.Shapes[arrowShape].X, b.ed.Doc.Shapes[arrowShape].Y, x0+10, y0+1)
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if len(b.ed.Selection()) != 0 {
		t.Fatalf("Escape did not clear selection: %v", b.ed.Selection())
	}

	// 4. Cmd+' toggles Grid snap and More menu shows Always Snap / Snap to Grid.
	view.Key(ui.Cmd, ui.KeyQuote)
	view.Frame()
	if !b.ed.Grid {
		t.Fatal("Cmd+' did not toggle Grid snap on")
	}
	if err := view.Click(l.BoardMore()); err != nil {
		t.Fatalf("open More menu: %v", err)
	}
	view.Frame()
	if !view.HasText(l.BoardSnapAlways()) || !view.HasText(l.BoardSnapGrid()) {
		t.Fatalf("More menu missing snap items: %v", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	view.Key(ui.Cmd, ui.KeyQuote)
	view.Frame()

	// 5. Render showcase screenshots for Selection+Handles+Badge+Flip+GrowY and Smart Guides.
	if os.Getenv("RAKKO_SHOTS") != "" {
		// Showcase A: Selected rotated shape (8 handles + size badge) + flipped arrow-right + GrowY geo/note + Frame title.
		b.ed.Select(rectA)
		b.ed.StartEditing(rectA)
		b.ed.EditText = "Auto Grow\nLine 2\nLine 3\nLine 4\nLine 5"
		b.ed.EditChanged()
		b.ed.StopEditing()

		// Flip arrowShape horizontally via negative resize and rotate rectA 18 deg.
		b.ed.Select(arrowShape)
		ab := b.ed.PageBounds(arrowShape)
		b.ed.PointerDown(ab.MaxX(), ab.Center().Y, 0, 1, editor.Mods{}, 2.0)
		b.ed.PointerMove(ab.X-ab.W, ab.Center().Y, editor.Mods{}, 2.1)
		b.ed.PointerUp(ab.X-ab.W, ab.Center().Y, editor.Mods{}, 2.2)

		// Frame with custom name and sticky note with GrowY.
		b.ed.SetTool(editor.ToolFrame)
		b.ed.PointerDown(560, 100, 0, 1, editor.Mods{}, 3.0)
		b.ed.PointerMove(900, 360, editor.Mods{}, 3.1)
		b.ed.PointerUp(900, 360, editor.Mods{}, 3.2)
		frameID := b.ed.Selection()[0]
		b.ed.StartEditing(frameID)
		b.ed.EditText = "Labeled Frame"
		b.ed.EditChanged()
		b.ed.StopEditing()

		noteID := b.ed.CreateNote(geo.V(730, 240), "")
		b.ed.StartEditing(noteID)
		b.ed.EditText = "Sticky Note\nAuto GrowY\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7"
		b.ed.EditChanged()
		b.ed.StopEditing()

		// Select rectA and rotate it 15 deg so screenshot shows rotated box, 8 rotated handles, and WxH badge.
		b.ed.Select(rectA)
		rb := b.ed.PageBounds(rectA)
		b.ed.PointerDown(rb.MaxX()+10, rb.Y-10, 0, 1, editor.Mods{}, 4.0)
		b.ed.PointerMove(rb.Center().X+80, rb.Center().Y-20, editor.Mods{Shift: true}, 4.1)
		b.ed.PointerUp(rb.Center().X+80, rb.Center().Y-20, editor.Mods{Shift: true}, 4.2)
		b.ed.Hovered = ""

		view.Frame()
		view.Frame()
		saveTestShot(t, "seg3", "board-selection-handles-badge.png", view.Image())

		// Showcase B: Active drag with smart alignment guides (Snap=true).
		b.ed.Snap = true
		b.ed.SetGeoTool("rounded-rect")
		b.ed.PointerDown(160, 360, 0, 1, editor.Mods{}, 5.0)
		b.ed.PointerMove(300, 440, editor.Mods{}, 5.1)
		b.ed.PointerUp(300, 440, editor.Mods{}, 5.2)
		mover := b.ed.Selection()[0]
		b.ed.Select(mover)
		// Drag mover so its left edge aligns with rectA's left edge (or arrowShape's).
		mb := b.ed.PageBounds(mover)
		rb2 := b.ed.PageBounds(arrowShape)
		b.ed.PointerDown(mb.Center().X, mb.Center().Y, 0, 1, editor.Mods{}, 6.0)
		b.ed.PointerMove(rb2.Center().X+2, mb.Center().Y, editor.Mods{}, 6.1)
		view.Frame()
		saveTestShot(t, "seg3", "board-smart-guides.png", view.Image())
		b.ed.PointerUp(rb2.Center().X+2, mb.Center().Y, editor.Mods{}, 6.2)
	}
}

func TestBoardSeg4ArrowsLinesVerticesSmartDrawAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// 1. Toolbar & shortcuts A (Arrow) and L (Line).
	if err := view.Click(l.BoardToolArrow()); err != nil {
		t.Fatalf("click Arrow tool: %v", err)
	}
	view.Frame()
	if b.ed.Tool != editor.ToolArrow {
		t.Fatalf("tool after Arrow click = %s, want arrow", b.ed.Tool)
	}
	view.Key(0, ui.KeyL)
	view.Frame()
	if b.ed.Tool != editor.ToolLine {
		t.Fatalf("L shortcut tool = %s, want line", b.ed.Tool)
	}

	// 2. Create 2 boxes, connect with an arrow via UI mouse drag, move boxB, verify arrow follows.
	b.ed.SetGeoTool("rounded-rect")
	b.ed.Next.Stroke = "#60A5FA"
	b.ed.Next.Fill = "semi"
	b.ed.Next.FillColor = "#60A5FA"
	b.ed.PointerDown(100, 100, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(230, 170, editor.Mods{}, 0.2)
	b.ed.PointerUp(230, 170, editor.Mods{}, 0.3)
	boxA := b.ed.Selection()[0]

	b.ed.SetGeoTool("diamond")
	b.ed.Next.Stroke = "#34D399"
	b.ed.Next.FillColor = "#34D399"
	b.ed.PointerDown(420, 95, 0, 1, editor.Mods{}, 0.4)
	b.ed.PointerMove(560, 175, editor.Mods{}, 0.5)
	b.ed.PointerUp(560, 175, editor.Mods{}, 0.6)
	boxB := b.ed.Selection()[0]

	view.Key(0, ui.KeyA)
	view.Frame()
	view.PressButton(ui.Point{X: 165, Y: 165}, 0, 1)
	view.MoveTo(ui.Point{X: 490, Y: 165})
	view.Frame()
	view.ReleaseButton(ui.Point{X: 490, Y: 165}, 0)
	view.Frame()
	if len(b.ed.Selection()) != 1 {
		t.Fatalf("expected arrow selected after draw, got %v", b.ed.Selection())
	}
	boundArrow := b.ed.Selection()[0]
	if len(b.ed.BindingsTo(boxA)) != 1 || len(b.ed.BindingsTo(boxB)) != 1 {
		t.Fatalf("expected bindings on boxA and boxB")
	}

	// Move boxB down and verify arrow follows.
	b.ed.Select(boxB)
	b.ed.Nudge(0, 90)
	infoMoved := b.ed.Arrow(b.ed.Doc.Shapes[boundArrow])
	endPage := b.ed.PageMat(boundArrow).Apply(infoMoved.End)
	if endPage.Y < 190 {
		t.Fatalf("bound arrow End page Y = %v after moving boxB down", endPage.Y)
	}

	if os.Getenv("RAKKO_SHOTS") != "" {
		// Showcase A: Bound following arrow (curved with label), elbow arrow, 8 arrowhead gallery, cubic spline line.
		b.ed.Next.Fill = "none"
		// Bend the bound arrow (boxA -> boxB) into an upward arc and add label.
		b.ed.Select(boundArrow)
		midPage := b.ed.PageMat(boundArrow).Apply(infoMoved.Mid)
		b.ed.PointerDown(midPage.X, midPage.Y, 0, 1, editor.Mods{}, 1.0)
		b.ed.PointerMove(midPage.X, midPage.Y-70, editor.Mods{}, 1.1)
		b.ed.PointerUp(midPage.X, midPage.Y-70, editor.Mods{}, 1.2)
		b.ed.StartEditing(boundArrow)
		b.ed.EditText = "curved + bound"
		b.ed.EditChanged()
		b.ed.StopEditing()

		// Add an elbow arrow from boxA bottom to a third shape boxC.
		b.ed.SetGeoTool("cylinder")
		b.ed.Next.Stroke = "#FBBF24"
		b.ed.Next.Fill = "semi"
		b.ed.Next.FillColor = "#FBBF24"
		b.ed.PointerDown(320, 340, 0, 1, editor.Mods{}, 1.3)
		b.ed.PointerMove(440, 420, editor.Mods{}, 1.4)
		b.ed.PointerUp(440, 420, editor.Mods{}, 1.5)
		boxC := b.ed.Selection()[0]

		b.ed.Next.ArrowKind = "elbow"
		b.ed.Next.Stroke = "#FBBF24"
		b.ed.SetTool(editor.ToolArrow)
		b.ed.PointerDown(165, 135, 0, 1, editor.Mods{}, 1.6)
		b.ed.PointerMove(380, 380, editor.Mods{}, 1.7)
		b.ed.PointerUp(380, 380, editor.Mods{}, 1.8)
		elbowID := b.ed.Selection()[0]
		b.ed.StartEditing(elbowID)
		b.ed.EditText = "elbow"
		b.ed.EditChanged()
		b.ed.StopEditing()

		// Add a cubic spline line from boxC to boxB and pull its midpoint into a smooth curve.
		b.ed.Next.Spline = "cubic"
		b.ed.Next.Stroke = "#A78BFA"
		b.ed.SetTool(editor.ToolLine)
		b.ed.PointerDown(380, 380, 0, 1, editor.Mods{}, 1.9)
		b.ed.PointerMove(490, 225, editor.Mods{}, 2.0)
		b.ed.PointerUp(490, 225, editor.Mods{}, 2.1)
		lineID := b.ed.Selection()[0]
		var lineVirt geo.Vec
		for _, h := range b.ed.Handles() {
			if h.Kind == editor.HandleLinePoint && h.Virtual {
				lineVirt = h.Point
				break
			}
		}
		b.ed.PointerDown(lineVirt.X, lineVirt.Y, 0, 1, editor.Mods{}, 2.2)
		b.ed.PointerMove(lineVirt.X+80, lineVirt.Y+30, editor.Mods{}, 2.3)
		b.ed.PointerUp(lineVirt.X+80, lineVirt.Y+30, editor.Mods{}, 2.4)
		_ = boxC
		_ = lineID

		// Right-side gallery: all 8 arrowhead styles (HeadStart + HeadEnd) + 3 routes.
		b.ed.Next.ArrowKind = "arc"
		for i, head := range editor.ArrowHeads {
			y := 90.0 + float64(i)*64.0
			b.ed.Next.HeadStart = head
			b.ed.Next.HeadEnd = head
			b.ed.Next.Stroke = "#E8E8EA"
			b.ed.SetTool(editor.ToolArrow)
			b.ed.PointerDown(650, y, 0, 1, editor.Mods{Cmd: true}, 3.0+float64(i)*0.1)
			b.ed.PointerMove(880, y, editor.Mods{Cmd: true}, 3.02+float64(i)*0.1)
			b.ed.PointerUp(880, y, editor.Mods{Cmd: true}, 3.04+float64(i)*0.1)
			aid := b.ed.Selection()[0]
			b.ed.StartEditing(aid)
			b.ed.EditText = head
			b.ed.EditChanged()
			b.ed.StopEditing()
		}
		b.ed.Select(boundArrow)
		view.Frame()
		view.Frame()
		saveTestShot(t, "seg4", "board-arrows-routes-heads.png", view.Image())

		// Showcase B: Polygon & Curve vertex editing + smart recognized shapes.
		_, b2 := boardTestRakko(t)
		v2 := ui.NewTester(b2.boardView, 1040, 680)
		v2.SetLocale("zh-Hans")
		b2.ed.SetGeoTool("curve")
		b2.ed.Next.Stroke = "#22D3EE"
		b2.ed.PointerDown(100, 140, 0, 1, editor.Mods{}, 0.1)
		b2.ed.PointerMove(420, 320, editor.Mods{}, 0.2)
		b2.ed.PointerUp(420, 320, editor.Mods{}, 0.3)
		curveID := b2.ed.Selection()[0]

		b2.ed.SetGeoTool("polygon")
		b2.ed.Next.Stroke = "#F472B6"
		b2.ed.Next.Fill = "semi"
		b2.ed.Next.FillColor = "#F472B6"
		b2.ed.PointerDown(540, 120, 0, 1, editor.Mods{}, 0.4)
		b2.ed.PointerMove(760, 340, editor.Mods{}, 0.5)
		b2.ed.PointerUp(760, 340, editor.Mods{}, 0.6)
		polyID := b2.ed.Selection()[0]

		// Smart dwell-recognized circle at bottom left preserving thick PenWidth=5.
		b2.ed.SetTool(editor.ToolDraw)
		b2.ed.Next.PenWidth = 5
		b2.ed.Next.Stroke = "#4ADE80"
		b2.ed.PointerDown(280, 460, 0, 1, editor.Mods{}, 1.0)
		for i := 1; i <= 24; i++ {
			ang := 2 * math.Pi * float64(i) / 24
			b2.ed.PointerMove(210+70*math.Cos(ang), 460+70*math.Sin(ang), editor.Mods{}, 1.0+float64(i)*0.02)
		}
		b2.ed.PointerMove(280, 460, editor.Mods{Shift: true}, 2.0)
		b2.ed.PointerUp(280, 460, editor.Mods{Shift: true}, 2.05)

		b2.ed.EditVertices(polyID)
		var polyVirt geo.Vec
		for _, h := range b2.ed.Handles() {
			if h.Kind == editor.HandleGeoVertex && h.Virtual {
				polyVirt = h.Point
				break
			}
		}
		b2.ed.PointerDown(polyVirt.X, polyVirt.Y, 0, 1, editor.Mods{}, 2.2)
		b2.ed.PointerMove(polyVirt.X+40, polyVirt.Y-35, editor.Mods{}, 2.3)
		b2.ed.PointerUp(polyVirt.X+40, polyVirt.Y-35, editor.Mods{}, 2.4)
		_ = curveID
		v2.Frame()
		v2.Frame()
		saveTestShot(t, "seg4", "board-vertex-editing-smartdraw.png", v2.Image())
	}
}

func TestBoardSeg5PropertyPanelLooksFontsAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// Build a showcase canvas covering shapes (hatch/dashed/solid), bound curved arrow,
	// fountain pen stroke, and 4 fonts with EN+CN mixed strings.
	b.ed.SetLook(doc.LookSketch)

	// 1. Geo diamond with diagonal pattern hatch + dashed border + EN/CN label.
	b.ed.SetGeoTool("diamond")
	b.ed.PointerDown(80, 90, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(260, 230, editor.Mods{}, 0.2)
	b.ed.PointerUp(260, 230, editor.Mods{}, 0.3)
	diamondID := b.ed.Selection()[0]
	b.ed.StartEditing(diamondID)
	b.ed.EditText = "Hello 世界"
	b.ed.EditChanged()
	b.ed.StopEditing()

	b.ed.Select(diamondID)
	view.Frame()
	// Drive Shape Property Panel controls via UI clicks: switch color swatch, Fill tab, Fill=pattern, Dash=dash, Width=L.
	if err := view.Click("#38BDF8"); err != nil {
		t.Fatalf("click swatch #38BDF8: %v", err)
	}
	if err := view.Click(l.BoardPropFillTab()); err != nil {
		t.Fatalf("click Fill tab: %v", err)
	}
	view.Frame()
	if err := view.Click("#4ADE80"); err != nil {
		t.Fatalf("click fill swatch #4ADE80: %v", err)
	}
	if err := view.Click(l.BoardPropFillPattern()); err != nil {
		t.Fatalf("click Fill=pattern: %v", err)
	}
	if err := view.Click(l.BoardPropDashDashed()); err != nil {
		t.Fatalf("click Dash=dash: %v", err)
	}
	if err := view.Click("L"); err != nil {
		t.Fatalf("click Width=L: %v", err)
	}
	view.Frame()
	if sh := b.ed.Doc.Shapes[diamondID]; sh.Color != "#38BDF8" || sh.FillColor != "#4ADE80" || sh.Fill != "pattern" || sh.Dash != "dash" || sh.Size != "l" {
		t.Fatalf("UI property panel clicks mismatch shape state: %+v", sh)
	}

	// Second sketch rounded-rect for arrow target & contrast.
	b.ed.SetGeoTool("rounded-rect")
	b.ed.Next.Fill = "semi"
	b.ed.Next.Stroke = "#F472B6"
	b.ed.Next.FillColor = "#F472B6"
	b.ed.Next.Dash = "solid"
	b.ed.Next.Size = "m"
	b.ed.PointerDown(420, 100, 0, 1, editor.Mods{}, 0.4)
	b.ed.PointerMove(640, 220, editor.Mods{}, 0.5)
	b.ed.PointerUp(640, 220, editor.Mods{}, 0.6)
	targetRect := b.ed.Selection()[0]
	b.ed.StartEditing(targetRect)
	b.ed.EditText = "Rakko 白板 · Sketch"
	b.ed.EditChanged()
	b.ed.StopEditing()

	// Add 4 font comparison text items at bottom-left.
	fontLabels := []struct {
		font string
		text string
		y    float64
	}{
		{"sketch", "Sketch 手写: Shantell + 悠哉 Yozai", 310},
		{"sans", "Sans 无衬线: System UI · 混合排版", 355},
		{"serif", "Serif 衬线: Georgia · 经典衬线体", 400},
		{"mono", "Mono 等宽: Code 123 · 编程等宽", 445},
	}
	var textIDs []doc.ID
	for i, fl := range fontLabels {
		b.ed.SetTool(editor.ToolText)
		b.ed.Next.Stroke = "#E8E8EA"
		b.ed.Next.Font = fl.font
		b.ed.Next.FontSize = 20
		b.ed.PointerDown(80, fl.y, 0, 1, editor.Mods{}, 0.7+float64(i)*0.05)
		b.ed.PointerUp(80, fl.y, editor.Mods{}, 0.71+float64(i)*0.05)
		tid := b.ed.Editing
		b.ed.EditText = fl.text
		b.ed.EditChanged()
		b.ed.StopEditing()
		textIDs = append(textIDs, tid)
	}

	// Capture 1: Geo shape selected -> Shape Property Panel.
	b.ed.Select(diamondID)
	b.propFillTab = false
	b.invalidate()
	view.Frame()
	view.Frame()
	saveTestShot(t, "seg5", "01-prop-shape-sketch.png", view.Image())

	// Capture 2: Arrow bound between diamond & rounded-rect -> Arrow Property Panel.
	b.ed.Next.Font = "sketch"
	b.ed.SetTool(editor.ToolArrow)
	b.ed.Next.Stroke = "#FBBF24"
	b.ed.PointerDown(250, 160, 0, 1, editor.Mods{}, 1.0)
	b.ed.PointerMove(430, 160, editor.Mods{}, 1.05)
	b.ed.PointerUp(430, 160, editor.Mods{}, 1.1)
	arrowID := b.ed.Selection()[0]
	b.invalidate()
	view.Frame()
	if err := view.Click(l.BoardPropRouteCurve()); err != nil {
		t.Fatalf("click Curve route: %v", err)
	}
	view.Frame()
	if b.ed.Doc.Shapes[arrowID].Bend == 0 {
		t.Fatalf("expected Curve click to set Bend")
	}
	view.Frame()
	saveTestShot(t, "seg5", "02-prop-arrow-curve.png", view.Image())

	// Capture 3: Fountain Pen freehand stroke -> Draw Property Panel.
	b.ed.SetTool(editor.ToolDraw)
	b.ed.Next.PenKind = "pen"
	b.ed.Next.PenWidth = 5
	b.ed.Next.Stroke = "#22D3EE"
	b.ed.PointerDown(470, 320, 0, 1, editor.Mods{}, 1.2)
	for i := 1; i <= 14; i++ {
		tStep := float64(i) / 14.0
		b.ed.PointerMove(470+tStep*220, 320+32*math.Sin(tStep*math.Pi*2), editor.Mods{}, 1.2+float64(i)*0.02)
	}
	b.ed.PointerUp(690, 320, editor.Mods{}, 1.5)
	kids := b.ed.Children(b.ed.Page)
	drawID := kids[len(kids)-1]
	b.ed.SetTool(editor.ToolSelect)
	b.ed.Select(drawID)
	b.invalidate()
	view.Frame()
	if err := view.Click("8"); err != nil {
		t.Fatalf("click PenWidth 8: %v", err)
	}
	view.Frame()
	if b.ed.Doc.Shapes[drawID].PenWidth != 8 {
		t.Fatalf("expected PenWidth 8 after UI click, got %v", b.ed.Doc.Shapes[drawID].PenWidth)
	}
	saveTestShot(t, "seg5", "03-prop-draw-pen.png", view.Image())

	// Capture 4: 4 Fonts + Text Property Panel.
	b.ed.Select(textIDs[0])
	b.invalidate()
	view.Frame()
	if err := view.Click(l.BoardPropBold()); err != nil {
		t.Fatalf("click Bold toggle: %v", err)
	}
	view.Frame()
	if !b.ed.Doc.Shapes[textIDs[0]].Bold {
		t.Fatalf("expected Bold=true after UI click")
	}
	saveTestShot(t, "seg5", "04-prop-text-fonts.png", view.Image())

	// Capture 5: Eraser tool -> Eraser Property Panel + Object/Partial toggle.
	if err := view.Click(l.BoardToolEraser()); err != nil {
		t.Fatalf("click Eraser tool: %v", err)
	}
	view.Frame()
	if err := view.Click(l.BoardEraserPartial()); err != nil {
		t.Fatalf("click Partial eraser toggle: %v", err)
	}
	view.Frame()
	if b.ed.Next.EraserMode != editor.EraserPartial {
		t.Fatalf("EraserMode = %q, want partial", b.ed.Next.EraserMode)
	}
	saveTestShot(t, "seg5", "05-prop-eraser.png", view.Image())

	// Capture 6 & 7: Switch to Clean and Mono looks via More menu.
	b.ed.SetTool(editor.ToolSelect)
	b.ed.SelectNone()
	b.invalidate()
	view.Frame()
	for _, lk := range []struct {
		item string
		want string
		file string
	}{
		{l.BoardLookSection() + " · " + l.BoardLookClean(), doc.LookClean, "06-look-clean.png"},
		{l.BoardLookSection() + " · " + l.BoardLookMono(), doc.LookMono, "07-look-mono.png"},
	} {
		if err := view.Click(l.BoardMore()); err != nil {
			t.Fatalf("open More menu: %v", err)
		}
		view.Frame()
		if err := view.Click(lk.item); err != nil {
			t.Fatalf("click Look %s: %v", lk.item, err)
		}
		view.Frame()
		view.Frame()
		if b.ed.Look() != lk.want {
			t.Fatalf("Look() = %q, want %q", b.ed.Look(), lk.want)
		}
		saveTestShot(t, "seg5", lk.file, view.Image())
	}
}

func TestBoardSeg6ActionsNavPagesFocusAndScreenshots(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// Seed 2 pages and 3 shapes on page 1 so Context Menu, Zoom Menu, Minimap,
	// Back-to-Content, Page Switcher, Tool Lock, and Focus Mode are all exercised.
	b.ed.AddPage("第二页")
	p1 := b.ed.Pages()[0].ID
	b.ed.SwitchPage(p1)

	b.ed.SetGeoTool("rounded-rect")
	b.ed.Next.Stroke = "#38BDF8"
	b.ed.Next.Fill = "semi"
	b.ed.Next.FillColor = "#38BDF8"
	b.ed.PointerDown(160, 130, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(320, 220, editor.Mods{}, 0.12)
	b.ed.PointerUp(320, 220, editor.Mods{}, 0.14)
	r1 := b.ed.Selection()[0]
	b.ed.StartEditing(r1)
	b.ed.EditText = "节点 A"
	b.ed.EditChanged()
	b.ed.StopEditing()

	b.ed.SetGeoTool("diamond")
	b.ed.Next.Stroke = "#F472B6"
	b.ed.Next.Fill = "pattern"
	b.ed.Next.FillColor = "#F472B6"
	b.ed.PointerDown(440, 130, 0, 1, editor.Mods{}, 0.2)
	b.ed.PointerMove(600, 230, editor.Mods{}, 0.22)
	b.ed.PointerUp(600, 230, editor.Mods{}, 0.24)

	b.ed.SetTool(editor.ToolArrow)
	b.ed.Next.Stroke = "#FACC15"
	b.ed.PointerDown(310, 175, 0, 1, editor.Mods{}, 0.3)
	b.ed.PointerMove(450, 180, editor.Mods{}, 0.32)
	b.ed.PointerUp(450, 180, editor.Mods{}, 0.34)
	b.ed.SetTool(editor.ToolSelect)
	b.ed.Select(r1)
	view.Frame()

	// 1. Selection Right-Click Context Menu screenshot + verify commands exist.
	view.RightClickAt(ui.Point{X: 240, Y: 200})
	view.Frame()
	for _, want := range []string{l.BoardCtxCut(), l.BoardCtxCopy(), l.BoardCtxArrange(), l.BoardCtxOrder(), l.BoardCtxTransform(), l.BoardPageMoveTo(), l.BoardZoomFitSel()} {
		if !view.HasText(want) {
			t.Fatalf("missing context menu item %q in %v", want, view.Texts())
		}
	}
	saveTestShot(t, "seg6", "01-context-menu-selection.png", view.Image())
	view.Key(0, ui.KeyEscape)
	view.Frame()

	// 2. Blank Canvas Right-Click Context Menu.
	view.RightClickAt(ui.Point{X: 80, Y: 420})
	view.Frame()
	if !view.HasText(l.BoardCtxUnlockAll()) || !view.HasText(l.BoardFocusMode()) {
		t.Fatalf("missing blank context menu items in %v", view.Texts())
	}
	saveTestShot(t, "seg6", "02-context-menu-blank.png", view.Image())
	view.Key(0, ui.KeyEscape)
	view.Frame()

	// 3. Zoom % Popover Menu in Nav Capsule.
	if err := view.Click("100%"); err != nil {
		t.Fatalf("click zoom percentage menu: %v", err)
	}
	view.Frame()
	saveTestShot(t, "seg6", "03-zoom-menu.png", view.Image())

	// Toggle Minimap from Zoom menu & capture Minimap screenshot + test drag pan.
	if err := view.Click(l.BoardMinimapShow()); err != nil {
		t.Fatalf("click Show Minimap: %v", err)
	}
	view.Frame()
	view.Frame()
	if !b.minimap {
		t.Fatal("expected minimap enabled")
	}
	saveTestShot(t, "seg6", "04-minimap-open.png", view.Image())

	// Drag inside Minimap (bottom-left at x~90, y~540 inside stage height ~650 -> stage top 30) pans camera.
	camBefore := b.ed.Cam()
	view.PressButton(ui.Point{X: 40, Y: 560}, 0, 1)
	view.MoveTo(ui.Point{X: 140, Y: 520})
	view.ReleaseButton(ui.Point{X: 140, Y: 520}, 0)
	view.Frame()
	if b.ed.Cam() == camBefore {
		t.Fatalf("expected minimap click/drag to pan camera")
	}

	// 4. Pan far away -> Back-to-Content pill appears -> click restores content.
	b.ed.SetCam(editor.Camera{X: -4000, Y: -3000, Z: 1})
	b.invalidate()
	view.Frame()
	view.Frame()
	if b.ed.ContentVisible() {
		t.Fatal("expected ContentVisible=false when panned away")
	}
	saveTestShot(t, "seg6", "05-back-to-content.png", view.Image())
	if err := view.Click(l.BoardBackToContent()); err != nil {
		t.Fatalf("click Back-to-Content pill: %v", err)
	}
	view.Frame()
	if !b.ed.ContentVisible() {
		t.Fatal("expected ContentVisible=true after clicking Back-to-Content")
	}

	// 5. Page Switcher popover in top title bar.
	b.minimap = false
	b.invalidate()
	pgName := b.pageTitle(l, b.ed.ActivePageInfo())
	if err := view.Click(pgName); err != nil {
		t.Fatalf("open Page Switcher: %v", err)
	}
	view.Frame()
	saveTestShot(t, "seg6", "07-pages-menu.png", view.Image())
	view.Key(0, ui.KeyEscape)
	view.Frame()

	// 6. Focus Mode (⌘. / menu) hides floating chrome and shows subtle Exit Focus pill.
	view.Key(ui.Cmd, ui.KeyPeriod)
	view.Frame()
	view.Frame()
	if !b.focusMode {
		t.Fatal("expected FocusMode=true on Cmd+.")
	}
	saveTestShot(t, "seg6", "06-focus-mode.png", view.Image())
	if err := view.Click(l.BoardFocusExit()); err != nil {
		t.Fatalf("click Exit Focus pill: %v", err)
	}
	view.Frame()
	if b.focusMode {
		t.Fatal("expected FocusMode=false after clicking Exit Focus")
	}

	// 7. Keyboard Q toggles Tool Lock.
	view.Key(0, ui.KeyQ)
	view.Frame()
	if !b.ed.ToolLocked {
		t.Fatal("expected Q shortcut to lock tool")
	}
}

func TestBoardSeg7ExportClipboardDragCropLaserRadialNarrow(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// 1. Wide multi-tile scene (> 1024px PNG export width) testing seamless 1024px tile stitching.
	b.ed.SetGeoTool("rectangle")
	b.ed.Next.Stroke = "#38BDF8"
	b.ed.Next.Fill = "solid"
	b.ed.Next.FillColor = "#38BDF8"
	b.ed.PointerDown(40, 80, 0, 1, editor.Mods{}, 0.1)
	b.ed.PointerMove(1240, 260, editor.Mods{}, 0.12)
	b.ed.PointerUp(1240, 260, editor.Mods{}, 0.14)
	barID := b.ed.Selection()[0]

	b.ed.SetGeoTool("diamond")
	b.ed.Next.Stroke = "#F472B6"
	b.ed.Next.Fill = "pattern"
	b.ed.Next.FillColor = "#F472B6"
	b.ed.PointerDown(600, 320, 0, 1, editor.Mods{}, 0.2)
	b.ed.PointerMove(820, 620, editor.Mods{}, 0.22)
	b.ed.PointerUp(820, 620, editor.Mods{}, 0.24)

	pngBytes, pw, ph, tiles, err := b.renderTiledPNG(nil)
	if err != nil {
		t.Fatalf("renderTiledPNG: %v", err)
	}
	if tiles < 4 || pw <= 1024 {
		t.Fatalf("expected multi-tile >=4 and pw>1024, got tiles=%d (%dx%d)", tiles, pw, ph)
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode tiled PNG: %v", err)
	}
	if decoded.Bounds().Dx() != pw || decoded.Bounds().Dy() != ph {
		t.Fatalf("decoded bounds = %v, want %dx%d", decoded.Bounds(), pw, ph)
	}
	// Verify pixels right across the 1024px vertical tile boundary match seamlessly inside the solid bar.
	cLeft := decoded.At(1023, 200)
	cRight := decoded.At(1024, 200)
	if cLeft != cRight {
		t.Fatalf("tile seam mismatch at x=1023..1024: %v vs %v", cLeft, cRight)
	}

	// Verify 8192px cap on giant board export.
	b.ed.SetGeoTool("rectangle")
	b.ed.PointerDown(5500, 100, 0, 1, editor.Mods{}, 0.3)
	b.ed.PointerMove(5700, 300, editor.Mods{}, 0.32)
	b.ed.PointerUp(5700, 300, editor.Mods{}, 0.34)
	giantID := b.ed.Selection()[0]
	_, gw, gh, _, err := b.renderTiledPNG(nil)
	if err != nil {
		t.Fatalf("giant export: %v", err)
	}
	if gw > boardExportMaxDim || gh > boardExportMaxDim {
		t.Fatalf("export exceeded %d cap: %dx%d", boardExportMaxDim, gw, gh)
	}
	b.ed.Select(giantID)
	b.ed.DeleteSelected()

	// 2. Dialog Export (PNG, SVG, .rakkoboard.json) & Import (.rakkoboard.json).
	outDir := t.TempDir()
	origSave := b.seams.SaveFileDialog
	origOpen := b.seams.OpenBoardDialog
	t.Cleanup(func() {
		b.seams.SaveFileDialog = origSave
		b.seams.OpenBoardDialog = origOpen
	})
	b.seams.SaveFileDialog = func(_ *mygo.Window, name string, _ string, _ []string) (string, error) {
		return filepath.Join(outDir, name), nil
	}
	b.exportPNGFile(nil)
	b.exportSVGFile(nil)
	b.exportBoardFile()

	savedName := b.safeFileBaseName()
	for _, ext := range []string{".png", ".svg", ".rakkoboard.json"} {
		if st, err := os.Stat(filepath.Join(outDir, savedName+ext)); err != nil || st.Size() == 0 {
			t.Fatalf("expected exported file %s: %v", savedName+ext, err)
		}
	}
	pkgPath := filepath.Join(outDir, savedName+".rakkoboard.json")
	b.seams.OpenBoardDialog = func(_ *mygo.Window) ([]string, error) {
		return []string{pkgPath}, nil
	}
	boardsBefore := len(b.boards)
	prevID := b.store.ID()
	b.importBoardFile()
	if len(b.boards) != boardsBefore+1 || b.store.ID() == prevID {
		t.Fatalf("importBoardFile did not add and select imported board: len=%d id=%q", len(b.boards), b.store.ID())
	}
	_ = b.selectBoard(prevID)
	view.Frame()

	// 3. Clipboard Copy PNG / SVG with Concealed write + restore.
	var lastClip transfer.Data
	var lastConcealed bool
	origClipWrite := b.seams.WriteClipboardData
	t.Cleanup(func() { b.seams.WriteClipboardData = origClipWrite })
	b.seams.WriteClipboardData = func(d transfer.Data, concealed bool) error {
		lastClip = d
		lastConcealed = concealed
		return nil
	}
	if err := b.copyAsPNG([]doc.ID{barID}, true); err != nil {
		t.Fatalf("copyAsPNG: %v", err)
	}
	if !lastConcealed || len(lastClip.Items()) == 0 {
		t.Fatalf("expected concealed clipboard PNG item, got %+v concealed=%v", lastClip, lastConcealed)
	}
	if err := b.copyAsSVG([]doc.ID{barID}, true); err != nil {
		t.Fatalf("copyAsSVG: %v", err)
	}
	if txt, err := lastClip.Items()[0].Read(transfer.Text); err != nil || !strings.Contains(string(txt), "<svg") {
		t.Fatalf("expected SVG text in clipboard item: err=%v", err)
	}

	// 4. Drag PNG temporary file helper produces readable PNG and cleans on close.
	dragPath, dragData, err := b.writeDragPNGTemp([]doc.ID{barID}, t.TempDir())
	if err != nil {
		t.Fatalf("writeDragPNGTemp: %v", err)
	}
	if _, err := os.Stat(dragPath); err != nil || len(dragData.Items()) == 0 {
		t.Fatalf("expected valid drag temp PNG and transfer.Data: err=%v", err)
	}

	// 5. Image interactive Crop + Reset Crop screenshot.
	b.ed.Select(barID)
	b.ed.DeleteSelected()
	b.ed.SetCam(editor.Camera{Z: 1})
	imgBytes := makeTestPNG(t, 240, 160)
	if !b.insertImageBytes(imgBytes, "png", "crop-test.png", geo.V(280, 220)) {
		t.Fatal("insertImageBytes failed")
	}
	imgID := b.ed.Selection()[0]
	b.ed.EnterCrop(imgID)
	view.Frame()
	var leftHandle editor.Handle
	for _, h := range b.ed.Handles() {
		if h.Kind == editor.HandleCrop && h.Which.X == 0 && h.Which.Y == 0.5 {
			leftHandle = h
			break
		}
	}
	lsp := b.ed.ToScreen(leftHandle.Point)
	view.PressButton(ui.Point{X: float32(lsp.X), Y: float32(lsp.Y) + boardBarH}, 0, 1)
	view.MoveTo(ui.Point{X: float32(lsp.X) + 60, Y: float32(lsp.Y) + boardBarH})
	view.ReleaseButton(ui.Point{X: float32(lsp.X) + 60, Y: float32(lsp.Y) + boardBarH}, 0)
	view.Frame()
	view.Frame()
	if b.ed.Doc.Shapes[imgID].Crop == nil {
		t.Fatal("expected image Crop after dragging HandleCrop")
	}
	saveTestShot(t, "seg7", "01-image-crop.png", view.Image())
	if err := view.Click(l.BoardCtxResetCrop()); err != nil {
		t.Fatalf("click Reset Crop: %v", err)
	}
	view.Frame()
	if b.ed.Doc.Shapes[imgID].Crop != nil {
		t.Fatal("expected Crop cleared after Reset Crop click")
	}

	// 6. Laser pointer tool (K) + fading trail screenshot.
	b.ed.ExitCrop()
	b.ed.SelectNone()
	view.Frame()
	view.Key(0, ui.KeyK)
	view.Frame()
	if b.ed.Tool != editor.ToolLaser {
		t.Fatalf("expected K shortcut to switch to ToolLaser, got %s", b.ed.Tool)
	}
	view.PressButton(ui.Point{X: 200, Y: 320}, 0, 1)
	view.MoveTo(ui.Point{X: 340, Y: 260})
	view.MoveTo(ui.Point{X: 500, Y: 360})
	view.MoveTo(ui.Point{X: 660, Y: 280})
	view.Frame()
	saveTestShot(t, "seg7", "02-laser-trail.png", view.Image())
	view.ReleaseButton(ui.Point{X: 660, Y: 280}, 0)

	// 7. Radial color palette (C) + swatch selection screenshot.
	b.ed.SetTool(editor.ToolDraw)
	view.Frame()
	view.Key(0, ui.KeyC)
	view.Frame()
	view.Frame()
	if !b.radialOn {
		t.Fatal("expected C key to open Radial Palette")
	}
	saveTestShot(t, "seg7", "03-radial-palette.png", view.Image())
	if err := view.Click(l.BoardRadialPalette() + " #4ADE80"); err != nil {
		t.Fatalf("click radial swatch #4ADE80: %v", err)
	}
	view.Frame()
	if b.radialOn || b.ed.Next.Stroke != "#4ADE80" {
		t.Fatalf("radial click mismatch: radialOn=%v stroke=%s", b.radialOn, b.ed.Next.Stroke)
	}

	// 8. Narrow (<640) & Tiny (<540) responsive layouts with shape selected.
	b.ed.Select(imgID)
	narrow := ui.NewTester(b.boardView, 580, 600)
	narrow.SetLocale("zh-Hans")
	narrow.Frame()
	narrow.Frame()
	saveTestShot(t, "seg7", "04-narrow-580.png", narrow.Image())

	tiny := ui.NewTester(b.boardView, 460, 600)
	tiny.SetLocale("zh-Hans")
	tiny.Frame()
	tiny.Frame()
	saveTestShot(t, "seg7", "05-tiny-460.png", tiny.Image())
}

// boardPixelsDiffer counts pixels whose channels differ by more than tol; the
// bar's 2% alpha lets a little background through, which is ignored.
func boardPixelsDiffer(a, b []byte, tol int) int {
	if len(a) != len(b) {
		return -1
	}
	n := 0
	for i := 0; i+3 < len(a); i += 4 {
		d := 0
		for k := 0; k < 3; k++ {
			v := int(a[i+k]) - int(b[i+k])
			if v < 0 {
				v = -v
			}
			if v > d {
				d = v
			}
		}
		if d > tol {
			n++
		}
	}
	return n
}

// boardToolbarPixels crops the toolbar's button strip from the last frame.
func boardToolbarPixels(t *testing.T, view *ui.Tester, l locales.Messages) ([]byte, ui.Rect) {
	t.Helper()
	labels := []string{
		l.BoardToolSelect(), l.BoardToolHand(),
		l.BoardToolDraw(), l.BoardToolHighlight(), l.BoardToolEraser(), l.BoardToolLaser(),
		l.BoardToolShape(), l.BoardToolArrow(), l.BoardToolText(), l.BoardToolImage(),
	}
	img := view.Image()
	var u ui.Rect
	first := true
	for _, label := range labels {
		r, ok := view.Find(label)
		if !ok {
			t.Fatalf("toolbar button %q missing", label)
		}
		if first {
			u, first = r, false
			continue
		}
		x0 := min(u.X, r.X)
		y0 := min(u.Y, r.Y)
		x1 := max(u.X+u.W, r.X+r.W)
		y1 := max(u.Y+u.H, r.Y+r.H)
		u = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	x0, y0 := int(u.X), int(u.Y)
	x1, y1 := int(u.X+u.W), int(u.Y+u.H)
	if x0 < 0 || y0 < 0 || x1 > img.Bounds().Dx() || y1 > img.Bounds().Dy() {
		t.Fatalf("toolbar rect %v outside image", u)
	}
	out := make([]byte, 0, (x1-x0)*(y1-y0)*4)
	for y := y0; y < y1; y++ {
		row := img.Pix[y*img.Stride+x0*4 : y*img.Stride+x1*4]
		out = append(out, row...)
	}
	return out, u
}

func TestBoardHighlightPaletteSwatches(t *testing.T) {
	_, b := boardTestRakko(t)
	b.ed.SetTool(editor.ToolHighlight)
	b.ed.SelectNone()
	b.ed.Next.Stroke = "#E8E8EA"
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	countSwatches := func() int {
		inSwatches := map[string]bool{}
		for _, hex := range editor.Swatches {
			inSwatches[hex] = true
		}
		n := 0
		for _, text := range view.Texts() {
			if inSwatches[text] {
				n++
			}
		}
		return n
	}
	if ps := b.ed.PanelState(); !ps.HighlightPalette || ps.Color != "#FACC15" {
		t.Fatalf("highlight tool PanelState = HighlightPalette:%v Color:%s, want true/#FACC15", ps.HighlightPalette, ps.Color)
	}
	if n := countSwatches(); n != 14 {
		t.Fatalf("highlight palette shows %d swatches, want 14; texts=%v", n, view.Texts())
	}
	if _, ok := view.Find("#E8E8EA"); ok {
		t.Fatal("highlight palette still shows white swatch #E8E8EA")
	}
	if _, ok := view.Find("#1C1E21"); ok {
		t.Fatal("highlight palette still shows black swatch #1C1E21")
	}
	if _, ok := view.Find("#FACC15"); !ok {
		t.Fatalf("highlight palette missing yellow swatch #FACC15; texts=%v", view.Texts())
	}

	if dir := os.Getenv("RAKKO_STATUS_WINGS_SHOTS"); dir != "" {
		writeShot := func(name string) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, view.Image()); err != nil {
				t.Fatal(err)
			}
		}
		b.ed.SetDarkMode(true)
		view.Frame()
		view.Frame()
		writeShot("highlight-palette-dark.png")
		b.ed.SetDarkMode(false)
		view.Frame()
		view.Frame()
		writeShot("highlight-palette-light.png")
		b.ed.SetDarkMode(true)
		view.Frame()
	}

	b.ed.SetTool(editor.ToolDraw)
	b.ed.SelectNone()
	b.invalidate()
	view.Frame()
	view.Frame()
	if n := countSwatches(); n != 16 {
		t.Fatalf("pen palette shows %d swatches, want 16; texts=%v", n, view.Texts())
	}
}

func TestBoardHighDensityMaskAtlasGuard(t *testing.T) {
	_, b := boardTestRakko(t)
	l := locales.In("zh-Hans")
	view := ui.NewTester(b.boardView, 1040, 680)
	view.SetLocale("zh-Hans")

	// Insert 1550 visible fountain-pen strokes so mask area budget (6_000_000) overflows
	// and verify graceful Polyline degradation keeps all items & toolbar intact.
	// Baseline toolbar pixels: the atlas guard must keep the icons themselves.
	view.Frame()
	view.Frame()
	saveTestShot(t, "seg3", "high-density-before.png", view.Image())
	basePix, baseRect := boardToolbarPixels(t, view, l)

	const count = 1550
	b.ed.SetTool(editor.ToolDraw)
	b.ed.Next.PenKind = "pen"
	b.ed.Next.PenWidth = 3
	for i := 0; i < count; i++ {
		col := float64(i%31)*28 + 60
		row := float64(i/31)*11 + 40
		b.ed.Next.Stroke = editor.Swatches[i%len(editor.Swatches)]
		b.ed.PointerDown(col, row, 0, 1, editor.Mods{}, float64(i)*0.01)
		b.ed.PointerMove(col+180, row+24, editor.Mods{}, float64(i)*0.01+0.002)
		b.ed.PointerMove(col+240, row+48, editor.Mods{}, float64(i)*0.01+0.004)
		b.ed.PointerUp(col+240, row+48, editor.Mods{}, float64(i)*0.01+0.006)
	}
	b.ed.SetTool(editor.ToolSelect)
	b.ed.SelectNone()
	b.invalidate()

	view.Frame()
	view.Frame()

	if !b.lastLightInk {
		t.Fatalf("expected high-density board (%d strokes) to trigger mask atlas budget lightInk guard", count)
	}
	saveTestShot(t, "seg3", "high-density-after.png", view.Image())
	afterPix, afterRect := boardToolbarPixels(t, view, l)
	if afterRect != baseRect {
		t.Fatalf("toolbar rect moved: %v -> %v", baseRect, afterRect)
	}
	if diff := boardPixelsDiffer(basePix, afterPix, 24); diff > 0 {
		t.Fatalf("toolbar pixels changed under mask atlas pressure (%d pixels); icons disappeared", diff)
	}
	if b.ed.ItemCount() != count {
		t.Fatalf("ItemCount = %d, want %d", b.ed.ItemCount(), count)
	}
	// Verify bottom toolbar still renders & responds cleanly under high density.
	if err := view.Click(l.BoardToolArrow()); err != nil {
		t.Fatalf("toolbar Arrow button unusable under high density: %v", err)
	}
	view.Frame()
	if b.ed.Tool != editor.ToolArrow {
		t.Fatalf("expected Arrow tool active after click under high density, got %s", b.ed.Tool)
	}
	saveTestShot(t, "seg5", "08-high-density-1550.png", view.Image())
}
