package note

// saveTestShot writes a headless screenshot under RAKKO_SHOTS/<seg>/ when the
// environment asks for it, and writes nothing otherwise.

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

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
