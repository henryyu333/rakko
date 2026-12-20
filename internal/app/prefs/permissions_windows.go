//go:build windows

package prefs

// The permission entry on Windows. Windows has no per-app grants like Full
// Disk Access or Screen Recording, so the list is empty and every surface
// that could show it (the guide's step, the Settings page, the tray item,
// the sidebar footer) is absent rather than shown empty.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

// SystemPermissions lists every permission the app needs: none.
func (f *Feature) SystemPermissions() []SystemPermission { return nil }

// SystemPermissionSet is the list in the language of l.
func (f *Feature) SystemPermissionSet(l locales.Messages) []SystemPermission { return nil }

func (f *Feature) PermissionByID(id string) (SystemPermission, bool) {
	return SystemPermission{}, false
}

func (f *Feature) missingSystemPermissions() []SystemPermission { return nil }

func missingPermissions(list []SystemPermission) []SystemPermission { return nil }

// PermissionMenuItem is the tray item: absent on Windows.
func (f *Feature) PermissionMenuItem() *mygo.MenuItem { return nil }

// ShowPermissions opens Settings, where the page does not exist; the call
// is kept for the shared gesture path.
func (f *Feature) ShowPermissions() { f.seams.OpenSettings() }

// StopPermissionFlow ends the walk; there is never one to end.
func (f *Feature) StopPermissionFlow() { f.perm = permissionFlow{} }

// StartPermissionFlow does nothing: Windows has no grants.
func (f *Feature) StartPermissionFlow() { f.StopPermissionFlow() }

// StartPermissionWalk does nothing: Windows has no grants.
func (f *Feature) StartPermissionWalk(ids []string) { f.StopPermissionFlow() }

// settingsPermissionSwitch paints the group's switch; unreachable while
// the page is hidden.
func (f *Feature) settingsPermissionSwitch(c *ui.Context, permissions, missing []SystemPermission) {
}

// applyPermissionSwitch is the one switch's action.
func (f *Feature) applyPermissionSwitch(on bool) {}

// RelaunchRakko restarts the app after a grant. There are no grants to
// wait for on Windows.
func (f *Feature) RelaunchRakko() {}

// SystemPermissions lists every permission: none on Windows.
func SystemPermissions() []SystemPermission { return nil }

// PermissionByID never finds an item on Windows.
func PermissionByID(id string) (SystemPermission, bool) { return SystemPermission{}, false }

// PermissionRelaunchGranted is always false on Windows.
func (f *Feature) PermissionRelaunchGranted() bool { return false }
