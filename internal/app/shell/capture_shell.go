package shell

// The capture feature's shell-side glue: the lazily created feature, the
// module the monitor ticks, the shell's own entries, and the host calls the
// screenshot overlay, pinned pictures and screen text make.

import (
	"time"

	"github.com/egoist/mygo"

	appcapture "rakko/internal/app/capture"
	"rakko/internal/platform"
	"rakko/internal/store"
	"rakko/internal/weekly"
)

// captureFeature is the screenshot, pinned-picture and screen-text feature,
// created on first use.
func (a *rakko) captureFeature() *appcapture.Feature {
	if a.capture == nil {
		a.capture = appcapture.NewWithSeams(a, a.seam().CaptureSeams())
	}
	return a.capture
}

// startScreenshot is the ⌃⌥A entry every shell surface calls.
func (a *rakko) startScreenshot() { a.captureFeature().StartScreenshot() }

// startScreenOCR is the ⌃⌥O entry every shell surface calls.
func (a *rakko) startScreenOCR() { a.captureFeature().StartScreenOCR() }

// captureModule is the monitor tick for the background OCR index.
type captureModule struct{ host *rakko }

func (captureModule) live() bool { return false }

func (m captureModule) tick(now time.Time) {
	m.host.captureFeature().TickOCR(now)
}

func (m captureModule) nextTick(now time.Time) time.Time {
	return m.host.captureFeature().NextTickOCR(now)
}

// shotActive reports a live screenshot session without creating the feature.
func (a *rakko) shotActive() bool { return a.capture != nil && a.capture.ShotActive() }

// ocrScanning reports a screen-text round in flight without creating the
// feature.
func (a *rakko) ocrScanning() bool { return a.capture != nil && a.capture.Scanning() }

// ocrSheetUp reports the screen-recording permission card on the panel
// without creating the feature.
func (a *rakko) ocrSheetUp() bool { return a.capture != nil && a.capture.SheetUp() }

// The capture Host contract, as the shell implements it.

// Store is the clipboard and tray history.
func (a *rakko) Store() *store.Store { return a.store }

// Stop closes when the app begins to quit.
func (a *rakko) Stop() <-chan struct{} { return a.stop }

// InvalidatePanel publishes a feature state change to the retained panel
// bindings and repaints the notch panel when there is one.
func (a *rakko) InvalidatePanel() {
	a.invalidatePanelView()
	a.invalidatePins("clipboard")
	if a.win != nil {
		a.win.Invalidate()
	}
}

// NewOverlayWindow is the shell's transparent, frameless, always-on-top
// panel used by the capture overlays and the pinned pictures.
func (a *rakko) NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func()) *mygo.Window {
	return newOverlayWindow(title, frame, opacity, view)
}

// PanelShown is true while any part of the panel is on screen.
func (a *rakko) PanelShown() bool {
	return a.visible || a.peeking || !a.closeAt.IsZero()
}

// PanelFullyOpen reports a panel the capture keeps in the picture. peeking
// is not part of it: a panel opened from the hover pill keeps that flag
// while the pointer rests on the notch, but once visible the shell follows
// openK alone. The open spring may rest a hair under 1.
func (a *rakko) PanelFullyOpen() bool {
	return a.visible && a.closeAt.IsZero() && a.fx.openK >= 0.99
}

// PanelSettle is how long the panel's fold takes before a freeze.
func (a *rakko) PanelSettle() time.Duration { return durClose + 80*time.Millisecond }

// ShowPanel opens the panel the way a hover does.
func (a *rakko) ShowPanel() { a.show(false) }

// CaptureKeys gives up the app's global keys for the capture and reports
// whether the app held any.
func (a *rakko) CaptureKeys() bool {
	held := a.win != nil || a.escHeld || a.spaceHeld || a.cmdCHeld
	a.releaseKeys()
	a.prefsFeature().SyncOnboardingKeys()
	return held
}

// HoldKeys takes the app's global keys without touching the panel.
func (a *rakko) HoldKeys() { a.holdKeys() }

// FocusPanel makes the open panel key again.
func (a *rakko) FocusPanel() {
	if a.win != nil {
		platform.ActivateSelf()
		a.win.Focus()
	}
}

// SyncOnboardingKeys re-registers the guide's keys.
func (a *rakko) SyncOnboardingKeys() { a.prefsFeature().SyncOnboardingKeys() }

// ShotClosed repaints the shell after an overlay goes away: the mouse gate
// follows the shell again and the drawing surfaces refresh.
func (a *rakko) ShotClosed() {
	a.layerKnown = false
	if a.win != nil {
		a.syncMousePassThrough()
		a.win.Invalidate()
	}
}

// HandBackApp gives the keyboard back to pid.
func (a *rakko) HandBackApp(pid int) { a.handBackApp(pid) }

// ToastOK posts a success status: a green dot.
func (a *rakko) ToastOK(msg string, until time.Time) {
	a.toastStatus(msg, until, statusOK)
}

// ToastQuietError posts an error that never grows the notch capsule.
func (a *rakko) ToastQuietError(msg string) {
	a.toastQuiet(msg, time.Time{}, statusErr)
}

// RecordClipImage adds a copied screenshot to the clipboard page as Rakko's
// own: the pasteboard write also carries a file URL, which the ordinary
// watcher skips (Finder files are never recorded), so this is the one record.
func (a *rakko) RecordClipImage(png []byte) {
	if a.store == nil {
		return
	}
	a.clip.SkipCurrent()
	if err := a.store.AddClipImage(png, store.SourceShot); err != nil {
		a.report(err)
		return
	}
	a.changed(nil)
}

// CopyOCRText puts recognized text on the clipboard and records it as a
// clipboard row. The pasteboard write and the record fail independently.
func (a *rakko) CopyOCRText(text string) (copied bool, recordErr error) {
	if err := a.writer().writeText(text); err != nil {
		a.report(err)
		return false, nil
	}
	a.clip.SkipCurrent()
	if a.store == nil {
		return true, nil
	}
	if err := a.store.AddClipText(text, store.SourceOCR); err != nil {
		return true, err
	}
	a.changed(nil)
	return true, nil
}

// ScreenTextCaptured counts one completed 框选文字 for the weekly report.
func (a *rakko) ScreenTextCaptured() { a.weeklyEvent(weekly.EventScreenText) }

// Relaunch restarts Rakko into the new screen-recording grant.
func (a *rakko) Relaunch() { a.prefsFeature().RelaunchRakko() }
