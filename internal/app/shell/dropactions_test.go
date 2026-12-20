//go:build darwin

package shell

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	apptray "rakko/internal/app/tray"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

func testDropActions(paths []string) []apptray.DropAction {
	return apptray.DropActionsForIn(locales.In(""), paths, apptray.ClassifyPaths(paths))
}

// writeFile makes a real file under dir so classification stats it.
func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	return testPNG(t)
}

// actionIDs labels the actions a rule row picked, for assertions.
func actionIDs(acts []apptray.DropAction) []string {
	out := make([]string, len(acts))
	for i, a := range acts {
		out[i] = a.ID
	}
	return out
}

// useDropSeams builds every tray feature the test creates with synchronous
// work and the calls the test edits, so a headless shell never spawns a
// worker or reads the pasteboard.
func useDropSeams(t *testing.T, edit func(*apptray.Seams)) {
	t.Helper()
	old := launchSeams.TraySeams
	launchSeams.TraySeams = func() apptray.Seams {
		s := apptray.DefaultSeams()
		s.Work = func(fn func()) { fn() }
		s.Dispatch = func(fn func()) { fn() }
		if edit != nil {
			edit(&s)
		}
		return s
	}
	t.Cleanup(func() { launchSeams.TraySeams = old })
}

// dropRakko returns a rakko with a real store and a synchronous converter.
func dropRakko(t *testing.T) (*rakko, *convertFakes, string) {
	t.Helper()
	useDropSeams(t, nil)
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s}
	f := fakeConverters(t)
	a.fileopsFeature()
	a.modules = []module{fileopsModule{host: a}}
	return a, f, t.TempDir()
}

// fileDrop builds the transfer a file drop hands us.
func fileDrop(t *testing.T, paths ...string) transfer.Data {
	t.Helper()
	d, err := transfer.FileData(paths...)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRunDropActionConvertDoesNotShelveSources(t *testing.T) {
	a, f, dir := dropRakko(t)
	png := writeFile(t, dir, "截图.png", testPNGBytes(t))
	act := testDropActions([]string{png})[2] // 转 JPEG
	if act.ID != "tojpeg" {
		t.Fatalf("picked %v", act.ID)
	}
	a.trayFeature().RunDropAction(act, fileDrop(t, png))
	if !slices.Equal(f.formats, []platform.ImageFormat{platform.FormatJPEG}) {
		t.Fatalf("formats = %v, want one JPEG", f.formats)
	}
	if len(a.store.Items) != 1 {
		t.Fatalf("tray has %d items, want just the output", len(a.store.Items))
	}
	got := a.store.Items[0]
	if got.Path == png {
		t.Fatal("the dropped source file was shelved")
	}
	if !got.Converted || filepath.Ext(got.Path) != ".jpg" {
		t.Fatalf("output item = %+v", got)
	}
	if !a.trayFeature().Received() || a.tab != pageTray {
		t.Fatalf("received=%v tab=%q", a.trayFeature().Received(), a.tab)
	}
}

func TestRunDropActionMergedPDFAndFit(t *testing.T) {
	a, f, dir := dropRakko(t)
	imgA := writeFile(t, dir, "a.png", testPNGBytes(t))
	imgB := writeFile(t, dir, "b.png", testPNGBytes(t))
	acts := testDropActions([]string{imgA, imgB})
	if acts[1].ID != "topdf" {
		t.Fatalf("acts = %v", actionIDs(acts))
	}
	a.trayFeature().RunDropAction(acts[1], fileDrop(t, imgA, imgB))
	if len(f.pdfSrcs) != 1 || !slices.Equal(f.pdfSrcs[0], []string{imgA, imgB}) {
		t.Fatalf("merged pdf sources = %v", f.pdfSrcs)
	}
	// 压缩到 1 MB rides the fit pipeline.
	a2, f3, dir3 := dropRakko(t)
	img := writeFile(t, dir3, "big.png", make([]byte, 1_500_000))
	a2.trayFeature().RunDropAction(testDropActions([]string{img})[0], fileDrop(t, img))
	if len(f3.fit) != 1 || f3.fit[0][0] != img {
		t.Fatalf("fit jobs = %v", f3.fit)
	}
}

func TestRunDropActionZipAndExtract(t *testing.T) {
	a, _, dir := dropRakko(t)
	x := writeFile(t, dir, "甲.txt", []byte("甲"))
	y := writeFile(t, dir, "乙.txt", []byte("乙"))
	a.trayFeature().RunDropAction(testDropActions([]string{x, y})[0], fileDrop(t, x, y))
	if len(a.store.Items) != 1 || filepath.Ext(a.store.Items[0].Path) != ".zip" {
		t.Fatalf("tray = %+v, want one zip", a.store.Items)
	}
	zr, err := zip.OpenReader(a.store.Items[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, e := range zr.File {
		names = append(names, e.Name)
	}
	if !slices.Contains(names, "甲.txt") || !slices.Contains(names, "乙.txt") {
		t.Fatalf("zip entries = %v", names)
	}

	// 解压: build a zip first, then drop it on the extract cell.
	arc := filepath.Join(dir, "包.zip")
	makeZip(t, arc, map[string][]byte{"甲.txt": []byte("甲")})
	a2, _, _ := dropRakko(t)
	act := testDropActions([]string{arc})[0]
	if act.ID != "extract" {
		t.Fatalf("archive actions = %v", actionIDs(testDropActions([]string{arc})))
	}
	a2.trayFeature().RunDropAction(act, fileDrop(t, arc))
	if len(a2.store.Items) != 1 || !a2.store.Items[0].Converted {
		t.Fatalf("extracted tray = %+v", a2.store.Items)
	}
	out := a2.store.Items[0].Path
	if got, err := os.ReadFile(filepath.Join(out, "甲.txt")); err != nil || string(got) != "甲" {
		t.Fatalf("extracted content: %q %v", got, err)
	}
}

func TestRunDropActionAirDropShelveNothing(t *testing.T) {
	a, _, dir := dropRakko(t)
	png := writeFile(t, dir, "a.png", testPNGBytes(t))
	var got [][]string
	old := launchSeams.ShareNearby
	launchSeams.ShareNearby = func(paths, texts []string) error {
		got = append(got, append(append([]string{}, paths...), texts...))
		return nil
	}
	t.Cleanup(func() { launchSeams.ShareNearby = old })
	for _, act := range testDropActions([]string{png}) {
		if act.IsShare {
			a.trayFeature().RunDropAction(act, fileDrop(t, png))
		}
	}
	if len(got) != 1 || !slices.Equal(got[0], []string{png}) {
		t.Fatalf("airdrop calls = %v", got)
	}
	if len(a.store.Items) != 0 {
		t.Fatalf("airdrop shelved %+v", a.store.Items)
	}
}

func TestRunDropActionBusyFallsBackToTray(t *testing.T) {
	a, f, dir := dropRakko(t)
	png := writeFile(t, dir, "a.png", testPNGBytes(t))
	// A conversion in flight greys the cells; a drop on one still lands,
	// on the tray this time.
	a.fileops.StartJobForTest(appfileops.ToJPEG, time.Now(), "", 0, 1, false)
	a.trayFeature().RunDropAction(testDropActions([]string{png})[2], fileDrop(t, png))
	if len(f.formats) != 0 {
		t.Fatalf("busy converter still ran: %v", f.formats)
	}
	if len(a.store.Items) != 1 || a.store.Items[0].Path != png || a.store.Items[0].Converted {
		t.Fatalf("busy drop = %+v, want the source shelved plain", a.store.Items)
	}
}

func TestRunDropActionNonFilesFallsBackToTray(t *testing.T) {
	a, _, _ := dropRakko(t)
	// A text drop on a cell is unreachable in the UI (cells only accept
	// files), but the runner defends: no file paths means plain receive.
	a.trayFeature().RunDropAction(testDropActions([]string{"/x.png"})[0], transfer.TextData("只是文字"))
	if len(a.store.Items) != 1 || a.store.Items[0].Kind != store.KindText {
		t.Fatalf("text drop = %+v", a.store.Items)
	}
}

// dropViewRakko builds a headless rakko as if a file drag hovered: the
// board answers the given paths and the drag flag is on.
func dropViewRakko(t *testing.T, paths []string) (*rakko, *ui.Tester, *convertFakes) {
	t.Helper()
	useDropSeams(t, nil)
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{
		store: s, dragging: true, visible: true,
		notchW: 180, notchH: 32,
	}
	f := fakeConverters(t)
	a.fileopsFeature()
	a.trayFeature().SetBoardFilesForTest(paths)
	return a, newRealTester(a.view, float32(sheetW), float32(panelTestH)), f
}

func TestDropZoneShowsForImageDrag(t *testing.T) {
	dir := t.TempDir()
	imgs := []string{
		writeFile(t, dir, "1.png", testPNGBytes(t)),
		writeFile(t, dir, "2.png", testPNGBytes(t)),
		writeFile(t, dir, "3.png", testPNGBytes(t)),
	}
	_, view, _ := dropViewRakko(t, imgs)
	for _, want := range []string{"投放", "3 张图片", "放入托盘", "压缩到 1 MB", "合成一个 PDF", "转 JPEG", "隔空投送"} {
		if !view.HasText(want) {
			t.Fatalf("drop zone missing %q; texts %v", want, view.Texts())
		}
	}
}

func TestDropZoneHiddenForOwnDragAndNonFiles(t *testing.T) {
	dir := t.TempDir()
	img := writeFile(t, dir, "1.png", testPNGBytes(t))
	a, view, _ := dropViewRakko(t, []string{img})
	a.ownDrag = true
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if view.HasText("投放") || view.HasText("放入托盘") {
		t.Fatal("own drag-out showed the drop zone")
	}
	// No drag at all — once the release grace has lapsed — no zone.
	a.ownDrag = false
	a.dragging = false
	a.trayFeature().ExpireZoneHoldForTest()
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if view.HasText("投放") {
		t.Fatal("an ended drag still showed the drop zone")
	}
}

func TestDropZoneHiddenWhenPathsUnreadable(t *testing.T) {
	// Promised files expose no paths while hovering: the zone stays the
	// normal stage and the whole-panel target still takes the drop.
	_, view, _ := dropViewRakko(t, nil)
	if view.HasText("投放") {
		t.Fatal("pathless drag showed the drop zone")
	}
	if !view.HasText("托盘") {
		t.Fatalf("plain stage missing; texts %v", view.Texts())
	}
}

func TestDropZoneSnapPointerGates(t *testing.T) {
	dir := t.TempDir()
	img := writeFile(t, dir, "1.png", testPNGBytes(t))
	a, _, _ := dropViewRakko(t, []string{img})
	// Headless (no window) the zone answers without a pointer.
	if got := a.trayFeature().Snap(true); len(got) != 1 {
		t.Fatal("hovering the window lost the drag's files")
	}
	if got := a.trayFeature().Snap(false); len(got) != 1 {
		t.Fatal("headless render lost the files")
	}
	// The pointer-inside branch needs the seam.
	old := launchSeams.CursorPoint
	defer func() { launchSeams.CursorPoint = old }()
	a2 := &rakko{dragging: true, visible: true, notchW: 180, notchH: 32}
	a2.x, a2.y = 400, 0
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 10, Y: 500} }
	// a2.win == nil keeps the headless shortcut; exercise the math itself.
	p := launchSeams.CursorPoint()
	inside := p.X >= a2.x && p.X < a2.x+sheetW && p.Y >= a2.y && p.Y < a2.y+a2.panelH()
	if inside {
		t.Fatal("point left of the panel counted as inside")
	}
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 400 + sheetW/2, Y: 100} }
	p = launchSeams.CursorPoint()
	inside = p.X >= a2.x && p.X < a2.x+sheetW && p.Y >= a2.y && p.Y < a2.y+a2.panelH()
	if !inside {
		t.Fatal("point inside the panel counted as outside")
	}
}

func TestDropZoneModuleBarCounts(t *testing.T) {
	dir := t.TempDir()
	z := writeFile(t, dir, "素材.zip", []byte("PK"))
	_, view, _ := dropViewRakko(t, []string{z})
	for _, want := range []string{"投放", "1 个压缩包", "解压", "隔空投送"} {
		if !view.HasText(want) {
			t.Fatalf("archive zone missing %q; texts %v", want, view.Texts())
		}
	}
	folder := filepath.Join(dir, "文件夹")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	txt := writeFile(t, dir, "x.txt", []byte("x"))
	_, view2, _ := dropViewRakko(t, []string{folder, txt})
	for _, want := range []string{"2 项", "打成 zip"} {
		if !view2.HasText(want) {
			t.Fatalf("mixed zone missing %q; texts %v", want, view2.Texts())
		}
	}
}

func TestDropZoneSurvivesReleaseFrame(t *testing.T) {
	// monitorDrag clears a.dragging on release before the drop reaches the
	// next frame; the zone must still build so the drop finds its cell.
	dir := t.TempDir()
	img := writeFile(t, dir, "1.png", testPNGBytes(t))
	a, view, f := dropViewRakko(t, []string{img})
	if got := a.trayFeature().Snap(true); len(got) != 1 {
		t.Fatal("no zone while dragging")
	}
	a.dragging = false // the release's mouse-up, before the drop lands
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if !view.HasText("投放") || !view.HasText("压缩到 1 MB") {
		t.Fatalf("release frame lost the drop zone; texts %v", view.Texts())
	}
	// The cell drop now executes the action, not nothing.
	a.trayFeature().RunDropAction(testDropActions([]string{img})[2], fileDrop(t, img)) // 转 JPEG
	if !slices.Equal(f.formats, []platform.ImageFormat{platform.FormatJPEG}) {
		t.Fatalf("the released action never ran: formats %v", f.formats)
	}
	// Consumed: the zone closes, panel back to the tray page.
	view = newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if view.HasText("投放") {
		t.Fatal("consumed drop kept the zone")
	}
}

func TestDropZoneFitsContentBox(t *testing.T) {
	// The zone is 64 + 6 + 84 = 154 tall and must fit the page's fixed
	// 396 × 174 content box, so a drag never grows or clips the sheet.
	if need := apptray.DropZoneNeedH(); need > contentH {
		t.Fatalf("drop zone needs %d, content box is %d", need, contentH)
	}
	dir := t.TempDir()
	img := writeFile(t, dir, "1.png", testPNGBytes(t))
	a, view, _ := dropViewRakko(t, []string{img})
	a.level = 2
	view.Frame()
	if !view.HasText("放入托盘") || !view.HasText("投放") {
		t.Fatalf("the zone did not draw in the sheet; texts %v", view.Texts())
	}
	if got := a.desiredFrame().Height; got < sheetH {
		t.Fatalf("the sheet's frame is %d tall, want at least %d", got, sheetH)
	}
}

func TestDropZoneHidesReleasePill(t *testing.T) {
	dir := t.TempDir()
	img := writeFile(t, dir, "1.png", testPNGBytes(t))
	a, view, _ := dropViewRakko(t, []string{img})
	if !a.trayFeature().ZoneOn() {
		t.Fatal("zone not up for a file drag")
	}
	for _, txt := range view.Texts() {
		if txt == "松开放入" {
			t.Fatal("the drop capsule overlapped the zone")
		}
	}
	// Without the zone the capsule still shows.
	_, view2, _ := dropViewRakko(t, nil)
	if !view2.HasText("松开放入") {
		t.Fatalf("idle drag lost the capsule; texts %v", view2.Texts())
	}
}

// TestRunDropActionUsesWhatWasShown: the set an action runs on is the set
// the cells were drawn from — even if the drop data would resolve a
// different list (the frozen snapshot is the truth the user saw).
func TestRunDropActionUsesWhatWasShown(t *testing.T) {
	a, f, dir := dropRakko(t)
	png := writeFile(t, dir, "截图.png", testPNGBytes(t))
	png2 := writeFile(t, dir, "图2.png", testPNGBytes(t))
	a.trayFeature().SetZoneFilesForTest([]string{png}, apptray.ClassifyPaths([]string{png}))
	act := apptray.DropActionsForIn(locales.In(""), []string{png}, apptray.ClassifyPaths([]string{png}))[1] // 转成 PDF · 1 页
	if act.ID != "topdf" || act.Target != apptray.ToPDF {
		t.Fatalf("picked %v", act)
	}
	// The drop data carries more files than the zone showed — a board that
	// rewrote under the pointer. The shown set wins.
	a.trayFeature().RunDropAction(act, fileDrop(t, png, png2))
	if len(f.pdfSrcs) != 1 || len(f.pdfSrcs[0]) != 1 {
		t.Fatalf("expected one 1-page PDF job for the shown file, got %v", f.pdfSrcs)
	}
}

// The panel refuses its own drag-out dropped back on itself, clears the
// hover offer on leave, and accepts another app's drop again once the own
// drag has ended.
func TestPanelRejectsOwnDropAndClearsOfferOnLeave(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{
		store: s, dataDir: dir, settings: settings.Default(),
		tab: pageTray, level: 2, visible: true, appNames: map[string]string{},
	}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	center := ui.Point{X: sheetW / 2, Y: sheetH / 2}
	data := transfer.TextData("from the panel")

	a.ownDrag = true
	a.invalidatePanelView()
	view.Frame()
	if !view.DragData(center, data, transfer.Copy) {
		t.Fatal("the panel did not see its own drag offer")
	}
	view.Frame()
	if a.panelOver || a.panelDragOffer.Formats != nil {
		t.Fatalf("own drag left offer state: over=%v formats=%v", a.panelOver, a.panelDragOffer.Formats)
	}
	view.DropData(center, data, transfer.Copy)
	view.Frame()
	if len(a.store.Items) != 0 {
		t.Fatalf("own drop landed back in the store: %v", a.store.Items)
	}

	a.ownDrag = false
	a.invalidatePanelView()
	view.Frame()
	if !view.DragData(center, data, transfer.Copy) {
		t.Fatal("the panel did not see a foreign drag offer")
	}
	view.Frame()
	if !a.panelOver || len(a.panelDragOffer.Formats) == 0 {
		t.Fatalf("foreign drag offer not recorded: over=%v offer=%+v", a.panelOver, a.panelDragOffer)
	}
	view.DragDataOut()
	view.Frame()
	if a.panelOver || a.panelDragOffer.Formats != nil {
		t.Fatalf("drag leave did not clear the offer: over=%v offer=%+v", a.panelOver, a.panelDragOffer)
	}
	view.DropData(center, data, transfer.Copy)
	view.Frame()
	if len(a.store.Items) != 1 {
		t.Fatalf("foreign drop was not accepted: items=%v", a.store.Items)
	}
}

// queuedTrayHost is the production tray Host with the main-thread callback
// handed to the test, so mounted-view tests deliver it on the test goroutine.
type queuedTrayHost struct {
	apptray.Host
	updatePanel func(func())
}

func (h *queuedTrayHost) UpdatePanel(fn func()) { h.updatePanel(fn) }

// folder.png 的扩展名预判先给图片动作；后台 Stat 完成后，已挂载的投放区
// 必须局部换成混合文件动作和数量，随后松手落在新动作上执行打包，而不是旧转换。
func TestDropZoneActionsFollowDelayedClassify(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder.png")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	img := writeFile(t, dir, "real.png", testPNGBytes(t))

	gate := make(chan struct{})
	var gateOnce sync.Once
	statStarted := make(chan struct{}, 1)
	useDropSeams(t, func(s *apptray.Seams) {
		s.Work = func(fn func()) { go fn() }
		s.Stat = func(p string) (os.FileInfo, error) {
			select {
			case statStarted <- struct{}{}:
			default:
			}
			<-gate
			return os.Stat(p)
		}
	})
	applied := make(chan func(), 4)
	t.Cleanup(func() { gateOnce.Do(func() { close(gate) }) })

	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s, dragging: true, visible: true, notchW: 180, notchH: 32}
	f := fakeConverters(t)
	a.fileopsFeature()
	a.trayF = apptray.NewWithSeams(&queuedTrayHost{
		Host:        a,
		updatePanel: func(fn func()) { applied <- fn },
	}, launchSeams.TraySeams())
	a.trayFeature().SetBoardFilesForTest([]string{img, folder})
	select {
	case <-statStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("background classify never started")
	}

	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	view.Frame()
	for _, want := range []string{"2 张图片", "压缩到 1 MB", "合成一个 PDF", "转 JPEG"} {
		if !view.HasText(want) {
			t.Fatalf("initial image drop zone missing %q; texts %v", want, view.Texts())
		}
	}
	if view.HasText("打成 zip") {
		t.Fatalf("mixed action drew before Stat finished; texts %v", view.Texts())
	}

	gateOnce.Do(func() { close(gate) })
	select {
	case fn := <-applied:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("classify completion never reached the main thread")
	}
	view.Frame()
	view.Frame()
	if got := a.trayFeature().DropClass(); got != apptray.ClassMixed {
		t.Fatalf("drop class = %v, want mixed", got)
	}
	for _, want := range []string{"2 项", "打成 zip"} {
		if !view.HasText(want) {
			t.Fatalf("updated mixed drop zone missing %q; texts %v", want, view.Texts())
		}
	}
	for _, gone := range []string{"2 张图片", "压缩到 1 MB", "合成一个 PDF", "转 JPEG"} {
		if view.HasText(gone) {
			t.Fatalf("stale image action %q stayed mounted; texts %v", gone, view.Texts())
		}
	}

	// A release on the refreshed mixed cell packs the shown files.
	rect, ok := view.Find("打成 zip")
	if !ok {
		t.Fatalf("mixed action cell has no bounds; texts %v", view.Texts())
	}
	center := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
	if op := view.DropData(center, fileDrop(t, img, folder), transfer.Copy); op == transfer.None {
		t.Fatal("release on the mixed action cell was not accepted")
	}
	view.Frame()
	if len(f.formats) != 0 || len(f.pdfSrcs) != 0 {
		t.Fatalf("release ran a stale image action: formats=%v pdf=%v", f.formats, f.pdfSrcs)
	}
	if len(a.store.Items) != 1 || filepath.Ext(a.store.Items[0].Path) != ".zip" {
		t.Fatalf("release output = %+v, want one zip", a.store.Items)
	}
	zr, err := zip.OpenReader(a.store.Items[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, e := range zr.File {
		names = append(names, e.Name)
	}
	if !slices.Contains(names, "real.png") || !slices.ContainsFunc(names, func(n string) bool {
		return n == "folder.png" || n == "folder.png/"
	}) {
		t.Fatalf("zip entries = %v, want the shown files", names)
	}
}

// 新拖动在同一 zone 形态下更换路径序列时，数量与动作必须局部跟随；
// 旧拖动迟到的分类结果不能覆盖新拖动的图片动作或计数。
func TestDropZoneMountedActionsFollowNewPathsAndRejectStaleClassify(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder.png")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	img := writeFile(t, dir, "real.png", testPNGBytes(t))

	var workers []func()
	useDropSeams(t, func(s *apptray.Seams) {
		s.Work = func(fn func()) { workers = append(workers, fn) }
		s.Stat = os.Stat
	})
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s, dragging: true, visible: true, notchW: 180, notchH: 32}
	fakeConverters(t)
	a.fileopsFeature()
	a.trayF = apptray.NewWithSeams(&queuedTrayHost{
		Host:        a,
		updatePanel: func(fn func()) { fn() },
	}, launchSeams.TraySeams())
	a.trayFeature().SetBoardFilesForTest([]string{img, folder})

	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	view.Frame()
	if len(workers) != 1 {
		t.Fatalf("first drag queued %d classify workers, want 1", len(workers))
	}
	for _, want := range []string{"2 张图片", "合成一个 PDF"} {
		if !view.HasText(want) {
			t.Fatalf("first drag missing %q; texts %v", want, view.Texts())
		}
	}

	// The next drag session carries one real image while the zone stays up:
	// reset and repopulate the board in one frame so the outer zone mode does
	// not change and the count/actions must refresh locally.
	a.trayFeature().ResetZone()
	a.trayFeature().SetBoardFilesForTest([]string{img})
	if len(workers) != 2 {
		t.Fatalf("second drag queued %d workers total, want 2", len(workers))
	}
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	for _, want := range []string{"1 张图片", "转 JPEG"} {
		if !view.HasText(want) {
			t.Fatalf("same-zone path change left stale content, missing %q; texts %v", want, view.Texts())
		}
	}
	for _, gone := range []string{"2 张图片", "合成一个 PDF", "打成 zip"} {
		if view.HasText(gone) {
			t.Fatalf("same-zone path change kept %q; texts %v", gone, view.Texts())
		}
	}

	// The new drag's classify finishes, then the old drag's late worker
	// completes with mixed: it must not overwrite the new image zone.
	workers[1]()
	workers[0]()
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	if got := a.trayFeature().DropClass(); got != apptray.ClassImages {
		t.Fatalf("stale classify changed the class to %v, want images", got)
	}
	for _, want := range []string{"1 张图片", "转 JPEG"} {
		if !view.HasText(want) {
			t.Fatalf("stale classify removed %q; texts %v", want, view.Texts())
		}
	}
	for _, gone := range []string{"2 张图片", "合成一个 PDF", "打成 zip"} {
		if view.HasText(gone) {
			t.Fatalf("stale classify brought back %q; texts %v", gone, view.Texts())
		}
	}
}
