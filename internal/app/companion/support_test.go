//go:build darwin

package companion

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rakko/internal/companion"
)

// TestCompanionStartSource pins the first day of a launch without a
// companion file.
func TestCompanionStartSource(t *testing.T) {
	now := time.Date(2026, 11, 13, 16, 0, 0, 0, time.Local)
	born := time.Date(2024, 5, 1, 3, 0, 0, 0, time.Local)
	if got := companionStart(true, now, func() (time.Time, bool) { return born, true }); !got.Equal(now) {
		t.Fatalf("fresh install starts %v, want today %v", got, now)
	}
	if got := companionStart(false, now, func() (time.Time, bool) { return born, true }); !got.Equal(born) {
		t.Fatalf("existing install starts %v, want the folder's birth %v", got, born)
	}
	if got := companionStart(false, now, func() (time.Time, bool) { return time.Time{}, false }); !got.Equal(now) {
		t.Fatalf("unknown birth starts %v, want today %v", got, now)
	}
	if got := companionStart(false, now, nil); !got.Equal(now) {
		t.Fatalf("no birth probe starts %v, want today %v", got, now)
	}
}

// TestLoadCompanionFirstDay opens a fresh folder, an existing one with a
// known birth date, and a broken file.
func TestLoadCompanionFirstDay(t *testing.T) {
	now := time.Date(2026, 11, 13, 16, 0, 0, 0, time.Local)

	// A fresh install: today, written once, and a second launch keeps it.
	fresh := t.TempDir()
	s, err := Load(fresh, true, now, Seams{CreationTime: func(string) (time.Time, bool) { return time.Time{}, false }})
	if err != nil {
		t.Fatal(err)
	}
	if day, ok := s.Day(now); !ok || day != 1 {
		t.Fatalf("fresh install day %d, ok %v; want 1", day, ok)
	}
	later := now.AddDate(0, 0, 29)
	again, err := Load(fresh, true, later, Seams{CreationTime: func(string) (time.Time, bool) { return time.Time{}, false }})
	if err != nil {
		t.Fatal(err)
	}
	if day, ok := again.Day(later); !ok || day != 30 {
		t.Fatalf("relaunch day %d, ok %v; want 30", day, ok)
	}

	// An existing install with no file counts from the folder's birth date.
	existing := t.TempDir()
	born := time.Date(2025, 1, 1, 9, 0, 0, 0, time.Local)
	s, err = Load(existing, false, now, Seams{CreationTime: func(string) (time.Time, bool) { return born, true }})
	if err != nil {
		t.Fatal(err)
	}
	if day, ok := s.Day(now); !ok || day != 682 {
		t.Fatalf("existing install day %d, ok %v; want 682", day, ok)
	}

	// A broken file: reported, untouched, no day.
	broken := t.TempDir()
	path := filepath.Join(broken, companion.FileName)
	original := []byte("broken")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Load(broken, true, now, Seams{})
	if !errors.Is(err, companion.ErrCorrupt) {
		t.Fatalf("broken file error %v, want ErrCorrupt", err)
	}
	if _, ok := s.Day(now); ok {
		t.Fatal("a broken file must show no day")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatalf("broken file was rewritten: %q", after)
	}
}

// TestLoadCompanionDamagedFileLeavesItAlone says a file that exists but
// cannot name both its version and a first day is reported and never
// replaced by a guessed date, so a launch cannot rewrite it.
func TestLoadCompanionDamagedFileLeavesItAlone(t *testing.T) {
	now := time.Date(2026, 11, 13, 16, 0, 0, 0, time.Local)
	for _, payload := range []string{`null`, `{}`, `{"version": 1}`, `{"start": "2026-01-01"}`} {
		dir := t.TempDir()
		path := filepath.Join(dir, companion.FileName)
		original := []byte(payload)
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(dir, true, now, Seams{})
		if !errors.Is(err, companion.ErrCorrupt) {
			t.Errorf("%s: load error %v, want ErrCorrupt", payload, err)
			continue
		}
		if _, ok := s.Day(now); ok {
			t.Errorf("%s: a damaged file must show no day", payload)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(original) {
			t.Errorf("%s: file was rewritten to %q", payload, after)
		}
	}
}
