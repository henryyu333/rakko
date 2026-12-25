package shell

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appsearch "rakko/internal/app/search"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/platform"
	"rakko/internal/settingsui"
	"rakko/internal/store"
	"rakko/internal/textfit"
	"rakko/locales"
)

// The home (design/explore/notch-v3.html): a click on the notch grows a
// black search bar out of it and the keyboard goes to its field; typing
// opens a results sheet under the bar; a capsule of page buttons hangs
// under whatever the panel shows, and a page grows out of the notch in
// the bar's place. The sheet and the capsule are drawn in the panel's own
// window with mygo's glass, which frosts what the window itself painted
// under them (nothing, so it reads as a dark pane): no native view has to
// follow the shapes.

const (
	homeBarH      = 44  // the search row under the menu-bar band
	homeW         = 520 // the bar at rest
	homeTypingW   = 560 // the bar and its results while there is a query
	homeRadius    = 20  // the bar's bottom corners
	resultsGap    = 8   // bar → results sheet
	resultsRadius = 22
	resultsPad    = 12
	resultsRowH   = 44
	resultsSecH   = 21 // a group's caption row
	resultsActGap = 6  // results → the action bar
	resultsActBar = 28 // the action bar inside the sheet's bottom edge
	resultsActH   = resultsActGap + resultsActBar
	resultsMaxH   = 330

	navGap    = 10 // panel → page capsule
	navH      = 36
	navBtnW   = 36
	navBtnH   = 28
	navBtnGap = 2
	navPadX   = 5
	navSepW   = 9 // the 1pt divider and its margins
)

// homeHit is one search result: a row of a group, and what ⏎ does with it.
// A Spotlight row names its file instead of carrying a drawn icon; the
// Finder icon is resolved when the row is painted (see spotIcon).
type homeHit struct {
	group  string
	icon   *ui.SVG
	path   string
	id     string // pathless row identity (clipboard/tray item or note id)
	title  string
	sub    string
	run    func()
	reveal func()
	// item is the rakko entry behind a tray or clipboard row, so the row's
	// title can render with the region's date and hour cycle instead of the
	// stored compact form.
	item    store.Item
	hasItem bool
}

// rowTitle is the title a drawn row shows: a screenshot's name is a time.
func (h homeHit) rowTitle(l locales.Messages) string {
	if h.hasItem {
		return l10n.ItemTitleShown(l, h.item)
	}
	return h.title
}

// bitmap is the row's Finder icon, or nil for rows that draw a glyph.
func (h homeHit) bitmap(a *rakko) *ui.Bitmap {
	if h.path == "" {
		return nil
	}
	return a.spotIcon(h.path)
}

// homeHits is what the query finds, grouped tray → clipboard → 便利贴 →
// 应用 → 文件夹 → 文件 → actions, three rows per group and no more than the
// sheet's 330 pt holds. Tray rows open the file, clipboard rows copy the
// text, note rows bring the note up, Spotlight rows open the file and
// action rows run the tool; each closes the panel like the page's own ⏎
// does. The notes come from the search feature's in-memory index, so
// their group is there with the clipboard's on the first keystroke.
//
// The mode narrows the groups: 应用 is the 应用 group alone, and 文件 is
// everything else but the apps and the actions. The index rows behind them
// are asked for the same mode, so the sheet never hides a row it paid to
// fetch.
func (a *rakko) homeHits() []homeHit {
	// Within one build pass the sheet's target height, the view and the
	// frame geometry all read the same grouped rows; outside a pass (a
	// test, the tick's frame sync) the rows are computed fresh, so no
	// caller ever sees a cached answer for inputs it just changed.
	if a.buildingView && a.homeRowsOK {
		return a.homeRows
	}
	out := a.computeHomeHits()
	if a.buildingView {
		a.homeRows, a.homeRowsOK = out, true
	}
	return out
}

// computeHomeHits is homeHits without the frame cache.
func (a *rakko) computeHomeHits() []homeHit {
	q := strings.ToLower(strings.TrimSpace(a.homeQuery))
	if q == "" {
		return nil
	}
	scope := a.homeScope
	l := a.appLoc()
	now := time.Now()
	var tray, clip, notes, apps, folders, files, acts []homeHit
	for _, r := range a.searchFeature().Find(q, scope) {
		switch r.Kind {
		case appsearch.Tray:
			it := r.Item
			tray = append(tray, homeHit{group: l.HomeGroupTray(), icon: fileSymbol, path: it.Path, id: it.ID,
				title: l10n.ItemTitleIn(l, it), item: it, hasItem: true,
				sub: l10n.RelativeTime(l, it.CreatedAt, now), run: func() {
					if err := mygo.Shell.OpenPath(it.Path); err != nil {
						a.report(err)
						return
					}
					a.hide(hideExplicit)
				}})
		case appsearch.Clipboard:
			it := r.Item
			clip = append(clip, homeHit{group: l.HomeGroupClipboard(), icon: clipNavSymbol, id: it.ID,
				title: l10n.ItemTitleIn(l, it), item: it, hasItem: true,
				sub: a.trayFeature().ClipRowMeta(l, it), run: func() {
					if a.copyItem(it) {
						a.hide(hideExplicit)
					}
				}})
		case appsearch.Note:
			id := r.Note.ID
			sub := ""
			if r.Note.Line != "" {
				sub = textfit.Clip(r.Note.Line, 40)
			}
			notes = append(notes, homeHit{group: l.HomeGroupNotes(), icon: icons.Note, id: r.Note.ID,
				title: r.Note.Title, sub: sub, run: func() { a.openNote(id) }})
		case appsearch.App:
			apps = append(apps, a.spotHitRow(l.HomeGroupApps(), r.Hit))
		case appsearch.Folder:
			folders = append(folders, a.spotHitRow(l.HomeGroupFolders(), r.Hit))
		case appsearch.File:
			files = append(files, a.spotHitRow(l.HomeGroupFiles(), r.Hit))
		}
	}
	if scope == platform.ScopeAll {
		for _, act := range []struct {
			name string
			icon *ui.SVG
			run  func()
		}{
			{l.CardOcr(), icons.OCR, func() { a.hide(hideExplicit); a.startScreenOCR() }},
			{l.HomeActionNewBoard(), icons.Board, func() { a.hide(hideExplicit); a.newBoard() }},
			{l.PanelSettings(), gearSymbol, func() { a.hide(hideExplicit); a.prefsFeature().OpenSettings() }},
		} {
			if strings.Contains(strings.ToLower(act.name), q) {
				acts = append(acts, homeHit{group: l.HomeGroupActions(), icon: act.icon, title: act.name, run: act.run})
			}
		}
	}
	var groups [][]homeHit
	if scope != platform.ScopeApps {
		groups = append(groups, tray, clip, notes)
	}
	if scope != platform.ScopeFiles {
		groups = append(groups, apps)
	}
	if scope != platform.ScopeApps {
		groups = append(groups, folders, files)
	}
	if scope == platform.ScopeAll {
		groups = append(groups, acts)
	}
	var out []homeHit
	for _, g := range groups {
		for i, h := range g {
			if i == appsearch.GroupMax {
				break
			}
			out = append(out, h)
		}
	}
	// The sheet clips at 330 pt; drop whole rows from the end (the least
	// important group) until the rest fits.
	for len(out) > 0 && resultsRawHeight(out) > resultsMaxH {
		out = out[:len(out)-1]
	}
	return out
}

// resultsHeight is the sheet's height for hits: its padding, a caption per
// group, a row per hit and the hint row; one row's height for "nothing".
func resultsHeight(hits []homeHit) float32 {
	return min(resultsRawHeight(hits), resultsMaxH)
}

// resultsRawHeight is the sheet's height before the 330 pt cap: trimming
// and the drawn height both read it.
func resultsRawHeight(hits []homeHit) float32 {
	if len(hits) == 0 {
		return 2*resultsPad + resultsRowH
	}
	h := float32(2*resultsPad + resultsActH)
	group := ""
	for _, hit := range hits {
		if hit.group != group {
			group = hit.group
			h += resultsSecH
		}
		h += resultsRowH
	}
	return h
}

// homeBoxW is the bar's target width: wider while a query is typed.
func (a *rakko) homeBoxW() float32 {
	if strings.TrimSpace(a.homeQuery) != "" {
		return homeTypingW
	}
	return homeW
}

// resultsTargetH is the results sheet's target height: none without a
// query or away from the home.
func (a *rakko) resultsTargetH() float32 {
	if !a.visible || a.currentLevel() != 1 || strings.TrimSpace(a.homeQuery) == "" || a.snap.panel || a.snap.drawn {
		return 0
	}
	hits := a.homeHits()
	// Nothing found is only known once the index says so: while the query
	// is still gathering the sheet stays shut instead of flashing
	// 「没有找到」 between batches.
	if len(hits) == 0 && a.homeSearching() {
		return 0
	}
	return resultsHeight(hits)
}

// navW is the page capsule's width for its buttons.
func (a *rakko) navW() float32 {
	n := len(a.navPages()) + 3 // the pages, then 应用切换, settings and collapse
	return 2*navPadX + float32(n)*navBtnW + float32(n)*navBtnGap + navSepW
}

// navPages are the pages the capsule offers, in the registry's order:
// navless pages and the now-playing detail page have no seat.
func (a *rakko) navPages() []panelPage {
	var out []panelPage
	for _, p := range a.enabledPages() {
		if pageHasNavSeat(p) {
			out = append(out, p)
		}
	}
	return out
}

// belowBoxes are the shapes the panel hangs under the shell, in the
// window's coordinates relative to the shell's top-left corner: the results
// sheet (h may be 0) and the page capsule. shellW/shellH are the drawn
// shell, resultsH the drawn sheet, navK how far the capsule is shown.
func (a *rakko) belowBoxes(shellW, shellH, resultsH float32) (results, nav ui.Rect) {
	results = ui.Rect{X: 0, Y: shellH + resultsGap, W: shellW, H: resultsH}
	navTop := shellH + navGap
	if resultsH > 0.5 {
		navTop = results.Y + resultsH + navGap
	}
	w := a.navW()
	nav = ui.Rect{X: (shellW - w) / 2, Y: navTop, W: w, H: navH}
	return results, nav
}

// belowExtent is how far below the shell's bottom the hung shapes reach at
// the given drawn values, for the window frame.
func (a *rakko) belowExtent(shellH, resultsH float32) float32 {
	// The capsule is part of the frame for a settled open panel even
	// before its first drawn frame, and for the whole close fade once it
	// was drawn; the arrangement panel never draws it.
	wanted := a.visible && !(a.snap.panel || a.snap.drawn) && !a.prefsFeature().OnboardingPending()
	if !wanted && a.fx.navK <= 0.01 {
		return 0
	}
	_, nav := a.belowBoxes(0, shellH, resultsH)
	return nav.Y + nav.H + 2 - shellH
}

// overBelow reports whether p (screen, top-left origin) is on the results
// sheet or the page capsule the last frame drew.
func (a *rakko) overBelow(p mygo.Point) bool {
	if !a.visible || a.fx.w <= 0 {
		return false
	}
	top := float32(a.frameTop()) + a.shellTopLocal(a.fx.h, a.fx.openK)
	left := float32(a.shellCentreX(a.fx.openK)) - a.fx.w/2
	results, nav := a.belowBoxes(a.fx.w, a.fx.h, a.fx.resultsH)
	x, y := float32(p.X)-left, float32(p.Y)-top
	in := func(r ui.Rect) bool { return r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }
	return in(results) || (a.fx.navK > 0.5 && in(nav))
}

// homeBar is the level-1 content: the menu-bar band (black, empty) and the
// search row. The field holds the keyboard while the panel is open on it.
func (a *rakko) homeBarLive(geom *ui.Memo[panelGeom]) {
	c := ui.Current()
	l := l10n.Loc()
	a.homeLocale, a.homeRegion = c.Locale(), ui.Untrack(c.Region().Get)
	if a.homeQuerySig == nil {
		a.homeQuerySig = ui.NewSignal(a.homeQuery)
	}
	qSig := a.homeQuerySig
	ui.Column().Key("home").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		return s.Of(s.Width(g.homeW), s.Height(float32(bandH+homeBarH)))
	})).Children(func() {
		// The search bar's black strip is the band at this level: a ringing
		// countdown keeps its 停止 capsule here too, so the alert always has
		// its stop control while the panel is open.
		band := ui.Row().Key("home-band").Style(s.Height(bandH), s.Width(s.Fill), s.Padding(0, sheetPadX, 0, sheetPadX), s.Align(s.Center), s.Justify(s.End))
		band.Children(func() {
			ui.Show(func() bool {
				_ = a.panelEpoch.Get()
				return a.clockWidget() != nil && a.clockWidget().AlarmUp()
			}, func() { timerChip{m: a.clockWidget()}.chip() })
		})
		row := ui.Row().Key("home-row").Style(s.Height(homeBarH), s.Width(s.Fill), s.Padding(4, 16, 10, 18), s.Gap(10), s.Align(s.Center))
		row.Children(func() {
			ui.Icon(searchSymbol).Style(s.Width(17), s.Height(17), s.TextColor(ink3))
			var in *ui.TextInputElement
			in = ui.TextInputBase(qSig)
			in.Placeholder(l.HomeSearch())
			in.OnChange(func() {
				a.homeQuery = qSig.Peek()
				a.homeQueryChanged()
			})
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyTab {
					if k.Mods != 0 || strings.TrimSpace(a.homeQuery) != "" {
						return false
					}
					a.cycleHomeScope()
					return true
				}
				switch k.Key {
				case ui.KeyUp:
					a.homeSel = max(a.homeSel-1, 0)
				case ui.KeyDown:
					a.homeSel++
				case ui.KeyEnter:
					if k.Mods&ui.Cmd != 0 {
						a.revealHomeHit()
					} else {
						a.runHomeHit()
					}
				case ui.KeyEscape:
					a.escape()
				default:
					return false
				}
				a.invalidatePanelView()
				return true
			})
			in.Key("home-query").Style(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.TextColor(ink), s.CaretColor(accent)).Label(l.HomeSearch())
			if a.visible && a.focusMode && a.currentLevel() == 1 {
				in.AutoFocus()
			}
			ui.Watch(func() bool {
				_ = a.panelEpoch.Get()
				return a.focusMode && a.currentLevel() == 1 && a.visible
			}, func(on, _ bool) {
				if on && in != nil {
					in.AutoFocus()
				}
			})
			// The mode capsule hangs right of the field, left of the clear
			// button: 全部 draws none, and the empty bar carries the Tab hint
			// because that is when Tab switches modes.
			ui.Show(func() bool {
				_ = a.panelEpoch.Get()
				return a.homeScope != platform.ScopeAll
			}, func() {
				ui.DynamicOn(func() platform.SearchScope {
					_ = a.panelEpoch.Get()
					return a.homeScope
				}, func(scope platform.SearchScope) {
					icon, name := fileSymbol, l.SearchModeFiles()
					if scope == platform.ScopeApps {
						icon, name = icons.Apps, l.SearchModeApps()
					}
					mode := ui.ButtonBase().Key("home-mode").Style(s.Height(24), s.Radius(7), s.Background(fill2), s.Padding(0, 7, 0, 7), s.Gap(5), s.Align(s.Center)).
						Label(name).Description(l.SearchModeSwitchTip(name))
					mode.Children(func() {
						ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(ink2))
						ui.Text(name).Style(s.FontSize(12), s.TextColor(ink))
						ui.Show(func() bool {
							return strings.TrimSpace(qSig.Get()) == ""
						}, func() {
							ui.Box().Key("home-mode-tab").Style(s.Padding(2, 4, 2, 4), s.Radius(4), s.Background(s.RGBA(255, 255, 255, 0.12)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Text("Tab").Style(s.FontSize(10), s.TextColor(ink3))
							})
						})
					})
					mode.OnClick(func() {
						a.cycleHomeScope()
						if in != nil {
							in.AutoFocus()
						}
					})
				})
			})
			ui.Show(func() bool { return qSig.Get() != "" }, func() {
				clr := ui.ButtonBase().Key("home-clear").Style(s.Width(18), s.Height(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(255, 255, 255, 0.22))).Label(l.HomeClear())
				clr.Children(func() { ui.Icon(closeSymbol).Style(s.Width(9), s.Height(9), s.TextColor(surface)) })
				clr.OnClick(func() {
					a.resetHomeSearch()
					if in != nil {
						in.AutoFocus()
					}
				})
			})
		})
	})
}

// runHomeHit is ⏎ in the search field: the selected result acts.
func (a *rakko) runHomeHit() {
	hits := a.homeHits()
	if len(hits) == 0 {
		return
	}
	hits[min(a.homeSel, len(hits)-1)].run()
}

// revealHomeHit is ⌘⏎: the selected result shows in Finder, and rows that
// live outside the file system act as plain ⏎.
func (a *rakko) revealHomeHit() {
	hits := a.homeHits()
	if len(hits) == 0 {
		return
	}
	hit := hits[min(a.homeSel, len(hits)-1)]
	if hit.reveal != nil {
		hit.reveal()
		return
	}
	hit.run()
}

// resultsFade is how far the drawn sheet height h is into its first row.
// The sheet's paint follows it: while the height spring animates an empty
// stretch of the sheet reads as a black bar under the search bar, so the
// base and the content fade in with the height instead — and the retraction
// fades out the same way, until the glass renders nothing at all. At one
// full row or taller the factor is 1: the settled sheet is unchanged.
func resultsFade(h float32) float32 {
	return max(0, min(h/resultsRowH, 1))
}

// resultsView draws the hits inside the sheet's box r (window-local).
// A box with no query behind it paints nothing: the sheet only exists for
// a query, and a still-positive spring height after the query is gone
// would otherwise leave an empty opaque plate under the bar.
func (a *rakko) resultsView(r ui.Rect, opacity float32) {
	c := ui.Current()
	if strings.TrimSpace(a.homeQuery) == "" {
		return
	}
	l := l10n.Loc()
	a.homeLocale, a.homeRegion = c.Locale(), ui.Untrack(c.Region().Get)
	hits := a.homeHits()
	a.homeSel = min(a.homeSel, max(len(hits)-1, 0))
	a.notePainted(hits)
	radius := min(resultsRadius, r.H/2)
	// The opaque base and everything over it take the height's fade with
	// the content's opacity: an opaque plate at a spring's mid-height is
	// exactly the empty black bar this keeps from showing.
	opacity *= resultsFade(r.H)
	native := a.usesNativeNotchGlass()
	if !native {
		paint.GlassBase("results-base", r, radius, opacity)
	} else {
		radius = min(28, r.H/2)
	}
	box := ui.Column().Key("results").Style(s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H), s.Padding(resultsPad, resultsPad, resultsPad, resultsPad), s.Overflow(s.Clip), s.Opacity(opacity), s.Radius(radius))
	if !native {
		box.Draw(paint.Glass(radius)).Style(s.BorderWidth(0.5), s.BorderColor(paint.GlassRim))
	}
	box.Children(func() {
		if len(hits) == 0 {
			// Still gathering: the sheet has no row to show yet, and
			// 「没有找到」 would be a claim the index has not made.
			if a.homeSearching() {
				return
			}
			ui.Row().Key("results-none").Style(s.Height(resultsRowH), s.Padding(0, 8, 0, 8), s.Align(s.Center)).Children(func() {
				panelLabel(nil, l.HomeNoMatch(), 13, 500).Style(s.TextColor(ink3))
			})
			return
		}
		group := ""
		for i, hit := range hits {
			if hit.group != group {
				group = hit.group
				ui.Row().Key(rowKey{"sec", i}).Style(s.Height(resultsSecH), s.Padding(6, 8, 4, 8)).Children(func() {
					panelLabel(nil, group, 11, 600).Style(s.TextColor(ink3))
				})
			}
			rowAttrs := []s.Attr{s.Height(resultsRowH), s.Width(s.Fill), s.Radius(12), s.Padding(0, 8, 0, 8), s.Gap(10), s.Align(s.Center), s.Justify(s.Start)}
			if i == a.homeSel {
				rowAttrs = append(rowAttrs, s.Background(fill2))
			} else {
				rowAttrs = append(rowAttrs, s.Hover(s.Background(fill1)))
			}
			row := ui.ButtonBase().Key(rowKey{"hit", i}).Style(rowAttrs...).Label(hit.rowTitle(l))
			row.Children(func() {
				ui.Box().Key(rowKey{"hit-ic", i}).Style(s.Width(28), s.Height(28), s.Radius(7), s.Background(fill2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					a.spotIconCell(hit, rowKey{"hit-img", i})
				})
				// A row shows the name and its source beneath the group heading.
				ui.Column().Key(rowKey{"hit-txt", i}).Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Justify(s.Center)).Children(func() {
					ui.Text(hit.rowTitle(l)).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(ink))
					if hit.sub != "" {
						ui.Text(hit.sub).Style(s.SingleLine(true), s.FontSize(11.5), s.TextColor(ink3))
					}
				})
			})
			row.OnClick(func() {
				a.homeSel = i
				hit.run()
			})
		}
		// The action bar is the sheet's last row, inside its rounded
		// corners: the results end above it instead of running under it.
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
			// Files, folders and apps can also be shown where they live;
			// the clipboard, notes, tray rows and actions cannot.
			if hits[max(0, min(a.homeSel, len(hits)-1))].reveal != nil {
				reveal := ui.Row().Key("results-reveal").Style(s.Gap(5), s.Align(s.Center))
				reveal.Children(func() {
					panelLabel(nil, l10n.OSText(l.ItemShowInFinder(), l.ItemShowInFinderWin()), 11.5, 600).Style(s.TextColor(ink2))
					keycap("reveal-cmd", l10n.OSText("⌘", "Ctrl"))
					keycap("reveal-enter", l10n.OSText("↩", "Enter"))
				})
			}
		})
	})
}

// navView draws the page capsule's buttons inside its box r (window-local):
// the pages, a divider, settings and collapse. A page button opens its
// page; on the page already shown it goes back to the search bar.
func (a *rakko) navView(r ui.Rect, opacity float32) {
	l := l10n.Loc()
	native := a.usesNativeNotchGlass()
	if !native {
		paint.GlassBase("nav-base", r, navH/2, opacity)
	}
	row := settingsui.CapsuleRow("nav", r.H, navPadX, navBtnGap).
		Style(s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), ui.LiveOpacity(opacity))
	if native {
		row.Style(s.BorderWidth(0), s.BorderColor(s.Transparent))
	} else {
		row.Draw(paint.Glass(navH / 2))
	}
	if opacity < 0.5 {
		row.IgnoreInput(true)
	}
	button := func(key string, label string, on bool, icon func()) ui.Element {
		b := settingsui.CapsuleButton("nav-"+key, label, navBtnW, navBtnH,
			s.RGBA(255, 255, 255, 0.16), s.RGBA(255, 255, 255, 0.08),
			on, true)
		b.Children(icon)
		return b
	}
	row.Children(func() {
		for _, p := range a.navPages() {
			p := p
			on := a.currentLevel() == 2 && a.tab == p.id()
			b := button(string(p.id()), pageLabel(p), on, func() {
				col := ink2
				if on {
					col = ink
				}
				p.icon(on).Style(s.Width(16), s.Height(16), s.TextColor(col))
			})
			b.OnClick(func() {
				if on {
					a.goHome()
				} else {
					a.openPage(p.id())
				}
			})
		}
		ui.Box().Key("nav-sep").Style(s.Width(1), s.Height(18), s.Margin(0, 4, 0, 4), s.Background(s.RGBA(255, 255, 255, 0.18)))
		// 应用入口: 面板内打开应用切换的两翼, 与收起态入口同一路径。
		appsBtn := button("apps", l.AppsSwitch(), false, func() {
			ui.Icon(icons.Apps).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
		})
		appsBtn.OnClick(func() {
			a.hide(hideExplicit)
			a.appSwitch().Open()
		})
		settingsBtn := button("settings", l.PanelSettings(), false, func() {
			ui.Icon(gearSymbol).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
		})
		settingsBtn.OnClick(func() {
			a.hide(hideExplicit)
			a.prefsFeature().OpenSettings()
		})
		collapseBtn := button("collapse", l.PanelCollapse(), false, func() {
			ui.Icon(chevronUpSymbol).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
		})
		collapseBtn.OnClick(func() {
			a.hide(hideExplicit)
		})
	})
}

// goHome brings the panel back to the search bar, the keyboard with it; a
// closed panel opens straight on the bar. The bar comes back on the default
// mode: a mode chosen with Tab belongs to the search it was chosen for, not
// to the panel.
func (a *rakko) goHome() {
	if !a.visible {
		a.show(false)
		return
	}
	a.setHomeScope(a.defaultHomeScope())
	a.setLevel(1)
	a.takeKeyboard()
}

// takeKeyboard gives the home's search field the keyboard: the app comes
// forward and the window takes key, remembering the app the user came from
// so a dismiss hands it back (see shouldRestoreApp).
func (a *rakko) takeKeyboard() {
	if a.win == nil {
		a.focusMode = true
		return
	}
	if !a.focusMode {
		if pid := platform.FrontmostPID(); pid > 0 && pid != platform.OwnPID() {
			a.prevAppPID = pid
		}
	}
	a.focusMode = true
	a.noteStale() // the notes may have changed while the panel was shut
	a.syncMousePassThrough()
	platform.ActivateSelf()
	a.win.Focus()
	// The field has the keyboard: Esc and Space go to it, not to the
	// global keys.
	a.releaseKeys()
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// rowKey keys a repeated row of the results.
type rowKey struct {
	name string
	i    int
}
