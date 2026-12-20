package shell

// Test-only control of the search index: the shell's tests deliver the hits
// they need through the same seam the production query uses, so no test
// reaches into the feature's state.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appsearch "rakko/internal/app/search"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// searchSeamOverrides counts the test search seams currently installed on
// launchSeams.SearchSeams. A test may stack them; cleanup unwinds them.
var searchSeamOverrides atomic.Int32

// overrideSearchSeams installs a test search seam over the previous one and
// returns an idempotent restore. Callers that want the restore at test end
// pass it to t.Cleanup (withSearchSeams); a caller that needs the production
// seam back before the test ends calls it itself.
func overrideSearchSeams(build func(appsearch.Seams) appsearch.Seams) func() {
	old := launchSeams.SearchSeams
	searchSeamOverrides.Add(1)
	launchSeams.SearchSeams = func() appsearch.Seams { return build(old()) }
	var once sync.Once
	return func() {
		once.Do(func() {
			launchSeams.SearchSeams = old
			searchSeamOverrides.Add(-1)
		})
	}
}

// withSearchSeams installs a search seam for the rest of the test.
func withSearchSeams(t *testing.T, build func(appsearch.Seams) appsearch.Seams) {
	t.Helper()
	t.Cleanup(overrideSearchSeams(build))
}

// spotState is the home query's current state, for a test's wait or failure
// message.
func spotState(a *rakko) appsearch.State { return a.searchFeature().State() }

// setSpotResults makes the next home query answer q with exactly items; done
// closes it at once (false keeps it gathering).
func setSpotResults(t *testing.T, a *rakko, q string, scope platform.SearchScope, items []platform.SearchHit, done bool) {
	t.Helper()
	withSearchSeams(t, func(base appsearch.Seams) appsearch.Seams {
		base.Start = func(_ string, _ platform.SearchScope, _ int, emit func([]platform.SearchHit), doneFn func()) func() {
			if len(items) > 0 {
				emit(items)
			}
			if done {
				doneFn()
			}
			return func() {}
		}
		base.After = func(_ time.Duration, fn func()) *time.Timer {
			fn()
			return time.NewTimer(time.Hour)
		}
		return base
	})
	if a.spot != nil {
		a.spot.Cancel()
	}
	a.spot = nil
	a.homeQuery, a.homeScope = q, scope
	a.homeQueryChanged()
}

// fakeSpot replaces the index: it records the terms asked for, keeps the
// callbacks so the test delivers batches, and counts cancellations.
type fakeSpot struct {
	mu      sync.Mutex
	terms   []string
	scopes  []platform.SearchScope
	cancels int
	emit    func([]platform.SearchHit)
	done    func()
}

func withFakeSpot(t *testing.T) *fakeSpot {
	t.Helper()
	f := &fakeSpot{}
	withSearchSeams(t, func(base appsearch.Seams) appsearch.Seams {
		base.Start = func(term string, scope platform.SearchScope, _ int, emit func([]platform.SearchHit), done func()) func() {
			f.mu.Lock()
			f.terms = append(f.terms, term)
			f.scopes = append(f.scopes, scope)
			f.emit, f.done = emit, done
			f.mu.Unlock()
			return func() {
				f.mu.Lock()
				f.cancels++
				f.mu.Unlock()
			}
		}
		return base
	})
	return f
}

// withFakeDebounce replaces the 80 ms wait with a callback the test fires
// itself, so no query starts from another goroutine.
func withFakeDebounce(t *testing.T) *func() {
	t.Helper()
	var pending func()
	withSearchSeams(t, func(base appsearch.Seams) appsearch.Seams {
		base.After = func(_ time.Duration, fn func()) *time.Timer {
			pending = fn
			return time.NewTimer(time.Hour)
		}
		return base
	})
	return &pending
}

// spotRakko is a rakko on the home level with a window-free view.
func spotRakko() *rakko {
	return &rakko{store: &store.Store{}, level: 1, visible: true}
}
