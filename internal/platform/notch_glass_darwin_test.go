package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBundledNotchGlass(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	plain := file(filepath.Join(root, "bin", "Rakko"))
	outside := file(filepath.Join(root, "Resources", "RakkoGlass.dylib"))
	if got := bundledNotchGlass(plain); got != "" {
		t.Fatalf("unbundled executable picked up %q", got)
	}

	contents := filepath.Join(root, "My App.app", "Contents")
	exe := file(filepath.Join(contents, "MacOS", "Rakko"))
	lib := filepath.Join(contents, "Resources", "RakkoGlass.dylib")
	if got := bundledNotchGlass(exe); got != "" {
		t.Fatalf("missing renderer reported as %q", got)
	}
	file(lib)
	if got := bundledNotchGlass(exe); got != lib {
		t.Fatalf("bundled renderer = %q, want %q", got, lib)
	}
	if err := os.Remove(lib); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, lib); err != nil {
		t.Fatal(err)
	}
	if got := bundledNotchGlass(exe); got != "" {
		t.Fatalf("accepted redirected renderer %q", got)
	}
}
