package tray

// Test seams for the shell's integration tests: the shell drives a drag-out
// through these to place the ids the tray would have recorded and read the
// completion path its assertions name. Production code records them in
// StartRowDrag.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// CompleteDragForTest finishes a row drag carrying ids, the state a drag
// that started on the tray leaves behind.
func (f *Feature) CompleteDragForTest(ids []string, r transfer.Result) {
	f.dragOutIDs = ids
	f.DragCompleted(r)
}

// DragFilesForTest is the offer-aware file list Snap reads.
func (f *Feature) DragFilesForTest() []string { return f.dragFiles() }

// HoverOfferForTest is the Windows offer cache: known, its count and files.
func (f *Feature) HoverOfferForTest() (bool, int64, []string) {
	return f.hoverOfferKnown, f.hoverOfferCount, f.hoverOfferFiles
}

// SetHoverWaitUntilForTest arms or expires the offer grace.
func (f *Feature) SetHoverWaitUntilForTest(t time.Time) { f.hoverWaitUntil = t }

// SetBoardFilesForTest places the set the drag board would answer with, for
// a headless shell whose panel draws the zone without a real drag.
func (f *Feature) SetBoardFilesForTest(files []string) {
	f.drop.loaded, f.drop.count, f.drop.files = true, 0, files
	f.StartDropClassify(files)
}

// SetZoneFilesForTest places the set the zone shows and its class.
func (f *Feature) SetZoneFilesForTest(files []string, class DropClass) {
	f.drop.files, f.drop.class = files, class
	f.publishDropContent()
}

// SetZoneOnForTest forces the zone's drawn flag.
func (f *Feature) SetZoneOnForTest(on bool) {
	f.drop.on = on
	f.publishDropContent()
}

// ExpireZoneHoldForTest ends the release grace now.
func (f *Feature) ExpireZoneHoldForTest() { f.drop.until = time.Now().Add(-time.Second) }

// CatchDropForTest starts the otter's catch at a point in the row.
func (f *Feature) CatchDropForTest(x, y float32) { f.catchDrop(x, y) }

// SetZoneForTest places the zone's shown set, load mark and catch start.
func (f *Feature) SetZoneForTest(files []string, class DropClass, loaded bool) {
	f.drop.files, f.drop.class, f.drop.loaded = files, class, loaded
	f.publishDropContent()
}

// SetCatchNowForTest starts the catch at this moment.
func (f *Feature) SetCatchNowForTest() { f.drop.catchAt = time.Now() }

// SetReceivedForTest places the drag-opened panel's content flag.
func (f *Feature) SetReceivedForTest(v bool) { f.received = v }

// EndCatchForTest puts the catch past its retract, the state the tick after
// the animation sees.
func (f *Feature) EndCatchForTest() {
	f.drop.catchAt = time.Now().Add(-dropCatchFor - time.Millisecond)
}

// SetZoneDoneForTest marks the drag's drop consumed.
func (f *Feature) SetZoneDoneForTest() { f.drop.done = true }

// ZoneLoadedForTest reports the set's load mark.
func (f *Feature) ZoneLoadedForTest() bool { return f.drop.loaded }

// DropOtterBaseForTest is the artwork the row falls back to.
func (f *Feature) DropOtterBaseForTest() *ui.Bitmap { return f.dropOtterBase() }

// CatchHeldForTest is how long the otter keeps the file before it sinks.
func CatchHeldForTest() time.Duration { return dropCatchFly + dropCatchHold }

// DropZoneShownForTest is whether the zone would show and the height it
// asks for.
func (f *Feature) DropZoneShownForTest() (bool, int) { return f.dropZoneShow() }

// SetBasketForTest places the card's visual state without a window.
func (f *Feature) SetBasketForTest(shown, dropped, failed bool, msg string) {
	f.basket.shown, f.basket.dropped, f.basket.failed, f.basket.failMsg = shown, dropped, failed, msg
}

// BasketWindowForTest is the card's window, nil while closed.
func (f *Feature) BasketWindowForTest() *mygo.Window { return f.basket.win }

// SetBasketDroppedForTest flips the card to its confirmation face.
func (f *Feature) SetBasketDroppedForTest(v bool) { f.basket.dropped = v }

// InvalidateBasketForTest repaints the card.
func (f *Feature) InvalidateBasketForTest() {
	if f.basket.win != nil {
		f.basket.win.Invalidate()
	}
}

// SetBasketDeadlineForTest arms the card's display deadline.
func (f *Feature) SetBasketDeadlineForTest(t time.Time) { f.basket.hideAt = t }

// CloseBasketForTest tears the card down at once.
func (f *Feature) CloseBasketForTest() { f.closeBasket() }

// ArmServiceFlashForTest starts a flash generation and returns it.
func (f *Feature) ArmServiceFlashForTest() int {
	f.serviceFlashGen++
	return f.serviceFlashGen
}

// FlashMayHideForTest asks whether that generation may still hide.
func (f *Feature) FlashMayHideForTest(gen int) bool { return f.serviceFlashMayHide(gen) }
