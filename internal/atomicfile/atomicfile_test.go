package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// WriteFile replaces the target with the new bytes and leaves no temporary
// file behind.
func TestWriteFileReplaces(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "state.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(dir, "state.json", []byte("new"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "new" {
		t.Fatalf("target = %q, %v; want new", got, err)
	}
	assertNoTempFiles(t, dir)
}

// A failed write leaves the target's old bytes and no temporary file.
func TestWriteFileLeavesOldFileBehind(t *testing.T) {
	dir := t.TempDir()
	if err := WriteFile(filepath.Join(dir, "missing-subdir"), "state.json", []byte("new"), 0o600); err == nil {
		t.Fatal("writing into a missing directory reported success")
	}
	assertNoTempFiles(t, dir)
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

// A target file name near the filesystem's 255-byte limit still writes:
// the temporary file's ".<name>.tmp-<random>" wrapper is capped, cut on a
// UTF-8 boundary, and still recognized by IsTempName and CleanTempFiles.
func TestWriteFileLongNames(t *testing.T) {
	cases := []struct {
		label string
		name  string
	}{
		{"244-byte ASCII", strings.Repeat("a", 244)},
		{"long Chinese", "a" + strings.Repeat("中", 80)},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			dir := t.TempDir()
			if err := WriteFile(dir, tc.name, []byte("payload"), 0o600); err != nil {
				t.Fatalf("WriteFile(%d-byte name): %v", len(tc.name), err)
			}
			got, err := os.ReadFile(filepath.Join(dir, tc.name))
			if err != nil || string(got) != "payload" {
				t.Fatalf("target = %q, %v; want payload", got, err)
			}
			assertNoTempFiles(t, dir)

			pattern := tempPattern(tc.name)
			tmp, err := os.CreateTemp(dir, pattern)
			if err != nil {
				t.Fatalf("os.CreateTemp(%q): %v", pattern, err)
			}
			tmpName := filepath.Base(tmp.Name())
			if err := tmp.Close(); err != nil {
				t.Fatal(err)
			}
			if !IsTempName(tmpName) {
				t.Fatalf("IsTempName(%q) = false, want true", tmpName)
			}
			CleanTempFiles(dir)
			if _, err := os.Stat(filepath.Join(dir, tmpName)); !os.IsNotExist(err) {
				t.Fatalf("CleanTempFiles left temporary file %q (err=%v)", tmpName, err)
			}
			if _, err := os.Stat(filepath.Join(dir, tc.name)); err != nil {
				t.Fatalf("CleanTempFiles removed the target: %v", err)
			}
		})
	}
}

// WriteFileNoSync replaces the target the same way, without the sync and
// without changing the temporary file's mode — the write a rebuildable
// cache has always done.
func TestWriteFileNoSyncReplaces(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "lyrics.json")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileNoSync(dir, "lyrics.json", []byte("new")); err != nil {
		t.Fatalf("WriteFileNoSync: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "new" {
		t.Fatalf("target = %q, %v; want new", got, err)
	}
	assertNoTempFiles(t, dir)
}

// The file keeps the temporary file's mode, which is what CreateTemp and a
// rename gave it before the shared replace.
func TestWriteFileNoSyncKeepsTheTemporaryFileMode(t *testing.T) {
	dir := t.TempDir()
	if err := WriteFileNoSync(dir, "usage-scan.json", []byte("new")); err != nil {
		t.Fatalf("WriteFileNoSync: %v", err)
	}
	ref, err := os.CreateTemp(dir, ".ref-*")
	if err != nil {
		t.Fatal(err)
	}
	refName := ref.Name()
	if err := ref.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(refName, filepath.Join(dir, "ref.json")); err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(filepath.Join(dir, "usage-scan.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(filepath.Join(dir, "ref.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Fatalf("mode = %v, want the temporary file's %v", got.Mode(), want.Mode())
	}
}

// IsTempName names exactly the files writeFile's cleanup may remove:
// the .<target>.tmp-<random> convention, and nothing else — not a
// user's dotfile, not a backup.
func TestIsTempNameMatchesOnlyTheWriteConvention(t *testing.T) {
	for _, name := range []string{
		".state.json.tmp-123456",
		".a1b2c3.png.tmp-789",
		".converted-out.pdf.tmp-42",
	} {
		if !IsTempName(name) {
			t.Errorf("IsTempName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{
		"state.json",
		"state.json.bak",
		".hidden-config",
		".state.json.draft",
		".tmp-notes",
		"..tmp-",
	} {
		if IsTempName(name) {
			t.Errorf("IsTempName(%q) = true, want false", name)
		}
	}
}

func TestCleanTempFilesRemovesOnlyTempRegularFiles(t *testing.T) {
	dir := t.TempDir()
	tempFile := filepath.Join(dir, ".state.json.tmp-12345")
	keepRegular := filepath.Join(dir, "state.json")
	keepDot := filepath.Join(dir, ".trash-assets.json")
	keepPrefix := filepath.Join(dir, ".tmp-notes")
	tempDir := filepath.Join(dir, ".dir.tmp-999")
	for _, p := range []string{tempFile, keepRegular, keepDot, keepPrefix} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}

	CleanTempFiles(dir)

	if _, err := os.Stat(tempFile); !os.IsNotExist(err) {
		t.Fatalf("expected temp file %s to be deleted, err=%v", tempFile, err)
	}
	for _, keep := range []string{keepRegular, keepDot, keepPrefix, tempDir} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected %s to stay intact: %v", keep, err)
		}
	}
	// Missing dir must be a harmless no-op.
	CleanTempFiles(filepath.Join(dir, "does-not-exist"))
}
