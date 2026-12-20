//go:build darwin

package shell

// Mounted-view tests for the thumbnail cache: tiles and clipboard rows
// re-read their own thumbnail when a decode lands, is discarded or is
// invalidated, and the waiting third image starts once a slot frees.

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// thumbCall is one gated decode inside a test; finish releases it.
type thumbCall struct {
	path    string
	release chan struct{}
	once    sync.Once
}

func (c *thumbCall) finish() { c.once.Do(func() { close(c.release) }) }

type thumbFixture struct {
	mu      sync.Mutex
	colors  map[string]color.RGBA
	calls   chan *thumbCall
	tracked []*thumbCall
}

func newThumbFixture(t *testing.T) *thumbFixture {
	t.Helper()
	f := &thumbFixture{
		colors: map[string]color.RGBA{},
		calls:  make(chan *thumbCall, 32),
	}
	t.Cleanup(func() {
		f.mu.Lock()
		tracked := append([]*thumbCall(nil), f.tracked...)
		f.mu.Unlock()
		for _, c := range tracked {
			c.finish()
		}
	})
	return f
}

func (f *thumbFixture) setColor(path string, c color.RGBA) {
	f.mu.Lock()
	f.colors[filepath.Base(path)] = c
	f.mu.Unlock()
}

func (f *thumbFixture) next(t *testing.T) *thumbCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("thumbnail decode did not start")
		return nil
	}
}

func (f *thumbFixture) seams() appfileops.Seams {
	s := appfileops.DefaultSeams()
	s.FileIcon = func(string, int) []byte { return nil }
	s.Thumbnail = func(path string, _ int) (*image.RGBA, error) {
		c := &thumbCall{path: filepath.Base(path), release: make(chan struct{})}
		f.mu.Lock()
		f.tracked = append(f.tracked, c)
		f.mu.Unlock()
		f.calls <- c
		<-c.release
		f.mu.Lock()
		col := f.colors[filepath.Base(path)]
		f.mu.Unlock()
		return solidThumb(col), nil
	}
	return s
}

// queuedFileopsHost is the production fileops Host with a controllable
// window answer and main-thread queue, so the mounted-view test delivers
// thumbnail completion on its own goroutine.
type queuedFileopsHost struct {
	appfileops.Host
	updatePanel func(func())
}

func (h *queuedFileopsHost) HasWindow() bool       { return true }
func (h *queuedFileopsHost) UpdatePanel(fn func()) { h.updatePanel(fn) }

func solidThumb(c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func runThumbUpdate(t *testing.T, applied <-chan func()) {
	t.Helper()
	select {
	case fn := <-applied:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("thumbnail completion never reached the main thread")
	}
}

func nearColor(got, want color.RGBA) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a) - int(b)
		}
		return int(b) - int(a)
	}
	return d(got.R, want.R) <= 10 && d(got.G, want.G) <= 10 && d(got.B, want.B) <= 10
}

func countThumbColor(img *image.RGBA, r ui.Rect, want color.RGBA) int {
	x0 := max(0, int(r.X))
	y0 := max(0, int(r.Y))
	x1 := min(img.Bounds().Max.X, int(r.X+r.W+0.999))
	y1 := min(img.Bounds().Max.Y, int(r.Y+r.H+0.999))
	n := 0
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

func countImageColor(img *image.RGBA, want color.RGBA) int {
	return countThumbColor(img, ui.Rect{X: 0, Y: 0, W: float32(img.Bounds().Dx()), H: float32(img.Bounds().Dy())}, want)
}

func tileRect(t *testing.T, view *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := view.Find(name)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("tile %q has no bounds; texts %v", name, view.Texts())
	}
	return r
}

func TestTrayTilesFollowAsyncThumbnailsAndContinueWaiting(t *testing.T) {
	fx := newThumbFixture(t)
	dir := t.TempDir()
	names := []string{"one.tiff", "two.tiff", "three.tiff"}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = filepath.Join(dir, name)
		if err := os.WriteFile(paths[i], []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	colors := map[string]color.RGBA{
		"one.tiff":   {R: 240, G: 20, B: 210, A: 255},
		"two.tiff":   {R: 20, G: 230, B: 60, A: 255},
		"three.tiff": {R: 20, G: 220, B: 240, A: 255},
	}
	for name, c := range colors {
		fx.setColor(name, c)
	}

	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.AddFiles(paths); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, it := range s.Items {
		ids[filepath.Base(it.Path)] = it.ID
	}
	applied := make(chan func(), 16)
	a := &rakko{
		store: s, dataDir: t.TempDir(), settings: settings.Default(),
		appNames: map[string]string{}, visible: true,
	}
	a.fileops = appfileops.NewWithSeams(&queuedFileopsHost{
		Host: a, updatePanel: func(fn func()) { applied <- fn },
	}, fx.seams())
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()

	// Only two decoders start; the third waits for a slot.
	c1, c2 := fx.next(t), fx.next(t)
	started := map[string]*thumbCall{c1.path: c1, c2.path: c2}
	if c1.path == c2.path {
		t.Fatalf("same path decoded twice: %s", c1.path)
	}
	if active, pending, _ := a.fileopsFeature().ThumbStateForTest(); active != 2 || len(pending) != 2 {
		t.Fatalf("initial thumbnail state: active=%d pending=%v, want cap 2", active, pending)
	}
	waiting := ""
	for _, name := range names {
		if _, ok := started[name]; !ok {
			waiting = name
		}
	}
	if waiting == "" {
		t.Fatal("no waiting image found")
	}
	if pending := func() map[string]bool {
		_, p, _ := a.fileopsFeature().ThumbStateForTest()
		return p
	}(); pending[ids[waiting]] {
		t.Fatalf("waiting item %s was marked pending", waiting)
	}
	for name, col := range colors {
		if n := countThumbColor(view.Image(), tileRect(t, view, name), col); n != 0 {
			t.Fatalf("tile %s showed %d thumbnail pixels before its decode landed", name, n)
		}
	}

	// First decode lands: its mounted tile shows the picture, the waiting
	// tile gets the freed slot, and no unchanged tile is rebuilt.
	first := c1
	beforeLand := len(view.Remakes())
	first.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	remade := 0
	for _, r := range view.Remakes()[beforeLand:] {
		if r.Remade() {
			remade++
		}
	}
	if remade != 1 {
		t.Fatalf("one thumbnail completion remade %d mounted DynamicOns, want only the completed tile", remade)
	}
	if n := countThumbColor(view.Image(), tileRect(t, view, first.path), colors[first.path]); n == 0 {
		t.Fatalf("completed tile %s never drew its thumbnail", first.path)
	}
	c3 := fx.next(t)
	if c3.path != waiting {
		t.Fatalf("freed slot started %s, want waiting %s", c3.path, waiting)
	}

	// Remaining two decodes land; all three tiles show their own picture.
	for _, c := range []*thumbCall{c2, c3} {
		c.finish()
		runThumbUpdate(t, applied)
		view.Frame()
	}
	view.Frame()
	view.Frame()
	for _, name := range names {
		if n := countThumbColor(view.Image(), tileRect(t, view, name), colors[name]); n < 300 {
			t.Fatalf("tile %s has %d thumbnail pixels, want its decoded picture", name, n)
		}
		if a.fileopsFeature().ThumbnailForTest(ids[name]) == nil {
			t.Fatalf("tile %s has no cached thumbnail", name)
		}
	}
	if active, pending, _ := a.fileopsFeature().ThumbStateForTest(); active != 0 || len(pending) != 0 {
		t.Fatalf("thumbnail work left running: active=%d pending=%v", active, pending)
	}

	// Invalidation clears the mounted tile; a decode discarded while in
	// flight is not cached and starts a fresh one.
	reload := "one.tiff"
	reloadID := ids[reload]
	newColor := color.RGBA{R: 250, G: 220, B: 20, A: 255}
	fx.setColor(reload, newColor)
	a.fileopsFeature().InvalidateThumbnail(reloadID)
	view.Frame()
	r1 := fx.next(t)
	if r1.path != reload {
		t.Fatalf("invalidation started %s, want %s", r1.path, reload)
	}
	if n := countThumbColor(view.Image(), tileRect(t, view, reload), colors[reload]); n != 0 {
		t.Fatalf("invalidated tile kept %d old thumbnail pixels", n)
	}
	a.fileopsFeature().InvalidateThumbnail(reloadID) // discard r1
	view.Frame()
	if active, pending, _ := a.fileopsFeature().ThumbStateForTest(); active != 1 || len(pending) != 1 {
		t.Fatalf("second invalidation duplicated the pending decode: active=%d pending=%v", active, pending)
	}
	r1.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	if got := a.fileopsFeature().ThumbnailForTest(reloadID); got != nil {
		t.Fatal("discarded decode wrote a thumbnail back")
	}
	r2 := fx.next(t)
	if r2.path != reload {
		t.Fatalf("discard did not restart %s, got %s", reload, r2.path)
	}
	r2.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	if a.fileopsFeature().ThumbnailForTest(reloadID) == nil {
		t.Fatal("reloaded decode did not cache the thumbnail")
	}
	if n := countThumbColor(view.Image(), tileRect(t, view, reload), newColor); n < 300 {
		t.Fatalf("reloaded tile has %d new pixels, want the new picture", n)
	}

	// Removing the item while its decode is in flight must neither write a
	// thumbnail back nor restart decodes from the still-mounted stale row.
	gone := "three.tiff"
	goneID := ids[gone]
	a.fileopsFeature().InvalidateThumbnail(goneID)
	view.Frame()
	d1 := fx.next(t)
	if d1.path != gone {
		t.Fatalf("delete setup started %s, want %s", d1.path, gone)
	}
	if err := a.store.Remove(goneID); err != nil {
		t.Fatal(err)
	}
	d1.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	view.Frame()
	if got := a.fileopsFeature().ThumbnailForTest(goneID); got != nil {
		t.Fatal("deleted item's thumbnail was cached")
	}
	if active, pending, _ := a.fileopsFeature().ThumbStateForTest(); active != 0 || len(pending) != 0 {
		t.Fatalf("deleted stale row kept decoding: active=%d pending=%v", active, pending)
	}
}

func TestClipboardRowFollowsAsyncThumbnailAndReload(t *testing.T) {
	fx := newThumbFixture(t)
	cyan := color.RGBA{R: 20, G: 230, B: 240, A: 255}
	yellow := color.RGBA{R: 250, G: 210, B: 20, A: 255}

	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.AddClipImage(testPNG(t), ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddClipText("clipboard-marker", "com.example.Source"); err != nil {
		t.Fatal(err)
	}
	var imgItem store.Item
	for _, it := range s.Items {
		if it.Kind == store.KindImage {
			imgItem = it
		}
	}
	if imgItem.Path == "" {
		t.Fatal("fixture has no clipboard image")
	}
	// Force the file on the seam path: photo.DecodeThumb fails and the
	// controlled Thumbnail seam answers the decode.
	if err := os.WriteFile(imgItem.Path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(imgItem.Path)
	fx.setColor(base, cyan)

	applied := make(chan func(), 16)
	a := &rakko{
		store: s, dataDir: t.TempDir(), settings: settings.Default(),
		appNames: map[string]string{}, visible: true, tab: pageClipboard,
	}
	a.fileops = appfileops.NewWithSeams(&queuedFileopsHost{
		Host: a, updatePanel: func(fn func()) { applied <- fn },
	}, fx.seams())
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	if !view.HasText("clipboard-marker") {
		t.Fatalf("clipboard page did not mount; texts %v", view.Texts())
	}
	if n := countImageColor(view.Image(), cyan); n != 0 {
		t.Fatalf("clipboard row showed %d thumbnail pixels before decode", n)
	}
	call := fx.next(t)
	if call.path != base {
		t.Fatalf("decode started for %s, want %s", call.path, base)
	}
	call.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	if n := countImageColor(view.Image(), cyan); n < 50 {
		t.Fatalf("clipboard row has %d thumbnail pixels after decode, want its icon", n)
	}
	if a.fileopsFeature().ThumbnailForTest(imgItem.ID) == nil {
		t.Fatal("clipboard decode did not cache the thumbnail")
	}

	// Invalidation locally clears and reloads the clipboard row icon.
	fx.setColor(base, yellow)
	a.fileopsFeature().InvalidateThumbnail(imgItem.ID)
	view.Frame()
	reload := fx.next(t)
	if reload.path != base {
		t.Fatalf("clipboard invalidation started %s, want %s", reload.path, base)
	}
	view.Frame()
	if n := countImageColor(view.Image(), cyan); n != 0 {
		t.Fatalf("clipboard row kept %d thumbnail pixels after invalidation", n)
	}
	reload.finish()
	runThumbUpdate(t, applied)
	view.Frame()
	view.Frame()
	if n := countImageColor(view.Image(), yellow); n < 50 {
		t.Fatalf("clipboard row has %d reloaded thumbnail pixels, want the new icon", n)
	}
}
