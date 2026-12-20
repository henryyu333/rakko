package note

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	notestore "rakko/internal/note"
)

// fileText reads the note straight from disk.
func fileText(t *testing.T, n *Feature) string {
	t.Helper()
	data, err := os.ReadFile(n.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestNoteSaveDebounce: typing lands the note 400 ms after it stops, not
// per keystroke; a keystroke in between restarts the delay.
func TestNoteSaveDebounce(t *testing.T) {
	_, n := noteTestRakko(t)
	base := time.Now()
	typed := "# 周五发版前\n– 改 README 顶栏描述\n"
	n.draft.Set(typed)
	if n.tick(base) {
		t.Fatal("wrote on the first keystroke")
	}
	if got := fileText(t, n); got != "" {
		t.Fatalf("file holds %q before the delay is over", got)
	}
	if n.tick(base.Add(300 * time.Millisecond)) {
		t.Fatal("wrote 300 ms after the last keystroke")
	}
	// Another keystroke moves the deadline.
	n.draft.Set(typed + "– 补 v1.13 截图\n")
	n.tick(base.Add(350 * time.Millisecond))
	if n.tick(base.Add(600 * time.Millisecond)) {
		t.Fatal("wrote 250 ms after the second keystroke")
	}
	if !n.tick(base.Add(800 * time.Millisecond)) {
		t.Fatal("did not write 450 ms after the last keystroke")
	}
	if got := fileText(t, n); got != n.draft.Peek() {
		t.Fatalf("file = %q, want %q", got, n.draft.Peek())
	}
	if n.dirty() {
		t.Fatal("still unsaved after the write")
	}
	// Nothing left to write: the following ticks do nothing.
	if n.tick(base.Add(2 * time.Second)) {
		t.Fatal("wrote again with nothing to save")
	}
}

// TestNoteFlushOnClose: closing, Esc, the panel folding away and quitting
// all call flush, so a sentence typed a moment ago is on disk at once.
func TestNoteFlushOnClose(t *testing.T) {
	_, n := noteTestRakko(t)
	n.draft.Set("# 随手记\n– 一条\n")
	n.tick(time.Now()) // seen, not yet due
	n.flush()
	if got := fileText(t, n); got != "# 随手记\n– 一条\n" {
		t.Fatalf("flush left %q on disk", got)
	}
	if n.dirty() {
		t.Fatal("flush left the draft unsaved")
	}
}

// TestNoteAdoptOutsideChange: a change another editor made shows up while
// nothing is unsaved; a draft in progress wins until it is written.
func TestNoteAdoptOutsideChange(t *testing.T) {
	_, n := noteTestRakko(t)
	if !n.adopt("# 别处改的\n") {
		t.Fatal("a clean note did not take the outside change")
	}
	if n.text.Peek() != "# 别处改的\n" || n.draft.Peek() != "# 别处改的\n" {
		t.Fatalf("text %q, draft %q; want the outside text", n.text.Peek(), n.draft.Peek())
	}
	if n.adopt("# 别处改的\n") {
		t.Fatal("the same text counted as a change")
	}
	n.draft.Set("# 正在写\n")
	if n.adopt("# 又改了一次\n") {
		t.Fatal("an unsaved draft was overwritten")
	}
	if n.draft.Peek() != "# 正在写\n" {
		t.Fatalf("draft = %q after the outside change", n.draft.Peek())
	}
	n.flush()
	if !n.adopt("# 现在可以了\n") {
		t.Fatal("a saved note did not take the next outside change")
	}
}

// TestNoteOutsideRunsOnMainThread: the watch's report reloads the file
// through the panel, which is what the window and the card draw.
func TestNoteOutsideRunsOnMainThread(t *testing.T) {
	h, n := noteTestRakko(t)
	if err := notestore.WriteFile(n.Path(), "# 外部写入\n– 一行\n"); err != nil {
		t.Fatal(err)
	}
	n.noteOutside()
	if h.stale == 0 {
		t.Fatal("the outside change did not ask the search to rescan")
	}
	if want := "# 外部写入\n– 一行\n"; n.text.Peek() != want {
		t.Fatalf("text = %q, want %q", n.text.Peek(), want)
	}
	if n.draft.Peek() != n.text.Peek() {
		t.Fatal("the clean editor did not follow the file")
	}
}

// TestNoteUnreadableLocksTheEditor: a note whose file cannot be read has no
// editor to type into and no save path, so an empty window can never be
// written over the note.
func TestNoteUnreadableLocksTheEditor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0 does not make a file unreadable on Windows")
	}
	h := &testHost{dir: t.TempDir(), lang: "zh-Hans", pins: map[string]mygo.Rectangle{}}
	if _, err := notestore.Open(h.dir); err != nil {
		t.Fatal(err)
	}
	n, err := NewWithSeams(h, watchlessSeams())
	if err != nil || n == nil {
		t.Fatal("no note session", err)
	}
	t.Cleanup(n.Shutdown)
	original := "# 原件\n一行的内容\n"
	if err := notestore.WriteFile(n.Path(), original); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(n.Path(), 0); err != nil {
		t.Fatal(err)
	}
	// The session is made again, as a launch would: its read fails.
	n2, err := NewWithSeams(h, watchlessSeams())
	if err != nil || n2 == nil {
		t.Fatal("no note session over an unreadable note", err)
	}
	t.Cleanup(n2.Shutdown)
	if !n2.locked.Peek() {
		t.Fatal("an unreadable note was opened for writing")
	}
	view := ui.NewTester(n2.noteView, Width, Height)
	if !view.HasText("无法读取便利贴文件") {
		t.Fatalf("the window offers no explanation; texts %v", view.Texts())
	}
	if _, found := view.Find("note-area"); found {
		t.Fatal("the editor is still on screen over an unreadable note")
	}
	// Restoring the permissions lets the test read the file back; the note
	// still may not be written while it was never read.
	if err := os.Chmod(n.Path(), 0o600); err != nil {
		t.Fatal(err)
	}
	n2.draft.Set("一次全覆盖")
	if err := n2.flush(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, n); got != original {
		t.Fatalf("the note became %q, want the original text", got)
	}
	if !n2.tick(time.Now()) && n2.dirty() {
		// the debounce must not write either
		n2.tick(time.Now().Add(time.Second))
	}
	if got := fileText(t, n); got != original {
		t.Fatalf("a delayed save wrote %q over the original", got)
	}
	// A read that works again unlocks the window and adopts the file.
	n2.noteOutside()
	if n2.locked.Peek() {
		t.Fatal("the note stayed locked after its file became readable")
	}
	if n2.draft.Peek() != original {
		t.Fatalf("draft = %q, want the file's own text", n2.draft.Peek())
	}
	n2.draft.Set("改好了")
	if err := n2.flush(); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, n); got != "改好了" {
		t.Fatalf("the unlocked note wrote %q", got)
	}
}

// TestNoteSaveRedrawsThePin: the note's desktop card draws from the same
// text, and a free pin does not repaint on its own — so a save and an
// outside change must both reach it.
func TestNoteSaveRedrawsThePin(t *testing.T) {
	h, n := noteTestRakko(t)
	h.pins["note"] = mygo.Rectangle{}
	h.pins["clipboard"] = mygo.Rectangle{}
	n.draft.Set("# 记一笔")
	n.flush()
	if len(h.pinsInvalidated) != 1 || h.pinsInvalidated[0] != "note" {
		t.Fatalf("the save redrew %v, want only the note's pin", h.pinsInvalidated)
	}
	if err := notestore.WriteFile(n.Path(), "# 外面改的"); err != nil {
		t.Fatal(err)
	}
	n.noteOutside()
	if len(h.pinsInvalidated) != 2 {
		t.Fatalf("the outside change redrew %v, want the pin again", h.pinsInvalidated)
	}
}

func TestNoteWindowTitle(t *testing.T) {
	_, n := noteTestRakko(t)
	if got := n.windowTitle(); got == "" {
		t.Fatal("a blank note has no window title")
	}
	n.text.Set("## 随手记\n")
	n.draft.Set(n.text.Peek())
	if got := n.windowTitle(); strings.TrimSpace(got) != "随手记" {
		t.Fatalf("window title = %q, want the heading", got)
	}
	// The file path is a Markdown note in the data directory's notes/.
	if dir := filepath.Base(n.store.Dir()); dir != notestore.DirName {
		t.Fatalf("note folder = %q, want %q", dir, notestore.DirName)
	}
}

// TestNoteFrameUnder: the window opens under its anchor, centred on it;
// with no room below it opens above, and it never leaves the work area.
func TestNoteFrameUnder(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 33, Width: 1470, Height: 862}
	cases := []struct {
		name   string
		anchor mygo.Rectangle
		want   mygo.Rectangle
	}{
		{"under the notch panel", mygo.Rectangle{X: 500, Y: 0, Width: 470, Height: 250},
			mygo.Rectangle{X: 500 + (470-Width)/2, Y: 258, Width: Width, Height: Height}},
		{"under a pinned card", mygo.Rectangle{X: 600, Y: 100, Width: 278, Height: 84},
			mygo.Rectangle{X: 600 + (278-Width)/2, Y: 192, Width: Width, Height: Height}},
		{"no room below, opens above", mygo.Rectangle{X: 600, Y: 700, Width: 200, Height: 84},
			mygo.Rectangle{X: 600 + (200-Width)/2, Y: 700 - Height - 8, Width: Width, Height: Height}},
		{"tall anchor at the top, no room on either side: above, clamped to the top", mygo.Rectangle{X: 0, Y: 0, Width: 470, Height: 659},
			mygo.Rectangle{X: 0 + (470-Width)/2, Y: 33, Width: Width, Height: Height}},
		{"clamped at the left edge", mygo.Rectangle{X: 0, Y: 100, Width: 100, Height: 84},
			mygo.Rectangle{X: 0, Y: 192, Width: Width, Height: Height}},
		{"clamped at the right edge", mygo.Rectangle{X: 1400, Y: 100, Width: 60, Height: 84},
			mygo.Rectangle{X: 1470 - Width, Y: 192, Width: Width, Height: Height}},
	}
	for _, c := range cases {
		if got := noteFrameUnder(c.anchor, area); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// TestNoteShowFrontHidesPanel verifies raising an existing note folds the
// panel on every platform.
func TestNoteShowFrontHidesPanel(t *testing.T) {
	h, n := noteTestRakko(t)
	n.win = &mygo.Window{}
	n.seams.Show = func(*mygo.Window) {}
	n.seams.Activate = func() {}
	n.seams.Focus = func(*mygo.Window) {}

	if !n.showFront() {
		t.Fatal("showFront returned false")
	}
	if h.hidden == 0 {
		t.Fatal("the panel was not folded before the note came up")
	}
}
