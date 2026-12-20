//go:build darwin

package shell

// The shared smoke fixture is one rakko kept alive by the harness. Every
// test that touches it starts from the same state: no search override from
// the previous test, no home query or rows, the harness data directory, the
// default settings. Anything a test installs on the fixture has to come
// back off through t.Cleanup; resetShellFixture fails loudly when a search
// override is still installed, so a leak names itself instead of surfacing
// as an unrelated failure in the next test.

import (
	"fmt"
	"os"
	"testing"

	"rakko/internal/settings"
)

// clearHomeQuery releases the bar's index query and the rows it produced.
// Tests that type into the bar install it; leaving it behind is what used
// to leak into the next test.
func clearHomeQuery(a *rakko) {
	onMain(func() {
		// Discard the feature, not just its state: it captures the search
		// seams when it is created, and a test that installed a fake index
		// would otherwise leave its inline timer in the shared fixture.
		if a.spot != nil {
			a.spot.Cancel()
		}
		a.spot = nil
		a.homeQuery, a.homeSel = "", 0
		a.homeRows, a.homeRowsOK = nil, false
	})
}

// resetShellFixture returns the shared smoke rakko with the per-test state
// cleared and asserts the previous test left none of it behind.
func resetShellFixture(t *testing.T) *rakko {
	t.Helper()
	a := smokeRakko
	if a == nil {
		t.Fatal("smoke rakko missing")
	}
	if n := searchSeamOverrides.Load(); n != 0 {
		t.Fatalf("%d search seam override(s) from an earlier test are still installed", n)
	}
	var residue []string
	onMain(func() {
		// A leak has to name itself before the reset hides it: a test that
		// typed into the bar and forgot to clear it is exactly what used to
		// surface as an unrelated failure two tests later.
		// homeRows is the last frame's row cache, not search state: a test
		// that only drew the home page leaves rows behind with rowsOK false
		// and no query. A live query or a valid row cache is the leak.
		if a.homeQuery != "" || a.homeRowsOK {
			residue = append(residue, fmt.Sprintf("query=%q rows=%d rowsOK=%v",
				a.homeQuery, len(a.homeRows), a.homeRowsOK))
		}
		if a.spot != nil {
			if st := a.spot.State(); st.Query != "" || st.Done || len(st.Hits) != 0 {
				residue = append(residue, fmt.Sprintf("feature query=%q done=%v hits=%d", st.Query, st.Done, len(st.Hits)))
			}
		}
		// Drop the feature: it captured the search seams at creation, so a
		// test that installed a fake index must not hand it to the next one.
		if a.spot != nil {
			a.spot.Cancel()
		}
		a.spot = nil
		a.homeQuery, a.homeSel = "", 0
		a.homeScope = a.defaultHomeScope()
		a.homeRows, a.homeRowsOK = nil, false
		a.search, a.focusMode = "", false
		a.modules = nil
		mountPlayer(a, nil)
		a.fileops = nil // dropSmokeRakko re-adds its module when the feature is nil
		if smokeDataDir != "" {
			a.dataDir = smokeDataDir
		}
		a.settings = settings.Default()
		a.settingsBroken = false
	})
	if len(residue) != 0 {
		t.Errorf("an earlier test left search state in the shared fixture: %v", residue)
	}
	// A test that saves through a shell with no temp data directory drops
	// settings.json into the package directory. Catch it at the test that
	// caused it, not at the next `git status`.
	t.Cleanup(func() {
		if _, err := os.Stat(settings.FileName); err == nil {
			t.Errorf("the test wrote %s into the package directory; use a temp data directory", settings.FileName)
		}
	})
	return a
}
