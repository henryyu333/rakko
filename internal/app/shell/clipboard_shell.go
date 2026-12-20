package shell

// The clipboard feature's shell-side glue: the lazily created feature, the
// module the monitor ticks, the page's paste entries, and the host calls the
// recorder and the paste hand-off make.

import (
	"time"

	appclipboard "rakko/internal/app/clipboard"
	"rakko/internal/store"
)

// clipboardFeature is the pasteboard recorder and the paste flow, created on
// first use.
func (a *rakko) clipboardFeature() *appclipboard.Feature {
	if a.clip == nil {
		seams := a.seam()
		cs := seams.ClipboardSeams()
		cs.RunOnMain, cs.Work = seams.RunOnMain, seams.GoWork
		a.clip = appclipboard.NewWithSeams(a, cs)
	}
	return a.clip
}

// clipboardModule is the monitor tick for the recorder.
type clipboardModule struct{ host *rakko }

func (clipboardModule) live() bool { return false }

func (m clipboardModule) tick(now time.Time) {
	if m.host.clip != nil {
		m.host.clip.Tick(now)
	}
}

func (m clipboardModule) nextTick(now time.Time) time.Time {
	if m.host.clip == nil {
		return time.Time{}
	}
	return m.host.clip.NextTick(now)
}

// pasteClipSelection is the clipboard page's ⏎: the selected items (texts
// joined by line) are written to the clipboard and pasted into the app the
// panel was opened from.
func (a *rakko) pasteClipSelection() {
	a.clipboardFeature().Paste(a.selection.Chosen(a.visibleItems()))
}

// pasteClipIndex is the clipboard page's ⌘1..⌘9: the n-th item in the
// filtered display order, ignoring the selection. Out of range writes
// nothing, collapses nothing and sends no key.
func (a *rakko) pasteClipIndex(n int) {
	items := a.visibleItems()
	if n < 1 || n > len(items) {
		return
	}
	a.selection.Only(items[n-1].ID)
	a.notifySelection()
	a.trayFeature().ClearReveal()
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
	a.clipboardFeature().Paste([]store.Item{items[n-1]})
}

// cancelPaste retires a paste attempt in flight: the panel collapsed or was
// reopened.
func (a *rakko) cancelPaste() {
	if a.clip != nil {
		a.clip.CancelPaste()
	}
}

// warmClipApp resolves the new row's app name and icon now, on the tick
// that recorded the copy, instead of on the frame that first draws the
// clipboard page: the name lookup is a several-millisecond workspace call
// (measured ~8ms cold) and would otherwise land inside a page switch.
func (a *rakko) warmClipApp(bundle string) {
	if bundle == "" || bundle == store.SourceOCR || a.store == nil {
		return
	}
	a.appName(bundle)
	a.trayFeature().WarmAppIcon(bundle)
}

// The clipboard Host contract, as the shell implements it.

// ExcludedApps are the app ids the user chose not to record.
func (a *rakko) ExcludedApps() []string { return a.settings.ExcludedApps }

// ClipboardOn is 设置 → 剪贴板's master switch.
func (a *rakko) ClipboardOn() bool { return a.settings.ClipboardOn() }

// Changed tells the shell the store gained a row.
func (a *rakko) Changed(err error) { a.changed(err) }

// WarmSource resolves a new row's app name and icon now.
func (a *rakko) WarmSource(bundle string) { a.warmClipApp(bundle) }

// WakeOCR asks the screen-text index to scan the new picture.
func (a *rakko) WakeOCR() {
	if a.capture != nil {
		a.capture.WakeOCR()
	}
}

// CopyText puts text on the clipboard without recording it again.
func (a *rakko) CopyText(text string) bool { return a.copyText(text) }

// CopyItem puts one item on the clipboard as ⌘C on it would.
func (a *rakko) CopyItem(item store.Item) bool { return a.copyItem(item) }

// PrevApp is the app that had the keyboard before the panel opened.
func (a *rakko) PrevApp() int { return a.prevAppPID }
