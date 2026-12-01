//go:build darwin

package main

// Tests for the Settings window: headless ui.Tester coverage of the view
// (toggles apply through the same save path as the tray menu, a broken
// settings.json locks editing, excluded apps can be removed) plus pure
// tests for the geometry/segment helpers, plus a gated native-window smoke
// test (RAKKO_BASKET_SMOKE=1) that screenshots the real window.

import (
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
	"rakko/internal/platform"
	"rakko/internal/settings"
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
	origOpen, origSet, origPath, origAx := openAtLogin, setOpenAtLogin, openPath, accessibilityRequest
	openAtLogin = func() bool { return st.on }
	setOpenAtLogin = func(on bool) error {
		if st.err != nil {
			return st.err
		}
		if !st.hold {
			st.on = on
		}
		return nil
	}
	openPath = func(p string) error {
		if opened != nil {
			*opened = append(*opened, p)
		}
		return nil
	}
	accessibilityRequest = func() bool { return true }
	t.Cleanup(func() {
		openAtLogin, setOpenAtLogin, openPath, accessibilityRequest = origOpen, origSet, origPath, origAx
	})
	return st
}

// stubKeyboard replaces the global-hotkey and app-activation seams so the
// key-ownership flows can be checked without a running app.
func stubKeyboard(t *testing.T) (held *[]string, released *[]string, activated *[]int) {
	t.Helper()
	var h, r []string
	var act []int
	origReg, origUnreg := registerKey, unregisterKey
	origActive, origAct, origResign := appIsActive, activateApp, resignSelf
	registerKey = func(acc string, fn func()) error { h = append(h, acc); return nil }
	unregisterKey = func(acc string) { r = append(r, acc) }
	appIsActive = func() bool { return true }
	activateApp = func(pid int) bool { act = append(act, pid); return true }
	resignSelf = func() {}
	t.Cleanup(func() {
		registerKey, unregisterKey = origReg, origUnreg
		appIsActive, activateApp, resignSelf = origActive, origAct, origResign
	})
	return &h, &r, &act
}

func newSettingsShelf(t *testing.T) (*shelf, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	a := &shelf{
		dataDir: dir, settings: settings.Default(),
		thumbnails: map[string]*ui.Bitmap{}, thumbPending: map[string]bool{},
		appNames: map[string]string{},
	}
	flushToolsLayoutOnCleanup(t, a)
	return a, ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
}

func TestSettingsFrameCentersAndClamps(t *testing.T) {
	work := rectHelper(0, 25, 1512, 955)
	f := settingsFrame(work, settingsWidth, settingsHeight)
	if f.Width != settingsWidth || f.Height != settingsHeight {
		t.Fatalf("frame size changed: %+v", f)
	}
	cx, cy := f.X+f.Width/2, f.Y+f.Height/2
	wx, wy := work.X+work.Width/2, work.Y+work.Height/2
	if cx != wx || cy != wy {
		t.Fatalf("window not centered: center=(%d,%d) want (%d,%d)", cx, cy, wx, wy)
	}
	// Sizes below the minimum clamp up to [settingsMinWidth, settingsMinHeight];
	// larger sizes are kept as long as they fit inside the work area.
	if small := settingsFrame(work, 300, 120); small.Width != settingsMinWidth || small.Height != settingsMinHeight {
		t.Fatalf("clamped min size = %dx%d, want %dx%d", small.Width, small.Height, settingsMinWidth, settingsMinHeight)
	}
	if large := settingsFrame(work, 1000, 800); large.Width != 1000 || large.Height != 800 {
		t.Fatalf("large size = %dx%d, want 1000x800", large.Width, large.Height)
	}
	// A work area smaller than the window must clamp, not go negative.
	tiny := rectHelper(100, 50, 200, 150)
	f2 := settingsFrame(tiny, settingsWidth, settingsHeight)
	if f2.X < tiny.X || f2.Y < tiny.Y || f2.Width != tiny.Width || f2.Height != tiny.Height {
		t.Fatalf("frame left the work area: %+v vs %+v", f2, tiny)
	}
}

func TestSettingsOrangeDot(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	st, _ := stubPermissions(t)
	a, _ := newSettingsShelf(t)

	// Missing permissions show an orange dot on the Permissions tab icon.
	st.fda, st.ax, st.screen = true, true, false
	v := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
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
			r.Y >= 0 && r.Y+r.H <= settingsHeight {
			if err := view.Click(label); err != nil {
				t.Fatal(err)
			}
			return
		}
		view.Scroll(settingsWidth/2, settingsHeight/2, 0, 120)
	}
	t.Fatalf("%q never scrolled into view", label)
}

func TestTrayMenuOffersSettings(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, _ := newSettingsShelf(t)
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

func TestChoiceSegments(t *testing.T) {
	labels, values, sel := choiceSegments(7, []int{1, 7, 30}, func(n int) string { return fmt.Sprintf("%dd", n) })
	if sel != 1 || len(labels) != 3 || values[0] != 1 {
		t.Fatalf("bad segments: %v %v sel=%d", labels, values, sel)
	}
	// A hand-edited value not among the presets must appear, sorted in.
	labels, values, sel = choiceSegments(14, []int{1, 7, 30}, func(n int) string { return fmt.Sprintf("%dd", n) })
	if sel != 2 || values[2] != 14 || labels[2] != "14d" {
		t.Fatalf("foreign value not inserted in order: %v %v sel=%d", labels, values, sel)
	}
}

func TestSettingsViewShowsSections(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsShelf(t)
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
	a.settingsPage = settingsPageGeneral
}

// TestAIUsageQuotaRowsLeadWithToolMarks: the quota list puts each tool's own
// logo before its name — the Spark in Claude Code's colour, the Blossom in
// white — at one size and one left edge, centred on the row's two lines.
func TestAIUsageQuotaRowsLeadWithToolMarks(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	fx := newUsageFixtureWith(t, true, nil)
	a := fx.a
	// A plan name captions both rows, so each mark centres on two lines.
	*fx.f.quotaState(aiusage.ToolClaude) = usageQuotaState{
		latest: okQuota(aiusage.ToolClaude, "Pro", now)}
	*fx.f.quotaState(aiusage.ToolCodex) = usageQuotaState{
		latest: okQuota(aiusage.ToolCodex, "Plus", now)}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	view.Frame()
	openSettingsPage(t, view, "AI")
	a.settingsScroll.Y = 0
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
		row, ok := view.Find(toolName(tc.tool))
		if !ok {
			t.Fatalf("the %s quota row is missing", toolName(tc.tool))
		}
		mark, rust, white := quotaRowMark(img, row)
		if tc.rust != (rust > 0 && white == 0) || tc.white != (white > 0 && rust == 0) {
			t.Errorf("%s: rust=%d white=%d, want its own mark only", toolName(tc.tool), rust, white)
		}
		if mark.W < settingsMarkArt-1 || mark.W > settingsMarkArt+1 ||
			mark.H < settingsMarkArt-1 || mark.H > settingsMarkArt+1 {
			t.Errorf("%s: mark is %.1f × %.1f, want %d", toolName(tc.tool), mark.W, mark.H, settingsMarkArt)
		}
		wantLeft := row.X + settingsRowPadX + (settingsMarkSlot-settingsMarkArt)/2
		if off := mark.X - wantLeft; off < -1 || off > 1 {
			t.Errorf("%s: mark starts %.1fpt from the row's left, want %.1f", toolName(tc.tool), mark.X-row.X, wantLeft-row.X)
		}
		if gap := (mark.Y + mark.H/2) - (row.Y + row.H/2); gap < -1 || gap > 1 {
			t.Errorf("%s: mark centre sits %.1fpt off the row's centre", toolName(tc.tool), gap)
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
	a, view := newSettingsShelf(t)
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
	if !a.settings.AutoCheckUpdates || a.updateNext.IsZero() {
		t.Fatal("re-enabling did not schedule a check")
	}
}

func TestSettingsViewSegmentedApplies(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsShelf(t)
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

func TestSettingsViewBrokenDisablesEditing(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	dir := t.TempDir()
	a := &shelf{
		dataDir: dir, settings: settings.Default(), settingsBroken: true,
		thumbnails: map[string]*ui.Bitmap{}, thumbPending: map[string]bool{},
		appNames: map[string]string{},
	}
	a.settings.ExcludedApps = []string{"com.example.One"}
	view := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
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
	a, view := newSettingsShelf(t)
	a.settings.ExcludedApps = []string{"com.example.One", "com.example.Two"}
	view = ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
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
	a, view := newSettingsShelf(t)
	clickVisible(t, view, "开机时自动启动")
	if a.loginOn || st.on {
		t.Fatal("login flag flipped despite backend failure")
	}
	if a.loginErr == "" || !view.HasText("/Applications") {
		t.Fatalf("inline login error missing: %q", a.loginErr)
	}
	// A working backend flips the system state, clears the error and the
	// switch follows the state the system reports.
	st.err = nil
	clickVisible(t, view, "开机时自动启动")
	if a.loginErr != "" || !a.loginOn {
		t.Fatalf("enabled login item not reflected: on=%v err=%q", a.loginOn, a.loginErr)
	}
}

// SMAppService can accept a registration and still report the item as off
// until the user approves it in System Settings: the switch must then show
// the system's answer, not what the click asked for.
func TestSettingsViewLoginFollowsSystemState(t *testing.T) {
	st := stubSettingsSeams(t, false, nil, nil)
	st.hold = true
	a, view := newSettingsShelf(t)
	clickVisible(t, view, "开机时自动启动")
	if a.loginOn {
		t.Fatal("switch must show the system's state, not the requested one")
	}
	if a.loginErr != "" {
		t.Fatalf("an accepted registration is not an error: %q", a.loginErr)
	}
}

// The keyboard handover around the Settings window: opening releases the
// shelf's global Esc/Space, and closing gives them or the activation back
// to whoever should have them.
func TestSettingsKeyboardOwnership(t *testing.T) {
	_, released, activated := stubKeyboard(t)

	// While the window is key, the shelf must not take Esc/Space (its own
	// Esc/⌘W and controls handle them), and must release keys if held.
	w := &mygo.Window{}
	a := &shelf{settingsWin: w, escHeld: true, spaceHeld: true, visible: true}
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
	oldFront := frontmostPID
	frontmostPID = func() int { return 4242 }
	t.Cleanup(func() { frontmostPID = oldFront })
	opened := &shelf{escHeld: true}
	opened.settingsTakeKeyboard()
	if opened.settingsPrevPID == 0 || opened.escHeld {
		t.Fatalf("open must remember the app and release Esc: prev=%d esc=%v", opened.settingsPrevPID, opened.escHeld)
	}

	// Closing with the panel merely open takes Esc/Space back for the shelf
	// and hands the activation back to the app the user came from.
	*released, *activated = nil, nil
	panel := &shelf{settingsWin: w, visible: true, settingsPrevPID: 4242}
	panel.settingsClosed()
	if panel.settingsWin != nil {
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
	search := &shelf{settingsWin: w, focusMode: true, visible: true, settingsPrevPID: 4242}
	search.settingsClosed()
	if search.escHeld || search.spaceHeld {
		t.Fatal("clipboard search keeps the keys, not the shelf")
	}
	if len(*activated) != 0 {
		t.Fatalf("clipboard search must keep the keyboard: activated=%v", *activated)
	}
}

// settingsKeyboardExit is the pure decision the handover runs on.
func TestSettingsKeyboardExit(t *testing.T) {
	if got := (&shelf{focusMode: true, visible: true}).settingsKeyboardExit(); got != settingsToPanel {
		t.Fatalf("clipboard search must win: %v", got)
	}
	if got := (&shelf{visible: true}).settingsKeyboardExit(); got != settingsToShelf {
		t.Fatalf("an open panel takes the keys back: %v", got)
	}
	if got := (&shelf{}).settingsKeyboardExit(); got != settingsToPrevApp {
		t.Fatalf("otherwise the app we came from gets the keyboard: %v", got)
	}
}

// Segmented settings controls carry the same accessible name as their row.
func TestSettingsViewControlLabels(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	_, view := newSettingsShelf(t)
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
	a, view := newSettingsShelf(t)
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
	origExternal := openExternal
	openExternal = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { openExternal = origExternal })

	_, view := newSettingsShelf(t)
	openSettingsPage(t, view, "关于")
	clickVisible(t, view, "打开")
	if len(opened) != 1 || opened[0] != sourceURL {
		t.Fatalf("source link opened %v, want %q", opened, sourceURL)
	}
}

func TestAppVersionFallback(t *testing.T) {
	orig := appVersionProbe
	defer func() { appVersionProbe = orig }()
	appVersionProbe = func() string { return "1.2.3" }
	if v := appVersion(); v != "1.2.3" {
		t.Fatalf("packaged version not used: %q", v)
	}
	appVersionProbe = func() string { return "" }
	if v := appVersion(); v == "" {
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
	a := resetSmokeShelf(t)
	// Give the smoke instance a writable data dir and real settings.
	dir := t.TempDir()
	a.dataDir = dir
	flushToolsLayoutOnCleanup(t, a)
	prefs, _ := settings.Load(dir)
	// A fixture row for 排除的应用 so the shot shows an app icon + 移除.
	prefs.ExcludedApps = []string{"com.apple.Safari"}
	a.settings = prefs
	a.settingsPage = settingsPageGeneral
	a.settingsScroll = ui.ScrollState{}
	var first *mygo.Window
	onMain(func() {
		a.openSettings()
		first = a.settingsWin
	})
	if first == nil {
		t.Fatal("settings window was not created")
	}
	t.Cleanup(func() {
		onMain(func() {
			if a.settingsWin != nil {
				a.settingsWin.Close()
			} else {
				first.Destroy()
			}
			a.settingsWin = nil
		})
	})

	// Single instance: a second open must not create another window.
	var second *mygo.Window
	onMain(func() {
		a.openSettings()
		second = a.settingsWin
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
	want := settingsFrame(mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea, settingsWidth, settingsHeight)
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

	shot := filepath.Join(os.TempDir(), "shelf-settings-smoke.png")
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
	a, view := newSettingsShelf(t)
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
	p := stubUpdater(t)
	a, view := newSettingsShelf(t)
	l := locales.In("zh-Hans")
	openSettingsPage(t, view, "关于")
	if info, ok := view.AccessByRole(ui.RoleButton, l.SettingsUpdateCheckRow()); !ok || info.Disabled {
		t.Fatalf("the check button started disabled: %+v, found %v", info, ok)
	}
	a.update, a.updateInstalled = &mygo.Update{Version: "9.9.9"}, true
	view.Frame()
	if info, ok := view.AccessByRole(ui.RoleButton, l.SettingsUpdateCheckRow()); !ok || !info.Disabled {
		t.Fatalf("the check button stayed live with a staged version: %+v, found %v", info, ok)
	}
	if p.checkCount() != 0 {
		t.Fatal("the staged version still started a check")
	}
}

// The ready update shows in 关于 → 更新 with its restart button, and it does
// not appear under the search bar.
func TestUpdateReadinessLivesInSettings(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	relaunched := 0
	old := relaunchApp
	relaunchApp = func() { relaunched++ }
	t.Cleanup(func() { relaunchApp = old })

	a, view := newSettingsShelf(t)
	a.update = &mygo.Update{Version: "9.9.9"}
	a.updateInstalled = true
	openSettingsPage(t, view, "关于")
	if want := locales.In("zh-Hans").UpdateReady("9.9.9"); !view.HasText(want) {
		t.Fatalf("the update readiness row is missing %q; texts %v", want, view.Texts())
	}
	clickVisible(t, view, locales.In("zh-Hans").PanelRestart())
	if relaunched != 1 {
		t.Fatalf("the restart button ran %d relaunches, want 1", relaunched)
	}

	// The search bar stays free of it.
	bar, barView := levelShelf(t)
	bar.visible = true
	bar.update, bar.updateInstalled = &mygo.Update{Version: "9.9.9"}, true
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
	oldDir := otterDir
	t.Cleanup(func() { otterDir = oldDir; resetOtters() })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rakko-otter_pet_catch_wait_v001.png"), testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	otterDir = func() string { return dir }
	resetOtters()

	a, view := newSettingsShelf(t)
	a.settingsPage = settingsPageNotch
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

	otterDir = func() string { return "" }
	resetOtters()
	a2, view2 := newSettingsShelf(t)
	a2.settingsPage = settingsPageNotch
	view2.Frame()
	if _, ok := view2.Find(l.SettingsPetGroup()); ok {
		t.Fatal("a build without the artwork still offers the otter")
	}
}

// The legacy 「刘海显示正在播放」 row and tray menu item stay removed; the
// new toggle lives in 实时活动 as 「正在播放」.
func TestNowPlayingHasNoVisibilitySetting(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsShelf(t)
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
	a, view := newSettingsShelf(t)

	// Switching pages must not change any remembered size or write settings.json.
	a.settingsLastW, a.settingsLastH = 740, 520
	openSettingsPage(t, view, "快捷键")
	openSettingsPage(t, view, "关于")
	if a.settingsLastW != 740 || a.settingsLastH != 520 {
		t.Fatalf("remembered size changed across page switch: %dx%d", a.settingsLastW, a.settingsLastH)
	}
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "settings.json"))
	if err == nil && (strings.Contains(string(raw), "settingsLast") || strings.Contains(string(raw), "WindowWidth")) {
		t.Fatalf("settings.json unexpectedly persisted window size: %s", raw)
	}

	// Reopening uses the remembered size centered inside the cursor display's work area.
	work := rectHelper(0, 25, 1512, 955)
	f := settingsFrame(work, a.settingsLastW, a.settingsLastH)
	if f.Width != 740 || f.Height != 520 {
		t.Fatalf("reopened frame = %+v, want 740x520", f)
	}
}

func TestSettingsResizeAndRememberSmoke(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native settings resize smoke test")
	}
	a := resetSmokeShelf(t)
	a.dataDir = t.TempDir()
	flushToolsLayoutOnCleanup(t, a)
	a.settings, _ = settings.Load(a.dataDir)
	a.settingsPage = settingsPageGeneral
	a.settingsScroll = ui.ScrollState{}
	a.settingsLastW, a.settingsLastH = 0, 0
	t.Cleanup(func() {
		a.settingsLastW, a.settingsLastH = 0, 0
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
		a.openSettings()
		first = a.settingsWin
	})
	if first == nil {
		t.Fatal("settings window was not created")
	}
	t.Cleanup(func() {
		onMain(func() {
			if a.settingsWin != nil {
				a.settingsWin.Close()
			}
			a.settingsWin = nil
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
	bDef := waitBounds(first, settingsWidth, settingsHeight)
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-default.png")
	onMain(func() { a.setSettingsPage(settingsPageShortcuts) })
	time.Sleep(400 * time.Millisecond)
	bAfterSwitch := waitBounds(first, settingsWidth, settingsHeight)
	t.Logf("mac page switch content size: General=%dx%d Shortcuts=%dx%d", bDef.Width, bDef.Height, bAfterSwitch.Width, bAfterSwitch.Height)

	// 2. Minimum size 600x420.
	onMain(func() {
		a.setSettingsPage(settingsPageGeneral)
		b := first.ContentBounds()
		first.SetContentBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: settingsMinWidth, Height: settingsMinHeight})
	})
	waitBounds(first, settingsMinWidth, settingsMinHeight)
	time.Sleep(350 * time.Millisecond)
	captureWin(first, "mac-min.png")

	// 3. Wide size 1000x800 (clamped to work area if smaller).
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	wideW := min(1000, work.Width)
	wideH := min(800, work.Height)
	onMain(func() {
		b := first.ContentBounds()
		first.SetContentBounds(settingsFrame(work, wideW, wideH))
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
		first.SetContentBounds(settingsFrame(work, remW, remH))
	})
	waitBounds(first, remW, remH)
	time.Sleep(200 * time.Millisecond)
	onMain(func() { first.Close() })
	for range 40 {
		var closed bool
		onMain(func() { closed = a.settingsWin == nil })
		if closed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if a.settingsWin != nil {
		t.Fatal("settings window did not close")
	}

	var second *mygo.Window
	onMain(func() {
		a.openSettings()
		second = a.settingsWin
	})
	if second == nil {
		t.Fatal("reopened settings window was nil")
	}
	bReopen := waitBounds(second, remW, remH)
	t.Logf("mac close+reopen remembered content size: %dx%d (want %dx%d)", bReopen.Width, bReopen.Height, remW, remH)
	onMain(func() {
		second.Close()
		a.settingsWin = nil
	})
}

func TestSettingsFrameForChrome(t *testing.T) {
	smallWork := mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 600}
	outer := mygo.Rectangle{X: 100, Y: 100, Width: 656, Height: 608}
	inner := mygo.Rectangle{X: 108, Y: 100, Width: 640, Height: 600}

	// Windows: remembered 900x700 clamped so outer frame (content + 16x8 chrome) stays inside 800x600.
	winContent := settingsFrameForChrome(smallWork, 900, 700, true, outer, inner)
	if winContent.Width != 800-16 || winContent.Height != 600-8 {
		t.Fatalf("win content = %dx%d, want %dx%d", winContent.Width, winContent.Height, 800-16, 600-8)
	}
	winOuterX := winContent.X - 8
	winOuterY := winContent.Y - 0
	winOuterW := winContent.Width + 16
	winOuterH := winContent.Height + 8
	if winOuterX < smallWork.X || winOuterY < smallWork.Y ||
		winOuterX+winOuterW > smallWork.X+smallWork.Width ||
		winOuterY+winOuterH > smallWork.Y+smallWork.Height {
		t.Fatalf("win outer frame (%d,%d %dx%d) exceeds work area %+v", winOuterX, winOuterY, winOuterW, winOuterH, smallWork)
	}

	// macOS: unaffected by Windows chrome padding.
	macContent := settingsFrameForChrome(smallWork, 900, 700, false, outer, inner)
	if macContent != settingsFrame(smallWork, 900, 700) {
		t.Fatalf("mac content = %+v, want %+v", macContent, settingsFrame(smallWork, 900, 700))
	}
}
