package shell

// The search feature's shell-side glue: the lazily created feature, the home
// bar's field and mode, the rows the sheet draws, the Finder icons and the
// host calls the query and the note index make. The feature itself lives in
// internal/app/search.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appsearch "rakko/internal/app/search"
	"rakko/internal/filekind"
	"rakko/internal/l10n"
	"rakko/internal/note"
	"rakko/internal/photo"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// searchFeature is the home bar's query and notes index, created on first
// use.
func (a *rakko) searchFeature() *appsearch.Feature {
	if a.spot == nil {
		a.spot = appsearch.NewWithSeams(a, a.seam().SearchSeams())
	}
	return a.spot
}

// homeQueryChanged runs after the field's text changed: the previous query
// stops at once, the results it left are cleared, and a new query starts
// when typing pauses.
func (a *rakko) homeQueryChanged() {
	a.homeSel = 0
	a.searchFeature().Typed(a.homeQuery, a.homeScope)
	a.invalidateHome()
}

// setHomeScope moves the bar to another mode: 全部 / 应用 / 文件. The rows on
// screen answer the old mode and go at once; a typed term is asked of the
// new mode without waiting for the next keystroke, and the selection
// returns to the first row.
func (a *rakko) setHomeScope(scope platform.SearchScope) {
	if a.homeScope == scope {
		return
	}
	a.homeScope = scope
	a.homeSel = 0
	a.searchFeature().Scoped(a.homeQuery, scope)
	a.invalidateHome()
}

// cycleHomeScope is a Tab in the empty bar and a click on the mode capsule:
// 全部 → 应用 → 文件 → 全部. The mode lives in memory only: closing the
// panel and opening it again always starts from 全部 (resetHomeSearch).
func (a *rakko) cycleHomeScope() {
	switch a.homeScope {
	case platform.ScopeAll:
		a.setHomeScope(platform.ScopeApps)
	case platform.ScopeApps:
		a.setHomeScope(platform.ScopeFiles)
	default:
		a.setHomeScope(platform.ScopeAll)
	}
}

// cancelHomeSpot stops the timer and the query in flight; a later batch
// belongs to a dead sequence and is dropped.
func (a *rakko) cancelHomeSpot() {
	if a.spot == nil {
		return
	}
	a.spot.Cancel()
}

// stopHomeSpot retires the query in flight and the hits it left.
func (a *rakko) stopHomeSpot() {
	if a.spot == nil {
		return
	}
	a.spot.Reset(a.homeScope)
}

// homeSearching reports whether the bar is still waiting on the index for
// what it now shows: the sheet keeps 「没有找到」 for the end of a query.
func (a *rakko) homeSearching() bool {
	return a.searchFeature().Pending(strings.TrimSpace(a.homeQuery), a.homeScope)
}

// warmSearch pays the index's per-process setup before the user's first
// keystroke, once per launch.
func (a *rakko) warmSearch() {
	if a.win == nil {
		return
	}
	a.searchFeature().Warm()
}

// defaultHomeScope is the mode the bar opens on, from the saved setting:
// the one place the preference becomes the bar's scope.
func (a *rakko) defaultHomeScope() platform.SearchScope {
	switch a.settings.SearchMode.Normalized() {
	case settings.SearchModeApps:
		return platform.ScopeApps
	case settings.SearchModeFiles:
		return platform.ScopeFiles
	}
	return platform.ScopeAll
}

// setSearchMode saves the mode the bar opens on. The search on screen keeps
// its own mode until the next opening: Tab and the capsule change one
// search, the settings row changes the default.
func (a *rakko) setSearchMode(mode settings.SearchMode) {
	mode = mode.Normalized()
	if a.settings.SearchMode.Normalized() == mode {
		return
	}
	next := a.settings
	next.SearchMode = mode
	a.applySettings(next)
}

// resetHomeSearch clears the bar, its selection and its query and puts it
// on the default mode: every opening starts there.
func (a *rakko) resetHomeSearch() {
	a.homeQuery, a.homeSel = "", 0
	a.homeScope = a.defaultHomeScope()
	a.stopHomeSpot()
	a.invalidateHome()
}

// noteStale asks for the next search to scan the notes again: a save, an
// outside change and a search field taking the keyboard all call it.
func (a *rakko) noteStale() {
	if a.spot == nil {
		return
	}
	a.spot.NoteStale()
}

// notePainted logs the first row's latency when a row with a path is on
// screen.
func (a *rakko) notePainted(hits []homeHit) {
	for _, hit := range hits {
		if hit.path != "" {
			a.searchFeature().Painted(true)
			return
		}
	}
}

// spotHitRow is one index hit as a sheet row: ⏎ opens it, ⌘⏎ reveals it in
// Finder, and the secondary text is its folder with the home directory
// written as ~.
func (a *rakko) spotHitRow(group string, hit platform.SearchHit) homeHit {
	path := hit.Path
	sub := shortDir(path)
	revealPath := path
	if hit.App {
		switch {
		case hit.StoreApp:
			sub = a.appLoc().HomeWinStoreApp()
			revealPath = ""
		case hit.TargetPath != "":
			sub = shortDir(hit.TargetPath)
			revealPath = hit.TargetPath
		case strings.HasPrefix(path, "shell:"):
			// A packaged or virtual app with no resolved file target has no
			// meaningful folder path to display under its name.
			sub = ""
			revealPath = ""
		}
	}
	var reveal func()
	if revealPath != "" {
		reveal = func() {
			platform.RevealInFileManager(revealPath)
			a.hide(hideExplicit)
		}
	}
	return homeHit{
		group:  group,
		path:   path,
		title:  hit.Name,
		sub:    sub,
		reveal: reveal,
		run: func() {
			if err := mygo.Shell.OpenPath(path); err != nil {
				a.report(err)
				return
			}
			a.hide(hideExplicit)
		},
	}
}

// shortDir renders a hit's folder with the home directory as ~.
func shortDir(path string) string {
	dir := filepath.Dir(path)
	if home := userHome(); home != "" {
		switch {
		case dir == home:
			return "~"
		case strings.HasPrefix(dir, home+"/"):
			return "~/" + dir[len(home)+1:]
		}
	}
	return dir
}

var userHome = sync.OnceValue(func() string {
	home, _ := os.UserHomeDir()
	return home
})

// spotIcon is the row's Finder icon, cached per path. The first paint of a
// new row starts the icon in the background and draws the file glyph until
// it arrives: NSWorkspace answers the first icon of a session in ~100 ms,
// and the sheet must not wait for it. The cache is bounded and rebuilt on
// demand, as the clipboard's app icons are.
func (a *rakko) spotIcon(path string) *ui.Bitmap {
	if a.spotIcons == nil {
		a.spotIcons = make(map[string]*ui.Bitmap)
	}
	if b, ok := a.spotIcons[path]; ok {
		return b
	}
	// A headless rakko has no window to redraw and no icon services.
	if a.win == nil || a.spotPending[path] || len(a.spotPending) >= spotIconLoads {
		return nil
	}
	if len(a.spotIcons) >= spotIconLimit {
		a.spotIcons = make(map[string]*ui.Bitmap)
	}
	if a.spotPending == nil {
		a.spotPending = make(map[string]bool)
	}
	a.spotPending[path] = true
	seam := a.seam()
	fileIcon, runMain, goWork := seam.FileIcon, seam.RunOnMain, seam.GoWork
	goWork(func() {
		var b *ui.Bitmap
		if filekind.ImageExts[strings.ToLower(filepath.Ext(path))] {
			if img := photo.DecodeThumb(path); img != nil {
				b = ui.NewBitmap(img)
			} else if img, err := platform.Thumbnail(path, photo.ThumbPx); err == nil && img != nil {
				b = ui.NewBitmap(img)
			}
		}
		if b == nil {
			var png []byte
			runMain(func() { png = fileIcon(path, 40) })
			if len(png) > 0 {
				b, _ = ui.DecodeBitmap(png)
			}
		}
		runMain(func() {
			delete(a.spotPending, path)
			if a.quitting {
				return
			}
			a.spotIcons[path] = b
			a.invalidateHome()
		})
	})
	return nil
}

// FileIcon and RunOnMain are seams: NSWorkspace's icon may only be asked
// for on the main thread, and the tests check that it is.

const (
	spotIconLimit = 64 // result-icon cache entries
	spotIconLoads = 6  // icons rendered at once, one per visible row
)

// onUI runs fn where the rakko's view state lives: the window's update
// queue when there is a window, inline in tests.
func (a *rakko) onUI(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

func (a *rakko) invalidateHome() {
	// The query, its scope or the index's hits changed: the grouped rows
	// must be built again, even if a frame already asked for them.
	a.homeRowsOK = false
	a.invalidatePanelView()
	if a.win != nil {
		// An open bar's results sheet springs to a taller box: take the
		// envelope before that spring starts. A closed or folding panel
		// only redraws.
		if a.visible {
			a.beginSurfaceHold()
			a.syncWindowFrame()
		}
		a.win.Invalidate()
	}
}

// openNote brings a note into view where it lives: the card's note becomes
// that one when it is not, and its window comes up with the keyboard — the
// same window a tap on the card opens, never a second surface.
func (a *rakko) openNote(id string) {
	n := a.noteSession()
	if n == nil {
		return
	}
	if err := n.SelectNote(id); err != nil {
		a.report(err)
		return
	}
	a.hide(hideExplicit)
	a.seam().OpenNoteFront(n)
}

// The search Host contract, as the shell implements it.

// OnUI runs fn where the shell's view state lives.
func (a *rakko) OnUI(fn func()) { a.onUI(fn) }

// InvalidateHome repaints the home bar and its results sheet.
func (a *rakko) InvalidateHome() { a.invalidateHome() }

// TrayItems are the non-text items that may show on the tray page.
func (a *rakko) TrayItems() []store.Item {
	if a.store == nil {
		return nil
	}
	out := make([]store.Item, 0, len(a.store.Items))
	for _, it := range a.store.Items {
		if it.Kind != store.KindText && !it.OffTray && !it.Missing {
			out = append(out, it)
		}
	}
	return out
}

// ClipboardItems are the text captures that may show on the clipboard
// page.
func (a *rakko) ClipboardItems() []store.Item {
	if a.store == nil || !a.settings.ClipboardOn() {
		return nil
	}
	out := make([]store.Item, 0, len(a.store.Items))
	for _, it := range a.store.Items {
		if it.Kind == store.KindText && it.Source == store.SourceClipboard && !it.OffClip {
			out = append(out, it)
		}
	}
	return out
}

// NoteDocs lists the searchable notes: the notes folder is the one
// source, and the feature owns the scan cache.
func (a *rakko) NoteDocs() ([]note.Doc, error) {
	if a.dataDir == "" {
		return nil, nil
	}
	return note.Docs(a.dataDir)
}

// ItemTitle is the item's title in the frame's language.
func (a *rakko) ItemTitle(it store.Item) string { return l10n.ItemTitleIn(a.appLoc(), it) }

// ScreenshotTitle is a screenshot's name in the frame's regional
// formats and language.
func (a *rakko) ScreenshotTitle(it store.Item) string {
	return a.appLoc().ClipScreenshot(l10n.StampIn(a.homeLocale, a.homeRegion, it.CreatedAt.Local()))
}
