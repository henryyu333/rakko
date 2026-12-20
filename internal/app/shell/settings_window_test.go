//go:build darwin

package shell

// Tests for the Settings window: headless ui.Tester coverage of the view
// (toggles apply through the same save path as the tray menu, a broken
// settings.json locks editing, excluded apps can be removed) plus pure
// tests for the geometry/segment helpers, plus a gated native-window smoke
// test (RAKKO_BASKET_SMOKE=1) that screenshots the real window.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appcompanion "rakko/internal/app/companion"
	appprefs "rakko/internal/app/prefs"
	appupdate "rakko/internal/app/update"
	appusage "rakko/internal/app/usage"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/locales"
)

// stubSettingsSeams replaces the app-level seams (login item, Shell.OpenPath,
// accessibility request) and returns the login state they share.
// loginStub models the system's login-item state: setOpenAtLogin flips it
// unless it fails, and openAtLogin always reports what the system holds.
// hold makes a set "succeed" while the system keeps reporting off, as an
// SMAppService registration awaiting the user's approval does.
type loginStub struct {
	on   bool
	err  error
	hold bool
}

func stubSettingsSeams(t *testing.T, loginOn bool, setErr error, opened *[]string) *loginStub {
	t.Helper()
	st := &loginStub{on: loginOn, err: setErr}
	old := launchSeams.PrefsSeams
	base := old()
	launchSeams.PrefsSeams = func() appprefs.Seams {
		s := base
		s.OpenAtLogin = func() bool { return st.on }
		s.SetOpenAtLogin = func(on bool) error {
			if st.err != nil {
				return st.err
			}
			if !st.hold {
				st.on = on
			}
			return nil
		}
		s.OpenPath = func(p string) error {
			if opened != nil {
				*opened = append(*opened, p)
			}
			return nil
		}
		s.OpenExternal = func(u string) error { return launchSeams.OpenExternal(u) }
		s.AccessibilityRequest = func() bool { return true }
		return s
	}
	t.Cleanup(func() { launchSeams.PrefsSeams = old })
	return st
}

// stubKeyboard replaces the global-hotkey and app-activation seams so the
// key-ownership flows can be checked without a running app.
func stubKeyboard(t *testing.T) (held *[]string, released *[]string, activated *[]int) {
	t.Helper()
	var h, r []string
	var act []int
	origReg, origUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	origActive, origAct, origResign := launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.ResignSelf
	launchSeams.RegisterKey = func(acc string, fn func()) error { h = append(h, acc); return nil }
	launchSeams.UnregisterKey = func(acc string) { r = append(r, acc) }
	launchSeams.AppIsActive = func() bool { return true }
	launchSeams.ActivateApp = func(pid int) bool { act = append(act, pid); return true }
	launchSeams.ResignSelf = func() {}
	t.Cleanup(func() {
		launchSeams.RegisterKey, launchSeams.UnregisterKey = origReg, origUnreg
		launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.ResignSelf = origActive, origAct, origResign
	})
	return &h, &r, &act
}

func loginOn(a *rakko) bool {
	on, _ := a.prefsFeature().LoginState()
	return on
}

func loginErr(a *rakko) string {
	_, err := a.prefsFeature().LoginState()
	return err
}

func newSettingsRakko(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	a := &rakko{
		dataDir: dir, settings: settings.Default(),
		appNames: map[string]string{},
	}
	flushToolsLayoutOnCleanup(t, a)
	return a, newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
}

func TestSettingsOrangeDot(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	st, _ := stubPermissions(t)
	a, _ := newSettingsRakko(t)

	// Missing permissions show an orange dot on the Permissions tab icon.
	st.fda, st.ax, st.screen = true, true, false
	v := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	v.SetScale(2)
	v.Frame()
	v.Frame()
	permTab, ok := v.Find("系统权限")
	if !ok {
		t.Fatal("permissions tab missing")
	}
	hasOrange := func(img *image.RGBA, r ui.Rect) bool {
		b := img.Bounds()
		x0, x1 := max(int(r.X*2), b.Min.X), min(int((r.X+r.W)*2), b.Max.X)
		y0, y1 := max(int(r.Y*2), b.Min.Y), min(int((r.Y+r.H)*2), b.Max.Y)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				if cr>>8 > 220 && cg>>8 >= 130 && cg>>8 <= 185 && cb>>8 < 40 {
					return true
				}
			}
		}
		return false
	}
	if !hasOrange(v.Image(), permTab) {
		t.Fatal("missing permission did not paint orange dot on Permissions island icon")
	}
	st.screen = true
	a.prefsFeature().Repaint()
	v.Frame()
	v.Frame()
	if hasOrange(v.Image(), permTab) {
		t.Fatal("granted permissions still show orange dot on Permissions island icon")
	}
}

func rectHelper(x, y, w, h int) mygo.Rectangle {
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// openSettingsPage clicks a sidebar destination and settles the page's
// first frame. The destination's label also titles the page, so the click
// lands on the sidebar's item, which the tree draws first.
func openSettingsPage(t *testing.T, view *ui.Tester, title string) {
	t.Helper()
	if err := view.Click(title); err != nil {
		t.Fatalf("island item %q: %v", title, err)
	}
	view.Advance(350 * time.Millisecond)
	view.Frame()
}

// clickVisible scrolls the settings view until the element showing label is
// inside the viewport, then clicks it: a page may be taller than the
// window, so a target can start below the fold.
func clickVisible(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	for range 30 {
		if r, ok := view.Find(label); ok && r.W > 0 && r.H > 0 &&
			r.Y >= 0 && r.Y+r.H <= appprefs.DefaultHeight {
			if err := view.Click(label); err != nil {
				t.Fatal(err)
			}
			return
		}
		view.Scroll(ui.Point{X: appprefs.DefaultWidth / 2, Y: appprefs.DefaultHeight / 2}, 0, 120)
	}
	t.Fatalf("%q never scrolled into view", label)
}

func TestTrayMenuOffersSettings(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, _ := newSettingsRakko(t)
	labels := []string{}
	for _, it := range a.trayMenu().Items() {
		labels = append(labels, it.Label)
	}
	for _, want := range []string{"显示 / 收起 Rakko", "自动清理", "剪贴板记录", "设置…", "退出 Rakko"} {
		if !slices.Contains(labels, want) {
			t.Fatalf("tray menu lacks %q; labels=%v", want, labels)
		}
	}
}

func TestSettingsViewShowsSections(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	pages := []struct {
		nav   string
		texts []string
	}{
		{"通用", []string{"开机时自动启动", "默认搜索模式"}},
		{"外形与提示", []string{"外形", "刘海", "灵动岛", "充电提示", "耳机连接提示", "下载进度", "正在播放", "拖窗口到刘海分屏"}},
		{"托盘", []string{"自动清理旧内容", "置顶的不清理", "拖出后从托盘移除", "置顶的保留"}},
		{"剪贴板", []string{"保留条数", "不记录这些应用"}},
		{"AI", []string{"在刘海里显示 AI 用量", "额度显示", "套餐额度", "本机用量只读本机日志，不联网、不上传。"}},
		{"快捷键", []string{"全局", "显示 / 收起", "剪贴板搜索", "框选文字", "打开托盘", "在刘海里"}},
		{"系统权限", []string{"完整磁盘访问", "辅助功能", "屏幕录制"}},
		{"关于", []string{"检查更新", "自动检查更新", "自动下载并安装更新", "上次检查", "打开数据文件夹", "源代码", "隐私"}},
	}
	for _, p := range pages {
		openSettingsPage(t, view, p.nav)
		for _, s := range p.texts {
			if !view.HasText(s) {
				t.Fatalf("%s page missing %q; texts=%v", p.nav, s, view.Texts())
			}
		}
	}
	a.prefsFeature().SetPage(appprefs.PageGeneral)
}

// TestAIUsageQuotaRowsLeadWithToolMarks: the quota list puts each tool's own
// logo before its name — the Spark in Claude Code's colour, the Blossom in
// white — at one size and one left edge, centred on the row's two lines.
func TestAIUsageQuotaRowsLeadWithToolMarks(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	fx := newUsageShellWith(t, true, func(d *appusage.Deps) {
		d.LoadLast = func() []aiusage.Quota {
			return []aiusage.Quota{okQuota(aiusage.ToolClaude, "Pro", now), okQuota(aiusage.ToolCodex, "Plus", now)}
		}
	})
	a := fx.a
	view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	view.Frame()
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(0)
	view.SetScale(2)
	view.Frame()
	view.Frame()
	img := view.Image()

	left := [2]float32{}
	for i, tc := range []struct {
		tool        aiusage.Tool
		rust, white bool
	}{
		{aiusage.ToolClaude, true, false},
		{aiusage.ToolCodex, false, true},
	} {
		row, ok := view.Find(appusage.ToolName(tc.tool))
		if !ok {
			t.Fatalf("the %s quota row is missing", appusage.ToolName(tc.tool))
		}
		mark, rust, white := quotaRowMark(img, row)
		if tc.rust != (rust > 0 && white == 0) || tc.white != (white > 0 && rust == 0) {
			t.Errorf("%s: rust=%d white=%d, want its own mark only", appusage.ToolName(tc.tool), rust, white)
		}
		if mark.W < settingsui.MarkArt-1 || mark.W > settingsui.MarkArt+1 ||
			mark.H < settingsui.MarkArt-1 || mark.H > settingsui.MarkArt+1 {
			t.Errorf("%s: mark is %.1f × %.1f, want %d", appusage.ToolName(tc.tool), mark.W, mark.H, settingsui.MarkArt)
		}
		wantLeft := row.X + settingsui.RowPadX + (settingsui.MarkSlot-settingsui.MarkArt)/2
		if off := mark.X - wantLeft; off < -1 || off > 1 {
			t.Errorf("%s: mark starts %.1fpt from the row's left, want %.1f", appusage.ToolName(tc.tool), mark.X-row.X, wantLeft-row.X)
		}
		if gap := (mark.Y + mark.H/2) - (row.Y + row.H/2); gap < -1 || gap > 1 {
			t.Errorf("%s: mark centre sits %.1fpt off the row's centre", appusage.ToolName(tc.tool), gap)
		}
		left[i] = mark.X
	}
	if gap := left[1] - left[0]; gap < -0.5 || gap > 0.5 {
		t.Errorf("the two marks start %.1fpt apart; they share one left edge", gap)
	}
}

// quotaRowMark finds what a switch row draws left of its text over the card —
// its mark — and counts the rust pixels of Claude Code's Spark and the white
// ones of Codex's Blossom there. The band skips the card's rounded corners and
// stops short of the text column.
func quotaRowMark(img *image.RGBA, row ui.Rect) (ink ui.Rect, rust, white int) {
	const scale = 2 // the test renders at 2x
	b := img.Bounds()
	x0 := max(int((row.X+4)*scale), b.Min.X)
	x1 := min(int((row.X+44)*scale), b.Max.X)
	y0 := max(int((row.Y+row.H*0.25)*scale), b.Min.Y)
	y1 := min(int((row.Y+row.H*0.75)*scale), b.Max.Y)
	bg := img.RGBAAt(x0+2, (y0+y1)/2)
	bgR, bgG, bgB, _ := bg.RGBA()
	minX, minY, maxX, maxY := 1<<30, 1<<30, -1, -1
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			r, g, bl, a = r>>8, g>>8, bl>>8, a>>8
			if a < 250 || (channelGap(int(r), int(bgR>>8)) < 24 &&
				channelGap(int(g), int(bgG>>8)) < 24 && channelGap(int(bl), int(bgB>>8)) < 24) {
				continue
			}
			minX, minY = min(minX, x), min(minY, y)
			maxX, maxY = max(maxX, x), max(maxY, y)
			switch {
			case r > 180 && g >= 90 && g <= 140 && bl >= 55 && bl <= 115:
				rust++
			case r > 210 && g > 210 && bl > 210:
				white++
			}
		}
	}
	if maxX < 0 {
		return ui.Rect{}, rust, white
	}
	return ui.Rect{
		X: float32(minX) / scale, Y: float32(minY) / scale,
		W: float32(maxX-minX+1) / scale, H: float32(maxY-minY+1) / scale,
	}, rust, white
}

// channelGap is how far two 8-bit channels are apart.
func channelGap(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// The 关于 page's 更新 group drives 自动检查更新 through the same
// applySettings path the menus use, so the file holds the choice.
func TestSettingsViewAutoCheckToggle(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	if !a.settings.AutoCheckUpdates {
		t.Fatal("autoCheckUpdates must default on")
	}
	openSettingsPage(t, view, "关于")
	clickVisible(t, view, "自动检查更新")
	if a.settings.AutoCheckUpdates {
		t.Fatal("toggle did not flip the running setting")
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AutoCheckUpdates {
		t.Fatal("settings.json was not updated by the window toggle")
	}
	// Turning it back on schedules a check at once.
	clickVisible(t, view, "自动检查更新")
	if !a.settings.AutoCheckUpdates || a.updateFeature().NextWake().IsZero() {
		t.Fatal("re-enabling did not schedule a check")
	}
}

func TestSettingsViewSegmentedApplies(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "剪贴板")
	clickVisible(t, view, "100")
	if a.settings.ClipboardLimit != 100 {
		t.Fatalf("limit not applied: %d", a.settings.ClipboardLimit)
	}
	saved, _ := settings.Load(a.dataDir)
	if saved.ClipboardLimit != 100 {
		t.Fatalf("limit not saved: %+v", saved)
	}
	openSettingsPage(t, view, "托盘")
	clickVisible(t, view, "7 天")
	saved, _ = settings.Load(a.dataDir)
	if saved.RetentionDays != 7 {
		t.Fatalf("retention not saved: %+v", saved)
	}
}

func TestSettingsViewLiquidGlass(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.nativeNotchGlass = true
	openSettingsPage(t, view, "外形与提示")
	if a.usesNativeNotchGlass() || a.settings.LiquidGlass.SelectedEffect() != 1 {
		t.Fatal("Liquid Glass must be opt-in and start with the standard style")
	}
	clickVisible(t, view, "液态玻璃")
	view.Frame()
	if !a.usesNativeNotchGlass() {
		t.Fatal("Liquid Glass did not turn on")
	}
	clickVisible(t, view, "深邃")
	if a.settings.LiquidGlass.SelectedEffect() != 2 {
		t.Fatal("the Liquid Glass style did not switch to effect 2")
	}
	clickVisible(t, view, "液态玻璃")
	view.Frame()
	if a.usesNativeNotchGlass() {
		t.Fatal("turning off Liquid Glass must restore the base renderer")
	}
	if _, shown := view.Find("深邃"); shown {
		t.Fatal("the effect selector should be hidden while Liquid Glass is off")
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.LiquidGlass.Enabled || saved.LiquidGlass.SelectedEffect() != 2 {
		t.Fatalf("the off state and selected effect were not saved: %+v, %v", saved.LiquidGlass, err)
	}
	clickVisible(t, view, "液态玻璃")
	if !a.usesNativeNotchGlass() || a.settings.LiquidGlass.SelectedEffect() != 2 {
		t.Fatal("re-enabling Liquid Glass should restore effect 2")
	}
	clickVisible(t, view, "标准")
	saved, err = settings.Load(a.dataDir)
	if err != nil || !saved.LiquidGlass.Enabled || saved.LiquidGlass.SelectedEffect() != 1 {
		t.Fatalf("the switch back to effect 1 was not saved: %+v, %v", saved.LiquidGlass, err)
	}
}

func TestSettingsViewBrokenDisablesEditing(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	dir := t.TempDir()
	a := &rakko{
		dataDir: dir, settings: settings.Default(), settingsBroken: true,
		appNames: map[string]string{},
	}
	a.settings.ExcludedApps = []string{"com.example.One"}
	view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	if !view.HasText("settings.json 无法读取") {
		t.Fatalf("broken banner missing; texts=%v", view.Texts())
	}
	// Clicks on disabled controls must change nothing and write nothing.
	openSettingsPage(t, view, "外形与提示")
	clickVisible(t, view, "充电提示")
	openSettingsPage(t, view, "剪贴板")
	clickVisible(t, view, "100")
	clickVisible(t, view, "移除 com.example.One")
	if a.settings.ClipboardLimit != 30 || len(a.settings.ExcludedApps) != 1 {
		t.Fatalf("broken settings were mutated: %+v", a.settings)
	}
	if _, err := os.Stat(filepath.Join(dir, settings.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("broken settings.json was written: %v", err)
	}
}

func TestSettingsViewExcludedAppRemoval(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.settings.ExcludedApps = []string{"com.example.One", "com.example.Two"}
	view = newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	openSettingsPage(t, view, "剪贴板")
	wantTwo := a.appName("com.example.Two")
	wantOne := a.appName("com.example.One")
	if !view.HasText(wantTwo) {
		t.Fatal("excluded app not listed")
	}
	clickVisible(t, view, "移除 com.example.One")
	if len(a.settings.ExcludedApps) != 1 || a.settings.ExcludedApps[0] != "com.example.Two" {
		t.Fatalf("wrong remaining exclusions: %v", a.settings.ExcludedApps)
	}
	saved, _ := settings.Load(a.dataDir)
	if len(saved.ExcludedApps) != 1 || saved.ExcludedApps[0] != "com.example.Two" {
		t.Fatalf("exclusion removal not saved: %+v", saved.ExcludedApps)
	}
	if view.HasText(wantOne) {
		t.Fatal("removed app still rendered")
	}
}

func TestSettingsViewLoginSwitch(t *testing.T) {
	// Failing backend shows the error inline and leaves the switch off.
	st := stubSettingsSeams(t, false, errors.New("app must be installed in /Applications"), nil)
	a, view := newSettingsRakko(t)
	clickVisible(t, view, "开机时自动启动")
	if loginOn(a) || st.on {
		t.Fatal("login flag flipped despite backend failure")
	}
	if loginErr(a) == "" || !view.HasText("/Applications") {
		t.Fatalf("inline login error missing: %q", loginErr(a))
	}
	// A working backend flips the system state, clears the error and the
	// switch follows the state the system reports.
	st.err = nil
	clickVisible(t, view, "开机时自动启动")
	if loginErr(a) != "" || !loginOn(a) {
		t.Fatalf("enabled login item not reflected: on=%v err=%q", loginOn(a), loginErr(a))
	}
}

// SMAppService can accept a registration and still report the item as off
// until the user approves it in System Settings: the switch must then show
// the system's answer, not what the click asked for.
func TestSettingsViewLoginFollowsSystemState(t *testing.T) {
	st := stubSettingsSeams(t, false, nil, nil)
	st.hold = true
	a, view := newSettingsRakko(t)
	clickVisible(t, view, "开机时自动启动")
	if loginOn(a) {
		t.Fatal("switch must show the system's state, not the requested one")
	}
	if loginErr(a) != "" {
		t.Fatalf("an accepted registration is not an error: %q", loginErr(a))
	}
}

// The keyboard handover around the Settings window: opening releases the
// rakko's global Esc/Space, and closing gives them or the activation back
// to whoever should have them.
func TestSettingsKeyboardOwnership(t *testing.T) {
	_, released, activated := stubKeyboard(t)

	// While the window is key, the rakko must not take Esc/Space (its own
	// Esc/⌘W and controls handle them), and must release keys if held.
	w := &mygo.Window{}
	a := &rakko{escHeld: true, spaceHeld: true, visible: true}
	a.prefsFeature().SetWindowForTest(w)
	a.holdKeys()
	if a.escHeld || a.spaceHeld {
		t.Fatal("holdKeys must not keep Esc/Space while the Settings window is key")
	}
	if len(*released) != 2 || !slices.Contains(*released, "Escape") || !slices.Contains(*released, "Space") {
		t.Fatalf("held keys must be released: %v", *released)
	}

	// Opening remembers where the user came from and releases the keys.
	// The frontmost lookup is a seam: a smoke run may leave this process
	// active, which no assertion about this function should depend on.
	oldFront := launchSeams.FrontmostPID
	launchSeams.FrontmostPID = func() int { return 4242 }
	t.Cleanup(func() { launchSeams.FrontmostPID = oldFront })
	opened := &rakko{escHeld: true}
	opened.prefsFeature().TakeKeyboard()
	if opened.prefsFeature().KeyboardPrevPID() == 0 || opened.escHeld {
		t.Fatalf("open must remember the app and release Esc: prev=%d esc=%v", opened.prefsFeature().KeyboardPrevPID(), opened.escHeld)
	}

	// Closing with the panel merely open takes Esc/Space back for the rakko
	// and hands the activation back to the app the user came from.
	*released, *activated = nil, nil
	panel := &rakko{visible: true}
	panel.prefsFeature().SetWindowForTest(w)
	panel.prefsFeature().SetKeyboardPrevPIDForTest(4242)
	panel.prefsFeature().WindowClosed()
	if panel.prefsWindow() != nil {
		t.Fatal("close must nil the window pointer")
	}
	if !panel.escHeld || !panel.spaceHeld {
		t.Fatal("closing with the panel open must take Esc/Space back")
	}
	if len(*activated) != 1 || (*activated)[0] != 4242 {
		t.Fatalf("closing must hand the keyboard back to the app we came from: %v", *activated)
	}

	// Closing after clipboard search must leave the keyboard to the panel
	// and must not pull the previous app forward.
	*released, *activated = nil, nil
	search := &rakko{focusMode: true, visible: true}
	search.prefsFeature().SetWindowForTest(w)
	search.prefsFeature().SetKeyboardPrevPIDForTest(4242)
	search.prefsFeature().WindowClosed()
	if search.escHeld || search.spaceHeld {
		t.Fatal("clipboard search keeps the keys, not the rakko")
	}
	if len(*activated) != 0 {
		t.Fatalf("clipboard search must keep the keyboard: activated=%v", *activated)
	}
}

func TestSettingsViewControlLabels(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	_, view := newSettingsRakko(t)
	find := func(name string) int {
		n := 0
		for _, l := range view.Texts() {
			if l == name {
				n++
			}
		}
		return n
	}
	for nav, names := range map[string][]string{
		"剪贴板": {"保留条数"},
		"托盘":  {"自动清理旧内容"},
	} {
		openSettingsPage(t, view, nav)
		for _, name := range names {
			if n := find(name); n < 2 {
				t.Fatalf("%q must name its segmented control too, got %d", name, n)
			}
		}
	}
}

func TestSettingsViewOpenDataFolder(t *testing.T) {
	var opened []string
	stubSettingsSeams(t, false, nil, &opened)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "关于")
	clickVisible(t, view, "打开数据文件夹")
	if len(opened) != 1 || opened[0] != a.dataDir {
		t.Fatalf("data dir not opened: %v", opened)
	}
}

// 关于's source row opens the public repository.
func TestSettingsViewAboutActions(t *testing.T) {
	var opened []string
	stubSettingsSeams(t, false, nil, nil)
	origExternal := launchSeams.OpenExternal
	launchSeams.OpenExternal = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { launchSeams.OpenExternal = origExternal })

	_, view := newSettingsRakko(t)
	openSettingsPage(t, view, "关于")
	clickVisible(t, view, "打开")
	if len(opened) != 1 || opened[0] != appprefs.SourceURL {
		t.Fatalf("source link opened %v, want %q", opened, appprefs.SourceURL)
	}
}

func TestAppVersionFallback(t *testing.T) {
	orig := launchSeams.AppVersion
	defer func() { launchSeams.AppVersion = orig }()
	launchSeams.AppVersion = func() string { return "1.2.3" }
	if v := appprefs.VersionWith(launchSeams.AppVersion); v != "1.2.3" {
		t.Fatalf("packaged version not used: %q", v)
	}
	launchSeams.AppVersion = func() string { return "" }
	if v := appprefs.VersionWith(launchSeams.AppVersion); v == "" {
		t.Fatal("empty version")
	}
}

// --- Gated native-window smoke test -------------------------------------

// TestSettingsWindowSmoke opens the real Settings window in the live app
// loop, verifies it is a real WindowServer window centered on the cursor's
// display, screenshots it with `screencapture -l <id>` and checks the shot
// is a dark window with bright text. RAKKO_SETTINGS_HOLD=1 keeps the window
// up for an external screenshot. Run with RAKKO_BASKET_SMOKE=1.
func TestSettingsWindowSmoke(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native settings window smoke test")
	}
	a := resetShellFixture(t)
	// Give the smoke instance a writable data dir and real settings.
	dir := t.TempDir()
	a.dataDir = dir
	flushToolsLayoutOnCleanup(t, a)
	prefs, _ := settings.Load(dir)
	// A fixture row for 排除的应用 so the shot shows an app icon + 移除.
	prefs.ExcludedApps = []string{"com.apple.Safari"}
	a.settings = prefs
	a.prefsFeature().SetPage(appprefs.PageGeneral)
	a.prefsFeature().SetScrollForTest(0)
	var first *mygo.Window
	onMain(func() {
		a.prefsFeature().Open()
		first = a.prefsWindow()
	})
	if first == nil {
		t.Fatal("settings window was not created")
	}
	t.Cleanup(func() {
		onMain(func() {
			if a.prefsWindow() != nil {
				a.prefsWindow().Close()
			} else {
				first.Destroy()
			}
			a.prefsFeature().SetWindowForTest(nil)
		})
	})

	// Single instance: a second open must not create another window.
	var second *mygo.Window
	onMain(func() {
		a.prefsFeature().Open()
		second = a.prefsWindow()
	})
	if second != first {
		t.Fatal("openSettings created a second window — not single instance")
	}

	num := platform.WindowNumber(first.NativeHandle())
	if num == 0 {
		t.Fatal("settings window has no CGWindowID")
	}
	// WindowServer must show it at the centered frame computed from the
	// cursor display's work area.
	want := appprefs.SettingsFrame(mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea, appprefs.DefaultWidth, appprefs.DefaultHeight)
	var got platform.Rect
	settled := false
	for range 60 {
		onMain(func() {
			var ok bool
			got, ok = platform.WindowScreenRect(num)
			settled = ok && int(got.Width) == want.Width && int(got.Height) == want.Height &&
				int(got.X) == want.X && int(got.Y) == want.Y
		})
		if settled {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !settled {
		t.Fatalf("settings window %d never settled to %+v; last seen %+v", num, want, got)
	}
	t.Logf("settings CGWindowID=%d frame=%+v — screencapture -l %d shots it", num, want, num)
	if os.Getenv("RAKKO_SETTINGS_HOLD") != "" {
		time.Sleep(8 * time.Second)
	}
	time.Sleep(400 * time.Millisecond) // let the frame settle

	shot := filepath.Join(os.TempDir(), "rakko-settings-smoke.png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), shot).CombinedOutput()
	if err != nil {
		t.Fatalf("screencapture failed (%v): %s", err, out)
	}
	f, err := os.Open(shot)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatalf("decode %s: %v", shot, err)
	}
	box := opaqueBounds(img)
	if box.Dx() < want.Width || box.Dy() < want.Height {
		t.Fatalf("screenshot %s shows only %v of paint; want ~%dx%d", shot, box, want.Width, want.Height)
	}
	// The shot must be a dark window with light text on top.
	dark, light := 0, 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			brightness := int(r>>8) + int(g>>8) + int(bl>>8)
			if brightness < 90 {
				dark++
			} else if brightness > 450 {
				light++
			}
		}
	}
	if dark == 0 || light == 0 {
		t.Fatalf("shot has no dark surface or no light text: dark=%d light=%d", dark, light)
	}
	t.Logf("settings shot=%s box=%v dark=%d light=%d", shot, box, dark, light)
}

// The four 实时活动 switches save through applySettings like every other
// preference, and a fresh install has all of them on.
func TestSettingsViewLiveTogglesSave(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	if !a.settings.LiveActivities.Charging || !a.settings.LiveActivities.Headphones || !a.settings.LiveActivities.Downloads || !a.settings.LiveActivities.NowPlaying {
		t.Fatalf("live activities must default on: %+v", a.settings.LiveActivities)
	}
	openSettingsPage(t, view, "外形与提示")
	clickVisible(t, view, "充电提示")
	clickVisible(t, view, "耳机连接提示")
	clickVisible(t, view, "下载进度")
	clickVisible(t, view, "正在播放")
	saved, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.LiveActivities.Charging || saved.LiveActivities.Headphones || saved.LiveActivities.Downloads || saved.LiveActivities.NowPlaying {
		t.Fatalf("the switches did not reach settings.json: %+v", saved.LiveActivities)
	}
}

// A staged version leaves the 检查更新 button with nothing to ask: it is
// disabled, and the ready row beside it owns the restart.
func TestUpdateCheckButtonStopsWhileStaged(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	origSeams := launchSeams.UpdateSeams
	calls := 0
	launchSeams.UpdateSeams = func() appupdate.Seams {
		seams := appupdate.DefaultSeams()
		seams.Enabled = func() bool { return true }
		seams.Check = func(context.Context) (*mygo.Update, error) { calls++; return nil, nil }
		seams.MakeWindow = func() *mygo.Window { return nil }
		return seams
	}
	t.Cleanup(func() { launchSeams.UpdateSeams = origSeams })
	a, view := newSettingsRakko(t)
	l := locales.In("zh-Hans")
	openSettingsPage(t, view, "关于")
	if info, ok := view.AccessByRole(ui.RoleButton, l.SettingsUpdateCheckRow()); !ok || info.Disabled {
		t.Fatalf("the check button started disabled: %+v, found %v", info, ok)
	}
	a.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "9.9.9", Installed: true})
	view.Frame()
	if info, ok := view.AccessByRole(ui.RoleButton, l.SettingsUpdateCheckRow()); !ok || !info.Disabled {
		t.Fatalf("the check button stayed live with a staged version: %+v, found %v", info, ok)
	}
	if calls != 0 {
		t.Fatal("the staged version still started a check")
	}
}

// The ready update shows in 关于 → 更新 with its restart button, and it does
// not appear under the search bar.
func TestUpdateReadinessLivesInSettings(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	relaunched := 0
	old := launchSeams.RelaunchApp
	launchSeams.RelaunchApp = func() { relaunched++ }
	t.Cleanup(func() { launchSeams.RelaunchApp = old })

	a, view := newSettingsRakko(t)
	a.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "9.9.9", Installed: true})
	openSettingsPage(t, view, "关于")
	if want := locales.In("zh-Hans").UpdateReady("9.9.9"); !view.HasText(want) {
		t.Fatalf("the update readiness row is missing %q; texts %v", want, view.Texts())
	}
	clickVisible(t, view, locales.In("zh-Hans").PanelRestart())
	if relaunched != 1 {
		t.Fatalf("the restart button ran %d relaunches, want 1", relaunched)
	}

	// The search bar stays free of it.
	bar, barView := levelRakko(t)
	bar.visible = true
	bar.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "9.9.9", Installed: true})
	barView.Frame()
	barView.Frame()
	for _, text := range barView.Texts() {
		if strings.Contains(text, "9.9.9") || text == locales.In("zh-Hans").UpdateReady("9.9.9") ||
			text == locales.In("zh-Hans").PanelRestart() {
			t.Fatalf("the search bar shows the update prompt %q", text)
		}
	}
}

// TestSettingsPetGroupFollowsTheArtwork: the 桌宠 group is there when this
// build has the otter's pictures and absent when it does not — a switch
// that promises an otter nobody can see is worse than no row.
func TestSettingsPetGroupFollowsTheArtwork(t *testing.T) {
	l := locales.In("")
	dir := t.TempDir()
	oldSeams := launchSeams.CompanionSeams
	launchSeams.CompanionSeams = func() appcompanion.Seams {
		seams := oldSeams()
		seams.OtterDir = func() string { return dir }
		return seams
	}
	if err := os.WriteFile(filepath.Join(dir, "rakko-otter_pet_catch_wait_v001.png"), testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		launchSeams.CompanionSeams = oldSeams
	})

	a, view := newSettingsRakko(t)
	a.prefsFeature().SetPage(appprefs.PageNotch)
	view.Frame()
	if _, ok := view.Find(l.SettingsPetGroup()); !ok {
		t.Fatalf("the 桌宠 group is missing with the artwork in place; texts %v", view.Texts())
	}
	if _, ok := view.Find(l.SettingsPetShowRow()); !ok {
		t.Fatal("the 显示海獭 row is missing")
	}
	if _, ok := view.Find(l.PetSizeRow()); !ok {
		t.Fatal("the 大小 row is missing")
	}

	launchSeams.CompanionSeams = func() appcompanion.Seams {
		seams := oldSeams()
		seams.OtterDir = func() string { return "" }
		return seams
	}

	a2, view2 := newSettingsRakko(t)
	a2.prefsFeature().SetPage(appprefs.PageNotch)
	view2.Frame()
	if _, ok := view2.Find(l.SettingsPetGroup()); ok {
		t.Fatal("a build without the artwork still offers the otter")
	}
}

// The legacy 「刘海显示正在播放」 row and tray menu item stay removed; the
// new toggle lives in 实时活动 as 「正在播放」.
func TestNowPlayingHasNoVisibilitySetting(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "外形与提示")
	if view.HasText("刘海显示正在播放") {
		t.Fatal("外形与提示 still offers the removed now-playing switch")
	}
	if !view.HasText("正在播放") {
		t.Fatal("外形与提示 → 实时活动 is missing the 正在播放 switch")
	}
	for _, it := range a.trayMenu().Items() {
		if it.Label == "正在播放" {
			t.Fatal("the tray menu still offers the removed now-playing item")
		}
	}
}

func TestSettingsRememberSizeAndPageSwitchKeepsSize(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)

	// Switching pages must not change any remembered size or write settings.json.
	a.prefsFeature().SetLastSizeForTest(740, 520)
	openSettingsPage(t, view, "快捷键")
	openSettingsPage(t, view, "关于")
	if w, h := a.prefsFeature().LastSize(); w != 740 || h != 520 {
		t.Fatalf("remembered size changed across page switch: %dx%d", w, h)
	}
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "settings.json"))
	if err == nil && (strings.Contains(string(raw), "settingsLast") || strings.Contains(string(raw), "WindowWidth")) {
		t.Fatalf("settings.json unexpectedly persisted window size: %s", raw)
	}

	// Reopening uses the remembered size centered inside the cursor display's work area.
	work := rectHelper(0, 25, 1512, 955)
	w, h := a.prefsFeature().LastSize()
	f := appprefs.SettingsFrame(work, w, h)
	if f.Width != 740 || f.Height != 520 {
		t.Fatalf("reopened frame = %+v, want 740x520", f)
	}
}

func TestSettingsResizeAndRememberSmoke(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native settings resize smoke test")
	}
	a := resetShellFixture(t)
	a.dataDir = t.TempDir()
	flushToolsLayoutOnCleanup(t, a)
	a.settings, _ = settings.Load(a.dataDir)
	a.prefsFeature().SetPage(appprefs.PageGeneral)
	a.prefsFeature().SetScrollForTest(0)
	a.prefsFeature().SetLastSizeForTest(0, 0)
	t.Cleanup(func() {
		a.prefsFeature().SetLastSizeForTest(0, 0)
	})

	evDir := os.Getenv("RAKKO_SETTINGSIZE_EVIDENCE")
	captureWin := func(w *mygo.Window, name string) {
		if evDir == "" {
			return
		}
		if err := os.MkdirAll(evDir, 0o755); err != nil {
			t.Fatal(err)
		}
		num := platform.WindowNumber(w.NativeHandle())
		out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), filepath.Join(evDir, name)).CombinedOutput()
		if err != nil {
			t.Fatalf("screencapture %s failed (%v): %s", name, err, out)
		}
	}

	var first *mygo.Window
	onMain(func() {
		a.prefsFeature().Open()
		first = a.prefsWindow()
	})
	if first == nil {
		t.Fatal("settings window was not created")
	}
	t.Cleanup(func() {
		onMain(func() {
			if a.prefsWindow() != nil {
				a.prefsWindow().Close()
			}
			a.prefsFeature().SetWindowForTest(nil)
		})
	})

	waitBounds := func(w *mygo.Window, wantW, wantH int) mygo.Rectangle {
		var got mygo.Rectangle
		for range 40 {
			onMain(func() { got = w.ContentBounds() })
			if got.Width == wantW && got.Height == wantH {
				return got
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("content bounds = %+v, want %dx%d", got, wantW, wantH)
		return got
	}

	// 1. Default 640x600 and page switching keeps exact size.
	bDef := waitBounds(first, appprefs.DefaultWidth, appprefs.DefaultHeight)
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-default.png")
	onMain(func() { a.prefsFeature().SetPage(appprefs.PageShortcuts) })
	time.Sleep(400 * time.Millisecond)
	bAfterSwitch := waitBounds(first, appprefs.DefaultWidth, appprefs.DefaultHeight)
	t.Logf("mac page switch content size: General=%dx%d Shortcuts=%dx%d", bDef.Width, bDef.Height, bAfterSwitch.Width, bAfterSwitch.Height)

	// 2. Minimum size 600x420.
	onMain(func() {
		a.prefsFeature().SetPage(appprefs.PageGeneral)
		b := first.ContentBounds()
		first.SetContentBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: appprefs.MinWidth, Height: appprefs.MinHeight})
	})
	waitBounds(first, appprefs.MinWidth, appprefs.MinHeight)
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-min.png")

	// 3. Wide size 1000x800 (clamped to work area if smaller).
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	wideW := min(1000, work.Width)
	wideH := min(800, work.Height)
	onMain(func() {
		b := first.ContentBounds()
		first.SetContentBounds(appprefs.SettingsFrame(work, wideW, wideH))
		_ = b
	})
	waitBounds(first, wideW, wideH)
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-wide.png")

	// 4. Green zoom / maximize button is enabled and expands/restores.
	onMain(func() { first.Maximize() })
	var zoomed bool
	for range 40 {
		onMain(func() { zoomed = first.IsMaximized() })
		if zoomed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !zoomed {
		t.Fatal("settings window did not zoom/maximize")
	}
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-maximized.png")
	onMain(func() { first.Unmaximize() })
	time.Sleep(350 * time.Millisecond)

	// 5. Resize to 760x520, close, reopen -> size is remembered.
	remW, remH := min(760, work.Width), min(520, work.Height)
	onMain(func() {
		first.SetContentBounds(appprefs.SettingsFrame(work, remW, remH))
	})
	waitBounds(first, remW, remH)
	time.Sleep(200 * time.Millisecond)
	onMain(func() { first.Close() })
	for range 40 {
		var closed bool
		onMain(func() { closed = a.prefsWindow() == nil })
		if closed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.prefsWindow() != nil {
		t.Fatal("settings window did not close")
	}

	var second *mygo.Window
	onMain(func() {
		a.prefsFeature().Open()
		second = a.prefsWindow()
	})
	if second == nil {
		t.Fatal("reopened settings window was nil")
	}
	bReopen := waitBounds(second, remW, remH)
	t.Logf("mac close+reopen remembered content size: %dx%d (want %dx%d)", bReopen.Width, bReopen.Height, remW, remH)
	onMain(func() {
		second.Close()
		a.prefsFeature().SetWindowForTest(nil)
	})
}

// The update window is key: the rakko must not take the global Esc/Space
// back while it is up, or a panel click would hide it.
func TestUpdateWindowKeepsPanelKeys(t *testing.T) {
	a := &rakko{settings: settings.Default()}
	if !a.keysAreOurs() {
		t.Fatal("a rakko with no windows may hold the keys")
	}
	f := appupdate.NewWithSeams(a, appupdate.Seams{
		MakeWindow: func() *mygo.Window { return nil },
	})
	a.updateF = f
	f.SetWindowForTest(&mygo.Window{})
	if a.keysAreOurs() {
		t.Fatal("the update window must keep Esc/Space to itself")
	}
	f.SetWindowForTest(nil)
	if !a.keysAreOurs() {
		t.Fatal("closing the update window gives the keys back")
	}
}

func TestLiquidGlassAvailability(t *testing.T) {
	a := &rakko{}
	a.settings.LiquidGlass.Enabled = true
	if a.usesNativeNotchGlass() {
		t.Fatal("missing native renderer must fall back")
	}
	a.nativeNotchGlass = true
	a.reduceTrans = true
	if a.usesNativeNotchGlass() {
		t.Fatal("Reduce Transparency must override glass")
	}
	a.reduceTrans = false
	if !a.usesNativeNotchGlass() {
		t.Fatal("glass should resume after Reduce Transparency")
	}
}
