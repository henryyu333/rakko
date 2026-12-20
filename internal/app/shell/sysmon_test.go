package shell

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	apptools "rakko/internal/app/tools"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/store"
	"rakko/internal/sysmon"
	"rakko/internal/textfit"
	"rakko/internal/theme"
	"rakko/locales"
)

type fakeSysMonReader struct {
	cpuBusy, cpuTotal           uint64
	memTotal, memUsed           uint64
	memApp, memWired, memComp   uint64
	netRX, netTX                uint64
	diskTotal, diskFree, dR, dW uint64
	diskDirect                  bool
	procs                       []sysmon.RawProc
	procReads                   atomic.Int64
}

func (r *fakeSysMonReader) ReadCPU() (uint64, uint64, bool) { return r.cpuBusy, r.cpuTotal, true }
func (r *fakeSysMonReader) ReadMem() (uint64, uint64, uint64, uint64, uint64, bool) {
	return r.memTotal, r.memUsed, r.memApp, r.memWired, r.memComp, true
}
func (r *fakeSysMonReader) ReadNet() (uint64, uint64, bool) { return r.netRX, r.netTX, true }
func (r *fakeSysMonReader) ReadDisk() (uint64, uint64, uint64, uint64, bool, bool) {
	return r.diskTotal, r.diskFree, r.dR, r.dW, r.diskDirect, true
}
func (r *fakeSysMonReader) ReadProcs() ([]sysmon.RawProc, bool) {
	r.procReads.Add(1)
	return r.procs, true
}

func makeTestSysMonRakko(t *testing.T, lang string, cards []layout.Card) (*rakko, *fakeSysMonReader, *time.Time) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	cfg := settings.Default()
	cfg.Language = lang
	if cards != nil {
		if err := layout.Write(dir, layout.Layout{Version: layout.Version, Cards: cards}); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.Local)
	reader := &fakeSysMonReader{
		cpuBusy:   1000,
		cpuTotal:  4000,
		memTotal:  32 * 1024 * 1024 * 1024,
		memUsed:   20*1024*1024*1024 + 512*1024*1024,
		memApp:    14 * 1024 * 1024 * 1024,
		memWired:  4 * 1024 * 1024 * 1024,
		memComp:   2*1024*1024*1024 + 512*1024*1024,
		netRX:     100 * 1024 * 1024,
		netTX:     20 * 1024 * 1024,
		diskTotal: 1000 * 1024 * 1024 * 1024,
		diskFree:  328 * 1024 * 1024 * 1024,
		dR:        500 * 1024 * 1024,
		dW:        200 * 1024 * 1024,
		procs: []sysmon.RawProc{
			{PID: 101, Name: "clang", CPUTimeNS: 2_000_000_000, MemBytes: 2*1024*1024*1024 + 400*1024*1024},
			{PID: 102, Name: "WindowServer", CPUTimeNS: 1_200_000_000, MemBytes: 1*1024*1024*1024 + 200*1024*1024},
			{PID: 103, Name: "GoLand.exe", CPUTimeNS: 900_000_000, MemBytes: 3*1024*1024*1024 + 100*1024*1024},
			{PID: 104, Name: "Finder", CPUTimeNS: 100_000_000, MemBytes: 320 * 1024 * 1024},
		},
	}

	a := &rakko{
		dataDir:    dir,
		store:      s,
		settings:   cfg,
		locale:     lang,
		notchX:     640,
		notchY:     0,
		notchW:     180,
		notchH:     32,
		topInset:   32,
		hasNotch:   true,
		dispBounds: mygo.Rectangle{Width: 1440, Height: 900},
		dispWork:   mygo.Rectangle{Width: 1440, Height: 868},
		appNames:   map[string]string{},
	}
	sampler := sysmon.NewSampler(reader)
	mountSysMon(a, apptools.NewSysMon(a, apptools.SysMonSeams{
		Sampler:  func() *sysmon.Sampler { return sampler },
		Now:      func() time.Time { return now },
		Dispatch: func(fn func()) { fn() },
		ReadBattery: func() sysmon.BatteryInfo {
			return sysmon.BatteryInfo{Present: true, Percent: 82, Charging: true, External: true}
		},
	}))
	a.sysmonWidget().SetSyncSample(true)
	a.modules = append(a.modules, sysmonModule{a.sysmonWidget()})
	a.ensurePages()
	return a, reader, &now
}

func stepFakeSysMon(reader *fakeSysMonReader, now *time.Time, dt time.Duration, cpuPct, memPct float64, downBps, upBps uint64) {
	*now = now.Add(dt)
	dTotal := uint64(10000)
	dBusy := uint64(math.Round(cpuPct / 100 * float64(dTotal)))
	reader.cpuTotal += dTotal
	reader.cpuBusy += dBusy
	reader.memUsed = uint64(math.Round(memPct / 100 * float64(reader.memTotal)))
	reader.memApp = uint64(float64(reader.memUsed) * 0.65)
	reader.memWired = uint64(float64(reader.memUsed) * 0.22)
	reader.memComp = reader.memUsed - reader.memApp - reader.memWired
	secs := dt.Seconds()
	reader.netRX += uint64(float64(downBps) * secs)
	reader.netTX += uint64(float64(upBps) * secs)
	reader.dR += uint64(42 * 1024 * 1024 * secs)
	reader.dW += uint64(18 * 1024 * 1024 * secs)
	for i := range reader.procs {
		// Rank by descending PID weights so clang/WindowServer/GoLand keep clear percentages.
		factor := 0.35 / float64(i+1)
		reader.procs[i].CPUTimeNS += uint64(secs * 1e9 * factor)
	}
}

func TestSysMonOnDemandZeroWakeups(t *testing.T) {
	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	m := a.sysmonWidget()

	// 1. Resting with WingsEnabled == false and panel closed -> zero wakeups.
	if next := m.NextTick(*now); !next.IsZero() {
		t.Fatalf("resting nextTick = %v, want zero", next)
	}
	m.Tick(*now)
	if m.Snap().Ready {
		t.Fatal("sampled while unneeded")
	}

	// 2. Panel open on tray tab -> still zero wakeups for sysmon.
	a.visible = true
	a.level = 2
	a.tab = pageTray
	if next := m.NextTick(*now); !next.IsZero() {
		t.Fatalf("tray tab nextTick = %v, want zero", next)
	}

	// 3. Switch to tools page containing sysmon -> wakes immediately, then 1s interval.
	a.tab = pageTools
	if !m.Needed() {
		t.Fatal("expected needed() when tools page with sysmon card is open")
	}
	if next := m.NextTick(*now); !next.Equal(*now) {
		t.Fatalf("first tools nextTick = %v, want %v", next, *now)
	}
	m.Tick(*now)
	if !m.Snap().Ready || m.Snap().CPUReady {
		t.Fatalf("first sample ready=%v cpuReady=%v", m.Snap().Ready, m.Snap().CPUReady)
	}
	// Second tick shortly after uses apptools.SysMonColdDelta to populate CPU baseline.
	if next := m.NextTick(*now); !next.Equal(now.Add(apptools.SysMonColdDelta)) {
		t.Fatalf("cold nextTick = %v, want +250ms", next.Sub(*now))
	}
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 34, 62, 4_000_000, 800_000)
	m.Tick(*now)
	if !m.Snap().CPUReady || math.Abs(m.Snap().CPUPercent-34) > 1 {
		t.Fatalf("second sample cpuReady=%v pct=%.1f", m.Snap().CPUReady, m.Snap().CPUPercent)
	}
	// Normal interval = 1s; IntervalSec = 2 -> 2s.
	if d := m.NextTick(*now).Sub(*now); d != time.Second {
		t.Fatalf("interval 1s nextTick delta = %v, want 1s", d)
	}
	a.settings.SysMon.IntervalSec = 2
	if d := m.NextTick(*now).Sub(*now); d != 2*time.Second {
		t.Fatalf("interval 2s nextTick delta = %v, want 2s", d)
	}
	a.settings.SysMon.IntervalSec = 1

	// Procs must NOT have been read while popover is closed.
	if reads := reader.procReads.Load(); reads != 0 {
		t.Fatalf("ReadProcs called %d times while popover closed", reads)
	}
	m.SetPopoverOpen(true)
	stepFakeSysMon(reader, now, time.Second, 45, 63, 5_000_000, 900_000)
	m.Tick(*now)
	if reads := reader.procReads.Load(); reads == 0 {
		t.Fatal("expected ReadProcs when popoverOpen && ShowTopProcs")
	}
	beforeReads := reader.procReads.Load()
	a.settings.SysMon.ShowTopProcs = false
	stepFakeSysMon(reader, now, time.Second, 46, 63, 5_000_000, 900_000)
	m.Tick(*now)
	if reads := reader.procReads.Load(); reads != beforeReads {
		t.Fatalf("ReadProcs called (%d -> %d) with ShowTopProcs=false", beforeReads, reads)
	}

	// Closing panel stops wakeups again.
	a.visible = false
	m.SetPopoverOpen(false)
	if next := m.NextTick(*now); !next.IsZero() {
		t.Fatalf("closed panel nextTick = %v, want zero", next)
	}

	// 4. Desktop pin: collapsed edge strip stays asleep; expanded pin wakes.
	pin := &pinItem{owner: a, cardID: "sysmon", span: 1, edge: pinRight, expanded: false}
	a.pins = []*pinItem{pin}
	if next := m.NextTick(*now); !next.IsZero() {
		t.Fatalf("collapsed strip nextTick = %v, want zero", next)
	}
	pin.expanded = true
	if !m.Needed() {
		t.Fatal("expected needed() when sysmon pin is expanded")
	}
	pin.expanded = false
	a.pins = nil

	// 5. WingsEnabled == true wakes when panel is closed, and pauses while panel opens on non-tools page.
	a.settings.SysMon.WingsEnabled = true
	if !m.Needed() {
		t.Fatal("expected needed() when WingsEnabled && !visible")
	}
	a.visible = true
	a.tab = pageTray
	if m.Needed() {
		t.Fatal("expected !needed() when panel is open on tray (wings hidden)")
	}
}

func TestSysMonCardsAndFit(t *testing.T) {
	origFit := textfit.Issue
	var issues []string
	textfit.Issue = func(msg string) { issues = append(issues, msg) }
	t.Cleanup(func() { textfit.Issue = origFit })

	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			a, reader, now := makeTestSysMonRakko(t, lang, []layout.Card{
				{ID: "sysmon", Span: 2, Rows: 2},
			})
			a.visible = true
			a.level = 2
			a.tab = pageTools
			for range 12 {
				stepFakeSysMon(reader, now, time.Second, 24, 62, 18_400_000, 1_200_000)
				a.sysmonWidget().Tick(*now)
			}

			// Render across 2x2, 2x1, 1x1 (cpu, mem, net) in normal + stress + desktop no-battery.
			scenarios := []struct {
				name    string
				span    int
				rows    int
				metric  string
				stress  bool
				noBatt  bool
				desktop bool
			}{
				{"2x2-normal", 2, 2, "cpu", false, false, false},
				{"2x2-stress", 2, 2, "cpu", true, false, false},
				{"2x2-desktop", 2, 2, "cpu", false, true, false},
				{"2x1-normal", 2, 1, "cpu", false, false, false},
				{"2x1-stress-desktop", 2, 1, "cpu", true, true, false},
				{"1x1-cpu", 1, 1, "cpu", true, false, false},
				{"1x1-mem", 1, 1, "mem", true, false, false},
				{"1x1-net", 1, 1, "net", true, false, false},
				{"pin-1x1", 1, 1, "net", true, false, true},
				{"pin-2x1", 2, 1, "cpu", true, false, true},
			}
			for _, sc := range scenarios {
				a.settings.SysMon.PrimaryMetric = sc.metric
				if sc.noBatt {
					a.sysmonWidget().SetReadBattery(func() sysmon.BatteryInfo { return sysmon.BatteryInfo{Present: false} })
				} else {
					a.sysmonWidget().SetReadBattery(func() sysmon.BatteryInfo { return sysmon.BatteryInfo{Present: true, Percent: 100, Charging: true} })
				}
				if sc.stress {
					stepFakeSysMon(reader, now, time.Second, 100, 99.7, 1_300_000_000, 1_046_000_000)
				} else {
					stepFakeSysMon(reader, now, time.Second, 18, 56, 12_400_000, 900_000)
				}
				reader.diskFree = 10 * 1024 * 1024 * 1024
				a.sysmonWidget().Tick(*now)

				surf := apptools.SurfacePanel
				w, h := int(math.Ceil(float64(apptools.ColW(sc.span)))), int(apptools.RowH(sc.rows))
				if sc.desktop {
					surf = apptools.SurfaceDesktop
					w, h = pinCardWidth("sysmon", sc.span), pinCardH
				}
				issues = nil
				v := newRealTester(func() {
					c := ui.Current()
					c.SetTheme(panelTheme)
					a.toolsPage().Card(layout.Card{ID: "sysmon", Span: sc.span, Rows: sc.rows}, surf).
						Style(s.Width(float32(w)), s.Height(float32(h)))
				}, float32(w), float32(h))
				v.SetLocale(lang)
				v.Frame()
				v.Frame()
				if len(issues) > 0 {
					t.Errorf("%s (%s): fitIssues = %v", sc.name, lang, issues)
				}
			}

			// Clicking 1x1 card on tools page cycles cpu -> mem -> net -> cpu.
			a.settings.SysMon.PrimaryMetric = settings.SysMonMetricCPU
			a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "sysmon", Span: 1, Rows: 1}}}
			v := newRealTester(a.view, float32(int(math.Ceil(float64(a.pageShellW())))+2*earR), float32(int(math.Ceil(float64(a.pageShellH())))+20))
			v.SetLocale(lang)
			v.Frame()
			v.Frame()
			l := locales.In(lang)
			tapRect, ok := v.Find(l.SysMonCPU())
			if !ok {
				t.Fatalf("missing 1x1 CPU label; texts=%v", v.Texts())
			}
			v.ClickAt(ui.Point{X: tapRect.X + tapRect.W/2, Y: tapRect.Y + tapRect.H/2})
			v.Advance(500 * time.Millisecond)
			v.Frame()
			if a.settings.SysMon.PrimaryMetric != settings.SysMonMetricMem {
				t.Fatalf("after 1st tap: metric = %q, want mem", a.settings.SysMon.PrimaryMetric)
			}
			v.ClickAt(ui.Point{X: tapRect.X + tapRect.W/2, Y: tapRect.Y + tapRect.H/2})
			v.Advance(500 * time.Millisecond)
			v.Frame()
			if a.settings.SysMon.PrimaryMetric != settings.SysMonMetricNet {
				t.Fatalf("after 2nd tap: metric = %q, want net", a.settings.SysMon.PrimaryMetric)
			}
			v.ClickAt(ui.Point{X: tapRect.X + tapRect.W/2, Y: tapRect.Y + tapRect.H/2})
			v.Advance(500 * time.Millisecond)
			v.Frame()
			if a.settings.SysMon.PrimaryMetric != settings.SysMonMetricCPU {
				t.Fatalf("after 3rd tap: metric = %q, want cpu (%s)", a.settings.SysMon.PrimaryMetric, l.SysMonCPU())
			}
		})
	}

	// Verify nil a.sysmonWidget() renders safely without panic.
	bare := &rakko{dataDir: t.TempDir(), settings: settings.Default()}
	bare.ensurePages()
	bv := newRealTester(func() {
		c := ui.Current()
		c.SetTheme(panelTheme)
		bare.toolsPage().Card(layout.Card{ID: "sysmon", Span: 2, Rows: 2}, apptools.SurfacePanel).Style(s.Width(205)).Style(s.Height(174))
	}, 205, 174)
	bv.Frame()
	if !bv.HasText("--") {
		t.Fatalf("bare nil sysmon card expected '--', got %v", bv.Texts())
	}
}

func TestSysMonPopover(t *testing.T) {
	origFit := textfit.Issue
	var issues []string
	textfit.Issue = func(msg string) { issues = append(issues, msg) }
	t.Cleanup(func() { textfit.Issue = origFit })

	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "shot", Span: 1, Rows: 1},
		{ID: "sysmon", Span: 2, Rows: 2},
		{ID: "note", Span: 2, Rows: 1},
	})
	a.visible = true
	a.level = 2
	a.tab = pageTools
	for range 20 {
		stepFakeSysMon(reader, now, time.Second, 42, 68, 22_000_000, 3_500_000)
		a.sysmonWidget().Tick(*now)
	}

	tp := a.toolsPage()
	w := int(math.Ceil(float64(a.pageShellW()))) + 2*earR
	h := int(math.Ceil(float64(a.pageShellH()))) + navGap + navH + 4
	v := newRealTester(a.view, float32(w), float32(h))
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()

	// Move pointer over sysmon cell (row 0 col 2..3).
	var smCell apptools.Cell
	for _, cell := range tp.Grid().Cells {
		if cell.ID == "sysmon" {
			smCell = cell
		}
	}
	if smCell.ID == "" {
		t.Fatal("sysmon cell not found in grid")
	}
	cardCX := float32(earR+sheetPadX) + smCell.X + smCell.W/2
	cardCY := tp.ContentTop() + smCell.Y + smCell.H/2
	v.MoveTo(ui.Point{X: cardCX, Y: cardCY})
	v.Frame()
	v.Frame()
	if !tp.SysmonPopOpen || !v.HasText("60s 前") || !v.HasText("占用排行") {
		t.Fatalf("popover did not open cleanly: open=%v texts=%v", tp.SysmonPopOpen, v.Texts())
	}
	if !a.sysmonWidget().Snap().CPUReady || a.sysmonWidget().Snap().CPUPercent <= 0 {
		t.Fatalf("opening popover cleared CPU baseline: ready=%v pct=%.1f", a.sysmonWidget().Snap().CPUReady, a.sysmonWidget().Snap().CPUPercent)
	}
	if len(issues) > 0 {
		t.Fatalf("popover fitIssues = %v", issues)
	}

	// Slide slowly onto the "网络" focus pill inside popover (sticky hover test).
	netBtn, ok := v.AccessByRole(ui.RoleButton, "网络")
	if !ok {
		t.Fatalf("missing 网络 focus button in popover; texts=%v", v.Texts())
	}
	tx, ty := netBtn.Bounds.X+netBtn.Bounds.W/2, netBtn.Bounds.Y+netBtn.Bounds.H/2
	const steps = 40
	for i := 1; i <= steps; i++ {
		k := float32(i) / steps
		v.MoveTo(ui.Point{X: cardCX + (tx-cardCX)*k, Y: cardCY + (ty-cardCY)*k})
		v.Frame()
	}
	if !tp.SysmonPopOpen {
		t.Fatal("popover closed while sliding onto focus tab")
	}
	v.ClickAt(ui.Point{X: tx, Y: ty})
	v.Frame()
	if a.sysmonWidget().ActiveFocusTab() != settings.SysMonMetricNet {
		t.Fatalf("focusTab = %q, want net", a.sysmonWidget().ActiveFocusTab())
	}

	// Click "占用排行 · 内存" sort pill inside popover.
	sortBtn, ok := v.AccessByRole(ui.RoleButton, "占用排行 · 内存")
	if !ok {
		t.Fatalf("missing sort mem button in popover")
	}
	v.ClickAt(ui.Point{X: sortBtn.Bounds.X + sortBtn.Bounds.W/2, Y: sortBtn.Bounds.Y + sortBtn.Bounds.H/2})
	v.Frame()
	if a.sysmonWidget().ActiveProcSort() != settings.SysMonMetricMem {
		t.Fatalf("procSort = %q, want mem", a.sysmonWidget().ActiveProcSort())
	}

	// Test ShowTopProcs == false hides Top 3 section.
	a.settings.SysMon.ShowTopProcs = false
	a.invalidatePanelView()
	v.Frame()
	v.Frame()
	if v.HasText("占用排行") {
		t.Fatal("expected 占用排行 hidden when ShowTopProcs=false")
	}
	a.settings.SysMon.ShowTopProcs = true

	// Test 1-row tools page compact popover (<220pt height) has zero textfit.Issue and does not overflow shellH.
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "sysmon", Span: 2, Rows: 1},
	}}
	tp.SysmonPopOpen = false
	tp.SysmonPopHovered = false
	v1 := newRealTester(a.view, float32(int(math.Ceil(float64(a.pageShellW())))+2*earR), float32(int(math.Ceil(float64(a.pageShellH())))+navGap+navH+4))
	v1.SetLocale("zh-Hans")
	v1.Frame()
	v1.Frame()
	issues = nil
	for _, cell := range tp.Grid().Cells {
		if cell.ID == "sysmon" {
			smCell = cell
		}
	}
	v1.MoveTo(ui.Point{X: float32(earR+sheetPadX) + smCell.X + smCell.W/2, Y: tp.ContentTop() + smCell.Y + smCell.H/2})
	v1.Frame()
	v1.Frame()
	if !tp.SysmonPopOpen || !v1.HasText("60s 前") || v1.HasText("占用排行") {
		t.Fatalf("1-row compact popover unexpected: open=%v texts=%v", tp.SysmonPopOpen, v1.Texts())
	}
	if len(issues) > 0 {
		t.Fatalf("1-row compact popover fitIssues = %v", issues)
	}
}

func TestSysMonWingsPriorityAndFit(t *testing.T) {
	origFit := textfit.Issue
	var issues []string
	textfit.Issue = func(msg string) { issues = append(issues, msg) }
	t.Cleanup(func() { textfit.Issue = origFit })

	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", nil)
	a.settings.SysMon.WingsEnabled = true
	stepFakeSysMon(reader, now, time.Second, 24, 62, 18_400_000, 1_200_000)
	a.sysmonWidget().Tick(*now)
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{
		Title: "Test Song", Artist: "Tester", Duration: 180, Elapsed: 10, Rate: 1, Received: *now,
	}))

	// Resting (!peeking): sysmon wings show even when music track is loaded!
	a.peeking, a.peekProgress, a.peekFrom = false, 1, 1
	v := newRealTester(a.view, 500, 100)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	if a.fx.peekKind != peekSysmonWings {
		t.Fatalf("resting peekKind = %v, want peekSysmonWings (%v)", a.fx.peekKind, peekSysmonWings)
	}

	// Hovering yields to music wings (peekWings).
	a.peeking = true
	a.invalidatePanelView()
	v.Frame()
	v.Frame()
	if a.fx.peekKind != peekWings {
		t.Fatalf("hover with track peekKind = %v, want peekWings (%v)", a.fx.peekKind, peekWings)
	}

	// Clear track, still hovering -> yields to chevron.
	a.playerWidget().Seed(platform.NowPlayingState{}, false)
	a.invalidatePanelView()
	v.Frame()
	v.Frame()
	if a.fx.peekKind != peekChevron {
		t.Fatalf("hover without track peekKind = %v, want peekChevron (%v)", a.fx.peekKind, peekChevron)
	}
	a.peeking = false
	a.invalidatePanelView()
	v.Frame()
	if a.fx.peekKind != peekSysmonWings {
		t.Fatalf("after hover restore peekKind = %v, want peekSysmonWings", a.fx.peekKind)
	}

	// A running countdown preempts sysmon wings only while hovering;
	// unhovered, the resident sysmon wings show through it.
	a.playerFeature()
	a.clockWidget().SetNow(func() time.Time { return *now })
	a.clockWidget().StartTimer(*now, 5*time.Minute)
	v.Frame()
	if a.fx.peekKind != peekSysmonWings {
		t.Fatalf("unhovered timer kind = %v, want peekSysmonWings", a.fx.peekKind)
	}
	a.peeking = true
	a.invalidatePanelView()
	v.Frame()
	if a.fx.peekKind != peekTimerWings {
		t.Fatalf("hovered timer preemption kind = %v, want peekTimerWings", a.fx.peekKind)
	}
	a.peeking = false
	a.clockWidget().StopTimer(*now)
	v.Frame()
	if a.fx.peekKind != peekSysmonWings {
		t.Fatalf("after timer stop kind = %v, want peekSysmonWings", a.fx.peekKind)
	}

	a.dragging = true
	a.invalidatePanelView()
	v.Frame()
	if a.fx.peekKind != peekHint {
		t.Fatalf("drag preemption kind = %v, want peekHint", a.fx.peekKind)
	}
	a.dragging = false
	a.invalidatePanelView()
	v.Frame()
	if a.fx.peekKind != peekSysmonWings {
		t.Fatalf("after drag end kind = %v, want peekSysmonWings", a.fx.peekKind)
	}

	// Settled shell covers resting sysmon wings even when peekProgress == 0,
	// and sysmonWingsShown yields when the App Switcher is active. A
	// running download (like the countdown above) shows through
	// unhovered, because its wings are hover-only too.
	a.peeking, a.peekProgress = false, 0
	sw, _ := a.sysmonWingsSize()
	if gotW, _, _, gotOpenK := a.settledShell(); gotW != sw || gotOpenK != 0 {
		t.Fatalf("settledShell for resting sysmon wings = (w=%.1f, openK=%.1f), want (w=%.1f, openK=0)", gotW, gotOpenK, sw)
	}
	if !a.sysmonWingsShown() {
		t.Fatal("sysmonWingsShown = false while resting")
	}
	a.appSwitch().SetStateForTest(true, false, false, -1)
	if a.sysmonWingsShown() {
		t.Fatal("sysmonWingsShown = true while appsModeOn is active")
	}
	a.appSwitch().SetStateForTest(false, false, false, -1)
	mountDownloads(a, apptools.NewDownloadsForTest(a, []apptools.DownloadFile{{Name: "a.zip", Done: 42, Total: 100}}))
	a.settings.LiveActivities.Downloads = true
	if !a.downloadRunning() {
		t.Fatal("the fixture download is not running")
	}
	if !a.sysmonWingsShown() {
		t.Fatal("sysmonWingsShown = false behind an unhovered download")
	}
	mountDownloads(a, nil)
	a.peekProgress = 1

	// Stress values fit + zero overlap with Mac center notch cutout.
	stepFakeSysMon(reader, now, time.Second, 100, 99, 1_300_000_000, 1_046_000_000)
	a.sysmonWidget().Tick(*now)
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, island := range []bool{false, true} {
			a.island = island
			a.settings.SysMon.WingLeft = settings.SysMonWingCPU
			a.settings.SysMon.WingRight = settings.SysMonWingNetBoth
			issues = nil
			wv := newRealTester(a.view, 500, 100)
			wv.SetLocale(lang)
			wv.Frame()
			wv.Frame()
			if len(issues) > 0 {
				t.Errorf("wings lang=%s island=%v fitIssues=%v", lang, island, issues)
			}
			if !island {
				rLeft, okL := wv.Find("CPU 100%")
				rRight, okR := wv.Find("↓1.21G ↑998M")
				if !okL || !okR {
					t.Fatalf("notch wings missing texts (lang=%s): okL=%v okR=%v texts=%v", lang, okL, okR, wv.Texts())
				}
				notchLeftEdge := (float32(500) - float32(a.notchW)) / 2
				notchRightEdge := (float32(500) + float32(a.notchW)) / 2
				if rLeft.X+rLeft.W > notchLeftEdge+0.5 {
					t.Errorf("left wing [%.1f..%.1f] enters notch [%.1f..%.1f]", rLeft.X, rLeft.X+rLeft.W, notchLeftEdge, notchRightEdge)
				}
				if rRight.X < notchRightEdge-0.5 {
					t.Errorf("right wing [%.1f..%.1f] enters notch [%.1f..%.1f]", rRight.X, rRight.X+rRight.W, notchLeftEdge, notchRightEdge)
				}
			}
		}
	}
}

func TestSysMonSettingsControls(t *testing.T) {
	origWin := l10n.ForWindows
	origFit := settingsui.Fit
	t.Cleanup(func() {
		l10n.ForWindows = origWin
		settingsui.Fit = origFit
	})

	for _, tc := range []struct {
		name string
		win  bool
	}{
		{"macOS", false},
		{"Windows", true},
	} {
		for _, lang := range []string{"zh-Hans", "en"} {
			t.Run(tc.name+"/"+lang, func(t *testing.T) {
				l10n.ForWindows = tc.win
				var fitErrs []string
				settingsui.Fit = func(msg string) { fitErrs = append(fitErrs, msg) }

				a, _, _ := makeTestSysMonRakko(t, lang, nil)
				a.prefsFeature().SetPage(appprefs.PageNotch)
				v := newRealTester(a.prefsFeature().View, float32(appprefs.MinWidth), float32(appprefs.DefaultHeight))
				if tc.win {
					v.SetTitleBar(ui.TitleBar{Height: 32, Right: 138})
				}
				v.SetLocale(lang)
				v.Frame()
				v.Frame()

				// Scroll to reveal the sysmon section cleanly.
				a.prefsFeature().SetScrollForTest(400)
				v.Frame()
				v.Frame()

				l := locales.In(lang)
				if !v.HasText(l.SettingsSysMonGroup()) {
					t.Fatalf("missing SettingsSysMonGroup %q; texts=%v", l.SettingsSysMonGroup(), v.Texts())
				}
				if len(fitErrs) > 0 {
					t.Errorf("%s/%s settingsui.Fit errors: %v", tc.name, lang, fitErrs)
				}

				// Click Wings toggle -> enables WingsEnabled and saves to settings.json.
				wingsLabel := l10n.OSText(l.SettingsSysMonWingsRow(), l.SettingsSysMonWingsRowWin())
				if err := v.Click(wingsLabel); err != nil {
					t.Fatalf("click %q: %v", wingsLabel, err)
				}
				v.Frame()
				if !a.settings.SysMon.WingsEnabled {
					t.Fatal("WingsEnabled did not toggle on")
				}

				// Click Interval 2s segment -> updates IntervalSec and persists.
				if err := v.Click(l.SettingsSysMonInterval2s()); err != nil {
					t.Fatalf("click %q: %v", l.SettingsSysMonInterval2s(), err)
				}
				v.Frame()
				if a.settings.SysMon.IntervalSec != 2 {
					t.Fatalf("IntervalSec = %d, want 2", a.settings.SysMon.IntervalSec)
				}
				loaded, err := settings.Load(a.dataDir)
				if err != nil {
					t.Fatal(err)
				}
				if !loaded.SysMon.WingsEnabled || loaded.SysMon.IntervalSec != 2 {
					t.Fatalf("persisted SysMon = %+v", loaded.SysMon)
				}
			})
		}
	}
}

func TestSysMonExportShots(t *testing.T) {
	dir := os.Getenv("RAKKO_SYSMON_SHOT_DIR")
	if dir == "" {
		t.Skip("RAKKO_SYSMON_SHOT_DIR not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG := func(name string, img image.Image) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 1. mygo-sysmon-cards.png: all card sizes, stress, desktop no-battery, and pins.
	aCards, rCards, nCards := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	aCards.tab = pageTools
	aCards.level = 2
	aCards.visible = true
	for i := range 36 {
		cpu := 18 + 14*math.Sin(float64(i)*0.35) + float64(i%5)*2
		mem := 61 + 5*math.Sin(float64(i)*0.2)
		stepFakeSysMon(rCards, nCards, time.Second, cpu, mem, 16_000_000+uint64(i*450_000), 1_400_000+uint64(i*90_000))
		aCards.sysmonWidget().Tick(*nCards)
	}
	if !aCards.sysmonWidget().Snap().Ready || !aCards.sysmonWidget().Snap().CPUReady {
		t.Fatalf("aCards failed to populate sysmon snapshot: ready=%v cpuReady=%v", aCards.sysmonWidget().Snap().Ready, aCards.sysmonWidget().Snap().CPUReady)
	}
	aStress, _, _ := makeTestSysMonRakko(t, "zh-Hans", nil)
	aStress.sysmonWidget().CopyState(aCards.sysmonWidget())
	aStress.sysmonWidget().MutateSnapshot(func(st *sysmon.Snapshot) {
		st.CPUPercent = 94
		st.MemPercent = 91
		st.MemUsed = st.MemTotal * 91 / 100
		st.NetDownBps = 1_300_000_000
		st.NetUpBps = 1_046_000_000
		st.DiskPercent = 91
		st.Battery = sysmon.BatteryInfo{Present: false}
	})

	aMem, _, _ := makeTestSysMonRakko(t, "zh-Hans", nil)
	aMem.sysmonWidget().CopyState(aCards.sysmonWidget())
	aMem.settings.SysMon.PrimaryMetric = settings.SysMonMetricMem
	aNet, _, _ := makeTestSysMonRakko(t, "zh-Hans", nil)
	aNet.sysmonWidget().CopyState(aCards.sysmonWidget())
	aNet.settings.SysMon.PrimaryMetric = settings.SysMonMetricNet

	cardsTester := newRealTester(func() {
		c := ui.Current()
		c.SetTheme(panelTheme)
		ui.Column().Key("shot-cards").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#0D0D10")), s.Padding(18), s.Gap(16)).Children(func() {
			ui.Text("Style A · Panel Cards & Desktop Pins (1x1 / 2x1 / 2x2 / Stress / Desktop No-Battery)").
				Style(s.FontSize(12), s.FontWeight(600), s.TextColor(ink2))
			ui.Row().Key("r1").Style(s.Gap(12), s.Align(s.Start)).Children(func() {
				aCards.toolsPage().Card(layout.Card{ID: "sysmon", Span: 1, Rows: 1}, apptools.SurfacePanel, "s1").Style(s.Width(apptools.ColW(1))).Style(s.Height(84))
				aMem.toolsPage().Card(layout.Card{ID: "sysmon", Span: 1, Rows: 1}, apptools.SurfacePanel, "s2").Style(s.Width(apptools.ColW(1))).Style(s.Height(84))
				aNet.toolsPage().Card(layout.Card{ID: "sysmon", Span: 1, Rows: 1}, apptools.SurfacePanel, "s3").Style(s.Width(apptools.ColW(1))).Style(s.Height(84))
				aCards.toolsPage().Card(layout.Card{ID: "sysmon", Span: 2, Rows: 1}, apptools.SurfacePanel, "s4").Style(s.Width(apptools.ColW(2))).Style(s.Height(84))
			})
			ui.Row().Key("r2").Style(s.Gap(12), s.Align(s.Start)).Children(func() {
				aStress.toolsPage().Card(layout.Card{ID: "sysmon", Span: 2, Rows: 2}, apptools.SurfacePanel, "s5").Style(s.Width(apptools.ColW(2))).Style(s.Height(174))
				ui.Column().Key("r2-col").Style(s.Gap(10)).Children(func() {
					ui.Row().Key("r2-top").Style(s.Gap(12)).Children(func() {
						ui.Column().Key("pin1").Style(s.Width(136), s.Height(84), s.Radius(18), s.Overflow(s.Clip), s.Background(surface), s.BorderWidth(0.5), s.BorderColor(theme.PinEdge)).Children(func() {
							aCards.toolsPage().Card(layout.Card{ID: "sysmon", Span: 1, Rows: 1}, apptools.SurfaceDesktop, "s6").Style(s.Width(s.Fill), s.Height(s.Fill))
						})
						ui.Column().Key("pin2").Style(s.Width(278), s.Height(84), s.Radius(18), s.Overflow(s.Clip), s.Background(surface), s.BorderWidth(0.5), s.BorderColor(theme.PinEdge)).Children(func() {
							aCards.toolsPage().Card(layout.Card{ID: "sysmon", Span: 2, Rows: 1}, apptools.SurfaceDesktop, "s7").Style(s.Width(s.Fill), s.Height(s.Fill))
						})
					})
					aStress.toolsPage().Card(layout.Card{ID: "sysmon", Span: 2, Rows: 1}, apptools.SurfacePanel, "s8").Style(s.Width(apptools.ColW(2))).Style(s.Height(84))
				})
			})
		})
	}, 680, 340)
	cardsTester.SetScale(2)
	cardsTester.SetLocale("zh-Hans")
	cardsTester.Frame()
	cardsTester.Frame()
	writePNG("mygo-sysmon-cards.png", cardsTester.Image())

	// 2. mygo-sysmon-popover.png: real 2-row tools page with 300pt hover detail popover open.
	aPop, rPop, nPop := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "ocr", Span: 1, Rows: 1},
		{ID: "shot", Span: 1, Rows: 1},
		{ID: "sysmon", Span: 2, Rows: 2},
		{ID: "note", Span: 2, Rows: 1},
	})
	aPop.visible = true
	aPop.level = 2
	aPop.tab = pageTools
	aPop.sysmonWidget().SetPopoverOpen(true)
	for i := range 36 {
		stepFakeSysMon(rPop, nPop, time.Second, 36+12*math.Sin(float64(i)*0.4), 66, 20_000_000+uint64(i*500_000), 2_400_000)
		aPop.sysmonWidget().Tick(*nPop)
	}
	popW := int(math.Ceil(float64(aPop.pageShellW()))) + 2*earR
	popH := int(math.Ceil(float64(aPop.pageShellH()))) + navGap + navH + 8
	popTester := newRealTester(aPop.view, float32(popW), float32(popH))
	popTester.SetScale(2)
	popTester.SetLocale("zh-Hans")
	popTester.Frame()
	popTester.Frame()
	var smCell apptools.Cell
	for _, cell := range aPop.toolsPage().Grid().Cells {
		if cell.ID == "sysmon" {
			smCell = cell
		}
	}
	popTester.MoveTo(ui.Point{X: float32(earR+sheetPadX) + smCell.X + smCell.W/2, Y: aPop.toolsPage().ContentTop() + smCell.Y + smCell.H/2})
	popTester.Frame()
	popTester.Frame()
	writePNG("mygo-sysmon-popover.png", popTester.Image())

	// 3. mygo-sysmon-wings.png: Mac notch normal, Mac notch stress, and Dynamic Island wings.
	aWing, _, _ := makeTestSysMonRakko(t, "zh-Hans", nil)
	aWing.settings.SysMon.WingsEnabled = true
	aWing.peekProgress, aWing.peekFrom = 1, 1
	aWing.sysmonWidget().CopyState(aCards.sysmonWidget())

	renderWing := func(island bool, stress bool) *image.RGBA {
		aWing.island = island
		if island {
			aWing.hasNotch, aWing.notchW, aWing.notchH, aWing.topInset = false, 0, 0, 0
			aWing.islandTop = islandTopGap
		} else {
			aWing.hasNotch, aWing.notchW, aWing.notchH, aWing.topInset = true, 180, 32, 32
			aWing.islandTop = 0
		}
		if stress {
			aWing.sysmonWidget().MutateSnapshot(func(st *sysmon.Snapshot) {
				st.CPUPercent = 92
				st.NetDownBps = 1_300_000_000
				st.NetUpBps = 1_046_000_000
			})
			aWing.settings.SysMon.WingRight = settings.SysMonWingNetBoth
		} else {
			aWing.sysmonWidget().MutateSnapshot(func(st *sysmon.Snapshot) {
				st.CPUPercent = 24
				st.NetDownBps = 18_400_000
			})
			aWing.settings.SysMon.WingRight = settings.SysMonWingNetDown
		}
		wt := newRealTester(aWing.view, 460, 56)
		wt.SetScale(2)
		wt.SetLocale("zh-Hans")
		wt.Frame()
		wt.Frame()
		return wt.Image()
	}
	w1 := renderWing(false, false)
	w2 := renderWing(false, true)
	w3 := renderWing(true, false)
	canvas := image.NewRGBA(image.Rect(0, 0, w1.Bounds().Dx(), w1.Bounds().Dy()*3+24))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{R: 0x1e, G: 0x20, B: 0x28, A: 0xff}), image.Point{}, draw.Src)
	draw.Draw(canvas, w1.Bounds(), w1, image.Point{}, draw.Over)
	r2Rect := image.Rect(0, w1.Bounds().Dy()+12, w2.Bounds().Dx(), w1.Bounds().Dy()*2+12)
	draw.Draw(canvas, r2Rect, w2, image.Point{}, draw.Over)
	r3Rect := image.Rect(0, w1.Bounds().Dy()*2+24, w3.Bounds().Dx(), w1.Bounds().Dy()*3+24)
	draw.Draw(canvas, r3Rect, w3, image.Point{}, draw.Over)
	writePNG("mygo-sysmon-wings.png", canvas)

	// 4. mygo-sysmon-settings.png: Settings 外形与提示 scrolled to 系统性能监控 group.
	aSet, _, _ := makeTestSysMonRakko(t, "zh-Hans", nil)
	aSet.settings.SysMon.WingsEnabled = true
	aSet.prefsFeature().SetPage(appprefs.PageNotch)
	st := newRealTester(aSet.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	st.SetScale(2)
	st.SetLocale("zh-Hans")
	st.Frame()
	aSet.prefsFeature().SetScrollForTest(400)
	st.Frame()
	st.Frame()
	writePNG("mygo-sysmon-settings.png", st.Image())
}

// auditFailingReader reads CPU fine and fails every other counter.
type auditFailingReader struct{ cpu *fakeSysMonReader }

func (r *auditFailingReader) ReadCPU() (uint64, uint64, bool) { return r.cpu.ReadCPU() }
func (r *auditFailingReader) ReadMem() (uint64, uint64, uint64, uint64, uint64, bool) {
	return 0, 0, 0, 0, 0, false
}
func (r *auditFailingReader) ReadNet() (uint64, uint64, bool) { return 0, 0, false }
func (r *auditFailingReader) ReadDisk() (uint64, uint64, uint64, uint64, bool, bool) {
	return 0, 0, 0, 0, false, false
}
func (r *auditFailingReader) ReadProcs() ([]sysmon.RawProc, bool) { return nil, false }

// The popover's first process sample ranks by real CPU deltas: the
// per-process baseline survives while the popover is closed.
func TestSysMonPopoverFirstProcSampleRankedByCPU(t *testing.T) {
	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	m := a.sysmonWidget()
	reader.procs = []sysmon.RawProc{
		{PID: 201, Name: "cpuHog", CPUTimeNS: 0, MemBytes: 100 << 20},
		{PID: 202, Name: "memHog", CPUTimeNS: 0, MemBytes: 8 << 30},
	}
	a.visible, a.level, a.tab = true, 2, pageTools
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now) // popover closed
	reader.procs[0].CPUTimeNS += 200_000_000
	m.SetPopoverOpen(true)
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	// With no baseline yet the list is the waiting state — never a fake
	// all-zero ranking sorted by memory.
	if got := m.Snap().TopCPU; len(got) != 0 {
		t.Fatalf("a sample without deltas published a ranking: %+v", got)
	}
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	got := m.Snap().TopCPU
	if len(got) == 0 || got[0].Name != "cpuHog" || got[0].CPUPercent <= 0 {
		t.Fatalf("the CPU ranking is wrong after a measured sample (want cpuHog): %+v", got)
	}
}

// A failed counter draws "--", not a healthy 0%, and the other counters
// keep drawing.
func TestSysMonFailedReadsRenderDashes(t *testing.T) {
	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	m := a.sysmonWidget()
	fail := &auditFailingReader{cpu: reader}
	m.SetSampler(sysmon.NewSampler(fail))
	a.visible, a.level, a.tab = true, 2, pageTools
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	if txt := apptools.SysMonPercentText(m.Snap(), m.Snap().MemPercent, false); txt != "--" {
		t.Fatalf("a failed memory read still shows %q; want --", txt)
	}
	if !m.Snap().CPUReady {
		t.Fatal("the CPU counter, which reads fine, was blanked too")
	}
}

// Wings preempted by the app switcher stop waking the sampler; clearing the
// preemption brings it back.
func TestSysMonWingsStopSamplingWhilePreempted(t *testing.T) {
	a, _, now := makeTestSysMonRakko(t, "zh-Hans", nil)
	a.settings.SysMon.WingsEnabled = true
	if !a.sysmonWidget().Needed() {
		t.Fatal("resting wings do not need sampling")
	}
	a.appSwitch().SetStateForTest(true, false, false, -1)
	if a.sysmonWidget().Needed() {
		t.Fatal("sampling continues while the switcher owns the notch")
	}
	a.appSwitch().SetStateForTest(false, false, false, -1)
	if !a.sysmonWidget().Needed() {
		t.Fatal("sampling did not come back after the preemption")
	}
	_ = now
}

// 浮层关着的时候采样不停，但进程基线不更新：再打开时首帧不能拿关闭期间
// 累计的 CPU 时间除以一个采样间隔（会画出几千个百分点），而是先等一帧
// --，250 ms 后再采一次给真实排行。
func TestSysMonReopenedPopoverWaitsForARealProcDelta(t *testing.T) {
	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	m := a.sysmonWidget()
	a.visible, a.level, a.tab = true, 2, pageTools
	m.SetPopoverOpen(true)
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 20, 50, 1<<20, 1<<20)
	m.Tick(*now) // the waiting frame, no baseline yet
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	if len(m.Snap().TopCPU) == 0 {
		t.Fatalf("the popover never produced a CPU ranking: %+v", m.Snap())
	}

	// Close it and let the counters pile up for a minute of normal sampling.
	m.SetPopoverOpen(false)
	for range 60 {
		stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
		m.Tick(*now)
	}
	m.SetPopoverOpen(true)
	m.Tick(*now) // still inside the quick re-sample window
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	if got := m.Snap().TopCPU; len(got) != 0 {
		t.Fatalf("the reopened popover ranked %+v over the closed period", got)
	}
	if next := m.NextTick(*now); !next.Equal(m.LastSample().Add(apptools.SysMonColdDelta)) {
		t.Fatalf("next sample = %v, want a quick re-sample at %v", next, m.LastSample().Add(apptools.SysMonColdDelta))
	}
	stepFakeSysMon(reader, now, apptools.SysMonColdDelta, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	got := m.Snap().TopCPU
	if len(got) == 0 || got[0].Name != "clang" {
		t.Fatalf("the second frame did not rank by CPU: %+v", got)
	}
	if got[0].CPUPercent > 8*100 {
		t.Fatalf("process CPU = %.0f%%, past anything eight cores can do in one frame", got[0].CPUPercent)
	}
}

// 卡片标题行的内存也要守 MemReady：读不到写 --，不能和卡体里的 -- 自相矛盾。
func TestSysMonCardTitleDashesAFailedMemoryRead(t *testing.T) {
	a, reader, now := makeTestSysMonRakko(t, "zh-Hans", []layout.Card{
		{ID: "sysmon", Span: 2, Rows: 1},
	})
	m := a.sysmonWidget()
	m.SetSampler(sysmon.NewSampler(&auditFailingReader{cpu: reader}))
	a.visible, a.level, a.tab = true, 2, pageTools
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	stepFakeSysMon(reader, now, time.Second, 20, 50, 1<<20, 1<<20)
	m.Tick(*now)
	title := a.sysmonWidget().CardTitle(locales.In("zh-Hans"))
	if strings.Contains(title, "内存 0%") || !strings.Contains(title, "内存 --") {
		t.Fatalf("card title = %q, want a dash for the unread memory", title)
	}
}
