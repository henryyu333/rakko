package shell

// The shell side of retention: the store, its thumbnails and the selection
// are the shell's; internal/app/tools only decides when the next pass runs.

import (
	"log"
	"time"
)

// removeExpired applies the retention setting once.
func (a *rakko) removeExpired(now time.Time) {
	days := a.settings.RetentionDays
	if days <= 0 || a.store == nil {
		return
	}
	l := a.appLoc()
	n, err := a.store.RemoveOlderThan(now.AddDate(0, 0, -days))
	if err != nil {
		// n > 0: removed and saved, but an image file could not be deleted.
		// 后台自动清理不惊动刘海胶囊：留在面板底部提示里。
		a.toastQuiet(l.RetentionFailed(err.Error()), time.Time{}, statusErr)
		log.Print(a.status)
	}
	if n > 0 {
		a.fileopsFeature().DropStaleThumbnails()
		a.selection.KeepExisting(a.visibleItems())
		a.notifySelection()
		a.syncClipSelection()
		if err == nil {
			a.toastQuiet(l.RetentionCleaned(n, days), now.Add(5*time.Second), statusInfo)
		}
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
	}
}
