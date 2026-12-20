//go:build darwin

package shell

// Output locks for the file operations: one batch of names and byte hashes
// the fileops rules must keep unchanged. The other fileops tests already
// check the rules one by one; this one pins the exact names, positions and
// contents a user ends up with.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func hashOf(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return hashBytes(b)
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// One image becomes 名.jpg in converted/ with the encoder's own bytes.
func TestLockedConvertBytes(t *testing.T) {
	fakeConverters(t)
	a, view, _ := convertRakko(t, "照片.png")
	selectAll(a)
	view.Frame()
	if err := view.RightClick("照片.png"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("转换为", "JPEG"); err != nil {
		t.Fatal(err)
	}
	if got := a.store.Items[0].Path; !strings.HasSuffix(got, "/converted/照片.jpg") {
		t.Fatalf("output path = %q, want converted/照片.jpg", got)
	}
	if got, want := hashOf(t, a.store.Items[0].Path), hashBytes([]byte("img")); got != want {
		t.Fatalf("output hash = %s, want %s", got, want)
	}
}

// 「压缩到」 writes exactly the encoder's bytes, never rewriting the source.
func TestLockedCompressBytes(t *testing.T) {
	f := fakeConverters(t)
	f.fitBytes = 600_000
	a, _ := sizedRakko(t, map[string]int64{"a.jpg": 2_000_000}, "a.jpg")
	src := a.store.Items[0].Path
	srcHash := hashOf(t, src)
	selectAll(a)
	a.win = nil
	view := ui.NewTester(a.view, sheetW, panelTestH)
	view.Frame()
	if err := view.RightClick("a.jpg"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("压缩到", "500 KB 以内"); err != nil {
		t.Fatal(err)
	}
	out := a.store.Items[0].Path
	if filepath.Base(out) != "a（压缩）.jpg" {
		t.Fatalf("output = %q", out)
	}
	if got := hashOf(t, out); got != hashBytes(make([]byte, 600_000)) {
		t.Fatalf("compressed hash = %s", got)
	}
	if got := hashOf(t, src); got != srcHash {
		t.Fatal("the source was rewritten")
	}
}
