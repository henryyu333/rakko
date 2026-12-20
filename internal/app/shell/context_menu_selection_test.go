package shell

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

// trayWithFiles stores the named files, newest first, headless.
func trayWithFiles(t *testing.T, names ...string) (*rakko, *ui.Tester) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	dir := t.TempDir()
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.AddFiles([]string{p}); err != nil {
			t.Fatal(err)
		}
	}
	a := &rakko{store: s}
	return a, newRealTester(a.view, float32(sheetW), float32(sheetH+navGap+navH+2))
}

// itemNamed returns the id of the stored file with the given base name.
func itemNamed(t *testing.T, a *rakko, name string) string {
	t.Helper()
	for _, it := range a.store.Items {
		if filepath.Base(it.Path) == name {
			return it.ID
		}
	}
	t.Fatalf("no stored item named %s", name)
	return ""
}

// TestContextMenuSelection: right-clicking an unselected tile selects that
// tile alone on every platform. While the native menu is still open, frames
// continue to paint the pre-menu selection so the accent ring appears only
// after the menu closes, matching macOS.
func TestContextMenuSelection(t *testing.T) {
	a, view := trayWithFiles(t, "a.txt", "b.txt")
	view.Frame()

	oldMenuOpen := launchSeams.MenuOpen
	holdOpen := true
	launchSeams.MenuOpen = func(s *rakko) bool { return holdOpen && s.trayFeature().MenuHoldSet() }
	t.Cleanup(func() { launchSeams.MenuOpen = oldMenuOpen })

	if err := view.RightClick("a.txt"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "移除") {
		t.Fatalf("menu on an unselected tile should act on it alone: %v", view.Menu())
	}
	if a.selection.Count() != 1 || !a.selection.Has(itemNamed(t, a, "a.txt")) {
		t.Fatalf("selection = %d items; right-clicking an unselected tile must select it", a.selection.Count())
	}

	// While the native popup menu loop is active, owner repaints must keep the
	// pre-menu selection so the accent ring appears only after it closes.
	idA := itemNamed(t, a, "a.txt")
	view.Frame()
	if a.trayFeature().ItemSelected(idA) {
		t.Fatal("tile painted as selected while the native menu was still open")
	}

	holdOpen = false
	view.Frame()
	if !a.trayFeature().ItemSelected(idA) {
		t.Fatal("tile did not show selected after the native menu closed")
	}
}

// TestContextMenuKeepsAMultiSelection: a right click inside a multi-item
// selection acts on all of it, and changes nothing either way.
func TestContextMenuKeepsAMultiSelection(t *testing.T) {
	a, view := trayWithFiles(t, "a.txt", "b.txt", "c.txt")
	view.Frame()
	if err := view.Click("a.txt"); err != nil {
		t.Fatal(err)
	}
	view.HoldModifiers(ui.Cmd)
	err := view.Click("b.txt")
	view.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.RightClick("b.txt"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "移除 2 项") {
		t.Fatalf("menu on a selected tile should act on the selection: %v", view.Menu())
	}
	if a.selection.Count() != 2 || !a.selection.Has(itemNamed(t, a, "a.txt")) || !a.selection.Has(itemNamed(t, a, "b.txt")) {
		t.Fatalf("the multi-selection changed: %d items", a.selection.Count())
	}
}
