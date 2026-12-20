package tray

// The menu-bar item itself: its icon, tooltip, click and right-click menu.
// The shell builds the menu (it gathers every feature's entries); the tray
// owns the native item and keeps its wording current.

import (
	"github.com/egoist/mygo"

	"rakko/internal/l10n"
	"rakko/locales"
)

// Install creates the menu-bar item. A build without the icon file falls
// back to the app's name as its title, which keeps the item clickable.
func (f *Feature) Install() error {
	opts := mygo.TrayOptions{IconIsTemplate: true, ToolTip: l10n.OSText(f.host.Loc().AppTrayTooltip(), f.host.Loc().AppTrayTooltipWin())}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		opts.Icon = trayIcon(dir)
	}
	if len(opts.Icon) == 0 {
		opts.Title = f.host.ProductName()
	}
	t, err := mygo.NewTray(opts)
	if err != nil {
		return err
	}
	f.tray = t
	t.OnClick(f.host.TogglePanel)
	t.OnRightClick(func() { f.PopupMenu(f.host.TrayMenu) })
	return nil
}

// PopupMenu shows the menu-bar item's menu, built fresh on every open so it
// reflects the current permissions and settings.
func (f *Feature) PopupMenu(build func() *mygo.Menu) {
	if f.tray == nil {
		return
	}
	f.tray.SetMenu(build())
	defer f.tray.SetMenu(nil)
	f.tray.PopUpMenu()
}

// DestroyTray removes the menu-bar item at shutdown.
func (f *Feature) DestroyTray() {
	if f.tray != nil {
		f.tray.Destroy()
	}
}

// Retitle says the language the native surfaces now use: the menu-bar
// tooltip and the basket's window title.
func (f *Feature) Retitle(l locales.Messages) {
	if f.tray != nil {
		f.tray.SetToolTip(l10n.OSText(l.AppTrayTooltip(), l.AppTrayTooltipWin()))
	}
	if f.basket.win != nil {
		f.basket.win.SetTitle(l.WindowBasket())
	}
}
