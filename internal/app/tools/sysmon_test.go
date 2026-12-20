package tools

import (
	"strings"
	"testing"

	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/locales"
)

// The chart's axis label follows the sampling interval.
func TestSysMonAxisLabelFollowsInterval(t *testing.T) {
	s := settings.Default()
	s.SysMon.IntervalSec = 1
	if got := SysMonWindowSeconds(s); got != 60 {
		t.Fatalf("1 s interval axis = %ds, want 60", got)
	}
	s.SysMon.IntervalSec = 2
	if got := SysMonWindowSeconds(s); got != 120 {
		t.Fatalf("2 s interval axis = %ds, want 120", got)
	}
}

// TestSysMonDiskWingUsesDiskReadiness: a failed memory read must not blank
// the disk wing; only DiskReady says whether the disk percentage is known.
func TestSysMonDiskWingUsesDiskReadiness(t *testing.T) {
	m := &SysMon{}
	l := locales.In("zh-Hans")
	snap := sysmon.Snapshot{MemReady: false, DiskReady: true, DiskPercent: 42}
	txt, _ := m.wingText(settings.SysMonWingDisk, snap, l)
	if !strings.Contains(txt, "42") || strings.Contains(txt, "--") {
		t.Fatalf("disk wing with MemReady=false DiskReady=true = %q, want the disk percentage", txt)
	}
	snap.MemReady, snap.DiskReady = true, false
	if txt, _ := m.wingText(settings.SysMonWingDisk, snap, l); !strings.Contains(txt, "--") {
		t.Fatalf("disk wing with MemReady=true DiskReady=false = %q, want --", txt)
	}
}
