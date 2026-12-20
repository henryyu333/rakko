package tools

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/sysmon"
	"rakko/internal/textfit"
	"rakko/internal/theme"
	"rakko/locales"
)

var sysmonSymbol = symbol(`<path d="M3 12h3.5l2.5-6.5 3.5 13 2.5-6.5H21"/>`)

func SysMonLoadColor(pct float64, base style.Color) style.Color {
	switch {
	case pct >= 90:
		return danger
	case pct >= 75:
		return warning
	default:
		return base
	}
}

func SysMonBatteryColor(b sysmon.BatteryInfo, base style.Color) style.Color {
	if !b.Present {
		return base
	}
	if b.Charging {
		return success
	}
	if b.Percent <= 15 {
		return danger
	}
	return base
}

func SysMonFitText(text string, base, floor float32, weight int, features string, avail float32) ui.Element {
	size := textfit.FitSize(text, weight, features, base, floor, avail)
	el := textfit.FitText(text, size, weight, avail)
	if features != "" {
		el.Style(style.FontFeatures(features))
	}
	return el
}

func SysMonPercentText(snap sysmon.Snapshot, pct float64, cpu bool) string {
	if cpu && !snap.CPUReady {
		return "--"
	}
	if !cpu && !snap.MemReady {
		return "--"
	}
	return sysmon.FormatPercent(pct)
}

// SysMonDiskPercentText uses the disk's own readiness: the memory and CPU
// counters can fail without the disk reading being unavailable.
func SysMonDiskPercentText(snap sysmon.Snapshot) string {
	if !snap.DiskReady {
		return "--"
	}
	return sysmon.FormatPercent(snap.DiskPercent)
}

func SysMonBatteryCompactText(b sysmon.BatteryInfo, l locales.Messages) string {
	pct := sysmon.FormatPercent(float64(b.Percent))
	if b.Charging {
		return "⚡" + pct
	}
	return l.SysMonBatteryShort() + " " + pct
}

func SysMonBatteryBadge(key string, b sysmon.BatteryInfo, l locales.Messages, base, floor float32, weight int, avail float32, baseCol style.Color) ui.Element {
	col := SysMonBatteryColor(b, baseCol)
	pct := sysmon.FormatPercent(float64(b.Percent))
	if b.Charging {
		iw := max(7, base*0.72)
		ih := max(9, base*0.92)
		row := ui.Row().Key(key).Style(style.Gap(2), style.Align(style.Center))
		row.Children(func() {
			ui.Icon(icons.Bolt).Style(style.Width(iw), style.Height(ih), style.TextColor(col))
			SysMonFitText(pct, base, floor, weight, "tnum", max(20, avail-iw-2)).Style(style.TextColor(col))
		})
		return row
	}
	return SysMonFitText(l.SysMonBatteryShort()+" "+pct, base, floor, weight, "tnum", avail).Style(style.TextColor(col))
}

func SysMonNetSeries(hist []uint64, cur uint64) (vals []float32, maxVal float32) {
	if len(hist) == 0 && cur > 0 {
		vals = []float32{float32(cur)}
		return vals, max(float32(cur)*1.15, 1024)
	}
	vals = make([]float32, len(hist))
	var peak uint64
	for i, v := range hist {
		vals[i] = float32(v)
		if v > peak {
			peak = v
		}
	}
	if peak < 1024 {
		peak = 1024
	}
	return vals, float32(peak) * 1.15
}

func SysMonPeakRate(hist []uint64, cur uint64) uint64 {
	peak := cur
	for _, v := range hist {
		if v > peak {
			peak = v
		}
	}
	return peak
}

func SysMonPeakPct(hist []float32, cur float64) float64 {
	peak := cur
	for _, v := range hist {
		if float64(v) > peak {
			peak = float64(v)
		}
	}
	return peak
}

func SysMonSparkline(key string, values []float32, maxVal float32, strokeCol style.Color, showGrid bool, strokeW float32) ui.Element {
	box := ui.Box().Key(key).Style(style.MinHeight(0), style.MinWidth(0))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 1 || r.H <= 1 {
			return
		}
		if showGrid {
			p.Line(r.X, r.Y+0.25, r.X+r.W, r.Y+0.25, 0.5, theme.ChartGrid)
			p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 0.5, theme.ChartGrid)
			p.Line(r.X, r.Y+r.H-0.25, r.X+r.W, r.Y+r.H-0.25, 0.5, theme.ChartBase)
		}
		n := len(values)
		if n == 0 {
			if !showGrid {
				p.Line(r.X, r.Y+r.H-1, r.X+r.W, r.Y+r.H-1, 1, fill2)
			}
			return
		}
		mv := maxVal
		if mv <= 0 {
			mv = 1
		}
		padY := float32(1.5)
		x0, x1 := r.X+0.5, r.X+r.W-0.5
		yBottom := r.Y + r.H - padY
		plotH := max(1, r.H-2*padY)
		yAt := func(v float32) float32 {
			frac := min(max(v/mv, 0), 1)
			return yBottom - frac*plotH
		}
		if n == 1 {
			y := yAt(values[0])
			var area ui.Path
			area.MoveTo(x0, yBottom).LineTo(x0, y).LineTo(x1, y).LineTo(x1, yBottom).Close()
			p.FillPath(&area, strokeCol.Alpha(0.14))
			p.Line(x0, y, x1, y, strokeW, strokeCol)
			return
		}
		var area, line ui.Path
		line.Cap(ui.RoundCap).Join(ui.RoundJoin)
		stepX := (x1 - x0) / float32(n-1)
		firstY := yAt(values[0])
		area.MoveTo(x0, yBottom).LineTo(x0, firstY)
		line.MoveTo(x0, firstY)
		for i := 1; i < n; i++ {
			x := x0 + float32(i)*stepX
			y := yAt(values[i])
			area.LineTo(x, y)
			line.LineTo(x, y)
		}
		area.LineTo(x1, yBottom).Close()
		p.FillPath(&area, strokeCol.Alpha(0.14))
		p.StrokePath(&line, strokeW, strokeCol)
	})
	return box
}

// Card renders Style A「静谧线描 · 实时走势」in 1×1, 2×1, 2×2, and the
// fixed-height 84pt desktop pin shapes.
func (m *SysMon) Card(card ui.Element, w float32, span, rows int, surf Surface) {
	effectiveRows := rows
	if surf == SurfaceDesktop {
		effectiveRows = 1
	}
	snap, hist := m.Snapshot()
	l := l10n.Loc()

	card.Children(func() {
		switch {
		case span <= 1:
			m.card1x1(w, snap, hist, l)
		case effectiveRows >= 2:
			m.card2x2(w, snap, hist, l)
		default:
			m.card2x1(w, snap, hist, l)
		}
	})
}

func (m *SysMon) card1x1(cardW float32, snap sysmon.Snapshot, hist sysmon.History, l locales.Messages) {
	innerW := cardW - 2*CardPad
	metric := m.host.Settings().SysMon.Normalized().PrimaryMetric

	var (
		tag       string
		hero      string
		heroCol   style.Color
		strokeCol style.Color
		series    []float32
		maxVal    float32
		activeDot int
	)
	switch metric {
	case settings.SysMonMetricMem:
		tag = l.SysMonMemShort()
		hero = SysMonPercentText(snap, snap.MemPercent, false)
		heroCol = ink2
		strokeCol = ink.Alpha(0.82)
		if snap.MemReady {
			heroCol = SysMonLoadColor(snap.MemPercent, ink)
			strokeCol = SysMonLoadColor(snap.MemPercent, ink.Alpha(0.85))
		}
		series, maxVal = hist.Mem, 100
		activeDot = 1
	case settings.SysMonMetricNet:
		tag = l.SysMonNetShort()
		if snap.NetReady {
			hero = "↓" + sysmon.FormatRate(snap.NetDownBps, true)
			heroCol = ink
		} else {
			hero = "--"
			heroCol = ink2
		}
		strokeCol = ink.Alpha(0.85)
		series, maxVal = SysMonNetSeries(hist.NetDown, snap.NetDownBps)
		activeDot = 2
	default:
		tag = l.SysMonCPU()
		hero = SysMonPercentText(snap, snap.CPUPercent, true)
		heroCol = ink2
		strokeCol = ink.Alpha(0.82)
		if snap.CPUReady {
			heroCol = SysMonLoadColor(snap.CPUPercent, ink)
			strokeCol = SysMonLoadColor(snap.CPUPercent, ink.Alpha(0.85))
		}
		series, maxVal = hist.CPU, 100
		activeDot = 0
	}

	ui.Column().Key("sm-1x1").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(CardPad), style.Justify(style.SpaceBetween)).Children(func() {
		ui.Row().Key("sm-1x1-top").Style(style.Width(style.Fill), style.Height(15), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			textfit.FitText(tag, 10.5, 600, max(20, innerW-22)).Style(style.TextColor(ink2))
			ui.Row().Key("sm-1x1-dots").Style(style.Gap(3), style.Align(style.Center)).Children(func() {
				for i := range 3 {
					dotCol := fill3
					if i == activeDot {
						dotCol = ink
					}
					ui.Box().Key(fmt.Sprintf("d%d", i)).Style(style.Width(3.5), style.Height(3.5), style.Radius(2), style.Background(dotCol))
				}
			})
		})
		SysMonSparkline("sm-1x1-spark", series, maxVal, strokeCol, false, 1.5).Style(style.Width(style.Fill), style.Height(23))
		ui.Row().Key("sm-1x1-bot").Style(style.Width(style.Fill), style.Height(22), style.Align(style.End)).Children(func() {
			SysMonFitText(hero, 19, 10.5, 600, "tnum", innerW).Style(style.TextColor(heroCol))
		})
	})
}

func (m *SysMon) card2x1(cardW float32, snap sysmon.Snapshot, hist sysmon.History, l locales.Messages) {
	innerW := cardW - 2*CardPad
	colGap := float32(10)
	colW := (innerW - colGap) / 2

	cpuStr := SysMonPercentText(snap, snap.CPUPercent, true)
	cpuCol := ink2
	cpuStroke := ink.Alpha(0.82)
	if snap.CPUReady {
		cpuCol = SysMonLoadColor(snap.CPUPercent, ink)
		cpuStroke = SysMonLoadColor(snap.CPUPercent, ink.Alpha(0.85))
	}

	memStr := SysMonPercentText(snap, snap.MemPercent, false)
	memCol := ink2
	memStroke := ink.Alpha(0.68)
	if snap.MemReady {
		memCol = SysMonLoadColor(snap.MemPercent, ink)
		memStroke = SysMonLoadColor(snap.MemPercent, ink.Alpha(0.78))
	}

	netStr := "↓-- ↑--"
	if snap.NetReady {
		netStr = "↓" + sysmon.FormatRate(snap.NetDownBps, true) + " ↑" + sysmon.FormatRate(snap.NetUpBps, true)
	}

	var rightStr string
	rightCol := ink2
	rightAvail := float32(54)
	if snap.Battery.Present {
		rightStr = SysMonBatteryCompactText(snap.Battery, l)
		rightCol = SysMonBatteryColor(snap.Battery, ink2)
		rightAvail = 50
	} else {
		if snap.DiskReady {
			rightStr = l.SysMonDiskShort() + " " + sysmon.FormatPercent(snap.DiskPercent)
			rightCol = SysMonLoadColor(snap.DiskPercent, ink2)
		} else {
			rightStr = l.SysMonDiskShort() + " --"
		}
		rightAvail = 58
	}

	ui.Column().Key("sm-2x1").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(CardPad), style.Justify(style.SpaceBetween)).Children(func() {
		ui.Row().Key("sm-2x1-twins").Style(style.Width(style.Fill), style.Height(45), style.Gap(colGap)).Children(func() {
			drawTwin := func(key, label, val string, valCol, lineCol style.Color, series []float32) {
				ui.Column().Key(key).Style(style.Width(colW), style.Height(style.Fill), style.Justify(style.SpaceBetween)).Children(func() {
					ui.Row().Key("hdr").Style(style.Width(style.Fill), style.Height(15), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						valW := float32(36)
						textfit.FitText(label, 10.5, 600, max(20, colW-valW-4)).Style(style.TextColor(ink2))
						SysMonFitText(val, 12.5, 9.5, 600, "tnum", valW).Style(style.TextColor(valCol))
					})
					SysMonSparkline("sp", series, 100, lineCol, false, 1.5).Style(style.Width(style.Fill), style.Height(26))
				})
			}
			drawTwin("cpu", l.SysMonCPU(), cpuStr, cpuCol, cpuStroke, hist.CPU)
			drawTwin("mem", l.SysMonMemShort(), memStr, memCol, memStroke, hist.Mem)
		})
		ui.Row().Key("sm-2x1-foot").Style(style.Width(style.Fill), style.Height(14), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			leftAvail := max(40, innerW-rightAvail-6)
			SysMonFitText(netStr, 10, 8.5, 500, "tnum", leftAvail).Style(style.TextColor(ink2))
			if snap.Battery.Present {
				SysMonBatteryBadge("sm-2x1-batt", snap.Battery, l, 10, 8.5, 600, rightAvail, ink2)
			} else {
				SysMonFitText(rightStr, 10, 8.5, 600, "tnum", rightAvail).Style(style.TextColor(rightCol))
			}
		})
	})
}

func (m *SysMon) card2x2(cardW float32, snap sysmon.Snapshot, hist sysmon.History, l locales.Messages) {
	innerW := cardW - 2*CardPad

	cpuStr := SysMonPercentText(snap, snap.CPUPercent, true)
	cpuCol := ink2
	cpuStroke := ink.Alpha(0.88)
	if snap.CPUReady {
		cpuCol = SysMonLoadColor(snap.CPUPercent, ink)
		cpuStroke = SysMonLoadColor(snap.CPUPercent, ink.Alpha(0.9))
	}

	memPair := "--"
	memValCol := ink2
	memFillCol := progress
	memFrac := float32(0)
	if snap.MemReady {
		memPair = sysmon.FormatMemPair(snap.MemUsed, snap.MemTotal)
		memValCol = SysMonLoadColor(snap.MemPercent, ink)
		memFillCol = SysMonLoadColor(snap.MemPercent, progress)
		memFrac = min(max(float32(snap.MemPercent/100), 0), 1)
	}

	netStr := "↓--  ↑--"
	if snap.NetReady {
		netStr = "↓" + sysmon.FormatRate(snap.NetDownBps, false) + "  ↑" + sysmon.FormatRate(snap.NetUpBps, false)
	}

	ui.Column().Key("sm-2x2").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(CardPad), style.Justify(style.SpaceBetween)).Children(func() {
		// Section 1: CPU 60s area chart
		ui.Column().Key("sm-2x2-cpu").Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
			ui.Row().Key("hdr").Style(style.Width(style.Fill), style.Height(20), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				textfit.FitText(l.SysMonCPU(), 11, 600, 48).Style(style.TextColor(ink2))
				SysMonFitText(cpuStr, 18, 13, 600, "tnum", innerW-54).Style(style.TextColor(cpuCol))
			})
			SysMonSparkline("chart", hist.CPU, 100, cpuStroke, true, 1.5).Style(style.Width(style.Fill), style.Height(48))
		})

		// Section 2: Memory progress bar
		ui.Column().Key("sm-2x2-mem").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			ui.Row().Key("hdr").Style(style.Width(style.Fill), style.Height(14), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				textfit.FitText(l.SysMonMem(), 10.5, 600, 62).Style(style.TextColor(ink2))
				SysMonFitText(memPair, 10.5, 8.5, 600, "tnum", innerW-68).Style(style.TextColor(memValCol))
			})
			track := ui.Box().Key("rail").Style(style.Width(style.Fill), style.Height(4), style.Radius(2), style.Background(fill2))
			if memFrac > 0 {
				track.Children(func() {
					ui.Box().Key("fill").Style(style.Height(4), style.Width(max(2, innerW*memFrac)), style.Radius(2), style.Background(memFillCol))
				})
			}
		})

		// Section 3: Network throughput
		ui.Row().Key("sm-2x2-net").Style(style.Width(style.Fill), style.Height(14), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			textfit.FitText(l.SysMonNet(), 10.5, 600, 56).Style(style.TextColor(ink2))
			SysMonFitText(netStr, 10.5, 8.5, 500, "tnum", innerW-62).Style(style.TextColor(ink))
		})

		// Section 4: Disk + optional Battery
		ui.Row().Key("sm-2x2-foot").Style(style.Width(style.Fill), style.Height(14), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			if snap.Battery.Present {
				diskLeft := l.SysMonDiskShort() + " --"
				if snap.DiskReady {
					diskLeft = l.SysMonDiskShort() + " " + l.SysMonDiskFree(sysmon.FormatBytesShort(snap.DiskFree))
				}
				SysMonFitText(diskLeft, 10, 8.5, 500, "tnum", innerW-58).Style(style.TextColor(ink2))
				SysMonBatteryBadge("sm-2x2-batt", snap.Battery, l, 10, 8.5, 600, 52, ink2)
			} else {
				diskLeft := l.SysMonDisk() + " --"
				diskRight := "--"
				diskCol := ink2
				if snap.DiskReady {
					diskLeft = l.SysMonDisk() + " " + l.SysMonDiskFree(sysmon.FormatBytesShort(snap.DiskFree))
					diskRight = sysmon.FormatPercent(snap.DiskPercent)
					diskCol = SysMonLoadColor(snap.DiskPercent, ink2)
				}
				SysMonFitText(diskLeft, 10, 8.5, 500, "tnum", innerW-48).Style(style.TextColor(ink2))
				SysMonFitText(diskRight, 10, 8.5, 600, "tnum", 42).Style(style.TextColor(diskCol))
			}
		})
	})
}

// SysMonWindowSeconds is how much time the 60-sample chart covers at the
// configured interval: the axis label must follow the interval, or a 2 s
// setting still claims "60s ago".
func SysMonWindowSeconds(s settings.Settings) int {
	interval := 1
	if s.SysMon.IntervalSec == 2 {
		interval = 2
	}
	return sysmon.HistoryCap * interval
}

// WingsSize is the closed resting sysmon wings' shell size: the anchor plus
// one visible wing on each side, matching the live charging/timer wings.
func (m *SysMon) WingsSize() (w, h float32) {
	baseW, baseH := m.host.AnchorSize()
	return baseW + 2*float32(m.host.LiveWingWidth()), baseH + NPWingsBody
}

func (m *SysMon) wingText(metric string, snap sysmon.Snapshot, l locales.Messages) (string, style.Color) {
	switch metric {
	case settings.SysMonWingMem:
		txt := l.SysMonMemShort() + " " + SysMonPercentText(snap, snap.MemPercent, false)
		col := ink
		if snap.MemReady {
			col = SysMonLoadColor(snap.MemPercent, ink)
		}
		return txt, col
	case settings.SysMonWingNetDown:
		if !snap.NetReady {
			return "↓--", ink
		}
		return "↓" + sysmon.FormatRate(snap.NetDownBps, true), ink
	case settings.SysMonWingNetBoth:
		if !snap.NetReady {
			return "↓-- ↑--", ink
		}
		return "↓" + sysmon.FormatRate(snap.NetDownBps, true) + " ↑" + sysmon.FormatRate(snap.NetUpBps, true), ink
	case settings.SysMonWingDisk:
		txt := l.SysMonDiskShort() + " " + SysMonDiskPercentText(snap)
		col := ink
		if snap.DiskReady {
			col = SysMonLoadColor(snap.DiskPercent, ink)
		}
		return txt, col
	case settings.SysMonWingBattery:
		if snap.Battery.Present {
			return SysMonBatteryCompactText(snap.Battery, l), SysMonBatteryColor(snap.Battery, ink)
		}
		// Desktops without a battery fall back gracefully to Disk instead of blank space.
		return m.wingText(settings.SysMonWingDisk, snap, l)
	default:
		txt := l.SysMonCPU() + " " + SysMonPercentText(snap, snap.CPUPercent, true)
		col := ink
		if snap.CPUReady {
			col = SysMonLoadColor(snap.CPUPercent, ink)
		}
		return txt, col
	}
}

// Wings draws Style 1「纯净数字」in the closed notch / dynamic island wings,
// strictly outside the hardware notch cutout.
func (m *SysMon) Wings(shellW, shellH, k float32) {
	s := m.host.Settings().SysMon.Normalized()
	snap, _ := m.Snapshot()
	l := l10n.Loc()
	leftText, leftCol := m.wingText(s.WingLeft, snap, l)
	rightText, rightCol := m.wingText(s.WingRight, snap, l)

	padBottom := float32(NPWingsBody)
	var wingMaxW float32
	if m.host.Island() {
		padBottom = 0
		wingMaxW = max(60, (shellW-2*liveWingPad-12)/2)
	} else {
		wingMaxW = max(56, float32(m.host.LiveWingWidth()-liveWingPad-4))
	}

	row := ui.Row().Key("sysmon-wings").Style(style.Width(shellW), style.Height(shellH), style.Padding(0, liveWingPad, padBottom, liveWingPad), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Opacity(min(max(k*k, 0), 1))).
		Label(l.SysMonWingLabel(leftText, rightText))
	row.Children(func() {
		ui.Row().Key("sm-wing-l").Style(style.Width(wingMaxW), style.Align(style.Center), style.Justify(style.Start)).Children(func() {
			if s.WingLeft == settings.SysMonWingBattery && snap.Battery.Present {
				SysMonBatteryBadge("sm-wl-batt", snap.Battery, l, 11.5, 8.5, 600, wingMaxW, ink)
			} else {
				SysMonFitText(leftText, 11.5, 8.5, 600, "tnum", wingMaxW).Style(style.TextColor(leftCol))
			}
		})
		ui.Row().Key("sm-wing-r").Style(style.Width(wingMaxW), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			if s.WingRight == settings.SysMonWingBattery && snap.Battery.Present {
				SysMonBatteryBadge("sm-wr-batt", snap.Battery, l, 11.5, 8.5, 600, wingMaxW, ink)
			} else {
				SysMonFitText(rightText, 11.5, 8.5, 600, "tnum", wingMaxW).Style(style.TextColor(rightCol))
			}
		})
	})
	row.OnClick(func() {
		m.host.GoHome()
	})
}

// SysMonSymbol is the catalogue's system-monitor mark.
var SysMonSymbol = sysmonSymbol
