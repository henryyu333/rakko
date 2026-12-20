package shell

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	apptray "rakko/internal/app/tray"
	"rakko/internal/filekind"
	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// clipWriter is where Rakko's own copies go. Production uses the system
// clipboard; tests substitute a recorder so copying can be exercised
// without a running app (mygo's clipboard needs App.Run).
type clipWriter interface {
	writeText(text string) error
	writeImage(png []byte) error
}

// systemClipboard is the production clipWriter.
type systemClipboard struct{}

func (systemClipboard) writeText(text string) error {
	return mygo.Clipboard.Write(transfer.TextData(text))
}

func (systemClipboard) writeImage(png []byte) error { return mygo.Clipboard.WriteImage(png) }

// writer is where a copy goes: the system clipboard unless a test
// substituted a recorder (a.write).
func (a *rakko) writer() clipWriter {
	if a.write != nil {
		return a.write
	}
	return systemClipboard{}
}

// ocrClipLabel is what an OCR row's source reads, in the row meta line and
// the toolbar's app name lookup.
func (a *rakko) ocrClipLabel() string { return a.appLoc().ItemCaptureText() }

// copyText puts text on the clipboard without recording it again and
// reports whether the write went through; callers that hide the rakko
// afterwards use it to stay open when the copy failed.
func (a *rakko) copyText(text string) bool {
	if err := a.writer().writeText(text); err != nil {
		a.report(err)
		return false
	}
	a.clip.SkipCurrent()
	a.toastStatus(a.appLoc().ItemCopied(), time.Now().Add(3*time.Second), statusOK)
	return true
}

// copyItem puts one item on the clipboard as ⌘C on it would: text as text,
// an image as PNG. It reports whether it copied; a failure is reported.
func (a *rakko) copyItem(item store.Item) bool {
	switch {
	case item.Kind == store.KindText:
		return a.copyText(item.Text)
	case filekind.Convertible(item):
		png, err := itemPNG(item)
		if err != nil {
			a.report(err)
			return false
		}
		if err := a.writer().writeImage(png); err != nil {
			a.report(err)
			return false
		}
		a.clip.SkipCurrent()
		a.toastStatus(l10n.OSText(a.appLoc().ItemCopiedImage(), a.appLoc().ItemCopiedImageWin()), time.Now().Add(3*time.Second), statusOK)
		return true
	}
	a.report(errors.New(a.appLoc().ItemNotCopyable()))
	return false
}

// copyTrayImage is ⌘C on the tray page: exactly one selected picture goes
// on the clipboard as PNG. Text and plain files keep the tray's existing
// single-click/⌘C behavior (text copies on click; files drag out).
func (a *rakko) copyTrayImage() {
	items := a.selection.Chosen(a.visibleItems())
	if len(items) == 1 && filekind.Convertible(items[0]) {
		a.copyItem(items[0])
	}
}

// pngSignature is the 8-byte PNG file header.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// itemPNG returns the item's picture as PNG bytes. Managed screenshots are
// PNG already, and so are PNG files; every other image format ImageIO can
// read is re-encoded once, so the clipboard always carries PNG data.
func itemPNG(item store.Item) ([]byte, error) {
	b, err := os.ReadFile(item.Path)
	if err != nil {
		return nil, err
	}
	if item.Kind == store.KindImage || bytes.HasPrefix(b, pngSignature) {
		return b, nil
	}
	tmp, err := os.CreateTemp("", "rakko-copy-*.png")
	if err != nil {
		return nil, err
	}
	name := tmp.Name()
	tmp.Close()
	defer os.Remove(name)
	if err := platform.ConvertImage(item.Path, name, platform.FormatPNG); err != nil {
		return nil, err
	}
	return os.ReadFile(name)
}

// setPinned pins or unpins every target; each item is saved on its own
// (the store's API), and the first failure stops the rest and is reported.
func (a *rakko) setPinned(items []store.Item, pinned bool) {
	for _, it := range items {
		if err := a.store.SetPinned(it.ID, pinned); err != nil {
			a.report(err)
			return
		}
	}
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// appName resolves and caches the display name of a bundle identifier. The
// context menu's exclude item must read the same when the menu opens and
// when it is chosen, so a name resolved once cannot change under it, and
// the lookup (running apps, then the bundle on disk) runs once per app.
func (a *rakko) appName(bundleID string) string {
	if bundleID == store.SourceOCR {
		return a.ocrClipLabel()
	}
	if bundleID == store.SourceShot {
		return a.appLoc().ShotSource()
	}
	if name, ok := a.appNames[bundleID]; ok {
		return name
	}
	name := platform.AppName(bundleID)
	if name == "" {
		name = bundleID
	}
	if a.appNames == nil {
		a.appNames = map[string]string{}
	}
	a.appNames[bundleID] = name
	return name
}

// excludeClipboardApp stops recording copies from bundleID: the identifier
// is appended to the excludedApps setting and saved at once, so the
// clipboard module skips it from the next copy on. Disabled while
// settings.json could not be read, so a broken file is never overwritten.
func (a *rakko) excludeClipboardApp(bundleID string) {
	if bundleID == "" || a.settingsBroken {
		return
	}
	name := a.appName(bundleID)
	if !slices.Contains(a.settings.ExcludedApps, bundleID) {
		next := a.settings
		next.ExcludedApps = append(slices.Clone(a.settings.ExcludedApps), bundleID)
		if !a.applySettings(next) {
			return
		}
	}
	a.toastStatus(a.appLoc().ItemExcludedApp(name), time.Now().Add(3*time.Second), statusOK)
}

// removeExcludedApp takes bundleID out of the excludedApps setting — the
// per-row remove button of the Settings window's 排除的应用 list — and
// saves at once, so the clipboard module records the app from the next
// copy on. Every entry equal to it goes (case-insensitive, as Launch
// Services compares bundle identifiers). Disabled while settings.json
// could not be read, so a broken file is never overwritten.
func (a *rakko) removeExcludedApp(bundleID string) {
	if bundleID == "" || a.settingsBroken {
		return
	}
	next := a.settings
	next.ExcludedApps = slices.DeleteFunc(slices.Clone(a.settings.ExcludedApps),
		func(id string) bool { return strings.EqualFold(strings.TrimSpace(id), bundleID) })
	if slices.Equal(next.ExcludedApps, a.settings.ExcludedApps) {
		return
	}
	a.applySettings(next)
}

// remove takes items off the rakko; original files stay. A clipboard
// capture is only hidden from the page it is removed on while it still
// shows on the other one: the tray's 移除/清空 hides it from the tray
// (OffTray) and the clipboard's hides it from the clipboard (OffClip),
// each leaving the other page alone. Everything else — an item living on
// this page only, a capture already hidden from the other page, and a
// plain file — is deleted outright.
func (a *rakko) remove(items []store.Item) { a.removeFrom(items, a.currentPage().id()) }

// removeFrom is remove as done from page id.
func (a *rakko) removeFrom(items []store.Item, id pageID) {
	// What the tray page is showing is the one rule for "still reachable
	// from the tray" — its filter (OffTray, a drag-out in its grace,
	// unpinned clipboard text) is not copied here.
	onTray := make(map[string]bool, len(items))
	for _, it := range a.itemsFor(pageTray) {
		onTray[it.ID] = true
	}
	var hideTray, hideClip, del []string
	for _, it := range items {
		switch {
		case id == pageTray && it.Source == store.SourceClipboard && !it.OffClip:
			hideTray = append(hideTray, it.ID)
		case id == pageClipboard && !it.OffClip && onTray[it.ID]:
			hideClip = append(hideClip, it.ID)
		default:
			// A clipboard capture hidden from both pages would linger
			// invisible forever, so it is deleted like any other item.
			del = append(del, it.ID)
		}
	}
	hidden := 0
	if len(hideTray) > 0 {
		n, err := a.store.HideFromTray(hideTray)
		if err != nil {
			a.report(err)
		}
		hidden += n
	}
	if len(hideClip) > 0 {
		n, err := a.store.HideFromClipboard(hideClip)
		if err != nil {
			a.report(err)
		}
		hidden += n
	}
	n := 0
	if len(del) > 0 {
		var err error
		n, err = a.store.RemoveMany(del)
		if err != nil {
			// n > 0: removed and saved, but an image file could not be deleted.
			a.report(err)
		}
	}
	if hidden == 0 && n == 0 {
		return
	}
	for _, id := range del {
		a.fileopsFeature().InvalidateThumbnail(id)
	}
	a.selection.KeepExisting(a.visibleItems())
	a.notifySelection()
	a.syncClipSelection()
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
	a.syncCopyKey()
}

// previewPaths previews paths in the platform's preview panel.
func (a *rakko) previewPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	if err := platform.Preview(paths); err != nil {
		a.report(err)
	}
}

// togglePreview is Space while the rakko is in use: it closes an open
// preview, or previews the selected files and images.
func (a *rakko) togglePreview() {
	if platform.PreviewVisible() {
		platform.ClosePreview()
		return
	}
	if a.store == nil || !a.visible {
		return
	}
	paths, _ := apptray.Usable(a.selection.Chosen(a.visibleItems()))
	a.previewPaths(paths)
}
