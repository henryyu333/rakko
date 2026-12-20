package shell

// The tray feature's shell-side glue: the lazily created feature and the
// host calls its rows, menu and drag-outs make.

import (
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	appcompanion "rakko/internal/app/companion"
	appfileops "rakko/internal/app/fileops"
	apptray "rakko/internal/app/tray"
	"rakko/internal/selection"
	"rakko/internal/store"
	"rakko/internal/weekly"
)

// trayFeature is the tray page's rows, menu and state, created on first
// use.
func (a *rakko) trayFeature() *apptray.Feature {
	if a.trayF == nil {
		a.trayF = apptray.NewWithSeams(a, a.seam().TraySeams())
	}
	return a.trayF
}

// The tray Host contract, as the shell implements it.

// Selection is the panel's shared list selection.
func (a *rakko) Selection() *selection.Set { return &a.selection }

// VisibleItems is the list the current page shows and acts on.
func (a *rakko) VisibleItems() []store.Item { return a.visibleItems() }

// IsLeaving reports an item dragged out and waiting to be removed.
func (a *rakko) IsLeaving(it store.Item) bool { return a.isLeaving(it) }

// MenuOpen reports whether a native context menu is up.
func (a *rakko) MenuOpen() bool { return a.seam().MenuOpen(a) }

// SetPinned pins or unpins every listed item.
func (a *rakko) SetPinned(items []store.Item, pinned bool) { a.setPinned(items, pinned) }

// RemoveFromTray removes items as the tray page's 移除 does.
func (a *rakko) RemoveFromTray(items []store.Item) { a.removeFrom(items, pageTray) }

// RemoveFromClipboard removes items as the clipboard page's 移除 does.
func (a *rakko) RemoveFromClipboard(items []store.Item) { a.removeFrom(items, pageClipboard) }

// ClipSearch is the clipboard page's search text.
func (a *rakko) ClipSearch() string { return a.search }

// FileThumbnail is the cached thumbnail of a stored item, if decoded.
func (a *rakko) FileThumbnail(item store.Item) *ui.Bitmap {
	return a.fileopsFeature().Thumbnail(item)
}

// ThumbnailRev publishes thumbnail cache changes to mounted tiles/rows.
func (a *rakko) ThumbnailRev() int {
	return a.fileopsFeature().ThumbnailRevision()
}

// SettingsBroken is true while settings.json could not be read.
func (a *rakko) SettingsBroken() bool { return a.settingsBroken }

// ExcludeClipboardApp stops recording copies from a bundle id.
func (a *rakko) ExcludeClipboardApp(bundle string) { a.excludeClipboardApp(bundle) }

// OpenPaths opens paths with their default app.
func (a *rakko) OpenPaths(paths []string) {
	for _, p := range paths {
		if err := mygo.Shell.OpenPath(p); err != nil {
			a.report(err)
			return
		}
	}
}

// ShowInFinder reveals paths in the file manager.
func (a *rakko) ShowInFinder(paths []string) {
	for _, p := range paths {
		mygo.Shell.ShowItemInFolder(p)
	}
}

// Preview shows paths in the system's quick-look panel.
func (a *rakko) Preview(paths []string) { a.previewPaths(paths) }

// Share offers paths and texts to the system's nearby sheet.
func (a *rakko) Share(paths, texts []string) error { return a.seam().ShareNearby(paths, texts) }

// FileMenu is the file operations' submenu.
func (a *rakko) FileMenu(m *ui.Menu, items []store.Item) { a.fileopsFeature().Menu(m, items) }

// Renameable reports an item the 重新命名 window can act on.
func (a *rakko) Renameable(item store.Item) bool { return a.fileopsFeature().Renameable(item) }

// OpenRename opens the 重新命名 window on items.
func (a *rakko) OpenRename(items []store.Item) { a.fileopsFeature().OpenRename(items) }

// CaptureTextBusy reports a running recognition for the item.
func (a *rakko) CaptureTextBusy(item store.Item) bool { return a.captureFeature().Busy(item) }

// CopyRecognizedText recognizes the picture and copies the text.
func (a *rakko) CopyRecognizedText(item store.Item) { a.captureFeature().CopyRecognizedText(item) }

// Remove hides or deletes items as the current page's 移除 does.
func (a *rakko) Remove(items []store.Item) { a.remove(items) }

// PointerDrag is true while a pointer drag session is live.
func (a *rakko) PointerDrag() bool { return a.pointerDrag }

// TogglePanel opens or collapses the panel, the menu-bar item's click.
func (a *rakko) TogglePanel() { a.toggle() }

// TrayMenu builds the menu-bar item's right-click menu.
func (a *rakko) TrayMenu() *mygo.Menu { return a.trayMenu() }

// EndOwnDrag closes Rakko's own drag session.
func (a *rakko) EndOwnDrag() {
	a.ownDrag = false
	a.invalidatePanelView()
}

// WeeklyTrayTake counts one tray take in the weekly report.
func (a *rakko) WeeklyTrayTake() { a.weeklyEvent(weekly.EventTrayTake) }

// LeaveTray hides dragged-out items now that they landed.
func (a *rakko) LeaveTray(ids []string, now time.Time) { a.leaveTray(ids, now) }

// HidePanel collapses the notch panel after a drag-out lands.
func (a *rakko) HidePanel() { a.hide(hidePassive) }

// Receive stores a plain drop through the app's intake path.
func (a *rakko) Receive(data transfer.Data) error { return a.receive(data) }

// OwnDrag is true while Rakko itself is dragging an item out.
func (a *rakko) OwnDrag() bool { return a.ownDrag }

// DragOpenTools reports a drag that began over the open tools page.
func (a *rakko) DragOpenTools() bool { return a.dragOpenTools }

// DragSerial identifies the drag session.
func (a *rakko) DragSerial() int64 { return a.dragSerial }

// EdgeOpened reports a panel opened by a drag reaching the notch.
func (a *rakko) EdgeOpened() bool { return a.edgeOpened }

// HomeTakesNoDrop reports the home page on screen, which takes no drop.
func (a *rakko) HomeTakesNoDrop() bool { return a.homeTakesNoDrop() }

// PanelDropRect is the panel's drop area on screen.
func (a *rakko) PanelDropRect() mygo.Rectangle { return a.panelDropRect() }

// PanelContentWidth is the page content box's width.
func (a *rakko) PanelContentWidth() float32 { return contentW }

// ConversionBusy reports a running conversion job.
func (a *rakko) ConversionBusy() bool { return a.fileops != nil && a.fileops.Busy() }

// RunDropTarget runs the conversion pipeline for dropped files.
func (a *rakko) RunDropTarget(files []string, target apptray.Target) bool {
	items := make([]store.Item, len(files))
	for i, p := range files {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		_, missing := os.Stat(p)
		items[i] = store.Item{ID: "drop-" + p, Kind: store.KindFile, Path: p, Missing: missing != nil}
	}
	return a.fileopsFeature().Start(items, fileTarget(target))
}

// fileTarget maps the tray's action target to the file operations' own.
func fileTarget(t apptray.Target) appfileops.Target {
	switch t {
	case apptray.ToJPEG:
		return appfileops.ToJPEG
	case apptray.ToHEIC:
		return appfileops.ToHEIC
	case apptray.ToPNG:
		return appfileops.ToPNG
	case apptray.ToPDF:
		return appfileops.ToPDF
	case apptray.ToWord:
		return appfileops.ToWord
	case apptray.ToMergedPDF:
		return appfileops.ToMergedPDF
	case apptray.ToZip:
		return appfileops.ToZip
	case apptray.ToLarge:
		return appfileops.ToLarge
	case apptray.ToMedium:
		return appfileops.ToMedium
	case apptray.ToSmall:
		return appfileops.ToSmall
	case apptray.ToFit500:
		return appfileops.ToFit500
	case apptray.ToFit1M:
		return appfileops.ToFit1M
	case apptray.ToFit2M:
		return appfileops.ToFit2M
	case apptray.ToFit5M:
		return appfileops.ToFit5M
	case apptray.ToExtract:
		return appfileops.ToExtract
	}
	return appfileops.ToJPEG
}

// CopyDroppedText recognizes the pictures' text and puts it on the
// clipboard.
func (a *rakko) CopyDroppedText(files []string) { a.captureFeature().CopyDroppedText(files) }

// Otter is one picture of the brand otter, nil without the artwork.
func (a *rakko) Otter(pose apptray.OtterPose) *ui.Bitmap {
	f := a.companionFeature()
	switch pose {
	case apptray.OtterCaught:
		return f.Image(appcompanion.PetCaught)
	case apptray.OtterReady:
		return f.Image(appcompanion.PetReady)
	case apptray.OtterWait:
		return f.Image(appcompanion.PetWait)
	}
	return f.Image(appcompanion.PetIdle)
}
