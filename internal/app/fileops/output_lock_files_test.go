package fileops

// Output locks for extraction, archives and result names: names, folders,
// collision suffixes and exact bytes.

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rakko/internal/store"
	"rakko/locales"
)

func lockMakeZip(t *testing.T, path string, entries map[string][]byte, dirs ...string) {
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

func lockReadZip(t *testing.T, p string) (map[string]string, map[string]os.FileMode) {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	files, modes := map[string]string{}, map[string]os.FileMode{}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[zf.Name], modes[zf.Name] = string(b), zf.Mode()
	}
	return files, modes
}

// Extraction puts each member's exact bytes under the result folder.
func TestLockedExtractBytes(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "资料.zip")
	lockMakeZip(t, archive, map[string][]byte{
		"甲.txt":     []byte("甲的内容"),
		"sub/乙.bin": {0x00, 0xff, 0x10, 0x7f},
	}, "sub")
	ff := NewWithSeams(nil, DefaultSeams())
	final, err := ff.extractArchive(locales.In(""), archive, filepath.Join(dir, "资料"), &convertJob{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(final) != "资料" {
		t.Fatalf("result = %q", final)
	}
	if got, want := lockHashOf(t, filepath.Join(final, "甲.txt")), lockHashBytes([]byte("甲的内容")); got != want {
		t.Fatalf("甲.txt hash = %s, want %s", got, want)
	}
	if got, want := lockHashOf(t, filepath.Join(final, "sub", "乙.bin")), lockHashBytes([]byte{0x00, 0xff, 0x10, 0x7f}); got != want {
		t.Fatalf("乙.bin hash = %s, want %s", got, want)
	}
}

// A zip stores each entry's exact bytes and a round trip returns them.
func TestLockedZipBytes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "项目")
	if err := os.MkdirAll(filepath.Join(src, "子"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{
		"说明.txt":    []byte("一\n二\n"),
		"子/raw.bin": {0xde, 0xad, 0xbe, 0xef},
	}
	for name, body := range want {
		if err := os.WriteFile(filepath.Join(src, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(dir, "项目.zip")
	if err := writeZipIn(locales.In(""), archive, []string{src}, []string{"项目"}, &convertJob{}); err != nil {
		t.Fatal(err)
	}
	files, _ := lockReadZip(t, archive)
	if got, ok := files["项目/说明.txt"]; !ok || lockHashBytes([]byte(got)) != lockHashBytes(want["说明.txt"]) {
		t.Fatalf("说明.txt = %q", got)
	}
	if got, ok := files["项目/子/raw.bin"]; !ok || lockHashBytes([]byte(got)) != lockHashBytes(want["子/raw.bin"]) {
		t.Fatalf("raw.bin = %q", got)
	}
}

// Collisions avoid both the disk and the rest of the same job, in order.
func TestLockedOutputNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jpg"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	taken := map[string]bool{}
	if got := filepath.Base(UniquePath(dir, "a", "jpg", taken)); got != "a 2.jpg" {
		t.Fatalf("first = %q", got)
	}
	if got := filepath.Base(UniquePath(dir, "a", "jpg", taken)); got != "a 3.jpg" {
		t.Fatalf("second = %q", got)
	}
	if got := filepath.Base(uniqueDir(dir, "资料", nil)); got != "资料" {
		t.Fatalf("dir = %q", got)
	}
	if err := os.Mkdir(filepath.Join(dir, "资料"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(uniqueDir(dir, "资料", nil)); got != "资料 2" {
		t.Fatalf("taken dir = %q", got)
	}
	roots := zipRoots(locales.In(""), []store.Item{
		{Kind: store.KindFile, Path: filepath.Join(dir, "Photo.PNG")},
		{Kind: store.KindFile, Path: filepath.Join(dir, "photo.png")},
	})
	if !slices.Equal(roots, []string{"Photo.PNG", "photo 2.png"}) {
		t.Fatalf("zip roots = %v", roots)
	}
}
