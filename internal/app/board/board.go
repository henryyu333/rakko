package board

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/fonts"
	"rakko/internal/board/geo"
	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/photo"
	"rakko/internal/platform"
	"rakko/locales"
)

const (
	boardSaveDelay    = 400 * time.Millisecond
	boardImageMaxByte = 32 << 20
	boardImageMaxPx   = 100_000_000
	boardImageDisplay = 2048
	boardW            = 1040
	boardH            = 680
	boardBarH         = 30
	boardMinW         = 480
	boardMinH         = 360
	boardDarkBg       = "#1C1C1E"
	boardLightBg      = "#F9FAFB"
)

var (
	boardChevronSymbol  = icons.Symbol(`<path d="m6 9 6 6 6-6"/>`)
	boardMoreSymbol     = icons.Symbol(`<circle cx="5" cy="12" r="1.4" fill="currentColor"/><circle cx="12" cy="12" r="1.4" fill="currentColor"/><circle cx="19" cy="12" r="1.4" fill="currentColor"/>`)
	boardSelectSymbol   = icons.Symbol(`<path d="M4.5 4.5l6.2 15 2.4-5.7 5.7-2.4z"/>`)
	boardLassoSymbol    = icons.Symbol(`<path d="M7 22a5 5 0 0 1-2-4"/><path d="M3.3 14A6.8 6.8 0 0 1 2 10c0-4.4 4.5-8 10-8s10 3.6 10 8-4.5 8-10 8a12 12 0 0 1-5-1"/><circle cx="5" cy="16" r="2"/>`)
	boardHandSymbol     = icons.Symbol(`<path d="M18 11V6a2 2 0 0 0-4 0v1M14 10V4a2 2 0 0 0-4 0v2M10 10.5V6a2 2 0 0 0-4 0v8"/><path d="M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15"/>`)
	boardHiliteSymbol   = icons.Symbol(`<path d="m9 11-6 6v3h9l3-3"/><path d="m22 12-4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4"/>`)
	boardEraserSymbol   = icons.Symbol(`<path d="m7 21-4.3-4.3c-1-1-1-2.5 0-3.4l9.6-9.6c1-1 2.5-1 3.4 0l5.6 5.6c1 1 1 2.5 0 3.4L13 21"/><path d="M22 21H7M5 11l9 9"/>`)
	boardArrowSymbol    = icons.Symbol(`<path d="M7 17 17 7M7 7h10v10"/>`)
	boardLineSymbol     = icons.Symbol(`<path d="M5 19 19 5"/>`)
	boardFrameSymbol    = icons.Symbol(`<path d="M6 3v18M18 3v18M3 6h18M3 18h18"/>`)
	boardFitSymbol      = icons.Symbol(`<path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"/>`)
	boardMinimapSymbol  = icons.Symbol(`<rect x="3" y="4" width="18" height="16" rx="2"/><rect x="11" y="10" width="7" height="6" rx="1"/>`)
	boardToolLockSymbol = icons.Symbol(`<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>`)
	boardFocusSymbol    = icons.Symbol(`<path d="M2 12s3.5-6 10-6 10 6 10 6-3.5 6-10 6-10-6-10-6Z"/><circle cx="12" cy="12" r="2.5"/>`)
	boardLaserSymbol    = icons.Symbol(`<path d="M9 15 4 20"/><circle cx="15" cy="9" r="3"/><path d="M15 2v2M15 14v2M22 9h-2M10 9H8"/>`)
	boardExportSymbol   = icons.Symbol(`<path d="M12 15V3M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5"/>`)
	boardWheelSymbol    = icons.Symbol(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="3"/>`)

	boardAlignLeftSymbol   = icons.Symbol(`<path d="M4 6h16M4 10h10M4 14h16M4 18h10"/>`)
	boardAlignCenterSymbol = icons.Symbol(`<path d="M4 6h16M7 10h10M4 14h16M7 18h10"/>`)
	boardAlignRightSymbol  = icons.Symbol(`<path d="M4 6h16M10 10h10M4 14h16M10 18h10"/>`)
	boardBoldSymbol        = icons.Symbol(`<path d="M7 5h6a4 4 0 0 1 0 8H7zM7 13h7a4 4 0 0 1 0 8H7z"/>`)
	boardItalicSymbol      = icons.Symbol(`<path d="M10 5h8M6 19h8M15 5l-5 14"/>`)
	boardUnderlineSymbol   = icons.Symbol(`<path d="M7 5v6a5 5 0 0 0 10 0V5M5 20h14"/>`)

	boardSupportedImageExts = []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "tif", "tiff", "heic", "heif", "avif"}
)

// boardSaveJob is one snapshot handed to the save worker. A nil drawing is a
// barrier that lets flush wait for everything queued before it.
type boardSaveJob struct {
	id   string
	d    *doc.Drawing
	done chan error
}

// Feature holds the active whiteboard store, headless editor state, and the
// floating framed window while it is open.
type Feature struct {
	host  Host
	seams Seams
	store *doc.Store
	ed    *editor.Editor

	win     *mygo.Window
	top     bool
	prevPID int
	frame   mygo.Rectangle

	rev       uint64
	seenRev   uint64
	since     time.Time
	dirtyFlag bool
	locked    bool

	saveCh  chan boardSaveJob
	saveMu  sync.Mutex
	saveErr error
	// saverClosed is set once Shutdown stopped the writer: a late save keeps
	// its data dirty instead of sending on a closed channel.
	saverClosed bool

	clipStamp         string
	boards            []doc.BoardInfo
	renaming          bool
	renameDraft       string
	renameBoot        bool
	confirmDelete     bool
	confirmPageDelete bool

	stageRect         ui.Rect
	titleMenu         bool
	pageMenu          bool
	zoomMenu          bool
	moreMenu          bool
	shapeMenu         bool
	toolMenu          bool
	propFillTab       bool
	propGeoMenu       bool
	propHeadStartMenu bool
	propHeadEndMenu   bool
	propScroll        *ui.ScrollState
	lastLightInk      bool
	lastDegradedCount int
	lastMaskArea      float64
	degradedScratch   map[doc.ID]bool
	maskCandScratch   []maskCandidate
	ptsScratch        [][2]float32
	focusMode         bool
	minimap           bool
	miniDrag          bool
	renamingPage      bool
	renamePageDraft   string
	renamePageBoot    bool
	ctxPt             geo.Vec
	hoverScreenPt     geo.Vec
	radialOn          bool
	radialPt          geo.Vec
	wasMenuOpen       bool
	canvasFocus       bool
	editKey           int
	lastEditing       doc.ID
	t0                time.Time
	bitmaps           map[doc.ID]*ui.Bitmap

	// View reactivity: uiRev changes whenever the window should repaint or
	// restyle; menu signals are the open state the 1.0 popovers follow.
	uiRev        *ui.Signal[int]
	menuTitle    *ui.Signal[bool]
	menuPage     *ui.Signal[bool]
	menuZoom     *ui.Signal[bool]
	menuMore     *ui.Signal[bool]
	menuShape    *ui.Signal[bool]
	menuTool     *ui.Signal[bool]
	menuPropGeo  *ui.Signal[bool]
	menuHeadFrom *ui.Signal[bool]
	menuHeadTo   *ui.Signal[bool]
	viewW        float32
	viewH        float32
	titleBar     ui.TitleBar
}

// New opens the whiteboard store under the host's data directory and loads
// the active board. A host without a data directory gets no session.
func New(host Host) (*Feature, error) { return NewWithSeams(host, defaultSeams()) }

// NewWithSeams is New with the OS calls replaced, for a headless test that
// must open or inspect a window without a window server.
func NewWithSeams(host Host, seams Seams) (*Feature, error) {
	if host == nil || host.DataDir() == "" {
		return nil, nil
	}
	seams = seams.withDefaults()
	b := &Feature{host: host, seams: seams, t0: time.Now(), bitmaps: map[doc.ID]*ui.Bitmap{}}
	b.ensureViewSignals()
	st, err := doc.Open(host.DataDir(), host.Loc().BoardDefaultName())
	if err != nil {
		return nil, err
	}
	b.store = st
	cleanBoardDragTemps(boardDragTempDir, time.Now(), 24*time.Hour)
	_, _ = st.CleanAssets(time.Now(), 7*24*time.Hour)
	b.ensureSaver()
	if err := b.load(); err != nil {
		host.Report(err)
	}
	b.refreshBoards()
	return b, nil
}

// Toggle opens the whiteboard window, or closes it when it is already up.
func (b *Feature) Toggle() bool {
	if b.win != nil {
		b.Close()
		return true
	}
	return b.open()
}

// NewBoardDoc creates a fresh board and makes it the open one.
func (b *Feature) NewBoardDoc() error { return b.newBoardDoc() }

// ShowFront shows the window and gives it the keyboard.
func (b *Feature) ShowFront() bool { return b.showFront() }

// Open shows the window at its remembered frame, or the frame SetFrame set.
func (b *Feature) Open() bool { return b.open() }

// SetFrame is where the next open places the window, for the app's
// real-window smokes and a future remembered position.
func (b *Feature) SetFrame(r mygo.Rectangle) { b.frame = r }

// RenderPNG renders the whole board as a tiled PNG: the bytes, the image's
// width and height, and the tile count.
func (b *Feature) RenderPNG() ([]byte, int, int, int, error) { return b.renderTiledPNG(nil) }

// SetDarkMode switches the board's paper and window chrome.
func (b *Feature) SetDarkMode(dark bool) { b.setDarkMode(dark) }

// Store is the board document store the feature reads and writes.
func (b *Feature) Store() *doc.Store {
	if b == nil {
		return nil
	}
	return b.store
}

// Save queues the dirty board; the shell calls it as the panel folds away.
func (b *Feature) Save() error { return b.save() }

// Flush commits the inline edit and waits for every queued snapshot.
func (b *Feature) Flush() error { return b.flush() }

// Shutdown lands the pending save and stops the background writer. The shell
// calls it once, on quit, after the last flush; nothing saves afterwards.
func (b *Feature) Shutdown() error {
	if b == nil {
		return nil
	}
	err := b.flush()
	if b.saveCh != nil {
		close(b.saveCh)
		b.saveCh = nil
	}
	b.saverClosed = true
	return err
}

// Tick lands the debounced save when its delay is over.
func (b *Feature) Tick(now time.Time) { b.tick(now) }

// NextTick is the pending autosave's deadline, zero when nothing waits.
func (b *Feature) NextTick(now time.Time) time.Time {
	if b == nil || b.locked || !b.dirtyFlag {
		return time.Time{}
	}
	if b.since.IsZero() {
		return now
	}
	return b.since.Add(boardSaveDelay)
}

// Window is the floating whiteboard window, nil while it is closed.
func (b *Feature) Window() *mygo.Window {
	if b == nil {
		return nil
	}
	return b.win
}

// WindowOpen reports whether the whiteboard window is up.
func (b *Feature) WindowOpen() bool { return b != nil && b.win != nil }

// Close lands the pending save and shuts the window.
func (b *Feature) Close() { b.close() }

// Path is the active board file's path.
func (b *Feature) Path() string {
	if b == nil || b.store == nil {
		return ""
	}
	return b.store.Path()
}

// Editor is the whiteboard's editor state; the app's real-window smokes
// drive inline editing through it.
func (b *Feature) Editor() *editor.Editor {
	if b == nil {
		return nil
	}
	return b.ed
}

// WaitSaves waits for every queued snapshot and reports the first failure.
func (b *Feature) WaitSaves() error { return b.waitSaves() }

// CardStats is what the tools page card shows: the board's name and its
// shape count.
func (b *Feature) CardStats() (string, int) {
	if b == nil || b.ed == nil {
		return "", 0
	}
	return strings.TrimSpace(b.ed.Doc.Name), b.ed.ItemCount()
}

type boardMeasureKey struct {
	text, font  string
	size, width float32
	weight      int
	italic      bool
}

var (
	boardMeasureMu    sync.Mutex
	boardMeasureCache = map[boardMeasureKey]editor.TextBlock{}
)

func boardFontFamily(font string) string {
	fonts.Register()
	switch font {
	case "sketch", "draw":
		return "Shantell Sans, Yozai, cursive"
	case "serif":
		return "Georgia, Yozai, serif"
	case "mono":
		return "monospace, Yozai"
	}
	return "system-ui, Yozai"
}

func boardMeasure(text, font string, size, width float64, weight int, italic bool) editor.TextBlock {
	k := boardMeasureKey{text: text, font: font, size: float32(size), width: float32(width), weight: weight, italic: italic}
	boardMeasureMu.Lock()
	if b, ok := boardMeasureCache[k]; ok {
		boardMeasureMu.Unlock()
		return b
	}
	boardMeasureMu.Unlock()

	const lineMult = 1.3
	st := s.Of(s.Font(boardFontFamily(font)), s.FontSize(float32(size)), s.FontWeight(s.Weight(weight)), s.Italic(italic), s.LineHeight(lineMult))
	tl := ui.ShapeText(text, st, float32(width))
	lineH := size * lineMult
	runes := []rune(text)
	lines := tl.Lines
	out := editor.TextBlock{Line: lineH}
	for i, ln := range lines {
		end := min(ln.End, len(runes))
		start := min(ln.Start, end)
		str := string(runes[start:end])
		trimmed := strings.TrimRight(str, " \t\r\n")
		w := float64(ln.Width)
		if trimmed != str {
			cx, _, _ := tl.Caret(start + utf8.RuneCountInString(trimmed))
			w = float64(cx - ln.X)
		}
		out.Lines = append(out.Lines, editor.TextLine{Text: trimmed, Y: float64(i) * lineH, W: w})
		if float64(ln.Width) > out.W {
			out.W = float64(ln.Width)
		}
	}
	if len(out.Lines) == 0 || (strings.HasSuffix(text, "\n") && (len(lines) == 0 || lines[len(lines)-1].End <= len(runes))) {
		if len(out.Lines) == 0 || out.Lines[len(out.Lines)-1].Text != "" || strings.HasSuffix(text, "\n\n") || text == "\n" {
			out.Lines = append(out.Lines, editor.TextLine{Y: float64(len(out.Lines)) * lineH})
		}
	}
	out.H = float64(len(out.Lines)) * lineH

	boardMeasureMu.Lock()
	if len(boardMeasureCache) > 4096 {
		clear(boardMeasureCache)
	}
	boardMeasureCache[k] = out
	boardMeasureMu.Unlock()
	return out
}

func (b *Feature) seconds(t time.Time) float64 {
	if t.IsZero() {
		return time.Since(b.t0).Seconds()
	}
	return t.Sub(b.t0).Seconds()
}

func (b *Feature) pickImage() {
	if b.locked {
		return
	}
	paths, err := b.seams.OpenImageDialog(b.win)
	if err != nil || len(paths) == 0 {
		return
	}
	at := b.ed.ToPage(geo.V(b.ed.VW/2, b.ed.VH/2))
	for i, p := range paths {
		offset := float64(i * 24)
		b.insertImageFile(p, geo.V(at.X+offset, at.Y+offset))
	}
}

func (b *Feature) pasteImage(formats []transfer.Format) bool {
	return b.pasteImageAt(formats, nil)
}

func (b *Feature) pasteImageAt(formats []transfer.Format, pagePt *geo.Vec) bool {
	if b.locked || boardClipboardHasText(formats) {
		return false
	}
	data := b.seams.ReadClipboardImage()
	if len(data) == 0 {
		return false
	}
	at := b.ed.ToPage(geo.V(b.ed.VW/2, b.ed.VH/2))
	if pagePt != nil {
		at = *pagePt
	}
	return b.insertImageBytes(data, "png", "clipboard.png", at)
}

// boardClipboardHasText reports whether a paste should go to text rather than
// image insertion: text, rich text, a URL list, or files are not a pure image.
func boardClipboardHasText(formats []transfer.Format) bool {
	for _, f := range formats {
		switch f {
		case transfer.Text, transfer.HTML, transfer.Markdown, transfer.URIList:
			return true
		}
	}
	return false
}

// boardIsSupportedImageExt reports whether ext (with or without leading dot)
// is an accepted image file extension for board image shapes.
func boardIsSupportedImageExt(ext string) bool {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	return slices.Contains(boardSupportedImageExts, ext)
}

func boardDecodeImageFile(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, _, err := boardDecodeImage(path, data)
	return img, err
}

func boardDecodeImage(path string, data []byte) (image.Image, string, error) {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > boardImageMaxPx {
			return nil, "", fmt.Errorf("board: image dimensions %dx%d exceed limit", cfg.Width, cfg.Height)
		}
	}
	orient := photo.Orientation(bytes.NewReader(data))
	if img, format, err := image.Decode(bytes.NewReader(data)); err == nil && img != nil {
		if orient >= 2 && orient <= 8 {
			img = photo.Orient(imageAsNRGBA(downsampleImage(img, boardImageDisplay)), orient)
		}
		return img, format, nil
	}
	if path != "" {
		if thumb, err := platform.Thumbnail(path, 1600); err == nil && thumb != nil {
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
			return thumb, ext, nil
		}
	}
	return nil, "", image.ErrFormat
}

func (b *Feature) insertImageFile(path string, pagePt geo.Vec) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if !boardIsSupportedImageExt(ext) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > boardImageMaxByte {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	img, format, err := boardDecodeImage(path, data)
	if err != nil || img == nil {
		return false
	}
	return b.insertDecodedImage(img, data, ext, format, filepath.Base(path), pagePt)
}

func (b *Feature) insertImageBytes(data []byte, ext, name string, pagePt geo.Vec) bool {
	if b.store == nil || b.ed == nil || len(data) == 0 || len(data) > boardImageMaxByte {
		return false
	}
	img, format, err := boardDecodeImage("", data)
	if err != nil || img == nil {
		return false
	}
	return b.insertDecodedImage(img, data, ext, format, name, pagePt)
}

func (b *Feature) insertDecodedImage(img image.Image, data []byte, ext, format, name string, pagePt geo.Vec) bool {
	if ext == "" {
		ext = format
	}
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	if w <= 0 || h <= 0 {
		return false
	}
	asset, err := b.store.SaveAsset(data, ext, name, "image/"+ext, w, h)
	if err != nil {
		b.host.Report(err)
		return false
	}
	if b.bitmaps == nil {
		b.bitmaps = map[doc.ID]*ui.Bitmap{}
	}
	b.bitmaps[asset.ID] = ui.NewBitmap(downsampleImage(img, boardImageDisplay))
	b.ed.InsertImage(asset, pagePt)
	b.invalidate()
	return true
}

func (b *Feature) load() error {
	d, err := b.store.Read()
	if err != nil {
		b.locked = true
		// A corrupt board gets a blank, read-only placeholder titled with its
		// file name, never the previous board's document.
		name := strings.TrimSuffix(filepath.Base(b.store.Path()), doc.FileExt)
		placeholder := doc.NewDrawing(b.store.ID(), name)
		if b.ed == nil {
			b.ed = editor.New(placeholder, boardMeasure)
		} else {
			b.ed.Replace(placeholder)
		}
		b.ed.OnChange = func(*doc.Drawing) { b.markDirty() }
		b.dirtyFlag = false
		b.rev++
		b.seenRev = b.rev
		b.since = time.Time{}
		b.syncWindowTheme()
		return err
	}
	b.locked = false
	if b.ed == nil {
		b.ed = editor.New(d, boardMeasure)
	} else {
		b.ed.Replace(d)
	}
	b.ed.OnChange = func(*doc.Drawing) {
		b.markDirty()
	}
	b.ed.FrameName = b.host.Loc().BoardFrameDefault()
	b.dirtyFlag = false
	b.rev++
	b.seenRev = b.rev
	b.since = time.Time{}
	b.syncWindowTheme()
	b.refreshChrome()
	return nil
}

func (b *Feature) refreshBoards() {
	if b.store == nil {
		return
	}
	list, err := b.store.List()
	if err != nil {
		return
	}
	b.boards = list
}

func (b *Feature) markDirty() {
	b.rev++
	b.dirtyFlag = true
	b.invalidate()
}

// tick persists dirty board changes after boardSaveDelay of inactivity.
func (b *Feature) tick(now time.Time) bool {
	if err := b.takeSaveErr(); err != nil {
		b.host.Report(err)
		b.dirtyFlag = true
		return false
	}
	if b.locked || !b.dirtyFlag {
		b.since = time.Time{}
		b.seenRev = b.rev
		return false
	}
	if b.rev != b.seenRev {
		b.seenRev, b.since = b.rev, now
	}
	if b.since.IsZero() || now.Sub(b.since) < boardSaveDelay {
		return false
	}
	if err := b.save(); err != nil {
		b.host.Report(err)
		return false
	}
	b.refreshChrome()
	return true
}

func (b *Feature) saveSnapshot() *doc.Drawing {
	snap := b.ed.Doc.Snapshot()
	snap.PruneUnusedAssets()
	return snap
}

// save queues the current document state for the background encoder without
// ending an in-progress inline edit. The main thread only takes a Snapshot.
func (b *Feature) save() error {
	if b.locked || !b.dirtyFlag || b.ed == nil || b.store == nil {
		return nil
	}
	b.ensureSaver()
	job := boardSaveJob{id: b.store.ID(), d: b.saveSnapshot()}
	select {
	case b.saveCh <- job:
		b.dirtyFlag = false
		b.seenRev = b.rev
		b.since = time.Time{}
	default:
		// The worker is still busy with an older snapshot; keep dirty and try on
		// the next tick rather than queueing a backlog.
	}
	return nil
}

// flush commits any open inline edit, then waits for every queued snapshot to
// reach disk. Quit, close, blur, board switching, and import all use it.
func (b *Feature) flush() error {
	if b.ed != nil {
		b.ed.StopEditing()
	}
	if b.locked || b.ed == nil || b.store == nil {
		return nil
	}
	if b.dirtyFlag {
		if b.saverClosed {
			return nil
		}
		b.ensureSaver()
		job := boardSaveJob{id: b.store.ID(), d: b.saveSnapshot(), done: make(chan error, 1)}
		b.saveCh <- job
		if err := <-job.done; err != nil {
			return err
		}
		b.dirtyFlag = false
		b.seenRev = b.rev
		b.since = time.Time{}
		b.refreshChrome()
	}
	return b.waitSaves()
}

// waitSaves waits for snapshots queued before it and reports any background
// write failure.
func (b *Feature) waitSaves() error {
	if b.saveCh == nil {
		return b.takeSaveErr()
	}
	done := make(chan error, 1)
	b.saveCh <- boardSaveJob{done: done}
	if err := <-done; err != nil {
		return err
	}
	return b.takeSaveErr()
}

func (b *Feature) ensureSaver() {
	if b.saveCh != nil || b.store == nil || b.saverClosed {
		return
	}
	b.saveCh = make(chan boardSaveJob, 1)
	go b.saveLoop(b.saveCh)
}

func (b *Feature) saveLoop(jobs chan boardSaveJob) {
	for job := range jobs {
		var err error
		if job.d != nil {
			err = b.store.WriteFor(job.id, job.d)
		}
		if job.done != nil {
			job.done <- err
		} else if err != nil {
			b.saveMu.Lock()
			b.saveErr = err
			b.saveMu.Unlock()
		}
	}
}

func (b *Feature) takeSaveErr() error {
	b.saveMu.Lock()
	err := b.saveErr
	b.saveErr = nil
	b.saveMu.Unlock()
	return err
}

func (b *Feature) selectBoard(id string) error {
	if b.store == nil || id == b.store.ID() {
		return nil
	}
	if err := b.flush(); err != nil {
		return err
	}
	if err := b.store.Select(id); err != nil {
		return err
	}
	err := b.load()
	b.refreshBoards()
	b.renaming = false
	b.confirmDelete = false
	b.confirmPageDelete = false
	b.closeAllMenus()
	b.invalidate()
	return err
}

func (b *Feature) newBoardDoc() error {
	if b.store == nil {
		return nil
	}
	if err := b.flush(); err != nil {
		return err
	}
	b.refreshBoards()
	l := b.host.Loc()
	name := b.nextBoardName(l)
	if _, err := b.store.New(name); err != nil {
		return err
	}
	err := b.load()
	b.refreshBoards()
	b.renaming = false
	b.confirmDelete = false
	b.confirmPageDelete = false
	b.closeAllMenus()
	b.invalidate()
	return err
}

func (b *Feature) nextBoardName(l locales.Messages) string {
	used := make(map[string]bool, len(b.boards))
	for _, info := range b.boards {
		used[info.Name] = true
	}
	for n := len(b.boards) + 1; ; n++ {
		cand := l.BoardNewName(n)
		if !used[cand] {
			return cand
		}
	}
}

func (b *Feature) startRename() {
	if b.locked || b.ed == nil {
		return
	}
	b.renaming = true
	b.renameDraft = b.ed.Doc.Name
	b.renameBoot = false
	b.canvasFocus = false
	b.invalidate()
}

func (b *Feature) commitRename() {
	if !b.renaming {
		return
	}
	name := strings.TrimSpace(b.renameDraft)
	b.renaming = false
	b.renameBoot = false
	b.canvasFocus = false
	if name != "" && b.ed != nil && name != b.ed.Doc.Name {
		b.ed.SetName(name)
		_ = b.flush()
	}
	b.refreshChrome()
	b.invalidate()
}

func (b *Feature) cancelRename() {
	b.renaming = false
	b.renameBoot = false
	b.canvasFocus = false
	b.invalidate()
}

var boardPageNumber = regexp.MustCompile(`(?i)^(?:page|页面)\s*(\d+)$`)

// pageTitle shows a page's default name in the current language without
// rewriting custom names.
func (b *Feature) pageTitle(l locales.Messages, pg *doc.Page) string {
	if pg == nil {
		return ""
	}
	if m := boardPageNumber.FindStringSubmatch(pg.Name); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return l.BoardPageName(strconv.Itoa(n))
		}
	}
	return pg.Name
}

// nextPageName names a new page one past the highest existing number, so
// deleting a middle page never reuses a name.
func (b *Feature) nextPageName(l locales.Messages) string {
	maxN := 0
	if b.ed != nil {
		for _, pg := range b.ed.Pages() {
			if m := boardPageNumber.FindStringSubmatch(pg.Name); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil && n > maxN {
					maxN = n
				}
			}
		}
	}
	return l.BoardPageName(strconv.Itoa(maxN + 1))
}

func (b *Feature) startPageRename() {
	if b.locked || b.ed == nil {
		return
	}
	pg := b.ed.ActivePageInfo()
	if pg == nil {
		return
	}
	b.renamingPage = true
	b.renamePageDraft = b.pageTitle(b.host.Loc(), pg)
	b.renamePageBoot = false
	b.canvasFocus = false
	b.invalidate()
}

func (b *Feature) commitPageRename() {
	if !b.renamingPage {
		return
	}
	name := strings.TrimSpace(b.renamePageDraft)
	b.renamingPage = false
	b.renamePageBoot = false
	b.canvasFocus = false
	if name != "" && b.ed != nil {
		b.ed.RenamePage(b.ed.Page, name)
	}
	b.invalidate()
}

func (b *Feature) cancelPageRename() {
	b.renamingPage = false
	b.renamePageBoot = false
	b.canvasFocus = false
	b.invalidate()
}

func (b *Feature) anyMenuOpen() bool {
	return b.titleMenu || b.pageMenu || b.zoomMenu || b.moreMenu ||
		b.shapeMenu || b.toolMenu || b.propGeoMenu || b.propHeadStartMenu || b.propHeadEndMenu
}

func (b *Feature) toggleFocusMode() {
	b.focusMode = !b.focusMode
	if b.focusMode {
		b.ed.StopEditing()
	} else {
		b.canvasFocus = false
	}
	b.invalidate()
}

func (b *Feature) trashCurrent() error {
	if b.store == nil {
		return nil
	}
	b.confirmDelete = false
	b.confirmPageDelete = false
	if err := b.flush(); err != nil {
		return err
	}
	if err := b.store.Trash(b.store.ID(), doc.TrashFunc(b.seams.Trash)); err != nil {
		return err
	}
	err := b.load()
	b.refreshBoards()
	b.invalidate()
	return err
}

// invalidate repaints only the board window: pointer moves and canvas edits
// must not repaint the panel and every pinned card.
func (b *Feature) invalidate() {
	b.ensureViewSignals()
	b.recalcStageRect()
	if b.win != nil {
		b.win.Invalidate()
	}
	b.uiRev.Set(b.uiRev.Peek() + 1)
}

// refreshChrome updates the parts that follow a commit or a rename: the window
// title, the panel, and the board's pinned card.
func (b *Feature) refreshChrome() {
	if b.win != nil && b.ed != nil {
		b.win.SetTitle(b.currentTitle(b.host.Loc()))
	}
	b.invalidate()
	b.host.InvalidatePanel()
	b.host.InvalidatePins("board")
}

func (b *Feature) applyWindowTheme(w *mygo.Window, dark bool) {
	if w == nil {
		return
	}
	platform.SetWindowAppearance(w.NativeHandle(), dark)
	b.seams.ConfigureWindow(w.NativeHandle(), dark)
	if dark {
		w.SetWindowButtonsTheme(mygo.ThemeDark)
	} else {
		w.SetWindowButtonsTheme(mygo.ThemeLight)
	}
}

func (b *Feature) syncWindowTheme() {
	if b.win == nil || b.ed == nil {
		return
	}
	dark := b.ed.DarkMode()
	bg := boardLightBg
	if dark {
		bg = boardDarkBg
	}
	_ = b.win.SetBackgroundColor(bg)
	b.applyWindowTheme(b.win, dark)
}

func (b *Feature) setDarkMode(dark bool) {
	if b.ed == nil || b.ed.DarkMode() == dark {
		return
	}
	b.ed.SetDarkMode(dark)
	b.syncWindowTheme()
	b.invalidate()
}

func (b *Feature) setTop(on bool) {
	b.top = on
	if b.win != nil {
		b.win.SetAlwaysOnTop(on)
	}
	b.invalidate()
}

func (b *Feature) currentTitle(l locales.Messages) string {
	if b != nil && b.ed != nil && strings.TrimSpace(b.ed.Doc.Name) != "" {
		return b.ed.Doc.Name
	}
	return l.CardBoard()
}

func (b *Feature) open() bool {
	a := b.host
	a.ReleaseKeys()
	if b.locked {
		if err := b.load(); err != nil {
			a.Report(err)
		}
	}
	frame := b.frame
	if b.win == nil {
		b.prevPID = 0
		if pid := b.host.PriorAppPID(); pid > 0 {
			b.prevPID = pid
		}
		if frame.Width == 0 || frame.Height == 0 {
			frame = b.freshFrame()
		}
		a.Hide()
		dark := b.ed == nil || b.ed.DarkMode()
		bg := boardDarkBg
		if !dark {
			bg = boardLightBg
		}
		w := b.seams.NewWindow(mygo.WindowOptions{
			Title: b.currentTitle(a.Loc()), Width: frame.Width, Height: frame.Height,
			X: frame.X, Y: frame.Y,
			Hidden: true, BackgroundColor: bg, AlwaysOnTop: b.top,
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 12, Y: 8},
			MinWidth:             boardMinW, MinHeight: boardMinH,
			Content: ui.View(b.boardView),
		})
		if w != nil {
			w.OnClose(b.onClose)
			w.OnBlur(b.onBlur)
			w.OnResize(func() {
				if !w.IsMinimized() && !w.IsFullScreen() {
					b.frame = w.Bounds()
				}
			})
			w.OnMove(func() {
				if !w.IsMinimized() && !w.IsFullScreen() {
					b.frame = w.Bounds()
				}
			})
			b.applyWindowTheme(w, dark)
		}
		b.win = w
		b.canvasFocus = false
	}
	if b.win != nil {
		b.frame = b.win.Bounds()
	}
	b.seams.Show(b.win)
	b.seams.Activate()
	b.seams.Focus(b.win)
	b.invalidate()
	return true
}

func (b *Feature) showFront() bool {
	if b.win == nil {
		return b.open()
	}
	b.host.Hide()
	b.seams.Show(b.win)
	b.seams.Activate()
	b.seams.Focus(b.win)
	b.invalidate()
	return true
}

func (b *Feature) close() {
	if err := b.flush(); err != nil {
		b.host.Report(err)
	}
	if b.win != nil {
		b.seams.CloseWindow(b.win)
	}
}

func (b *Feature) onClose(*mygo.CloseEvent) {
	a := b.host
	b.win = nil
	if b.renaming {
		b.commitRename()
	}
	if b.renamingPage {
		b.commitPageRename()
	}
	if err := b.flush(); err != nil && a != nil {
		a.Report(err)
	}
	b.bitmaps = map[doc.ID]*ui.Bitmap{}
	b.closeAllMenus()
	b.renaming = false
	b.confirmDelete = false
	b.confirmPageDelete = false
	if a.Quitting() {
		return
	}
	prev := b.prevPID
	b.prevPID = 0
	a.WindowClosed(prev)
}

func (b *Feature) onBlur() {
	if b.renaming {
		b.commitRename()
	}
	if b.renamingPage {
		b.commitPageRename()
	}
	_ = b.flush()
}

func (b *Feature) freshFrame() mygo.Rectangle {
	anchor := b.host.PanelFrame()
	if frame, ok := b.host.PinnedFrame("board"); ok {
		anchor = frame
	}
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{
		X: anchor.X + anchor.Width/2,
		Y: anchor.Y + anchor.Height/2,
	}).WorkArea
	w := min(boardW, max(boardMinW, area.Width-48))
	h := min(boardH, max(boardMinH, area.Height-48))
	return b.host.ClearShell(geometry.Center(w, h, area), area)
}

// downsampleImage shrinks an image to max on its longer side for display; a
// 48-megapixel photo does not stay as ~190 MB of RGBA for the app's lifetime.
func downsampleImage(img image.Image, maxDim int) image.Image {
	if img == nil || maxDim <= 0 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return img
	}
	scale := float64(maxDim) / float64(max(w, h))
	nw, nh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

func imageAsNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		return n
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), img, b.Min, xdraw.Src)
	return dst
}

// boardCountText is the page and board menus' trailing count.
func boardCountText(l locales.Messages, n int) string {
	if n == 0 {
		return l.BoardEmpty()
	}
	return l.BoardItemCount(n)
}
