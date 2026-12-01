package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCountFileCountsOnlyTestingAssertions(t *testing.T) {
	src := `package fixture

import "testing"

func TestSample(t *testing.T) {
	t.Fatal("one")
	err := error(nil)
	_ = err.Error()
	t.Run("sub", func(t *testing.T) { t.Error("two") })
	t.Skip("three")
	var v fakeReporter
	v.Fatal()
}

func helper(t *testing.T) { t.Fatalf("four") }

type fakeReporter struct{}

func (fakeReporter) Fatal() {}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "sample_test.go")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := countFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.tests != 1 {
		t.Errorf("tests = %d, want 1", got.tests)
	}
	if got.runs != 1 {
		t.Errorf("runs = %d, want 1", got.runs)
	}
	if got.assertions != 3 {
		t.Errorf("assertions = %d, want 3 (Fatal, Error in the subtest, Fatalf in the helper)", got.assertions)
	}
	if got.skips != 1 {
		t.Errorf("skips = %d, want 1", got.skips)
	}
}

func TestCheckoutRemovesItsDirectoryOnFailure(t *testing.T) {
	repo, err := moduleRoot()
	if err != nil {
		t.Fatalf("not inside the repository: %v", err)
	}
	before := tempDirs(t)
	if _, _, err := checkout(repo, "assertcount-no-such-revision"); err == nil {
		t.Fatal("checking out a missing revision succeeded")
	}
	if after := tempDirs(t); after != before {
		t.Fatalf("temporary worktree directories %d -> %d after a failed checkout", before, after)
	}
}

func tempDirs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "rakko-assertcount-") {
			n++
		}
	}
	return n
}

// TestAddedSkipsOnlyFlagsExistingTests: a new gated test may start with a
// skip; an existing test that turns into a skip is the regression.
func TestAddedSkipsOnlyFlagsExistingTests(t *testing.T) {
	base := map[string]int{"TestExisting": 1, "TestRemoved": 0}
	head := map[string]int{"TestExisting": 2, "TestNewGated": 1}
	got := addedSkips(base, head)
	if len(got) != 1 || !strings.Contains(got[0], "TestExisting") {
		t.Fatalf("added skips = %v, want only TestExisting", got)
	}
	if got := addedSkips(base, map[string]int{"TestExisting": 1, "TestNewGated": 1}); len(got) != 0 {
		t.Fatalf("a new gated test was reported: %v", got)
	}
}
