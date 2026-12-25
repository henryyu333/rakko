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

func writeCountFixture(t *testing.T, name, src string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func countFixtureFiles(t *testing.T, files ...string) packageCounts {
	t.Helper()
	var counts packageCounts
	for _, path := range files {
		c, err := countFile(path)
		if err != nil {
			t.Fatal(err)
		}
		mergeCounts(&counts, c)
	}
	return counts
}

// TestAddedSkipsSeesZeroSkipTestGain: an existing test that used to record
// zero skips must be tracked too, so adding t.Skip later is flagged.
func TestAddedSkipsSeesZeroSkipTestGain(t *testing.T) {
	baseA := writeCountFixture(t, "a_test.go", `package fixture

import "testing"

func TestExisting(t *testing.T) {}
`)
	baseB := writeCountFixture(t, "b_test.go", `package fixture

import "testing"

func TestOther(t *testing.T) {}
`)
	headA := writeCountFixture(t, "a_test.go", `package fixture

import "testing"

func TestExisting(t *testing.T) { t.Skip("gated now") }
`)
	headB := writeCountFixture(t, "b_test.go", `package fixture

import "testing"

func TestOther(t *testing.T) {}
`)

	base := map[string]packageCounts{"internal/foo": countFixtureFiles(t, baseA, baseB)}
	head := map[string]packageCounts{"internal/foo": countFixtureFiles(t, headA, headB)}
	if got := base["internal/foo"].testSkips; len(got) != 2 || got["TestExisting"] != 0 || got["TestOther"] != 0 {
		t.Fatalf("base testSkips = %v, want both zero-skip tests recorded", got)
	}
	added := addedSkips(testSkipsByPackage(base), testSkipsByPackage(head))
	if len(added) != 1 || !strings.Contains(added[0], "internal/foo.TestExisting") {
		t.Fatalf("added skips = %v, want internal/foo.TestExisting", added)
	}
}

// TestAddedSkipsCatchesSharedHelperSkip: a shared testing helper carries the
// skip for every test that calls it; adding t.Skip to it must be tracked under
// its own name even though it is not a Test* function.
func TestAddedSkipsCatchesSharedHelperSkip(t *testing.T) {
	baseSrc := writeCountFixture(t, "helper_test.go", `package fixture

import "testing"

func fixture(t *testing.T) {}

func TestUsesFixture(t *testing.T) { fixture(t) }
`)
	headSrc := writeCountFixture(t, "helper_test.go", `package fixture

import "testing"

func fixture(t *testing.T) { t.Skip("off") }

func TestUsesFixture(t *testing.T) { fixture(t) }
`)
	base := map[string]packageCounts{"internal/foo": countFixtureFiles(t, baseSrc)}
	head := map[string]packageCounts{"internal/foo": countFixtureFiles(t, headSrc)}
	if got := base["internal/foo"].testSkips; got["fixture"] != 0 {
		t.Fatalf("base testSkips = %v, want fixture recorded with 0 skips", got)
	}
	added := addedSkips(testSkipsByPackage(base), testSkipsByPackage(head))
	if len(added) != 1 || !strings.Contains(added[0], "internal/foo.fixture") {
		t.Fatalf("added skips = %v, want internal/foo.fixture", added)
	}
}

// TestAddedSkipsIgnoresNewSkippedTests: a new gated test may be born
// skipped; only an existing test gaining skips is a regression.
func TestAddedSkipsIgnoresNewSkippedTests(t *testing.T) {
	base := writeCountFixture(t, "base_test.go", `package fixture

import "testing"

func TestExisting(t *testing.T) {}
`)
	head := writeCountFixture(t, "head_test.go", `package fixture

import "testing"

func TestExisting(t *testing.T) {}

func TestNewGated(t *testing.T) { t.Skip("not ready") }
`)
	baseCounts := map[string]packageCounts{"internal/foo": countFixtureFiles(t, base)}
	headCounts := map[string]packageCounts{"internal/foo": countFixtureFiles(t, head)}
	if got := addedSkips(testSkipsByPackage(baseCounts), testSkipsByPackage(headCounts)); len(got) != 0 {
		t.Fatalf("a new skipped test was reported: %v", got)
	}
}

// TestMergeCountsKeepsAndAddsTestSkips: countCommit merges each test file
// into its package total; every test's skip entry must survive and repeat
// names must accumulate.
func TestMergeCountsKeepsAndAddsTestSkips(t *testing.T) {
	dst := packageCounts{
		tests:      1,
		assertions: 2,
		skips:      1,
		testSkips:  map[string]int{"TestA": 1},
	}
	mergeCounts(&dst, packageCounts{
		tests:      1,
		runs:       2,
		assertions: 3,
		skips:      2,
		testSkips:  map[string]int{"TestA": 1, "TestB": 2},
	})
	if dst.tests != 2 || dst.runs != 2 || dst.assertions != 5 || dst.skips != 3 {
		t.Fatalf("merged totals = %+v", dst)
	}
	if dst.testSkips["TestA"] != 2 || dst.testSkips["TestB"] != 2 {
		t.Fatalf("merged testSkips = %v, want TestA=2 TestB=2", dst.testSkips)
	}
}

// TestTestSkipsByPackageSeparatesPackages: two packages' TestBar must not
// share one counter, or one package's gain hides behind another's zero.
func TestTestSkipsByPackageSeparatesPackages(t *testing.T) {
	got := testSkipsByPackage(map[string]packageCounts{
		"internal/foo": {testSkips: map[string]int{"TestBar": 0}},
		"internal/bar": {testSkips: map[string]int{"TestBar": 1}},
	})
	if len(got) != 2 || got["internal/foo.TestBar"] != 0 || got["internal/bar.TestBar"] != 1 {
		t.Fatalf("testSkipsByPackage = %v, want package-qualified keys", got)
	}
}
