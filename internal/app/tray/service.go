package tray

// The receiving end of "添加到 Rakko", shared by the macOS service provider
// and Windows' Explorer entries: both hand the selected files or text to
// ServiceReceive, which stores them and flashes the panel.

import (
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// serviceFlashGen is the generation counter that owns the auto-hide timer
// started by a service flash. ServiceReceive bumps it when the flash opens
// the panel; TakeOver bumps it whenever the user takes over — any hide
// (manual collapse, Esc, click outside, successful drag-out), any click
// inside the panel, or an outbound drag. A queued timer whose generation
// no longer matches does nothing, so a stale flash can never hide a panel
// the user is using.
func (f *Feature) TakeOver() {
	f.serviceFlashGen++
}

// serviceFlashMayHide reports whether the auto-hide timer generation g is
// still allowed to collapse the panel: the flash must still own it (no
// user takeover since it armed) and no drag may be live.
func (f *Feature) serviceFlashMayHide(gen int) bool {
	return gen == f.serviceFlashGen && f.host.PanelVisible() && !f.host.Quitting() &&
		!f.host.Dragging() && !f.host.PointerDrag() && !f.host.OwnDrag()
}

// ServiceReceive stores one service payload on the main thread. Files win
// over text, matching the panel's intake; both empty means the provider
// already faulted the request. The panel flashes briefly so the user sees
// the item land, then retracts itself unless they start using it — less
// intrusive than leaving the panel open after a menu action elsewhere, and
// without holding Esc or Space while it flashes.
func (f *Feature) ServiceReceive(paths []string, text string) {
	if f.host.Store() == nil {
		return
	}
	var err error
	switch {
	case len(paths) > 0:
		err = f.host.Store().AddFiles(paths)
	case text != "":
		err = f.host.Store().AddText(text)
	default:
		return
	}
	if err == nil {
		f.host.ToastOK(f.host.Loc().ServiceReceived(), time.Now().Add(3*time.Second))
	}
	f.host.Changed(err)
	// 托盘已显示时用户正在看它，交给现有状态栏，不再闪动。
	if f.host.PanelVisible() {
		return
	}
	f.host.ShowPanel()
	f.host.ReleaseKeys()
	f.serviceFlashGen++
	gen := f.serviceFlashGen
	f.seams.AfterFunc(2*time.Second, func() {
		f.seams.Dispatch(func() {
			if f.serviceFlashMayHide(gen) {
				f.host.HidePanel()
			}
		})
	})
}

// InstallServices registers "添加到 Rakko" so Finder and any app's Services
// menu can send selected files or text into the tray. A failure is a
// startup notice, not fatal: the tray still works through drag, paste and
// the clipboard module.
func (f *Feature) InstallServices() {
	err := platform.InstallAddToRakko(func(paths []string, text string) {
		mygo.RunOnMain(func() { f.ServiceReceive(paths, text) })
	})
	if err != nil {
		f.host.Notice(f.host.Loc().ServiceMenuUnavailable(err.Error()))
	}
}
