//go:build darwin

package shell

// The home sheet's layout around the search feature's data: group order and
// caps, the sheet's height, when 「没有找到」 may appear, and the Finder
// icon's main-thread seam.

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	appsearch "rakko/internal/app/search"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// TestHomeHitsGroupsFitTheSheet: tray, clipboard, then the index's three
// groups, at most three rows each and never taller than the sheet.
func TestHomeHitsGroupsFitTheSheet(t *testing.T) {
	a := spotRakko()
	a.store.Items = []store.Item{
		{ID: "t1", Kind: store.KindFile, Path: "/Users/x/rakko-tray.png"},
		{ID: "t2", Kind: store.KindFile, Path: "/Users/x/rakko-tray2.png"},
		{ID: "t3", Kind: store.KindFile, Path: "/Users/x/rakko-tray3.png"},
		{ID: "t4", Kind: store.KindFile, Path: "/Users/x/rakko-tray4.png"},
		{ID: "c1", Kind: store.KindText, Text: "rakko clipboard", Source: store.SourceClipboard},
		{ID: "c2", Kind: store.KindText, Text: "rakko clipboard 2", Source: store.SourceClipboard},
	}
	setSpotResults(t, a, "rakko", platform.ScopeAll, []platform.SearchHit{
		{Path: "/Applications/Rakko.app", Name: "Rakko", App: true},
		{Path: "/Users/x/Rakko Files", Name: "Rakko Files", Folder: true},
		{Path: "/Users/x/rakko.txt", Name: "rakko.txt"},
	}, true)
	hits := a.homeHits()
	if len(hits) == 0 {
		t.Fatal("no rows")
	}
	order := map[string]int{
		a.appLoc().HomeGroupTray():      0,
		a.appLoc().HomeGroupClipboard(): 1,
		a.appLoc().HomeGroupApps():      2,
		a.appLoc().HomeGroupFolders():   3,
		a.appLoc().HomeGroupFiles():     4,
		a.appLoc().HomeGroupActions():   5,
	}
	last := -1
	perGroup := map[string]int{}
	for _, h := range hits {
		idx, ok := order[h.group]
		if !ok {
			t.Fatalf("unknown group %q", h.group)
		}
		if idx < last {
			t.Fatalf("group %q out of order: %+v", h.group, hits)
		}
		last = idx
		perGroup[h.group]++
		if perGroup[h.group] > appsearch.GroupMax {
			t.Fatalf("group %q has %d rows", h.group, perGroup[h.group])
		}
	}
	if perGroup[a.appLoc().HomeGroupTray()] != appsearch.GroupMax {
		t.Fatalf("tray rows = %d, want %d", perGroup[a.appLoc().HomeGroupTray()], appsearch.GroupMax)
	}
	if raw := resultsRawHeight(hits); raw > resultsMaxH {
		t.Fatalf("sheet %v pt tall, max %d", raw, resultsMaxH)
	}
	if got := resultsHeight(hits); got > resultsMaxH {
		t.Fatalf("drawn sheet %v pt tall", got)
	}
	// The tray's files are not repeated by the index.
	for _, h := range hits {
		if h.path == "/Users/x/rakko-tray.png" && h.group == a.appLoc().HomeGroupFiles() {
			t.Fatal("a tray file showed again in the files group")
		}
	}
}

// TestNoMatchWaitsForTheQuery: while the index gathers, the sheet stays
// shut; only a finished query with no rows says 「没有找到」.
func TestNoMatchWaitsForTheQuery(t *testing.T) {
	a := spotRakko()
	setSpotResults(t, a, "nothingmatches", platform.ScopeAll, nil, false)
	if !a.homeSearching() {
		t.Fatal("a query that has not finished is searching")
	}
	if h := a.resultsTargetH(); h != 0 {
		t.Fatalf("sheet opened at %v pt while searching", h)
	}
	setSpotResults(t, a, "nothingmatches", platform.ScopeAll, nil, true)
	if a.homeSearching() {
		t.Fatal("a finished query is not searching")
	}
	if h := a.resultsTargetH(); h != resultsHeight(nil) {
		t.Fatalf("sheet = %v pt, want the no-match row at %v", h, resultsHeight(nil))
	}
}

// TestSpotIconAsksTheMainThread: NSWorkspace's Finder icon may only be
// asked for on the main thread. The icon fetch goes through the main-thread
// seam; the PNG decode stays in the background goroutine.
func TestSpotIconAsksTheMainThread(t *testing.T) {
	oldIcon, oldRun, oldWork := launchSeams.FileIcon, launchSeams.RunOnMain, launchSeams.GoWork
	asked := make(chan bool, 1)
	inRun := false
	workerDone := make(chan struct{})
	mainQ := make(chan func(), 4)
	launchSeams.GoWork = func(fn func()) {
		go func() {
			defer close(workerDone)
			fn()
		}()
	}
	launchSeams.RunOnMain = func(fn func()) {
		done := make(chan struct{})
		mainQ <- func() {
			defer close(done)
			fn()
		}
		<-done
	}
	launchSeams.FileIcon = func(string, int) []byte {
		asked <- inRun
		return nil
	}
	t.Cleanup(func() {
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case run := <-mainQ:
				inRun = true
				run()
				inRun = false
			case <-workerDone:
				launchSeams.FileIcon, launchSeams.RunOnMain, launchSeams.GoWork = oldIcon, oldRun, oldWork
				return
			case <-deadline.C:
				launchSeams.FileIcon, launchSeams.RunOnMain, launchSeams.GoWork = oldIcon, oldRun, oldWork
				return
			}
		}
	})
	a := &rakko{win: &mygo.Window{}, spotPending: map[string]bool{}}
	if got := a.spotIcon("/tmp/rakko-icon-probe"); got != nil {
		t.Fatalf("the first paint returned an icon instead of the file glyph")
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waitWorker:
	for {
		select {
		case run := <-mainQ:
			inRun = true
			run()
			inRun = false
		case <-workerDone:
			break waitWorker
		case <-deadline.C:
			t.Fatal("the icon worker did not finish")
		}
	}
	select {
	case onMainThread := <-asked:
		if !onMainThread {
			t.Fatal("the Finder icon was asked for off the main thread")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the icon was never requested")
	}
}
