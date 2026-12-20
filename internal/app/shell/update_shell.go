package shell

// The update feature's shell-side glue: the lazily created feature, its
// seams, the Settings repaint and the panel pill it shares, and the few
// shell facts its Host contract reads.

import (
	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	appupdate "rakko/internal/app/update"
	"rakko/internal/l10n"
	"rakko/internal/platform"
)

// updateFeature is the update state machine, its window and its menu and
// panel wording, created on first use.
func (a *rakko) updateFeature() *appupdate.Feature {
	if a.updateF == nil {
		seams := a.seam().UpdateSeams()
		seams.AppVersion = func() string { return appprefs.VersionWith(a.seam().AppVersion) }
		seams.AppIcon = bundleIcon
		seams.OpenExternal = a.seam().OpenExternal
		a.updateF = appupdate.NewWithSeams(a, seams)
	}
	return a.updateF
}

// RepaintPrefs repaints the Settings window, if it is open.
func (a *rakko) RepaintPrefs() { a.repaintPrefs() }

// ActivateSelf brings the app forward before a window focuses.
func (a *rakko) ActivateSelf() { platform.ActivateSelf() }

// FocusPrefs focuses the open Settings window and reports whether it
// exists: the update window's keyboard goes back there first.
func (a *rakko) FocusPrefs() bool {
	w := a.prefsWindow()
	if w == nil {
		return false
	}
	platform.ActivateSelf()
	w.Focus()
	return true
}

// ReleaseKeyboard gives the keyboard back by the Settings window's rules.
func (a *rakko) ReleaseKeyboard() { a.prefsFeature().ReleaseKeyboard() }

// RecordingShortcut is true while the Settings shortcut recorder owns the
// keyboard.
func (a *rakko) RecordingShortcut() bool {
	return a.prefsFeature().Recording() != appprefs.ShortcutNone
}

// PermissionBusy is true while the permission walk is on screen.
func (a *rakko) PermissionBusy() bool { return a.prefsFeature().PermissionBusy() }

// RenameOpen is true while the 重新命名 window is open.
func (a *rakko) RenameOpen() bool { return a.fileops != nil && a.fileops.RenameOpen() }

// updatePill is the persistent update notice, a bottom pill in the panel;
// installing and restarting stay user-chosen buttons.
func (a *rakko) updatePill(c *ui.Context, note string) {
	f := a.updateFeature()
	p := ui.Row(c.Key("pill-update")).Height(30).Padding(0, 8, 0, 14).Radius(15).
		AlignItems(ui.Center).Gap(8).Background(fill2)
	l := l10n.Loc(c)
	p.Children(func() {
		panelLabel(c, nil, note, 11, 0).TextColor(ink)
		switch {
		case f.Installed():
			if ui.Button(c, l.PanelRestart()).Label(l.PanelRestartLabel()).Clicked() {
				a.seam().RelaunchApp()
			}
		default:
			if v := f.OfferVersion(); v != "" && !f.Installing() {
				if ui.Button(c, l.PanelInstallUpdate(v)).Label(l.PanelInstallUpdate(v)).Clicked() {
					f.Install()
				}
			}
		}
	})
}
