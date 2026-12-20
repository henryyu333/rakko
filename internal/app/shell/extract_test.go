//go:build darwin

package shell

// The shell's 解压 entry: where it appears and when a mixed selection
// refuses it. The extraction logic itself is tested in internal/app/fileops.

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// makeZip writes a zip fixture with the given members and folder entries.
func makeZip(t *testing.T, path string, entries map[string][]byte, dirs ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, d := range dirs {
		if _, err := zw.Create(d + "/"); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// The menu offers 解压 only when every target is an archive.
func TestExtractMenuOnlyForArchives(t *testing.T) {
	fakeConverters(t)
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "a.zip")
	makeZip(t, zipPath, map[string][]byte{"a.txt": []byte("a")})
	txt := filepath.Join(dir, "n.txt")
	os.WriteFile(txt, []byte("n"), 0o644)
	a, view, _ := convertRakko(t)
	for i := len([]string{zipPath, txt}) - 1; i >= 0; i-- {
		if err := a.store.AddFiles([]string{[]string{zipPath, txt}[i]}); err != nil {
			t.Fatal(err)
		}
	}
	a.changed(nil)
	view.Frame()
	if err := view.RightClick("a.zip"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "解压") {
		t.Fatalf("an archive's menu lacks 解压: %v", view.Menu())
	}
	view.CloseMenu()
	if err := view.RightClick("n.txt"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(view.Menu(), "解压") {
		t.Fatalf("a plain file must not offer 解压: %v", view.Menu())
	}
	view.CloseMenu()
	selectAll(a)
	view.Frame()
	if err := view.RightClick("a.zip"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(view.Menu(), "解压 2 项") || slices.Contains(view.Menu(), "解压") {
		t.Fatalf("a mixed selection must not offer 解压: %v", view.Menu())
	}
}
