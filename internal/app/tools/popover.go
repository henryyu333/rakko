package tools

// The sysmon hover popover...

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/internal/textfit"
	"rakko/internal/theme"
)

// sysmonPopoverOverlay draws the 300pt hover detail popover over the tools
// page overlay layer so it is never cropped by the grid scroll viewport.
func (p *Page) sysmonPopoverOverlay(c *ui.Context, live bool) {
	a := p.host
	if !live || p.EditingMode || p.Menu != nil || p.Press != nil || p.RS != nil {
		p.SysmonPopOpen = false
		p.SysmonPopHovered = false
		if p.f != nil {
			p.f.SysMon().SetPopoverOpen(false)
		}
		return
	}
	wasOpen := p.SysmonPopOpen
	show := p.SysmonHoveredThisFrame
	tentative := false
	if wasOpen && !show {
		show = true
		tentative = true
	}
	if !show {
		p.SysmonPopHovered = false
		p.SysmonPopOpen = false
		if p.f != nil {
			p.f.SysMon().SetPopoverOpen(false)
		}
		return
	}

	shellW := a.PageShellW()
	shellH := a.PageShellH()
	popW := min(float32(300), max(214, shellW-16))
	if shellW < 420 && p.SysmonCellRect.W > 0 && p.SysmonCellRect.W <= toolColW(1)+1 {
		popW = min(popW, max(214, shellW-p.SysmonCellRect.W-20))
	}
	compact := shellH < 220

	showProcs := !compact && a.Settings().SysMon.ShowTopProcs
	estH := float32(204)
	if compact {
		estH = 120
	} else if !showProcs {
		estH = 142
	}

	cardCX := p.SysmonCellRect.X + p.SysmonCellRect.W/2
	var popX float32
	if cardCX < shellW/2 {
		popX = min(p.SysmonCellRect.X+p.SysmonCellRect.W-4, shellW-popW-8)
	} else {
		popX = max(8, p.SysmonCellRect.X-popW+4)
	}
	popX = min(max(popX, 8), max(8, shellW-popW-8))

	popY := max(float32(p.metrics.BandH+2), min(p.SysmonCellRect.Y, max(float32(p.metrics.BandH+2), shellH-estH-6)))

	var snap sysmon.Snapshot
	var hist sysmon.History
	l := l10n.Loc(c)
	focus := settings.SysMonMetricCPU
	sortBy := settings.SysMonMetricCPU
	if p.f != nil {
		snap, hist = p.f.SysMon().Snapshot()
		focus = p.f.SysMon().ActiveFocusTab()
		sortBy = p.f.SysMon().ActiveProcSort()
	}

	padV, padH, gap := float32(8), float32(12), float32(4)
	chartH := float32(38)
	if compact {
		padV, padH, gap = 7, 10, 3
		chartH = 24
	}
	innerW := popW - 2*padH

	pop := ui.Column(c.Key("sysmon-pop")).Absolute().Left(popX).Top(popY).Width(popW).
		Radius(CardRadius).Background(surfaceRaise).Border(0.5, theme.PopoverEdge).
		Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.55)).
		Padding(padV, padH, padV, padH).Gap(gap)
	_, _, popOver := pop.PointerPosition()

	pop.Children(func() {
		// 1. Focus pills + active reading
		var heroStr string
		heroCol := ink
		var chartVals []float32
		var chartMax float32 = 100
		chartCol := ink.Alpha(0.88)
		var peakStr string

		switch focus {
		case settings.SysMonMetricMem:
			heroStr = SysMonPercentText(snap, snap.MemPercent, false)
			if snap.MemReady {
				heroCol = SysMonLoadColor(snap.MemPercent, ink)
				chartCol = SysMonLoadColor(snap.MemPercent, ink.Alpha(0.88))
				peakStr = l.SysMonPeak(sysmon.FormatPercent(SysMonPeakPct(hist.Mem, snap.MemPercent)))
			} else {
				heroCol = ink2
				peakStr = l.SysMonPeak("--")
			}
			chartVals = hist.Mem
		case settings.SysMonMetricNet:
			if snap.NetReady {
				heroStr = "↓" + sysmon.FormatRate(snap.NetDownBps, false)
				peakStr = l.SysMonPeak(sysmon.FormatRate(SysMonPeakRate(hist.NetDown, snap.NetDownBps), false))
			} else {
				heroStr = "--"
				heroCol = ink2
				peakStr = l.SysMonPeak("--")
			}
			chartVals, chartMax = SysMonNetSeries(hist.NetDown, snap.NetDownBps)
		default:
			heroStr = SysMonPercentText(snap, snap.CPUPercent, true)
			if snap.CPUReady {
				heroCol = SysMonLoadColor(snap.CPUPercent, ink)
				chartCol = SysMonLoadColor(snap.CPUPercent, ink.Alpha(0.88))
				peakStr = l.SysMonPeak(sysmon.FormatPercent(SysMonPeakPct(hist.CPU, snap.CPUPercent)))
			} else {
				heroCol = ink2
				peakStr = l.SysMonPeak("--")
			}
			chartVals = hist.CPU
		}

		hdrH := float32(20)
		if compact {
			hdrH = 18
		}
		ui.Row(c.Key("pop-hdr")).FillWidth().Height(hdrH).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Row(c.Key("pop-tabs")).Gap(3).AlignItems(ui.Center).Children(func() {
				tabs := []struct {
					id, label string
				}{
					{settings.SysMonMetricCPU, l.SysMonCPU()},
					{settings.SysMonMetricMem, l.SysMonMem()},
					{settings.SysMonMetricNet, l.SysMonNet()},
				}
				for _, tab := range tabs {
					active := focus == tab.id
					btn := ui.ButtonBase(c.Key("pop-tab-"+tab.id)).Height(hdrH).Radius(6).
						Padding(0, 7, 0, 7).Center().Label(tab.label)
					fg := ink2
					if active {
						btn.Background(fill2)
						fg = ink
					} else if btn.Hovered() {
						btn.Background(fill1)
						fg = ink
					}
					btn.Children(func() {
						textfit.FitText(c, tab.label, 10.5, 600, 68).TextColor(fg)
					})
					if btn.Clicked() && p.f != nil {
						p.f.SysMon().SetFocusTab(tab.id)
					}
				}
			})
			SysMonFitText(c, heroStr, 13, 10, 600, "tnum", max(50, innerW-146)).TextColor(heroCol)
		})

		// 2. 60s area chart + axis
		ui.Column(c.Key("pop-chart-grp")).FillWidth().Gap(2).Children(func() {
			SysMonSparkline(c, "pop-chart", chartVals, chartMax, chartCol, true, 1.5).FillWidth().Height(chartH)
			ui.Row(c.Key("pop-axis")).FillWidth().Height(11).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				textfit.FitText(c, l.SysMonWindowAgoSec(SysMonWindowSeconds(a.Settings())), 9.5, 0, 80).TextColor(ink3)
				SysMonFitText(c, peakStr, 9.5, 8.5, 0, "tnum", innerW-76).TextColor(ink3)
			})
		})

		// 3. Memory 3-segment bar & breakdown
		ui.Column(c.Key("pop-mem-grp")).FillWidth().Gap(2).Children(func() {
			memPair := "--"
			memUsedStr := l.SysMonMemUsedLabel("--")
			memCol := ink2
			if snap.MemReady {
				memPair = sysmon.FormatMemPair(snap.MemUsed, snap.MemTotal)
				pctStr := sysmon.FormatPercent(snap.MemPercent)
				memUsedStr = l.SysMonMemUsedLabel(pctStr)
				memCol = SysMonLoadColor(snap.MemPercent, ink2)
			}
			ui.Row(c.Key("mem-hdr")).FillWidth().Height(13).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				SysMonFitText(c, l.SysMonMem()+" "+memPair, 10, 8.5, 600, "tnum", innerW-76).TextColor(ink2)
				SysMonFitText(c, memUsedStr, 10, 8.5, 600, "tnum", 70).TextColor(memCol)
			})
			ui.Box(c.Key("mem-seg")).FillWidth().Height(4).Radius(2).Background(fill2).Draw(func(p *ui.Painter, r ui.Rect) {
				if !snap.MemReady || snap.MemTotal == 0 {
					return
				}
				tot := float32(snap.MemTotal)
				seg := []struct {
					val uint64
					col ui.Color
				}{
					{snap.MemApp, ink.Alpha(0.86)},
					{snap.MemWired, ink.Alpha(0.48)},
					{snap.MemCompressed, ink.Alpha(0.24)},
				}
				p.Clip(r, 2, func() {
					x := r.X
					for _, s := range seg {
						if s.val == 0 {
							continue
						}
						sw := r.W * float32(s.val) / tot
						if x+sw > r.X+r.W {
							sw = r.X + r.W - x
						}
						if sw > 0.5 {
							p.Fill(ui.Rect{X: x, Y: r.Y, W: sw, H: r.H}, s.col, 0)
							x += sw
						}
					}
				})
			})
			appStr, wiredStr, compStr := "--", "--", "--"
			if snap.MemReady {
				appStr = sysmon.FormatBytesShort(snap.MemApp)
				wiredStr = sysmon.FormatBytesShort(snap.MemWired)
				compStr = sysmon.FormatBytesShort(snap.MemCompressed)
			}
			breakdown := l10n.OSText(
				l.SysMonMemBreakdown(appStr, wiredStr, compStr),
				l.SysMonMemBreakdownWin(appStr, wiredStr, compStr),
			)
			ui.Row(c.Key("mem-sub")).FillWidth().Height(11).AlignItems(ui.Center).Children(func() {
				SysMonFitText(c, breakdown, 9.5, 8, 0, "tnum", innerW).TextColor(ink3)
			})
		})

		// 4. Disk + optional Battery
		ui.Row(c.Key("pop-disk")).FillWidth().Height(12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			diskDetail := l.SysMonDiskDetail("--", "--", "--")
			if snap.DiskReady {
				diskDetail = l.SysMonDiskDetail(
					sysmon.FormatBytesShort(snap.DiskFree),
					sysmon.FormatRate(snap.DiskReadBps, true),
					sysmon.FormatRate(snap.DiskWriteBps, true),
				)
			}
			battAvail := float32(0)
			if snap.Battery.Present {
				battAvail = 52
			}
			SysMonFitText(c, diskDetail, 9.5, 8, 0, "tnum", innerW-battAvail-6).TextColor(ink2)
			if snap.Battery.Present {
				SysMonBatteryBadge(c, "sm-pop-batt", snap.Battery, l, 9.5, 8, 600, battAvail, ink2)
			}
		})

		// 5. Optional Top 3 processes (hidden in 1-row compact mode or when disabled in Settings)
		if showProcs {
			ui.Column(c.Key("pop-procs")).FillWidth().Gap(1).Children(func() {
				ui.Box(c.Key("div")).FillWidth().Height(1).Background(fill1).Margin(1, 0, 3, 0)
				ui.Row(c.Key("procs-hdr")).FillWidth().Height(15).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					textfit.FitText(c, l.SysMonTopProcs(), 10, 600, 120).TextColor(ink2)
					ui.Row(c.Key("sort-tabs")).Gap(3).AlignItems(ui.Center).Children(func() {
						for _, st := range []struct {
							id, label string
						}{
							{settings.SysMonMetricCPU, l.SysMonCPU()},
							{settings.SysMonMetricMem, l.SysMonMem()},
						} {
							active := sortBy == st.id
							btn := ui.ButtonBase(c.Key("sort-"+st.id)).Height(15).Radius(4).
								Padding(0, 5, 0, 5).Center().Label(l.SysMonTopProcs() + " · " + st.label)
							fg := ink3
							if active {
								btn.Background(fill2)
								fg = ink
							} else if btn.Hovered() {
								fg = ink2
							}
							btn.Children(func() {
								textfit.FitText(c, st.label, 9.5, 600, 48).TextColor(fg)
							})
							if btn.Clicked() && p.f != nil {
								p.f.SysMon().SetProcSort(st.id)
							}
						}
					})
				})
				procs := snap.TopCPU
				if sortBy == settings.SysMonMetricMem {
					procs = snap.TopMem
				}
				for i := range 3 {
					ui.Row(c.Key(fmt.Sprintf("pr-%d", i))).FillWidth().Height(13).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
						if i < len(procs) {
							pr := procs[i]
							ui.Text(c, pr.Name).SingleLine().Ellipsis("…").FontSize(10).
								TextColor(ink).Grow(1).MinWidth(0)
							SysMonFitText(c, FormatProcMetric(pr, sortBy), 10, 8.5, 500, "tnum", 52).TextColor(ink2)
						} else if i == 0 {
							ui.Text(c, "--").SingleLine().FontSize(10).TextColor(ink3)
						}
					})
				}
			})
		}
	})

	if tentative && !popOver {
		p.SysmonPopHovered = false
		p.SysmonPopOpen = false
	} else {
		p.SysmonPopHovered = popOver
		p.SysmonPopOpen = p.SysmonHoveredThisFrame || popOver
	}
	if p.f != nil {
		p.f.SysMon().SetPopoverOpen(p.SysmonPopOpen)
	}
}
