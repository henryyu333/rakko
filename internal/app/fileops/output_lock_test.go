package fileops

// The rename half of the output lock: names move, bytes never change, and
// undo restores both.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func lockHashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func lockHashOf(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return lockHashBytes(b)
}

// Rename moves the names, never the bytes; undo restores both.
func TestLockedRenameBytes(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := put("a.txt", "alpha"), put("b.txt", "beta")
	before := map[string]string{"a.txt": lockHashOf(t, a), "b.txt": lockHashOf(t, b)}
	ops := []renameOp{{src: a, dst: filepath.Join(dir, "b.txt")}, {src: b, dst: filepath.Join(dir, "a.txt")}}
	if err := execRename(ops); err != nil {
		t.Fatal(err)
	}
	if got := lockHashOf(t, filepath.Join(dir, "a.txt")); got != before["b.txt"] {
		t.Fatal("swap did not carry b's bytes to a.txt")
	}
	if got := lockHashOf(t, filepath.Join(dir, "b.txt")); got != before["a.txt"] {
		t.Fatal("swap did not carry a's bytes to b.txt")
	}
	if err := execRename(undoOps(ops)); err != nil {
		t.Fatal(err)
	}
	if got := lockHashOf(t, filepath.Join(dir, "a.txt")); got != before["a.txt"] {
		t.Fatal("undo did not restore a.txt's bytes")
	}
	if got := lockHashOf(t, filepath.Join(dir, "b.txt")); got != before["b.txt"] {
		t.Fatal("undo did not restore b.txt's bytes")
	}
}
