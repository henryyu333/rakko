package update

// Signed auto-updates through mygo.Updater. `mygo build` bakes the update
// feed (the latest release of updates.github in mygo.json) and the public
// key into the app; the release itself holds the signed archive and the
// update-darwin-arm64.json manifest. This file owns the scheduling and the
// non-intrusive notice: checks never prompt, a found version waits as a
// panel-footer line and a tray item until the user installs it.
//
// The check and the install run on their own goroutines (network and disk
// must not stall the UI); their results come back through dispatchMain onto
// the main thread, which owns every f.update* field.

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/locales"
)

const (
	// updateFirstDelay is when the first automatic check runs after launch.
	updateFirstDelay = 10 * time.Second
	// updateInterval is how often automatic checks run.
	updateInterval = 24 * time.Hour
	// updateRetry is the delay after a failed automatic check.
	updateRetry = time.Hour
)

// updateCheckResult is how the last update check went, as the Settings
// window's 检查更新 row reports it.
type updateCheckResult int

const (
	updateResultNone updateCheckResult = iota
	updateResultLatest
	updateResultAvailable
	updateResultFailed
	updateResultDisabled
)

// nextAutoCheck returns when the next automatic check is due after one ran
// at now: a day after a successful check, sooner after a failure so a
// transient network problem does not mute updates for a day. Pure;
// unit-tested.
func nextAutoCheck(now time.Time, ok bool) time.Time {
	if ok {
		return now.Add(updateInterval)
	}
	return now.Add(updateRetry)
}

// tickUpdates drives the automatic checks from the monitoring loop (main
// thread): the first tick arms the launch check, later ticks fire when
// updateNext is due. The autoCheckUpdates setting is read on every tick, so
// turning it off stops future checks without a restart.
func (f *Feature) tickUpdates(now time.Time) {
	// A deferred automatic prompt goes once the busy gesture is over and
	// its quiet second has passed.
	if f.updatePromptPending != updateStageChecking {
		if f.updateBusyPrompt() {
			f.updatePromptAt = time.Time{}
		} else {
			if f.updatePromptAt.IsZero() {
				f.updatePromptAt = now.Add(time.Second)
			}
			if !now.Before(f.updatePromptAt) {
				f.updateFirePrompt()
			}
		}
	}
	if !f.host.Settings().AutoCheckUpdates || f.updateChecking || f.updateInstalling {
		return
	}
	if f.updateNext.IsZero() {
		f.updateNext = now.Add(updateFirstDelay)
		return
	}
	if now.Before(f.updateNext) {
		return
	}
	if !f.seams.Enabled() {
		// Development and unsigned builds cannot update: check the setting
		// again tomorrow instead of every tick.
		f.updateNext = nextAutoCheck(now, true)
		return
	}
	f.checkUpdates(false)
}

// checkUpdates starts one update check on a background goroutine; user is
// true when the user asked from the tray menu, Settings or the window's
// 重试. A manual check shows its answer in the update window, which opens
// on the 正在检查更新 face right away; a check or install already under
// way is never doubled.
func (f *Feature) checkUpdates(user bool) {
	if f.updateChecking || f.updateInstalling {
		return
	}
	f.updateChecking = true
	f.updateCheckDead = false
	if user {
		// The window is the progress note: it replaces the old toast and
		// switches to the answer face when the check lands.
		f.updateSetStage(updateStageChecking)
		f.openUpdateWindow()
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.seams.CheckTimeout)
	f.updateCheckCancel = cancel
	f.seams.GoWork(func() {
		defer cancel()
		up, err := f.seams.Check(ctx)
		f.seams.DispatchMain(func() { f.checkedUpdate(user, up, err) })
	})
}

// cancelUpdateCheck is the 正在检查更新 face's 取消: the request is let
// die, its late result is buried (a canceled check asks for nothing
// further — not even the automatic prompt for a version it happens to
// find), and the window closes.
func (f *Feature) cancelUpdateCheck() {
	f.updateCheckDead = true
	if f.updateCheckCancel != nil {
		f.updateCheckCancel()
	}
	f.closeUpdateWindow()
}

// checkedUpdate records the outcome of a check on the main thread. user
// says who answers: a manual check's window shows the result, an
// automatic check's found version only prompts when it is neither
// blocked nor meant for a silent install. A check the user canceled
// (updateCheckDead) records its result and reschedules, but the outcome
// changes nothing the user sees: no window, no prompt, no silent
// install — the version stays as the ordinary offer it announced.
func (f *Feature) checkedUpdate(user bool, up *mygo.Update, err error) {
	defer f.bumpUpdateView()
	defer f.syncUpdateProgress()
	f.updateChecking = false
	f.updateCheckCancel = nil
	dead := f.updateCheckDead
	f.updateCheckDead = false
	user = user && !dead
	// A check is a check: a manual one counts toward the daily schedule too.
	f.updateNext = nextAutoCheck(time.Now(), err == nil)
	// The 通用 page's 检查更新 row says when the last check ran and how it
	// went; the state lives for this launch, like the schedule does.
	f.updateLastCheck = time.Now()
	f.updateLastResult = updateResultLatest
	f.updateLastVersion = ""
	defer f.host.RepaintPrefs()
	if err != nil {
		f.updateLastResult = updateResultFailed
		if errors.Is(err, mygo.ErrUpdatesDisabled) {
			f.updateLastResult = updateResultDisabled
		}
		log.Printf("Rakko: 检查更新失败：%v", err)
		if user {
			f.updateFailDetail = f.updateFailureDetail(err)
			f.updateSetStage(updateStageFailed)
			f.openUpdateWindow()
		}
		return
	}
	if up == nil {
		// A check that finds nothing new must not drop the version an
		// install in flight or a staged one is working with: both read
		// f.update for the version they report.
		if !f.updateInstalling && !f.updateInstalled {
			f.update = nil
		}
		if user {
			f.updateSetStage(updateStageLatest)
			f.openUpdateWindow()
		} else {
			f.host.InvalidatePanel()
		}
		return
	}
	f.updateLastResult = updateResultAvailable
	f.updateLastVersion = up.Version
	// An install in flight or a version already swapped in keeps its state.
	if f.updateInstalling || (f.updateInstalled && f.update != nil && f.update.Version == up.Version) {
		if user && f.updateInstalled && f.update != nil {
			// Asking again for the version already staged answers with the
			// ready face: the window opened on 正在检查更新 must not stay
			// there a version behind it is already downloaded.
			f.updateSetStage(updateStageReady)
			f.openUpdateWindow()
		}
		return
	}
	f.update, f.updateInstalled, f.updateProgress = up, false, 0
	// A staged quiet install of an older version no longer describes what
	// is on offer: drop its restart wording with the version it belonged to.
	f.updateQuietReady = false
	log.Printf("Rakko: 发现新版本 v%s", up.Version)
	f.host.InvalidatePanel()
	if dead {
		return
	}
	if os.Getenv("RAKKO_UPDATE_SELFTEST") == "1" {
		// End-to-end test hook: the gated update smoke test uses it to take
		// the same install path the menu item takes. Once installed, it
		// also takes the 重新启动 Rakko 完成更新 path: mygo stages the new
		// bundle and installs it when the app exits, so the test lets that
		// exit happen instead of replacing a running bundle. The window
		// never joins it.
		f.installUpdate(true)
		return
	}
	if user {
		// Asking again for a skipped version lifts the skip.
		if f.host.Settings().UpdateSkippedVersion == up.Version {
			f.host.UpdateSettings(func(s *settings.Settings) { s.UpdateSkippedVersion = "" })
		}
		f.updateSetStage(updateStageFound)
		f.openUpdateWindow()
		return
	}
	// The automatic path: skipped and deferred versions stay silent,
	// UpdateAutoInstall downloads without asking, everything else prompts
	// once — now, or after an in-flight gesture ends (tickUpdates re-arms
	// the deferral).
	if updateBlocked(up, f.host.Settings(), time.Now()) {
		return
	}
	if f.host.Settings().UpdateAutoInstall {
		f.installUpdate(true)
		return
	}
	if f.updatePrompted != up.Version {
		f.updateArmPrompt(updateStageFound)
	}
}

// updateBlocked says whether a found version may not make itself known:
// the user skipped it, or its 稍后提醒 quiet period is still on.
func updateBlocked(up *mygo.Update, s settings.Settings, now time.Time) bool {
	if s.UpdateSkippedVersion == up.Version {
		return true
	}
	return s.UpdateRemindVersion == up.Version && s.UpdateRemindUntil > now.Unix()
}

// updateShouldPrompt says whether an automatically found version may open
// the found window: a skipped version never does, one inside the 稍后提醒
// quiet period does not, and silent installs take their own path. Pure;
// unit-tested.
func updateShouldPrompt(up *mygo.Update, s settings.Settings, now time.Time) bool {
	if up == nil || updateBlocked(up, s, now) {
		return false
	}
	return !s.UpdateAutoInstall
}

// updateBusyPrompt reports whether an automatic prompt would interrupt a
// gesture the user is already in: a file drag (the monitor's flag; the
// drop guard itself is armed for the session, so it cannot speak for
// this), a shortcut recording, the permission walk or the rename window.
// The panel holding the keyboard does not count — the window takes it
// over by the Settings window's rules.
func (f *Feature) updateBusyPrompt() bool {
	return f.host.Dragging() || f.host.RecordingShortcut() ||
		f.host.PermissionBusy() || f.host.RenameOpen()
}

// updateArmPrompt schedules the automatic prompt: a second after the last
// busy gesture ends (tickUpdates drives the clock), or right away when
// nothing is in the way.
func (f *Feature) updateArmPrompt(stage updateStage) {
	if f.updateBusyPrompt() {
		f.updatePromptAt = time.Time{}
		f.updatePromptPending = stage
		return
	}
	if f.updatePromptAt.IsZero() {
		f.updatePromptAt = time.Now().Add(time.Second)
	}
	f.updatePromptPending = stage
}

// updateFirePrompt opens the window the deferral armed, once: the found
// face still asks updateShouldPrompt (settings may have changed while it
// waited).
func (f *Feature) updateFirePrompt() {
	stage := f.updatePromptPending
	f.updatePromptPending, f.updatePromptAt = updateStageChecking, time.Time{}
	if f.update == nil || f.updateWinOpen() || f.updateBusyPrompt() {
		return
	}
	if f.updatePrompted == f.update.Version {
		return
	}
	if stage == updateStageFound && !updateShouldPrompt(f.update, f.host.Settings(), time.Now()) {
		return
	}
	f.updatePrompted = f.update.Version
	f.updateSetStage(stage)
	f.openUpdateWindow()
}

// installUpdate starts the download of the offered version: the signed
// archive (or delta) replaces the bundle in the background while the
// window's downloading face shows progress. quiet is the auto-install
// path: it opens no window, sends no toast and puts nothing on the panel
// or the capsule — Settings › 关于 › 更新 is where it reports.
func (f *Feature) installUpdate(quiet bool) {
	up := f.update
	if up == nil || f.updateInstalling || f.updateInstalled {
		return
	}
	f.updateInstalling, f.updateProgress = true, 0
	f.updateBytes, f.updateTotal = 0, 0
	f.updateInstallQuiet = quiet
	f.syncUpdateProgress()
	// Settings' 检查更新 row greys out the moment an install owns the
	// state; the progress callback repaints again as the bytes arrive.
	f.host.RepaintPrefs()
	if !quiet {
		f.updateSetStage(updateStageDownloading)
		f.openUpdateWindow()
		if !f.updateWinOpen() {
			// Only a window that could not open falls back to the toast; the
			// background install never shows one, so it never lands here.
			f.host.ToastProgress(f.host.Loc().UpdateDownloading(up.Version), time.Now().Add(f.seams.InstallTimeout))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), f.seams.InstallTimeout)
	f.updateInstallCancel = cancel
	f.seams.GoWork(func() {
		defer cancel()
		err := f.seams.Install(ctx, up, func(n, total int64) {
			if total <= 0 {
				return
			}
			f.seams.DispatchMain(func() {
				if f.updateInstalling {
					f.updateBytes, f.updateTotal = n, total
					f.updateProgress = float64(n) / float64(total)
					f.syncUpdateProgress()
					if !f.updateInstallQuiet {
						f.host.InvalidatePanel()
					}
					f.repaintUpdateWindow()
					f.host.RepaintPrefs()
				}
			})
		})
		f.seams.DispatchMain(func() { f.installedUpdate(up, err) })
	})
}

// installFromWindow is the found face's 安装更新: the window stays open
// and shrinks into the downloading face.
func (f *Feature) installFromWindow() {
	f.installUpdate(false)
}

// cancelUpdateInstall is the downloading face's 取消: the download's
// context dies, the staged-work cleanup mygo runs makes it safe, and the
// late result is recorded as a cancel rather than a failure.
func (f *Feature) cancelUpdateInstall() {
	f.updateCanceled = true
	if f.updateInstallCancel != nil {
		f.updateInstallCancel()
	}
	f.closeUpdateWindow()
}

// installedUpdate records an install's outcome on the main thread.
func (f *Feature) installedUpdate(up *mygo.Update, err error) {
	defer f.bumpUpdateView()
	defer f.syncUpdateProgress()
	f.updateInstalling, f.updateProgress = false, 0
	f.updateInstallCancel = nil
	// No half-downloaded bytes survive any outcome: the settings row and
	// a reopened downloading face both start from zero.
	f.updateBytes, f.updateTotal = 0, 0
	canceled := f.updateCanceled || errors.Is(err, context.Canceled)
	f.updateCanceled = false
	quiet := f.updateInstallQuiet
	f.updateInstallQuiet = false
	defer f.host.RepaintPrefs()
	if err != nil {
		if canceled {
			log.Printf("Rakko: 取消更新 v%s 的下载", up.Version)
			// The window's own 取消 already closed it; a cancel that
			// arrived any other way must not strand a downloading face on
			// an empty progress bar.
			if f.updateWinOpen() && f.updateWinStage == updateStageDownloading {
				f.closeUpdateWindow()
			}
			return
		}
		log.Printf("Rakko: 安装更新失败：%v", err)
		f.updateLastResult = updateResultFailed
		if !quiet {
			if f.updateWinOpen() {
				// The user's own install sees its failure in the window:
				// the reason and a 重试 on the failed face, instead of a
				// window that vanishes behind an eight-second toast.
				f.updateFailDetail = f.updateInstallFailureDetail(err)
				f.updateSetStage(updateStageFailed)
				return
			}
			// No window could open: the toast is all the failure has.
			f.host.ToastError(f.host.Loc().UpdateInstallFailed(err.Error()), time.Now().Add(8*time.Second))
		}
		f.closeUpdateWindow()
		return
	}
	f.updateInstalled = true
	log.Printf("Rakko: 更新 v%s 已安装，重启后生效", up.Version)
	if quiet {
		// The restart entry belongs to Settings while the download was a
		// background one: no toast, no capsule, no panel line.
		f.updateQuietReady = true
	} else {
		// A foreground install owns the panel's own notice and the
		// window's ready face; a quiet flag left from an earlier
		// background download would hide them.
		f.updateQuietReady = false
		f.host.ToastOK(f.host.Loc().UpdateInstalled(up.Version), time.Now().Add(8*time.Second))
	}
	if os.Getenv("RAKKO_UPDATE_SELFTEST") == "1" {
		// End-to-end test hook: click 重新启动 Rakko 完成更新 for the
		// test. mygo installs the staged bundle as this instance exits
		// and starts it again; nothing is replaced while it runs.
		f.seams.RelaunchApp()
		return
	}
	if f.updateWinOpen() {
		f.updateSetStage(updateStageReady)
	}
}

// updateMenu returns the update entry of the tray menu: 检查更新… normally,
// 安装更新（vX）… while a version waits, a progress line while it installs
// and 重新启动 once it is in place.
func (f *Feature) updateMenu() *mygo.MenuItem {
	l := f.host.Loc()
	switch {
	case f.updateInstalled:
		return &mygo.MenuItem{Label: l.UpdateRestartToFinish(), Click: func(*mygo.MenuItem, *mygo.Window) {
			f.seams.RelaunchApp()
		}}
	case f.updateInstalling && f.update != nil:
		label := l.UpdateInstalling(f.update.Version)
		if f.updateProgress > 0 {
			label = l.UpdateInstallingPercent(f.update.Version, int(f.updateProgress*100))
		}
		return &mygo.MenuItem{Label: label, Disabled: true}
	case f.update != nil && f.update.Version == f.host.Settings().UpdateSkippedVersion:
		return &mygo.MenuItem{Label: l.UpdateCheck(), Click: func(*mygo.MenuItem, *mygo.Window) {
			f.checkUpdates(true)
		}}
	case f.update != nil:
		return &mygo.MenuItem{Label: l.UpdateInstall(f.update.Version), Click: func(*mygo.MenuItem, *mygo.Window) {
			f.installUpdate(false)
		}}
	case f.updateChecking:
		return &mygo.MenuItem{Label: l.UpdateChecking(), Disabled: true}
	default:
		return &mygo.MenuItem{Label: l.UpdateCheck(), Click: func(*mygo.MenuItem, *mygo.Window) {
			f.checkUpdates(true)
		}}
	}
}

// updateStatus is the persistent update notice of the panel footer, ""
// while there is nothing to say. It is a line of its own so it never
// overwrites status messages.
func (f *Feature) updateStatus() string {
	l := f.host.Loc()
	switch {
	case f.updateInstalling && f.update != nil:
		if f.updateInstallQuiet {
			return "" // the background download reports in Settings only
		}
		if f.updateProgress > 0 {
			return l.UpdateDownloadingPercent(f.update.Version, int(f.updateProgress*100))
		}
		return l.UpdateDownloading(f.update.Version)
	case f.updateInstalled && f.update != nil:
		if f.updateQuietReady {
			return "" // staged by the background installer: Settings has the restart row
		}
		return l.UpdateInstalled(f.update.Version)
	case f.update != nil && f.update.Version != f.host.Settings().UpdateSkippedVersion:
		return l10n.OSText(l.UpdateAvailable(f.update.Version), l.UpdateAvailableWin(f.update.Version))
	}
	return ""
}

// setAutoCheckUpdates saves the autoCheckUpdates preference through the
// single applySettings path and, when it was just turned on, checks at the
// next monitor tick instead of waiting a day.
func (f *Feature) setAutoCheckUpdates(on bool) bool {
	if f.host.Settings().AutoCheckUpdates == on {
		return true
	}
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.AutoCheckUpdates = on }) {
		return false
	}
	if on {
		f.updateNext = time.Now()
	} else {
		f.updateNext = time.Time{}
	}
	return true
}

// setUpdateAutoInstall saves the 以后自动下载并安装更新 preference through
// the single applySettings path, from the found window's checkbox and the
// Settings row alike.
func (f *Feature) setUpdateAutoInstall(on bool) bool {
	if f.host.Settings().UpdateAutoInstall == on {
		return true
	}
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.UpdateAutoInstall = on }) {
		return false
	}
	if v := f.updateViewState; v != nil {
		v.auto.Set(on)
	}
	return true
}

// skipUpdateVersion is the found window's 跳过这个版本: the version is
// remembered, its pill and install item disappear, and no automatic check
// prompts for it again.
func (f *Feature) skipUpdateVersion() {
	if f.update == nil {
		return
	}
	version := f.update.Version
	f.host.UpdateSettings(func(s *settings.Settings) { s.UpdateSkippedVersion = version })
	f.closeUpdateWindow()
	f.host.InvalidatePanel()
}

// remindUpdateLater is the found window's 稍后提醒我: this version stays
// quiet for one automatic-check round, then may prompt again.
func (f *Feature) remindUpdateLater() {
	if f.update == nil {
		return
	}
	version, until := f.update.Version, nextRemindUntil(time.Now()).Unix()
	f.host.UpdateSettings(func(s *settings.Settings) {
		s.UpdateRemindVersion, s.UpdateRemindUntil = version, until
	})
	f.closeUpdateWindow()
}

// --- the window itself -------------------------------------------------

// newWindow is the window factory; Seams.MakeWindow points here unless a
// headless test replaced it, so the open and stage logic runs without a
// window server.
func (f *Feature) newWindow() *mygo.Window {
	w0, h0 := f.updateWinSize(f.updateWinStage)
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: f.updateWindowTitle(), Width: w0, Height: h0,
		X: work.X + (work.Width-w0)/2, Y: work.Y + (work.Height-h0)*2/5,
		Hidden:          true,
		UseContentSize:  true,
		DisableResize:   true,
		BackgroundColor: "light-dark(#FFFFFF, #0E0F11)",
		// The title bar is hidden but its lights stay, over the strip the
		// view draws: 28pt tall, the first light's corner 20pt in and 8pt
		// down, like the design's strip. The window follows the system
		// appearance: no appearance is pinned, and the view picks its
		// palette from c.Theme().Dark each frame.
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 20, Y: 8},
		DisableMaximize:      true, DisableFullScreen: true,
		Content: ui.View(f.updateView),
	})
	platform.ConfigureFramedWindow(w.NativeHandle(), false)
	// Width and Height above describe the page: the faces budget every
	// point of it, so put the page area at exactly that size. On Windows
	// the border and caption row sit outside it instead of eating the
	// bottom action row.
	updateWinContent(w, w0, h0)
	return w
}

// updateWinContent keeps the update window's page area at exactly cw × ch,
// anchored where the window already is.
func updateWinContent(w *mygo.Window, cw, ch int) {
	if w == nil || cw <= 0 || ch <= 0 {
		return
	}
	area := w.ContentBounds()
	if area.Width == cw && area.Height == ch {
		return
	}
	w.SetContentBounds(mygo.Rectangle{X: area.X, Y: area.Y, Width: cw, Height: ch})
}

// updateWinOpen reports whether the update window is logically open —
// tests mark it without a native window.
func (f *Feature) updateWinOpen() bool { return f.updateWin != nil || f.updateWinMarked }

// updateWinSize is the found face's height: the notes card leaves with
// empty release notes and the window shortens by its size plus gap. On
// Windows the page also carries the caption row's height over the faces'
// 28pt bar budget — the measured one, or the documented default until
// the view has drawn a frame (updateTitleExtra).
func (f *Feature) updateWinSize(stage updateStage) (w, h int) {
	w, h = updateSmallW, updateSmallH
	if stage == updateStageFound {
		w, h = updateFoundW, updateFoundMin
		if f.update != nil && strings.TrimSpace(f.update.Notes) != "" {
			h = updateFoundH
		}
	}
	if l10n.ForWindows {
		h += updateTitleExtra(f.updateWinTitleH)
	}
	return w, h
}

// updateSetStage switches the window's face: the title and size follow
// (SetBounds moves it directly, no spring, so the content's repaint is
// the only motion), and the notes scroll resets when the found face
// arrives.
func (f *Feature) updateSetStage(stage updateStage) {
	if stage == updateStageFound && f.updateWinStage != updateStageFound {
		f.updateNotes = ui.NewScrollState()
	}
	f.updateWinStage = stage
	f.bumpUpdateView()
	if f.updateWin == nil {
		return
	}
	f.updateWin.SetTitle(f.updateWindowTitle())
	w, h := f.updateWinSize(stage)
	b := f.updateWin.ContentBounds()
	if b.Width != w || b.Height != h {
		f.updateWin.SetContentBounds(mygo.Rectangle{
			X: b.X + (b.Width-w)/2, Y: b.Y, Width: w, Height: h,
		})
	}
	f.updateWin.Invalidate()
}

// openUpdateWindow shows the update window, creating it on the cursor's
// display, or retargets the open one to the current stage. Opening takes
// the keyboard by the Settings window's rules (release Esc/Space, remember
// the app to hand back to); closing gives it back.
func (f *Feature) openUpdateWindow() {
	if f.updateWin != nil || f.updateWinMarked {
		if f.updateWin != nil {
			f.host.ActivateSelf()
			f.updateWin.Show()
			f.updateWin.Focus()
		}
		return
	}
	f.host.TakeKeyboard()
	w := f.seams.MakeWindow()
	if w == nil {
		// Headless: mark the window open so the state machine runs the
		// same transitions.
		f.updateWinMarked = true
		return
	}
	f.updateWinMarked = true
	w.OnClosed(f.updateWindowClosed)
	f.updateWin = w
	w.Show()
	f.host.ActivateSelf()
	w.Focus()
}

// closeUpdateWindow closes the window if it is up, and unwinds the
// logical state either way (a headless mark, or a native close that
// already ran updateWindowClosed).
func (f *Feature) closeUpdateWindow() {
	if f.updateWin != nil {
		f.updateWin.Close()
		return
	}
	if f.updateWinMarked {
		f.updateWindowClosed()
	}
}

// updateWindowClosed runs when the window goes away: the state resets, an
// in-flight face's operation is canceled (a check dies, a download
// dies — a staged update stays, it cannot be revoked), and the keyboard
// returns by the Settings window's rules, preferring the Settings window
// itself when that is still open.
func (f *Feature) updateWindowClosed() {
	if !f.updateWinMarked && f.updateWin == nil {
		return
	}
	f.updateWin, f.updateWinMarked = nil, false
	switch f.updateWinStage {
	case updateStageChecking:
		// Closing the progress face is its 取消: the late result stays
		// silent instead of opening a result the user dismissed.
		f.updateCheckDead = true
		if f.updateCheckCancel != nil {
			f.updateCheckCancel()
		}
	case updateStageDownloading:
		f.updateCanceled = true
		if f.updateInstallCancel != nil {
			f.updateInstallCancel()
		}
	}
	if f.host.Quitting() {
		return
	}
	f.host.ReleaseKeyboard()
	// Settings gave the keyboard to this window; when it is still there
	// it — not the previous app — gets it back.
	f.host.FocusPrefs()
}

// repaintUpdateWindow redraws the update window when it is open.
func (f *Feature) repaintUpdateWindow() {
	if f.updateWin != nil {
		f.updateWin.Invalidate()
	}
}

// updateUnavailableReason says why this copy cannot update, "" when it
// can. mygo's Enabled() is the gate (a development or unsigned build, or
// a bundle whose neighbour cannot be written — a mounted disk image;
// Gatekeeper's random translocation path lands there too — ~/Downloads is
// writable, so a copy run from it updates in place and the user owns the
// duplicate). A development build explains itself as a build, every other
// unavailable copy asks to be moved to 应用程序. The check path reports
// ErrUpdatesDisabled for the same situations, so they share one
// diagnosis.
func (f *Feature) updateUnavailableReason() string {
	if f.seams.Enabled() {
		return ""
	}
	l := f.host.Loc()
	if f.seams.DevBuild() {
		return l.SettingsUpdateResultDisabled()
	}
	return l10n.OSText(l.UpdateReadOnlyDetail(), l.UpdateReadOnlyDetailWin())
}

// updateFailureDetail picks the failed face's detail line: the specific
// reason when this copy cannot update, else the generic network one.
func (f *Feature) updateFailureDetail(err error) string {
	if errors.Is(err, mygo.ErrUpdatesDisabled) {
		if reason := f.updateUnavailableReason(); reason != "" {
			return reason
		}
	}
	return f.host.Loc().UpdateFailedDetail()
}

// updateInstallFailureDetail is the failed face's detail after the user's
// own install failed: one short, friendly sentence. The raw error is in
// the log already; the face's page is 146pt tall, and a wrapped Go error
// would run four or five lines and push 好 / 重试 out of the window.
func (f *Feature) updateInstallFailureDetail(err error) string {
	if errors.Is(err, mygo.ErrUpdatesDisabled) {
		if reason := f.updateUnavailableReason(); reason != "" {
			return reason
		}
	}
	l := f.host.Loc()
	var netErr net.Error
	switch {
	case errors.As(err, &netErr),
		errors.Is(err, context.DeadlineExceeded),
		strings.Contains(err.Error(), "downloading:"),
		strings.Contains(err.Error(), "the download broke"),
		strings.Contains(err.Error(), "cannot resume"),
		strings.Contains(err.Error(), "changed on the server"):
		return l.UpdateInstallNetworkFailed()
	case strings.Contains(err.Error(), "not signed with the app's key"),
		strings.Contains(err.Error(), "bytes, want"):
		return l.UpdateInstallVerifyFailed()
	}
	return l.UpdateInstallFailedDetail()
}

// updateCaption is the Settings 检查更新 row's second line: why this copy
// cannot update, what it is doing now, or when the last check ran and how
// it went.
func (f *Feature) updateCaption(locale string, region i18n.Region, l locales.Messages) string {
	if reason := f.updateUnavailableReason(); reason != "" {
		return reason
	}
	switch {
	case f.updateChecking:
		return l.UpdateChecking()
	case f.updateInstalling && f.update != nil:
		if f.updateProgress > 0 {
			return l.UpdateDownloadingPercent(f.update.Version, int(f.updateProgress*100))
		}
		return l.UpdateDownloading(f.update.Version)
	case f.updateLastCheck.IsZero():
		return l.SettingsUpdateNever()
	}
	when := f.updateWhen(locale, region, l, f.updateLastCheck, time.Now())
	var result string
	switch f.updateLastResult {
	case updateResultLatest:
		result = l.SettingsUpdateResultLatest()
	case updateResultAvailable:
		result = l.SettingsUpdateResultAvailable(f.updateLastVersion)
	case updateResultFailed:
		result = l.SettingsUpdateResultFailed()
	case updateResultDisabled:
		result = l.SettingsUpdateResultDisabled()
	default:
		result = l.SettingsUpdateResultLatest()
	}
	return l.SettingsUpdateLast(when, result)
}

func (f *Feature) updateWhen(locale string, region i18n.Region, l locales.Messages, at, now time.Time) string {
	clock := l10n.ClockIn(locale, region, at)
	day := func(t time.Time) int {
		y, m, d := t.Date()
		return y*10000 + int(m)*100 + d
	}
	switch {
	case day(at) == day(now):
		return l.SettingsUpdateToday(clock)
	case day(at) == day(now.AddDate(0, 0, -1)):
		// Yesterday, across month and year boundaries alike.
		return l.SettingsUpdateYesterday(clock)
	default:
		return l.SettingsUpdateOn(l10n.DayIn(locale, region, at) + " " + clock)
	}
}
