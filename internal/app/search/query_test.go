package search

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"rakko/internal/note"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// testHost is the shell side of the search for tests: empty sources unless a
// test fills them, and a count of the repaint requests.
type testHost struct {
	docs        []note.Doc
	dataDir     string
	trays       []store.Item
	clips       []store.Item
	invalidated int
	reported    []error
}

func (h *testHost) Report(err error)              { h.reported = append(h.reported, err) }
func (h *testHost) DataDir() string               { return h.dataDir }
func (h *testHost) OnUI(fn func())                { fn() }
func (h *testHost) InvalidateHome()               { h.invalidated++ }
func (h *testHost) TrayItems() []store.Item       { return h.trays }
func (h *testHost) ClipboardItems() []store.Item  { return h.clips }
func (h *testHost) NoteDocs() ([]note.Doc, error) { return h.docs, nil }
func (h *testHost) ItemTitle(it store.Item) string {
	if it.Text != "" {
		return it.Text
	}
	return filepath.Base(it.Path)
}
func (h *testHost) ScreenshotTitle(store.Item) string { return "" }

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

// newSearch is a feature over h whose index is the fake and whose debounce
// the test fires itself, so no query starts from another goroutine.
func newSearch(h *testHost) (*Feature, *fakeSpot, *func()) {
	f := &fakeSpot{}
	var pending func()
	feature := NewWithSeams(h, Seams{
		Start: func(term string, scope platform.SearchScope, _ int, emit func([]platform.SearchHit), done func()) func() {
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
		},
		After: func(_ time.Duration, fn func()) *time.Timer {
			pending = fn
			return time.NewTimer(time.Hour)
		},
		Warm: func() {},
	})
	return feature, f, &pending
}

// TestHomeSpotDebouncesAndCancels: typing twice inside the wait asks the
// index once, for the last text; a further change cancels that query.
func TestHomeSpotDebouncesAndCancels(t *testing.T) {
	f, spot, pending := newSearch(&testHost{})
	f.Typed("r", platform.ScopeAll)
	f.Typed("ra", platform.ScopeAll)
	if (*pending) == nil {
		t.Fatal("the debounce was not scheduled")
	}
	(*pending)()

	if len(spot.terms) != 1 || spot.terms[0] != "ra" {
		t.Fatalf("index asked for %v, want one query for \"ra\"", spot.terms)
	}
	if spot.cancels != 0 {
		t.Fatalf("cancel called %d times before the query started", spot.cancels)
	}

	f.Typed("rak", platform.ScopeAll)
	if spot.cancels != 1 {
		t.Fatalf("cancel called %d times, want the in-flight query stopped", spot.cancels)
	}
}

// TestHomeSpotDropsStaleBatches: a batch from a query the field has moved
// past never reaches the sheet.
func TestHomeSpotDropsStaleBatches(t *testing.T) {
	f, spot, pending := newSearch(&testHost{})
	f.Typed("rak", platform.ScopeAll)
	(*pending)()
	emit, done := spot.emit, spot.done

	f.Typed("rakko", platform.ScopeAll)
	emit([]platform.SearchHit{{Path: "/tmp/old.txt", Name: "old.txt"}})
	done()
	if st := f.State(); len(st.Hits) != 0 || st.Done {
		t.Fatalf("a stale batch landed: %+v", st)
	}
}

// TestHomeSpotShowsFirstBatchBeforeTheEnd: results paint as they arrive;
// done only closes the query.
func TestHomeSpotShowsFirstBatchBeforeTheEnd(t *testing.T) {
	f, spot, pending := newSearch(&testHost{})
	f.Typed("rakko", platform.ScopeAll)
	(*pending)()
	spot.emit([]platform.SearchHit{{Path: "/Applications/Rakko.app", Name: "Rakko", App: true}})
	if st := f.State(); len(st.Hits) != 1 || st.Done {
		t.Fatalf("first batch not shown: %+v", st)
	}
	if !f.Pending("rakko", platform.ScopeAll) {
		t.Fatal("the query is still gathering")
	}
	spot.done()
	if f.Pending("rakko", platform.ScopeAll) {
		t.Fatal("a finished query is not searching")
	}
}

// TestSpotGroupHitsRanksAndSplits: name prefix, then name contains, then a
// text-only hit; recent use breaks ties inside one rank.
func TestSpotGroupHitsRanksAndSplits(t *testing.T) {
	now := time.Now()
	items := []platform.SearchHit{
		{Path: "/Users/x/budget.xlsx", Name: "budget.xlsx", LastUsed: now},
		{Path: "/Users/x/my-rakko-notes.txt", Name: "my-rakko-notes.txt", LastUsed: now.Add(-time.Hour)},
		{Path: "/Users/x/rakko-old.txt", Name: "rakko-old.txt", LastUsed: now.Add(-2 * time.Hour)},
		{Path: "/Users/x/rakko-new.txt", Name: "rakko-new.txt", LastUsed: now},
		{Path: "/Applications/Rakko.app", Name: "Rakko", App: true},
		{Path: "/Users/x/Rakko Files", Name: "Rakko Files", Folder: true},
	}
	apps, folders, files := groupHits("rakko", items, nil)
	if len(apps) != 1 || apps[0].Name != "Rakko" {
		t.Fatalf("apps = %+v", apps)
	}
	if len(folders) != 1 || folders[0].Name != "Rakko Files" {
		t.Fatalf("folders = %+v", folders)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	want := []string{"rakko-new.txt", "rakko-old.txt", "my-rakko-notes.txt", "budget.xlsx"}
	if len(names) != len(want) {
		t.Fatalf("files = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("files = %v, want %v", names, want)
		}
	}
}

// TestFindGroupsLocalSources: the tray's pictures, the clipboard's texts and
// the notes come before the index's rows, each group capped, and a tray path
// is not repeated by the index.
func TestFindGroupsLocalSources(t *testing.T) {
	h := &testHost{
		trays: []store.Item{
			{ID: "t1", Kind: store.KindFile, Path: "/Users/x/rakko-tray.png"},
			{ID: "t2", Kind: store.KindFile, Path: "/Users/x/rakko-tray2.png"},
		},
		clips: []store.Item{{ID: "c1", Kind: store.KindText, Text: "rakko clipboard"}},
	}
	f, spot, pending := newSearch(h)
	f.Typed("rakko", platform.ScopeAll)
	(*pending)()
	spot.emit([]platform.SearchHit{
		{Path: "/Users/x/rakko-tray.png", Name: "rakko-tray.png"},
		{Path: "/Users/x/rakko.txt", Name: "rakko.txt"},
	})
	spot.done()

	got := f.Find("rakko", platform.ScopeAll)
	var kinds []Kind
	for _, r := range got {
		kinds = append(kinds, r.Kind)
		if r.Kind == File && r.Hit.Path != "/Users/x/rakko.txt" {
			t.Fatalf("the tray file repeated by the index: %+v", got)
		}
	}
	wantKinds := []Kind{Tray, Tray, Clipboard, File}
	if len(kinds) != len(wantKinds) {
		t.Fatalf("kinds = %v, want %v (%+v)", kinds, wantKinds, got)
	}
	for i := range wantKinds {
		if kinds[i] != wantKinds[i] {
			t.Fatalf("kinds = %v, want %v", kinds, wantKinds)
		}
	}
}

// TestFindModes: 应用 keeps only index apps, 文件 drops apps but keeps the
// local groups.
func TestFindModes(t *testing.T) {
	h := &testHost{
		clips: []store.Item{{ID: "c1", Kind: store.KindText, Text: "rakko clipboard"}},
	}
	f, spot, pending := newSearch(h)
	f.Typed("rakko", platform.ScopeAll)
	(*pending)()
	spot.emit([]platform.SearchHit{
		{Path: "/Applications/Rakko.app", Name: "Rakko", App: true},
		{Path: "/Users/x/rakko.txt", Name: "rakko.txt"},
	})
	spot.done()

	f.Scoped("rakko", platform.ScopeApps)
	spot.emit([]platform.SearchHit{{Path: "/Applications/Rakko.app", Name: "Rakko", App: true}})
	spot.done()
	if got := f.Find("rakko", platform.ScopeApps); len(got) != 1 || got[0].Kind != App {
		t.Fatalf("apps mode = %+v", got)
	}

	f.Scoped("rakko", platform.ScopeFiles)
	spot.emit([]platform.SearchHit{{Path: "/Users/x/rakko.txt", Name: "rakko.txt"}})
	spot.done()
	got := f.Find("rakko", platform.ScopeFiles)
	if len(got) != 2 || got[0].Kind != Clipboard || got[1].Kind != File {
		t.Fatalf("files mode = %+v", got)
	}
}
