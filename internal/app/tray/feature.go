package tray

// The tray feature: the tray page's rows, the item menu, the drop zone,
// the shake-summoned basket and the "添加到 Rakko" receiver. The shell keeps
// the page chrome, the store, the selection and the drag session; the
// feature names the rows and decides what a row's menu and a drop run.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

// TileH and TileArt are the tray grid's own measurements: one 85pt tile
// holding a 40pt thumbnail, four to a page height.
const (
	TileH   = 85
	TileArt = 40
	// ClipRowH is one clipboard list row.
	ClipRowH = 30
)

// Feature is the tray's rows, menu and state.
type Feature struct {
	host  Host
	seams Seams

	// appIcons caches clipboard rows' source-app icons by bundle id.
	appIcons map[string]*ui.Bitmap
	// reveal is the row a keyboard move must keep in view.
	reveal string
	// menuHoldSel is the selection drawn while a native menu is up (Windows
	// repaints the owner behind its modal loop); menuWasOpen drives the
	// monitor's reset.
	menuHoldSel map[string]bool
	menuHoldSet bool
	menuWasOpen bool
	// dragOutIDs are the tray items the drag in flight carries out.
	dragOutIDs []string
	// serviceFlashGen owns the service flash's auto-hide timer.
	serviceFlashGen int

	// view is the mounted rows' selection revision; basketView is the
	// mounted shake card's state; dropThumbsView wakes the mounted drop
	// row's stack when an asynchronous thumbnail lands; dropRev publishes
	// the live drop paths and class to the mounted drop zone's local parts.
	view           *trayViewState
	basketView     *basketViewState
	dropThumbsView *ui.Signal[int]
	dropRev        *ui.Signal[int]

	// received is true once a drag-opened panel took content; the shell
	// keeps such a panel open instead of folding it back.
	received bool
	// drop is the drop zone's memory of the drag in flight.
	drop dropZoneState
	// tray is the menu-bar item; nil before Install.
	tray *mygo.Tray
	// basket is the shake-summoned drop card.
	basket basketState
	// hoverOffer* is the Windows OLE offer a frame saw; hoverWaitUntil is
	// the grace an edge-opened panel waits for its first offer.
	hoverOfferSerial int64
	hoverOfferCount  int64
	hoverOfferFiles  []string
	hoverOfferKnown  bool
	hoverWaitUntil   time.Time

	// dropThumb* cache the drag's thumbnails for the tray row's stack:
	// one picture per path, the decode generation in flight and how many
	// decoders run now (capped at photo.MaxConcurrentThumbs).
	dropThumbCache  map[string]*ui.Bitmap
	dropThumbBusy   map[string]int
	dropThumbSeq    int
	dropThumbActive int
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with the OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	return &Feature{
		host:           host,
		seams:          seams.withDefaults(),
		appIcons:       map[string]*ui.Bitmap{},
		dropThumbCache: map[string]*ui.Bitmap{},
		dropThumbBusy:  map[string]int{},
	}
}

// Items is the tray page's list: everything but captures hidden from the
// tray (OffTray, or a drag-out removal still in its grace); pinned first.
func (f *Feature) Items() []store.Item {
	s := f.host.Store()
	if s == nil {
		return nil
	}
	var pinned, rest []store.Item
	for _, it := range s.Items {
		// 托盘页的移除对剪贴板收录只做到「不在托盘显示」：标了 OffTray 的
		// 项目仍留在剪贴板页，托盘不再列出。
		if it.OffTray || f.host.IsLeaving(it) {
			continue
		}
		// 设计决定：剪贴板收录的文字只属于剪贴板标签；托盘放文件、
		// 文件夹、图片（含剪贴板截图）以及拖入/服务收录/置顶的文字。
		if it.Source == store.SourceClipboard && it.Kind == store.KindText && !it.Pinned {
			continue
		}
		if it.Pinned {
			pinned = append(pinned, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(pinned, rest...)
}

// Reveal marks the row a keyboard move must keep in view.
func (f *Feature) Reveal(id string) { f.reveal = id }

// ClearReveal forgets that row.
func (f *Feature) ClearReveal() { f.reveal = "" }

// MenuHoldSet reports whether a native menu is holding a selection.
func (f *Feature) MenuHoldSet() bool { return f.menuHoldSet }

// HoldSelection draws these ids while a native menu is up.
func (f *Feature) HoldSelection(ids map[string]bool) {
	f.menuHoldSel = ids
	f.menuHoldSet = true
	f.bumpTraySelection()
}

// ClearMenuHold releases the held selection.
func (f *Feature) ClearMenuHold() {
	if !f.menuHoldSet && f.menuHoldSel == nil {
		return
	}
	f.menuHoldSet = false
	f.menuHoldSel = nil
	f.bumpTraySelection()
}

// MenuSettled advances the monitor's view of the native menu: while it is
// up the selection stays as it was when the menu opened; once it closes the
// held selection is dropped and the panel repaints.
func (f *Feature) MenuSettled(open bool) {
	if open {
		f.menuWasOpen = true
		return
	}
	if !f.menuWasOpen {
		return
	}
	f.menuWasOpen = false
	f.ClearMenuHold()
	f.host.InvalidatePanel()
}

// MarkDropConsumed records that a release found its action.
func (f *Feature) MarkDropConsumed() { f.drop.done = true }

// ForgetHoverOffer drops the last offer's files when the drag ends.
func (f *Feature) ForgetHoverOffer() {
	f.hoverOfferKnown = false
	f.hoverOfferFiles = nil
}

// WarmAppIcon resolves a clipboard row's source icon now, off the frame
// that first draws the row.
func (f *Feature) WarmAppIcon(bundle string) { f.clipAppIcon(bundle) }

// AppIcon is the cached icon of a bundle id, resolving it on first ask.
func (f *Feature) AppIcon(bundle string) *ui.Bitmap { return f.clipAppIcon(bundle) }

// StartRowDrag begins a row's drag-out: the shell's own-drag session, the
// item set the transfer carries, and for a tray row the removal ids.
func (f *Feature) StartRowDrag(item store.Item, trayOwned bool) transfer.Data {
	f.host.BeginOwnDrag()
	f.TakeOver()
	f.host.InvalidatePanel()
	items := f.dragItems(item)
	if trayOwned {
		f.dragOutIDs = f.dragOutIDs[:0]
		for _, it := range items {
			f.dragOutIDs = append(f.dragOutIDs, it.ID)
		}
	} else {
		f.dragOutIDs = nil
	}
	return f.host.DragData(items)
}

// DragCompleted ends a row's drag-out: a landed tray drag counts one take,
// hides the dragged rows under the remove-after-drag setting, and folds
// the panel; a clipboard row only folds it. A failed drag is reported.
func (f *Feature) DragCompleted(r transfer.Result) {
	f.host.EndOwnDrag()
	ids := f.dragOutIDs
	f.dragOutIDs = nil
	if r.Err != nil {
		f.host.Report(r.Err)
		return
	}
	if r.Canceled || r.Operation == transfer.None {
		return
	}
	if ids != nil {
		f.host.WeeklyTrayTake()
	}
	f.host.LeaveTray(ids, time.Now())
	f.host.HidePanel()
}

// dragItems is what dragging item carries: every selected item still on
// disk when item is part of a multi-item selection, otherwise item alone.
func (f *Feature) dragItems(item store.Item) []store.Item {
	sel := f.host.Selection()
	if !sel.Has(item.ID) || sel.Count() < 2 {
		return []store.Item{item}
	}
	var items []store.Item
	for _, it := range sel.Chosen(f.host.VisibleItems()) {
		if !it.Missing {
			items = append(items, it)
		}
	}
	return items
}
