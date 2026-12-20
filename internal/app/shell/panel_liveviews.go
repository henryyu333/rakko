package shell

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/settingsui"
)

// resultsViewLive builds the search results sheet once; its box follows the
// results spring and selection changes through bindings, and only a changed
// hit list replaces the rows.
func (a *rakko) resultsViewLive(geom *ui.Memo[panelGeom]) {
	box := ui.Column().Key("results").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		r := g.results
		native := a.usesNativeNotchGlass()
		radius := min(resultsRadius, r.H/2)
		if native {
			radius = min(28, r.H/2)
		}
		op := g.reveal * resultsFade(r.H)
		attrs := []s.Attr{
			s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H),
			s.Padding(resultsPad, resultsPad, resultsPad, resultsPad), s.Overflow(s.Clip),
			s.Opacity(op), s.Radius(radius),
		}
		if native {
			attrs = append(attrs, s.Background(s.Transparent), s.BorderWidth(0))
		} else {
			attrs = append(attrs, s.Background(s.RGB(0, 0, 0)), s.BorderWidth(0.5), s.BorderColor(paint.GlassRim))
		}
		return s.Of(attrs...)
	}))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		if a.usesNativeNotchGlass() {
			return
		}
		paint.Glass(min(resultsRadius, r.H/2))(p, r)
	})
	box.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			if strings.TrimSpace(a.homeQuery) == "" {
				return "none"
			}
			hits := a.homeHits()
			if len(hits) == 0 {
				if a.homeSearching() {
					return "searching"
				}
				return "empty"
			}
			var b strings.Builder
			writeField := func(v string) {
				b.WriteString(strconv.Itoa(len(v)))
				b.WriteByte(':')
				b.WriteString(v)
			}
			writeField(strconv.Itoa(a.homeSel))
			l := l10n.Loc()
			for _, h := range hits {
				writeField(h.group)
				writeField(h.path)
				writeField(h.item.ID)
				writeField(h.id)
				writeField(h.rowTitle(l))
				writeField(h.sub)
			}
			return b.String()
		}, func(key string) {
			if key == "none" || key == "searching" {
				return
			}
			l := l10n.Loc()
			if key == "empty" {
				ui.Row().Key("results-none").Style(s.Height(resultsRowH), s.Padding(0, 8, 0, 8), s.Align(s.Center)).Children(func() {
					panelLabel(nil, l.HomeNoMatch(), 13, 500).Style(s.TextColor(ink3))
				})
				return
			}
			hits := a.homeHits()
			if len(hits) == 0 {
				return
			}
			a.homeSel = min(a.homeSel, max(len(hits)-1, 0))
			a.notePainted(hits)
			group := ""
			for i, hit := range hits {
				ii, h := i, hit
				if h.group != group {
					group = h.group
					ui.Row().Key(rowKey{"sec", i}).Style(s.Height(resultsSecH), s.Padding(6, 8, 4, 8)).Children(func() {
						panelLabel(nil, group, 11, 600).Style(s.TextColor(ink3))
					})
				}
				rowAttrs := []s.Attr{s.Height(resultsRowH), s.Width(s.Fill), s.Radius(12), s.Padding(0, 8, 0, 8), s.Gap(10), s.Align(s.Center), s.Justify(s.Start), s.Hover(s.Background(fill1))}
				row := ui.ButtonBase().Key(rowKey{"hit", i}).Style(rowAttrs...).Label(h.rowTitle(l))
				row.Style(s.Dynamic(func() s.Attr {
					_ = a.panelEpoch.Get()
					if ii == a.homeSel {
						return s.Background(fill2)
					}
					return s.Background(s.Transparent)
				}))
				row.Children(func() {
					ui.Box().Key(rowKey{"hit-ic", i}).Style(s.Width(28), s.Height(28), s.Radius(7), s.Background(fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						a.spotIconCell(h, rowKey{"hit-img", i})
					})
					ui.Column().Key(rowKey{"hit-txt", i}).Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Justify(s.Center)).Children(func() {
						ui.Text(h.rowTitle(l)).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(ink))
						if h.sub != "" {
							ui.Text(h.sub).Style(s.SingleLine(true), s.FontSize(11.5), s.TextColor(ink3))
						}
					})
				})
				row.OnClick(func() {
					a.homeSel = ii
					a.invalidatePanelView()
					h.run()
				})
			}
			bar := ui.Row().Key("results-act").Style(s.Height(resultsActBar), s.Width(s.Fill), s.Margin(resultsActGap, 0, 0, 0), s.Gap(16), s.Align(s.Center), s.Justify(s.End))
			bar.Children(func() {
				keycap := func(name, key string) {
					ui.Box().Key("results-key-"+name).Style(s.Padding(2, 5, 2, 5), s.Radius(5), s.Background(s.RGBA(255, 255, 255, 0.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(key).Style(s.FontSize(10), s.TextColor(ink2))
					})
				}
				open := ui.Row().Key("results-open").Style(s.Gap(5), s.Align(s.Center))
				open.Children(func() {
					panelLabel(nil, l.ItemOpen(), 11.5, 600).Style(s.TextColor(ink2))
					keycap("open", l10n.OSText("↩", "Enter"))
				})
				cur := hits[max(0, min(a.homeSel, len(hits)-1))]
				if cur.reveal != nil {
					reveal := ui.Row().Key("results-reveal").Style(s.Gap(5), s.Align(s.Center))
					reveal.Children(func() {
						panelLabel(nil, l10n.OSText(l.ItemShowInFinder(), l.ItemShowInFinderWin()), 11.5, 600).Style(s.TextColor(ink2))
						keycap("reveal-cmd", l10n.OSText("⌘", "Ctrl"))
						keycap("reveal-enter", l10n.OSText("↩", "Enter"))
					})
				}
			})
		})
	})
}

func filepathExt(path string) string {
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		return path[i:]
	}
	return ""
}

type spotIconState struct {
	path string
	bmp  *ui.Bitmap
}

// spotIconCell subscribes one result row's icon box to its path's loaded
// Finder icon. A completion invalidates the panel and reruns this key, so
// only the changed icon replaces its placeholder; waiting paths retry while
// slots are full, and rows without a path never subscribe.
func (a *rakko) spotIconCell(h homeHit, key any) {
	ui.DynamicOn(func() spotIconState {
		if h.path == "" {
			return spotIconState{}
		}
		_ = a.panelEpoch.Get()
		return spotIconState{path: h.path, bmp: h.bitmap(a)}
	}, func(st spotIconState) {
		switch {
		case st.bmp != nil:
			if filekind.ImageExts[strings.ToLower(filepathExt(st.path))] {
				ui.Image(st.bmp).Fit(ui.Cover).Key(key).Style(s.Width(19), s.Height(19), s.Radius(4))
			} else {
				ui.Image(st.bmp).Key(key).Style(s.Width(19), s.Height(19))
			}
		case h.icon != nil:
			ui.Icon(h.icon).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
		default:
			ui.Icon(fileSymbol).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
		}
	})
}

// navViewLive builds the page capsule once: its box and opacity follow the
// drawn shell, and each button's active look follows the current page.
func (a *rakko) navViewLive(geom *ui.Memo[panelGeom]) {
	l := l10n.Loc()
	row := settingsui.CapsuleRow("nav", navH, navPadX, navBtnGap)
	row.Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		r := g.nav
		native := a.usesNativeNotchGlass()
		attrs := []s.Attr{
			s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H),
			s.Opacity(min(max(g.navK, 0), 1)),
		}
		if native {
			attrs = append(attrs, s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent))
		} else {
			attrs = append(attrs, s.Background(s.RGB(0, 0, 0)), s.BorderWidth(0.5), s.BorderColor(s.RGBA(255, 255, 255, 0.14)))
		}
		return s.Of(attrs...)
	}))
	row.IgnoreInput(func() bool { return geom.Get().navK < 0.5 })
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		if a.usesNativeNotchGlass() {
			return
		}
		paint.Glass(navH/2)(p, r)
	})
	row.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			var b strings.Builder
			for _, p := range a.navPages() {
				b.WriteString(string(p.id()))
				b.WriteByte(';')
			}
			return b.String()
		}, func(string) {
			button := func(key, label string, on func() bool, icon func(on bool)) ui.Element {
				b := ui.ButtonBase().Key("nav-"+key).Style(
					s.Width(navBtnW), s.Height(navBtnH), s.Radius(navBtnH/2), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(s.RGBA(255, 255, 255, 0.08))),
					s.When(func() bool {
						_ = a.panelEpoch.Get()
						return on != nil && on()
					}, s.Background(s.RGBA(255, 255, 255, 0.16)), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.16)))),
				).Label(label).Tooltip(label)
				b.Children(func() { icon(on != nil && on()) })
				return b
			}
			for _, p := range a.navPages() {
				page := p
				on := func() bool {
					_ = a.panelEpoch.Get()
					return a.currentLevel() == 2 && a.tab == page.id()
				}
				b := button(string(page.id()), pageLabel(page), on, func(active bool) {
					col := ink2
					if active {
						col = ink
					}
					page.icon(active).Style(s.Width(16), s.Height(16), s.TextColor(col))
				})
				b.OnClick(func() {
					if a.currentLevel() == 2 && a.tab == page.id() {
						a.goHome()
					} else {
						a.openPage(page.id())
					}
				})
			}
			ui.Box().Key("nav-sep").Style(s.Width(1), s.Height(18), s.Margin(0, 4, 0, 4), s.Background(s.RGBA(255, 255, 255, 0.18)))
			appsBtn := button("apps", l.AppsSwitch(), nil, func(bool) {
				ui.Icon(icons.Apps).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
			})
			appsBtn.OnClick(func() {
				a.hide(hideExplicit)
				a.appSwitch().Open()
			})
			settingsBtn := button("settings", l.PanelSettings(), nil, func(bool) {
				ui.Icon(gearSymbol).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
			})
			settingsBtn.OnClick(func() {
				a.hide(hideExplicit)
				a.prefsFeature().OpenSettings()
			})
			collapseBtn := button("collapse", l.PanelCollapse(), nil, func(bool) {
				ui.Icon(chevronUpSymbol).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
			})
			collapseBtn.OnClick(func() {
				a.hide(hideExplicit)
			})
		})
	})
}
