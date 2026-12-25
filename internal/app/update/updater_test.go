package update

// Tests for updater.go: the daily schedule (first check after launch,
// 24 h on success, sooner on failure, none while a check or install is in
// flight), the found-version state machine (announce only, install on
// choice, restart entry once swapped) and the tray menu labels. The app
// seams (updateCheck/runInstall/dispatchMain/relaunchApp) are stubbed so
// nothing touches the network, the app bundle or the UI loop.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"

	"github.com/egoist/mygo/i18n"

	"rakko/locales"
)

func TestNextAutoCheck(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	if got := nextAutoCheck(now, true); !got.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("successful check rescheduled to %v, want +24h", got)
	}
	if got := nextAutoCheck(now, false); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("failed check rescheduled to %v, want +1h", got)
	}
}

func TestTickUpdatesSchedulesFirstCheck(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	// The first tick only arms the launch check; nothing runs yet.
	f.tickUpdates(now)
	if got := f.updateNext; !got.Equal(now.Add(updateFirstDelay)) {
		t.Fatalf("first tick set updateNext=%v, want +%v", got, updateFirstDelay)
	}
	// Before it is due nothing runs.
	f.tickUpdates(now.Add(updateFirstDelay - time.Second))
	if p.checkCount() != 0 {
		t.Fatal("checked before the launch delay")
	}
	// Once due, the check runs (goWork is inline under tests).
	f.tickUpdates(now.Add(updateFirstDelay))
	if p.checkCount() != 1 {
		t.Fatalf("due check ran %d times", p.checkCount())
	}
	p.settle()
	if !f.updateNext.After(now) {
		t.Fatal("finished check did not reschedule")
	}
}

func TestTickUpdatesRespectsSettingAndBusy(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.Local)
	// Setting off: a due slot never checks and never arms updateNext.
	f.th().settings.AutoCheckUpdates = false
	f.tickUpdates(now)
	f.tickUpdates(now.Add(updateInterval))
	if p.checkCount() != 0 {
		t.Fatal("checked with autoCheckUpdates off")
	}
	// Setting back on: the tick arms the launch delay again.
	f.th().settings.AutoCheckUpdates = true
	f.tickUpdates(now.Add(updateInterval))
	if f.updateNext.IsZero() {
		t.Fatal("re-enabled but no check scheduled")
	}
	// A check or install in flight blocks the auto check.
	f.updateNext = now.Add(-time.Second)
	f.updateChecking = true
	f.tickUpdates(now)
	f.updateChecking = false
	f.updateInstalling = true
	f.tickUpdates(now)
	f.updateInstalling = false
	if p.checkCount() != 0 {
		t.Fatal("checked while another check or install was in flight")
	}
	// Builds that cannot update never reach the network.
	p.enabled = false
	f.updateNext = now.Add(-time.Second)
	f.tickUpdates(now)
	if p.checkCount() != 0 {
		t.Fatal("checked while updates are disabled for this build")
	}
	if !f.updateNext.After(now) {
		t.Fatal("disabled build did not reschedule")
	}
}

func TestCheckedUpdateFoundWaitsForUser(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	up := &mygo.Update{Version: "1.2.3"}
	f.checkedUpdate(false, up, nil)
	if f.update != up || f.updateInstalled || f.updateInstalling {
		t.Fatal("a found update must only be announced")
	}
	if p.runCount() != 0 {
		t.Fatal("a background check installed on its own")
	}
	if got := f.updateStatus(); !strings.Contains(got, "1.2.3") {
		t.Fatalf("updateStatus = %q, want the version named", got)
	}
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("menu label = %q", item.Label)
	}
	// The automatic prompt is deferred by a quiet second and then opens
	// the found window once.
	f.tickUpdates(time.Now().Add(2 * time.Second))
	if !f.updateWinOpen() || f.updateWinStage != updateStageFound {
		t.Fatalf("auto-found stage = %v, open = %v", f.updateWinStage, f.updateWinOpen())
	}
	f.closeUpdateWindow()
	f.updatePromptPending, f.updatePromptAt = updateStageChecking, time.Time{}
	f.updateArmPrompt(updateStageFound)
	f.tickUpdates(time.Now().Add(2 * time.Second))
	if f.updateWinOpen() {
		t.Fatal("the window prompted twice for the same version")
	}
}

func TestCheckedUpdateKeepsInFlightInstall(t *testing.T) {
	f := stubUpdater(t).newFeature()
	old := &mygo.Update{Version: "1.2.3"}
	f.update, f.updateInstalling = old, true
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.4"}, nil)
	if f.update != old {
		t.Fatal("a check replaced the update being installed")
	}
	// An installed version is not re-offered.
	f.updateInstalling, f.updateInstalled = false, true
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	if f.update != old || !f.updateInstalled {
		t.Fatal("a check re-offered the installed version")
	}
}

// A manual check for the version sitting on disk answers with the ready
// face: the window it opened on 正在检查更新 must not stay there when the
// offer is the one already downloaded.
func TestCheckedUpdateManualAfterStagedInstallShowsReady(t *testing.T) {
	f := stubUpdater(t).newFeature()
	up := &mygo.Update{Version: "1.2.3"}
	f.update, f.updateInstalled, f.updateChecking = up, true, true
	f.updateSetStage(updateStageChecking)
	f.openUpdateWindow()
	f.checkedUpdate(true, &mygo.Update{Version: "1.2.3"}, nil)
	if !f.updateWinOpen() || f.updateWinStage != updateStageReady {
		t.Fatalf("manual check on a staged version left stage = %v, open = %v",
			f.updateWinStage, f.updateWinOpen())
	}
	if f.update != up || !f.updateInstalled {
		t.Fatal("the staged version lost its state")
	}
}

// An up-to-date check while an install runs or a version waits for the
// restart keeps the update: the menu and the settings row report the
// version those paths are working with.
func TestCheckedUpdateNilKeepsInstallState(t *testing.T) {
	f := stubUpdater(t).newFeature()
	up := &mygo.Update{Version: "1.2.3"}
	f.update, f.updateInstalling = up, true
	f.checkedUpdate(false, nil, nil)
	if f.update != up || !f.updateInstalling {
		t.Fatal("an up-to-date check dropped the update being installed")
	}
	if item := f.updateMenu(); !strings.Contains(item.Label, "1.2.3") {
		t.Fatalf("menu label = %q, want the version being installed", item.Label)
	}
	if got := f.updateCaption("zh-Hans", i18n.Region{}, locales.In("zh-Hans")); !strings.Contains(got, "1.2.3") {
		t.Fatalf("caption = %q, want the version being installed", got)
	}

	f.updateInstalling, f.updateInstalled = false, true
	f.checkedUpdate(false, nil, nil)
	if f.update != up || !f.updateInstalled {
		t.Fatal("an up-to-date check dropped the staged update")
	}
	// The staged version speaks from the ready row beside this one: the
	// last-check row keeps reporting the check instead of saying the same
	// thing twice.
	l := locales.In("zh-Hans")
	got := f.updateCaption("zh-Hans", i18n.Region{}, l)
	if strings.Contains(got, l.UpdateInstalled("1.2.3")) {
		t.Fatalf("caption = %q, want the last check alone", got)
	}
	if !strings.Contains(got, l.SettingsUpdateResultLatest()) {
		t.Fatalf("caption = %q, want the check's result", got)
	}
}

// The readers never dereference a missing offer: with only the install
// flags set they fall back to a state without a version instead of
// crashing.
func TestUpdateReadersWithoutOffer(t *testing.T) {
	f := stubUpdater(t).newFeature()
	f.updateInstalling = true
	if item := f.updateMenu(); item.Label == "" {
		t.Fatal("the menu lost its label while installing without an offer")
	}
	if got := f.updateCaption("zh-Hans", i18n.Region{}, locales.In("zh-Hans")); got == "" {
		t.Fatal("the caption is empty while installing without an offer")
	}
	f.updateInstalling, f.updateInstalled = false, true
	if item := f.updateMenu(); item.Label == "" {
		t.Fatal("the menu lost its label with a staged version but no offer")
	}
	if got := f.updateCaption("zh-Hans", i18n.Region{}, locales.In("zh-Hans")); got == "" {
		t.Fatal("the caption is empty with a staged version but no offer")
	}
}

// A found face whose offer vanished (a background check found nothing new
// while the window was open) draws an empty body rather than dereferencing
// the missing update.
func TestFoundFaceWithoutOffer(t *testing.T) {
	f := updateRakko()
	f.updateWinStage = updateStageFound
	v := ui.NewTester(f.updateView, updateFoundW, updateFoundH)
	v.Frame()
	if texts := v.Texts(); len(texts) != 0 {
		t.Fatalf("the face drew %v without an offer", texts)
	}
}

func TestCheckedUpdateNilAndError(t *testing.T) {
	f := stubUpdater(t).newFeature()
	// Up to date: a stale offer clears; the manual check's window says so.
	f.update = &mygo.Update{Version: "9.9.9"}
	f.checkedUpdate(true, nil, nil)
	if f.update != nil {
		t.Fatal("a stale offer survived an up-to-date check")
	}
	if !f.updateWinOpen() || f.updateWinStage != updateStageLatest {
		t.Fatalf("manual up-to-date stage = %v, open = %v", f.updateWinStage, f.updateWinOpen())
	}
	f.updateWindowClosed()
	// Errors: the failed face shows the reason — the specific one when
	// this copy cannot update.
	f.checkedUpdate(true, nil, errors.New("offline"))
	if f.updateWinStage != updateStageFailed {
		t.Fatalf("manual failure stage = %v", f.updateWinStage)
	}
	f.updateWindowClosed()
	f.checkedUpdate(true, nil, mygo.ErrUpdatesDisabled)
	if f.updateWinStage != updateStageFailed || f.updateFailDetail == "" {
		t.Fatalf("disabled-build stage = %v, detail = %q", f.updateWinStage, f.updateFailDetail)
	}
	f.updateWindowClosed()
	// A background failure stays silent apart from rescheduling.
	f.checkedUpdate(false, nil, errors.New("offline"))
	if f.updateWinOpen() || len(strings.Join(f.th().toasts, "\n")) != 0 {
		t.Fatalf("background failure wrote a window or status %q", strings.Join(f.th().toasts, "\n"))
	}
	if !f.updateNext.After(time.Now()) {
		t.Fatal("check did not reschedule")
	}
}

// A stalled feed must not leave updateChecking set forever: the check runs
// under a deadline, and its deadline cancels the request, resets the state
// and schedules the next attempt.
func TestCheckTimeoutResetsState(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.seams.CheckTimeout = 40 * time.Millisecond
	p.checkFn = func(ctx context.Context) (*mygo.Update, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("check ran without a deadline")
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.checkUpdates(true)
	p.settle()
	if f.updateChecking {
		t.Fatal("timed-out check left updateChecking set")
	}
	if !f.updateNext.After(time.Now()) {
		t.Fatal("timed-out check did not reschedule")
	}
	if f.updateWinStage != updateStageFailed {
		t.Fatalf("timeout left stage %v, want failed", f.updateWinStage)
	}
	// The next check is not blocked.
	p.checkFn = nil
	f.checkUpdates(false)
	p.settle()
	if p.checkCount() != 2 {
		t.Fatalf("checks after timeout = %d, want 2", p.checkCount())
	}
}

func TestInstallUpdateFlow(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.update = &mygo.Update{Version: "1.2.3"}
	p.runFn = func(_ context.Context, up *mygo.Update, progress func(int64, int64)) error {
		progress(50, 100)
		progress(100, 100)
		return nil
	}
	f.installUpdate(true)
	if !f.updateInstalling {
		t.Fatal("install did not start")
	}
	p.settle()
	if !f.updateInstalled || f.updateInstalling {
		t.Fatal("install did not finish into installed state")
	}
	if p.runCount() != 1 {
		t.Fatalf("install ran %d times", p.runCount())
	}
	if item := f.updateMenu(); item.Label != "重新启动 Rakko 完成更新" {
		t.Fatalf("post-install menu = %q", item.Label)
	}
	// A background install says nothing on screen: no toast, no footer
	// pill, no capsule. Settings' ready row is its only report.
	if len(strings.Join(f.th().toasts, "\n")) != 0 {
		t.Fatalf("a background install posted a status %q", strings.Join(f.th().toasts, "\n"))
	}
	if note := f.updateStatus(); note != "" {
		t.Fatalf("a background install put %q on the panel", note)
	}
	if !f.updateQuietReady {
		t.Fatal("a background install did not remember that Settings owns the restart row")
	}
	// The restart entry relaunches the app.
	f.updateMenu().Click(nil, nil)
	if p.relaunches() != 1 {
		t.Fatal("restart menu item did not relaunch")
	}
	// installUpdate refuses to run twice over an installed update.
	f.installUpdate(true)
	if p.runCount() != 1 {
		t.Fatal("installed update installed again")
	}
}

// A stalled download must release updateInstalling, keep the offer for a
// retry, and let a later install succeed.
func TestInstallTimeoutResetsState(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.seams.InstallTimeout = 40 * time.Millisecond
	f.update = &mygo.Update{Version: "1.2.3"}
	p.runFn = func(ctx context.Context, _ *mygo.Update, _ func(int64, int64)) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("install ran without a deadline")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	f.installUpdate(true)
	p.settle()
	if f.updateInstalling || f.updateInstalled {
		t.Fatal("timed-out install left the installing/installed state set")
	}
	// A quiet install reports in Settings, not as an error toast: the
	// progress note that was already up is not a failure.
	if strings.Contains(strings.Join(f.th().toasts, "\n"), "失败") {
		t.Fatalf("quiet timeout reported a failure toast: %q", strings.Join(f.th().toasts, "\n"))
	}
	if f.updateLastResult != updateResultFailed {
		t.Fatalf("quiet timeout last result = %v", f.updateLastResult)
	}
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("post-timeout menu = %q", item.Label)
	}
	// Retrying the same offer works.
	p.runFn = nil
	f.installUpdate(true)
	p.settle()
	if !f.updateInstalled {
		t.Fatal("retry after the timeout did not install")
	}
}

func TestInstallUpdateFailure(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.update = &mygo.Update{Version: "1.2.3"}
	p.runFn = func(context.Context, *mygo.Update, func(int64, int64)) error { return errors.New("disk full") }
	// A quiet install (the auto path) fails silently apart from Settings.
	f.installUpdate(true)
	p.settle()
	if f.updateInstalled || f.updateInstalling {
		t.Fatal("failed install marked installed")
	}
	if strings.Contains(strings.Join(f.th().toasts, "\n"), "失败") {
		t.Fatalf("quiet failure reported a toast: %q", strings.Join(f.th().toasts, "\n"))
	}
	if f.updateLastResult != updateResultFailed {
		t.Fatalf("quiet failure last result = %v", f.updateLastResult)
	}
	// The user's own install answers on the window's failed face: the
	// reason stays up with a 重试, instead of a toast that closes the
	// window and disappears eight seconds later.
	f.installUpdate(false)
	p.settle()
	if f.updateWinStage != updateStageFailed || !f.updateWinOpen() {
		t.Fatalf("failed install face = %v open = %v, want failed and open", f.updateWinStage, f.updateWinOpen())
	}
	if detail := f.updateFailDetail; detail != f.host.Loc().UpdateInstallFailedDetail() {
		t.Fatalf("failure detail = %q, want the short %q", detail, f.host.Loc().UpdateInstallFailedDetail())
	}
	if strings.Contains(f.updateFailDetail, "disk full") {
		t.Fatalf("the raw error reached the face: %q", f.updateFailDetail)
	}
}

// The failed face's detail is one short sentence picked by kind: the raw
// Go error is in the log, not in the 146pt page.
func TestUpdateInstallFailureDetailStaysShort(t *testing.T) {
	f := updateRakko()
	l := f.host.Loc()
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"network", errors.New("downloading: read tcp 10.0.0.2:443: connection reset by peer"), l.UpdateInstallNetworkFailed()},
		{"stall", errors.New("the download broke 6 times: the connection sent nothing for 45s"), l.UpdateInstallNetworkFailed()},
		{"unsigned", errors.New("the update is not signed with the app's key"), l.UpdateInstallVerifyFailed()},
		{"short body", errors.New("downloaded 3 bytes, want 4096"), l.UpdateInstallVerifyFailed()},
		{"other", errors.New("disk full"), l.UpdateInstallFailedDetail()},
	} {
		if got := f.updateInstallFailureDetail(tc.err); got != tc.want {
			t.Errorf("%s: detail = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A long reason cannot push the failed face's buttons out of its 400×146
// window: the detail is clamped, and both controls stay inside.
func TestUpdateFailedFaceKeepsItsButtonsForALongReason(t *testing.T) {
	f := updateRakko()
	f.update = &mygo.Update{Version: "1.2.3"}
	f.updateWinStage = updateStageFailed
	f.updateFailDetail = strings.Repeat("the update server closed the connection in the middle of the body ", 8)
	w, h := f.updateWinSize(updateStageFailed)
	v := ui.NewTester(f.updateView, float32(w), float32(h))
	v.SetLocale("zh-Hans")
	v.Frame()
	for _, label := range []string{"好", "重试"} {
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("the failed face lost %q: %v", label, v.Texts())
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > float32(w) || r.Y+r.H > float32(h) {
			t.Fatalf("%q at %+v is outside the %dx%d window", label, r, w, h)
		}
	}
}

func TestUpdateStatusStates(t *testing.T) {
	f := updateRakko()
	if got := f.updateStatus(); got != "" {
		t.Fatalf("idle footer note = %q, want none", got)
	}
	f.update = &mygo.Update{Version: "1.2.3"}
	if got := f.updateStatus(); !strings.Contains(got, "发现新版本 v1.2.3") {
		t.Fatalf("available note = %q", got)
	}
	f.updateInstalling = true
	if got := f.updateStatus(); !strings.Contains(got, "正在下载更新 v1.2.3") {
		t.Fatalf("installing note = %q", got)
	}
	f.updateProgress = 0.5
	if got := f.updateStatus(); !strings.Contains(got, "50%") {
		t.Fatalf("progress note = %q", got)
	}
	f.updateInstalling, f.updateInstalled = false, true
	if got := f.updateStatus(); !strings.Contains(got, "已安装") || !strings.Contains(got, "重新启动") {
		t.Fatalf("installed note = %q", got)
	}
}

func TestUpdateMenuDefaultStates(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	if item := f.updateMenu(); item.Label != "检查更新…" {
		t.Fatalf("idle menu = %q", item.Label)
	}
	f.updateChecking = true
	if item := f.updateMenu(); item.Label != "正在检查更新…" || !item.Disabled {
		t.Fatalf("checking menu = %q disabled=%v", item.Label, item.Disabled)
	}
	f.updateChecking = false
	f.update, f.updateInstalling = &mygo.Update{Version: "1.2.3"}, true
	f.updateProgress = 0.42
	if item := f.updateMenu(); item.Label != "正在安装更新（v1.2.3 · 42%）" || !item.Disabled {
		t.Fatalf("installing menu = %q disabled=%v", item.Label, item.Disabled)
	}
	// A manual check must not start while checking or installing.
	f.checkUpdates(true)
	if p.checkCount() != 0 {
		t.Fatal("checkUpdates doubled an in-flight check")
	}
}

func TestSetAutoCheckUpdates(t *testing.T) {
	f := updateRakko()
	f.th().dir = t.TempDir()
	// The switch goes through applySettings, so settings.json must hold the
	// new value; turning it back on schedules a check right away.
	f.setAutoCheckUpdates(false)
	if f.th().settings.AutoCheckUpdates {
		t.Fatal("turning off did not apply")
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || loaded.AutoCheckUpdates {
		t.Fatalf("settings.json not saved: %+v, %v", loaded, err)
	}
	f.setAutoCheckUpdates(true)
	if !f.th().settings.AutoCheckUpdates || f.updateNext.IsZero() {
		t.Fatal("turning on did not schedule a check")
	}
}

// A version the user skipped stays quiet: the automatic path never
// prompts and never installs it, its footer and menu entries hide, and
// asking again (a manual check) lifts the skip and opens the found face.
func TestSkipUpdateVersion(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.th().dir = t.TempDir()
	f.update = &mygo.Update{Version: "1.2.3"}
	f.updateWinStage = updateStageFound
	f.updateWinMarked = true
	f.skipUpdateVersion()
	if f.th().settings.UpdateSkippedVersion != "1.2.3" {
		t.Fatal("skip did not persist the version")
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || loaded.UpdateSkippedVersion != "1.2.3" {
		t.Fatalf("settings.json not saved: %+v, %v", loaded, err)
	}
	if f.updateWinOpen() {
		t.Fatal("skip left the window open")
	}
	if got := f.updateStatus(); got != "" {
		t.Fatalf("skipped version still shows the footer: %q", got)
	}
	if item := f.updateMenu(); item.Label != "检查更新…" {
		t.Fatalf("skipped version's menu = %q", item.Label)
	}
	// An automatic re-find of the same version prompts nothing and
	// installs nothing — even with UpdateAutoInstall on.
	f.th().settings.UpdateAutoInstall = true
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	if f.updateWinOpen() || p.runCount() != 0 {
		t.Fatalf("skipped version opened the window or installed: open=%v runs=%d",
			f.updateWinOpen(), p.runCount())
	}
	// A newer version is a different story — it installs quietly.
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.4"}, nil)
	p.settle()
	if p.runCount() != 1 || !f.updateInstalled {
		t.Fatal("auto-install ignored a version newer than the skip")
	}
}

// 稍后提醒我 writes the version and its deadline and silences it for the
// quiet period; once that lapses an automatic check prompts again.
func TestRemindUpdateLater(t *testing.T) {
	f := stubUpdater(t).newFeature()
	f.th().dir = t.TempDir()
	f.update = &mygo.Update{Version: "1.2.3"}
	f.updateWinStage = updateStageFound
	f.updateWinMarked = true
	before := time.Now()
	f.remindUpdateLater()
	if f.th().settings.UpdateRemindVersion != "1.2.3" ||
		f.th().settings.UpdateRemindUntil <= before.Unix() {
		t.Fatalf("remind persisted %q until %d",
			f.th().settings.UpdateRemindVersion, f.th().settings.UpdateRemindUntil)
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || loaded.UpdateRemindVersion != "1.2.3" {
		t.Fatalf("settings.json not saved: %+v, %v", loaded, err)
	}
	if f.updateWinOpen() {
		t.Fatal("remind left the window open")
	}
	// Re-found inside the quiet period: nothing.
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	f.tickUpdates(time.Now().Add(2 * time.Second))
	if f.updateWinOpen() {
		t.Fatal("deferred version prompted inside its quiet period")
	}
	// Past the deadline the same version may prompt again.
	f.th().settings.UpdateRemindUntil = time.Now().Add(-time.Minute).Unix()
	if !updateShouldPrompt(&mygo.Update{Version: "1.2.3"}, f.th().settings, time.Now()) {
		t.Fatal("lapsed remind window still blocks the prompt")
	}
}

// 以后自动下载并安装更新: an automatic check installs entirely in the
// background — no downloading face, no ready window, nothing on the shell —
// and leaves the restart entry to Settings › 关于 › 更新.
func TestAutoInstallRunsQuiet(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.th().settings.UpdateAutoInstall = true
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	if !f.updateInstalling {
		t.Fatal("auto-install did not start the download")
	}
	if f.updateWinOpen() {
		t.Fatal("quiet install opened the window")
	}
	p.settle()
	if !f.updateInstalled {
		t.Fatal("auto-install did not finish")
	}
	if !f.updateQuietReady {
		t.Fatal("auto-install did not leave the restart row to Settings")
	}
	if len(strings.Join(f.th().toasts, "\n")) != 0 || f.updateStatus() != "" {
		t.Fatalf("auto-install reported on the shell: status %q, note %q", f.th().toasts, f.updateStatus())
	}
	for _, step := range []time.Duration{2 * time.Second, 3 * time.Second} {
		f.tickUpdates(time.Now().Add(step))
		if f.updateWinOpen() {
			t.Fatal("quiet install opened a window on a later tick")
		}
	}
}

// The found window's 自动下载并安装 toggle writes the setting through the
// single applySettings path, and the default is off.
func TestUpdateAutoInstallSetting(t *testing.T) {
	f := updateRakko()
	f.th().dir = t.TempDir()
	if f.th().settings.UpdateAutoInstall {
		t.Fatal("UpdateAutoInstall defaults on")
	}
	f.setUpdateAutoInstall(true)
	if !f.th().settings.UpdateAutoInstall {
		t.Fatal("setUpdateAutoInstall did not apply")
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || !loaded.UpdateAutoInstall {
		t.Fatalf("settings.json not saved: %+v, %v", loaded, err)
	}
}

// 取消 on the checking face buries the late result: it is still recorded
// and rescheduled, but no face opens and a found version neither prompts
// nor installs on its own — the user dismissed this check, the ordinary
// offer keeps it reachable.
func TestCancelCheckBuriesResult(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	p.checkFn = func(context.Context) (*mygo.Update, error) {
		return &mygo.Update{Version: "1.2.3"}, nil
	}
	f.checkUpdates(true)
	if f.updateWinStage != updateStageChecking || !f.updateWinOpen() {
		t.Fatal("manual check did not open the checking face")
	}
	f.cancelUpdateCheck()
	p.settle()
	if f.updateChecking {
		t.Fatal("canceled check left updateChecking set")
	}
	if f.updateWinOpen() {
		t.Fatal("canceled check's result opened a face")
	}
	if f.update == nil || f.update.Version != "1.2.3" {
		t.Fatal("canceled check's found version was dropped")
	}
	if p.runCount() != 0 {
		t.Fatal("canceled check's result installed")
	}
	if !f.updateNext.After(time.Now()) {
		t.Fatal("canceled check did not reschedule")
	}
	f.tickUpdates(time.Now().Add(2 * time.Second))
	if f.updateWinOpen() {
		t.Fatal("canceled check's found version prompted")
	}
	// The offer stands on the tray menu.
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("post-cancel menu = %q", item.Label)
	}
}

// The downloading face's 取消 kills the request and the late result
// counts as a cancel, not a failure: no error toast, the offer stays.
func TestCancelInstallKeepsOffer(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.update = &mygo.Update{Version: "1.2.3"}
	started := make(chan struct{})
	p.runFn = func(ctx context.Context, _ *mygo.Update, _ func(int64, int64)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	// The real install runs on the worker, not inline: it must be able to
	// block until the cancel arrives.
	f.seams.GoWork = func(fn func()) { go fn() }
	f.installUpdate(false)
	<-started
	if f.updateWinStage != updateStageDownloading || !f.updateWinOpen() {
		t.Fatal("install did not open the downloading face")
	}
	f.cancelUpdateInstall()
	p.waitCallback(t)
	if f.updateInstalling || f.updateInstalled {
		t.Fatal("canceled install left installing/installed set")
	}
	if strings.Contains(strings.Join(f.th().toasts, "\n"), "失败") {
		t.Fatalf("cancel reported as a failure: %q", strings.Join(f.th().toasts, "\n"))
	}
	if f.update == nil || f.updateInstalling {
		t.Fatal("cancel lost the offer")
	}
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("post-cancel menu = %q", item.Label)
	}
}

// A found version announces on the tray menu and the footer pill whether
// it was prompted or not.
func TestFoundAnnouncesMenuAndStatus(t *testing.T) {
	f := stubUpdater(t).newFeature()
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("menu = %q", item.Label)
	}
	if got := f.updateStatus(); !strings.Contains(got, "1.2.3") {
		t.Fatalf("footer = %q", got)
	}
}

// Empty release notes hide the notes card and the window shortens: the
// found face draws its headline, checkbox and three actions, but no card,
// and every control stays inside the shortened window.
func TestFoundFaceWithoutNotes(t *testing.T) {
	f := updateRakko()
	f.th().dir = t.TempDir()
	f.update = &mygo.Update{Version: "1.2.3", Notes: "   "}
	f.updateWinStage = updateStageFound
	l := locales.In("zh-Hans")
	w, h := f.updateWinSize(updateStageFound)
	if h >= updateFoundH {
		t.Fatalf("empty notes left the window tall: %dx%d", w, h)
	}
	v := ui.NewTester(f.updateView, float32(w), float32(h))
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()

	texts := strings.Join(v.Texts(), "\n")
	if !strings.Contains(texts, l.UpdateFoundTitle()) {
		t.Fatalf("the headline is missing; texts %v", v.Texts())
	}
	// The notes card is gone: a 206pt card plus its 18pt gap would push the
	// buttons out of this window.
	if r, ok := v.Find(l.UpdateFoundTitle()); !ok || r.Y+r.H > float32(h) {
		t.Fatalf("headline outside the %dpt window: %+v", h, r)
	}
	for _, want := range []string{
		l.UpdateAutoInstallRow(), l.UpdateSkipVersion(), l.UpdateLater(), l.UpdateInstallNow(),
	} {
		r, ok := v.Find(want)
		if !ok {
			t.Fatalf("%q missing from the short face; texts %v", want, v.Texts())
		}
		if r.X < -0.5 || r.Y < -0.5 || r.X+r.W > float32(w)+0.5 || r.Y+r.H > float32(h)+0.5 {
			t.Fatalf("%q at %+v leaves the %dx%d window", want, r, w, h)
		}
	}
}

// The found face's checkbox writes the setting through applySettings: a
// click persists it, it is off by default, and a second click turns it
// back off.
func TestUpdateAutoRowPersistsClick(t *testing.T) {
	f := updateRakko()
	f.th().dir = t.TempDir()
	f.update = &mygo.Update{Version: "1.2.3"}
	f.updateWinStage = updateStageFound
	l := locales.In("zh-Hans")
	v := ui.NewTester(f.updateView, updateFoundW, updateFoundMin)
	v.SetLocale("zh-Hans")
	v.Frame()
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !f.th().settings.UpdateAutoInstall {
		t.Fatal("the click did not turn the setting on")
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || !loaded.UpdateAutoInstall {
		t.Fatalf("settings.json not saved: %+v, %v", loaded, err)
	}
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if f.th().settings.UpdateAutoInstall {
		t.Fatal("the second click did not turn it off")
	}
	loaded, err = settings.Load(f.th().dir)
	if err != nil || loaded.UpdateAutoInstall {
		t.Fatalf("settings.json kept the old value: %+v, %v", loaded, err)
	}
}

// TestUpdateQuietReadyClearsOnANewerOffer: a background install leaves the
// restart wording to Settings for the version it staged. When a later check
// finds a newer version, that wording must go with the old version instead
// of hiding the new one's panel notice — and a foreground install clears
// the flag again for the same reason.
func TestUpdateQuietReadyClearsOnANewerOffer(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.th().settings.UpdateAutoInstall = true
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.3"}, nil)
	p.settle()
	if !f.updateQuietReady || !f.updateInstalled {
		t.Fatalf("quiet install left quiet=%v installed=%v", f.updateQuietReady, f.updateInstalled)
	}
	// The user turns the background install off; a later check finds a newer
	// version while the old one is staged but not restarted.
	f.th().settings.UpdateAutoInstall = false
	f.checkedUpdate(false, &mygo.Update{Version: "1.2.4"}, nil)
	if f.updateQuietReady {
		t.Fatal("a newer offer kept the old quiet restart flag")
	}
	if f.updateInstalled {
		t.Fatal("a newer offer kept updateInstalled")
	}
	if f.update == nil || f.update.Version != "1.2.4" {
		t.Fatalf("offered update = %+v, want 1.2.4", f.update)
	}
	// A foreground install of the new version owns the panel's notice.
	f.updateQuietReady = true
	f.updateInstalled = false
	f.installUpdate(false)
	p.settle()
	if !f.updateInstalled || f.updateQuietReady {
		t.Fatalf("foreground install left installed=%v quiet=%v", f.updateInstalled, f.updateQuietReady)
	}
}

// installUpdate repaints Settings the moment it takes the state, not
// when the first progress callback arrives: the 检查更新 row greys out at
// once, and the 关于 caption picks the downloading wording up from the
// same repaint.
func TestInstallStartRepaintsSettingsAtOnce(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.update = &mygo.Update{Version: "1.2.3"}
	f.th().repaints = 0
	p.runFn = func(context.Context, *mygo.Update, func(int64, int64)) error {
		if f.th().repaints == 0 {
			t.Error("the install started without repainting Settings")
		}
		return nil
	}
	f.installUpdate(true)
	p.settle()
	if f.th().repaints == 0 {
		t.Fatal("no start-of-install repaint reached Settings")
	}
}

// A cancel that arrives from outside the window's own 取消 — the context
// dies with context.Canceled while the downloading face is still up —
// must clear the stale bytes and close the zombie window, not strand it
// on an empty progress bar while Settings reports the offer again.
func TestInstallCancelClearsBytesAndClosesAZombieWindow(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.update = &mygo.Update{Version: "1.2.3"}
	started := make(chan struct{})
	p.runFn = func(ctx context.Context, _ *mygo.Update, _ func(int64, int64)) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	// The real install runs on the worker, not inline: it must be able to
	// block until the cancel arrives.
	f.seams.GoWork = func(fn func()) { go fn() }
	f.installUpdate(false)
	<-started
	if !f.updateWinOpen() || f.updateWinStage != updateStageDownloading {
		t.Fatalf("install face = %v open = %v", f.updateWinStage, f.updateWinOpen())
	}
	// Half-downloaded bytes, as a real progress callback leaves them.
	f.updateBytes, f.updateTotal = 7_000_000, 19_000_000
	// The context dies without the window's 取消 — nothing sets
	// updateCanceled, nothing closes the window first.
	f.updateInstallCancel()
	p.waitCallback(t)
	if f.updateInstalling || f.updateInstalled {
		t.Fatal("the canceled install left installing/installed set")
	}
	if f.updateBytes != 0 || f.updateTotal != 0 {
		t.Fatalf("stale bytes %d/%d survived the cancel", f.updateBytes, f.updateTotal)
	}
	if f.updateWinOpen() {
		t.Fatal("a canceled install left the downloading window open")
	}
	if strings.Contains(strings.Join(f.th().toasts, "\n"), "失败") {
		t.Fatalf("a cancel was reported as a failure: %q", strings.Join(f.th().toasts, "\n"))
	}
	// The offer stays: the user can install again.
	if item := f.updateMenu(); !strings.Contains(item.Label, "安装更新（v1.2.3）") {
		t.Fatalf("post-cancel menu = %q", item.Label)
	}
}

// Relative update dates are calendar-day categories, checked against an
// explicit clock rather than whichever date the native suite finishes on.
func TestUpdateWhenClassifiesCalendarDays(t *testing.T) {
	l := locales.In("zh-Hans")
	f := updateRakko()
	now := time.Date(2026, 10, 29, 15, 30, 0, 0, time.Local)
	today := time.Date(2026, 10, 29, 9, 12, 0, 0, time.Local)
	when := func(at time.Time) string { return f.updateWhen("zh-Hans", i18n.Region{}, l, at, now) }
	if got := when(today); got != l.SettingsUpdateToday("09:12") {
		t.Fatalf("today = %q", got)
	}
	if got := when(time.Date(2026, 10, 28, 21, 5, 0, 0, time.Local)); got != l.SettingsUpdateYesterday("21:05") {
		t.Fatalf("yesterday = %q", got)
	}
	if got := when(time.Date(2026, 10, 20, 8, 0, 0, 0, time.Local)); got != l.SettingsUpdateOn("2026-10-20 08:00") {
		t.Fatalf("older = %q", got)
	}
	// Yesterday across a month (and a year) boundary.
	firstOfMonth := time.Date(2026, 11, 1, 10, 0, 0, 0, time.Local)
	if got := f.updateWhen("zh-Hans", i18n.Region{}, l, time.Date(2026, 10, 31, 12, 0, 0, 0, time.Local), firstOfMonth); got != l.SettingsUpdateYesterday("12:00") {
		t.Fatalf("yesterday across a month = %q", got)
	}
	newYear := time.Date(2027, 1, 1, 10, 0, 0, 0, time.Local)
	if got := f.updateWhen("zh-Hans", i18n.Region{}, l, time.Date(2026, 12, 31, 23, 30, 0, 0, time.Local), newYear); got != l.SettingsUpdateYesterday("23:30") {
		t.Fatalf("yesterday across a year = %q", got)
	}
}

// New(host) is a complete constructor: drawing the update window with the
// default seams must not call a nil icon probe.
func TestNewDrawsWithTheDefaultIconSeam(t *testing.T) {
	f := New(&updateHost{settings: settings.Default()})
	view := ui.NewTester(func() { f.updateIcon(56) }, 100, 100)
	view.Frame()
}

// 更新窗口的“以后自动下载并安装更新”勾选同样先保存再改变状态：
// 临时设置目录不可写时，已挂载的勾选框和运行设置都保持原值；恢复可写后
// 再点击才保存并改变更新设置。
func TestUpdateAutoRowRollsBackWhenSaveFails(t *testing.T) {
	f := updateRakko()
	goodDir := t.TempDir()
	f.th().dir = goodDir
	f.update = &mygo.Update{Version: "1.2.3"}
	f.updateWinStage = updateStageFound
	l := locales.In("zh-Hans")
	v := ui.NewTester(f.updateView, updateFoundW, updateFoundMin)
	v.SetLocale("zh-Hans")
	v.Frame()
	if v.Checked(l.UpdateAutoInstallRow()) {
		t.Fatal("auto-install checkbox started checked")
	}

	// 确定性写入失败：目录暂时指向普通文件（ENOTDIR，root 也失败）。
	notDir := filepath.Join(t.TempDir(), "settings-not-a-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.th().dir = notDir
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if f.th().settings.UpdateAutoInstall {
		t.Fatal("failed save changed the running auto-install setting")
	}
	if v.Checked(l.UpdateAutoInstallRow()) {
		t.Fatal("mounted checkbox stayed checked despite the failed save")
	}

	f.th().dir = goodDir
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !f.th().settings.UpdateAutoInstall {
		t.Fatal("auto-install did not turn on after the directory became writable")
	}
	if !v.Checked(l.UpdateAutoInstallRow()) {
		t.Fatal("mounted checkbox stayed unchecked after the successful save")
	}
	loaded, err := settings.Load(f.th().dir)
	if err != nil || !loaded.UpdateAutoInstall {
		t.Fatalf("settings.json did not persist auto-install: %+v, %v", loaded, err)
	}

	// Turning it off while the save fails must keep both the setting and the
	// mounted checkbox on.
	f.th().dir = notDir
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !f.th().settings.UpdateAutoInstall || !v.Checked(l.UpdateAutoInstallRow()) {
		t.Fatal("failed off save turned auto-install off")
	}
	f.th().dir = goodDir
	if err := v.Click(l.UpdateAutoInstallRow()); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if f.th().settings.UpdateAutoInstall || v.Checked(l.UpdateAutoInstallRow()) {
		t.Fatal("auto-install did not turn off after the directory became writable")
	}
	loaded, err = settings.Load(f.th().dir)
	if err != nil || loaded.UpdateAutoInstall {
		t.Fatalf("settings.json did not persist auto-install off: %+v, %v", loaded, err)
	}
}

// TestUpdateNextWakeHidesDueCheckWhileInFlight: once a due updateNext has
// started a check, NextWake must not keep reporting that deadline until the
// result lands; the shell would clamp it to now and spin on the main thread.
func TestUpdateNextWakeHidesDueCheckWhileInFlight(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	now := time.Now()
	f.tickUpdates(now)
	f.tickUpdates(now.Add(updateFirstDelay))
	if !f.updateChecking {
		t.Fatal("due tick did not leave a check in flight")
	}
	if got := f.NextWake(); !got.IsZero() {
		t.Fatalf("NextWake while checking = %v, want zero", got)
	}
	p.settle()
	if f.updateChecking {
		t.Fatal("check still in flight after settle")
	}
	if got := f.NextWake(); got.IsZero() || !got.After(time.Now()) {
		t.Fatalf("NextWake after reschedule = %v, want a future deadline", got)
	}
	// An install in flight hides the schedule the same way.
	f.updateInstalling = true
	f.updateNext = time.Now().Add(-time.Second)
	if got := f.NextWake(); !got.IsZero() {
		t.Fatalf("NextWake while installing = %v, want zero", got)
	}
}

// TestUpdateNextWakeClearedWhenAutoCheckOff: turning auto-check off clears
// the stored deadline, and NextWake ignores any updateNext while it is off.
func TestUpdateNextWakeClearedWhenAutoCheckOff(t *testing.T) {
	p := stubUpdater(t)
	f := p.newFeature()
	f.updateNext = time.Now().Add(time.Hour)
	if !f.setAutoCheckUpdates(false) {
		t.Fatal("turning auto-check off failed")
	}
	if !f.updateNext.IsZero() {
		t.Fatalf("updateNext = %v after turning off, want zero", f.updateNext)
	}
	if got := f.NextWake(); !got.IsZero() {
		t.Fatalf("NextWake with auto-check off = %v, want zero", got)
	}
	// Even a deadline set behind the setter's back is ignored while off.
	f.updateNext = time.Now().Add(time.Minute)
	if got := f.NextWake(); !got.IsZero() {
		t.Fatalf("NextWake ignored the off setting: %v", got)
	}
	if !f.setAutoCheckUpdates(true) || f.updateNext.IsZero() {
		t.Fatal("turning auto-check on did not reschedule")
	}
	if got := f.NextWake(); got.IsZero() {
		t.Fatal("NextWake zero after turning auto-check on")
	}
}
