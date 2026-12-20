//go:build darwin

package shell

// Tests for 设置 → 剪贴板's master switch: the recorder and its observer
// stop, the page and home search hide, and the global shortcut is handed
// back — then all of it returns on the way on. The history stays put.

import (
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	appclipboard "rakko/internal/app/clipboard"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// countingClipReader records how often the recorder polls the pasteboard,
// so a paused feature can be shown to stop reading it at all.
type countingClipReader struct {
	copyEventReader
	reads atomic.Int64
}

func (b *countingClipReader) ChangeCount() int64 {
	b.reads.Add(1)
	return b.copyEventReader.ChangeCount()
}

// clipboardSwitchRakko starts the recorder against a fake pasteboard, the
// way launch does, and returns the feature for behaviour assertions.
func clipboardSwitchRakko(t *testing.T, texts ...string) (*rakko, *appclipboard.Feature, *countingClipReader) {
	t.Helper()
	a, _, _ := clipRakko(t, texts...)
	a.settings = settings.Default()
	a.stop = make(chan struct{})
	board := &countingClipReader{copyEventReader: copyEventReader{app: "com.example.Source"}}
	old := launchSeams.ClipboardSeams
	launchSeams.ClipboardSeams = func() appclipboard.Seams { return appclipboard.Seams{Reader: board} }
	t.Cleanup(func() { launchSeams.ClipboardSeams = old })
	a.applyClipboardHistory()
	if a.clip == nil {
		t.Fatal("the recorder did not start with the switch on")
	}
	return a, a.clip, board
}

func TestClipboardSwitchStopsAndResumesRecorder(t *testing.T) {
	installFakeKeys(t)
	a, m, board := clipboardSwitchRakko(t, "kept while off")
	a.settings.ExcludedApps = []string{"com.example.Blocked"}
	a.settings.ClipboardLimit = 100
	a.tab, a.visible = pageClipboard, true

	a.setClipboardEnabled(false)
	if a.settings.ClipboardOn() {
		t.Fatal("switch stayed on")
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.ClipboardOn() {
		t.Fatalf("off switch did not persist: %+v, %v", saved, err)
	}
	if !slices.Equal(saved.ExcludedApps, []string{"com.example.Blocked"}) || saved.ClipboardLimit != 100 {
		t.Fatalf("switching off dropped the exclusions or limit: %+v", saved)
	}
	if st := m.State(); !st.Paused || st.Polling || st.Observing || st.Pending || st.BackgroundPending {
		t.Fatalf("paused feature still live: %+v", st)
	}
	if a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page stayed on the ear")
	}
	if a.currentPage().id() != pageTray || a.tab != pageTray {
		t.Fatalf("current page = %s/%s, want tray", a.currentPage().id(), a.tab)
	}
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "kept while off" }) {
		t.Fatal("switching off dropped the recorded history")
	}

	// Copies made while off are neither read nor recorded.
	before := board.reads.Load()
	board.formats, board.value = []string{"public.utf8-plain-text"}, "during off"
	board.serial++
	now := time.Now()
	m.Tick(now)
	a.tickModules(now)
	if got := board.reads.Load(); got != before {
		t.Fatalf("paused feature read the pasteboard: %d -> %d", before, got)
	}
	if slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "during off" }) {
		t.Fatal("a copy made while off was recorded")
	}

	a.setClipboardEnabled(true)
	if !a.settings.ClipboardOn() || m.State().Paused {
		t.Fatal("switch on did not resume the recorder")
	}
	saved, err = settings.Load(a.dataDir)
	if err != nil || !saved.ClipboardOn() {
		t.Fatalf("on switch did not persist: %+v, %v", saved, err)
	}
	if slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "during off" }) {
		t.Fatal("resuming backfilled a copy made while off")
	}
	board.formats, board.value = []string{"public.utf8-plain-text"}, "after on"
	board.serial++
	m.Tick(now.Add(time.Second))
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "after on" }) {
		t.Fatal("a copy after switching on was not recorded")
	}
	if !a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page did not return to the ear")
	}
}

func TestClipboardOffAtLaunchCreatesNoModule(t *testing.T) {
	a, _, _ := clipRakko(t)
	off := false
	a.settings.ClipboardEnabled = &off
	a.applyClipboardHistory()
	if a.clip != nil {
		t.Fatal("a recorder feature was created with the switch off")
	}
	if a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page enabled with the switch off")
	}
}

func TestClipboardSwitchReleasesAndReclaimsShortcut(t *testing.T) {
	f := installFakeKeys(t)
	a, _, _ := clipboardSwitchRakko(t)
	acc := a.settings.Shortcuts.Clipboard
	a.prefsFeature().RegisterShortcuts()
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q not registered", acc)
	}

	a.setClipboardEnabled(false)
	if f.has(acc) {
		t.Fatalf("clipboard shortcut %q still held while off", acc)
	}
	if got := heldClipboardShortcut(a); got != "" {
		t.Fatalf("held shortcut = %q after release", got)
	}
	if got := a.settings.Shortcuts.Clipboard; got != acc {
		t.Fatalf("saved shortcut = %q, want %q kept", got, acc)
	}

	a.setClipboardEnabled(true)
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q was not reclaimed", acc)
	}

	// The action itself is a no-op while the switch is off.
	a.setClipboardEnabled(false)
	a.visible, a.focusMode = false, false
	a.openClipboardSearch()
	if a.visible || a.tab == pageClipboard {
		t.Fatal("the clipboard action opened the page while the switch was off")
	}
}

// heldClipboardShortcut is what the preferences feature says the system
// holds, read through its diagnostics snapshot.
func heldClipboardShortcut(a *rakko) string {
	_, _, _, _, reg, _ := a.prefsFeature().ShortcutDiagnostics()
	return reg[appprefs.ShortcutClipboard]
}

func TestClipboardSwitchHidesHomeSearch(t *testing.T) {
	installFakeKeys(t)
	a, _, _ := clipboardSwitchRakko(t)
	if err := a.store.AddClipText("alpha-secret", "com.example.Editor"); err != nil {
		t.Fatal(err)
	}
	a.homeQuery = "alpha-secret"
	hits := a.computeHomeHits()
	if !slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search did not find the clipboard capture while on")
	}
	a.setClipboardEnabled(false)
	hits = a.computeHomeHits()
	if slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search still returned clipboard captures while off")
	}
	a.setClipboardEnabled(true)
	hits = a.computeHomeHits()
	if !slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search did not return clipboard captures after switching on")
	}
}

func TestClipboardOffDisablesTrayLimitAndDefersShortcut(t *testing.T) {
	f := installFakeKeys(t)
	a, _, _ := clipboardSwitchRakko(t)
	a.setClipboardEnabled(false)
	for _, it := range a.clipboardMenu() {
		if !it.Disabled {
			t.Fatalf("clipboard menu item %q stayed enabled while off", it.Label)
		}
	}

	acc := "Ctrl+Alt+K"
	if err := a.prefsFeature().ApplyShortcut(appprefs.ShortcutClipboard, acc); err != nil {
		t.Fatalf("saving the clipboard shortcut while off: %v", err)
	}
	if f.has(acc) {
		t.Fatalf("clipboard shortcut %q was registered while off", acc)
	}
	if got := a.settings.Shortcuts.Clipboard; got != acc {
		t.Fatalf("saved clipboard shortcut = %q, want %q", got, acc)
	}
	loaded, err := settings.Load(a.dataDir)
	if err != nil || loaded.Shortcuts.Clipboard != acc {
		t.Fatalf("persisted clipboard shortcut = %q, %v; want %q", loaded.Shortcuts.Clipboard, err, acc)
	}

	a.setClipboardEnabled(true)
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q was not claimed when switched back on", acc)
	}
	for _, it := range a.clipboardMenu() {
		if it.Disabled {
			t.Fatalf("clipboard menu item %q stayed disabled after switching on", it.Label)
		}
	}
}

func TestClipboardPauseStopsBackgroundPoller(t *testing.T) {
	a, m, board := clipboardSwitchRakko(t)
	m.StartBackground()
	deadline := time.Now().Add(time.Second)
	for board.reads.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if board.reads.Load() == 0 {
		t.Fatal("background poller never read the changeCount")
	}
	m.Pause()
	if m.State().Polling {
		t.Fatal("pause left the background flag set")
	}
	settled := board.reads.Load()
	time.Sleep(300 * time.Millisecond)
	if got := board.reads.Load(); got != settled {
		t.Fatalf("paused poller kept reading: %d -> %d", settled, got)
	}
	if a.stop == nil {
		t.Fatal("fixture lost its quit channel")
	}
}

// TestV1192ClipboardEvidenceScreenshots writes the Settings page in both
// switch states and the panel's ear bar with the clipboard tab hidden.
// Set RAKKO_SHOTS to a directory to write them.
func TestV1192ClipboardEvidenceScreenshots(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)

	a, view := newSettingsRakko(t)
	a.settings.ExcludedApps = []string{"com.apple.Terminal"}
	view.SetLocale("zh-Hans")
	openSettingsPage(t, view, "剪贴板")
	view.SetScale(2)
	view.Frame()
	view.Frame()
	saveTestShot(t, "v1192", "settings-clipboard-on.png", view.Image())

	a.setClipboardEnabled(false)
	view.Advance(350 * time.Millisecond)
	view.Frame()
	view.Frame()
	saveTestShot(t, "v1192", "settings-clipboard-off.png", view.Image())

	pa, pview, _ := clipRakko(t, "示例文本")
	pa.level, pa.visible, pa.tab = 2, true, pageTray
	pview.SetLocale("zh-Hans")
	pview.SetScale(2)
	pview.Frame()
	pview.Frame()
	saveTestShot(t, "v1192", "panel-clipboard-on.png", pview.Image())
	pa.setClipboardEnabled(false)
	pview.Frame()
	pview.Frame()
	if pa.page(pageClipboard).enabled() {
		t.Fatal("clipboard tab stayed enabled in the off screenshot")
	}
	saveTestShot(t, "v1192", "panel-clipboard-off.png", pview.Image())
}

// 设置页的剪贴板开关必须先保存成功再改变运行状态：临时数据目录不可写时，
// 已挂载的开关、运行设置和采集器状态必须一起保持开启，错误走现有状态提示；
// 恢复可写后再点击才真正关闭并暂停采集。
func TestClipboardToggleRollsBackWhenSaveFails(t *testing.T) {
	installFakeKeys(t)
	a, m, _ := clipboardSwitchRakko(t, "kept across failed save")
	view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	view.SetLocale("zh-Hans")
	openSettingsPage(t, view, "剪贴板")
	if !view.Checked("启用剪贴板") {
		t.Fatal("clipboard switch did not start checked")
	}

	// 确定性写入失败：把数据目录指到一个普通文件，任何用户（含 root）
	// 对子路径的创建都会得到 ENOTDIR；恢复时再指回真实临时目录。
	goodDir := a.dataDir
	notDir := filepath.Join(t.TempDir(), "settings-not-a-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.dataDir = notDir

	clickVisible(t, view, "启用剪贴板")
	view.Frame()
	if !a.settings.ClipboardOn() {
		t.Fatal("failed save changed the running clipboard setting")
	}
	if !view.Checked("启用剪贴板") {
		t.Fatal("mounted switch flipped off despite the failed save")
	}
	if st := m.State(); st.Paused || st.Pending || st.BackgroundPending {
		t.Fatalf("failed save paused the recorder: %+v", st)
	}
	if a.status == "" || a.statusKind != statusErr {
		t.Fatalf("save failure did not reach the existing error status: %q kind=%v", a.status, a.statusKind)
	}

	a.dataDir = goodDir
	clickVisible(t, view, "启用剪贴板")
	view.Frame()
	if a.settings.ClipboardOn() {
		t.Fatal("toggle did not turn off after the directory became writable")
	}
	if view.Checked("启用剪贴板") {
		t.Fatal("mounted switch stayed checked after the successful off save")
	}
	if st := m.State(); !st.Paused || st.Polling || st.Observing {
		t.Fatalf("recorder kept running after the successful off save: %+v", st)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ClipboardOn() {
		t.Fatal("settings.json did not persist the off switch")
	}
}
