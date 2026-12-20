//go:build darwin

package shell

// The shell surfaces of 重新命名: the item menu entry and the global-key
// ownership while the window is up. The window's inputs, plan, conflicts,
// apply and undo are tested inside internal/app/fileops.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	"rakko/internal/store"
)

// renameRakko is a headless rakko whose tray holds the named files in
// display order (first frontmost), plus the real store behind it.
func renameRakko(t *testing.T, names ...string) (*rakko, *ui.Tester, string) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	dir := t.TempDir()
	for i := len(names) - 1; i >= 0; i-- {
		p := filepath.Join(dir, names[i])
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.AddFiles([]string{p}); err != nil {
			t.Fatal(err)
		}
	}
	a := &rakko{store: s, dataDir: s.Root}
	a.fileopsFeature()
	return a, newRealTester(func() { a.fileops.RenameViewForTest() }, float32(appfileops.RenameWidth), float32(appfileops.RenameHeight)), dir
}

// openHeadlessRename starts a rename session without a native window:
// the view is what a real open renders, so tests drive it directly.
func openHeadlessRename(t *testing.T, a *rakko) *appfileops.Feature {
	t.Helper()
	f := a.fileopsFeature()
	f.StartRenameForTest(a.visibleItems())
	return f
}

func selectAllTray(t *testing.T, a *rakko) {
	t.Helper()
	var ids []string
	for _, it := range a.visibleItems() {
		ids = append(ids, it.ID)
	}
	a.selection.OnlyAll(ids)
}

// The menu carries 重新命名 … before the copy group, enabled only when
// every target is a real file still on disk; Rakko's own items grey it.
func TestRenameMenuItem(t *testing.T) {
	a, _, _ := renameRakko(t, "a.txt", "b.txt")
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	a.ensurePages()
	view.Frame()
	if err := view.RightClick("a.txt"); err != nil {
		t.Fatal(err)
	}
	menu := view.Menu()
	i := slices.Index(menu, "重新命名…")
	if i < 0 {
		t.Fatalf("single file menu lacks 重新命名…: %v", menu)
	}
	if copyIdx := slices.Index(menu, "复制路径"); copyIdx >= 0 && copyIdx < i {
		t.Fatalf("rename must come before the copy group: %v", menu)
	}
	view.CloseMenu()

	selectAllTray(t, a)
	view.Frame()
	if err := view.RightClick("a.txt"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "重新命名 2 项…") {
		t.Fatalf("multi-selection label: %v", view.Menu())
	}
	view.CloseMenu()

	// A text item disables the entry: mixed selections never rename half.
	if err := a.store.AddText("hello"); err != nil {
		t.Fatal(err)
	}
	a.changed(nil)
	selectAllTray(t, a)
	view.Frame()
	if err := view.RightClick("hello"); err != nil {
		t.Fatal(err)
	}
	view.CloseMenu()
	if err := view.RightClick("a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("重新命名 3 项…"); err == nil {
		t.Fatal("a mixed selection must not start a rename")
	}
	view.CloseMenu()
}

// While the rename window is up the rakko must not grab the global
// Esc/Space: a click on the panel would otherwise steal them and hide it.
func TestRenameWindowKeepsPanelKeys(t *testing.T) {
	a := &rakko{}
	if !a.keysAreOurs() {
		t.Fatal("a rakko with no windows may hold the keys")
	}
	f := a.fileopsFeature()
	f.SetRenameWindowForTest(&mygo.Window{})
	if a.keysAreOurs() {
		t.Fatal("the rename window must keep Esc/Space to itself")
	}
	f.SetRenameWindowForTest(nil)
	if !a.keysAreOurs() {
		t.Fatal("closing the window gives the keys back")
	}
}
