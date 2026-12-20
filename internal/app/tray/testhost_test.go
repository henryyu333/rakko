package tray

// A headless host for the feature's own tests: the store, the selection
// and the drag session are plain fields, and every call the shell would
// answer leaves a trace or does the store operation the row expects. Only
// test code uses it.

import (
	"image"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/selection"
	"rakko/internal/store"
	"rakko/internal/textfit"
	"rakko/locales"
)

type fixtureHost struct {
	store     *store.Store
	selection selection.Set
	visible   []store.Item
	leaving   map[string]bool
	loc       locales.Messages

	menuOpen       bool
	invalidates    int
	copied         []string
	pinned         []bool
	removedTray    [][]store.Item
	removedClip    [][]store.Item
	removed        [][]store.Item
	excluded       []string
	opened         [][]string
	revealed       [][]string
	previewed      [][]string
	shared         [][2][]string
	renamed        [][]store.Item
	recognized     []store.Item
	copiedItems    []store.Item
	ownDrag        bool
	dragged        [][]store.Item
	weeklyTakes    int
	left           [][]string
	hidden         int
	received       []transfer.Data
	receivedErr    error
	quitting       bool
	panelVisible   bool
	pointerDrag    bool
	shown          int
	released       int
	changed        error
	toasts         []string
	notices        []string
	toggled        int
	menuPopped     int
	hasWindow      bool
	windowH        int
	dragging       bool
	dragOpenTools  bool
	dragSerial     int64
	edgeOpened     bool
	homeNoDrop     bool
	panelRect      mygo.Rectangle
	contentW       float32
	busy           bool
	runFiles       [][]string
	runTargets     []Target
	startOK        bool
	copiedDropped  [][]string
	shareErr       error
	settingsBroken bool
	otter          *ui.Bitmap
	fileMenu       int
	dispatch       func(func())
	search         string
	focusMode      bool
	fileThumb      func(store.Item) *ui.Bitmap
	convertible    func(store.Item) bool
}

var _ Host = (*fixtureHost)(nil)

func newFixtureHost() *fixtureHost {
	return &fixtureHost{
		loc:       locales.In("zh-Hans"),
		leaving:   map[string]bool{},
		panelRect: mygo.Rectangle{X: 0, Y: 0, Width: 440, Height: 250},
		contentW:  416,
		startOK:   true,
		otter:     ui.NewBitmap(newTestImage()),
		convertible: func(item store.Item) bool {
			return filekind.Convertible(item)
		},
	}
}

func (h *fixtureHost) Store() *store.Store   { return h.store }
func (h *fixtureHost) Loc() locales.Messages { return h.loc }
func (h *fixtureHost) Report(err error)      { h.receivedErr = err }

func (h *fixtureHost) Selection() *selection.Set { return &h.selection }
func (h *fixtureHost) VisibleItems() []store.Item {
	if h.visible != nil {
		return h.visible
	}
	if h.store == nil {
		return nil
	}
	return h.store.Items
}
func (h *fixtureHost) IsLeaving(it store.Item) bool { return h.leaving[it.ID] }
func (h *fixtureHost) MenuOpen() bool               { return h.menuOpen }
func (h *fixtureHost) InvalidatePanel()             { h.invalidates++ }
func (h *fixtureHost) UpdatePanel(fn func()) {
	if h.dispatch != nil {
		h.dispatch(fn)
		return
	}
	fn()
}
func (h *fixtureHost) HasWindow() bool                     { return h.hasWindow }
func (h *fixtureHost) WindowReady() bool                   { return h.hasWindow && h.windowH != 0 }
func (h *fixtureHost) PanelVisible() bool                  { return h.panelVisible }
func (h *fixtureHost) PointerDrag() bool                   { return h.pointerDrag }
func (h *fixtureHost) ShowPanel()                          { h.shown++ }
func (h *fixtureHost) ReleaseKeys()                        { h.released++ }
func (h *fixtureHost) Changed(err error)                   { h.changed = err }
func (h *fixtureHost) ToastOK(msg string, until time.Time) { h.toasts = append(h.toasts, msg) }
func (h *fixtureHost) Notice(msg string)                   { h.notices = append(h.notices, msg) }
func (h *fixtureHost) TogglePanel()                        { h.toggled++ }
func (h *fixtureHost) TrayMenu() *mygo.Menu                { h.menuPopped++; return mygo.NewMenu(nil) }
func (h *fixtureHost) ProductName() string                 { return "Rakko" }
func (h *fixtureHost) ShowTrayTab()                        {}

func (h *fixtureHost) CopyText(text string) bool {
	h.copied = append(h.copied, text)
	return true
}
func (h *fixtureHost) SetPinned(items []store.Item, pinned bool) {
	for _, it := range items {
		if h.store != nil {
			_ = h.store.SetPinned(it.ID, pinned)
		}
	}
	h.pinned = append(h.pinned, pinned)
}
func (h *fixtureHost) RemoveFromTray(items []store.Item) {
	h.removedTray = append(h.removedTray, items)
}
func (h *fixtureHost) RemoveFromClipboard(items []store.Item) {
	h.removedClip = append(h.removedClip, items)
}
func (h *fixtureHost) Remove(items []store.Item) { h.removed = append(h.removed, items) }

func (h *fixtureHost) Convertible(item store.Item) bool { return h.convertible(item) }
func (h *fixtureHost) ClipSearch() string               { return h.search }
func (h *fixtureHost) IsImageFile(path string) bool     { return filekind.IsImagePath(path) }
func (h *fixtureHost) FocusMode() bool                  { return h.focusMode }
func (h *fixtureHost) FileThumbnail(it store.Item) *ui.Bitmap {
	if h.fileThumb != nil {
		return h.fileThumb(it)
	}
	return nil
}
func (h *fixtureHost) ThumbnailRev() int            { return 0 }
func (h *fixtureHost) SettingsBroken() bool         { return h.settingsBroken }
func (h *fixtureHost) AppName(bundle string) string { return bundle }
func (h *fixtureHost) ExcludeClipboardApp(bundle string) {
	h.excluded = append(h.excluded, bundle)
}
func (h *fixtureHost) OpenPaths(paths []string)    { h.opened = append(h.opened, paths) }
func (h *fixtureHost) ShowInFinder(paths []string) { h.revealed = append(h.revealed, paths) }
func (h *fixtureHost) Preview(paths []string)      { h.previewed = append(h.previewed, paths) }
func (h *fixtureHost) Share(paths, texts []string) error {
	h.shared = append(h.shared, [2][]string{paths, texts})
	return nil
}
func (h *fixtureHost) FileMenu(m *ui.Menu, items []store.Item) { h.fileMenu++ }
func (h *fixtureHost) Renameable(item store.Item) bool {
	return item.Kind == store.KindFile && !item.Missing && item.Path != ""
}
func (h *fixtureHost) OpenRename(items []store.Item)    { h.renamed = append(h.renamed, items) }
func (h *fixtureHost) CaptureTextBusy(store.Item) bool  { return false }
func (h *fixtureHost) CopyRecognizedText(it store.Item) { h.recognized = append(h.recognized, it) }
func (h *fixtureHost) CopyItem(it store.Item) bool {
	h.copiedItems = append(h.copiedItems, it)
	return true
}

func (h *fixtureHost) BeginOwnDrag() { h.ownDrag = true }
func (h *fixtureHost) EndOwnDrag()   { h.ownDrag = false }
func (h *fixtureHost) DragData(items []store.Item) transfer.Data {
	h.dragged = append(h.dragged, items)
	var all []transfer.Item
	for _, it := range items {
		if it.Kind == store.KindText {
			all = append(all, transfer.TextData(it.Text).Items()...)
			continue
		}
		if it.Missing {
			continue
		}
		if d, err := transfer.FileData(it.Path); err == nil {
			all = append(all, d.Items()...)
		}
	}
	return transfer.New(all...)
}
func (h *fixtureHost) WeeklyTrayTake() { h.weeklyTakes++ }
func (h *fixtureHost) LeaveTray(ids []string, now time.Time) {
	h.left = append(h.left, ids)
}
func (h *fixtureHost) HidePanel() { h.hidden++ }

func (h *fixtureHost) Receive(data transfer.Data) error {
	h.received = append(h.received, data)
	if h.store != nil {
		var err error
		if paths, e := data.Files(); e == nil && len(paths) > 0 {
			err = h.store.AddFiles(paths)
		} else if b, e := data.Read(transfer.PNG); e == nil && len(b) > 0 {
			err = h.store.AddImage(b)
		} else if b, e := data.Read(transfer.Text); e == nil && len(b) > 0 {
			err = h.store.AddText(string(b))
		}
		return err
	}
	return nil
}

func (h *fixtureHost) Quitting() bool                { return h.quitting }
func (h *fixtureHost) Dragging() bool                { return h.dragging }
func (h *fixtureHost) OwnDrag() bool                 { return h.ownDrag }
func (h *fixtureHost) DragOpenTools() bool           { return h.dragOpenTools }
func (h *fixtureHost) DragSerial() int64             { return h.dragSerial }
func (h *fixtureHost) EdgeOpened() bool              { return h.edgeOpened }
func (h *fixtureHost) HomeTakesNoDrop() bool         { return h.homeNoDrop }
func (h *fixtureHost) PanelDropRect() mygo.Rectangle { return h.panelRect }
func (h *fixtureHost) PanelContentWidth() float32    { return h.contentW }
func (h *fixtureHost) ConversionBusy() bool          { return h.busy }
func (h *fixtureHost) RunDropTarget(files []string, target Target) bool {
	h.runFiles = append(h.runFiles, files)
	h.runTargets = append(h.runTargets, target)
	return h.startOK
}
func (h *fixtureHost) CopyDroppedText(files []string) {
	h.copiedDropped = append(h.copiedDropped, files)
}
func (h *fixtureHost) ShareFiles(files []string) error {
	h.shared = append(h.shared, [2][]string{files, nil})
	return h.shareErr
}
func (h *fixtureHost) PanelLabel(key any, text string, size float32, weight int) ui.Element {
	attrs := []s.Attr{s.SingleLine(true), s.FontSize(size)}
	if weight != 0 {
		attrs = append(attrs, s.FontWeight(weight))
	}
	var t ui.Element
	if key != nil {
		t = ui.Text(text).Key(key)
	} else {
		t = ui.Text(text)
	}
	t = t.Style(attrs...)
	// The shell measures each label and reports one whose words do not fit;
	// the fixture stands in for that seam so the row's own clipping test can
	// run here.
	if textfit.Issue != nil {
		if b := t.Bounds(); b.W > 0 {
			layout := ui.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight))), 0)
			w, hh := layout.Width, layout.Height
			textfit.RememberLineHeight(text, hh)
			if w > b.W+0.5 {
				textfit.Issue(text)
			}
			if b.H > hh*1.5 {
				textfit.Issue(text)
			}
		}
	}
	return t
}
func (h *fixtureHost) Otter(OtterPose) *ui.Bitmap { return h.otter }

// newTestImage is a small solid picture for hosts that need artwork.
func newTestImage() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 210, 60, 40, 255
	}
	return img
}

// NewOverlayWindow is never needed by a headless feature; a test that wants
// the card's window builds it through the real shell instead.
func (h *fixtureHost) NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func()) *mygo.Window {
	return nil
}
