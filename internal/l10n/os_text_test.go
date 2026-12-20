package l10n

import "testing"

// OSText is the seam every view uses to pick its wording: macOS keeps the
// original strings and Windows reads the Win keys of the same catalog.
func TestOSWordingFollowsThePlatform(t *testing.T) {
	mac, win := "在 Finder 中显示", "在文件资源管理器中显示"
	if got := OSTextFor(false, mac, win); got != mac {
		t.Errorf("macOS wording = %q, want %q", got, mac)
	}
	if got := OSTextFor(true, mac, win); got != win {
		t.Errorf("Windows wording = %q, want %q", got, win)
	}
}
