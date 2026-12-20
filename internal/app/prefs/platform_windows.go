//go:build windows

package prefs

// permissionsSupported gates the 系统权限 page, its island tab and the
// guide's permission step. Windows has no equivalent grants, so all three
// are absent rather than shown empty.
const permissionsSupported = false
