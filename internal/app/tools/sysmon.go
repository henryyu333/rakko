package tools

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/locales"
)

const sysmonColdDelta = 250 * time.Millisecond

// SysMon owns on-demand system performance sampling. When neither the tools
// page (with a sysmon card), an expanded sysmon desktop pin, nor resting
// sysmon wings are active, NextTick returns zero so the app sleeps with zero
// background wakeups.
//
// Thread safety: all fields except sampler are main-thread only. sampler is
// read/mutated only on the main thread when syncSample is true, or inside the
// single worker goroutine while inFlight is true; completed snapshots and
// cloned histories return to the main thread via dispatch.
type SysMon struct {
	host       Host
	seams      SysMonSeams
	sampler    *sysmon.Sampler
	syncSample bool

	snap       sysmon.Snapshot
	hist       sysmon.History
	lastSample time.Time
	inFlight   bool

	popoverOpen   bool
	wantProcsSoon bool
	focusTab      string // "cpu", "mem", "net"
	procSort      string // "cpu", "mem"
}

// SysMonSeams are the sampler, the battery reading and the main-thread
// hand-off; tests describe a machine without touching IOKit.
type SysMonSeams struct {
	Sampler     func() *sysmon.Sampler
	ReadBattery func() sysmon.BatteryInfo
	Dispatch    func(func())
	Now         func() time.Time
}

func (s SysMonSeams) withDefaults() SysMonSeams {
	if s.Sampler == nil {
		s.Sampler = func() *sysmon.Sampler { return sysmon.NewSampler(sysmon.NewPlatformReader()) }
	}
	if s.ReadBattery == nil {
		s.ReadBattery = func() sysmon.BatteryInfo {
			b, ok := platform.Battery()
			if !ok {
				return sysmon.BatteryInfo{}
			}
			return sysmon.BatteryInfo{
				Present:  true,
				Percent:  b.Percent,
				Charging: b.Charging,
				External: b.External,
			}
		}
	}
	if s.Dispatch == nil {
		s.Dispatch = mygo.RunOnMain
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	return s
}

// NewSysMon wires system monitoring into the shell.
func NewSysMon(host Host, seams SysMonSeams) *SysMon {
	s := seams.withDefaults()
	return &SysMon{
		host:     host,
		seams:    s,
		sampler:  s.Sampler(),
		focusTab: settings.SysMonMetricCPU,
		procSort: settings.SysMonMetricCPU,
	}
}

func (m *SysMon) clock() time.Time { return m.seams.Now() }

func (m *SysMon) batteryNow() sysmon.BatteryInfo { return m.seams.ReadBattery() }

func (m *SysMon) sendMain(fn func()) { m.seams.Dispatch(fn) }

// needed reports whether any sysmon surface is actively visible right now.
// Collapsed edge-docked pin strips are hidden off-edge and do not wake sampling.
func (m *SysMon) Needed() bool {
	if m == nil || m.host == nil {
		return false
	}
	a := m.host
	if a.Quitting() {
		return false
	}
	if a.SysMonWingsShown() {
		return true
	}
	if a.HasExpandedPin("sysmon") {
		return true
	}
	toolsVisible := a.PanelVisible() && a.PanelLevel() == 2 && a.CurrentPage() == "tools"
	if toolsVisible && a.HasSysMonCard() {
		return true
	}
	return false
}

func (m *SysMon) interval() time.Duration {
	if m != nil && m.host != nil && m.host.Settings().SysMon.IntervalSec == 2 {
		return 2 * time.Second
	}
	return time.Second
}

func (m *SysMon) NextTick(now time.Time) time.Time {
	if !m.Needed() {
		return time.Time{}
	}
	if m.lastSample.IsZero() {
		return now
	}
	if !m.snap.CPUReady || m.wantProcsSoon {
		return m.lastSample.Add(sysmonColdDelta)
	}
	return m.lastSample.Add(m.interval())
}

func (m *SysMon) Tick(now time.Time) {
	if !m.Needed() || m.inFlight || m.sampler == nil {
		return
	}
	if !m.lastSample.IsZero() && now.Sub(m.lastSample) < sysmonColdDelta {
		return
	}
	due := m.NextTick(now)
	if !due.IsZero() && now.Before(due) {
		return
	}
	a := m.host
	batt := m.batteryNow()
	wantProcs := m.popoverOpen && a.Settings().SysMon.ShowTopProcs
	if !wantProcs {
		m.wantProcsSoon = false
	}
	m.lastSample = now
	if m.syncSample {
		snap := m.sampler.Sample(now, wantProcs, batt)
		hist := m.sampler.History()
		m.publish(snap, hist)
		m.noteProcs(wantProcs, snap)
		return
	}
	m.inFlight = true
	sampler := m.sampler
	go func() {
		snap := sampler.Sample(now, wantProcs, batt)
		hist := sampler.History()
		m.sendMain(func() {
			m.finishSample(snap, hist)
		})
	}()
}

func (m *SysMon) finishSample(snap sysmon.Snapshot, hist sysmon.History) {
	m.inFlight = false
	m.publish(snap, hist)
	wantProcs := m.host != nil && m.popoverOpen && m.host.Settings().SysMon.ShowTopProcs
	m.noteProcs(wantProcs, snap)
	if m.host != nil {
		m.host.Wake()
	}
}

// noteProcs decides whether the popover still needs the quick re-sample that
// gives it a real CPU ranking: a frame without one keeps the 250 ms cadence
// (the reopened popover's first frame is the waiting state), and a ranked
// frame goes back to the normal interval.
func (m *SysMon) noteProcs(wantProcs bool, snap sysmon.Snapshot) {
	m.wantProcsSoon = wantProcs && len(snap.TopCPU) == 0
}

func (m *SysMon) publish(snap sysmon.Snapshot, hist sysmon.History) {
	m.snap = snap
	m.hist = hist
	a := m.host
	if a == nil {
		return
	}
	if a.HasWindow() {
		if (a.PanelVisible() && a.CurrentPage() == "tools") || a.SysMonWingsShown() {
			a.InvalidatePanel()
		}
	}
	if a.HasExpandedPin("sysmon") {
		a.InvalidatePins("sysmon")
	}
}

func (m *SysMon) Wake(now time.Time) {
	if m == nil || !m.Needed() {
		return
	}
	if m.lastSample.IsZero() || now.Sub(m.lastSample) >= sysmonColdDelta {
		m.Tick(now)
	}
	if m.host != nil {
		m.host.Wake()
	}
}

func (m *SysMon) SetPopoverOpen(open bool) {
	if m == nil || m.popoverOpen == open {
		return
	}
	m.popoverOpen = open
	if open && m.host != nil && m.host.Settings().SysMon.ShowTopProcs {
		m.wantProcsSoon = true
		m.Wake(m.clock())
	} else {
		m.wantProcsSoon = false
	}
}

// sysmonActiveTab returns the current popover focus tab ("cpu", "mem", or "net").
func (m *SysMon) ActiveFocusTab() string {
	if m == nil {
		return settings.SysMonMetricCPU
	}
	switch m.focusTab {
	case settings.SysMonMetricCPU, settings.SysMonMetricMem, settings.SysMonMetricNet:
		return m.focusTab
	default:
		return settings.SysMonMetricCPU
	}
}

func (m *SysMon) SetFocusTab(tab string) {
	if m == nil {
		return
	}
	switch tab {
	case settings.SysMonMetricCPU, settings.SysMonMetricMem, settings.SysMonMetricNet:
		m.focusTab = tab
		if m.host != nil {
			m.host.InvalidatePanel()
		}
	}
}

// activeProcSort returns the current popover Top 3 sort ("cpu" or "mem").
func (m *SysMon) ActiveProcSort() string {
	if m == nil {
		return settings.SysMonMetricCPU
	}
	if m.procSort == settings.SysMonMetricMem {
		return settings.SysMonMetricMem
	}
	return settings.SysMonMetricCPU
}

func (m *SysMon) SetProcSort(sortBy string) {
	if m == nil {
		return
	}
	if sortBy != settings.SysMonMetricMem {
		sortBy = settings.SysMonMetricCPU
	}
	m.procSort = sortBy
	if m.host != nil {
		m.host.InvalidatePanel()
	}
}

// Snapshot is the last sample and its history.
func (m *SysMon) Snapshot() (sysmon.Snapshot, sysmon.History) {
	if m == nil {
		return sysmon.Snapshot{}, sysmon.History{}
	}
	return m.snap, m.hist
}

// CardTitle is the card's accessible name: CPU and memory, or the plain name
// before the first sample.
func (m *SysMon) CardTitle(l locales.Messages) string {
	snap, _ := m.Snapshot()
	if !snap.CPUReady && !snap.MemReady {
		return l.CardSysMon()
	}
	cpuStr := "--"
	if snap.CPUReady {
		cpuStr = sysmon.FormatPercent(snap.CPUPercent)
	}
	memStr := "--"
	if snap.MemReady {
		memStr = sysmon.FormatPercent(snap.MemPercent)
	}
	return l.SysMonCardLabel(cpuStr, memStr)
}

// FormatProcMetric formats a process row's memory or CPU metric for display.
func FormatProcMetric(p sysmon.ProcEntry, sortBy string) string {
	if sortBy == settings.SysMonMetricMem {
		return sysmon.FormatBytesShort(p.MemBytes)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", p.CPUPercent), ".0") + "%"
}
