//go:build darwin

package main

// The shared smoke fixture is one shelf kept alive by the test harness.
// Every test that touches it starts from the same state: no search override
// from the previous test, no home query or rows, the harness data directory,
// the default settings. Anything a test installs on the fixture has to come
// back off through t.Cleanup; resetSmokeShelf fails loudly when a search
// query is still live, so a leak names itself instead of surfacing as an
// unrelated failure in the next test.

import (
	"fmt"
	"os"
	"testing"

	"rakko/internal/settings"
)

// resetSmokeShelf returns the shared smoke shelf with the per-test state
// cleared and asserts the previous test left none of it behind.
func resetSmokeShelf(t *testing.T) *shelf {
	t.Helper()
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	a := resetSmokeShelf(t)
	if a == nil {
		t.Fatal("smoke shelf missing")
	}
	if a.win == nil {
		onMain(func() { a.newNotchWindow() })
	}
	if a.win == nil {
		t.Fatal("no notch window")
	}
	// Esc/Space registration would bind global keys from the test process.
	origReg, origUnreg := registerKey, unregisterKey
	registerKey = func(string, func()) error { return nil }
	unregisterKey = func(string) {}
	t.Cleanup(func() { registerKey, unregisterKey = origReg, origUnreg })
	var residue []string
	onMain(func() {
		// A leak has to name itself before the reset hides it: a test that
		// typed into the bar and forgot to clear it is exactly what used to
		// surface as an unrelated failure two tests later.
		if a.homeQuery != "" || a.homeSearch.query != "" || a.homeSearch.done ||
			len(a.homeSearch.items) != 0 || a.homeSearch.timer != nil {
			residue = append(residue, fmt.Sprintf("home query=%q spot=%q done=%v hits=%d timer=%v",
				a.homeQuery, a.homeSearch.query, a.homeSearch.done, len(a.homeSearch.items), a.homeSearch.timer != nil))
		}
		if a.search != "" {
			residue = append(residue, fmt.Sprintf("clipboard search=%q", a.search))
		}
		a.stopHomeSpot()
		a.homeQuery, a.homeSel, a.search = "", 0, ""
		a.settings = settings.Default()
		if smokeDataDir != "" {
			a.dataDir = smokeDataDir
		}
		a.homeScope = a.defaultHomeScope()
		for _, it := range a.store.Items {
			if it.Pinned {
				_ = a.store.SetPinned(it.ID, false)
			}
		}
		_ = a.store.Clear()
		a.dropStaleThumbnails()
		a.modules, a.np = nil, nil
		a.drop = dropZoneState{}
		a.selection.clear()
	})
	if len(residue) != 0 {
		t.Errorf("an earlier test left state in the shared fixture: %v", residue)
	}
	return a
}

// clearHomeQuery releases the bar's index query and the rows it produced.
// Tests that type into the bar install it; leaving it behind is what used
// to leak into the next test.
func clearHomeQuery(a *shelf) {
	onMain(func() {
		a.stopHomeSpot()
		a.homeQuery, a.homeSel = "", 0
		a.homeSearch.query, a.homeSearch.items, a.homeSearch.done = "", nil, false
	})
}
