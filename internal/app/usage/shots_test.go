package usage

// PNG helpers for the page's evidence shots: a test writes them only when
// its own environment names a directory.

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func saveTestPNG(t *testing.T, dir, name string, view *ui.Tester) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, view.Image()); err != nil {
		t.Fatal(err)
	}
}

// usageEvidenceDir is where a run that asks for shots writes them.
func usageEvidenceDir(t *testing.T, seg string) string {
	t.Helper()
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return ""
	}
	return filepath.Join(root, seg)
}
