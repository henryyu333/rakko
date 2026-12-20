package update

// The update feature: the daily schedule, the found-version state machine,
// the signed install, the update window and the tray/panel/Settings
// wording. The shell owns the windows around it and the one settings
// write path; this feature owns everything an update goes through.

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

// Feature is the update feature for one shell.
type Feature struct {
	host  Host
	seams Seams

	updateViewState                        *updateViewState
	update                                 *mygo.Update // version the feed offers, waiting for the user
	updateChecking, updateInstalling       bool
	updateInstalled                        bool    // swapped into place; runs at the next launch
	updateProgress                         float64 // download progress while installing
	updateNext                             time.Time
	updateLastCheck                        time.Time         // when the last check ran (this launch)
	updateLastResult                       updateCheckResult // how it went
	updateLastVersion                      string            // the version it found, if any
	updateWin                              *mygo.Window      // the update window; nil while closed
	updateWinStage                         updateStage       // which face it shows
	updateBytes, updateTotal               int64             // download counts; total may be 0
	updateInstallCancel, updateCheckCancel context.CancelFunc
	updateInstallQuiet                     bool            // the auto-install path is downloading: no surface, no toast
	updateQuietReady                       bool            // a quiet install finished: only Settings says so
	updateFailDetail                       string          // the failed face's reason; "" = the generic one
	updateCheckDead                        bool            // the running check's window was canceled: bury its outcome
	updateNotes                            *ui.ScrollState // release notes scroll, reset on each open
	updatePrompted                         string          // the version already prompted for this launch
	updateWinMarked                        bool            // window logically open (headless mark or native)
	updateWinTitleH                        float32         // the title bar height the Windows update window measured; 0 = not yet
	updateCanceled                         bool            // the download's cancel was clicked: the result unwinds quietly
	updatePromptPending                    updateStage     // deferred auto-prompt's face; updateStageChecking = none
	updatePromptAt                         time.Time       // a deferred auto-prompt's earliest moment; zero = none
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	f := &Feature{host: host, seams: seams.withDefaults()}
	if f.seams.MakeWindow == nil {
		f.seams.MakeWindow = f.newWindow
	}
	return f
}

// Tick drives the automatic checks from the shell's monitoring loop (main
// thread): the first tick arms the launch check, later ticks fire when the
// next check is due. The autoCheckUpdates setting is read on every tick,
// so turning it off stops future checks without a restart.
func (f *Feature) Tick(now time.Time) { f.tickUpdates(now) }

// NextWake is the earliest update deadline the shell's loop must wake for;
// zero when none.
func (f *Feature) NextWake() time.Time {
	switch {
	case !f.updateNext.IsZero() && !f.updatePromptAt.IsZero():
		if f.updatePromptAt.Before(f.updateNext) {
			return f.updatePromptAt
		}
		return f.updateNext
	case !f.updateNext.IsZero():
		return f.updateNext
	default:
		return f.updatePromptAt
	}
}

// Check starts one update check; manual is true when the user asked from
// the tray menu, Settings or the window's 重试. A manual check shows its
// answer in the update window; a check or install already under way is
// never doubled.
func (f *Feature) Check(manual bool) { f.checkUpdates(manual) }

// Install starts the foreground download of the offered version.
func (f *Feature) Install() { f.installUpdate(false) }

// Busy is true while a check, download, staged install or a build without
// a feed owns the Settings row.
func (f *Feature) Busy() bool {
	return f.updateChecking || f.updateInstalling || f.updateInstalled || f.updateUnavailableReason() != ""
}

// Status is the persistent update notice of the panel footer, "" while
// there is nothing to say.
func (f *Feature) Status() string { return f.updateStatus() }

// Menu is the update entry of the tray menu, nil when the build has no
// feed.
func (f *Feature) Menu() *mygo.MenuItem { return f.updateMenu() }

// Installed reports a version swapped into place and waiting for the
// restart.
func (f *Feature) Installed() bool { return f.updateInstalled }

// Installing reports a running download.
func (f *Feature) Installing() bool { return f.updateInstalling }

// OfferVersion is the offered version, "" when none.
func (f *Feature) OfferVersion() string {
	if f.update == nil {
		return ""
	}
	return f.update.Version
}

// ReadyVersion is the staged version waiting for the restart.
func (f *Feature) ReadyVersion() (string, bool) {
	if !f.updateInstalled || f.update == nil {
		return "", false
	}
	return f.update.Version, true
}

// SetAutoCheck saves the autoCheckUpdates preference and, when it was just
// turned on, checks at the next tick instead of waiting a day. It reports
// whether the saved setting now matches on.
func (f *Feature) SetAutoCheck(on bool) bool { return f.setAutoCheckUpdates(on) }

// SetAutoInstall saves the 以后自动下载并安装更新 preference and reports
// whether the saved setting now matches on.
func (f *Feature) SetAutoInstall(on bool) bool { return f.setUpdateAutoInstall(on) }

// Window is the update window, nil while closed. The shell needs it for
// the global key rules and the title's language.
func (f *Feature) Window() *mygo.Window { return f.updateWin }

// RetitleWindow relanguages the open window's native title.
func (f *Feature) RetitleWindow() {
	if f.updateWin != nil {
		f.updateWin.SetTitle(f.updateWindowTitle())
	}
}

// RepaintWindow redraws the update window when it is open.
func (f *Feature) RepaintWindow() { f.repaintUpdateWindow() }

// Caption is the Settings 检查更新 row's second line.
func (f *Feature) Caption(locale string, region i18n.Region, l locales.Messages) string {
	return f.updateCaption(locale, region, l)
}

// SetWindowForTest makes the feature believe its window is open; the
// shell's global-key test needs the closed/open answer without a window
// server.
func (f *Feature) SetWindowForTest(w *mygo.Window) { f.updateWin = w }

// Stage is one face of the update window.
type Stage = updateStage

// The window's faces, for the shell's render and native-shot tests.
const (
	StageChecking    = updateStageChecking
	StageFound       = updateStageFound
	StageDownloading = updateStageDownloading
	StageReady       = updateStageReady
	StageLatest      = updateStageLatest
	StageFailed      = updateStageFailed
)

// Fixture is a whole update state a shell test needs to draw: the offer,
// the download counters, the last check's answer and the face. The zero
// value is the idle feature before any check.
type Fixture struct {
	Checking    bool
	Installed   bool
	Installing  bool
	Progress    float64
	Bytes       int64
	Total       int64
	Offer       string // offered version, "" for none
	Notes       string
	LastCheck   time.Time
	LastResult  string // "none", "latest", "available", "failed", "disabled"
	LastVersion string
	Stage       Stage
	FailDetail  string
}

// SetFixtureForTest makes the feature believe it is in the given state; the
// shell's gallery, locale and native-shot tests draw real faces from it
// without the network or a feed.
func (f *Feature) SetFixtureForTest(x Fixture) {
	f.updateChecking, f.updateInstalled, f.updateInstalling = x.Checking, x.Installed, x.Installing
	f.updateProgress = x.Progress
	f.updateBytes, f.updateTotal = x.Bytes, x.Total
	if x.Offer == "" {
		f.update = nil
	} else {
		f.update = &mygo.Update{Version: x.Offer, Notes: x.Notes}
	}
	f.updateLastCheck, f.updateLastVersion = x.LastCheck, x.LastVersion
	switch x.LastResult {
	case "latest":
		f.updateLastResult = updateResultLatest
	case "available":
		f.updateLastResult = updateResultAvailable
	case "failed":
		f.updateLastResult = updateResultFailed
	case "disabled":
		f.updateLastResult = updateResultDisabled
	default:
		f.updateLastResult = updateResultNone
	}
	f.updateWinStage = x.Stage
	f.updateFailDetail = x.FailDetail
	f.bumpUpdateView()
	f.syncUpdateProgress()
	f.host.RepaintPrefs()
}

// ViewForTest is the window's content for a tester drawing it headless.
func (f *Feature) ViewForTest() { f.updateView() }

// SizeForTest is the current face's page size.
func (f *Feature) SizeForTest() (w, h int) { return f.updateWinSize(f.updateWinStage) }

// OpenForTest opens the window (or marks it open headless).
func (f *Feature) OpenForTest() { f.openUpdateWindow() }

// CloseForTest closes the window and drops the shot's offer.
func (f *Feature) CloseForTest() {
	f.closeUpdateWindow()
	f.update = nil
	f.updateChecking, f.updateInstalled, f.updateInstalling = false, false, false
	f.updateProgress, f.updateBytes, f.updateTotal = 0, 0, 0
	f.updateWinStage = updateStageChecking
	f.updatePromptAt = time.Time{}
	f.updatePromptPending = updateStageChecking
	f.bumpUpdateView()
	f.syncUpdateProgress()
}
