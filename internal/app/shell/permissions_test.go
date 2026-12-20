//go:build darwin

package shell

// Tests for the 系统权限 unified entry: the tray item's count, the Settings
// group's one row and one switch (all granted, partly missing, walking,
// relaunching), the guided walk (skipping granted items, Full Disk Access
// first, the relaunch stage), and the relaunch command's arguments. Every
// probe, request and System Settings open is a seam; no test reads or
// changes a real permission.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
)

type permStubs struct {
	fda, ax, screen bool
	fdaRequests     int
	axRequests      int
	scRequests      int
	paneOpens       int
}

type fakePermissionTimer struct{ stopped bool }

func (f *fakePermissionTimer) Stop() bool {
	was := !f.stopped
	f.stopped = true
	return was
}

type permissionClock struct {
	timers []*fakePermissionTimer
	fns    []func()
	delays []time.Duration
}

func (c *permissionClock) after(d time.Duration, fn func()) appprefs.Timer {
	t := &fakePermissionTimer{}
	c.timers = append(c.timers, t)
	c.fns = append(c.fns, fn)
	c.delays = append(c.delays, d)
	return t
}

func (c *permissionClock) fireLast(t *testing.T) {
	t.Helper()
	if len(c.fns) == 0 {
		t.Fatal("no permission timer was armed")
	}
	c.fns[len(c.fns)-1]()
}

func (c *permissionClock) last() *fakePermissionTimer {
	if len(c.timers) == 0 {
		return nil
	}
	return c.timers[len(c.timers)-1]
}

func stubPermissions(t *testing.T) (*permStubs, *permissionClock) {
	t.Helper()
	st := &permStubs{}
	clk := &permissionClock{}
	old := launchSeams.PrefsSeams
	base := old()
	launchSeams.PrefsSeams = func() appprefs.Seams {
		s := base
		s.FullDiskProbe = func() bool { return st.fda }
		s.AccessibilityProbe = func() bool { return st.ax }
		s.ScreenCaptureProbe = func() bool { return st.screen }
		s.FullDiskRequest = func() bool { st.fdaRequests++; return st.fda }
		s.AccessibilityRequest = func() bool { st.axRequests++; return st.ax }
		s.ScreenCaptureRequest = func() bool { st.scRequests++; return st.screen }
		s.OpenPrivacyPane = func() { st.paneOpens++ }
		s.AfterFunc = clk.after
		s.RunOnMain = func(fn func()) { fn() }
		return s
	}
	t.Cleanup(func() { launchSeams.PrefsSeams = old })
	return st, clk
}

func permissionTrayLabels(t *testing.T) []string {
	t.Helper()
	labels := []string{}
	for _, it := range (&rakko{settings: settings.Default()}).trayMenu().Items() {
		labels = append(labels, it.Label)
	}
	return labels
}

// permissionRowCaption is the row's state caption in the last frame.
func permissionRowCaption(t *testing.T, view *ui.Tester) string {
	t.Helper()
	// The caption lives on the 系统权限 page; open it when the test has not.
	isCaption := func(s string) bool {
		switch {
		case strings.HasPrefix(s, "还差 "):
			// The sidebar's status is 还差 N 项权限; the row's caption names
			// the permissions after 项：.
			return strings.Contains(s, "项：")
		}
		return strings.HasPrefix(s, "已全部开启（") || strings.HasPrefix(s, "第 ") ||
			strings.HasPrefix(s, "还差最后一步")
	}
	found := false
	for _, text := range view.Texts() {
		if isCaption(text) {
			found = true
		}
	}
	if !found {
		openSettingsPage(t, view, "系统权限")
	}
	for _, text := range view.Texts() {
		if isCaption(text) {
			return text
		}
	}
	t.Fatalf("no permission caption in the frame; texts=%v", view.Texts())
	return ""
}

// clickPermissionSwitch targets the switch row immediately after screen recording.
func clickPermissionSwitch(t *testing.T, view *ui.Tester) {
	t.Helper()
	openSettingsPage(t, view, "系统权限")
	r, ok := view.Find("屏幕录制")
	if !ok {
		t.Fatal("screen recording permission row missing")
	}
	view.ClickAt(ui.Point{X: r.X + 10, Y: r.Y + r.H/2 + 58})
}

func TestPermissionTrayItemCountsMissing(t *testing.T) {
	for _, tt := range []struct {
		name          string
		fda, ax, scre bool
		want          string
		wantDisable   bool
	}{
		{"all missing", false, false, false, "开启系统权限（还差 3 项）…", false},
		{"screen missing", true, true, false, "开启系统权限（还差 1 项）…", false},
		{"full disk missing", false, true, true, "开启系统权限（还差 1 项）…", false},
		{"two missing", true, false, false, "开启系统权限（还差 2 项）…", false},
		{"all granted", true, true, true, "系统权限已全部开启", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			st, _ := stubPermissions(t)
			st.fda, st.ax, st.screen = tt.fda, tt.ax, tt.scre
			a := &rakko{settings: settings.Default()}
			item := a.prefsFeature().PermissionMenuItem()
			if item.Label != tt.want {
				t.Fatalf("tray label = %q, want %q", item.Label, tt.want)
			}
			if item.Disabled != tt.wantDisable {
				t.Fatalf("tray disabled = %v, want %v", item.Disabled, tt.wantDisable)
			}
			// The item replaces the old guard entry in the same position.
			labels := permissionTrayLabels(t)
			if len(labels) < 2 || labels[1] != tt.want {
				t.Fatalf("permission item is not second in the tray: %v", labels)
			}
		})
	}
}

// The tray item starts the same walk the switch does, over what is missing.
func TestPermissionTrayItemStartsTheWalk(t *testing.T) {
	st, _ := stubPermissions(t)
	a := &rakko{settings: settings.Default()}
	opened := 0
	a.prefsFeature().SetOpenForTest(func() { opened++ })
	item := a.prefsFeature().PermissionMenuItem()
	if item.Click == nil {
		t.Fatal("the tray item must start the walk")
	}
	item.Click(nil, nil)
	if opened != 1 {
		t.Fatalf("the tray item did not open the Settings window: %d", opened)
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionWaiting {
		t.Fatalf("the tray item did not start the walk: %v", a.prefsFeature().PermissionStage())
	}
	if a.prefsFeature().Page() != appprefs.PagePermissions {
		t.Fatalf("the tray item left the window on %v", a.prefsFeature().Page())
	}
	if st.fdaRequests != 1 || st.axRequests != 0 || st.scRequests != 0 {
		t.Fatalf("the walk did not start with Full Disk Access: fda=%d ax=%d screen=%d",
			st.fdaRequests, st.axRequests, st.scRequests)
	}
}

// 开启系统权限… shows the 系统权限 page even when the window is already open
// on another one.
func TestShowPermissionsSwitchesToItsPage(t *testing.T) {
	_, _ = stubPermissions(t)
	a := &rakko{settings: settings.Default()}
	a.prefsFeature().SetPage(appprefs.PageClipboard)
	a.prefsFeature().SetOpenForTest(func() {})
	a.prefsFeature().ShowPermissions()
	if a.prefsFeature().Page() != appprefs.PagePermissions {
		t.Fatalf("showPermissions left the window on %v", a.prefsFeature().Page())
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionWaiting {
		t.Fatalf("showPermissions did not start the walk: %v", a.prefsFeature().PermissionStage())
	}
}

// The 系统权限 page lists every permission with its live state above the one
// switch that walks the user through what is missing: the old window's two
// design goals (one entry point, one place to see the state) on one page.
func TestSettingsPermissionsPageListsEveryPermission(t *testing.T) {
	_, _ = stubPermissions(t)
	_, view := newSettingsRakko(t)
	openSettingsPage(t, view, "系统权限")
	for _, gone := range []string{"文件访问 · 完整磁盘访问", "全部开启…", "Rakko 需要"} {
		if view.HasText(gone) {
			t.Fatalf("the removed per-permission UI still shows %q; texts=%v", gone, view.Texts())
		}
	}
	ps := appprefs.SystemPermissions()
	for _, p := range ps {
		if !view.HasText(p.Short) {
			t.Fatalf("permission %q lacks its row; texts=%v", p.ID, view.Texts())
		}
	}
	for _, want := range []string{
		"系统权限",
		"未开启",
	} {
		if !view.HasText(want) {
			t.Fatalf("the page lacks %q; texts=%v", want, view.Texts())
		}
	}
}

// The switch state follows the probes: on only when everything is granted,
// off while anything is missing, and the caption names what is left.
func TestPermissionSwitchStates(t *testing.T) {
	st, _ := stubPermissions(t)
	a, view := newSettingsRakko(t)

	// All missing: off, and turning it on starts the walk.
	clickPermissionSwitch(t, view)
	view.Frame()
	if st.fdaRequests != 1 || a.prefsFeature().PermissionStage() != appprefs.PermissionWaiting {
		t.Fatalf("turning the switch on did not start the walk: stage=%v fda=%d", a.prefsFeature().PermissionStage(), st.fdaRequests)
	}
	if got := permissionRowCaption(t, view); !strings.HasPrefix(got, "第 1/3 项：") {
		t.Fatalf("walking caption = %q", got)
	}
	a.prefsFeature().StopPermissionFlow()
	view.Frame()

	// Two missing: still off, and the caption names them in list order.
	st.fda, st.ax, st.screen = true, false, false
	a.prefsFeature().Repaint()
	view.Frame()
	if !view.HasText("还差 2 项：辅助功能、屏幕录制") {
		t.Fatalf("missing-permissions caption absent; texts=%v", view.Texts())
	}

	// All granted: on, and no missing caption remains.
	st.ax, st.screen = true, true
	a.prefsFeature().Repaint()
	view.Frame()
	if view.HasText("还差") {
		t.Fatalf("all-granted switch still shows missing caption; texts=%v", view.Texts())
	}
}

// The switch is on only when everything is granted: turning it off in that
// state cannot revoke anything, so it opens 隐私与安全性 and the row's probe
// keeps the switch on.
func TestPermissionSwitchOffOpensPrivacyPane(t *testing.T) {
	st, _ := stubPermissions(t)
	st.fda, st.ax, st.screen = true, true, true
	a, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	view.Frame()
	if st.paneOpens != 1 {
		t.Fatalf("turning the switch off opened the pane %d times, want 1", st.paneOpens)
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("turning the switch off started a walk: %v", a.prefsFeature().PermissionStage())
	}
	if !st.fda || !st.ax || !st.screen {
		t.Fatal("turning the switch off changed granted permissions")
	}
	if st.fdaRequests+st.axRequests+st.scRequests != 0 {
		t.Fatal("turning the switch off requested a permission")
	}
}

// The walk covers the missing items only, in list order: Full Disk Access,
// then Accessibility, then screen recording.
func TestPermissionFlowOrderSkipsGranted(t *testing.T) {
	st, clk := stubPermissions(t)
	st.fda, st.ax = true, false
	a, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	view.Frame()
	if st.fdaRequests != 0 {
		t.Fatalf("a granted Full Disk Access was requested: %d", st.fdaRequests)
	}
	if st.axRequests != 1 || st.scRequests != 0 {
		t.Fatalf("the walk did not start at Accessibility: ax=%d screen=%d", st.axRequests, st.scRequests)
	}
	if got := permissionRowCaption(t, view); !strings.HasPrefix(got, "第 1/2 项：") {
		t.Fatalf("walking caption = %q", got)
	}
	if !view.HasText("停止") {
		t.Fatal("the walk must offer 停止")
	}
	// A poll while the switch is still off stays on the same step.
	clk.fireLast(t)
	view.Frame()
	if st.scRequests != 0 || !strings.HasPrefix(permissionRowCaption(t, view), "第 1/2 项：") {
		t.Fatalf("an ungranted poll advanced the walk: screen=%d", st.scRequests)
	}
	// The grant lands in System Settings; the poll sees it and moves on.
	st.ax = true
	clk.fireLast(t)
	view.Frame()
	if st.scRequests != 1 {
		t.Fatalf("screen recording not requested after Accessibility: %d", st.scRequests)
	}
	if got := permissionRowCaption(t, view); !strings.HasPrefix(got, "第 2/2 项：") {
		t.Fatalf("second step caption = %q", got)
	}
	// The screen step hands over to the relaunch step.
	clk.fireLast(t)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionRelaunch {
		t.Fatalf("the screen step did not reach the relaunch stage: %v", a.prefsFeature().PermissionStage())
	}
	view.Frame()
	if got := permissionRowCaption(t, view); got != "还差最后一步：重新打开 Rakko 才生效" {
		t.Fatalf("relaunch caption = %q", got)
	}
	if !view.HasText("重新打开 Rakko") {
		t.Fatalf("the relaunch button is missing; texts=%v", view.Texts())
	}
	if view.HasText("停止") {
		t.Fatal("the relaunch stage must replace the switch, not offer 停止 next to it")
	}
}

// Full Disk Access still advances to the relaunch stage after its grant.
func TestPermissionFlowFullDiskCaption(t *testing.T) {
	st, clk := stubPermissions(t)
	st.ax, st.screen = true, true
	_, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	view.Frame()
	want := "第 1/1 项：在「系统设置」里打开 Rakko"
	if got := permissionRowCaption(t, view); got != want {
		t.Fatalf("Full Disk Access caption = %q, want %q", got, want)
	}
	// The other steps do not repeat the Full Disk Access hint.
	st.fda = true
	clk.fireLast(t)
	view.Frame()
	if !view.HasText("还差最后一步：重新打开 Rakko 才生效") {
		t.Fatalf("a Full Disk Access grant must end on the relaunch stage; texts=%v", view.Texts())
	}
	if strings.Contains(permissionRowCaption(t, view), "访达") {
		t.Fatal("the Full Disk Access hint leaked into another stage")
	}
}

// A Full Disk Access grant made during the walk ends it on the relaunch
// stage: a running process may keep its old answer for file access.
func TestPermissionFlowFullDiskGrantReachesRelaunch(t *testing.T) {
	st, clk := stubPermissions(t)
	st.fda, st.ax, st.screen = false, false, false
	a, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	view.Frame()
	if st.fdaRequests != 1 {
		t.Fatalf("Full Disk Access was not requested first: %d", st.fdaRequests)
	}
	st.fda = true
	clk.fireLast(t)
	view.Frame()
	// The remaining items are still walked rather than abandoned.
	if st.axRequests != 1 {
		t.Fatalf("the walk did not continue after the Full Disk Access grant: ax=%d", st.axRequests)
	}
	if a.prefsFeature().PermissionRelaunchGranted() != true {
		t.Fatal("the Full Disk Access grant was not remembered for the relaunch")
	}
	st.ax = true
	clk.fireLast(t)
	st.screen = true
	clk.fireLast(t)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionRelaunch {
		t.Fatalf("the walk ended at %v, want the relaunch stage", a.prefsFeature().PermissionStage())
	}
	view.Frame()
	if !view.HasText("还差最后一步：重新打开 Rakko 才生效") {
		t.Fatalf("the relaunch stage is not shown; texts=%v", view.Texts())
	}
}

// Without screen recording in the walk, the Full Disk Access grant alone
// still ends on the relaunch stage.
func TestPermissionFlowFullDiskOnlyEndsOnRelaunch(t *testing.T) {
	st, clk := stubPermissions(t)
	st.ax, st.screen = true, true
	a, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	st.fda = true
	clk.fireLast(t)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionRelaunch {
		t.Fatalf("a lone Full Disk Access grant ended at %v, want the relaunch stage", a.prefsFeature().PermissionStage())
	}
	view.Frame()
	if !view.HasText("重新打开 Rakko") {
		t.Fatalf("the relaunch button is missing; texts=%v", view.Texts())
	}
}

// 停止 ends the walk and leaves no timer behind; a callback already in
// flight must do nothing.
func TestPermissionFlowStops(t *testing.T) {
	st, clk := stubPermissions(t)
	a, view := newSettingsRakko(t)
	clickPermissionSwitch(t, view)
	view.Frame()
	if err := view.Click("停止"); err != nil {
		t.Fatal(err)
	}
	if clk.last() == nil || !clk.last().stopped {
		t.Fatal("停止 left its timer armed")
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("停止 left the flow at %v", a.prefsFeature().PermissionStage())
	}
	view.Frame()
	if view.HasText("停止") || !view.HasText("还差 3 项：完整磁盘访问、辅助功能、屏幕录制") {
		t.Fatalf("stopped flow did not return to idle missing caption: %v", view.Texts())
	}
	clk.fireLast(t)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle || st.fdaRequests != 1 {
		t.Fatalf("a stale timer advanced a stopped flow: stage=%v requests=%d", a.prefsFeature().PermissionStage(), st.fdaRequests)
	}
}

// Turning the pending switch off stops the walk too.
func TestPermissionSwitchOffWhileWaitingStops(t *testing.T) {
	st, clk := stubPermissions(t)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "系统权限")
	clickPermissionSwitch(t, view)
	view.Frame()
	clickPermissionSwitch(t, view)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("the pending switch did not stop the walk: %v", a.prefsFeature().PermissionStage())
	}
	if clk.last() == nil || !clk.last().stopped {
		t.Fatal("the pending switch left its timer armed")
	}
	if st.paneOpens != 0 {
		t.Fatal("stopping the walk opened the privacy pane")
	}
}

func TestSettingsCloseStopsPermissionFlow(t *testing.T) {
	st, clk := stubPermissions(t)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "系统权限")
	clickPermissionSwitch(t, view)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionWaiting {
		t.Fatal("flow did not start")
	}
	a.prefsFeature().WindowClosed()
	if clk.last() == nil || !clk.last().stopped {
		t.Fatal("closing the window left the poll armed")
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("closing left the flow at %v", a.prefsFeature().PermissionStage())
	}
	before := st.fdaRequests
	clk.fireLast(t)
	if st.fdaRequests != before || a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatal("a poll after close still ran")
	}
}

func TestPermissionFlowNeverRequestsGrantedItems(t *testing.T) {
	st, clk := stubPermissions(t)
	st.fda, st.ax, st.screen = true, true, true
	a := &rakko{settings: settings.Default()}
	a.prefsFeature().StartPermissionFlow()
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle || st.fdaRequests+st.axRequests+st.scRequests != 0 {
		t.Fatalf("all granted must not request anything: stage=%v fda=%d ax=%d screen=%d",
			a.prefsFeature().PermissionStage(), st.fdaRequests, st.axRequests, st.scRequests)
	}
	if len(clk.timers) != 0 {
		t.Fatalf("all granted armed %d timers", len(clk.timers))
	}
}

// A broken settings.json locks the preference groups; the permission group
// is independent of that file and must keep working.
func TestPermissionsSectionWorksWhileSettingsBroken(t *testing.T) {
	st, _ := stubPermissions(t)
	dir := t.TempDir()
	a := &rakko{dataDir: dir, settings: settings.Default(), settingsBroken: true,
		appNames: map[string]string{}}
	view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	openSettingsPage(t, view, "系统权限")
	if !view.HasText("settings.json 无法读取") || !view.HasText("还差 3 项") {
		t.Fatalf("the permission group is not usable while settings are broken; texts=%v", view.Texts())
	}
	clickPermissionSwitch(t, view)
	if st.fdaRequests != 1 {
		t.Fatalf("broken settings blocked the permission request: %d", st.fdaRequests)
	}
}

// The permission list is the one source of titles, order and short names.
func TestRelaunchRakkosesSameArgsAndQuits(t *testing.T) {
	st, _ := stubPermissions(t)
	st.fda, st.ax, st.screen = true, true, true
	oldArgs := os.Args
	os.Args = []string{"/tmp/Rakko", "--data-dir", "/tmp/data dir"}
	defer func() { os.Args = oldArgs }()
	a, _ := newSettingsRakko(t)
	seams := appprefs.DefaultSeams()
	seams.RelaunchExecutable = func() (string, error) { return "/tmp/Rakko", nil }
	var got appprefs.RelaunchPlan
	seams.RelaunchStart = func(p appprefs.RelaunchPlan) error { got = p; return nil }
	quit := false
	seams.RelaunchQuit = func() { quit = true }
	a.prefsFeature().SetSeamsForTest(seams)
	a.prefsFeature().SetPermissionStageForTest(appprefs.PermissionRelaunch)
	a.prefsFeature().RelaunchRakko()
	if !quit {
		t.Fatal("relaunch did not quit the running app")
	}
	script := got.Args[1]
	if !strings.Contains(script, "'--data-dir' '/tmp/data dir'") {
		t.Fatalf("--data-dir was not preserved: %s", script)
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("relaunch left the flow at %v", a.prefsFeature().PermissionStage())
	}
}
