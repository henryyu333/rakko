package tray

// The drop zone: while a system drag carrying files hovers over the
// expanded panel, the stage swaps the current page for a 放入托盘 row over
// a row of action cells picked for the dragged files. Dropping on a cell
// runs that action (the shell's conversion pipeline); dropping anywhere
// else, or dragging anything that isn't files, keeps the plain receive
// path. macOS reads the dragged paths from the drag pasteboard; Windows
// receives them on hover through ui.DataDragOver's transfer.Offer.Files
// once the pointer enters the window.
//
// Layout follows design/drop-actions-v1.html: the 64pt 放入托盘 row (icon
// well, title and 保存引用，随时拖出, up to three stacked thumbnails) over
// up to four 84pt action cells, 6pt gaps, fill1 surfaces, 14pt radii. The
// module bar reads 投放 with a count, and hints 松开放入托盘，或拖到动作上.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/photo"
	"rakko/locales"
)

// The drop zone's measurements, straight from the design file
// (1px there = 1pt here).
const (
	dropTrayH    = 64 // 放入托盘 row
	dropActionH  = 84 // one action cell
	dropZoneGap  = 6  // tray row ↔ action row, and between action cells
	dropMaxCells = 4  // most action cells shown at once
	dropMaxThumb = 3  // most thumbnails stacked on the tray row
)

// DropZoneNeedH is the stage height the zone wants: tray row plus the
// action row and the gaps between them.
func DropZoneNeedH() int {
	return dropTrayH + dropZoneGap + dropActionH
}

// DropOptions is the transfer contract shared by every desktop drop zone.
var DropOptions = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList, transfer.URIList, transfer.PNG, transfer.Text},
	Operations: transfer.Copy,
}

// FileDropOptions narrows the cells' accepted formats to files: a text or
// image-data drag crossing a cell stays a plain receive, never an action.
var FileDropOptions = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList, transfer.URIList},
	Operations: transfer.Copy,
}

// dropZoneState is the drop zone's memory of the drag in flight. paths
// are cached by the drag pasteboard's changeCount — the board answers a
// cheap serial so the file list (and its os.Stat classification) is only
// re-read when it actually changed, never once per frame. When the system
// says the drag ended, the zone holds for dropHoldGrace: the release's
// mouse-up clears the monitor's dragging flag before the drop reaches the
// render that owns the cells, and without the hold that frame would build
// no cell targets and the drop would be answered but never delivered —
// files swallowed. done marks the drop consumed (a cell or the plain
// receive path ran); the grace only ever covers the delivery lag.
type dropZoneState struct {
	serial   int64     // drag session the cache belongs to
	count    int64     // drag pasteboard changeCount last read
	loaded   bool      // count and files belong to this session, even when count is zero
	files    []string  // paths read at count
	class    DropClass // their classification (extension estimate first, refined by stat)
	classSeq uint64    // generation of the active or latest background classifyDrop
	until    time.Time // hold deadline once the drag flag fell
	done     bool      // this session's drop already landed
	frozen   bool      // the release happened (or the board rewrote): the shown set is final
	on       bool      // the zone drew this frame

	// The catch a release on the 放入托盘 row earns: when it began and the
	// last pointer point seen over the row (zero when none was seen).
	catchAt            time.Time
	catchX, catchY     int
	pointerX, pointerY float32
}

// CatchOn reports whether the otter still holds what it caught: the zone
// stays laid out, and frames keep coming, until the retract is over.
func (f *Feature) CatchOn(now time.Time) bool {
	d := &f.drop
	return !d.catchAt.IsZero() && now.Sub(d.catchAt) < dropCatchFor
}

// ZoneOn reports whether the zone drew this frame.
func (f *Feature) ZoneOn() bool { return f.drop.on }

// DropFiles is the set the zone shows.
func (f *Feature) DropFiles() []string { return f.drop.files }

// DropClass is the set's classification.
func (f *Feature) DropClass() DropClass { return f.drop.class }

// DropContentRev is a revision signal the drop zone's local parts bind to:
// it moves whenever the live path sequence, class or presence changes.
func (f *Feature) DropContentRev() int {
	if f.dropRev == nil {
		f.dropRev = ui.NewSignal(0)
	}
	return f.dropRev.Get()
}

func (f *Feature) publishDropContent() {
	if f.dropRev != nil {
		f.dropRev.Set(f.dropRev.Peek() + 1)
	}
}

// ResetZone drops the drag's picture, keeping the serial and the classify
// generation so an in-flight worker cannot overwrite a newer drag.
func (f *Feature) ResetZone() {
	d := &f.drop
	had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded || d.frozen || d.done
	*d = dropZoneState{serial: d.serial, classSeq: d.classSeq + 1}
	if had {
		f.publishDropContent()
	}
}

// dropHoldGrace is how long the zone outlives the dragging flag so the
// release's drop still finds its cells: a few frames is plenty — the
// native drop has already been answered by then.
const dropHoldGrace = 300 * time.Millisecond

// dropOfferWaitGrace bounds how long an edge-opened panel on Windows waits
// for OLE DragEnter to deliver transfer.Offer before drawing the tray page,
// avoiding a Tray -> Drop Zone jump when files arrive slightly after show().
const dropOfferWaitGrace = 120 * time.Millisecond

// ResetHoverOffer starts a new drag session's offer cache and cancels any
// edge-open grace the previous session left armed.
func (f *Feature) ResetHoverOffer(serial int64) {
	f.resetOfferCache(serial)
	f.hoverWaitUntil = time.Time{}
}

// resetOfferCache syncs the cache to serial without touching the grace: the
// offer reader calls it for the session that armed the wait.
func (f *Feature) resetOfferCache(serial int64) {
	f.hoverOfferSerial = serial
	f.hoverOfferCount = 0
	f.hoverOfferFiles = nil
	f.hoverOfferKnown = false
}

// NoteHoverOffer records the Windows OLE offer a frame saw.
func (f *Feature) NoteHoverOffer(over bool, offer transfer.Offer) {
	if !FilesFromOffer {
		return
	}
	if f.hoverOfferSerial != f.host.DragSerial() {
		f.resetOfferCache(f.host.DragSerial())
	}
	if !over || !f.host.Dragging() || f.host.OwnDrag() {
		return
	}
	f.hoverOfferKnown = true
	f.hoverWaitUntil = time.Time{}
	if !slices.Equal(f.hoverOfferFiles, offer.Files) {
		f.hoverOfferFiles = slices.Clone(offer.Files)
		f.hoverOfferCount++
	}
}

// ArmHoverWait starts the edge-open grace when an edge-opened Windows drag
// has not delivered its offer yet.
func (f *Feature) ArmHoverWait(edge bool) {
	if FilesFromOffer && edge && f.host.Dragging() && !f.host.OwnDrag() &&
		!f.host.DragOpenTools() && !f.hoverOfferKnown {
		f.hoverWaitUntil = time.Now().Add(dropOfferWaitGrace)
	} else {
		f.hoverWaitUntil = time.Time{}
	}
}

// HoverWaitUntil is the offer grace's deadline; zero when none is armed.
func (f *Feature) HoverWaitUntil() time.Time { return f.hoverWaitUntil }

// AwaitingHoverOffer reports whether the panel should hold off painting the
// tray page while Windows delivers the first offer.
func (f *Feature) AwaitingHoverOffer(now time.Time) bool {
	return FilesFromOffer && f.host.EdgeOpened() && f.host.Dragging() && !f.host.OwnDrag() &&
		!f.host.DragOpenTools() && !f.hoverOfferKnown && len(f.drop.files) == 0 &&
		!f.hoverWaitUntil.IsZero() && now.Before(f.hoverWaitUntil)
}

// dropDebugFiles pins the zone's contents for the screenshot harness:
// RAKKO_DEBUG_DROP_FILES=/a.png,/b.zip (path-list separated) makes a
// visible panel draw the zone as if those paths hovered, without a system
// drag. Unset in normal runs.
func dropDebugFiles() []string {
	return filepath.SplitList(os.Getenv("RAKKO_DEBUG_DROP_FILES"))
}

// DropAction is one action cell: glyph, label, subtitle, and what a drop
// on it runs. Target is fed to the shell's conversion pipeline; sharing is
// the odd one out — it opens the system sheet and stores nothing;
// isOCRCopy (the 框选文字 card) recognizes the images' text and puts it on
// the clipboard instead of shelving anything.
type DropAction struct {
	ID        string
	Icon      *ui.SVG
	Label     string
	Sub       string
	Target    Target
	IsShare   bool
	IsOCRCopy bool
}

// Target is one kind of output a cell offers. The shell maps it to the
// file operations' own target when it runs the job.
type Target int

const (
	ToJPEG Target = iota
	ToHEIC
	ToPNG
	ToPDF       // one PDF per image
	ToWord      // recognized text + the picture, one .docx per image
	ToMergedPDF // every image a page of one PDF
	ToZip       // every file and folder in one .zip
	ToLarge     // each image's longer side at most 2560 px
	ToMedium    // … 1600 px
	ToSmall     // … 800 px
	ToFit500    // each image compressed under 500 KB
	ToFit1M     // … 1 MB
	ToFit2M     // … 2 MB
	ToFit5M     // … 5 MB
	ToExtract   // each archive unpacked into its own folder
)

// DropClass is what the dragged paths are, as a group.
type DropClass int

const (
	ClassImages   DropClass = iota // every path an image file
	ClassPDFs                      // every path a PDF
	ClassArchives                  // every path an archive the extractor takes
	ClassMixed                     // anything else: folders, other files, a mix
)

// ClassifyPathsByExt classifies paths by filename extension without
// filesystem I/O. The drop zone uses it on the first frame so slow or
// disconnected network volumes cannot stall rendering while a background
// stat runs.
func ClassifyPathsByExt(paths []string) DropClass {
	return classifyPaths(paths, fileKindOf, nil)
}

// ClassifyPaths sorts the dragged paths into the group the action rules
// read, stating each one. A path that fails os.Stat counts as mixed — a
// vanished file could be anything, and the file actions would only fail
// later anyway.
func ClassifyPaths(paths []string) DropClass {
	return classifyPaths(paths, fileKindOf, os.Stat)
}

// classifyPaths is the one pass behind both: kind(p) answers image and
// archive by extension, and stat (when not nil) asks the filesystem too.
func classifyPaths(paths []string, kind func(string) (image, archive bool), stat func(string) (os.FileInfo, error)) DropClass {
	if len(paths) == 0 {
		return ClassMixed
	}
	images, pdfs, archives := true, true, true
	for _, p := range paths {
		if stat != nil {
			fi, err := stat(p)
			if err != nil || fi.IsDir() {
				return ClassMixed
			}
		}
		ext := strings.ToLower(filepath.Ext(p))
		isImage, isArchive := kind(p)
		if !isImage {
			images = false
		}
		if ext != ".pdf" {
			pdfs = false
		}
		if !isArchive {
			archives = false
		}
	}
	switch {
	case images:
		return ClassImages
	case pdfs:
		return ClassPDFs
	case archives:
		return ClassArchives
	}
	return ClassMixed
}

// classifyDropByExt is the feature's extension-only pass.
func (f *Feature) classifyDropByExt(paths []string) DropClass {
	return classifyPaths(paths, fileKindOf, nil)
}

// classifyDrop is the feature's stat pass behind the background worker.
func (f *Feature) classifyDrop(paths []string) DropClass {
	return classifyPaths(paths, fileKindOf, f.seams.Stat)
}

// fileKind answers the paths' image and archive kinds from the shared
// table.
func fileKindOf(p string) (image, archive bool) {
	return filekind.IsImagePath(p), filekind.ArchiveExt(p) != ""
}

// StartDropClassify re-classifies paths off the render thread, keeping the
// generation so a stale worker cannot overwrite a newer drag.
func (f *Feature) StartDropClassify(paths []string) {
	d := &f.drop
	d.classSeq++
	seq := d.classSeq
	d.class = f.classifyDropByExt(paths)
	f.publishDropContent()
	if len(paths) == 0 {
		return
	}
	check := slices.Clone(paths)
	f.seams.Work(func() {
		class := f.classifyDrop(check)
		f.host.UpdatePanel(func() { f.finishDropClassify(seq, class) })
	})
}

func (f *Feature) finishDropClassify(seq uint64, class DropClass) {
	if f.host.Quitting() || f.drop.classSeq != seq || f.drop.frozen || f.drop.done {
		return
	}
	if f.drop.class == class {
		return
	}
	f.drop.class = class
	f.publishDropContent()
}

// DropActionsForIn is the cell table in the language of l, left to right,
// at most dropMaxCells. No paths — a source vending promised or remote
// files exposes none until the drop — shows only the 放入托盘 row.
func DropActionsForIn(l locales.Messages, paths []string, class DropClass) []DropAction {
	if len(paths) == 0 {
		return nil
	}
	withShare := func(acts ...DropAction) []DropAction {
		if AirDrop {
			acts = append(acts, DropAction{ID: "airdrop", Icon: icons.Share, Label: l.CardAirDrop(), IsShare: true})
		}
		return acts
	}
	switch class {
	case ClassImages:
		allJPEG := true
		pdfLabel, pdfSub, pdfTarget := l.CardToPDF(), l.DropPdfPage(), ToPDF
		if len(paths) > 1 {
			pdfLabel, pdfSub, pdfTarget = l.DropPdfMerged(), "", ToMergedPDF
		}
		for _, p := range paths {
			if ext := strings.ToLower(filepath.Ext(p)); ext != ".jpg" && ext != ".jpeg" {
				allJPEG = false
				break
			}
		}
		other := DropAction{ID: "tojpeg", Icon: icons.Image, Label: l.CardToJPEG(), Target: ToJPEG}
		if allJPEG {
			other = DropAction{ID: "topng", Icon: icons.Image, Label: l.CardToPNG(), Target: ToPNG}
		}
		return withShare(
			DropAction{ID: "fit1m", Icon: icons.Shrink, Label: l.CardFit1M(), Target: ToFit1M},
			DropAction{ID: "topdf", Icon: icons.PDF, Label: pdfLabel, Sub: pdfSub, Target: pdfTarget},
			other,
		)
	case ClassPDFs:
		return withShare(
			DropAction{ID: "toword", Icon: icons.Doc, Label: l.CardToWord(), Target: ToWord},
			DropAction{ID: "topng", Icon: icons.Image, Label: l.DropPagesAsImages(), Target: ToPNG},
			ZipAction(l, len(paths)),
		)
	case ClassArchives:
		sub := filepath.Base(paths[0])
		if len(paths) > 1 {
			sub = l.DropCountItems(len(paths))
		}
		return withShare(
			DropAction{ID: "extract", Icon: icons.Unzip, Label: l.CardExtract(), Sub: sub, Target: ToExtract},
		)
	}
	return withShare(ZipAction(l, len(paths)))
}

// ZipAction builds the 打成 zip cell; its subtitle previews the count the
// archive name will carry.
func ZipAction(l locales.Messages, n int) DropAction {
	sub := ""
	if n > 1 {
		sub = l.DropCountItems(n)
	}
	return DropAction{ID: "zip", Icon: icons.Zip, Label: l.CardZip(), Sub: sub, Target: ToZip}
}

// DropCountTextIn says the count in the language of l: 「3 张图片」,
// 「1 个压缩包」, 「2 个 PDF」, 「2 项」 for anything mixed.
func DropCountTextIn(l locales.Messages, n int, class DropClass) string {
	if n == 0 {
		return ""
	}
	switch class {
	case ClassImages:
		return l.DropCountImages(n)
	case ClassPDFs:
		return l.DropCountPDFs(n)
	case ClassArchives:
		return l.DropCountArchives(n)
	}
	return l.DropCountItems(n)
}

// dropZoneShow answers whether the dragged files become the drop zone
// (needH then). Design §1: only a drag that began while the panel was
// already open on the tools page keeps the grid and routes drops to the
// cards; a drag that opens the panel always gets the zone, whatever tab
// the panel shows.
func (f *Feature) dropZoneShow() (on bool, need int) {
	if f.host.DragOpenTools() {
		return false, 0
	}
	return true, DropZoneNeedH()
}

// Snap answers which files the zone should show, updating the drag's
// dropZoneState. Order matters: the pointer check runs before any
// pasteboard read, so a drag merely passing over the notch strip never
// touches the board. While the drag is in flight the files come from the
// board, refetched only when its changeCount moved; classification rides
// the same cache. Once the flag falls the cached files keep answering for
// dropHoldGrace — or until the drop is consumed — so the release frame
// still builds the cells it needs. Rakko's own drag-out, a drag carrying
// no files, and a release outside the panel all answer nil. The debug pin
// RAKKO_DEBUG_DROP_FILES skips the monitor: it makes the rakko build the
// drop zone for a fixed file list, for screenshots and smoke tests.
func (f *Feature) Snap(over bool) []string {
	d := &f.drop
	d.on = false
	if f.host.HomeTakesNoDrop() {
		// The home page is 此刻, not a target: a file dragged over it gets
		// no zone and no drop, and any picture an earlier page left goes.
		had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded || d.frozen || d.done
		*d = dropZoneState{serial: d.serial, classSeq: d.classSeq + 1}
		if had {
			f.publishDropContent()
		}
		return nil
	}
	if f.host.OwnDrag() {
		// Rakko's own drag-out writes the pasteboard too. It is not an
		// incoming drag, and a set an earlier drop left must not linger.
		had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded || d.frozen || d.done
		*d = dropZoneState{serial: d.serial, classSeq: d.classSeq + 1}
		if had {
			f.publishDropContent()
		}
		return nil
	}
	// The catch outlives the drop: the otter holds the file, then sinks
	// back under the row's edge, and the zone goes with the last frame.
	// The file itself is already in the tray — the hold only keeps the
	// picture that shows it being caught. A new drag takes over at once.
	newDrag := f.host.Dragging() && d.serial != f.host.DragSerial()
	if !d.catchAt.IsZero() && f.CatchOn(time.Now()) && !newDrag {
		d.on, _ = f.dropZoneShow()
		return d.files
	}
	if raw := os.Getenv("RAKKO_DEBUG_DROP_FILES"); raw != "" {
		if !slices.Equal(d.files, dropDebugFiles()) {
			d.files = dropDebugFiles()
			f.StartDropClassify(d.files)
		}
		if len(d.files) > 0 {
			d.on, _ = f.dropZoneShow()
			return d.files
		}
	} else if !f.host.Dragging() && !d.loaded && !d.frozen {
		d.files = nil
	}
	// The release freezes the shown set: the pasteboard's changeCount bumps
	// while the monitor still reports the drag, and a fresh drag's serial
	// change can land before an answered drop is delivered — neither may
	// swap or discard the cells the user released on. The freeze holds the
	// same files until the drop lands (done) or the hold expires.
	if d.frozen {
		if d.done || len(d.files) == 0 || (d.until.IsZero() || time.Now().After(d.until)) {
			had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded
			d.frozen = false
			*d = dropZoneState{classSeq: d.classSeq + 1}
			if had {
				f.publishDropContent()
			}
			return nil
		}
		if f.host.HasWindow() {
			p := f.seams.CursorPoint()
			if !geometry.Contains(p, f.host.PanelDropRect()) {
				had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded
				d.frozen = false
				*d = dropZoneState{classSeq: d.classSeq + 1}
				if had {
					f.publishDropContent()
				}
				return nil // released outside the panel: nothing to deliver
			}
		}
		d.on, _ = f.dropZoneShow()
		return d.files
	}
	if f.host.Dragging() {
		if d.serial != f.host.DragSerial() {
			*d = dropZoneState{serial: f.host.DragSerial(), classSeq: d.classSeq + 1}
		}
		inside := over || !f.host.HasWindow()
		if !inside {
			p := f.seams.CursorPoint()
			inside = geometry.Contains(p, f.host.PanelDropRect())
		}
		if !inside {
			// The drag left the panel: no cells are under it, so the held
			// set must not keep painting the tools page. Re-entering reads
			// the board again below.
			had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded
			d.files, d.class, d.loaded = nil, 0, false
			d.classSeq++
			if had {
				f.publishDropContent()
			}
			return nil
		}
		// Once the zone has files its picture is the snapshot the user aims
		// at; only an empty zone tracks board changes (promised files can
		// arrive late). A count change on a loaded zone is the release's
		// rewrite — freeze instead of swapping cells under the pointer.
		if count := f.dragFilesChange(); !d.loaded || (count != d.count && len(d.files) == 0) {
			d.count, d.loaded = count, true
			d.files = f.dragFiles()
			f.StartDropClassify(d.files)
		} else if len(d.files) > 0 && count != d.count {
			d.frozen = true
			d.until = time.Now().Add(dropHoldGrace)
			d.on, _ = f.dropZoneShow()
			return d.files
		}
		if len(d.files) == 0 {
			return nil
		}
		d.on, _ = f.dropZoneShow()
		return d.files
	}
	// The drag flag fell: keep serving this session's files briefly so a
	// release already answered but not yet rendered still finds its cell.
	// The serial check is dropped: a new drag starting inside grace must
	// not discard a drop the old session already accepted.
	if d.done {
		// The drop was consumed: nothing is left to deliver, so the set
		// does not outlive its own drop (a held set would keep the tools
		// page looking like a drag the user already finished).
		had := d.on || len(d.files) > 0 || d.class != 0 || d.loaded
		*d = dropZoneState{serial: d.serial, classSeq: d.classSeq + 1}
		if had {
			f.publishDropContent()
		}
		return nil
	}
	if len(d.files) == 0 {
		return nil
	}
	if d.until.IsZero() {
		d.until = time.Now().Add(dropHoldGrace)
	} else if time.Now().After(d.until) {
		return nil
	}
	if f.host.HasWindow() {
		p := f.seams.CursorPoint()
		if !geometry.Contains(p, f.host.PanelDropRect()) {
			return nil // released outside the panel: nothing to deliver
		}
	}
	d.frozen = true // the drag ended: this set is final until delivered
	d.on, _ = f.dropZoneShow()
	return d.files
}

// dragFiles is the pasteboard's dragged paths, from the Windows offer when
// that is how this platform delivers them.
func (f *Feature) dragFiles() []string {
	if f.seams.DragFiles != nil {
		if f.host.HasWindow() {
			return f.seams.DragFiles()
		}
		if !FilesFromOffer {
			return nil // headless never reads the real board
		}
	}
	if FilesFromOffer {
		return f.hoverOfferFiles
	}
	return nil
}

// dragFilesChange is the pasteboard's cheap serial.
func (f *Feature) dragFilesChange() int64 {
	if f.seams.DragFilesChange != nil {
		if f.host.HasWindow() {
			return f.seams.DragFilesChange()
		}
		if !FilesFromOffer {
			return 0
		}
	}
	if FilesFromOffer {
		return f.hoverOfferCount
	}
	return 0
}

// dropActionsKey compares the live action inputs by class and path order.
type dropActionsKey struct {
	class DropClass
	paths string
}

func dropActionsKeyFor(paths []string, class DropClass) dropActionsKey {
	return dropActionsKey{class: class, paths: strings.Join(paths, "\x00")}
}

// DropStage draws the content during a file drag: the 放入托盘 row, then
// the action cells, inside the fixed 396 × 174 box (154 of it used). The
// tray row and its drop target stay mounted; the action row follows the
// live path sequence and classification locally.
func (f *Feature) DropStage(paths []string, class DropClass) {
	initialPaths, initialClass := paths, class
	live := func() ([]string, DropClass) {
		p, c := f.DropFiles(), f.DropClass()
		if len(p) == 0 {
			return initialPaths, initialClass
		}
		return p, c
	}
	zone := ui.Column().Key("drop-zone").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(float32(DropZoneNeedH())), s.Gap(dropZoneGap))
	zone.Children(func() {
		f.dropTrayCell(paths)
		ui.DynamicOn(func() dropActionsKey {
			_ = f.DropContentRev()
			p, c := live()
			return dropActionsKeyFor(p, c)
		}, func(dropActionsKey) {
			p, c := live()
			if actions := DropActionsForIn(l10n.Loc(), p, c); len(actions) > 0 {
				f.dropActionRow(actions)
			}
		})
	})
}

// dropTrayCell is the 64pt 放入托盘 row: a file-icon well, the title and
// 保存引用，随时拖出, and up to three stacked thumbnails of the dragged
// files. It is a nested drop target, so releasing over it — the largest
// target — means 放入托盘 exactly like dropping on empty space. When the
// artwork is installed, the otter takes the thumbnails' place: it waits
// under the row's bottom edge and rises from it, the row clipping the rest
// away (see dropcatch.go).
func (f *Feature) dropTrayCell(paths []string) {
	st := f.newDropViewState()
	f.dropThumbsView = st.thumbs
	ui.OnCleanup(func() {
		if st.cancelFly != nil {
			st.cancelFly()
		}
		if st.cancelPhase != nil {
			st.cancelPhase()
		}
	})
	hot := ui.NewSignal(false)
	otter := f.dropOtterBase() != nil
	attrs := []s.Attr{
		s.Height(dropTrayH), s.Width(s.Fill), s.Radius(14), s.Gap(12), s.Align(s.Center),
		s.Background(func() s.Color {
			if hot.Get() {
				return accent16
			}
			return fill1
		}),
		s.BorderWidth(func() float32 {
			if hot.Get() {
				return 1.5
			}
			return 1
		}),
		s.BorderColor(func() s.Color {
			if hot.Get() {
				return accent.Alpha(0.9)
			}
			return s.RGBA(255, 255, 255, 0.08)
		}),
	}
	if otter {
		attrs = append(attrs, s.Padding(0, dropOtterSlot, 0, 16), s.Overflow(s.Clip))
	} else {
		attrs = append(attrs, s.Padding(0, 16, 0, 16))
	}
	row := ui.Row().Key("drop-tray").Style(attrs...).Label(l10n.Loc().DropPutInTray())
	row.OnPointerMove(func(x, y float32) {
		f.drop.pointerX, f.drop.pointerY = x, y
	})
	row.OnDataDrop(FileDropOptions, func(drop transfer.Drop) {
		hot.Set(false)
		f.drop.done = true
		if otter {
			f.startDropCatch(st)
		}
		f.host.Receive(drop.Data)
	})
	row.OnDataDragOver(func(_ transfer.Offer, in bool) {
		hot.Set(in)
	})
	row.Children(func() {
		ui.Row().Style(s.Width(34), s.Height(34), s.Radius(10), s.Background(fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.TrayNav).Style(s.Width(18), s.Height(18), s.TextColor(ink))
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
			f.host.PanelLabel(nil, l10n.Loc().DropPutInTray(), 13, 600).Style(s.TextColor(ink))
		})
		ui.Box().Style(s.Grow(1))
		if otter {
			// No stack beside the otter; the catch's flight still shows
			// the first thumbnail, so keep the cache warm for it.
			f.dropThumbs(paths)
			f.dropOtter(hot, st)
			f.dropCatchFile(paths, st)
		} else {
			f.dropThumbStack(paths, st)
		}
	})
}

// dropThumbStack draws up to dropMaxThumb overlapped thumbnails at the
// tray row's right edge, newest on top. A path with no decoded picture
// yet paints a tinted square; the stack fills in as decodes land.
func (f *Feature) dropThumbStack(paths []string, st *dropViewState) {
	show := paths[:min(len(paths), dropMaxThumb)]
	f.dropThumbs(show)
	ui.Row().Key("drop-stack").Style(s.Align(s.Center)).Children(func() {
		for i, p := range show {
			p := p
			attrs := []s.Attr{s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.BorderWidth(1.5), s.BorderColor(surface)}
			if i > 0 {
				attrs = append(attrs, s.Margin(0, 0, 0, -8)) // overlap like the design's stack
			}
			cell := ui.Row().Key(p).Style(attrs...)
			cell.Children(func() {
				ui.Show(func() bool {
					st.thumbs.Get()
					return f.dropThumbCache[p] != nil
				}, func() {
					ui.Image(func() ui.ImageSource {
						st.thumbs.Get()
						return f.dropThumbCache[p]
					}).Fit(ui.Cover).Key("bmp").Style(s.Width(26), s.Height(26))
				}, func() {
					ui.Box().Style(s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Background(fill3)).Children(func() {
						ui.Icon(icons.File).Style(s.Width(13), s.Height(13), s.TextColor(ink2))
					})
				})
			})
		}
	})
}

// dropActionRow lays out the action cells in one row of at most four
// equal columns, matching the design's grid; a shorter rule leaves the
// empty slots blank rather than stretching the cells wider.
func (f *Feature) dropActionRow(actions []DropAction) {
	busy := f.host.ConversionBusy()
	ui.Row().Key("drop-acts").Style(s.Width(s.Fill), s.Gap(dropZoneGap)).Children(func() {
		for _, act := range actions {
			f.dropActionCell(act, busy)
		}
		for range dropMaxCells - len(actions) {
			ui.Box().Style(s.Grow(1))
		}
	})
}

// dropActionCell is one action: an 84pt fill1 card with the 20pt glyph,
// the 12 semibold name and a 10pt ink3 subtitle. While the pointer drags
// over it the card takes the accent treatment — 16% accent fill, a 1.5pt
// inner stroke, a light spring to 1.03× — and it is its own drop target,
// so a release there runs the action instead of shelving the files. A
// running conversion greys the whole row: disabled, a cell's target is
// skipped by the drop router and the release falls through to the window
// as 放入托盘 — 「一次只跑一个任务」, same as the item menu.
func (f *Feature) dropActionCell(act DropAction, busy bool) {
	hot := ui.NewSignal(false)
	cell := ui.Column().Key("drop-act-"+act.ID).Style(
		s.Height(dropActionH), s.Grow(1), s.MinWidth(0), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Gap(6),
		s.Background(func() s.Color {
			if hot.Get() && !busy {
				return accent16
			}
			return fill1
		}),
		s.BorderWidth(func() float32 {
			if hot.Get() && !busy {
				return 1.5
			}
			return 0
		}),
		s.BorderColor(accent.Alpha(0.9)),
	).Label(act.Label)
	if f.host.HasWindow() {
		scale := ui.Spring(func() float32 {
			if hot.Get() && !busy {
				return 1.03
			}
			return 1
		}, ui.SpringOptions{Duration: 200 * time.Millisecond, Bounce: 0.15})
		cell.Style(s.Scale(func() float32 { return scale.Get() }))
	} else {
		cell.Style(s.Scale(func() float32 {
			if hot.Get() && !busy {
				return 1.03
			}
			return 1
		}))
	}
	cell.Children(func() {
		ui.Icon(act.Icon).Style(s.Width(20), s.Height(20), s.TextColor(ink))
		f.host.PanelLabel(nil, act.Label, 12, 600).Style(s.TextColor(ink))
		if act.Sub != "" {
			f.host.PanelLabel(nil, act.Sub, 10, 0).Style(s.TextColor(ink3))
		}
	})
	if busy {
		cell.Disabled(true).Style(s.Opacity(0.38))
	}
	cell.OnDataDrop(FileDropOptions, func(drop transfer.Drop) {
		hot.Set(false)
		f.RunDropAction(act, drop.Data)
	})
	cell.OnDataDragOver(func(_ transfer.Offer, in bool) {
		hot.Set(in)
	})
}

// RunDropAction executes the cell the files were released on. The set it
// acts on is the set the cells drew — f.drop.files — frozen at release so
// a board rewrite under the pointer can't swap the job; the drop data is
// the fallback for sources that never exposed paths mid-drag. AirDrop only
// opens the system sheet, isOCRCopy only fills the clipboard. Everything
// else drives the shell's conversion pipeline on items built from the
// paths: they are not shelved; only the outputs land in the tray, front
// and selected, so the panel settles on the tray page.
func (f *Feature) RunDropAction(act DropAction, data transfer.Data) {
	f.received = true
	f.drop.done = true
	files := f.drop.files
	if len(files) == 0 {
		var err error
		if files, err = data.Files(); err != nil || len(files) == 0 {
			f.host.ShowTrayTab()
			f.AcceptDrop(data)
			return
		}
	}
	f.RunDropActionFiles(act, files, data)
}

// RunDropActionFiles is RunDropAction with the file set decided by the
// caller: the pin windows' drops never pass through f.drop.files (their
// drag is its own), so they hand the paths over directly. A release whose
// action cannot run — the pipeline is busy or the convert job fails to
// start — still shelves the files rather than losing them.
func (f *Feature) RunDropActionFiles(act DropAction, files []string, data transfer.Data) {
	if act.IsOCRCopy {
		// 识别文字并复制：产出是剪贴板，不进托盘，页面留在原地。
		f.host.CopyDroppedText(files)
		return
	}
	f.host.ShowTrayTab()
	if act.IsShare {
		if err := f.host.Share(files, nil); err != nil {
			f.host.Report(err)
		}
		return
	}
	if !f.host.RunDropTarget(files, act.Target) {
		// The pipeline refused — busy with a job, or its own already-
		// reported failure — so the files go to the tray like a release
		// on a cell that could not run, instead of vanishing on the drop.
		f.AcceptDrop(data)
	}
}

// AcceptDrop marks the drag's drop consumed and stores it through the
// shell's plain receive path.
func (f *Feature) AcceptDrop(data transfer.Data) error {
	f.drop.done = true
	return f.host.Receive(data)
}

// dropThumbs caches one thumbnail per dragged path for the tray row's
// stack, keyed by path since the files are not rakko items. Picture files
// decode off the main thread; everything else takes its Finder icon.
// Each frame drops entries for paths no longer dragged in, keeping the
// cache bounded by the handful of files a drag carries.

// dropThumbs answers the cached thumbnails for paths in order (nil for
// undecoded or undecodable), starting decodes for new paths. Headless
// renders never start work — no window to repaint into.
func (f *Feature) dropThumbs(paths []string) []*ui.Bitmap {
	for k := range f.dropThumbCache {
		if !slices.Contains(paths, k) {
			delete(f.dropThumbCache, k)
		}
	}
	for k := range f.dropThumbBusy {
		if !slices.Contains(paths, k) {
			// The path left the stack mid-decode: removing the busy mark is
			// what stops finishDropThumb from writing the now-unwanted
			// result back into the cache.
			delete(f.dropThumbBusy, k)
		}
	}
	out := make([]*ui.Bitmap, len(paths))
	for i, p := range paths {
		if b, ok := f.dropThumbCache[p]; ok {
			out[i] = b
			continue
		}
		f.startDropThumb(p)
	}
	return out
}

// startDropThumb begins decoding path's thumbnail; the picture decode
// runs off the main thread, the Finder-icon fallback on it, and the
// result lands through a window update. At most photo.MaxConcurrentThumbs run
// at once — a full lane retries next frame instead of queueing, same as
// the tray thumbnails.
func (f *Feature) startDropThumb(path string) {
	if !f.host.WindowReady() || f.dropThumbBusy[path] != 0 {
		return
	}
	if f.dropThumbActive >= photo.MaxConcurrentThumbs {
		return
	}
	f.dropThumbSeq++
	seq := f.dropThumbSeq
	f.dropThumbBusy[path] = seq
	f.dropThumbActive++
	f.seams.Work(func() {
		var bmp *ui.Bitmap
		if img := photo.DecodeThumb(path); img != nil {
			bmp = ui.NewBitmap(img)
		}
		f.host.UpdatePanel(func() { f.finishDropThumb(path, bmp, seq) })
	})
}

// finishDropThumb runs on the main thread through the dispatch seam: it
// writes the decoded bitmap unless the path's busy mark was cleared (the
// path left the stack mid-decode) or replaced (a newer decode for the same
// path owns it — the stale result must not evict that slot).
func (f *Feature) finishDropThumb(path string, bmp *ui.Bitmap, seq int) {
	f.dropThumbActive--
	if f.dropThumbBusy[path] != seq || f.host.Quitting() {
		return
	}
	delete(f.dropThumbBusy, path)
	if bmp == nil {
		if icon := f.seams.FileIcon(path, 26); len(icon) > 0 {
			bmp, _ = ui.DecodeBitmap(icon)
		}
	}
	f.dropThumbCache[path] = bmp
	if v := f.dropThumbsView; v != nil {
		v.Set(v.Peek() + 1)
	}
}

// Received reports whether the edge-opened panel already took content.
func (f *Feature) Received() bool { return f.received }

// ResetReceived starts a fresh opening's edge-session state.
func (f *Feature) ResetReceived() { f.received = false }

// MarkReceived records that the app took content from a drop.
func (f *Feature) MarkReceived() { f.received = true }
