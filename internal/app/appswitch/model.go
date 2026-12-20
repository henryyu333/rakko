package appswitch

// 应用切换：刘海两翼从刘海两侧展开，左翼最多 4 个固定常用应用，右翼 3
// 个其他运行中应用加「更多」。它是收起态的一种内容（peek 家族），不是
// 展开的页面：面板保持收起，不拿键盘，Esc / ← / → / ⏎ 由全局注册临时
// 持有。固定集合按 bundle id 持久化在 settings.PinnedApps；nil 表示用户
// 没编辑过，按默认常用（访达 / Safari / 终端 / 备忘录）过滤已安装来显示；
// 显式保存的列表（含空）原样保留——默认与空是两个状态。

import (
	"errors"
	"fmt"
	"sort"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/settings"
)

// appEntry 是两翼里的一个应用：固定位或运行中位。PID 只对本次快照有
// 效；missing 为真时它是已卸载或解析不到的固定应用，只给移除入口。
type appEntry struct {
	bundleID string
	name     string
	pid      int  // >0 表示正在运行
	missing  bool // 固定但已卸载或解析不到：占位，只给移除入口
	pinned   bool
}

// appSwitcher 是切换模式自己的状态：开关、本次快照、键盘选择、「更多 /
// 管理」浮层和已安装应用缓存。模式打开时 list 是打开时那一帧的快照，
// 之后每次重开或刷新浮层才重取——不做后台轮询。
type appSwitcher struct {
	on           bool              // 模式打开：壳是应用两翼，透明区收自己的点击
	list         []appEntry        // 快照：固定在前（含 missing）、其他运行中在后
	sel          int               // 键盘选择（只数可激活的应用，appSelRows 的下标）；<0 = 无
	more         bool              // 「更多」浮层开着
	manage       bool              // 「编辑常用应用」浮层开着（比 more 深一层）
	appsScroll   *ui.ScrollState   // 浮层列表的滚动
	missingNames map[string]string // 已卸载固定应用的展示名缓存（bundle → 名字）

	installed     []mygo.InstalledApp   // 已安装应用缓存（管理浮层懒加载）
	installedLoad bool                  // 后台取数在途
	icons         map[string]*ui.Bitmap // bundle → 64pt 图标缓存（跨开关复用）
	popRect       mygo.Rectangle        // 浮层在屏幕上的盒子（命中测试用）
	keys          map[string]bool       // 模式持有的全局键（Left/Right/Enter，可能含 Escape）

	shownL, shownR []appEntry  // 两翼当前画出的座位（由快照 + 位宽重建）
	selV           []appEntry  // 可选中座位（shown 顺序，missing 固定位除外）
	moreV          []appEntry  // 「更多」浮层的行
	manageV        []manageRow // 「编辑常用应用」的行
	shownSlots     [2]int      // 重建 shown 时的 (left, right) 位宽
	rowsDirty      bool        // 快照或固定列表变了：下一帧重建 shown/more
	manageDirty    bool        // 快照 / 固定 / 安装目录变了：重建 manage 行

	installedErr error // 最近一次安装目录扫描的错误（nil = 成功或未扫过）
	installedGen int   // 扫描代次：旧请求的结果落地时代次不符即丢弃
}

// pinnedIDs returns the saved pinned list, or nil when the user never
// edited it — the caller falls back to the filtered defaults. A copy: the
// mutators walk off it and a refused applySettings must leave the saved
// list untouched.
func (f *Feature) pinnedIDs() []string {
	if f.host.Settings().PinnedApps == nil {
		return nil
	}
	// make+copy, never append-to-nil: an explicit empty saved list must
	// stay a non-nil empty slice so effectivePinnedIDs keeps it — it is
	// the third state, not "never edited".
	cp := make([]string, len(*f.host.Settings().PinnedApps))
	copy(cp, *f.host.Settings().PinnedApps)
	return cp
}

// effectivePinnedIDs is what the wings pin: the saved list, or the
// defaults minus whatever is not installed — a missing default must not
// hold an empty seat or fail the whole row.
func (f *Feature) effectivePinnedIDs() []string {
	if saved := f.pinnedIDs(); saved != nil {
		return saved
	}
	var ids []string
	for _, id := range defaultPinnedApps {
		if f.seams.AppPath(id) != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// appSnapshot rebuilds the switch list: pinned order first (missing ones
// kept, so they can be removed), then the other running GUI apps sorted by
// name. Pinned apps already running appear once, in the pinned zone.
func (f *Feature) appSnapshot() []appEntry {
	running := f.seams.RunningApps()
	byID := make(map[string]platform.RunningApp, len(running))
	for _, r := range running {
		if _, dup := byID[platform.AppIDKey(r.AppID)]; !dup {
			byID[platform.AppIDKey(r.AppID)] = r
		}
	}
	pinned := f.effectivePinnedIDs()
	list := make([]appEntry, 0, len(pinned)+len(running))
	for _, id := range pinned {
		e := appEntry{bundleID: id, pinned: true}
		if r, ok := byID[platform.AppIDKey(id)]; ok {
			e.name, e.pid = r.Name, r.PID
		} else if f.seams.AppPath(id) != "" {
			e.name = f.switchAppName(id)
		} else {
			e.missing = true
			e.name = f.switchAppName(id)
		}
		list = append(list, e)
	}
	rest := make([]platform.RunningApp, 0, len(running))
	pinSet := make(map[string]bool, len(pinned))
	for _, id := range pinned {
		pinSet[platform.AppIDKey(id)] = true
	}
	for _, r := range running {
		if !pinSet[platform.AppIDKey(r.AppID)] {
			rest = append(rest, r)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		li, lj := rest[i].Name, rest[j].Name
		if li == lj {
			return rest[i].AppID < rest[j].AppID
		}
		return li < lj
	})
	for _, r := range rest {
		list = append(list, appEntry{bundleID: r.AppID, name: r.Name, pid: r.PID})
	}
	return list
}

// switchAppName resolves a display name for a bundle id, cached: running
// app names come with the snapshot, installed ones ask LaunchServices once.
func (f *Feature) switchAppName(bundleID string) string {
	if f.apps.missingNames == nil {
		f.apps.missingNames = map[string]string{}
	}
	if n, ok := f.apps.missingNames[bundleID]; ok {
		return n
	}
	n := f.seams.AppName(bundleID)
	if n == "" {
		n = bundleID // 找不到名字时显示 bundle id，用户仍能认出并移除
	}
	f.apps.missingNames[bundleID] = n
	return n
}

// openAppSwitch expands the app wings on the closed shell. Any open panel
// folds first — the modes are exclusive — and the wings then grow on the
// same peek shape the hover pill uses. A second call while open is the
// toggle: it closes.
func (f *Feature) openAppSwitch() {
	if f.apps.on {
		f.endAppSwitch()
		return
	}
	if f.host.PanelVisible() {
		// 切换模式与搜索 / 页面 / 投放互斥：面板先走自己的收起路径
		// （含焦点归还），两翼随后从收起态长出。
		f.host.HidePanel()
	}
	f.endAppSwitch() // 保险：清空残留（理论上已不在模式里）
	f.apps = appSwitcher{
		on:           true,
		sel:          -1,
		icons:        f.apps.icons,
		missingNames: f.apps.missingNames,
		installed:    f.apps.installed,
		appsScroll:   ui.NewScrollState(),
		// 新模式作废一切在途扫描：旧结果落地时按代次丢弃。
		installedGen: f.apps.installedGen + 1,
		rowsDirty:    true,
		manageDirty:  true,
	}
	f.syncView()
	f.apps.list = f.appSnapshot()
	f.refreshAppsDerived()
	f.holdAppsKeys()
	f.host.SetPeek(true)
	f.host.SyncMousePassThrough()
	f.host.InvalidatePanel()
}

// endAppSwitch closes the wings: keys return, the popover dies with the
// mode, and the shell folds back to whatever peek content the closed rakko
// draws next — a track's wings, a queued notice or the chevron.
func (f *Feature) endAppSwitch() {
	if !f.apps.on {
		return
	}
	f.apps.on = false
	f.apps.more, f.apps.manage = false, false
	f.apps.popRect = mygo.Rectangle{}
	// 模式结束同样作废在途扫描：结果落地时已无人需要它。
	f.apps.installedGen++
	f.syncView()
	f.releaseAppsKeys()
	f.host.SetPeek(false)
	f.host.SyncMousePassThrough()
	f.host.InvalidatePanel()
}

// appSwitchKeys are the global keys the mode holds while open: Esc cancels,
// ←/→ move the selection, ⏎ switches. Escape is shared with the panel's own
// hold (escHeld): if the panel already took it, this mode rides the same
// registration through f.host.Escape's routing instead of grabbing a second one.
var appSwitchKeys = []string{"Left", "Right", "Enter"}

// holdAppsKeys registers the selection keys for as long as the mode is
// open; failures just leave that key to the mouse — the wings still work.
func (f *Feature) holdAppsKeys() {
	if f.apps.keys == nil {
		f.apps.keys = map[string]bool{}
	}
	for _, k := range appSwitchKeys {
		cb := func() { f.appsKey(k) }
		key := k
		if err := f.host.RegisterKey(key, cb); err == nil {
			f.apps.keys[key] = true
		}
	}
	if !f.host.EscapeHeld() {
		if err := f.host.RegisterKey("Escape", f.host.Escape); err == nil {
			f.apps.keys["Escape"] = true
		}
	}
}

// releaseAppsKeys returns every key the mode holds. The shared Escape hold
// is released only when this mode registered it.
func (f *Feature) releaseAppsKeys() {
	for k := range f.apps.keys {
		f.host.UnregisterKey(k)
	}
	f.apps.keys = nil
}

// appsKey routes a global selection key while the mode is open.
func (f *Feature) appsKey(key string) {
	if !f.apps.on {
		return
	}
	switch key {
	case "Left":
		f.moveAppSel(-1)
	case "Right":
		f.moveAppSel(1)
	case "Enter":
		f.activateAppSel()
	}
	f.host.InvalidatePanel()
}

// moveAppSel walks the selection across the selectable buttons, left wing
// first then right, wrapping at both ends.
func (f *Feature) moveAppSel(d int) {
	n := len(f.appSelRows())
	if n == 0 {
		f.apps.sel = -1
		f.syncView()
		return
	}
	f.apps.sel = (f.apps.sel + d + n) % n
	f.syncView()
}

// activateAppSel runs the selected app, like a click on its button.
func (f *Feature) activateAppSel() {
	apps := f.appSelRows()
	if f.apps.sel < 0 || f.apps.sel >= len(apps) {
		return
	}
	f.switchToApp(apps[f.apps.sel])
}

// switchToApp activates a running app or launches a pinned-but-not-running
// one. A missing entry can only be removed (the view never calls this for
// it). A running entry goes through the Dock-style reopen rather than
// plain activate-by-pid: activation alone makes an app that shows nothing
// — one whose user hid it, say — frontmost, and the desktop looks like it
// did not react. launchApplicationAtURL with the default options is the
// Dock icon's own action, launch-or-activate, followed here by an explicit
// unhide for the running instance (NSRunningApplication.unhide). The
// hidden case is the one the acceptance run exercises against a controlled
// fixture; minimization is not claimed by this path and has no test of its
// own. On any failure the error is surfaced and the wings stay closed —
// the user can reopen and retry; a fake "switched" state is never shown.
func (f *Feature) switchToApp(e appEntry) {
	if e.missing {
		return
	}
	// A process that ended after the snapshot fails its reopen (no URL
	// success) and falls to launch-by-bundle below; a path that vanished
	// fails the launch and reports.
	if f.seams.ReopenApp(e.bundleID) {
		f.endAppSwitch()
		return
	}
	// A running app whose process died after the snapshot, or an installed
	// app that failed to open: launch by path once, then its error paths
	// are the snack bar.
	path := f.seams.AppPath(e.bundleID)
	if path == "" {
		f.endAppSwitch()
		f.host.Report(errors.New(e.name + ": " + f.host.Loc().AppsUnavailable()))
		return
	}
	if err := f.seams.OpenPath(path); err != nil {
		f.endAppSwitch()
		f.host.Report(fmt.Errorf("%s: %w", e.name, err))
		return
	}
	f.endAppSwitch()
}

// setPinnedApps writes the pinned list through the shell's one settings
// write path, which refuses a broken settings.json; the wings re-read the
// running copy next frame.
func (f *Feature) setPinnedApps(ids []string) {
	f.host.UpdateSettings(func(s *settings.Settings) {
		cp := make([]string, len(ids))
		copy(cp, ids)
		s.PinnedApps = &cp
	})
}

// pinApp adds a bundle id to the pinned list when there is a seat left;
// the cap is enforced here too, so no caller can silently drop a request.
func (f *Feature) pinApp(bundleID string) {
	ids := f.effectivePinnedIDs()
	for _, id := range ids {
		if id == bundleID {
			return
		}
	}
	if len(ids) >= settings.PinnedAppsMax {
		return
	}
	f.setPinnedApps(append(ids, bundleID))
	f.refreshAppList()
}

// unpinApp removes a bundle id from the pinned list.
func (f *Feature) unpinApp(bundleID string) {
	ids := f.effectivePinnedIDs()
	out := ids[:0]
	removed := false
	for _, id := range ids {
		if id == bundleID {
			removed = true
			continue
		}
		out = append(out, id)
	}
	if !removed {
		return
	}
	f.setPinnedApps(out)
	f.refreshAppList()
}

// movePinned shifts a pinned entry by d seats; out-of-range requests are a
// no-op, so the row buttons can always fire.
func (f *Feature) movePinned(bundleID string, d int) {
	ids := append([]string(nil), f.effectivePinnedIDs()...)
	i := -1
	for j, id := range ids {
		if id == bundleID {
			i = j
			break
		}
	}
	to := i + d
	if i < 0 || to < 0 || to >= len(ids) {
		return
	}
	ids[i], ids[to] = ids[to], ids[i]
	f.setPinnedApps(ids)
	f.refreshAppList()
}

// refreshAppList retakes the snapshot after a persisted pin mutation and
// rebuilds everything derived from it.
func (f *Feature) refreshAppList() {
	f.apps.list = f.appSnapshot()
	f.refreshAppsDerived()
}

// refreshAppsDerived marks the shown/more rows and the manage list stale:
// the view rebuilds them once, not per frame.
func (f *Feature) refreshAppsDerived() {
	f.apps.rowsDirty = true
	f.apps.manageDirty = true
	f.bumpRows()
}

// ensureInstalled scans the installed-apps catalogue for the manage
// popover, off the main thread. Every manage open asks for a fresh scan —
// apps installed or removed since the last one must appear — while the
// previous result keeps drawing rows underneath. A generation counter
// drops results that land after a newer request or a closed mode, so a
// stale scan can never overwrite the state the user is looking at. On
// failure the pane keeps its pinned + running candidates and offers 重试;
// it never pretends the catalogue is empty.
func (f *Feature) ensureInstalled() {
	if f.apps.installedLoad {
		return
	}
	f.apps.installedLoad = true
	f.apps.installedErr = nil
	f.bumpRows()
	gen := f.apps.installedGen
	go func() {
		list, err := f.seams.InstalledApps()
		f.seams.DispatchMain(func() {
			if gen != f.apps.installedGen {
				return // 旧请求：关闭/重开之后落地，丢弃
			}
			f.apps.installedLoad = false
			f.apps.installedErr = err
			if err == nil {
				f.apps.installed = list
				f.apps.manageDirty = true // 新目录内容：行集重建
			}
			f.bumpRows()
			f.host.InvalidatePanel()
		})
	}()
}
