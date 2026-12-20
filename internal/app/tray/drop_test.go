package tray

// The drop zone's own rules and state: which cells a set of files earns,
// how a release freezes the set the user aimed at, how a slow stat runs off
// the render thread, the thumbnail lane cap, and the otter that catches the
// file. The panel around the zone is the shell's; the shell's tests check
// that it draws these cells.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/photo"
	"rakko/internal/textfit"
	"rakko/locales"
)

func trayPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range img.Pix {
		if i%4 == 3 {
			img.Pix[i] = 255
			continue
		}
		img.Pix[i] = []byte{70, 120, 190}[i%4]
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func trayWrite(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// trayActions is the cell table for paths, classified the way the zone
// classifies them.
func trayActions(paths []string) []DropAction {
	return DropActionsForIn(locales.In(""), paths, ClassifyPaths(paths))
}

// withShare is the cell list a platform's rules produce: AirDrop appends its
// cell on the Mac and is absent on Windows.
func withShare(ids ...string) []string {
	if AirDrop {
		ids = append(ids, "airdrop")
	}
	return ids
}

func actionIDs(acts []DropAction) []string {
	out := make([]string, len(acts))
	for i, a := range acts {
		out[i] = a.ID
	}
	return out
}

func TestDropActionsImageRules(t *testing.T) {
	dir := t.TempDir()
	png := trayWrite(t, dir, "截图.png", trayPNG(t))

	one := trayActions([]string{png})
	if got := actionIDs(one); !slices.Equal(got, withShare("fit1m", "topdf", "tojpeg")) {
		t.Fatalf("one image got %v", got)
	}
	if one[1].Label != "转成 PDF" || one[1].Target != ToPDF {
		t.Fatalf("single image's PDF cell = %q target %v", one[1].Label, one[1].Target)
	}

	png2 := trayWrite(t, dir, "b.png", trayPNG(t))
	two := trayActions([]string{png, png2})
	if two[1].Label != "合成一个 PDF" || two[1].Target != ToMergedPDF {
		t.Fatalf("multi-image PDF cell = %q target %v", two[1].Label, two[1].Target)
	}
}

func TestDropActionsAllJPEGSwapsToPNG(t *testing.T) {
	dir := t.TempDir()
	a := trayWrite(t, dir, "a.jpg", []byte("jpeg"))
	b := trayWrite(t, dir, "b.jpeg", []byte("jpeg"))
	acts := trayActions([]string{a, b})
	if got := actionIDs(acts); !slices.Equal(got, withShare("fit1m", "topdf", "topng")) {
		t.Fatalf("all-JPEG got %v", got)
	}
	// A PNG among JPEGs keeps 转 JPEG — the swap is all-or-nothing.
	c := trayWrite(t, dir, "c.png", trayPNG(t))
	mixed := trayActions([]string{a, c})
	if !slices.Contains(actionIDs(mixed), "tojpeg") {
		t.Fatalf("jpeg+png got %v, want tojpeg", actionIDs(mixed))
	}
}

func TestDropActionsPDFRules(t *testing.T) {
	dir := t.TempDir()
	pdf := trayWrite(t, dir, "报告.pdf", []byte("%PDF-1.4"))
	acts := trayActions([]string{pdf})
	if got := actionIDs(acts); !slices.Equal(got, withShare("toword", "topng", "zip")) {
		t.Fatalf("pdf got %v", got)
	}
	if acts[0].Target != ToWord || acts[1].Target != ToPNG {
		t.Fatalf("pdf targets = %v, %v", acts[0].Target, acts[1].Target)
	}
}

func TestDropActionsArchiveAndMixed(t *testing.T) {
	dir := t.TempDir()
	z := trayWrite(t, dir, "素材.zip", []byte("PK"))
	r := trayWrite(t, dir, "备份.tar.gz", []byte("x"))
	if got := actionIDs(trayActions([]string{z, r})); !slices.Equal(got, withShare("extract")) {
		t.Fatalf("archives got %v", got)
	}
	folder := filepath.Join(dir, "文件夹")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	txt := trayWrite(t, dir, "备忘.txt", []byte("x"))
	if got := actionIDs(trayActions([]string{folder, txt})); !slices.Equal(got, withShare("zip")) {
		t.Fatalf("folder+file got %v", got)
	}
	// Folder named like an archive is still a folder, not an archive.
	zipDir := filepath.Join(dir, "形如.zip")
	if err := os.Mkdir(zipDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := actionIDs(trayActions([]string{zipDir})); !slices.Equal(got, withShare("zip")) {
		t.Fatalf("folder ending .zip got %v", got)
	}
	// Image mixed with a plain file is a mixed drop: zip + airdrop only.
	img := trayWrite(t, dir, "img.png", trayPNG(t))
	if got := actionIDs(trayActions([]string{img, txt})); !slices.Equal(got, withShare("zip")) {
		t.Fatalf("image+text got %v", got)
	}
	// An unreadable path counts as mixed.
	gone := filepath.Join(dir, "不存在.jpg")
	if got := actionIDs(trayActions([]string{img, gone})); !slices.Equal(got, withShare("zip")) {
		t.Fatalf("missing file got %v", got)
	}
}

func TestDropCountText(t *testing.T) {
	dir := t.TempDir()
	png := trayWrite(t, dir, "a.png", trayPNG(t))
	jpg := trayWrite(t, dir, "b.jpg", []byte("x"))
	pdf := trayWrite(t, dir, "c.pdf", []byte("x"))
	z := trayWrite(t, dir, "d.zip", []byte("x"))
	txt := trayWrite(t, dir, "e.txt", []byte("x"))
	cases := []struct {
		paths []string
		want  string
	}{
		{[]string{png, jpg}, "2 张图片"},
		{[]string{png}, "1 张图片"},
		{[]string{pdf}, "1 个 PDF"},
		{[]string{z}, "1 个压缩包"},
		{[]string{txt}, "1 项"},
		{[]string{png, txt}, "2 项"},
		{nil, ""},
	}
	for i, tc := range cases {
		if got := DropCountTextIn(locales.In(""), len(tc.paths), ClassifyPaths(tc.paths)); got != tc.want {
			t.Fatalf("case %d: dropCountText = %q, want %q", i, got, tc.want)
		}
	}
}

func TestDropActionSubtitlesMatchBehavior(t *testing.T) {
	dir := t.TempDir()
	one := trayWrite(t, dir, "solo.png", trayPNG(t))
	more := trayWrite(t, dir, "extra.png", trayPNG(t))
	single := trayActions([]string{one})
	if single[1].ID != "topdf" || single[1].Sub != "1 页" || single[1].Target != ToPDF {
		t.Fatalf("single image pdf cell = %+v", single[1])
	}
	double := trayActions([]string{one, more})
	if double[1].Target != ToMergedPDF {
		t.Fatalf("multi image pdf cell = %+v", double[1])
	}
}

// dropFeature builds a feature over a fixture host with the drag session
// on and the given seams.
func dropFeature(t *testing.T, edit func(*fixtureHost, *Seams)) (*Feature, *fixtureHost) {
	t.Helper()
	h := newFixtureHost()
	h.dragging = true
	s := DefaultSeams()
	s.Work = func(fn func()) { fn() }
	s.Dispatch = func(fn func()) { fn() }
	if edit != nil {
		edit(h, &s)
	}
	return NewWithSeams(h, s), h
}

// stagedFeature is dropFeature with the pasteboard stubbed: DragFiles and
// DragFilesChange answer the box, so a test drives Snap without a system
// drag.
func stagedFeature(t *testing.T, files *[]string, count *int64, reads *int) (*Feature, *fixtureHost) {
	t.Helper()
	h := newFixtureHost()
	h.dragging = true
	h.hasWindow = true
	h.windowH = 400
	*count = 7
	s := DefaultSeams()
	s.CursorPoint = func() mygo.Point { return mygo.Point{X: 100, Y: 100} }
	s.DragFiles = func() []string { *reads++; return *files }
	s.DragFilesChange = func() int64 { return *count }
	s.Work = func(fn func()) { fn() }
	s.Dispatch = func(fn func()) { fn() }
	return NewWithSeams(h, s), h
}

func TestDropZoneHoldExpires(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	f.Snap(true)
	h.dragging = false
	// Within grace the zone serves; past it the drag is over.
	if len(f.Snap(true)) != 1 {
		t.Fatal("grace dropped the session")
	}
	f.drop.until = time.Now().Add(-time.Second)
	if got := f.Snap(true); got != nil {
		t.Fatalf("expired grace still answered %v", got)
	}
	// A new drag serial never inherits the previous session's files.
	h.dragging = true
	f.drop.count = 7 // same board count: cache hit
	if got := f.Snap(true); len(got) != 1 {
		t.Fatal("new drag lost the files")
	}
}

func TestDropZoneBoardReadsOncePerChange(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, _ := stagedFeature(t, &files, &count, &reads)
	f.Snap(true)
	for range 5 {
		f.Snap(true)
	}
	if reads != 1 {
		t.Fatalf("unchanged board read %d times in 6 frames", reads)
	}
	// A bump with files already loaded is the release's board rewrite: the
	// zone freezes its picture instead of re-reading.
	count++
	f.Snap(true)
	f.Snap(true)
	if reads != 1 {
		t.Fatalf("the release's rewrite re-read the board %d times", reads)
	}
	if !f.drop.frozen {
		t.Fatal("the loaded zone did not freeze on the board bump")
	}
}

// TestDropZoneFreezesAtReleaseCountBump: the release bumps the drag
// pasteboard's changeCount while the monitor still reports the drag
// running. The frame between them must serve the cells the user aimed at,
// not the board's rewritten content (PhaseDrop: a bump mid-drag read and
// reclassified the board, so a drop aimed at 「转成 PDF · 1 页」 could run
// as 「合成一个 PDF」 or vanish entirely).
func TestDropZoneFreezesAtReleaseCountBump(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	img2 := trayWrite(t, dir, "2.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, _ := stagedFeature(t, &files, &count, &reads)

	// Drag hovers with one image: the zone serves the single-image cells.
	f.Snap(true)
	if len(f.drop.files) != 1 {
		t.Fatal("no zone while dragging")
	}
	// Release rewrites the board before the flag falls: the source now
	// reports a different, larger set.
	count++
	files = []string{img, img2}
	if got := f.Snap(true); len(got) != 1 || got[0] != img {
		t.Fatalf("the release frame re-read the board: %v", got)
	}
	if len(f.drop.files) != 1 {
		t.Fatalf("the served set changed under the pointer: %v", f.drop.files)
	}
}

// TestDropZoneFrozenSurvivesNewDragSerial: a new drag that starts while a
// release is still pending must not reset the zone and drop the pending
// drop — the frozen snapshot outlives the serial change until consumed or
// expired.
func TestDropZoneFrozenSurvivesNewDragSerial(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	f.Snap(true)
	// The release fell: grace serves the old session…
	h.dragging = false
	f.Snap(true)
	if !f.drop.frozen {
		t.Fatal("the release did not freeze the zone")
	}
	// …and stays even after a new drag bumps the serial.
	h.dragging = true
	h.dragSerial++
	if got := f.Snap(true); len(got) != 1 || got[0] != img {
		t.Fatalf("a new drag's serial discarded the pending drop's zone: %v", got)
	}
}

// TestDropZoneFrozenStopsBoardReads: once frozen the zone must not touch
// the pasteboard at all — no reclassification, no new file list.
func TestDropZoneFrozenStopsBoardReads(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	f.Snap(true)
	before := reads
	h.dragging = false
	for range 4 {
		if got := f.Snap(true); len(got) != 1 {
			t.Fatalf("frozen zone stopped answering mid-grace: %v", got)
		}
	}
	if reads != before {
		t.Fatalf("the frozen zone re-read the board %d times", reads-before)
	}
}

// TestDropZoneMidDragBoardChangeIgnored: while files are already loaded,
// a changeCount bump mid-drag is the release rewriting the board — the
// zone's picture must not follow it.
func TestDropZoneMidDragBoardChangeIgnored(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, _ := stagedFeature(t, &files, &count, &reads)
	f.Snap(true)
	count++ // board rewrite while still dragging: freeze, don't re-read
	if got := f.Snap(true); len(got) != 1 {
		t.Fatalf("frozen zone lost the files: %v", got)
	}
	if reads != 1 {
		t.Fatalf("frozen zone re-read the board: %d reads", reads)
	}
	if !f.drop.frozen {
		t.Fatal("a loaded zone did not freeze on the count bump")
	}
}

// TestDropThumbCapAndStaleWriteBack: decodes for dropped-in paths respect
// the shared concurrency cap, and a path that leaves the stack mid-decode
// never lands its bitmap in the cache.
func TestDropThumbCapAndStaleWriteBack(t *testing.T) {
	dir := t.TempDir()
	pngPath := trayWrite(t, dir, "1.png", trayPNG(t))
	var pending []func()
	f, _ := dropFeature(t, func(h *fixtureHost, s *Seams) {
		h.hasWindow = true
		h.windowH = 400
		s.Work = func(fn func()) { pending = append(pending, fn) }
		h.dispatch = func(fn func()) { fn() }
	})

	// Two lanes, three paths: the third must wait for a slot.
	extra := []string{trayWrite(t, dir, "2.png", trayPNG(t)), trayWrite(t, dir, "3.png", trayPNG(t))}
	paths := append([]string{pngPath}, extra...)
	f.dropThumbs(paths)
	if len(pending) != photo.MaxConcurrentThumbs {
		t.Fatalf("started %d decodes, cap is %d", len(pending), photo.MaxConcurrentThumbs)
	}
	if f.dropThumbBusy[extra[1]] != 0 {
		t.Fatal("a third decode started while both lanes were full")
	}

	// The first path's decode finishes while the path is still wanted.
	pending[0]()
	if f.dropThumbCache[pngPath] == nil {
		t.Fatal("decode finished but never cached")
	}
	pending = pending[1:]

	// Mid-decode, the second path leaves the stack: finish must not write.
	f.dropThumbs([]string{pngPath, extra[1]}) // extra[0] evicted from busy
	pending[0]()
	if _, ok := f.dropThumbCache[extra[0]]; ok {
		t.Fatal("a decode wrote back for a path no longer dragged")
	}
	pending = pending[1:]

	// The freed slot lets the deferred third path start on the next frame.
	f.dropThumbs([]string{pngPath, extra[1]})
	if len(pending) != 1 || f.dropThumbBusy[extra[1]] == 0 {
		t.Fatalf("deferred path did not start: pending %d", len(pending))
	}
}

func TestDropZoneClassifyDoesNotBlockRenderThread(t *testing.T) {
	dir := t.TempDir()
	// Folder ending with .png: extension alone guesses image, real stat says mixed.
	dirAsPng := filepath.Join(dir, "folder.png")
	if err := os.Mkdir(dirAsPng, 0o755); err != nil {
		t.Fatal(err)
	}
	realImg := trayWrite(t, dir, "real.png", trayPNG(t))

	gate := make(chan struct{})
	statStarted := make(chan struct{}, 1)
	var closeGateOnce sync.Once
	updated := make(chan struct{}, 1)
	h := newFixtureHost()
	h.dragging = true
	h.hasWindow = true
	h.windowH = 400
	s := DefaultSeams()
	s.CursorPoint = func() mygo.Point { return mygo.Point{X: 100, Y: 100} }
	s.DragFiles = func() []string { return []string{realImg, dirAsPng} }
	s.DragFilesChange = func() int64 { return 7 }
	s.Work = func(fn func()) { go fn() }
	h.dispatch = func(fn func()) {
		fn()
		select {
		case updated <- struct{}{}:
		default:
		}
	}
	s.Stat = func(p string) (os.FileInfo, error) {
		select {
		case statStarted <- struct{}{}:
		default:
		}
		<-gate
		return os.Stat(p)
	}
	t.Cleanup(func() { closeGateOnce.Do(func() { close(gate) }) })
	f := NewWithSeams(h, s)

	// The render frame calls Snap while Stat is blocked on slow SMB I/O:
	// must return immediately with the conservative extension fallback.
	doneRender := make(chan []string, 1)
	go func() { doneRender <- f.Snap(true) }()
	select {
	case got := <-doneRender:
		if len(got) != 2 {
			t.Fatalf("Snap returned %v", got)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("Snap blocked the render thread waiting on slow os.Stat")
	}
	if f.drop.class != ClassImages {
		t.Fatalf("while stat pending expected extension fallback ClassImages, got %v", f.drop.class)
	}

	select {
	case <-statStarted:
	case <-time.After(time.Second):
		t.Fatal("background classify never started")
	}

	// Unblock slow stat: the background worker updates the classification.
	closeGateOnce.Do(func() { close(gate) })
	select {
	case <-updated:
	case <-time.After(time.Second):
		t.Fatal("background classify never called the update callback")
	}
	if f.drop.class != ClassMixed {
		t.Fatalf("after stat completed expected ClassMixed, got %v", f.drop.class)
	}
}

func TestDropZoneStaleClassifyAfterResetDoesNotOverwriteNewDrag(t *testing.T) {
	dir := t.TempDir()
	// A folder ending in .png guesses ClassImages by extension, resolves to
	// ClassMixed after stat.
	dirAsPng := filepath.Join(dir, "folder.png")
	if err := os.Mkdir(dirAsPng, 0o755); err != nil {
		t.Fatal(err)
	}
	realImg := trayWrite(t, dir, "real.png", trayPNG(t))

	runCase := func(t *testing.T, reset bool) {
		t.Helper()
		var workers []func()
		curFiles := []string{dirAsPng}
		h := newFixtureHost()
		h.dragging = true
		h.hasWindow = true
		h.windowH = 400
		s := DefaultSeams()
		s.CursorPoint = func() mygo.Point { return mygo.Point{X: 100, Y: 100} }
		s.DragFiles = func() []string { return curFiles }
		s.DragFilesChange = func() int64 { return 7 }
		s.Work = func(fn func()) { workers = append(workers, fn) }
		h.dispatch = func(fn func()) { fn() }
		f := NewWithSeams(h, s)

		// Drag 1 starts while the panel is open, queuing slow stat worker[0].
		h.dragSerial = 1
		f.Snap(true)
		if len(workers) != 1 {
			t.Fatalf("expected 1 queued worker for drag 1, got %d", len(workers))
		}
		if f.drop.class != ClassImages {
			t.Fatalf("drag 1 initial extension fallback = %v, want ClassImages", f.drop.class)
		}

		if reset {
			// Closing the panel resets the zone while drag 1's worker is
			// still pending.
			h.dragging = false
			f.ResetZone()
		} else {
			// Completing the drop resets the zone on the done path.
			h.dragging = false
			f.drop.done = true
			f.Snap(false)
		}

		// Drag 2 starts with a real PNG; workers[1] completes with
		// ClassImages.
		curFiles = []string{realImg}
		h.dragSerial = 2
		h.dragging = true
		f.Snap(true)
		if len(workers) != 2 {
			t.Fatalf("expected 2 queued workers total, got %d", len(workers))
		}
		workers[1]()
		if f.drop.class != ClassImages {
			t.Fatalf("drag 2 classification = %v, want ClassImages", f.drop.class)
		}

		// Drag 1's stale stat worker finishes late: must NOT overwrite drag
		// 2's ClassImages.
		workers[0]()
		if f.drop.class != ClassImages {
			t.Fatalf("stale drag 1 worker overwrote drag 2 class to %v, want ClassImages", f.drop.class)
		}
	}

	t.Run("after-drop-done-reset", func(t *testing.T) { runCase(t, false) })
	t.Run("after-panel-close-reset", func(t *testing.T) { runCase(t, true) })
}

// --- the otter in the row ---

// redOtter is a solid-red 491 × 640 picture — the pet artwork's own size —
// so the row's pixels say where it sits.
func redOtter() *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 491, 640))
	red := color.RGBA{210, 60, 40, 255}
	for y := 0; y < 640; y++ {
		for x := 0; x < 491; x++ {
			img.SetRGBA(x, y, red)
		}
	}
	return ui.NewBitmap(img)
}

func otterRowFeature(t *testing.T, art *ui.Bitmap) *Feature {
	t.Helper()
	f, _ := dropFeature(t, func(h *fixtureHost, s *Seams) { h.otter = art })
	return f
}

func drawTrayRow(t *testing.T, f *Feature, paths []string) *image.RGBA {
	t.Helper()
	view := ui.NewTester(func(c *ui.Context) { f.dropTrayCell(c, paths) }, 416, dropTrayH)
	return view.Image()
}

func redPixels(img *image.RGBA, x0, x1, y0, y1 int) int {
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r>>8 > 150 && g>>8 < 110 && b>>8 < 110 {
				n++
			}
		}
	}
	return n
}

func TestDropOtterPeeksUnderTheEdge(t *testing.T) {
	f := otterRowFeature(t, redOtter())
	img := drawTrayRow(t, f, nil)
	slotX := 416 - dropOtterSlot
	if n := redPixels(img, slotX+4, 416-dropOtterMargin-4, 0, dropTrayH-40); n != 0 {
		t.Fatalf("%d red pixels above the peek line: the otter stood up without a drag over it", n)
	}
	if n := redPixels(img, slotX+4, 416-dropOtterMargin-4, dropTrayH-26, dropTrayH-2); n == 0 {
		t.Fatal("no otter head under the row's edge")
	}
	if n := redPixels(img, 0, slotX, 0, dropTrayH); n != 0 {
		t.Fatalf("%d red pixels left of the otter's slot", n)
	}
}

func TestDropOtterWithoutArt(t *testing.T) {
	f := otterRowFeature(t, nil)
	if f.dropOtterBase() != nil {
		t.Fatal("no artwork, yet an otter")
	}
	img := drawTrayRow(t, f, nil)
	if n := redPixels(img, 0, 416, 0, dropTrayH); n != 0 {
		t.Fatalf("%d red pixels without the artwork", n)
	}
}

func TestDropOtterPosesAndPlaces(t *testing.T) {
	f := otterRowFeature(t, redOtter())
	if got := f.dropOtterPose(false); got != OtterWait {
		t.Fatalf("waiting pose = %v", got)
	}
	if got := f.dropOtterPose(true); got != OtterReady {
		t.Fatalf("hovering pose = %v", got)
	}
	if got := f.dropOtterAt(time.Now(), false); got != dropOtterPeek {
		t.Fatalf("waiting bottom = %v, want %v", got, dropOtterPeek)
	}
	if got := f.dropOtterAt(time.Now(), true); got != dropOtterUp {
		t.Fatalf("hovering bottom = %v, want %v", got, dropOtterUp)
	}
	f.catchDrop(416/2, dropTrayH/2)
	if got := f.dropOtterPose(false); got != OtterCaught {
		t.Fatalf("caught pose = %v", got)
	}
	if got := f.dropOtterAt(time.Now(), false); got != dropOtterUp {
		t.Fatalf("holding bottom = %v, want %v", got, dropOtterUp)
	}
	_, h := f.dropOtterBox()
	if got := f.dropOtterAt(time.Now().Add(dropCatchFly+dropCatchHold), false); got != -h-2 {
		t.Fatalf("retracting bottom = %v, want %v", got, -h-2)
	}
}

func TestDropCatchKeepsTheReleasePoint(t *testing.T) {
	f := otterRowFeature(t, redOtter())
	f.catchDrop(180, 30)
	if f.drop.catchX != 180 || f.drop.catchY != 30 {
		t.Fatalf("release point = (%d, %d), want (180, 30)", f.drop.catchX, f.drop.catchY)
	}
	f.drop.catchAt = time.Time{}
	f.catchDrop(0, 0)
	if f.drop.catchX >= 0 || f.drop.catchY >= 0 {
		t.Fatalf("no pointer, yet a point: (%d, %d)", f.drop.catchX, f.drop.catchY)
	}
}

func TestDropZoneHoldsThroughTheCatch(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	h.otter = redOtter()
	if got := f.Snap(true); len(got) != 1 {
		t.Fatal("no zone while dragging")
	}
	// The release: the drop landed on the row, the drag flag fell.
	h.dragging = false
	f.drop.done = true
	f.catchDrop(120, 30)
	if got := f.Snap(true); len(got) != 1 {
		t.Fatal("the catch dropped the zone before the otter held the file")
	}
	f.drop.catchAt = time.Now().Add(-dropCatchFor - time.Millisecond)
	if got := f.Snap(true); got != nil {
		t.Fatalf("the zone outlived the retract: %v", got)
	}
	if !f.drop.catchAt.IsZero() {
		t.Fatal("the finished catch stayed in the state")
	}
}

func TestDropCatchYieldsToANewDrag(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	h.otter = redOtter()
	f.Snap(true)
	h.dragging = false
	f.drop.done = true
	f.catchDrop(120, 30)
	// A fresh drag, still loading its own files.
	f.drop.serial++
	h.dragging = true
	if got := f.Snap(true); len(got) != 1 || got[0] != img {
		t.Fatalf("the new drag's files = %v", got)
	}
	if !f.drop.catchAt.IsZero() {
		t.Fatal("the old catch held on under a new drag")
	}
}

// TestDropOtterSlotKeepsTheRowTextWhole: the room the otter keeps clear on
// the right must not cut or wrap the row's title and hint, in either
// language.
func TestDropOtterSlotKeepsTheRowTextWhole(t *testing.T) {
	for _, tag := range []string{"en", "zh-Hans"} {
		t.Run(tag, func(t *testing.T) {
			f := otterRowFeature(t, redOtter())
			old := textfit.Issue
			var notes []string
			textfit.Issue = func(s string) { notes = append(notes, s) }
			t.Cleanup(func() { textfit.Issue = old })
			drain := func() []string { out := notes; notes = nil; return out }
			view := ui.NewTester(func(c *ui.Context) { f.dropTrayCell(c, nil) }, 416, dropTrayH)
			view.SetLocale(tag)
			// The row is the tester's root here: its first frame lays it out
			// before the window's width reaches it, and measures text in
			// boxes the app never draws. The frames after it are the ones a
			// release draws.
			view.Frame()
			drain()
			view.Frame()
			if notes := drain(); len(notes) != 0 {
				t.Fatalf("the otter's slot cut the row: %v", notes)
			}
		})
	}
}

// A new drag session never inherits the previous one's files or
// classification, even when the board's changeCount coincides.
func TestNewDragDropsTheLastSessionsCache(t *testing.T) {
	dir := t.TempDir()
	img := trayWrite(t, dir, "1.png", trayPNG(t))
	zip1 := trayWrite(t, dir, "2.zip", []byte("PK"))
	files, count, reads := []string{img}, int64(7), 0
	f, h := stagedFeature(t, &files, &count, &reads)
	if got := f.Snap(true); len(got) != 1 || f.drop.class != ClassImages {
		t.Fatalf("first drag: files %v class %v", got, f.drop.class)
	}
	h.dragSerial = 9 // the monitor saw a new drag session
	files = []string{zip1}
	got := f.Snap(true)
	if reads != 2 {
		t.Fatalf("a new drag reused the cached board read (reads=%d)", reads)
	}
	if len(got) != 1 || got[0] != zip1 || f.drop.class != ClassArchives {
		t.Fatalf("the new drag inherited the old session: files %v class %v", got, f.drop.class)
	}
}

// A new drag session cancels the previous session's edge-open grace too:
// the 120 ms wait only belongs to the drag that armed it.
func TestNewDragCancelsTheHoverWait(t *testing.T) {
	f, _ := dropFeature(t, nil)
	f.SetHoverWaitUntilForTest(time.Now().Add(time.Second))
	f.ResetHoverOffer(12)
	if !f.HoverWaitUntil().IsZero() {
		t.Fatalf("the new session kept the old wait until %v", f.HoverWaitUntil())
	}
}
