package tools

// 每周简报页（design/explore/notch-apps-brief-prototype.html）：从首页的
// 「上周简报」进来，560 × 600 的阅读尺寸，前后周切换。三段：应用使用
// （活跃 / 停留两种口径，须用户同意后才有数据）、AI 使用（只读本机日志，
// 费用是估算）、用 Rakko 完成（文件转换、框选文字、托盘取出）。
//
// 缺失的时段保持未知：没有采样的那一天不画柱、不当成 0；整周没有数据时
// 只说明还没有记录。统计文件损坏或写不进时照实说，原文件保留。各口径只存
// 每日汇总，不存应用切换的时间线。

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/textfit"
	"rakko/internal/weekly"
	"rakko/locales"
)

const (
	weeklyPageW  = 560 // the report's reading width
	weeklyPageH  = 600 // the shell height it asks for
	weeklyHeadH  = 36
	weeklyFootH  = 28
	weeklyInnerX = 20
)

// WeeklySymbol is the ear icon and the home entry's mark: a bar chart.
var WeeklySymbol = weeklySymbol

var (
	// weeklySymbol is the ear icon and the home entry's mark: a bar chart.
	weeklySymbol = symbol(`<path d="M4 20v-6M9 20V9M14 20V5M19 20v-4M2.5 20h19"/>`)
	weeklyLeft   = symbol(`<path d="M14.5 6l-6 6 6 6"/>`)
	weeklyRight  = symbol(`<path d="M9.5 6l6 6-6 6"/>`)
	weeklyShield = symbol(`<path d="M12 3l7 3v5c0 5-3 8.5-7 10-4-1.5-7-5-7-10V6z"/>`)
	weeklyDots   = symbol(`<circle cx="6" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="18" cy="12" r="1.5"/>`)
)

// The report draws its data in the panel's neutral inks, as the prototype
// does: one series in ink2, a ranking in the same ink, and a tool's share
// stepped down from it. The page keeps the accent for its one action.
var weeklyToolSteps = []float32{0.88, 0.62, 0.44, 0.3, 0.2, 0.14}

// --- the shell's page entry ---------------------------------------------

// Label is the tooltip and accessible name of the page icon.
func (f *Weekly) Label() string { return f.host.Loc().WeeklyPageTitle() }

// Title is the back row's plain page name.
func (f *Weekly) Title() string { return f.host.Loc().WeeklyPageTitle() }

// Enabled keeps the page registered; the report has no switch of its own.
func (f *Weekly) Enabled() bool { return true }

// FullBleed means the page owns the whole page area.
func (f *Weekly) FullBleed() bool { return true }

// Navless keeps the page out of the icon strip.
func (f *Weekly) Navless() bool { return true }

// Width and Height are the report's reading size.
func (f *Weekly) Width() float32  { return weeklyPageW }
func (f *Weekly) Height() float32 { return weeklyPageH }

// Icon is the ear icon.
func (f *Weekly) Icon(_ bool) ui.Element {
	return ui.Icon(weeklySymbol)
}

// Actions is the back row's right side; the report has none.
func (f *Weekly) Actions() []ui.Element { return nil }

// Body draws the reading page: a header with the week picker, the report in
// a scroll box, and the local-only footer. w and h are the page area the
// shell gives it.
func (f *Weekly) Body(w, h float32, live bool) ui.Element {
	c := ui.Current()
	now := c.Now()
	if live && f.Visible(now) {
		f.maybeScan(now)
	}
	col := ui.Column().Key("weekly").Style(s.Width(w), s.Height(h))
	col.Children(func() {
		f.header(w, now)
		scrollH := h - weeklyHeadH - weeklyFootH
		if scrollH < 80 {
			scrollH = 80
		}
		f.report(w, scrollH, now)
		f.footer(w)
	})
	return col
}

// header is the 每周简报 title and the week stepper.
func (f *Weekly) header(w float32, now time.Time) {
	c := ui.Current()
	l := l10n.TLoc()
	start := f.weekFor(now)
	ui.Row().Key("weekly-head").Style(s.Width(w), s.Height(weeklyHeadH), s.Padding(0, weeklyInnerX, 0, weeklyInnerX), s.Align(s.Center), s.Gap(8)).Children(func() {
		f.host.PanelLabel("weekly-title", l.WeeklyPageTitle(), 15, 650).Style(s.TextColor(ink))
		ui.Box().Key("weekly-head-gap").Style(s.Grow(1))
		f.navButton("weekly-prev", weeklyLeft, l.WeeklyPrevWeek(), start.After(f.oldestWeek(now)), func() {
			f.setWeek(now, start.AddDate(0, 0, -7))
		})
		f.host.PanelLabel("weekly-range", weeklyWeekLabel(c.Locale(), start, now), 11, 0).
			Style(s.TextColor(ink2), s.Width(200), s.TextAlign(s.Center))
		f.navButton("weekly-next", weeklyRight, l.WeeklyNextWeek(), start.Before(weekly.WeekStart(now)), func() {
			f.setWeek(now, start.AddDate(0, 0, 7))
		})
	})
}

// navButton is a 22pt stepper arrow; a disabled step keeps its box but
// takes no press and reads dimmer.
func (f *Weekly) navButton(key string, icon *ui.SVG, label string, on bool, press func()) {
	attrs := []s.Attr{s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center)}
	if on {
		attrs = append(attrs, s.Hover(s.Background(fill2)))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label).Tooltip(label).Disabled(!on)
	b.Children(func() {
		col := ink3
		if on {
			col = ink2
		}
		ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(col))
	})
	if on {
		b.OnClick(press)
	}
}

// report is the scrolling content: warning, app use, AI use, Rakko
// completions. Every section draws its own heading and rule so the scroll
// stays one column.
func (f *Weekly) report(w, h float32, now time.Time) {
	start := f.weekFor(now)
	wk := weekly.Week{Start: start}
	if f.store != nil {
		wk = f.store.Week(start)
	}
	ui.ScrollView().Key("weekly-scroll").Style(s.Width(w), s.Height(h)).TrackScroll(f.scroll).
		Label(l10n.TLoc().WeeklyScrollLabel()).Children(func() {
		inner := w - 2*weeklyInnerX
		ui.Column().Key("weekly-body").Style(s.Width(w), s.Padding(8, weeklyInnerX, 16, weeklyInnerX)).Children(func() {
			if note := f.storageNote(); note != "" {
				ui.Row().Key("weekly-storage").Style(s.Width(inner), s.Gap(7), s.Align(s.Start), s.Margin(0, 0, 10, 0)).Children(func() {
					ui.Icon(icons.Warn).Style(s.Width(13), s.Height(13), s.TextColor(warning), s.Margin(1, 0, 0, 0))
					ui.Text(note).Style(s.FontSize(10.5), s.TextColor(warning), s.MaxWidth(inner-20))
				})
			}
			f.usageSection(inner, wk, now)
			f.rule(inner, "usage-ai")
			f.aiSection(inner, now)
			f.rule(inner, "ai-rakko")
			f.rakkoSection(inner, wk)
		})
	})
}

// rule is the hairline between report sections; key names the two sections
// it separates so the two rules never share layout state.
func (f *Weekly) rule(w float32, key string) {
	ui.Box().Key("weekly-rule-"+key).Style(s.Width(w), s.Height(1), s.Background(fill1), s.Margin(14, 0, 14, 0))
}

// storageNote says why the history is not being written, honestly: the
// original file is preserved and nothing is deleted.
func (f *Weekly) storageNote() string {
	l := l10n.TLoc()
	if f.store != nil && f.store.Corrupt() {
		return l.WeeklyStoreCorrupt()
	}
	if f.store != nil && f.store.SaveErr() != nil {
		return l.WeeklyStoreSaveFailed()
	}
	if f.storeErr != nil {
		return l.WeeklyStoreCorrupt()
	}
	return ""
}

// --- App use ------------------------------------------------------------

// usageSection is the two-measure app usage block.
func (f *Weekly) usageSection(w float32, wk weekly.Week, now time.Time) {
	l := l10n.TLoc()
	ui.Column().Key("weekly-usage").Style(s.Width(w), s.Margin(0, 0, 0, 0)).Children(func() {
		ui.Row().Key("weekly-usage-head").Style(s.Width(w), s.Height(20), s.Align(s.Center)).Children(func() {
			f.host.PanelLabel("weekly-usage-name", l10n.OSText(l.WeeklyMacSection(), l.WeeklyMacSectionWin()), 12, 600).Style(s.TextColor(ink2))
			ui.Box().Key("weekly-usage-gap").Style(s.Grow(1))
			if f.consent() {
				f.modeSeg()
			}
		})
		if !f.consent() {
			f.consentBlock(w)
			return
		}
		if !wk.Sampled {
			ui.Column().Key("weekly-usage-empty").Style(s.Width(w), s.Margin(40, 0, 0, 0), s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Icon(weeklySymbol).Style(s.Width(24), s.Height(24), s.TextColor(ink3))
				f.host.PanelLabel(nil, l.WeeklyEmptyTitle(), 13, 550).Style(s.TextColor(ink))
				ui.Text(l.WeeklyEmptyBody()).Style(s.FontSize(11), s.TextColor(ink3), s.MaxWidth(420), s.TextAlign(s.Center))
			})
			return
		}
		f.usageMetric(w, wk, now)
		f.barChart(w, wk)
		f.appRows(w, wk)
		ui.Text(l.WeeklyCoverageNote()).Style(s.FontSize(10), s.TextColor(ink3), s.MaxWidth(w), s.Margin(12, 0, 0, 0))
	})
}

// modeSeg is the 活跃 / 停留 picker, drawn with the same segmented track as
// the AI 用量 page's range picker. Each half explains its measure on hover,
// so the definition stays off the page itself.
func (f *Weekly) modeSeg() {
	l := l10n.TLoc()
	ui.Row().Key("weekly-mode").Style(s.Background(fill1), s.Radius(6), s.Padding(1, 1, 1, 1), s.Gap(1)).Children(func() {
		for _, m := range []weekly.Metric{weekly.MetricActive, weekly.MetricResident} {
			name := l.WeeklyModeActive()
			key := "active"
			if m == weekly.MetricResident {
				name = l.WeeklyModeResident()
				key = "resident"
			}
			on := f.metric == m
			attrs := []s.Attr{s.Radius(4), s.Padding(1, 4, 1, 4)}
			if on {
				attrs = append(attrs, s.Background(fill2))
			}
			b := ui.ButtonBase().Key("weekly-mode-" + key).Style(attrs...).
				Label(name).Description(l.WeeklySamplingNote())
			b.Children(func() {
				col := ink3
				if on {
					col = ink
				}
				f.host.PanelLabel(nil, name, 9.5, 600).Style(s.TextColor(col))
			})
			b.OnClick(func() {
				if f.metric == m {
					return
				}
				f.metric = m
				f.host.InvalidatePanel()
			})
		}
	})
}

// consentBlock is the report's ask: nothing is sampled until the user
// turns it on here, and the explanation says exactly what is and is not
// stored.
func (f *Weekly) consentBlock(w float32) {
	l := l10n.TLoc()
	ui.Column().Key("weekly-consent").Style(s.Width(w), s.Margin(10, 0, 0, 0), s.Gap(9)).Children(func() {
		ui.Row().Key("weekly-consent-head").Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(weeklySymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink3))
			f.host.PanelLabel(nil, l.WeeklyConsentTitle(), 12, 600).Style(s.TextColor(ink))
		})
		textfit.PanelLines(l10n.OSText(l.WeeklyConsentBody(), l.WeeklyConsentBodyWin()), 11, 0).Style(s.TextColor(ink2), s.MaxWidth(w))
		ui.Row().Key("weekly-consent-actions").Children(func() {
			b := ui.ButtonBase().Key("weekly-enable").Style(s.Height(24), s.Radius(12), s.Padding(0, 12, 0, 12), s.Background(accent), s.Align(s.Center), s.Justify(s.Center)).Label(l.WeeklyConsentEnable())
			b.Children(func() {
				ui.Text(l.WeeklyConsentEnable()).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(600), s.TextColor(ink))
			})
			b.OnClick(func() {
				f.setStats(true)
			})
		})
	})
}

// usageMetric is the selected measure's total and, when both weeks were
// measured, its comparison with the week before.
func (f *Weekly) usageMetric(w float32, wk weekly.Week, now time.Time) {
	l := l10n.TLoc()
	total := weekly.WeekTotal(wk, f.metric)
	value, unit := weeklyUnitValue(total, l)
	ui.Row().Key("weekly-metric").Style(s.Width(w), s.Margin(12, 0, 0, 0), s.Align(s.End), s.Gap(12)).Children(func() {
		f.host.PanelLabel("weekly-metric-value", value, 29, 620).Style(s.TextColor(ink))
		f.host.PanelLabel(nil, unit, 12, 0).Style(s.TextColor(ink2), s.Margin(0, 0, 4, 0))
		if wk.Start.Before(weekly.WeekStart(now)) {
			if prev, ok := f.previousWeek(now); ok {
				before := weekly.WeekTotal(prev, f.metric)
				f.host.PanelLabel(nil, weeklyCompare(before, total, l), 10, 0).Style(s.TextColor(ink3), s.Margin(0, 0, 5, 0))
			}
		}
	})
}

// previousWeek is the week before the one on screen, when this store has
// any samples there: without both weeks a comparison would invent a zero.
func (f *Weekly) previousWeek(now time.Time) (weekly.Week, bool) {
	if f.store == nil {
		return weekly.Week{}, false
	}
	prev := f.store.Week(f.weekFor(now).AddDate(0, 0, -7))
	return prev, prev.Sampled
}

// barChart draws one bar per day for the selected measure. A day without
// samples draws only the baseline dash and says 未记录 on hover: missing
// time is never drawn as zero.
func (f *Weekly) barChart(w float32, wk weekly.Week) {
	c := ui.Current()
	l := l10n.TLoc()
	var maxV time.Duration
	values := make([]time.Duration, 7)
	for i := range wk.Days {
		values[i] = weekly.DayTotal(wk.Days[i], f.metric)
		if values[i] > maxV {
			maxV = values[i]
		}
	}
	if maxV <= 0 {
		maxV = time.Hour
	}
	ui.Row().Key("weekly-chart").Style(s.Width(w), s.Height(96), s.Margin(14, 0, 0, 0), s.Gap(6), s.Align(s.End)).Children(func() {
		for i := range wk.Days {
			day := wk.Days[i]
			label := weeklyDayLabel(c.Locale(), l, day, values[i])
			col := ui.Column().Key("weekly-day-"+strconv.Itoa(i)).Style(s.Grow(1), s.Height(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(5)).Label(label)
			col.Tooltip(label)
			col.Children(func() {
				area := ui.Column().Key("area").Style(s.Width(26), s.Height(70), s.Justify(s.End), s.Align(s.Center), s.Gap(2))
				area.Children(func() {
					switch {
					case !day.Sampled:
						ui.Box().Key("dash").Style(s.Width(12), s.Height(2), s.Radius(1), s.Background(fill3))
					case values[i] > 0:
						barH := float32(float64(values[i])/float64(maxV)) * 64
						barH = max(2, barH)
						ui.Box().Key("bar").Style(s.Width(24), s.Height(barH), s.Radius(3), s.Background(ink2))
					}
					// One hairline under each day grounds the bars, as the
					// AI usage chart's baseline does.
					ui.Box().Key("base").Style(s.Width(26), s.Height(1), s.Background(fill2))
				})
				f.host.PanelLabel(nil, weeklyWeekday(c.Locale(), day.Date), 9, 0).Style(s.TextColor(ink3))
			})
		}
	})
}

// appRows are the week's busiest apps under the chart, at most five, with
// the rest folded into 其他应用. Only apps with time in the selected
// measure appear: a zero row would claim the measure says something about
// them when it does not.
func (f *Weekly) appRows(w float32, wk weekly.Week) {
	l := l10n.TLoc()
	type row struct {
		app weekly.AppReport
		v   time.Duration
	}
	rows := make([]row, 0, len(wk.Apps))
	for _, a := range wk.Apps {
		if v := weekly.AppTotal(a, f.metric); v > 0 {
			rows = append(rows, row{app: a, v: v})
		}
	}
	if len(rows) == 0 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].v != rows[j].v {
			return rows[i].v > rows[j].v
		}
		return weeklyAppName(rows[i].app) < weeklyAppName(rows[j].app)
	})
	const maxRows = 5
	shown := rows
	var other weekly.AppReport
	if len(rows) > maxRows {
		shown = rows[:maxRows]
		for _, r := range rows[maxRows:] {
			other.Active += r.app.Active
			other.Resident += r.app.Resident
		}
	}
	maxV := shown[0].v
	if v := weekly.AppTotal(other, f.metric); v > maxV {
		maxV = v
	}
	ui.Column().Key("weekly-apps").Style(s.Width(w), s.Margin(14, 0, 0, 0), s.Gap(8)).Children(func() {
		for _, r := range shown {
			f.appRow(w, r.app.BundleID, weeklyAppName(r.app), r.v, maxV)
		}
		if v := weekly.AppTotal(other, f.metric); v > 0 {
			f.appRow(w, "", l.WeeklyAppsOther(), v, maxV)
		}
	})
}

// appRow is one app line: icon, name, a 3pt track and its time.
func (f *Weekly) appRow(w float32, bundle, name string, value, maxV time.Duration) {
	l := l10n.TLoc()
	frac := float32(0)
	if maxV > 0 {
		frac = float32(float64(value) / float64(maxV))
	}
	frac = min(1, max(0, frac))
	ui.Row().Key("weekly-app-"+bundle+name).Style(s.Width(w), s.Height(20), s.Gap(9), s.Align(s.Center)).
		Label(name + " · " + weeklyHM(value, l)).Children(func() {
		if bundle != "" {
			if bmp := f.host.ClipAppIcon(bundle); bmp != nil {
				ui.Image(bmp).Key("icon").Style(s.Width(18), s.Height(18), s.Radius(4))
			} else {
				ui.Row().Key("icon").Style(s.Width(18), s.Height(18), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.Background(fill1)).Children(func() {
					ui.Icon(icons.AppGlyph).Style(s.Width(11), s.Height(11), s.TextColor(ink3))
				})
			}
		} else {
			ui.Row().Key("icon").Style(s.Width(18), s.Height(18), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(weeklyDots).Style(s.Width(14), s.Height(14), s.TextColor(ink3))
			})
		}
		ui.Text(name).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink2), s.Width(130), s.Ellipsis("…"))
		ui.Box().Key("track").Style(s.Grow(1), s.MinWidth(0), s.Height(3), s.Radius(2), s.Background(fill3)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if frac > 0 {
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, ink2, 2)
				}
			})
		f.host.PanelLabel(nil, weeklyHM(value, l), 10, 0).Style(s.TextColor(ink3), s.Width(64), s.TextAlign(s.End))
	})
}

// --- AI use -------------------------------------------------------------

// aiSection reports the week's local token use and price estimate. It
// never fetches a quota: the numbers come from the logs on this Mac, so a
// missing source is said out loud instead of drawn as zero.
func (f *Weekly) aiSection(w float32, now time.Time) {
	l := l10n.TLoc()
	start := f.weekFor(now)
	same := f.aiHave && f.aiWeek.Equal(start)
	ui.Column().Key("weekly-ai").Style(s.Width(w)).Children(func() {
		ui.Row().Key("weekly-ai-head").Style(s.Width(w), s.Height(20), s.Align(s.Center)).Children(func() {
			f.host.PanelLabel("weekly-ai-name", l.WeeklyAiSection(), 12, 600).Style(s.TextColor(ink2))
			ui.Box().Key("gap").Style(s.Grow(1))
			f.host.PanelLabel(nil, l.WeeklyAiLocal(), 10, 0).Style(s.TextColor(ink3))
		})
		switch {
		case f.scanBusy.Load() && !same:
			// A fresh week is being read; this week has no usable answer
			// yet, so do not show another week's numbers or an old error.
			f.aiNote(w, l.WeeklyAiScanning())
		case f.scanWeek.Equal(start) && f.aiErr != nil:
			f.aiNote(w, l.WeeklyAiScanFailed())
			if msg := strings.TrimSpace(f.aiErr.Error()); msg != "" {
				ui.Text(msg).Style(s.FontSize(9.5), s.TextColor(ink3), s.MaxWidth(w), s.Margin(4, 0, 0, 0))
			}
		case !same:
			// No summary for this week yet: the picker just moved and
			// the scan has not started.
			f.aiNote(w, l.WeeklyAiScanning())
		case f.aiSummary.Total.Empty() && len(f.aiFailed) > 0:
			f.aiNote(w, l.WeeklyAiSourcesUnreadable(len(f.aiFailed)))
			if len(f.aiUnreadable) > 0 {
				f.aiUnreadableNote(w)
			}
			f.aiNote(w, l.WeeklyAiNote())
		case f.aiSummary.Total.Empty():
			f.aiNote(w, l.WeeklyAiNoData())
			if len(f.aiUnreadable) > 0 {
				f.aiUnreadableNote(w)
			}
			f.aiNote(w, l.WeeklyAiNote())
		default:
			f.aiMetrics(w, f.aiSummary)
			f.aiTrack(w, f.aiSummary)
			if len(f.aiUnreadable) > 0 {
				f.aiUnreadableNote(w)
			} else if len(f.aiFailed) > 0 {
				ui.Text(l.WeeklyAiSourcesPartial(len(f.aiFailed))).Style(s.FontSize(10), s.TextColor(warning), s.MaxWidth(w), s.Margin(6, 0, 0, 0))
			}
			if n := f.aiSummary.Total.Unpriced; n > 0 {
				ui.Text(l.WeeklyAiUnpriced(strconv.FormatInt(n, 10))).Style(s.FontSize(10), s.TextColor(warning), s.MaxWidth(w), s.Margin(6, 0, 0, 0))
			}
			f.aiNote(w, l.WeeklyAiNote())
		}
	})
}

// aiNote is one quiet line inside the AI section.
func (f *Weekly) aiNote(w float32, text string) {
	ui.Text(text).Style(s.FontSize(10.5), s.TextColor(ink3), s.MaxWidth(w), s.Margin(8, 0, 0, 0))
}

// aiUnreadableNote names the sources this week could not read. It is one of
// the section's quiet notes, not a warning: the numbers already say a source
// is missing, and the local usage page says it in the same secondary grey.
func (f *Weekly) aiUnreadableNote(w float32) {
	f.aiNote(w, l10n.TLoc().WeeklyAiUnreadableTools(aiusage.JoinToolNames(f.aiUnreadable)))
}

// aiMetrics is the token total beside the estimated cost. Both are one
// number with one inline label, so the two sit on the same baseline; the
// estimate's caveat stays in the section note below.
func (f *Weekly) aiMetrics(w float32, sum aiusage.Summary) {
	l := l10n.TLoc()
	tokens := aiusage.FormatTokens(aiusage.TotalTokens(sum.Total))
	ui.Row().Key("weekly-ai-metrics").Style(s.Width(w), s.Margin(12, 0, 0, 0), s.Gap(42), s.Align(s.End)).Children(func() {
		ui.Row().Key("tok").Style(s.Align(s.End), s.Gap(4)).Children(func() {
			f.host.PanelLabel(nil, tokens, 23, 620).Style(s.TextColor(ink))
			f.host.PanelLabel(nil, "Token", 11, 0).Style(s.TextColor(ink2), s.Margin(0, 0, 2, 0))
		})
		ui.Row().Key("cost").Style(s.Align(s.End), s.Gap(4)).Children(func() {
			value := "—"
			if sum.Total.Cost > 0 {
				value = fmt.Sprintf("≈$%.2f", sum.Total.Cost)
			}
			f.host.PanelLabel(nil, value, 23, 620).Style(s.TextColor(ink))
			f.host.PanelLabel(nil, l.WeeklyAiCost(), 11, 0).Style(s.TextColor(ink2), s.Margin(0, 0, 2, 0))
		})
	})
}

// aiTrack is the tool split: a 5pt bar of every source's share and a
// legend with each one's tokens, three per row. Sources stay separate: a
// single 其他 slice would hide which tool the time came from.
func (f *Weekly) aiTrack(w float32, sum aiusage.Summary) {
	type slice struct {
		tool  aiusage.Tool
		value int64
	}
	var parts []slice
	var total int64
	for tool, tot := range sum.ByTool {
		n := aiusage.TotalTokens(tot)
		if n <= 0 {
			continue
		}
		parts = append(parts, slice{tool, n})
		total += n
	}
	if total <= 0 {
		return
	}
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].value != parts[j].value {
			return parts[i].value > parts[j].value
		}
		return parts[i].tool < parts[j].tool
	})
	// One source is the whole bar: a full-width stripe would only read as a
	// divider. The legend below still names it and its tokens.
	if len(parts) > 1 {
		ui.Row().Key("weekly-ai-track").Style(s.Width(w), s.Height(5), s.Margin(16, 0, 0, 0), s.Gap(3), s.Radius(3)).Children(func() {
			usable := w - 3*float32(len(parts)-1)
			used := float32(0)
			for i, p := range parts {
				width := float32(0)
				if i == len(parts)-1 {
					width = usable - used
				} else {
					width = max(2, usable*float32(p.value)/float32(total))
					used += width
				}
				if width <= 0 {
					continue
				}
				ui.Box().Key("seg-"+string(p.tool)).Style(s.Height(5), s.Radius(2), s.Width(width), s.Background(weeklyToolTint(i))).Label(p.tool.Name())
			}
		})
	}
	legendTop := float32(9)
	if len(parts) == 1 {
		legendTop = 12
	}
	for i := 0; i < len(parts); i += 3 {
		end := min(i+3, len(parts))
		ui.Row().Key("weekly-ai-legend-"+strconv.Itoa(i)).Style(s.Width(w), s.Margin(legendTop, 0, 0, 0), s.Gap(16), s.Align(s.Center)).Children(func() {
			for j := i; j < end; j++ {
				p := parts[j]
				row := ui.Row().Key("leg-"+string(p.tool)).Style(s.Gap(5), s.Align(s.Center))
				row.Children(func() {
					ui.Box().Key("dot").Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(weeklyToolTint(j)))
					f.host.PanelLabel(nil, p.tool.Name()+" "+aiusage.FormatTokens(p.value), 10, 0).Style(s.TextColor(ink2))
				})
			}
		})
	}
}

// weeklyToolTint is one source's bar and dot color: white stepped down by
// rank, so the split stays one neutral family. A source beyond the list
// reuses it.
func weeklyToolTint(i int) s.Color {
	i %= len(weeklyToolSteps)
	if i < 0 {
		i += len(weeklyToolSteps)
	}
	return s.RGBA(255, 255, 255, weeklyToolSteps[i])
}

// --- Rakko completions --------------------------------------------------

// weekTracked reports whether the history had started by the shown week.
// A week before the first recorded day cannot be a measured zero: Rakko
// was not keeping the count yet.
func (f *Weekly) weekTracked(start time.Time) bool {
	earliest, ok := f.earliest()
	if !ok {
		return false
	}
	return !weekly.WeekStart(earliest).After(start)
}

// rakkoSection counts the week's completed Rakko actions. A corrupt
// history or a week before tracking began shows dashes, not zeros.
func (f *Weekly) rakkoSection(w float32, wk weekly.Week) {
	l := l10n.TLoc()
	ui.Column().Key("weekly-rakko").Style(s.Width(w)).Children(func() {
		ui.Row().Key("weekly-rakko-head").Style(s.Width(w), s.Height(20), s.Align(s.Center)).Children(func() {
			f.host.PanelLabel("weekly-rakko-name", l.WeeklyRakkoSection(), 12, 600).Style(s.TextColor(ink2))
		})
		unknown := (f.store != nil && f.store.Corrupt()) || !f.weekTracked(wk.Start)
		ui.Row().Key("weekly-counts").Style(s.Width(w), s.Margin(12, 0, 0, 0), s.Justify(s.SpaceBetween)).Children(func() {
			f.count("convert", icons.Convert, wk.Rakko.Convert, l.WeeklyRakkoConvert(), unknown)
			f.count("ocr", icons.OCR, wk.Rakko.OCR, l.WeeklyRakkoText(), unknown)
			f.count("tray", icons.TrayNav, wk.Rakko.Tray, l.WeeklyRakkoTray(), unknown)
		})
		if unknown {
			ui.Text(l.WeeklyRakkoNote()).Style(s.FontSize(10), s.TextColor(ink3), s.MaxWidth(w), s.Margin(10, 0, 0, 0))
		}
	})
}

// count is one icon, number and label in the completion row.
func (f *Weekly) count(key string, icon *ui.SVG, n int, label string, unknown bool) {
	value := strconv.Itoa(n)
	if unknown {
		value = "—"
	}
	ui.Row().Key("weekly-count-"+key).Style(s.Gap(9), s.Align(s.Center)).
		Label(label + " · " + value).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(ink3))
		ui.Column().Key("num").Style(s.Gap(1)).Children(func() {
			f.host.PanelLabel(nil, value, 17, 600).Style(s.TextColor(ink))
			f.host.PanelLabel(nil, label, 10, 0).Style(s.TextColor(ink3))
		})
	})
}

// --- footer -------------------------------------------------------------

// footer says where the history lives and offers the pause switch, so the
// user can stop collection without leaving the report.
func (f *Weekly) footer(w float32) {
	l := l10n.TLoc()
	ui.Row().Key("weekly-foot").Style(s.Width(w), s.Height(weeklyFootH), s.Padding(0, weeklyInnerX, 0, weeklyInnerX), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Icon(weeklyShield).Style(s.Width(11), s.Height(11), s.TextColor(ink3))
		f.host.PanelLabel(nil, l10n.OSText(l.WeeklyLocalOnly(), l.WeeklyLocalOnlyWin()), 10, 0).Style(s.TextColor(ink3))
		if !f.consent() {
			// The app-use section's ask owns turning tracking on; two switches
			// for one choice would only compete.
			return
		}
		ui.Box().Key("gap").Style(s.Grow(1))
		text := l.WeeklyPause()
		b := ui.ButtonBase().Key("weekly-toggle").Style(s.Height(22), s.Radius(11), s.Padding(0, 9, 0, 9), s.Hover(s.Background(fill1))).
			Label(text).Description(text)
		b.Children(func() {
			f.host.PanelLabel(nil, text, 10, 0).Style(s.TextColor(ink2))
		})
		b.OnClick(func() {
			f.setStats(!f.consent())
		})
	})
}

// --- home entry ---------------------------------------------------------

// homeEntry is the home page's 上周简报 row (design/explore/
// notch-apps-brief-prototype.html): one quiet line under today's status.
// It always opens the previous calendar week, as its label says.
func (f *Weekly) HomeEntry() {
	c := ui.Current()
	l := l10n.TLoc()
	now := c.Now()
	start := weekly.WeekStart(now).AddDate(0, 0, -7)
	ui.Box().Key("home-weekly-rule").Style(s.Width(s.Fill), s.Height(1), s.Background(fill1), s.Margin(4, 0, 0, 0))
	b := ui.ButtonBase().Key("home-weekly").Style(s.Width(s.Fill), s.Height(28), s.Radius(6), s.Hover(s.Background(fill1))).
		Label(l.WeeklyEntryTitle()).Description(l.WeeklyEntryTitle())
	b.Children(func() {
		ui.Row().Key("row").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(weeklySymbol).Style(s.Width(15), s.Height(15), s.TextColor(ink3))
			f.host.PanelLabel(nil, l.WeeklyEntryTitle(), 12, 0).Style(s.TextColor(ink2))
			ui.Box().Key("gap").Style(s.Grow(1))
			f.host.PanelLabel(nil, weeklyShortRange(start), 10.5, 0).Style(s.TextColor(ink3))
			ui.Icon(weeklyRight).Style(s.Width(12), s.Height(12), s.TextColor(ink3))
		})
	})
	b.OnClick(func() {
		f.OpenLastWeekPage()
	})
}

// --- formatting ---------------------------------------------------------

// weeklyWeekLabel is the picker's date range: the Monday through Sunday of
// the shown week in the reader's language. A week outside the current year
// gains its year, so a report from last December never looks like this one.
func weeklyWeekLabel(locale string, start, now time.Time) string {
	last := start.AddDate(0, 0, 6)
	skeleton := "MMMd"
	if start.Year() != now.Year() || last.Year() != now.Year() {
		skeleton = "yMMMd"
	}
	return weeklyDate(locale, start, skeleton) + " — " + weeklyDate(locale, last, skeleton)
}

// weeklyShortRange is the home entry's compact "10.26 — 11.1": numeric
// dates, unambiguous in both languages.
func weeklyShortRange(start time.Time) string {
	last := start.AddDate(0, 0, 6)
	return start.Format("1.2") + " — " + last.Format("1.2")
}

// weeklyDate is a calendar date in the locale, "10月26日" or "Oct 26".
func weeklyDate(locale string, t time.Time, skeleton string) string {
	tag := locale
	if tag == "" {
		tag = "zh-Hans"
	}
	return i18n.FormatDate(tag, t, i18n.DateOptions{Skeleton: skeleton})
}

// weeklyWeekday is the chart label: the narrow form in Chinese, three
// letters in English so the two Tuesdays (and two Sundays) stay distinct.
func weeklyWeekday(locale string, t time.Time) string {
	tag := locale
	if tag == "" {
		tag = "zh-Hans"
	}
	skeleton := "EEEEE"
	if !strings.HasPrefix(tag, "zh") {
		skeleton = "EEE"
	}
	return i18n.FormatDate(tag, t, i18n.DateOptions{Skeleton: skeleton})
}

// weeklyDayLabel is one bar's hover text; an unsampled day says so rather
// than claiming zero minutes.
func weeklyDayLabel(locale string, l locales.Messages, day weekly.DayReport, v time.Duration) string {
	name := weeklyWeekday(locale, day.Date)
	if !day.Sampled {
		return name + " · " + l.WeeklyDayUnrecorded()
	}
	return name + " · " + weeklyHM(v, l)
}

// weeklyUnitValue splits a total into the big number and its unit: seconds
// below a minute, then minutes, then hours.
func weeklyUnitValue(d time.Duration, l locales.Messages) (string, string) {
	if d < time.Minute {
		return strconv.Itoa(int(math.Round(d.Seconds()))), l.WeeklyUnitSeconds()
	}
	if d < time.Hour {
		return strconv.Itoa(int(math.Round(d.Minutes()))), l.WeeklyUnitMinutes()
	}
	h := d.Hours()
	if h < 100 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", h), ".0"), l.WeeklyUnitHours()
	}
	return strconv.Itoa(int(math.Round(h))), l.WeeklyUnitHours()
}

// weeklyHM is an app row's time: "2 小时 30 分", "12 分钟" or "45 秒".
func weeklyHM(d time.Duration, l locales.Messages) string {
	if d < time.Minute {
		return l.WeeklySecond(strconv.Itoa(int(math.Round(d.Seconds()))))
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	if h == 0 {
		return l.WeeklyMinute(strconv.Itoa(m))
	}
	if m == 0 {
		return l.WeeklyHour(strconv.Itoa(h))
	}
	return l.WeeklyHourMin(strconv.Itoa(h), strconv.Itoa(m))
}

// weeklyCompare is the metric's comparison with the week before.
func weeklyCompare(prev, cur time.Duration, l locales.Messages) string {
	delta := cur - prev
	if delta == 0 {
		return l.WeeklyCompareSame()
	}
	sign := "+"
	if delta < 0 {
		sign, delta = "−", -delta
	}
	return l.WeeklyCompare(sign + weeklyHM(delta, l))
}

// weeklyAppName is the stored display name, or the bundle id when the app
// never told one.
func weeklyAppName(a weekly.AppReport) string {
	if a.Name != "" {
		return a.Name
	}
	return a.BundleID
}
