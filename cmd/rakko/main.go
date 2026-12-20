package main

import (
	"errors"
	"flag"
	"log"
	"os"

	"github.com/egoist/mygo"

	"rakko/internal/agentnotify"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/app/shell"
	"rakko/internal/l10n"
	"rakko/internal/netproxy"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

const appName = shell.AppName

// appVersion is the running bundle's version, with the one version rule the
// rest of the app uses (prefs.VersionWith).
func appVersion() string { return appprefs.VersionWith(mygo.App.Version) }

func main() {
	// SIGUSR1 / the diagnostics event is armed first: the default signal
	// action kills the process, and a launch that never becomes ready is
	// exactly the one whose report is wanted.
	shell.ArmDiagnostics()
	// The mygo updater takes no client: it calls http.DefaultClient directly
	// for its manifest and its download. Route that through the same proxy
	// rules as everything else, before any request can be issued and before
	// any goroutine starts (a GUI launch from Finder has no proxy variables,
	// so the system settings decide).
	netproxy.InstallDefaultClient()
	// Update checks read the website's proxy first and GitHub as the
	// fallback; the signature check stays mygo's.
	installUpdateSource()
	// mygo starts this same binary with MYGO_GENERATE set to write the
	// TypeScript client, on every `mygo build` and `mygo dev`. That run must
	// not touch the data directory (it would create an empty one and block
	// the migration of the old one), rename a bundle, or open a store.
	if generatingClient() {
		mygo.App.SetName(appName)
		if err := mygo.App.Run(); err != nil {
			log.Fatal(err)
		}
		return
	}
	// A tool's hook runs this same binary with --agent-hook: it forwards one
	// event and exits before the app touches its data directory, its
	// bundle, or any window.
	if agentnotify.RunHookCLI(os.Args[1:], os.Stdin) {
		return
	}
	// The same binary as a blocking approval client: it asks the running app
	// and prints the tool's decision, also before any window or data work.
	if agentnotify.RunApproveCLI(os.Args[1:], os.Stdin, os.Stdout) {
		return
	}
	// A second launch hands its arguments to the running app and exits. On
	// macOS the lock is always granted: LaunchServices already made the
	// second launch an activation of the first.
	if !requestSingleInstanceLock() {
		return
	}
	// Windows' Explorer entries launch this binary with the selected
	// paths. Consume them after the hand-off — a second launch forwards
	// its raw arguments — and before flag.Parse, which would reject the
	// verb. Other platforms return the command line untouched.
	os.Args = append(os.Args[:1], platform.ConsumeServiceArgs(os.Args[1:])...)
	// A bundle an in-app update left at an old bundle name moves to
	// Rakko.app and reopens from there before anything reads the data
	// directory.
	selfRenameBundle()
	dataDir := flag.String("data-dir", "", "本地数据目录（默认 Library/Application Support/Rakko）")
	show := flag.Bool("show", false, "启动时显示托盘")
	flag.Parse()
	if *dataDir == "" {
		root, err := store.DefaultRoot()
		if err != nil {
			log.Fatal(err)
		}
		// The default directory is this app's; the previous ones are copied
		// over once, newest name first. A --data-dir the
		// user gave is never migrated into.
		if oldRoots, lerr := store.LegacyRoots(); lerr == nil {
			for _, oldRoot := range oldRoots {
				migrated, merr := migrateDataRoot(oldRoot, root)
				switch {
				case errors.Is(merr, errLegacyRootLocked):
					log.Printf("%s: %v", appName, merr)
					lm := shell.StartupLoc(root, oldRoot)
					exitWithDialog(lm.StartupLegacyRunningTitle(),
						l10n.OSText(lm.StartupLegacyRunningDetail(appName, oldRoot, root),
							lm.StartupLegacyRunningDetailWin(appName, oldRoot, root)))
					return
				case merr != nil:
					log.Printf("%s: 数据迁移失败：%v", appName, merr)
					lm := shell.StartupLoc(root, oldRoot)
					exitWithDialog(lm.StartupMigrateFailedTitle(),
						lm.StartupMigrateFailedDetail(oldRoot, root, merr.Error()))
					return
				}
				if migrated {
					log.Printf("%s: 数据已从 %s 迁移到 %s，旧目录保留为备份", appName, oldRoot, root)
					break
				}
			}
		}
		*dataDir = root
	}
	s, err := store.Open(*dataDir)
	if err != nil {
		// 坏掉的 state.json 先给选择框：恢复最近的备份，或把坏文件挪到
		// 一边重新开始；原件永远保留。其余打不开的原因照旧只报错退出。
		if errors.Is(err, store.ErrStateUnreadable) {
			log.Printf("%s: %v", appName, err)
			startupStateRecovery(*dataDir, err)
			return
		}
		// 历史未成功打开时不创建托盘、快捷键或监控，也不改写原件。
		log.Printf("%s: %v", appName, err)
		lm := shell.StartupLoc(*dataDir)
		message := lm.StartupHistoryUnreadable(appName)
		detail := lm.StartupHistoryUnreadableDetail(*dataDir, err.Error())
		switch {
		case errors.Is(err, store.ErrStateNewer):
			// 更新版 Rakko 写的历史：文件没坏，这一版太旧，不给恢复
			// 选择（「重新开始」会让人误以为历史全没了）。
			message = lm.StartupStateNewer(appName)
			detail = lm.StartupStateNewerDetail(appName, *dataDir, err.Error())
		case errors.Is(err, store.ErrLocked):
			message = lm.StartupAlreadyRunning(appName)
			detail = lm.StartupAlreadyRunningDetail(*dataDir)
		}
		exitWithDialog(message, detail)
		return
	}
	if s != nil {
		if merr := s.MigrationError(); merr != nil {
			// 备份失败时存储已停止写入；这里只做启动日志，界面状态在 ready 中显示。
			log.Printf("Rakko: 迁移前备份失败，已停止写入以免覆盖可恢复原件：%v", merr)
		}
	}
	freshInstall := !settings.Exists(*dataDir)
	prefs, perr := settings.Load(*dataDir)
	// A launch that found no settings.json at all owes the first-launch
	// guide; a launch that already owed it (a move or permission relaunch)
	// keeps it. An upgraded install has the file without the flag, and a
	// broken read never claims the install is new — that file is never
	// rewritten behind the user's back.
	prefs.Onboarding.Pending = appprefs.OnboardingOwed(freshInstall, perr, prefs.Onboarding.Pending)
	if freshInstall && prefs.Onboarding.Pending {
		// Write the debt down now: the intro screen saves nothing until the
		// first step change, and a quit on that screen must not lose the
		// guide forever. A failed write is retried by the next launch.
		if err := settings.Save(*dataDir, prefs); err != nil {
			log.Printf("%s: 记录首次启动引导失败：%v", appName, err)
		}
	}
	shell.Run(shell.Options{
		DataDir:                *dataDir,
		Show:                   *show,
		Store:                  s,
		Settings:               prefs,
		SettingsErr:            perr,
		FreshInstall:           freshInstall,
		RegisterSecondInstance: registerSecondInstance,
	})
}

// generatingClient reports whether mygo started this binary to write the
// TypeScript client (MYGO_GENERATE), as mygo build, mygo dev and mygo
// generate do.
func generatingClient() bool {
	return os.Getenv("MYGO_GENERATE") != ""
}

// exitWithDialog shows one error dialog and quits: the startup path that
// cannot open a usable data directory never creates a tray, shortcuts or
// monitors, and never writes to the files it could not read.
func exitWithDialog(message, detail string) {
	mygo.App.SetName(appName)
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(func() {
		go func() {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Type:    mygo.MessageError,
				Title:   appName,
				Message: message,
				Detail:  detail,
			})
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// startupStateRecovery is the way out of an unreadable state.json: a
// dialog offers restoring the newest readable backup, or moving the bad
// file aside and starting over — whichever the user picks, the corrupt
// original is kept, never deleted or overwritten. Dismissing the dialog
// leaves every file as it was and shows the usual unreadable notice. A
// choice made, the recovered directory is relaunched into with the same
// arguments (--data-dir included), and this process ends with the
// dialog's app.
func startupStateRecovery(dir string, why error) {
	lm := shell.StartupLoc(dir)
	backups := store.RecoveryBackups(dir)
	buttons := []string{lm.StartupStateStartOver(), lm.StartupStateQuit()}
	restore := -1 // the restore button's index, -1 when there is no backup to offer
	if len(backups) > 0 {
		restore = 0
		buttons = []string{lm.StartupStateRestoreBackup(), lm.StartupStateStartOver(), lm.StartupStateQuit()}
	}
	startOver := len(buttons) - 2
	// Quit is both the default and the cancel button: Enter, Esc, ⌘. and the
	// close box all leave every file as it was, and the destructive start-over
	// is never what a stray Enter picks. mygo reports a dismissed dialog as the
	// cancel button's index, so the one branch below covers every way out.
	quit := len(buttons) - 1
	mygo.App.SetName(appName)
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.WhenReady(func() {
		go func() {
			res, derr := mygo.Dialog.Message(mygo.MessageOptions{
				Type:               mygo.MessageError,
				Title:              appName,
				Message:            lm.StartupHistoryUnreadable(appName),
				Detail:             lm.StartupStateCorruptDetail(dir, why.Error()),
				Buttons:            buttons,
				DefaultButton:      quit,
				CancelButton:       quit,
				DestructiveButtons: []int{startOver},
			})
			if derr != nil || !(res.Button == startOver || (restore >= 0 && res.Button == restore)) {
				showStartupNotice(lm, dir, why)
				return
			}
			var backup string
			if restore >= 0 && res.Button == restore {
				backup = backups[0]
			}
			if rerr := store.RecoverState(dir, backup); rerr != nil {
				log.Printf("%s: %v", appName, rerr)
				// 恢复失败：原件要么已改回原处，要么停在 .corrupt-* 里；
				// 说明按事实写，不声称「保持原样」。
				detail := lm.StartupStateRecoveryRolledBackDetail(dir, rerr.Error())
				var moved *store.RecoverFailure
				if errors.As(rerr, &moved) && moved.Aside != "" {
					detail = lm.StartupStateRecoveryMovedDetail(dir, moved.Aside, rerr.Error())
				}
				showStartupNoticeDetail(lm, detail)
				return
			}
			// 恢复好的目录要一条干净的启动：同一个可执行文件、同样的
			// 参数（--data-dir 一并保留）重启自己，本次进程随 dialog 的
			// app 一起结束。
			mygo.App.Relaunch()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// showStartupNotice ends a recovery run by saying what stopped the
// launch and that every file stayed as it was, then quits.
func showStartupNotice(lm locales.Messages, dir string, why error) {
	showStartupNoticeDetail(lm, lm.StartupHistoryUnreadableDetail(dir, why.Error()))
}

// showStartupNoticeDetail is showStartupNotice with the words the caller
// built: a failed recovery says where the original is instead.
func showStartupNoticeDetail(lm locales.Messages, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageError,
		Title:   appName,
		Message: lm.StartupHistoryUnreadable(appName),
		Detail:  detail,
	})
	mygo.App.Quit()
}
