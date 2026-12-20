package tools

// The sysmon hover popover...

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/internal/textfit"
	"rakko/internal/theme"
)

// sysmonPopoverOverlay draws the 300pt hover detail popover over the tools
// page overlay layer so it is never cropped by the grid scroll viewport.
func (p *Page) sysmonPopoverOverlay(live bool) {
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
	l := l10n.Loc()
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

	pop := ui.Column().Key("sysmon-pop").Style(style.Position(style.Absolute), style.Left(popX), style.Top(popY), style.Width(popW), style.Radius(CardRadius), style.Background(surfaceRaise), style.BorderWidth(0.5), style.BorderColor(theme.PopoverEdge), style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: style.RGBA(0, 0, 0, 0.55)}), style.Padding(padV, padH, padV, padH), style.Gap(gap))
	pop.OnHover(func(in bool) {
		if in == p.SysmonPopHovered {
			return
		}
		p.SysmonPopHovered = in
		if in {
			p.SysmonPopOpen = true
		} else if !p.SysmonHoveredThisFrame {
			p.SysmonPopOpen = false
		}
		if p.f != nil {
			p.f.SysMon().SetPopoverOpen(p.SysmonPopOpen)
		}
		p.bumpTick()
	})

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
		ui.Row().Key("pop-hdr").Style(style.Width(style.Fill), style.Height(hdrH), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Row().Key("pop-tabs").Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				tabs := []struct {
					id, label string
				}{
					{settings.SysMonMetricCPU, l.SysMonCPU()},
					{settings.SysMonMetricMem, l.SysMonMem()},
					{settings.SysMonMetricNet, l.SysMonNet()},
				}
				for _, tab := range tabs {
					active := focus == tab.id
					btnAttrs := []style.Attr{style.Height(hdrH), style.Radius(6), style.Padding(0, 7, 0, 7), style.Align(style.Center), style.Justify(style.Center)}
					fg := ink2
					if active {
						btnAttrs = append(btnAttrs, style.Background(fill2))
						fg = ink
					} else {
						btnAttrs = append(btnAttrs, style.Background(style.Transparent), style.Hover(style.Background(fill1)))
					}
					btn := ui.ButtonBase().Key("pop-tab-" + tab.id).Style(btnAttrs...).Label(tab.label)
					btn.Children(func() {
						textfit.FitText(tab.label, 10.5, 600, 68).Style(style.TextColor(fg))
					})
					if p.f != nil {
						btn.OnClick(func() {
							p.f.SysMon().SetFocusTab(tab.id)
							p.notify()
						})
					}
				}
			})
			SysMonFitText(heroStr, 13, 10, 600, "tnum", max(50, innerW-146)).Style(style.TextColor(heroCol))
		})

		// 2. 60s area chart + axis
		ui.Column().Key("pop-chart-grp").Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			SysMonSparkline("pop-chart", chartVals, chartMax, chartCol, true, 1.5).Style(style.Width(style.Fill), style.Height(chartH))
			ui.Row().Key("pop-axis").Style(style.Width(style.Fill), style.Height(11), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				textfit.FitText(l.SysMonWindowAgoSec(SysMonWindowSeconds(a.Settings())), 9.5, 0, 80).Style(style.TextColor(ink3))
				SysMonFitText(peakStr, 9.5, 8.5, 0, "tnum", innerW-76).Style(style.TextColor(ink3))
			})
		})

		// 3. Memory 3-segment bar & breakdown
		ui.Column().Key("pop-mem-grp").Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			memPair := "--"
			memUsedStr := l.SysMonMemUsedLabel("--")
			memCol := ink2
			if snap.MemReady {
				memPair = sysmon.FormatMemPair(snap.MemUsed, snap.MemTotal)
				pctStr := sysmon.FormatPercent(snap.MemPercent)
				memUsedStr = l.SysMonMemUsedLabel(pctStr)
				memCol = SysMonLoadColor(snap.MemPercent, ink2)
			}
			ui.Row().Key("mem-hdr").Style(style.Width(style.Fill), style.Height(13), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				SysMonFitText(l.SysMonMem()+" "+memPair, 10, 8.5, 600, "tnum", innerW-76).Style(style.TextColor(ink2))
				SysMonFitText(memUsedStr, 10, 8.5, 600, "tnum", 70).Style(style.TextColor(memCol))
			})
			ui.Box().Key("mem-seg").Style(style.Width(style.Fill), style.Height(4), style.Radius(2), style.Background(fill2)).Draw(func(p *ui.Painter, r ui.Rect) {
				if !snap.MemReady || snap.MemTotal == 0 {
					return
				}
				tot := float32(snap.MemTotal)
				seg := []struct {
					val uint64
					col style.Color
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
			ui.Row().Key("mem-sub").Style(style.Width(style.Fill), style.Height(11), style.Align(style.Center)).Children(func() {
				SysMonFitText(breakdown, 9.5, 8, 0, "tnum", innerW).Style(style.TextColor(ink3))
			})
		})

		// 4. Disk + optional Battery
		ui.Row().Key("pop-disk").Style(style.Width(style.Fill), style.Height(12), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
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
			SysMonFitText(diskDetail, 9.5, 8, 0, "tnum", innerW-battAvail-6).Style(style.TextColor(ink2))
			if snap.Battery.Present {
				SysMonBatteryBadge("sm-pop-batt", snap.Battery, l, 9.5, 8, 600, battAvail, ink2)
			}
		})

		// 5. Optional Top 3 processes (hidden in 1-row compact mode or when disabled in Settings)
		if showProcs {
			ui.Column().Key("pop-procs").Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
				ui.Box().Key("div").Style(style.Width(style.Fill), style.Height(1), style.Background(fill1), style.Margin(1, 0, 3, 0))
				ui.Row().Key("procs-hdr").Style(style.Width(style.Fill), style.Height(15), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					textfit.FitText(l.SysMonTopProcs(), 10, 600, 120).Style(style.TextColor(ink2))
					ui.Row().Key("sort-tabs").Style(style.Gap(3), style.Align(style.Center)).Children(func() {
						for _, st := range []struct {
							id, label string
						}{
							{settings.SysMonMetricCPU, l.SysMonCPU()},
							{settings.SysMonMetricMem, l.SysMonMem()},
						} {
							active := sortBy == st.id
							btnAttrs := []style.Attr{style.Height(15), style.Radius(4), style.Padding(0, 5, 0, 5), style.Align(style.Center), style.Justify(style.Center)}
							fg := ink3
							if active {
								btnAttrs = append(btnAttrs, style.Background(fill2))
								fg = ink
							}
							btn := ui.ButtonBase().Key("sort-" + st.id).Style(btnAttrs...).Label(l.SysMonTopProcs() + " · " + st.label)
							btn.Children(func() {
								textfit.FitText(st.label, 9.5, 600, 48).Style(style.TextColor(fg))
							})
							if p.f != nil {
								btn.OnClick(func() {
									p.f.SysMon().SetProcSort(st.id)
									p.notify()
								})
							}
						}
					})
				})
				procs := snap.TopCPU
				if sortBy == settings.SysMonMetricMem {
					procs = snap.TopMem
				}
				for i := range 3 {
					ui.Row().Key(fmt.Sprintf("pr-%d", i)).Style(style.Width(style.Fill), style.Height(13), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
						if i < len(procs) {
							pr := procs[i]
							ui.Text(pr.Name).Style(style.SingleLine(true), style.Ellipsis("…"), style.FontSize(10), style.TextColor(ink), style.Grow(1), style.MinWidth(0))
							SysMonFitText(FormatProcMetric(pr, sortBy), 10, 8.5, 500, "tnum", 52).Style(style.TextColor(ink2))
						} else if i == 0 {
							ui.Text("--").Style(style.SingleLine(true), style.FontSize(10), style.TextColor(ink3))
						}
					})
				}
			})
		}
	})

	_ = tentative
	if p.SysmonPopOpen || p.SysmonHoveredThisFrame {
		p.SysmonPopOpen = true
	} else {
		p.SysmonPopHovered = false
	}
	if p.f != nil {
		p.f.SysMon().SetPopoverOpen(p.SysmonPopOpen)
	}
}
