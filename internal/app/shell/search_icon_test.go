//go:build darwin

package shell

// Mounted search-result icon tests: an icon landing replaces its own
// placeholder without changing the query or selection or losing the field's
// focus; freed icon slots let waiting rows continue; a query switch never
// paints the old query's icon into the new rows.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
)

func searchIconPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func countSearchColor(img *image.RGBA, r ui.Rect, want color.RGBA) int {
	n := 0
	x0 := max(0, int(r.X))
	y0 := max(0, int(r.Y))
	x1 := min(img.Bounds().Max.X, int(r.X+r.W+0.999))
	y1 := min(img.Bounds().Max.Y, int(r.Y+r.H+0.999))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if c.A > 200 && nearColor(c, want) {
				n++
			}
		}
	}
	return n
}

func searchFixture(t *testing.T, hits []platform.SearchHit) (*rakko, *ui.Tester) {
	t.Helper()
	a := &rakko{
		store: &store.Store{}, level: 1, visible: true, focusMode: true,
		appNames: map[string]string{},
	}
	setSpotResults(t, a, "probe", platform.ScopeFiles, hits, true)
	h := float32(bandH+homeBarH) + resultsGap + resultsMaxH + navGap + navH + 8
	v := newRealTester(a.view, homeTypingW, h)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	return a, v
}

func resultRow(t *testing.T, v *ui.Tester, title string) ui.Rect {
	t.Helper()
	r, ok := v.Find(title)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("result row %q missing; texts %v", title, v.Texts())
	}
	return r
}

// A cache write plus the existing invalidateHome notification must replace
// the mounted row's placeholder with its picture, keeping the query,
// selection and focused search field unchanged.
func TestResultsIconCacheWriteReplacesMountedPlaceholder(t *testing.T) {
	path := "/tmp/rakko-probe-icon.txt"
	a, v := searchFixture(t, []platform.SearchHit{{Path: path, Name: "probe-icon.txt"}})
	l := a.appLoc()
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("search field not focused at mount; texts %v", v.Texts())
	}
	want := color.RGBA{R: 245, G: 25, B: 225, A: 255}
	row := resultRow(t, v, "probe-icon.txt")
	if n := countSearchColor(v.Image(), row, want); n != 0 {
		t.Fatalf("row drew %d icon pixels before any icon existed", n)
	}
	if a.spotIcons == nil {
		a.spotIcons = map[string]*ui.Bitmap{}
	}
	a.spotIcons[path] = ui.NewBitmap(solidSearchImage(want))
	before := len(v.Remakes())
	a.invalidateHome()
	v.Frame()
	v.Frame()
	remade := 0
	for _, r := range v.Remakes()[before:] {
		if r.Remade() {
			remade++
		}
	}
	if remade != 1 {
		t.Fatalf("cache write remade %d mounted DynamicOns, want only the icon branch", remade)
	}
	if n := countSearchColor(v.Image(), row, want); n < 100 {
		t.Fatalf("mounted row has %d icon pixels after the cache write, want its picture", n)
	}
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("icon completion lost the search field focus; texts %v", v.Texts())
	}
	if a.homeQuery != "probe" || a.homeSel != 0 {
		t.Fatalf("icon completion changed query/selection: query=%q sel=%d", a.homeQuery, a.homeSel)
	}
}

func solidSearchImage(c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	for y := range 24 {
		for x := range 24 {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func installSearchIconSeams(t *testing.T, icon func(string) []byte) (workers *[]func(), calls *[]string) {
	t.Helper()
	oldGo, oldRun, oldIcon := launchSeams.GoWork, launchSeams.RunOnMain, launchSeams.FileIcon
	var w []func()
	var c []string
	launchSeams.GoWork = func(fn func()) { w = append(w, fn) }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	launchSeams.FileIcon = func(path string, _ int) []byte {
		c = append(c, path)
		return icon(path)
	}
	t.Cleanup(func() {
		launchSeams.GoWork, launchSeams.RunOnMain, launchSeams.FileIcon = oldGo, oldRun, oldIcon
	})
	return &w, &c
}

// Icons that arrive asynchronously replace their placeholders while the
// query and selection stay fixed and the field keeps focus; an empty icon
// result is cached without reloading on later frames.
func TestResultsIconsCompleteInPlaceAndKeepFocus(t *testing.T) {
	red := color.RGBA{R: 245, G: 25, B: 225, A: 255}
	green := color.RGBA{R: 20, G: 235, B: 80, A: 255}
	colors := map[string]color.RGBA{
		"/tmp/alpha-1.txt": red,
		"/tmp/alpha-2.txt": green,
	}
	workers, calls := installSearchIconSeams(t, func(path string) []byte {
		if c, ok := colors[path]; ok {
			return searchIconPNG(t, c)
		}
		return nil // empty icon result must be cached, not retried
	})
	a, v := searchFixture(t, []platform.SearchHit{
		{Path: "/tmp/alpha-1.txt", Name: "alpha-1.txt"},
		{Path: "/tmp/alpha-2.txt", Name: "alpha-2.txt"},
		{Path: "/tmp/alpha-empty.txt", Name: "alpha-empty.txt"},
	})
	a.win = &mygo.Window{} // allow the icon loader (no native surface used)
	a.invalidateHome()
	v.Frame()
	v.Frame()
	if len(*workers) != 3 {
		t.Fatalf("first paint started %d icon workers, want one per row (3)", len(*workers))
	}
	l := a.appLoc()
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("search field lost focus before the icons landed; texts %v", v.Texts())
	}
	beforeLand := len(v.Remakes())
	for _, w := range *workers {
		w()
	}
	v.Frame()
	v.Frame()
	remade := 0
	for _, r := range v.Remakes()[beforeLand:] {
		if r.Remade() {
			remade++
		}
	}
	if remade != 2 {
		t.Fatalf("icon completion remade %d mounted DynamicOns, want only the 2 changed icon branches", remade)
	}
	for i, tc := range []struct {
		title string
		path  string
		want  color.RGBA
	}{
		{"alpha-1.txt", "/tmp/alpha-1.txt", red},
		{"alpha-2.txt", "/tmp/alpha-2.txt", green},
	} {
		row := resultRow(t, v, tc.title)
		if n := countSearchColor(v.Image(), row, tc.want); n < 100 {
			t.Fatalf("row %d (%s) has %d icon pixels, want its decoded picture", i, tc.title, n)
		}
	}
	if len(*workers) != 3 || len(*calls) != 3 {
		t.Fatalf("icon completion started extra work: workers=%d calls=%d", len(*workers), len(*calls))
	}
	// Further invalidations must not retry the row whose icon result was empty.
	a.invalidateHome()
	v.Frame()
	v.Frame()
	if len(*workers) != 3 || len(*calls) != 3 {
		t.Fatalf("empty icon result reloaded: workers=%d calls=%d", len(*workers), len(*calls))
	}
	if !v.Focused(l.HomeSearch()) || a.homeQuery != "probe" || a.homeSel != 0 {
		t.Fatalf("icon completion changed focus/query/selection: focused=%v query=%q sel=%d",
			v.Focused(l.HomeSearch()), a.homeQuery, a.homeSel)
	}
}

// Switching to a new query while the old rows still hold icon slots lets
// the new rows start as those slots free, without the old icons painting
// into the new result rows.
func TestResultsIconSlotsContinueAfterQuerySwitch(t *testing.T) {
	red := color.RGBA{R: 245, G: 25, B: 225, A: 255}
	green := color.RGBA{R: 20, G: 235, B: 80, A: 255}
	workers, calls := installSearchIconSeams(t, func(path string) []byte {
		if len(path) > 5 && path[len(path)-5:] == "a.txt" {
			return searchIconPNG(t, red)
		}
		return searchIconPNG(t, green)
	})
	var hitsA, hitsB []platform.SearchHit
	for i := 0; i < 5; i++ {
		n := string(rune('1' + i))
		hitsA = append(hitsA, platform.SearchHit{Path: "/tmp/alpha-" + n + "a.txt", Name: "alpha-" + n + "a.txt", Folder: i < 2})
		hitsB = append(hitsB, platform.SearchHit{Path: "/tmp/alpha-" + n + "b.txt", Name: "alpha-" + n + "b.txt", Folder: i < 2})
	}
	a := &rakko{
		store: &store.Store{}, level: 1, visible: true, focusMode: true,
		appNames: map[string]string{},
	}
	setSpotResults(t, a, "alpha", platform.ScopeFiles, hitsA, true)
	h := float32(bandH+homeBarH) + resultsGap + resultsMaxH + navGap + navH + 8
	v := newRealTester(a.view, homeTypingW, h)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	a.win = &mygo.Window{}
	a.invalidateHome()
	v.Frame()
	v.Frame()
	if len(*workers) != 5 {
		t.Fatalf("old query started %d icon workers, want 5", len(*workers))
	}
	if len(a.spotPending) != 5 {
		t.Fatalf("old query pending = %d, want 5", len(a.spotPending))
	}

	// The fake window has no update loop, so let the query's host.OnUI run
	// inline while the result set is delivered; then restore the surface the
	// icon loader checks for before mounting the new rows.
	win := a.win
	a.win = nil
	setSpotResults(t, a, "beta", platform.ScopeFiles, hitsB, true)
	a.win = win
	a.invalidateHome()
	v.Frame()
	v.Frame()
	l := a.appLoc()
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("query switch lost the search field focus; texts %v", v.Texts())
	}
	if len(*workers) != 6 || len(a.spotPending) != 6 {
		t.Fatalf("after switching query with the cap full: workers=%d pending=%d hits=%d query=%q texts=%v, want the cap's one free slot used",
			len(*workers), len(a.spotPending), len(a.homeHits()), a.homeQuery, v.Texts())
	}
	// Free the old query's slots one at a time; each completion lets one
	// waiting new-query icon start, and none of their old colours paint in
	// the new rows.
	for i := 0; i < 5; i++ {
		(*workers)[i]()
		v.Frame()
		v.Frame()
		if i < 4 && len(*workers) != 6+i+1 {
			t.Fatalf("after freeing old slot %d: workers=%d, want %d", i, len(*workers), 7+i)
		}
		for _, name := range []string{"alpha-1b.txt", "alpha-2b.txt", "alpha-3b.txt", "alpha-4b.txt", "alpha-5b.txt"} {
			row := resultRow(t, v, name)
			if n := countSearchColor(v.Image(), row, red); n != 0 {
				t.Fatalf("old-query icon painted %d red pixels into row %s", n, name)
			}
		}
	}
	if len(*workers) != 10 {
		t.Fatalf("waiting new-query icons did not all start after slots freed: workers=%d, want 10", len(*workers))
	}
	for i := 5; i < len(*workers); i++ {
		(*workers)[i]()
	}
	v.Frame()
	v.Frame()
	for _, name := range []string{"alpha-1b.txt", "alpha-2b.txt", "alpha-3b.txt", "alpha-4b.txt", "alpha-5b.txt"} {
		row := resultRow(t, v, name)
		if n := countSearchColor(v.Image(), row, green); n < 100 {
			t.Fatalf("new-query row %s has %d green icon pixels, want its picture", name, n)
		}
		if n := countSearchColor(v.Image(), row, red); n != 0 {
			t.Fatalf("new-query row %s kept %d old red icon pixels", name, n)
		}
	}
	if len(*calls) != 10 || len(*workers) != 10 {
		t.Fatalf("icon loads did not settle at one per hit: calls=%d workers=%d", len(*calls), len(*workers))
	}
	if !v.Focused(l.HomeSearch()) || a.homeQuery != "beta" || a.homeSel != 0 {
		t.Fatalf("icon completion changed focus/query/selection: focused=%v query=%q sel=%d",
			v.Focused(l.HomeSearch()), a.homeQuery, a.homeSel)
	}
}

// Switching between two paths that render the same title, subtitle and
// group must rebuild the row: the new path starts its own icon load, and a
// late completion from the old path must not paint into the new row.
func TestResultsSameTitleSwitchKeepsNewPathAndRejectsLateOldIcon(t *testing.T) {
	red := color.RGBA{R: 245, G: 25, B: 225, A: 255}
	green := color.RGBA{R: 20, G: 235, B: 80, A: 255}
	oldPath, newPath := "/tmp/old/Same.app", "/tmp/new/Same.app"
	workers, calls := installSearchIconSeams(t, func(path string) []byte {
		if path == oldPath {
			return searchIconPNG(t, red)
		}
		return searchIconPNG(t, green)
	})
	a := &rakko{
		store: &store.Store{}, level: 1, visible: true, focusMode: true,
		appNames: map[string]string{},
	}
	setSpotResults(t, a, "alpha", platform.ScopeApps, []platform.SearchHit{
		{Path: oldPath, Name: "Same", App: true, StoreApp: true},
	}, true)
	h := float32(bandH+homeBarH) + resultsGap + resultsMaxH + navGap + navH + 8
	v := newRealTester(a.view, homeTypingW, h)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	a.win = &mygo.Window{}
	a.invalidateHome()
	v.Frame()
	v.Frame()
	if len(*workers) != 1 {
		t.Fatalf("old path started %d icon workers, want 1", len(*workers))
	}

	win := a.win
	a.win = nil
	setSpotResults(t, a, "beta", platform.ScopeApps, []platform.SearchHit{
		{Path: newPath, Name: "Same", App: true, StoreApp: true},
	}, true)
	a.win = win
	a.invalidateHome()
	v.Frame()
	v.Frame()
	l := a.appLoc()
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("same-title query switch lost the search field focus; texts %v", v.Texts())
	}
	row := resultRow(t, v, "Same")
	// The old path finishes after the switch; its picture must not reach
	// this identical-looking row.
	(*workers)[0]()
	v.Frame()
	v.Frame()
	if n := countSearchColor(v.Image(), row, red); n != 0 {
		t.Fatalf("late old-path icon painted %d red pixels into the new same-title row", n)
	}
	if len(*workers) != 2 {
		t.Fatalf("new path did not start its own icon load: workers=%d", len(*workers))
	}
	if n := countSearchColor(v.Image(), row, green); n != 0 {
		t.Fatalf("new same-title row showed %d green icon pixels before its own decode", n)
	}
	(*workers)[1]()
	v.Frame()
	v.Frame()
	if n := countSearchColor(v.Image(), row, green); n < 100 {
		t.Fatalf("new same-title row has %d green icon pixels, want its own picture", n)
	}
	if len(*calls) != 2 || (*calls)[0] != oldPath || (*calls)[1] != newPath {
		t.Fatalf("icon paths loaded = %v, want [%s %s]", *calls, oldPath, newPath)
	}
	if a.homeQuery != "beta" || a.homeSel != 0 {
		t.Fatalf("late icon changed query/selection: query=%q sel=%d", a.homeQuery, a.homeSel)
	}
}

// Two clipboard captures can share the exact visible title (the 160-rune
// preview) and subtitle while having different item IDs and payloads.
// Switching queries must rebuild the row so it runs the new item's action.
func TestResultsSameClipboardTitleSwitchRunsNewItem(t *testing.T) {
	base := strings.Repeat("x", 160)
	itA := store.Item{
		ID: "clip-a", Kind: store.KindText, Text: base + " alpha",
		Source: store.SourceClipboard, SourceApp: "com.example.Source",
	}
	itB := store.Item{
		ID: "clip-b", Kind: store.KindText, Text: base + " beta",
		Source: store.SourceClipboard, SourceApp: "com.example.Source",
	}
	rec := &recordClip{}
	a := &rakko{
		store: &store.Store{Items: []store.Item{itA, itB}}, level: 1, visible: true, focusMode: true,
		settings: settings.Default(), appNames: map[string]string{"com.example.Source": "Source"}, write: rec,
	}
	setSpotResults(t, a, "alpha", platform.ScopeAll, nil, true)
	h := float32(bandH+homeBarH) + resultsGap + resultsMaxH + navGap + navH + 8
	v := newRealTester(a.view, homeTypingW, h)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	l := a.appLoc()
	titleA, titleB := l10n.ItemTitleIn(l, itA), l10n.ItemTitleIn(l, itB)
	if titleA != titleB {
		t.Fatalf("fixture titles differ: %q vs %q", titleA, titleB)
	}
	resultRow(t, v, titleA)

	setSpotResults(t, a, "beta", platform.ScopeAll, nil, true)
	v.Frame()
	v.Frame()
	if !v.Focused(l.HomeSearch()) {
		t.Fatalf("same-clipboard-title query switch lost the search field focus; texts %v", v.Texts())
	}
	row := resultRow(t, v, titleB)
	rec.text = ""
	v.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	if rec.text != itB.Text {
		t.Fatalf("same-title clipboard row copied %q, want new item text %q", rec.text, itB.Text)
	}
}
