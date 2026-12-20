//go:build darwin

package prefs

// The one list of system permissions Rakko needs and the one entry point
// that walks the user through granting them. The tray menu, the Settings
// window's 系统权限 group and the guided flow all read SystemPermissions;
// none of them duplicates a title, an order or a probe.
//
// Nothing here changes a permission by itself: the enabled probes are
// read-only (a TCC.db open for Full Disk Access, AXIsProcessTrusted,
// CGPreflightScreenCaptureAccess), and only the user-initiated request
// functions open System Settings, reveal the app in Finder or reach the
// existing paths that clear a stale ad-hoc record while the grant is
// absent.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
	"rakko/locales"
)

const (
	FullDiskPermissionID      = "fulldisk"
	AccessibilityPermissionID = "accessibility"
	ScreenCapturePermissionID = "screencapture"

	// permissionPollInterval is how often the flow re-reads the current
	// item's probe (Full Disk Access, Accessibility) while the user is in
	// System Settings.
	permissionPollInterval = time.Second
	// permissionScreenHandoff is how long the screen-recording step keeps
	// its 「第 n 项」 caption before it turns into 「还差最后一步」. The
	// request opens the pane first; the pause lets the user see which step
	// they are on while the pane comes forward.
	permissionScreenHandoff = 1500 * time.Millisecond
)

// SystemPermissions is the single source of the list, in the order the
// guided flow walks it: Full Disk Access first, because it is the one the
// user notices (every drag out of Downloads/Desktop/Documents asks until it
// is on). It says the source language; SystemPermissionSet says it in the
// language a window or a menu shows.
func (f *Feature) SystemPermissions() []SystemPermission {
	return f.SystemPermissionSet(locales.In(""))
}

// SystemPermissionSet is the one list said in the language of l.
func (f *Feature) SystemPermissionSet(l locales.Messages) []SystemPermission {
	return []SystemPermission{
		{
			ID:     FullDiskPermissionID,
			Title:  l.PermFullDiskTitle(),
			Short:  l.PermFullDiskShort(),
			Gloss:  l.PermFullDiskGloss(),
			Detail: l.PermFullDiskDetail(),
			L:      l,
			Enabled: func() bool {
				return f.seams.FullDiskProbe()
			},
			Request: func() bool {
				return f.seams.FullDiskRequest()
			},
		},
		{
			ID:     AccessibilityPermissionID,
			Title:  l.PermAccessibilityTitle(),
			Short:  l.PermAccessibilityShort(),
			Gloss:  l.PermAccessibilityGloss(),
			Detail: l.PermAccessibilityDetail(),
			L:      l,
			Enabled: func() bool {
				return f.seams.AccessibilityProbe()
			},
			Request: func() bool {
				return f.seams.AccessibilityRequest()
			},
		},
		{
			ID:     ScreenCapturePermissionID,
			Title:  l.PermScreenTitle(),
			Short:  l.PermScreenShort(),
			Gloss:  l.PermScreenGloss(),
			Detail: l.PermScreenDetail(),
			L:      l,
			Enabled: func() bool {
				return f.seams.ScreenCaptureProbe()
			},
			Request: func() bool {
				return f.seams.ScreenCaptureRequest()
			},
		},
	}
}

func (f *Feature) PermissionByID(id string) (SystemPermission, bool) {
	return PermissionIn(f.SystemPermissions(), id)
}

// permissionIn finds the item of list that has id.
func PermissionIn(list []SystemPermission, id string) (SystemPermission, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return SystemPermission{}, false
}

func (f *Feature) missingSystemPermissions() []SystemPermission {
	return missingPermissions(f.SystemPermissions())
}

// missingPermissions filters list to the permissions the system has not
// granted.
func missingPermissions(list []SystemPermission) []SystemPermission {
	var missing []SystemPermission
	for _, p := range list {
		if !p.Enabled() {
			missing = append(missing, p)
		}
	}
	return missing
}

// permissionShortNames joins the given permissions' short names the way a
// sentence in their language lists them: 完整磁盘访问、辅助功能、屏幕录制,
// or Full Disk Access, Accessibility, Screen Recording.
func permissionShortNames(ps []SystemPermission) string {
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = p.Short
	}
	l := locales.In("")
	if len(ps) > 0 {
		l = ps[0].L
	}
	return strings.Join(names, l.PermListSeparator())
}

// PermissionMenuItem is the tray item that replaces the old single
// permission entry. It counts what is missing at menu-build time, because
// the menu is rebuilt on every right-click.
func (f *Feature) PermissionMenuItem() *mygo.MenuItem {
	l := f.host.Loc()
	missing := f.missingSystemPermissions()
	if len(missing) == 0 {
		return &mygo.MenuItem{Label: l.PermMenuAllOn(), Disabled: true}
	}
	return &mygo.MenuItem{
		Label: l.PermMenuMissing(len(missing)),
		Click: func(*mygo.MenuItem, *mygo.Window) { f.ShowPermissions() },
	}
}

// ShowPermissions opens (or focuses) the Settings window and immediately
// starts the guided flow.
func (f *Feature) ShowPermissions() {
	f.seams.OpenSettings()
	// The guided walk lives on its own page: switching first means the
	// flow's captions are visible on an already-open window too.
	f.SetPage(PagePermissions)
	f.StartPermissionFlow()
}

// StopPermissionFlow ends the walk and leaves no timer behind. Closing the
// Settings window calls it too.
func (f *Feature) StopPermissionFlow() {
	if f.perm.timer != nil {
		f.perm.timer.Stop()
		f.perm.timer = nil
	}
	f.perm = permissionFlow{}
}

// StartPermissionFlow begins (or restarts) the walk over the permissions
// that are missing right now. Already-granted permissions are skipped by
// beginPermissionStep and never requested, so their TCC record is never
// cleared.
func (f *Feature) StartPermissionFlow() {
	missing := f.missingSystemPermissions()
	ids := make([]string, len(missing))
	for i, p := range missing {
		ids[i] = p.ID
	}
	f.StartPermissionWalk(ids)
}

// StartPermissionWalk runs the same guided flow over caller-chosen ids: the
// guide's permission rows grant one at a time, each click walking just the
// row that was clicked. An id already granted skips itself in
// beginPermissionStep, like the settings walk's own missing list.
func (f *Feature) StartPermissionWalk(ids []string) {
	f.StopPermissionFlow()
	if len(ids) == 0 {
		f.repaint()
		return
	}
	f.perm = permissionFlow{stage: PermissionWaiting, ids: ids}
	f.repaint()
	f.beginPermissionStep()
}

func (f *Feature) permissionFlowCurrent() (SystemPermission, bool) {
	if f.perm.step < 0 || f.perm.step >= len(f.perm.ids) {
		return SystemPermission{}, false
	}
	return f.PermissionByID(f.perm.ids[f.perm.step])
}

// beginPermissionStep skips everything already granted, then issues the
// current item's request and arms its wait.
func (f *Feature) beginPermissionStep() {
	for f.perm.step < len(f.perm.ids) {
		p, ok := f.permissionFlowCurrent()
		if !ok {
			f.perm.step++
			continue
		}
		if p.Enabled() {
			f.perm.step++
			continue
		}
		p.Request()
		f.repaint()
		if p.ID == ScreenCapturePermissionID {
			f.armPermissionTimer(permissionScreenHandoff)
		} else {
			f.armPermissionTimer(permissionPollInterval)
		}
		return
	}
	// Nothing left: the flow ends in the ordinary all-granted state, or on
	// the relaunch stage when a Full Disk Access grant landed during it.
	if f.perm.relaunch {
		f.perm.stage = PermissionRelaunch
		f.repaint()
		return
	}
	f.StopPermissionFlow()
	f.repaint()
}

func (f *Feature) armPermissionTimer(d time.Duration) {
	if f.perm.timer != nil {
		f.perm.timer.Stop()
	}
	f.perm.timer = f.seams.AfterFunc(d, func() {
		f.seams.RunOnMain(func() { f.permissionTimerFired() })
	})
}

// permissionTimerFired advances the walk on the UI thread. A callback that
// lands after 停止 or after the window closed finds the flow idle and does
// nothing.
func (f *Feature) permissionTimerFired() {
	f.perm.timer = nil
	if f.PermissionStage() != PermissionWaiting {
		return
	}
	p, ok := f.permissionFlowCurrent()
	if !ok {
		f.StopPermissionFlow()
		f.repaint()
		return
	}
	if p.ID == ScreenCapturePermissionID {
		// The request opened the pane; the grant itself is invisible to this
		// process's cached preflight, so the walk ends here either way.
		f.perm.stage = PermissionRelaunch
		f.repaint()
		return
	}
	if !p.Enabled() {
		f.armPermissionTimer(permissionPollInterval)
		return
	}
	if p.ID == FullDiskPermissionID {
		// The grant is live for new opens, but this process may keep its
		// old answer for file access; the walk goes on and ends on the
		// relaunch stage.
		f.perm.relaunch = true
	}
	f.perm.step++
	f.beginPermissionStep()
}

// relaunchPlanFor builds a detached /bin/sh wait-then-launch: the new
// process starts only after pid exits, so the single-instance flock is free
// and the user never sees the 「Rakko 已在运行」 dialog. Inside an app
// bundle the launch goes through LaunchServices (`open -n`), which is what
// gives the restarted process the app's registered identity and TCC
// responsibility — the screen-recording grant this relaunch exists for
// would not follow an exec of Contents/MacOS. Outside a bundle (go test, a
// development run) the executable is started directly. The original
// arguments are preserved, including --data-dir.
func RelaunchPlanFor(exe string, args []string, pid int) RelaunchPlan {
	if bundle, ok := platform.AppBundleForExecutable(exe); ok {
		return RelaunchPlanForBundle(bundle, args, pid)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "while kill -0 %d 2>/dev/null; do sleep 0.1; done; sleep 0.3; ", pid)
	b.WriteString("exec ")
	b.WriteString(shellQuote(exe))
	for _, arg := range args {
		b.WriteByte(' ')
		b.WriteString(shellQuote(arg))
	}
	return RelaunchPlan{Exec: "/bin/sh", Args: []string{"-c", b.String()}}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// RelaunchRakko restarts Rakko with the same arguments so the cached
// screen-recording preflight and the process's Full Disk Access answer are
// re-read. It starts the waiter first and quits only once that succeeded; a
// failure stays visible in the window.
func (f *Feature) RelaunchRakko() {
	exe, err := f.seams.RelaunchExecutable()
	if err != nil {
		f.host.Report(err)
		return
	}
	plan := RelaunchPlanFor(exe, os.Args[1:], os.Getpid())
	if err := f.seams.RelaunchStart(plan); err != nil {
		f.host.Report(err)
		return
	}
	f.StopPermissionFlow()
	f.seams.RelaunchQuit()
}

// permissionCaption is the row's caption: what is left, or which step of the
// walk the user is on. Pure apart from the flow's own state. permissions
// carries the names in the language of l, so a name said here follows the
// window rather than the source language.
func (f *Feature) permissionCaption(l locales.Messages, permissions, missing []SystemPermission) string {
	switch f.PermissionStage() {
	case PermissionWaiting:
		if f.perm.step < 0 || f.perm.step >= len(f.perm.ids) {
			break
		}
		return l.PermStep(f.perm.step+1, len(f.perm.ids))
	case PermissionRelaunch:
		return l.PermRelaunchStep()
	}
	if len(missing) == 0 {
		return l.PermAllGranted(len(permissions), len(permissions))
	}
	return l.PermMissing(len(missing), permissionShortNames(missing))
}

// settingsPermissionSwitch is the group's one row: the title and the state
// caption on the left, one switch on the right. The switch is on only when
// every permission is granted; while the walk waits it shows on, because the
// walk is what is running, and a quiet 停止 sits next to it. The relaunch
// stage replaces the switch with the accent button: nothing is left to
// switch until the app has restarted.
func (f *Feature) settingsPermissionSwitch(permissions, missing []SystemPermission) {
	l := l10n.Loc()
	title := l.PermTitle()
	caption := ""
	switch {
	case f.PermissionStage() != PermissionIdle:
		caption = f.permissionCaption(l, permissions, missing)
	case len(missing) > 0:
		caption = l.PermMissing(len(missing), permissionShortNames(missing))
	}
	if f.perm.stage == PermissionRelaunch {
		ui.Row().Key("perm-row").Style(style.Align(style.Center), style.Gap(14), style.MinHeight(settingsui.RowMinHeight), style.Padding(settingsui.RowPadY, settingsui.RowPadX), style.Width(style.Fill)).Children(func() {
			permissionRowLabel(title, caption)
			settingsAccentButton("relaunch", l.PermRelaunchButton(), func() { f.RelaunchRakko() })
		})
		return
	}
	on := len(missing) == 0 || f.perm.stage == PermissionWaiting
	onSig := ui.NewSignal(on)
	row := ui.ToggleBase(onSig).Key("toggle-permissions").Style(
		style.Width(style.Fill), style.Align(style.Center), style.Gap(14), style.MinHeight(settingsui.RowMinHeight),
		style.Padding(settingsui.RowPadY, settingsui.RowPadX), style.Hover(style.Background(theme.SettingsRowHover)),
	).Label(title)
	var sw ui.Element
	row.Children(func() {
		permissionRowLabel(title, caption)
		ui.Row().Key("perm-ctl").Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			if f.perm.stage == PermissionWaiting {
				settingsQuietButton("stop", l.PermStop(), func() {
					f.StopPermissionFlow()
					f.repaint()
				})
			}
			sw = Switch(onSig, title)
		})
	})
	row.OnChange(func() { f.applyPermissionSwitch(onSig.Peek()) })
	sw.OnChange(func() { f.applyPermissionSwitch(onSig.Peek()) })
}

// permissionRowLabel is the switch row's left column.
func permissionRowLabel(title, caption string) {
	ui.Column().Key("perm-k").Style(style.Gap(1), style.Grow(1), style.MinWidth(0)).Children(func() {
		settingsui.Label(title, 13, 400).Style(style.TextColor(theme.Ink))
		if caption != "" {
			settingsui.Text(caption, 11.5).Style(style.TextColor(theme.SettingsInkMuted))
		}
	})
}

// applyPermissionSwitch is what the one switch does. On starts the walk over
// whatever is missing. Off while the walk waits stops it. Off when everything
// is granted cannot revoke anything — macOS gives no app that power — so it
// opens 隐私与安全性 and the row's probe keeps the switch on.
func (f *Feature) applyPermissionSwitch(on bool) {
	switch {
	case on:
		f.StartPermissionFlow()
	case f.perm.stage == PermissionWaiting:
		f.StopPermissionFlow()
		f.repaint()
	default:
		f.seams.OpenPrivacyPane()
		f.repaint()
	}
}

// settingsAccentButton is the compact accent button used by the relaunch step.
func settingsAccentButton(key, label string, fn func()) {
	b := ui.ButtonBase().Key("perm-"+key).Style(
		style.Height(26), style.Radius(7), style.Padding(0, 12, 0, 12), style.Background(theme.Accent),
		style.Hover(style.Background(theme.AccentHover)), style.Pressed(style.Background(theme.AccentPressed)),
		style.Align(style.Center), style.Justify(style.Center),
	).Label(label)
	b.Children(func() {
		settingsui.Text(label, 12).Style(style.SingleLine(true), style.FontWeight(style.Weight(700)), style.TextColor(style.RGB(255, 255, 255)))
	})
	b.OnClick(func() {
		fn()
	})
}

// settingsQuietButton is the secondary button used by 停止.
func settingsQuietButton(key, label string, fn func()) {
	b := ui.ButtonBase().Key("perm-"+key).Style(
		style.Height(26), style.Radius(7), style.Padding(0, 12, 0, 12), style.Background(theme.SettingsControl),
		style.Hover(style.Background(theme.SettingsControlHover)), style.Align(style.Center), style.Justify(style.Center),
	).Label(label)
	b.Children(func() {
		settingsui.Text(label, 12).Style(style.SingleLine(true), style.TextColor(theme.Ink))
	})
	b.OnClick(func() {
		fn()
	})
}

// SystemPermissions is the list in the source language, for tests and
// callers that only need the titles and order.
func SystemPermissions() []SystemPermission {
	f := &Feature{seams: DefaultSeams()}
	return f.SystemPermissionSet(locales.In(""))
}

// PermissionByID finds an item of SystemPermissions.
func PermissionByID(id string) (SystemPermission, bool) { return PermissionIn(SystemPermissions(), id) }

// PermissionRelaunchGranted reports a Full Disk Access grant that landed
// during the walk.
func (f *Feature) PermissionRelaunchGranted() bool { return f.perm.relaunch }
