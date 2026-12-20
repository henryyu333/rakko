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
	if f.win != nil {
		f.loginOn, f.loginErr = f.seams.OpenAtLogin(), ""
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
	f.recording = ShortcutNone
	if !permissionsSupported && f.page == PagePermissions {
		f.page = PageGeneral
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
	f.page = page
	f.scroll.Y = 0
	if page == PageNotch {
		f.host.RefreshDisplayOptions()
	}
	f.EndShortcutRecording()
	f.repaint()
}

// settingsView draws the Settings window: scrollable page content below the
// 64pt top drag zone, the 16pt top scroll fade, the centered top island
// navigation, and (while recording a shortcut) the key-capture overlay.
func (f *Feature) View(c *ui.Context) {
	c.SetTheme(theme.SettingsThemeFor(l10n.ForWindows))
	c.Root().Background(theme.SettingsBackground)

	recording := f.recording != ShortcutNone
	pending := f.confirm != nil
	switch {
	case pending:
		c.OnShortcut(0, ui.KeyEscape, f.CancelShortcutConfirm)
	case f.win != nil && recording:
	case f.win != nil:
		c.OnShortcut(0, ui.KeyEscape, f.win.Close)
		c.OnShortcut(ui.Cmd, ui.KeyW, f.win.Close)
	}

	win := ui.Box(c.Key("win")).Fill().Background(theme.SettingsBackground)
	if pending {
		win = win.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				f.CancelShortcutConfirm()
			}
			return false
		})
	}
	win.Children(func() {
		// Top 64pt drag region (clearing any Windows caption buttons on the right)
		// with the floating island navigation centered inside it. Placed first in
		// tree/focus order with ZIndex(5) so navigation stays above scrolled content.
		bar := c.TitleBar()
		dragRight := float32(bar.Right)
		ui.Box(c.Key("top-drag")).Absolute().Top(0).Left(0).Right(dragRight).Height(settingsTopH).
			ZIndex(4).DragWindow()
		if dragRight > 0 && float32(bar.Height) < settingsTopH {
			ui.Box(c.Key("top-drag-r")).Absolute().Top(float32(bar.Height)).Right(0).Width(dragRight).
				Height(settingsTopH - float32(bar.Height)).ZIndex(4).DragWindow()
		}
		ui.Row(c.Key("top-bar")).Absolute().Top(0).Left(0).Right(0).Height(settingsTopH).
			ZIndex(5).Center().PassThrough().Children(func() {
			f.settingsIsland(c)
		})

		// Content area below the 64pt top bar; no visible scrollbar.
		ui.Scroll(c.Key("page-scroll")).Absolute().Top(settingsTopH).Bottom(0).Left(0).Right(0).
			Scrollbars(false).TrackScroll(&f.scroll).Children(func() {
			enterAnim := ui.ElementTransition{
				Duration: 260 * time.Millisecond,
				Ease:     ui.EaseOut,
				Enter:    &ui.Motion{Y: 6, Opacity: 0},
			}
			if reduceMotion(c) {
				enterAnim = ui.ElementTransition{Duration: -1}
			}
			ui.Column(c.Key("page-wrap")).FillWidth().AlignItems(ui.Center).Children(func() {
				pg := ui.Column(c.Key(fmt.Sprintf("page-%d", f.page))).
					FillWidth().MaxWidth(settingsMaxContentW+2*settingsPagePadX).
					Padding(settingsPagePadTop, settingsPagePadX, settingsPagePadBot, settingsPagePadX).
					Transition(enterAnim)
				pg.Children(func() {
					if f.host.SettingsBroken() {
						settingsBrokenBanner(c)
					}
					f.settingsPageBody(c)
				})
			})
		})

		// Top 16pt scroll fade directly under the 64pt top zone while scrolled.
		if fadeAlpha := min(max(f.scroll.Y/12, 0), 1); fadeAlpha > 0 {
			ui.Box(c.Key("scroll-fade")).Absolute().Top(settingsTopH).Left(0).Right(0).
				Height(settingsScrollFadeH).ZIndex(3).IgnoreInput(true).Opacity(fadeAlpha).
				LinearGradient(ui.LinearGradient{
					Angle: 180,
					Stops: []ui.GradientStop{
						{Color: theme.SettingsBackground, At: 0},
						{Color: theme.SettingsBackground.Alpha(0), At: 1},
					},
				})
		}

		if recording && !pending {
			f.settingsCaptureLayer(c)
		}
	})
}

// settingsIsland builds the floating pill navigation centered in the 64pt
// top bar, sharing navCapsuleRow / navCapsuleButton with the panel's bottom
// capsule.
func (f *Feature) settingsIsland(c *ui.Context) {
	l := l10n.Loc(c)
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

	missingPerm := permissionsSupported && len(f.missingSystemPermissions()) > 0
	island := settingsui.CapsuleRow(c, "settings-island", settingsIslandH, settingsIslandPad, settingsIslandGap).
		Background(theme.SettingsIslandBackground).
		Shadow(0, 8, 22, 0, ui.RGBA(0, 0, 0, 0.40))
	island.Children(func() {
		for _, tab := range tabs {
			tab := tab
			on := f.page == tab.id
			b := settingsui.CapsuleButton(c, fmt.Sprintf("tab-%d", tab.id), tab.label, 0, settingsIslandBtnH,
				theme.SettingsIslandOn, ui.Color{}, on, !on)
			target := float32(0)
			if on {
				target = 1
			}
			k := b.AnimateTo("expand", target, fadeOr(c, settingsIslandTabSpring))
			pos := max(k, 0)
			b.Padding(0, 9+4*min(pos, 1.15), 0, 9+1*min(pos, 1.15))

			color := theme.SettingsInkMuted
			if on {
				color = theme.Ink
			} else if b.Hovered() {
				color = theme.Ink2
			}
			labelW, _ := c.MeasureText(0, ui.Span{Text: tab.label, Size: 12.5, Weight: 700})
			slotW := (7 + labelW) * pos
			b.Children(func() {
				iconBox := ui.Box(c.Key("ic-box")).Size(16, 16)
				iconBox.Children(func() {
					ui.Icon(c.Key("ic"), tab.icon).Size(16, 16).TextColor(color)
					if tab.id == PagePermissions && missingPerm {
						ui.Box(c.Key("perm-dot")).Absolute().Right(-1).Top(-1).Size(6, 6).Radius(3).
							Background(theme.Warning).Border(1, theme.SettingsIslandBackground)
					}
				})
				if slotW > 0.5 {
					ui.Row(c.Key("lb-slot")).Width(slotW).AlignItems(ui.Center).Clip().
						Opacity(min(pos, 1)).Children(func() {
						ui.Box(c.Key("lb-gap")).Width(7).Shrink(0)
						settingsui.Text(c, tab.label, 12.5).SingleLine().FontWeight(700).TextColor(color)
					})
				}
			})
			if b.Clicked() {
				f.SetPage(tab.id)
			}
		}
	})
}

// settingsBrokenBanner explains an unreadable settings.json above the page's
// content: preference groups below it are locked.
func settingsBrokenBanner(c *ui.Context) {
	l := l10n.Loc(c)
	ui.Column(c.Key("broken")).Margin(8, 0, 12, 0).Padding(10, 12).Gap(4).Radius(12).
		Background(theme.Danger.Alpha(0.12)).
		Border(0.5, theme.Danger.Alpha(0.35)).Children(func() {
		settingsui.Text(c, l.SettingsBrokenTitle(), 12).FontWeight(700).TextColor(theme.Danger)
		settingsui.Text(c, l.SettingsBrokenBody(), 11.5).TextColor(theme.SettingsInkMuted)
	})
}

func (f *Feature) settingsPageBody(c *ui.Context) {
	f.settingsPageBodyFor(c, f.page)
}

func (f *Feature) settingsPageBodyFor(c *ui.Context, page Page) {
	switch page {
	case PageGeneral:
		f.settingsGeneralPage(c)
	case PageNotch:
		f.settingsNotchPage(c)
	case PageTray:
		f.settingsTrayPage(c)
	case PageClipboard:
		f.settingsClipboardPage(c)
	case PageAIUsage:
		f.settingsAIUsagePage(c)
	case PageShortcuts:
		f.settingsShortcutsPage(c)
	case PagePermissions:
		f.settingsPermissionsPage(c)
	case PageAbout:
		f.settingsAboutPage(c)
	}
}

// Group builds a v6 section: 12pt/700/ink3 header (margin-top 8 for the
// first section, 20 for subsequent ones; 7pt below, 4pt left inset), #17181B
// 12pt-rounded card without border, and optional muted footnote.
func Group(c *ui.Context, key, title, foot string, fn func()) {
	settingsGroupAt(c, key, title, foot, false, fn)
}

func FirstGroup(c *ui.Context, key, title, foot string, fn func()) {
	settingsGroupAt(c, key, title, foot, true, fn)
}

func settingsGroupAt(c *ui.Context, key, title, foot string, first bool, fn func()) {
	topGap := float32(20)
	if first {
		topGap = 8
	}
	ui.Column(c.Key("grp-" + key)).FillWidth().Children(func() {
		if title != "" {
			settingsui.Text(c, title, 12).SingleLine().FontWeight(700).
				TextColor(theme.SettingsInkMuted).Padding(topGap, 0, 7, 4)
		} else {
			ui.Box(c.Key("grp-gap-" + key)).Height(topGap)
		}
		ui.Column(c.Key("card-" + key)).Radius(12).Background(theme.SettingsCardBackground).
			FillWidth().Clip().Children(fn)
		if foot != "" {
			settingsui.Text(c, foot, 11.5).TextColor(theme.SettingsInkMuted).
				Padding(10, 4, 0, 4).MaxWidth(460)
		}
	})
}

func GroupRows(c *ui.Context, key, title, foot string, disabled bool, fn func()) {
	Group(c, key, title, foot, func() {
		ui.Column(c.Key("rows-" + key)).FillWidth().Disabled(disabled).Children(fn)
	})
}

func FirstGroupRows(c *ui.Context, key, title, foot string, disabled bool, fn func()) {
	FirstGroup(c, key, title, foot, func() {
		ui.Column(c.Key("rows-" + key)).FillWidth().Disabled(disabled).Children(fn)
	})
}

func ToggleRow(c *ui.Context, key, label, caption string, on bool, apply func(bool)) {
	ToggleRowCap(c, key, label, caption, theme.SettingsInkMuted, on, apply)
}

func ToggleRowCap(c *ui.Context, key, label, caption string, captionColor ui.Color, on bool, apply func(bool)) {
	SwitchRow(c, key, label, caption, captionColor, nil, on, apply)
}

// settingsMark draws a row's lead logo inside a 20×20 slot scaled to 16pt.

// Switch is the 38×22 v6 switch with a 220ms spring knob.
func Switch(c *ui.Context, on *bool, label string) ui.Element {
	sw := ui.SwitchBase(c, on).Size(38, 22).Shrink(0).Radius(11).Label(label)
	anim := fadeOr(c, settingsSwitchSpring)
	target := float32(0)
	if *on {
		target = 1
	}
	pos := sw.AnimateTo("knob", target, anim)
	k := min(max(pos, 0), 1)
	sw.Background(theme.SettingsSwitchOff.Mix(theme.Accent, k))
	rtl := c.Direction() == ui.RightToLeft
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		at := k
		if rtl {
			at = 1 - k
		}
		knob := ui.Rect{X: r.X + 2 + at*16, Y: r.Y + 2, W: 18, H: 18}
		p.Shadow(knob, 9, 0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.35))
		p.Fill(knob, ui.RGB(255, 255, 255), 9)
	})
	return sw
}

func SwitchRow(c *ui.Context, key, label, caption string, captionColor ui.Color, lead func(), on bool, apply func(bool)) {
	row := ui.ToggleBase(c.Key("toggle-"+key), &on).FillWidth().AlignItems(ui.Center).
		Gap(14).MinHeight(settingsui.RowMinHeight).Padding(settingsui.RowPadY, settingsui.RowPadX).Label(label)
	if row.Hovered() {
		row.Background(theme.SettingsRowHover)
	}
	var sw ui.Element
	row.Children(func() {
		if lead != nil {
			lead()
		}
		settingsui.RowTextColor(c, label, caption, captionColor)
		sw = Switch(c, &on, label)
	})
	if row.Changed() || sw.Changed() {
		apply(on)
	}
}

func Row(c *ui.Context, key, label, caption string, fn func()) {
	settingsui.RowLine(c, key).Children(func() {
		settingsui.RowText(c, label, caption)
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

func (f *Feature) applyOpenAtLogin(on bool) {
	err := f.seams.SetOpenAtLogin(on)
	f.loginOn = f.seams.OpenAtLogin()
	if err != nil {
		f.loginErr = err.Error()
	} else {
		f.loginErr = ""
	}
	f.repaint()
}

func Footnote(c *ui.Context, key, text string) {
	settingsui.Text(c, text, 11.5).TextColor(theme.SettingsInkMuted).Padding(10, 4, 0, 4).MaxWidth(460)
}
