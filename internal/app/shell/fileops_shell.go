package shell

// The file operations' shell-side glue: the lazily created feature, the
// module the monitor ticks, and the host calls conversion makes.

import (
	"time"

	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	"rakko/internal/weekly"
)

// fileopsFeature is the conversion, archive and rename feature, created on
// first use.
func (a *rakko) fileopsFeature() *appfileops.Feature {
	if a.fileops == nil {
		a.fileops = appfileops.NewWithSeams(a, a.seam().FileopsSeams())
	}
	return a.fileops
}

// fileopsModule is the monitor tick and the band's activity chip.
type fileopsModule struct{ host *rakko }

func (m fileopsModule) live() bool {
	return m.host.fileops != nil && m.host.fileops.Live()
}

func (m fileopsModule) tick(now time.Time) {
	m.host.fileopsFeature().Tick(now)
}

func (m fileopsModule) chip() ui.Element {
	return m.host.fileopsFeature().Chip()
}

func (m fileopsModule) nextTick(now time.Time) time.Time {
	return m.host.fileopsFeature().RenameNextTick(now)
}

// The fileops Host contract, as the shell implements it.

// UpdatePanel runs fn on the main thread and repaints the panel.
func (a *rakko) UpdatePanel(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
	}
}

// SyncWindowFrame resizes the panel's host window to the drawn shell.
func (a *rakko) SyncWindowFrame() { a.syncWindowFrame() }

// SyncCopyKey updates the ⌘C registration for the current selection.
func (a *rakko) SyncCopyKey() { a.syncCopyKey() }

// ShowTrayTab brings the tray page forward after outputs arrive.
func (a *rakko) ShowTrayTab() {
	if a.tab != pageTray {
		a.setTab(pageTray)
	}
}

// SelectItems replaces the tray selection with ids.
func (a *rakko) SelectItems(ids []string) {
	a.selection.OnlyAll(ids)
	a.notifySelection()
	a.invalidatePanelView()
}

// RecordConversion counts one finished conversion in the weekly report.
func (a *rakko) RecordConversion() { a.weeklyEvent(weekly.EventConvert) }
