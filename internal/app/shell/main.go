package shell

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appcompanion "rakko/internal/app/companion"
	appprefs "rakko/internal/app/prefs"
	apptools "rakko/internal/app/tools"
	appusage "rakko/internal/app/usage"
	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/internal/weekly"
	"rakko/locales"
)

// Options is what the startup path hands the shell: the store and settings
// the launch already opened, and the facts a relaunch replays.
type Options struct {
	DataDir      string
	Show         bool
	Store        *store.Store
	Settings     settings.Settings
	SettingsErr  error
	FreshInstall bool
	// RegisterSecondInstance hands the shell's reopen action to the
	// platform's second-launch hook.
	RegisterSecondInstance func(func())
}

// Run starts the notch shell on the main thread and returns when the app
// quits. The startup path has already armed diagnostics, taken the single
// instance lock, migrated its data and opened the store.
func Run(opts Options) {
	a := &rakko{store: opts.Store, settings: opts.Settings, dataDir: opts.DataDir, stop: make(chan struct{})}
	// 陪伴记录在第一启动时写一次，之后每次从同一日期数起。
	comp, cerr := appcompanion.Load(opts.DataDir, opts.FreshInstall, time.Now(), a.seam().CompanionSeams())
	if cerr != nil {
		log.Printf("%s: 陪伴记录不可用，本次不显示陪伴天数：%v", AppName, cerr)
	}
	a.companion = comp
	// 剪贴板文字限额来自设置；小于 1 的值由 store 回落到默认 30。
	opts.Store.SetTextLimit(opts.Settings.ClipboardLimit)
	if opts.SettingsErr != nil {
		a.settingsBroken = true
		a.notice(locales.In(resolveLanguage(opts.Settings.Language, a.seam().PreferredLanguages())).StartupSettingsBroken(opts.SettingsErr.Error()))
	}
	mygo.App.SetName(AppName)
	// The language of settings.json wins over the system's; "" follows the
	// system again, with the one rule resolveLanguage states (a Chinese first
	// language shows Chinese, every other English). The launch pins what the
	// rule resolves, so what the app shows, its native AppKit text and its own
	// strings agree; every launch resolves again from settings.json.
	mygo.App.OnLocaleChanged(a.localeChanged)
	a.showLanguage()
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		// Quitting never drops what was typed into the 便利贴 or 白板 window; the
		// file watch goes with the process.
		a.noteFlush()
		a.boardFlush()
		if a.note != nil {
			a.note.Shutdown()
		}
		a.companionFeature().Close()
		if a.usage != nil {
			a.usage.StopAgentNotify()
		}
		if a.playerWidget() != nil {
			a.playerWidget().Stop()
		}
		close(a.stop)
		a.stopDragGuard()
		a.endSnapSession(true)
		a.cancelSnapConfirm()
		mygo.GlobalShortcut.UnregisterAll()
		if a.stopMouseObservation != nil {
			a.stopMouseObservation()
		}
		if a.stopDragObservation != nil {
			a.stopDragObservation()
		}
		if a.stopWakeObs != nil {
			a.stopWakeObs()
		}
		if a.stopAppearanceObs != nil {
			a.stopAppearanceObs()
		}
		if a.clip != nil {
			a.clip.Stop()
		}
		if a.trayF != nil {
			a.trayF.DestroyTray()
		}
		a.flushLeaving(time.Now().Add(time.Second)) // dragged-out items leave for good
		a.flushToolsLayout()
		if a.weekly != nil {
			a.weekly.Flush()
		}
		a.closeIdleIslands()
		a.store.Close()
	})
	mygo.App.WhenReady(func() {
		if err := platform.Init(); err != nil {
			log.Fatal(err)
		}
		a.ready(opts.Show)
	})
	mygo.App.OnDidBecomeActive(a.followSystemLanguage)
	// macOS reopen（如 open -a / Finder 再次启动已运行的实例）和
	// Windows 的第二次启动走同一个落点：设置窗口开着就归还给它；否则
	// 等价于图标点击——切换而非强制展开，避免常驻窗口自行弹出。
	mygo.App.OnActivate(func(bool) { a.reopened() })
	if opts.RegisterSecondInstance != nil {
		opts.RegisterSecondInstance(a.reopened)
	}
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// reopened is what a second launch asks the running app to do: give the
// keyboard back to an open Settings window, or toggle the rakko the way a
// click on the icon does.
func (a *rakko) reopened() {
	if w := a.prefsWindow(); w != nil {
		platform.ActivateSelf()
		w.Focus()
		return
	}
	if a.win != nil {
		a.toggle()
	}
}

// StartupLoc says the messages of the language a launch shows, for the
// startup path that fails before the rakko exists: the language settings.json
// names, or the system's by the same rule resolveLanguage states. It reads
// settings.json without writing it (settings.LanguageOf), so a launch that
// cannot open the data directory leaves every file as it was; dirs are tried
// in order, the first with a settings.json answering.
func StartupLoc(dirs ...string) locales.Messages {
	setting := ""
	for _, dir := range dirs {
		if lang, ok := settings.LanguageOf(dir); ok {
			setting = lang
			break
		}
	}
	return locales.In(resolveLanguage(setting, launchSeams.PreferredLanguages()))
}

func (a *rakko) ready(show bool) {
	a.locale = mygo.App.Locale()
	// Layouts saved under an earlier display identity are re-keyed before the
	// first window is placed, so the user's own place restores.
	a.migrateSavedLayouts()
	a.newNotchWindow()
	a.startDiagnostics()
	// Pay the index's per-process setup now, so the first search of the
	// session is as fast as the ones after it.
	a.warmSearch()
	a.stopMouseObservation = platform.ObserveMouseDown(a.win.NativeHandle(), func(inside bool, button int) {
		a.mouseDown(inside, button, mygo.Screen.CursorScreenPoint())
	})
	a.stopDragObservation = platform.ObserveLeftMouseDragged(a.pointerDragged)
	a.stopWakeObs = platform.ObserveSystemWake(func() {
		a.handleSystemWake()
		// The screens settle a moment after the wake; align once more then.
		time.AfterFunc(500*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				if !a.quitting {
					a.handleSystemWake()
				}
			})
		})
	})
	a.stopAppearanceObs = platform.ObserveAccessibilityChange(func() {
		a.appearanceAt = time.Time{}
		a.wakeMonitor()
	})
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.hide(hideExplicit)
		}
	})
	if err := a.trayFeature().Install(); err != nil {
		log.Fatal(err)
	}
	a.prefsFeature().RegisterShortcuts()
	a.applyClipboardHistory()
	a.playerFeature()
	a.modules = append(a.modules, retentionModule{a.tools.Retention()}, noteModule{host: a}, boardModule{host: a})
	a.modules = append(a.modules, nowPlayingModule{a.tools.Player()})
	a.modules = append(a.modules, fileopsModule{host: a})
	a.modules = append(a.modules,
		clockModule{host: a},
		timerChip{a.tools.Clock()},
		stopwatchChip{a.tools.Clock()},
		sysmonModule{a.tools.SysMon()},
	)
	// The strip keeps the first two activities. The converter's cancel
	// control comes first, then the countdown and the stopwatch; the
	// download chip follows them.
	a.modules = append(a.modules, downloadsModule{a.tools.Downloads()}, &leavingModule{host: a}, captureModule{host: a})
	// The app switcher has no periodic work; the adapter keeps it on the
	// same contract as every other module without waking it at launch.
	// After the converter: a running conversion's only cancel control must
	// not be displaced.
	a.modules = append(a.modules, awakeModule{a.tools.Awake()})
	// Realtime activities: battery, headphone and download notices. They
	// only post to the shared queue (live.go); the queue decides what the
	// notch shows.
	a.modules = append(a.modules, powerModule{a.tools.Power()}, audioModule{a.tools.Audio()})
	// IOKit's change notifications wake the battery poll, so a plug-in
	// posts within a tick. Without the observer the two-second poll alone
	// carries the notices, as it always did.
	a.tools.Power().Watch()

	// AI 用量页：额度查询与本地用量扫描都注入为可替换的实现，页面只认
	// internal/aiusage 的类型。额度读取本机已保存的登录信息，只发给
	// 对应服务的官方端点；本地扫描的增量缓存放数据目录的
	// usage-cache/。这里的组装不碰凭据、文件与网络——一切取数都在
	// tick/点击触发且 aiUsage.enabled 为 true 之后才开始。
	usageEnv := aiusage.DefaultEnv()
	// Rakko's own Claude Code lives in its data directory, so an app update
	// never moves the sign-in and the Mac's own ~/.claude stays untouched.
	usageEnv.RakkoClaudeDir = filepath.Join(a.dataDir, "claude")
	keyStore := appusage.NewKeyStoreWithLegacy(a.dataDir, mygoSecretBackend{})
	usageEnv.Secrets = keyStore.Get
	deps := appusage.Deps{
		FetchCodex: func(ctx context.Context) aiusage.Quota {
			q := aiusage.FetchCodex(ctx, usageEnv)
			if q.Status == aiusage.QuotaOK {
				rc, err := aiusage.FetchCodexResetCredits(ctx, usageEnv)
				switch {
				case err != nil:
					// The quota answer stands, but the credit count was not
					// read: say unknown, so the last known count keeps
					// showing instead of the row vanishing.
					q.ResetCreditsStale = true
				case rc != nil:
					q.ResetCredits = rc
				}
				// A readable answer with no credits leaves ResetCredits
				// nil: the row is gone for real.
			}
			return q
		},
		FetchClaude: func(ctx context.Context) aiusage.Quota { return aiusage.FetchClaude(ctx, usageEnv) },
		FetchMore: map[aiusage.Tool]func(context.Context) aiusage.Quota{
			aiusage.ToolGLM:         func(ctx context.Context) aiusage.Quota { return aiusage.FetchGLM(ctx, usageEnv) },
			aiusage.ToolDeepSeek:    func(ctx context.Context) aiusage.Quota { return aiusage.FetchDeepSeek(ctx, usageEnv) },
			aiusage.ToolCursor:      func(ctx context.Context) aiusage.Quota { return aiusage.FetchCursor(ctx, usageEnv) },
			aiusage.ToolKimi:        func(ctx context.Context) aiusage.Quota { return aiusage.FetchKimi(ctx, usageEnv) },
			aiusage.ToolOpencode:    func(ctx context.Context) aiusage.Quota { return aiusage.FetchOpenCodeGo(ctx, usageEnv) },
			aiusage.ToolCommandCode: func(ctx context.Context) aiusage.Quota { return aiusage.FetchCommandCode(ctx, usageEnv) },
		},
		UseCodexReset: func(ctx context.Context) (aiusage.ResetOutcome, error) {
			return aiusage.UseCodexReset(ctx, usageEnv)
		},
		DetectSource: func(tool aiusage.Tool) aiusage.QuotaSource {
			return aiusage.DetectQuotaSource(tool, usageEnv)
		},
		SaveSecret: keyStore.Set,
		// Rakko signs in its own Claude Code; Claude Code keeps, refreshes
		// and revokes the credentials, this app only starts the process.
		LoginClaude: func(ctx context.Context) error {
			return aiusage.ClaudeAuthLogin(ctx, usageEnv)
		},
		Pace: aiusage.Pace,
		// Claude Code's own logs tell whether an allowance moved at all;
		// the /usage read runs only when it did.
		ClaudeUsedSince: func(t time.Time) bool {
			return aiusage.ClaudeUsedSince(usageEnv.ClaudeConfigDir, usageEnv.Home, t)
		},
		LoadLast: func() []aiusage.Quota { return aiusage.LoadLastQuotas(a.dataDir) },
		SaveLast: func(q aiusage.Quota) { _ = aiusage.SaveLastQuota(a.dataDir, q) },
		// A fresh scanner per refresh; every supported local reader is on.
		// The incremental cache in usage-cache keeps rebuilds cheap.
		NewScanner: func() appusage.Scanner {
			if usageEnv.Home == "" {
				return nil
			}
			return aiusage.NewScanner(usageEnv.Home, filepath.Join(a.dataDir, "usage-cache"))
		},
		Now: time.Now,
	}
	a.usage = appusage.NewWithSeams(a, deps, usageSeams(a.seam()))
	a.registerPage(newUsagePage(a.usage))
	a.modules = append(a.modules, usageModule{host: a})

	// 每周简报：应用时长须用户在本页明确开启才采样；AI 部分只读本机
	// 日志；Rakko 完成事件由各成功回调计数。历史与设置分文件，读取失败
	// 时保留原文件并只在页内提示。
	weeklyStore, weeklyErr := weekly.Open(a.dataDir)
	wdeps := apptools.WeeklyDeps{
		Now:           time.Now,
		FrontApp:      platform.FrontmostApp,
		IdleSeconds:   platform.IdleSeconds,
		SessionActive: platform.SessionActive,
		DisplayAsleep: platform.MainDisplayAsleep,
		NewScanner: func() apptools.Scanner {
			if usageEnv.Home == "" {
				return nil
			}
			return aiusage.NewScanner(usageEnv.Home, filepath.Join(a.dataDir, "usage-cache"))
		},
		GoWork: a.seam().GoWork,
		OnMain: a.seam().RunOnMain,
	}
	a.weekly = apptools.NewWeekly(a, wdeps, weeklyStore, weeklyErr)
	a.registerPage(newWeeklyPage(a.weekly))
	a.modules = append(a.modules, weeklyModule{a.weekly})
	_, a.dragSerial = platform.DragState()
	// The first-launch guide registers before the panel can open: a fresh
	// install's flag is on already, and the page stays until finish/skip.
	if a.prefsFeature().OnboardingPending() {
		a.registerPage(newOnboardingPage(a.prefsFeature().EnsureOnboarding()))
	}
	mygo.Screen.OnDisplaysChanged(a.displaysChanged)
	if a.store != nil {
		if merr := a.store.MigrationError(); merr != nil {
			a.notice(a.appLoc().StartupBackupFailed(merr.Error()))
		}
	}
	// A Windows install rests as the hidden simulated notch (the capsule
	// only appears when the pointer reaches the top edge), so a first
	// launch would leave the desktop blank and look like nothing started:
	// open the panel on the guide, which is what a new install owes the
	// user. The notch shell on macOS is already on screen with the menu
	// bar, so that platform keeps its quiet first launch.
	if appprefs.StartupShowsPanel(show, l10n.ForWindows, a.prefsFeature().Guide() != nil) {
		a.show(false)
	} else {
		// Keep the same top-anchored transparent strip when idle or peeking;
		// only its drawing and mouse pass-through change on hover.
		a.place(a.seam().CursorPoint())
		a.syncMousePassThrough()
		a.win.ShowInactive()
	}
	// Platform work that finishes after its call returned reports failures to
	// the same notice the call's own error would use.
	platform.InstallErrorNotice(a.report)
	a.trayFeature().InstallServices()
	a.pinRestore()
	// The desktop otter comes out after the pins: it stands among them on
	// the same floating level, outside the dock's and the panel's zones.
	a.companionFeature().Start()
	if a.usage != nil {
		a.usage.StartAgentNotify()
		a.usage.StartApproval()
	}
	a.startMonitoring()
	log.Print("Rakko ready")
}

func (a *rakko) displaysChanged() {
	// 常驻窗口按显示设置重新定位（跟随时按光标，固定时落在指定屏或回主屏）。
	a.place(a.seam().CursorPoint())
	a.refreshDisplayOptions(a.appLoc())
	if a.prefsFeature().Page() == appprefs.PageNotch {
		a.repaintPrefs()
	}
	a.wakeMonitor()
	// 拔掉显示器的固定项回主显示器同一边。
	a.pinDisplaysChanged()
	// 桌宠所在的显示器拔掉了就回主显示器。
	a.companionFeature().DisplaysChanged()
}

// newOverlayWindow creates one transparent, frameless, non-activating
// always-on-top panel shared by the rakko's floating overlays. Callers apply
// their own platform.Configure*Window policy and window-specific hooks.
func newOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func(*ui.Context)) *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: title, Width: frame.Width, Height: frame.Height,
		X: frame.X, Y: frame.Y, Opacity: opacity,
		Hidden: true, Frameless: true, Transparent: true, DisableShadow: true,
		AlwaysOnTop: true, SkipTaskbar: true, Panel: true,
		DisableMove: disableMoveOverlay, DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(view),
	})
	if w == nil {
		return nil
	}
	w.SetVisibleOnAllWorkspaces(true)
	return w
}

// newNotchWindow creates the persistent notch window: one transparent,
// frameless, non-activating panel that the three states redraw. The smoke
// test builds the same window, so the ⌃⌥V focus behaviour is checked
// against what production shows.
func (a *rakko) newNotchWindow() {
	a.win = newOverlayWindow(AppName, mygo.Rectangle{Width: sheetW, Height: sheetH}, 0, a.view)
	a.winH = a.win.NativeHandle()
	platform.ConfigureNotchWindow(a.winH)
	a.nativeNotchGlass = platform.NotchGlassAvailable()
	// The panel is topmost, and a system popup menu opened from it is not:
	// lift the menus this process shows into the topmost band, so one opened
	// over the panel is not painted over. The watch needs the window's own
	// handle (no-op on macOS).
	platform.WatchOwnMenus(a.winH)
	// The gate belongs to the window, not to a placement: an app that
	// starts with the panel open never places, and a test rakko must watch
	// the pointer as production does.
	a.watchPointer()
	a.win.OnMove(a.windowGeometryChanged)
	a.win.OnResize(a.windowGeometryChanged)
	logWindowDiagnostics(a.winH)
}

// trayMenu is rebuilt on every right-click so it reflects the current
// system-permission state, which the user changes in System Settings, and
// the current settings.
func (a *rakko) trayMenu() *mygo.Menu {
	l := a.appLoc()
	items := []*mygo.MenuItem{
		{Label: l.TrayShowShelf(), Click: func(*mygo.MenuItem, *mygo.Window) { a.toggle() }},
	}
	if it := a.prefsFeature().PermissionMenuItem(); it != nil {
		items = append(items, it)
	}
	items = append(items,
		&mygo.MenuItem{Label: l.TrayRetention(), Type: mygo.MenuItemSubmenu, Submenu: a.retentionMenu()},
		&mygo.MenuItem{Label: l.TrayClipboard(), Type: mygo.MenuItemSubmenu, Submenu: a.clipboardMenu()},
	)
	if it := a.petMenuItem(); it != nil {
		items = append(items, it)
	}
	items = append(items,
		&mygo.MenuItem{Label: l.AwakeTitle(), Type: mygo.MenuItemSubmenu, Submenu: a.awakeMenu()},
		&mygo.MenuItem{Label: l.ItemScreenshot(), Click: func(*mygo.MenuItem, *mygo.Window) { a.startScreenshot() }},
		&mygo.MenuItem{Label: l.ItemCaptureText(), Click: func(*mygo.MenuItem, *mygo.Window) { a.startScreenOCR() }},
		mygo.Separator(),
		&mygo.MenuItem{Label: l.TraySettings(), Click: func(*mygo.MenuItem, *mygo.Window) { a.prefsFeature().OpenSettings() }},
	)
	if it := a.updateFeature().Menu(); it != nil {
		items = append(items, it)
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: l.TrayQuit(), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	)
	return mygo.NewMenu(items)
}

// petMenuItem offers 放出海獭 while the otter is stowed — the way back when
// it was sent into the notch and the Settings window is not open. It is
// absent from a build without the artwork, which shows no otter at all.
func (a *rakko) petMenuItem() *mygo.MenuItem {
	l := a.appLoc()
	if a.companionFeature().ArtAvailable() == false || a.settings.Pet.Shown {
		return nil
	}
	return &mygo.MenuItem{Label: l.TrayShowPet(), Disabled: a.settingsBroken,
		Click: func(*mygo.MenuItem, *mygo.Window) { a.companionFeature().SetShown(true) }}
}

// retentionMenu offers the retention periods. It is disabled while
// settings.json could not be read, so a broken file is never overwritten.
func (a *rakko) retentionMenu() []*mygo.MenuItem {
	l := a.appLoc()
	choice := func(label string, days int) *mygo.MenuItem {
		current := a.settings.RetentionDays
		if current < 0 {
			current = 0
		}
		return &mygo.MenuItem{
			Label: label, Type: mygo.MenuItemRadio, Checked: current == days, Disabled: a.settingsBroken,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setRetention(days) },
		}
	}
	items := []*mygo.MenuItem{choice(l.RetentionNever(), 0)}
	for _, d := range settings.RetentionChoices {
		items = append(items, choice(l.RetentionDays(d), d))
	}
	return items
}

// setRetention saves the new period and applies it at once.
func (a *rakko) setRetention(days int) {
	if a.settings.RetentionDays == days {
		return
	}
	next := a.settings
	next.RetentionDays = days
	if !a.applySettings(next) {
		return
	}
	a.removeExpired(time.Now())
}

// clipboardMenu offers the retained text limits. A broken settings file locks
// these choices, but never disables the clipboard recorder itself.
func (a *rakko) clipboardMenu() []*mygo.MenuItem {
	l := a.appLoc()
	var items []*mygo.MenuItem
	limit := a.settings.ClipboardLimit
	if limit < 1 {
		limit = settings.Default().ClipboardLimit
	}
	for _, n := range settings.ClipboardLimits {
		items = append(items, &mygo.MenuItem{
			Label: l.ClipMenuKeep(n), Type: mygo.MenuItemRadio, Checked: limit == n,
			Disabled: a.settingsBroken || !a.settings.ClipboardOn(),
			Click:    func(*mygo.MenuItem, *mygo.Window) { a.setClipboardLimit(n) },
		})
	}
	return items
}
