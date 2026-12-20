package prefs

// The Settings window ("小岛"): a resizable dark window (640×600 default,
// minimum 600×420) with one centered floating pill island at the top (sharing
// its pill chrome with the panel's bottom capsule) and a single centered
// column of grouped cards below (capped at 720pt wide); overflow scrolls inside
// the page without scrollbars.
//
// Controls go through the host's one save-and-apply path — the same the tray
// menus use — so window and menu never diverge.

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
)

// Metrics and timings from design/explore/settings-v6.html.
const (
	settingsPagePadX    = 60
	settingsPagePadTop  = 4
	settingsPagePadBot  = 30
	settingsIslandH     = 38
	settingsIslandPad   = 3
	settingsIslandGap   = 2
	settingsIslandBtnH  = 32
	settingsScrollFadeH = 16
)

// The Settings window's page and island metrics, exported for the shell's
// layout tests.
// IslandPad is the window's capsule row padding, for the shell's layout tests.
const IslandPad = settingsIslandPad

var (
	settingsIslandTabSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.15}}
	settingsSwitchSpring    = ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond, Bounce: 0.15}}
)

func symbol16(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

// The island's icons, matching the 16pt line glyphs in settings-v6.html.
var (
	navGear  = symbol16(`<circle cx="8" cy="8" r="2.3"/><path d="M8 1.6v1.6M8 12.8v1.6M1.6 8h1.6M12.8 8h1.6M3.5 3.5l1.1 1.1M11.4 11.4l1.1 1.1M3.5 12.5l1.1-1.1M11.4 4.6l1.1-1.1"/>`)
	navNotch = symbol16(`<rect x="1.8" y="3" width="12.4" height="10" rx="2.2"/><path d="M6 3v1.2c0 .6.4 1 1 1h2c.6 0 1-.4 1-1V3"/>`)
	navTray  = symbol16(`<path d="M2.5 9.5v2.2c0 .7.6 1.3 1.3 1.3h8.4c.7 0 1.3-.6 1.3-1.3V9.5"/><path d="M8 2.5v7M5.2 6.8 8 9.6l2.8-2.8"/>`)
	navClip  = symbol16(`<rect x="3.2" y="2.6" width="9.6" height="11" rx="1.8"/><path d="M6 2.6h4v1.6H6zM5.6 7.4h4.8M5.6 10h3.2"/>`)
	navUsage = symbol16(`<path d="M2.6 11.4a5.4 5.4 0 1 1 10.8 0"/><path d="M8 11.4 10.4 7"/>`)
	navKey   = symbol16(`<rect x="1.6" y="4" width="12.8" height="8.4" rx="1.8"/><path d="M4.4 6.8h.1M6.8 6.8h.1M9.2 6.8h.1M11.6 6.8h.1M5.2 9.6h5.6"/>`)
	navHand  = symbol16(`<path d="M8 1.8 13 3.6v4.1c0 3-2.1 5.3-5 6.5-2.9-1.2-5-3.5-5-6.5V3.6z"/>`)
	navInfo  = symbol16(`<circle cx="8" cy="8" r="6.2"/><path d="M8 7.2v3.8M8 4.9v.1"/>`)
)

// settingsIconCap bounds the cached icons the 不记录这些应用 rows keep.
const settingsIconCap = 64

// settingsAppIcon returns the bundle's icon as a bitmap, or nil. Nil values
// are cached too, so a bundle id that resolves to nothing is asked once.
func (f *Feature) settingsAppIcon(bundleID string) *ui.Bitmap {
	if f.icons == nil {
		f.icons = map[string]*ui.Bitmap{}
	}
	if icon, ok := f.icons[bundleID]; ok {
		return icon
	}
	if len(f.icons) >= settingsIconCap {
		f.icons = map[string]*ui.Bitmap{}
	}
	var icon *ui.Bitmap
	if png := f.seams.AppIcon(bundleID, 48); len(png) > 0 {
		icon, _ = ui.DecodeBitmap(png)
	}
	f.icons[bundleID] = icon
	return icon
}

// openSettings shows the Settings window, creating it the first time, or
// re-focuses the one already open (single instance). The window opens centered
// on the cursor's display at the last content size used in this run (640×600
// initially).
func (f *Feature) Open() {
	f.ensureSignals()
	if f.win != nil {
		f.loginOn, f.loginErr = f.seams.OpenAtLogin(), ""
		f.syncLogin()
		if f.page == PageNotch {
			f.host.RefreshDisplayOptions()
		}
		f.repaint()
		f.seams.ActivateSelf()
		f.win.Show()
		f.win.Focus()
		return
	}
	f.TakeKeyboard()
	f.loginOn, f.loginErr = f.seams.OpenAtLogin(), ""
	f.syncLogin()
	f.recording = ShortcutNone
	f.recordingSig.Set(ShortcutNone)
	if !permissionsSupported && f.page == PagePermissions {
		f.page = PageGeneral
		f.pageSig.Set(PageGeneral)
	}
	if f.page == PageNotch {
		f.host.RefreshDisplayOptions()
	}
	winW, winH := f.lastW, f.lastH
	if winW <= 0 || winH <= 0 {
		winW, winH = settingsWidth, settingsHeight
	}
	work := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	frame := SettingsFrame(work, winW, winH)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: f.host.Loc().WindowSettings(), Width: frame.Width, Height: frame.Height,
		MinWidth:  settingsMinWidth,
		MinHeight: settingsMinHeight,
		X:         frame.X, Y: frame.Y,
		Hidden: true, BackgroundColor: "#0B0B0D",
		UseContentSize:       true,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 18, Y: 25},
		DisableFullScreen:    true,
		Content:              ui.View(f.View),
	})
	platform.SetWindowAppearance(w.NativeHandle(), true)
	platform.ConfigureFramedWindow(w.NativeHandle(), true)
	w.SetWindowButtonsTheme(mygo.ThemeDark)
	frame = SettingsFrameForChrome(work, winW, winH, l10n.ForWindows, w.Bounds(), w.ContentBounds())
	w.SetContentBounds(frame)
	f.syncMinSize(w)
	w.OnResize(func() {
		f.syncMinSize(w)
		f.rememberSize(w)
	})
	w.OnClose(func(_ *mygo.CloseEvent) { f.rememberSize(w) })
	w.OnClosed(f.WindowClosed)
	w.OnBlur(f.Blur)
	f.win = w
	w.Show()
	f.seams.ActivateSelf()
	w.Focus()
}

func (f *Feature) syncMinSize(w *mygo.Window) {
	if w == nil || !l10n.ForWindows || w.IsMinimized() {
		return
	}
	minW, minH := SettingsWindowMinSize(l10n.ForWindows, w.Bounds(), w.ContentBounds())
	w.SetMinimumSize(minW, minH)
}

// settingsWindowMinSize returns the Window.SetMinimumSize arguments that keep
// the Settings window's content area at least settingsMinWidth × settingsMinHeight.
// On macOS, NSWindow.SetMinimumSize already constrains the content size; on
// Windows, WM_GETMINMAXINFO constrains the outer window rectangle, so the
// non-client border difference (outer - inner) is added.
func SettingsWindowMinSize(windows bool, outer, inner mygo.Rectangle) (int, int) {
	if !windows {
		return settingsMinWidth, settingsMinHeight
	}
	padW := max(0, outer.Width-inner.Width)
	padH := max(0, outer.Height-inner.Height)
	return settingsMinWidth + padW, settingsMinHeight + padH
}

func (f *Feature) rememberSize(w *mygo.Window) {
	if w == nil || w.IsMinimized() {
		return
	}
	b := w.ContentBounds()
	if b.Width >= settingsMinWidth && b.Height >= settingsMinHeight {
		f.lastW, f.lastH = b.Width, b.Height
	}
}

// settingsTakeKeyboard prepares the handover when the Settings window opens.
func (f *Feature) TakeKeyboard() {
	if pid := f.host.PriorAppPID(); pid > 0 {
		f.prev = pid
	}
	f.host.ReleaseKeys()
}

// settingsClosed runs when the Settings window has closed.
func (f *Feature) WindowClosed() {
	f.StopPermissionFlow()
	f.EndShortcutRecording()
	f.win = nil
	if f.host.Quitting() {
		return
	}
	f.ReleaseKeyboard()
}

type settingsKeyboardExit int

const (
	settingsToPanel settingsKeyboardExit = iota
	settingsToRakko
	settingsToPrevApp
)

func (f *Feature) keyboardExit() settingsKeyboardExit {
	switch {
	case f.host.FocusMode():
		return settingsToPanel
	case f.host.PanelVisible():
		return settingsToRakko
	default:
		return settingsToPrevApp
	}
}

func (f *Feature) ReleaseKeyboard() {
	prev := f.prev
	f.prev = 0
	switch f.keyboardExit() {
	case settingsToPanel:
		f.host.FocusPanel()
		return
	case settingsToRakko:
		f.host.HoldKeys()
	}
	f.host.HandBackApp(prev)
}

// settingsFrame centers the w × h Settings window inside the display's work
// area, enforcing the minimum size while clamping to the work area on unusually
// small displays.
func SettingsFrame(work mygo.Rectangle, w, h int) mygo.Rectangle {
	w = max(w, settingsMinWidth)
	h = max(h, settingsMinHeight)
	if work.Width > 0 && w > work.Width {
		w = work.Width
	}
	if work.Height > 0 && h > work.Height {
		h = work.Height
	}
	x := work.X + (work.Width-w)/2
	y := work.Y + (work.Height-h)/2
	x = min(max(x, work.X), max(work.X, work.X+work.Width-w))
	y = min(max(y, work.Y), max(work.Y, work.Y+work.Height-h))
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// settingsFrameForChrome clamps the Settings window inside work by its outer
// frame on Windows (accounting for non-client borders derived from outer - inner)
// and returns the resulting content bounds. On macOS, it matches settingsFrame.
func SettingsFrameForChrome(work mygo.Rectangle, w, h int, windows bool, outer, inner mygo.Rectangle) mygo.Rectangle {
	if !windows {
		return SettingsFrame(work, w, h)
	}
	padW := max(0, outer.Width-inner.Width)
	padH := max(0, outer.Height-inner.Height)
	padL := max(0, inner.X-outer.X)
	padT := max(0, inner.Y-outer.Y)
	w = max(w, settingsMinWidth)
	h = max(h, settingsMinHeight)
	availW := max(0, work.Width-padW)
	availH := max(0, work.Height-padH)
	if availW > 0 && w > availW {
		w = availW
	}
	if availH > 0 && h > availH {
		h = availH
	}
	outerW, outerH := w+padW, h+padH
	outerX := work.X + (work.Width-outerW)/2
	outerY := work.Y + (work.Height-outerH)/2
	outerX = min(max(outerX, work.X), max(work.X, work.X+work.Width-outerW))
	outerY = min(max(outerY, work.Y), max(work.Y, work.Y+work.Height-outerH))
	return mygo.Rectangle{X: outerX + padL, Y: outerY + padT, Width: w, Height: h}
}

// setSettingsPage switches to page and resets scroll without changing the
// window's size.
func (f *Feature) SetPage(page Page) {
	if !permissionsSupported && page == PagePermissions {
		return
	}
	if f.page == page {
		return
	}
	f.ensureSignals()
	if page == PageNotch {
		f.host.RefreshDisplayOptions()
	}
	f.page = page
	f.pageSig.Set(page)
	f.scroll.ScrollTo(0, 0)
	f.EndShortcutRecording()
	f.repaint()
}

// settingsView draws the Settings window: scrollable page content below the
// 64pt top drag zone, the 16pt top scroll fade, the centered top island
// navigation, and (while recording a shortcut) the key-capture overlay.
func (f *Feature) View() {
	f.ensureSignals()
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, func() {
		if f.confirm != nil {
			f.CancelShortcutConfirm()
			return
		}
		if f.recording == ShortcutNone && f.win != nil {
			f.win.Close()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if f.confirm == nil && f.recording == ShortcutNone && f.win != nil {
			f.win.Close()
		}
	})

	win := ui.Box().Key("win").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.SettingsBackground))
	// A click outside the confirm row drops the question, as Esc does. The
	// confirm row's own buttons sit inside its bounds and keep their click.
	win.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerPress || ev.Button != 0 || f.confirm == nil {
			return
		}
		b := f.confirmRow.Bounds()
		if b.W > 0 && ev.Window.X >= b.X && ev.Window.X <= b.X+b.W &&
			ev.Window.Y >= b.Y && ev.Window.Y <= b.Y+b.H {
			return
		}
		f.CancelShortcutConfirm()
	})
	win.Children(func() {
		// Top 64pt drag region (clearing any Windows caption buttons on the right)
		// with the floating island navigation centered inside it. Placed first in
		// tree/focus order with ZIndex(5) so navigation stays above scrolled content.
		bar := c.TitleBar()
		ui.Box().Key("top-drag").Style(
			s.Position(s.Absolute), s.Top(0), s.Left(0), s.Height(settingsTopH), s.ZIndex(4),
			s.Dynamic(func() s.Attr { return s.Right(float32(bar.Get().Right)) }),
		).DragWindow()
		ui.Box().Key("top-drag-r").Style(
			s.Position(s.Absolute), s.Right(0), s.ZIndex(4),
			s.Dynamic(func() s.Attr {
				b := bar.Get()
				if b.Right > 0 && float32(b.Height) < settingsTopH {
					return s.Of(s.Top(float32(b.Height)), s.Width(float32(b.Right)), s.Height(settingsTopH-float32(b.Height)))
				}
				return s.Of(s.Top(0), s.Width(0), s.Height(0))
			}),
		).DragWindow()
		ui.Row().Key("top-bar").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(settingsTopH), s.ZIndex(5), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
			f.settingsIsland()
		})

		// Content area below the 64pt top bar; no visible scrollbar.
		ui.ScrollView().Key("page-scroll").Style(s.Position(s.Absolute), s.Top(settingsTopH), s.Bottom(0), s.Left(0), s.Right(0)).
			Scrollbars(false).TrackScroll(f.scroll).Children(func() {
			ui.Column().Key("page-wrap").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(f.pageSig.Get, func(p Page) {
					pgStyle := []s.Attr{
						s.Width(s.Fill), s.MaxWidth(settingsMaxContentW + 2*settingsPagePadX),
						s.Padding(settingsPagePadTop, settingsPagePadX, settingsPagePadBot, settingsPagePadX),
					}
					if !reduceMotion() {
						pgStyle = append(pgStyle,
							ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true, Pose: true}),
							s.Enter(s.Opacity(0), s.Y(6)),
						)
					}
					pg := ui.Column().Key(fmt.Sprintf("page-%d", p)).Style(pgStyle...)
					pg.Children(func() {
						ui.Show(func() bool { return f.host.SettingsBroken() }, settingsBrokenBanner)
						f.settingsPageBodyFor(p)
					})
				})
			})
		})

		// Top 16pt scroll fade directly under the 64pt top zone while scrolled.
		ui.Box().Key("scroll-fade").Style(
			s.Position(s.Absolute), s.Top(settingsTopH), s.Left(0), s.Right(0), s.Height(settingsScrollFadeH), s.ZIndex(3),
			s.Dynamic(func() s.Attr { return s.Opacity(min(max(f.scroll.Y()/12, 0), 1)) }),
			ui.GradientFill(ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: theme.SettingsBackground, At: 0},
					{Color: theme.SettingsBackground.Alpha(0), At: 1},
				},
			}),
		).IgnoreInput(true)

		ui.Show(func() bool {
			return f.recordingSig.Get() != ShortcutNone && f.confirmSig.Get() == nil
		}, f.settingsCaptureLayer)
	})
}

// settingsIsland builds the floating pill navigation centered in the 64pt
// top bar, sharing navCapsuleRow / navCapsuleButton with the panel's bottom
// capsule.
func (f *Feature) settingsIsland() {
	c := ui.Current()
	l := l10n.Loc()
	type islandTab struct {
		id    Page
		icon  *ui.SVG
		label string
	}
	tabs := []islandTab{
		{PageGeneral, navGear, l.General()},
		{PageNotch, navNotch, l.SettingsNotchNav()},
		{PageTray, navTray, l.SettingsTraySection()},
		{PageClipboard, navClip, l.SettingsClipboardSection()},
		{PageAIUsage, navUsage, l.SettingsAISection()},
		{PageShortcuts, navKey, l.SettingsShortcutsSection()},
	}
	if permissionsSupported {
		tabs = append(tabs, islandTab{PagePermissions, navHand, l.PermTitle()})
	}
	tabs = append(tabs, islandTab{PageAbout, navInfo, l.SettingsAboutPage()})

	// The island's collapsed width and each tab label's width; a selected
	// tab's expansion is clamped so the island stays centered clear of the
	// Windows caption buttons even for long translated labels.
	const unselectedW = float32(16 + 18)
	baseW := float32(2*settingsIslandPad+(len(tabs)-1)*settingsIslandGap) + float32(len(tabs))*unselectedW
	labelW := make([]float32, len(tabs))
	poss := make([]*ui.Animated, len(tabs))
	for i, tab := range tabs {
		labelW[i] = ui.ShapeText(tab.label, s.Of(s.FontSize(12.5), s.FontWeight(700)), 0).Width
		tab := tab
		poss[i] = ui.AnimateTo(func() float32 {
			if f.pageSig.Get() == tab.id {
				return 1
			}
			return 0
		}, fadeOr(settingsIslandTabSpring))
	}
	expand := func(i int) float32 {
		k := max(poss[i].Get(), 0)
		var extra float32
		for j := range tabs {
			extra += (12 + labelW[j]) * max(poss[j].Get(), 0)
		}
		limit := c.Size().Get().Width - 2*float32(c.TitleBar().Get().Right) - 2 - baseW
		if c.TitleBar().Get().Right > 0 && extra > limit && extra > 0 {
			k *= max(limit, 0) / extra
		}
		return k
	}

	island := settingsui.CapsuleRow("settings-island", settingsIslandH, settingsIslandPad, settingsIslandGap).
		Style(
			s.Background(theme.SettingsIslandBackground),
			s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 22, Spread: 0, Color: s.RGBA(0, 0, 0, 0.40)}),
		)
	island.Children(func() {
		for i, tab := range tabs {
			tab, i := tab, i
			isOn := func() bool { return f.pageSig.Get() == tab.id }
			color := func() s.Color {
				if isOn() {
					return theme.Ink
				}
				return theme.SettingsInkMuted
			}
			attrs := []s.Attr{
				s.Height(settingsIslandBtnH), s.Radius(settingsIslandBtnH / 2),
				s.Align(s.Center), s.Justify(s.Center),
				s.Padding(func() s.Edges {
					k := expand(i)
					return s.Pad(0, 9+4*min(k, 1.15), 0, 9+min(k, 1.15))
				}),
				s.Background(func() s.Color {
					if isOn() {
						return theme.SettingsIslandOn
					}
					return s.Transparent
				}),
			}
			b := ui.ButtonBase().Key(fmt.Sprintf("tab-%d", tab.id)).Style(attrs...).Label(tab.label).Tooltip(tab.label)
			b.Children(func() {
				iconBox := ui.Box().Key("ic-box").Style(s.Width(16), s.Height(16))
				iconBox.Children(func() {
					ui.Icon(tab.icon).Key("ic").Style(s.Width(16), s.Height(16), s.TextColor(color))
					if tab.id == PagePermissions && permissionsSupported {
						ui.Dynamic(func() {
							_ = f.rev.Get()
							if len(f.missingSystemPermissions()) > 0 {
								ui.Box().Key("perm-dot").Style(s.Position(s.Absolute), s.Right(-1), s.Top(-1), s.Width(6), s.Height(6), s.Radius(3), s.Background(theme.Warning), s.BorderWidth(1), s.BorderColor(theme.SettingsIslandBackground))
							}
						})
					}
				})
				ui.Row().Key("lb-slot").Style(
					s.Align(s.Center), s.Overflow(s.Clip),
					s.Width(func() float32 { return (7 + labelW[i]) * expand(i) }),
					s.Opacity(func() float32 { return min(expand(i), 1) }),
				).Children(func() {
					ui.Box().Key("lb-gap").Style(s.Width(7), s.NoShrink(true))
					settingsui.Text(tab.label, 12.5).Style(s.SingleLine(true), s.FontWeight(s.Weight(700)), s.TextColor(color))
				})
			})
			b.OnClick(func() { f.SetPage(tab.id) })
		}
	})
}

// settingsBrokenBanner explains an unreadable settings.json above the page's
// content: preference groups below it are locked.
func settingsBrokenBanner() {
	l := l10n.Loc()
	ui.Column().Key("broken").Style(s.Margin(8, 0, 12, 0), s.Padding(10, 12), s.Gap(4), s.Radius(12), s.Background(theme.Danger.Alpha(0.12)), s.BorderWidth(0.5), s.BorderColor(theme.Danger.Alpha(0.35))).Children(func() {
		settingsui.Text(l.SettingsBrokenTitle(), 12).Style(s.FontWeight(s.Weight(700)), s.TextColor(theme.Danger))
		settingsui.Text(l.SettingsBrokenBody(), 11.5).Style(s.TextColor(theme.SettingsInkMuted))
	})
}

func (f *Feature) settingsPageBody() {
	f.settingsPageBodyFor(f.page)
}

func (f *Feature) settingsPageBodyFor(page Page) {
	// Pages without a transient text field rebuild their small control groups
	// when preferences state changes (a menu choice, a system probe, a save);
	// the AI page keeps its quota editor mounted and updates its own controls.
	dynamic := func(body func()) {
		ui.Dynamic(func() {
			_ = f.rev.Get()
			body()
		})
	}
	switch page {
	case PageGeneral:
		dynamic(f.settingsGeneralPage)
	case PageNotch:
		dynamic(f.settingsNotchPage)
	case PageTray:
		dynamic(f.settingsTrayPage)
	case PageClipboard:
		dynamic(f.settingsClipboardPage)
	case PageAIUsage:
		f.settingsAIUsagePage()
	case PageShortcuts:
		f.settingsShortcutsPage()
	case PagePermissions:
		dynamic(f.settingsPermissionsPage)
	case PageAbout:
		dynamic(f.settingsAboutPage)
	}
}

// Group builds a v6 section: 12pt/700/ink3 header (margin-top 8 for the
// first section, 20 for subsequent ones; 7pt below, 4pt left inset), #17181B
// 12pt-rounded card without border, and optional muted footnote.
func Group(key, title, foot string, fn func()) {
	settingsGroupAt(key, title, foot, false, fn)
}

func FirstGroup(key, title, foot string, fn func()) {
	settingsGroupAt(key, title, foot, true, fn)
}

func settingsGroupAt(key, title, foot string, first bool, fn func()) {
	topGap := float32(20)
	if first {
		topGap = 8
	}
	ui.Column().Key("grp-" + key).Style(s.Width(s.Fill)).Children(func() {
		if title != "" {
			settingsui.Text(title, 12).Style(
				s.SingleLine(true), s.FontWeight(s.Weight(700)),
				s.TextColor(theme.SettingsInkMuted), s.Padding(topGap, 0, 7, 4),
			)
		} else {
			ui.Box().Key("grp-gap-" + key).Style(s.Height(topGap))
		}
		ui.Column().Key("card-"+key).Style(s.Radius(12), s.Background(theme.SettingsCardBackground), s.Width(s.Fill), s.Overflow(s.Clip)).Children(fn)
		if foot != "" {
			settingsui.Text(foot, 11.5).Style(
				s.TextColor(theme.SettingsInkMuted), s.Padding(10, 4, 0, 4), s.MaxWidth(460),
			)
		}
	})
}

func GroupRows(key, title, foot string, disabled bool, fn func()) {
	Group(key, title, foot, func() {
		ui.Column().Key("rows-" + key).Style(s.Width(s.Fill)).Disabled(disabled).Children(fn)
	})
}

func FirstGroupRows(key, title, foot string, disabled bool, fn func()) {
	FirstGroup(key, title, foot, func() {
		ui.Column().Key("rows-" + key).Style(s.Width(s.Fill)).Disabled(disabled).Children(fn)
	})
}

func ToggleRow(key, label, caption string, on bool, apply func(bool) bool) {
	ToggleRowCap(key, label, caption, theme.SettingsInkMuted, on, apply)
}

func ToggleRowCap(key, label, caption string, captionColor s.Color, on bool, apply func(bool) bool) {
	SwitchRow(key, label, caption, captionColor, nil, on, apply)
}

// settingsMark draws a row's lead logo inside a 20×20 slot scaled to 16pt.

// Switch is the 38×22 v6 switch with a 220ms spring knob.
func Switch(on *ui.Signal[bool], label string) ui.Element {
	c := ui.Current()
	pos := ui.AnimateTo(func() float32 {
		if on.Get() {
			return 1
		}
		return 0
	}, fadeOr(settingsSwitchSpring))
	sw := ui.SwitchBase(on).Style(
		s.Width(38), s.Height(22), s.NoShrink(true), s.Radius(11),
		s.Dynamic(func() s.Attr {
			k := min(max(pos.Get(), 0), 1)
			return s.Background(theme.SettingsSwitchOff.Mix(theme.Accent, k))
		}),
	).Label(label)
	rtl := ui.Untrack(func() bool { return c.Direction() == ui.RightToLeft })
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		k := min(max(pos.Peek(), 0), 1)
		at := k
		if rtl {
			at = 1 - k
		}
		knob := ui.Rect{X: r.X + 2 + at*16, Y: r.Y + 2, W: 18, H: 18}
		p.Shadow(knob, 9, 0, 1, 2, 0, s.RGBA(0, 0, 0, 0.35))
		p.Fill(knob, s.RGB(255, 255, 255), 9)
	})
	ui.Effect(func() {
		pos.Get()
		sw.Repaint()
	})
	return sw
}

func SwitchRow(key, label, caption string, captionColor s.Color, lead func(), on bool, apply func(bool) bool) {
	onSig := ui.NewSignal(on)
	row := ui.ToggleBase(onSig).Key("toggle-"+key).Style(
		s.Width(s.Fill), s.Align(s.Center), s.Gap(14), s.MinHeight(settingsui.RowMinHeight),
		s.Padding(settingsui.RowPadY, settingsui.RowPadX),
		s.Hover(s.Background(theme.SettingsRowHover)),
	).Label(label)
	var sw ui.Element
	row.Children(func() {
		if lead != nil {
			lead()
		}
		settingsui.RowTextColor(label, caption, captionColor)
		sw = Switch(onSig, label)
	})
	changed := func() {
		want := onSig.Peek()
		if !apply(want) {
			onSig.Set(!want)
		}
	}
	row.OnChange(changed)
	sw.OnChange(changed)
}

func Row(key, label, caption string, fn func()) {
	settingsui.RowLine(key).Children(func() {
		settingsui.RowText(label, caption)
		fn()
	})
}

func ChoiceSegments(current int, choices []int, format func(int) string) (labels []string, values []int, selected int) {
	values = slices.Clone(choices)
	if !slices.Contains(values, current) {
		values = append(values, current)
	}
	slices.Sort(values)
	selected = slices.Index(values, current)
	for _, v := range values {
		labels = append(labels, format(v))
	}
	return labels, values, selected
}

func languageIndex(tag string) int {
	switch tag {
	case "zh-Hans":
		return 1
	case "en":
		return 2
	}
	return 0
}

func languageAt(idx int) string {
	switch idx {
	case 1:
		return "zh-Hans"
	case 2:
		return "en"
	}
	return ""
}

func searchModeIndex(mode settings.SearchMode) int {
	switch mode.Normalized() {
	case settings.SearchModeApps:
		return 1
	case settings.SearchModeFiles:
		return 2
	}
	return 0
}

func searchModeAt(idx int) settings.SearchMode {
	switch idx {
	case 1:
		return settings.SearchModeApps
	case 2:
		return settings.SearchModeFiles
	}
	return settings.SearchModeAll
}

func (f *Feature) setLanguage(tag string) {
	f.host.SetLanguage(tag)
}

func (f *Feature) applyOpenAtLogin(on bool) bool {
	err := f.seams.SetOpenAtLogin(on)
	f.loginOn = f.seams.OpenAtLogin()
	if err != nil {
		f.loginErr = err.Error()
	} else {
		f.loginErr = ""
	}
	f.syncLogin()
	f.repaint()
	return f.loginOn == on
}

func Footnote(key, text string) {
	settingsui.Text(text, 11.5).Style(s.TextColor(theme.SettingsInkMuted), s.Padding(10, 4, 0, 4), s.MaxWidth(460))
}
