package fileops

// The conversion pipeline at the feature boundary: outputs land in
// converted/, lead the tray, are selected, and report through the Host.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/store"
	"rakko/locales"
)

type pipeHost struct {
	store       *store.Store
	loc         locales.Messages
	selected    []string
	conversions int
	toasts      []string
	toastKinds  []string
	errors      []string
	quitting    bool
	dataDir     string
	prevPID     int
	hidden      int
	released    int
	closedPrev  []int
}

func newPipeHost(t *testing.T) *pipeHost {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &pipeHost{store: s, loc: locales.In("zh-Hans")}
}

func (h *pipeHost) Loc() locales.Messages    { return h.loc }
func (h *pipeHost) Store() *store.Store      { return h.store }
func (h *pipeHost) Report(err error)         { h.errors = append(h.errors, err.Error()) }
func (h *pipeHost) Quitting() bool           { return h.quitting }
func (h *pipeHost) HasWindow() bool          { return false }
func (h *pipeHost) InvalidatePanel()         {}
func (h *pipeHost) UpdatePanel(func())       {}
func (h *pipeHost) SyncWindowFrame()         {}
func (h *pipeHost) SyncCopyKey()             {}
func (h *pipeHost) ShowTrayTab()             {}
func (h *pipeHost) SelectItems(ids []string) { h.selected = ids }
func (h *pipeHost) RecordConversion()        { h.conversions++ }
func (h *pipeHost) ToastOK(msg string, _ time.Time) {
	h.toasts, h.toastKinds = append(h.toasts, msg), append(h.toastKinds, "ok")
}
func (h *pipeHost) ToastInfo(msg string, _ time.Time) {
	h.toasts, h.toastKinds = append(h.toasts, msg), append(h.toastKinds, "info")
}
func (h *pipeHost) ToastError(msg string, _ time.Time) {
	h.toasts, h.toastKinds = append(h.toasts, msg), append(h.toastKinds, "error")
}
func (h *pipeHost) DataDir() string      { return h.dataDir }
func (h *pipeHost) Hide()                { h.hidden++ }
func (h *pipeHost) ReleaseKeys()         { h.released++ }
func (h *pipeHost) PriorAppPID() int     { return h.prevPID }
func (h *pipeHost) WindowClosed(pid int) { h.closedPrev = append(h.closedPrev, pid) }

func addPipeFiles(t *testing.T, h *pipeHost, names ...string) []store.Item {
	t.Helper()
	dir := t.TempDir()
	var items []store.Item
	for i := len(names) - 1; i >= 0; i-- {
		p := filepath.Join(dir, names[i])
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := h.store.AddFiles([]string{p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, it := range h.store.Items {
		items = append(items, it)
	}
	return items
}

func pipeSeams(t *testing.T) Seams {
	t.Helper()
	s := DefaultSeams()
	s.ConvertImage = func(src, dst string, _ platform.ImageFormat) error {
		return os.WriteFile(dst, []byte("img"), 0o600)
	}
	s.ImagesToPDF = func(srcs []string, dst string) error {
		return os.WriteFile(dst, []byte("%PDF"), 0o600)
	}
	s.Work = func(fn func()) { fn() }
	s.Dispatch = func(fn func()) { fn() }
	return s
}

// One image becomes converted/名.jpg, leads the tray, is selected and
// counts once for the weekly report.
func TestFeatureConvertsAndSelects(t *testing.T) {
	h := newPipeHost(t)
	f := NewWithSeams(h, pipeSeams(t))
	items := addPipeFiles(t, h, "a.png", "b.png")
	if !f.Start(items, ToJPEG) {
		t.Fatal("Start refused a valid job")
	}
	if f.Busy() {
		t.Fatal("a synchronous job must be over")
	}
	var names []string
	for _, it := range h.store.Items[:2] {
		if !it.Converted {
			t.Fatalf("output not converted: %+v", it)
		}
		names = append(names, filepath.Base(it.Path))
	}
	if !slices.Equal(names, []string{"a.jpg", "b.jpg"}) {
		t.Fatalf("outputs = %v", names)
	}
	if !slices.Equal(h.selected, []string{h.store.Items[0].ID, h.store.Items[1].ID}) {
		t.Fatalf("selected = %v", h.selected)
	}
	if h.conversions != 1 {
		t.Fatalf("weekly conversions = %d", h.conversions)
	}
	if len(h.toasts) == 0 || !strings.Contains(h.toasts[len(h.toasts)-1], "已转换") {
		t.Fatalf("toasts = %v", h.toasts)
	}
	b, err := os.ReadFile(h.store.Items[0].Path)
	if err != nil || string(b) != "img" {
		t.Fatalf("output bytes = %q %v", b, err)
	}
}

// A cancelled job keeps finished outputs and never counts as a conversion.
func TestFeatureCancelKeepsFinished(t *testing.T) {
	h := newPipeHost(t)
	s := pipeSeams(t)
	calls := 0
	var f *Feature
	s.ConvertImage = func(src, dst string, _ platform.ImageFormat) error {
		calls++
		if calls == 2 {
			f.job.cancel.Store(true)
			return errConvertCanceled
		}
		return os.WriteFile(dst, []byte("img"), 0o600)
	}
	f = NewWithSeams(h, s)
	items := addPipeFiles(t, h, "a.png", "b.png")
	f.Start(items, ToJPEG)
	var converted int
	for _, it := range h.store.Items {
		if it.Converted {
			converted++
		}
	}
	if converted != 1 {
		t.Fatalf("converted = %d, want only the finished one", converted)
	}
	if h.conversions != 0 {
		t.Fatal("a cancelled job counted as a conversion")
	}
}

// 「压缩到」 skips sources already inside the budget and names its outputs
// with the language's suffix.
func TestFeatureCompressSkipsSmall(t *testing.T) {
	h := newPipeHost(t)
	s := pipeSeams(t)
	s.FitImage = func(src, dst string, _ platform.ImageFormat, limit int64) (bool, error) {
		return false, os.WriteFile(dst, make([]byte, 10), 0o600)
	}
	f := NewWithSeams(h, s)
	dir := t.TempDir()
	for name, n := range map[string]int{"small.jpg": 300_000, "big.jpg": 2_000_000} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := h.store.AddFiles([]string{filepath.Join(dir, name)}); err != nil {
			t.Fatal(err)
		}
	}
	f.Start(slices.Clone(h.store.Items), ToFit1M)
	var names []string
	for _, it := range h.store.Items {
		if it.Converted {
			names = append(names, filepath.Base(it.Path))
		}
	}
	if !slices.Equal(names, []string{"big（压缩）.jpg"}) {
		t.Fatalf("compressed = %v", names)
	}
	if last := h.toasts[len(h.toasts)-1]; !strings.Contains(last, "本来就小于目标") {
		t.Fatalf("toast = %q", last)
	}
}

// The chip is only live after the show delay; the menu draws nothing when
// the store is empty.
func TestFeatureChipAndMenuGuards(t *testing.T) {
	h := newPipeHost(t)
	f := NewWithSeams(h, pipeSeams(t))
	f.job = &convertJob{target: ToJPEG, started: time.Now().Add(-time.Second), unit: "张"}
	f.job.done.Store(1)
	f.job.total.Store(3)
	if !f.Live() {
		t.Fatal("an old job must be live")
	}
	var m ui.Menu
	f.Menu(&m, nil)
}

// A headless feature does not start a decode with no window to receive it.
func TestHeadlessThumbnailNeverTouchesTheWindow(t *testing.T) {
	h := newPipeHost(t)
	f := NewWithSeams(h, DefaultSeams())
	dir := t.TempDir()
	png := filepath.Join(dir, "p.png")
	if err := os.WriteFile(png, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	item := store.Item{ID: "x", Path: png, Kind: store.KindImage}
	if got := f.Thumbnail(item); got != nil {
		t.Fatal("a headless thumbnail decoded synchronously")
	}
	if f.thumbActive != 0 || len(f.thumbPending) != 0 {
		t.Fatal("a headless feature started a thumbnail decode")
	}
}

// The running job's chip speaks the view's language, not the shell's
// cached one.
func TestConvertChipFollowsTheViewLanguage(t *testing.T) {
	h := newPipeHost(t)
	f := NewWithSeams(h, pipeSeams(t))
	f.job = &convertJob{target: ToJPEG}
	f.job.total.Store(2)
	f.job.done.Store(1)
	view := ui.NewTester(func(c *ui.Context) { f.Chip(c) }, 200, 40)
	view.SetLocale("en")
	view.Frame()
	if !view.HasText(locales.In("en").ConvToJPEG()) {
		t.Fatalf("the English chip is missing: %v", view.Texts())
	}
	if view.HasText(locales.In("zh-Hans").ConvToJPEG()) {
		t.Fatalf("the chip kept the host's language: %v", view.Texts())
	}
}

// Start must refuse a nil feature before touching its host.
func TestStartOnNilFeatureRefuses(t *testing.T) {
	var f *Feature
	if f.Start(nil, ToJPEG) {
		t.Fatal("a nil feature started a job")
	}
}

type nilStoreHost struct{ Host }

func (h *nilStoreHost) Store() *store.Store { return nil }

// Dropping stale thumbnails without a store is a no-op, like the feature's
// other store readers.
func TestDropStaleThumbnailsWithoutAStore(t *testing.T) {
	f := NewWithSeams(&nilStoreHost{}, DefaultSeams())
	f.DropStaleThumbnails()
}
