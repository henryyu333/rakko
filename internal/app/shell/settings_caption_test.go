package shell

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
	"rakko/locales"
)

// TestUnifiedSettingsIslandAndLayout verifies that macOS and Windows share
// the exact 640pt v6 "小岛" layout: #0B0B0D window background, centered top
// navigation island clearing Windows' 138 DIP caption buttons on every page,
// and single-column scrollable content below the 64pt top bar.
func TestUnifiedSettingsIslandAndLayout(t *testing.T) {
	origWin := l10n.ForWindows
	t.Cleanup(func() {
		l10n.ForWindows = origWin
	})

	for _, tc := range []struct {
		name string
		win  bool
	}{
		{"macOS", false},
		{"Windows", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l10n.ForWindows = tc.win
			for _, lang := range []string{"zh-Hans", "en"} {
				t.Run(lang, func(t *testing.T) {
					l := locales.In(lang)
					tabs := []struct {
						id    appprefs.Page
						label string
					}{
						{appprefs.PageGeneral, l.General()},
						{appprefs.PageNotch, l.SettingsNotchNav()},
						{appprefs.PageTray, l.SettingsTraySection()},
						{appprefs.PageClipboard, l.SettingsClipboardSection()},
						{appprefs.PageAIUsage, l.SettingsAISection()},
						{appprefs.PageShortcuts, l.SettingsShortcutsSection()},
					}
					if permissionsSupported {
						tabs = append(tabs, struct {
							id    appprefs.Page
							label string
						}{appprefs.PagePermissions, l.PermTitle()})
					}
					tabs = append(tabs, struct {
						id    appprefs.Page
						label string
					}{appprefs.PageAbout, l.SettingsAboutPage()})

					a := &rakko{
						dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
						appNames: map[string]string{},
					}
					v := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
					if tc.win {
						v.SetTitleBar(ui.TitleBar{Height: 32, Right: 138})
					}
					v.SetLocale(lang)
					v.Frame()

					img := v.Image()
					if c := img.RGBAAt(2, 2); c.R != 11 || c.G != 11 || c.B != 13 {
						t.Fatalf("background at (2,2) = %v, want #0B0B0D", c)
					}

					for _, tab := range tabs {
						if err := v.Click(tab.label); err != nil {
							t.Fatalf("click tab %q: %v", tab.label, err)
						}
						v.Frame()
						v.Frame()
						if a.prefsFeature().Page() != tab.id {
							t.Fatalf("clicking %q left page=%v, want %v", tab.label, a.prefsFeature().Page(), tab.id)
						}

						first, ok := v.Find(tabs[0].label)
						if !ok {
							t.Fatalf("first tab %q missing", tabs[0].label)
						}
						last, ok := v.Find(tabs[len(tabs)-1].label)
						if !ok {
							t.Fatalf("last tab %q missing", tabs[len(tabs)-1].label)
						}
						islandLeft := first.X - appprefs.IslandPad
						islandRight := last.X + last.W + appprefs.IslandPad
						center := (islandLeft + islandRight) / 2
						if diff := math.Abs(float64(center - float32(appprefs.DefaultWidth)/2)); diff > 1.0 {
							t.Errorf("page %v: island center=%.1f, want %.1f (diff=%.1f)",
								tab.id, center, float32(appprefs.DefaultWidth)/2, diff)
						}
						if tc.win && islandRight > float32(appprefs.DefaultWidth-138) {
							t.Errorf("page %v (%s): island right %.1f overlaps 138pt caption buttons (max %.1f)",
								tab.id, lang, islandRight, float32(appprefs.DefaultWidth-138))
						}
					}
				})
			}
		})
	}
}

func TestSettingsThemeAndSegmentedParity(t *testing.T) {
	if got := theme.SettingsThemeFor(false).Font; got != "" {
		t.Fatalf("macOS settings theme font = %q, want empty", got)
	}
	if got := theme.SettingsThemeFor(true).Font; got != "Segoe UI, Microsoft YaHei UI" {
		t.Fatalf("Windows settings theme font = %q", got)
	}

	orig := l10n.ForWindows
	l10n.ForWindows = true
	t.Cleanup(func() { l10n.ForWindows = orig })

	selected := ui.NewSignal(0)
	var segChanged bool
	v := newRealTester(func() {
		c := ui.Current()
		c.SetTheme(theme.SettingsThemeFor(true))
		sg := settingsui.Segmented("lang", "Language", selected, "跟随系统", "简体中文", "English")
		sg.OnChange(func() { segChanged = true })
	}, 400, 80)
	v.Frame()
	if _, ok := v.Find("English"); !ok {
		t.Fatal("English segment missing")
	}
	v.Click("English")
	if !segChanged || selected.Peek() != 2 {
		t.Fatalf("clicking English segment gave changed=%v selected=%d, want true / 2", segChanged, selected.Peek())
	}
}

func TestWindowsSettingsScrolledShortcutsTopRowStartsRecording(t *testing.T) {
	orig := l10n.ForWindows
	l10n.ForWindows = true
	t.Cleanup(func() { l10n.ForWindows = orig })

	const caption = 32
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), locale: "zh-Hans",
		appNames: map[string]string{},
	}
	a.prefsFeature().SetPage(appprefs.PageShortcuts)
	v := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	v.SetTitleBar(ui.TitleBar{Height: caption, Right: 138})
	v.SetLocale("zh-Hans")
	v.Frame()

	for range 30 {
		v.Scroll(ui.Point{X: appprefs.DefaultWidth / 2, Y: float32(appprefs.DefaultHeight) / 2}, 0, 400)
		v.Frame()
	}

	l := a.appLoc()
	editable := []struct {
		kind  appprefs.ShortcutKind
		label string
	}{
		{appprefs.ShortcutToggle, l.SettingsShortcutTray()},
		{appprefs.ShortcutClipboard, l.SettingsShortcutClipboard()},
		{appprefs.ShortcutOpenTray, l.SettingsShortcutOpenTray()},
		{appprefs.ShortcutPlayPause, l.SettingsShortcutPlayPause()},
		{appprefs.ShortcutPrevious, l.SettingsShortcutPrevious()},
		{appprefs.ShortcutNext, l.SettingsShortcutNext()},
		{appprefs.ShortcutCapture, l.SettingsShortcutOCR()},
		{appprefs.ShortcutScreenshot, l.SettingsShortcutScreenshot()},
		{appprefs.ShortcutTools, l.SettingsShortcutTools()},
		{appprefs.ShortcutUsage, l.SettingsShortcutUsage()},
		{appprefs.ShortcutAwake, l.SettingsShortcutAwake()},
		{appprefs.ShortcutNote, l.SettingsShortcutNewNote()},
		{appprefs.ShortcutBoard, l.SettingsShortcutNewBoard()},
		{appprefs.ShortcutPet, l.SettingsShortcutPet()},
		{appprefs.ShortcutAppSwitch, l.SettingsShortcutAppSwitch()},
	}

	var topKind appprefs.ShortcutKind
	var topLabel string
	var topRect ui.Rect
	found := false
	access := v.AccessAll()
	for _, row := range editable {
		r, ok := shownTextRect(v, access, row.label)
		if !ok {
			continue
		}
		if r.Y+r.H <= appprefs.TopBarHeight {
			continue
		}
		if !found || r.Y < topRect.Y {
			found = true
			topKind = row.kind
			topLabel = row.label
			topRect = r
		}
	}
	if !found {
		t.Fatal("no editable shortcut row found after scrolling to bottom")
	}
	if topRect.Y < appprefs.TopBarHeight {
		t.Fatalf("top visible shortcut row %q starts at y=%.1f, inside top DragWindow [0,%d)", topLabel, topRect.Y, appprefs.TopBarHeight)
	}

	v.ClickAt(ui.Point{X: topRect.X + topRect.W/2, Y: topRect.Y + topRect.H/2})
	v.Frame()
	if a.prefsFeature().Recording() != topKind {
		t.Fatalf("clicking top visible scrolled row %q (rect=%+v) recorded %v, want %v",
			topLabel, topRect, a.prefsFeature().Recording(), topKind)
	}
}

func TestSettingsResizeLayoutsAndBounds(t *testing.T) {
	origWin := l10n.ForWindows
	origFit := settingsui.Fit
	t.Cleanup(func() {
		l10n.ForWindows = origWin
		settingsui.Fit = origFit
	})

	sizes := []struct {
		name string
		w, h int
	}{
		{"min", appprefs.MinWidth, appprefs.MinHeight},
		{"default", appprefs.DefaultWidth, appprefs.DefaultHeight},
		{"wide", 1000, 800},
	}

	for _, tc := range []struct {
		name string
		win  bool
	}{
		{"macOS", false},
		{"Windows", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l10n.ForWindows = tc.win
			for _, lang := range []string{"zh-Hans", "en"} {
				t.Run(lang, func(t *testing.T) {
					l := locales.In(lang)
					tabs := []struct {
						id    appprefs.Page
						label string
					}{
						{appprefs.PageGeneral, l.General()},
						{appprefs.PageNotch, l.SettingsNotchNav()},
						{appprefs.PageTray, l.SettingsTraySection()},
						{appprefs.PageClipboard, l.SettingsClipboardSection()},
						{appprefs.PageAIUsage, l.SettingsAISection()},
						{appprefs.PageShortcuts, l.SettingsShortcutsSection()},
					}
					if permissionsSupported {
						tabs = append(tabs, struct {
							id    appprefs.Page
							label string
						}{appprefs.PagePermissions, l.PermTitle()})
					}
					tabs = append(tabs, struct {
						id    appprefs.Page
						label string
					}{appprefs.PageAbout, l.SettingsAboutPage()})

					for _, sz := range sizes {
						t.Run(sz.name, func(t *testing.T) {
							var fitIssues []string
							settingsui.Fit = func(msg string) {
								fitIssues = append(fitIssues, msg)
							}
							a := &rakko{
								dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
								appNames: map[string]string{},
							}
							v := newRealTester(a.prefsFeature().View, float32(sz.w), float32(sz.h))
							if tc.win {
								v.SetTitleBar(ui.TitleBar{Height: 32, Right: 138})
							}
							v.SetLocale(lang)
							v.Frame()

							for _, tab := range tabs {
								fitIssues = nil
								a.prefsFeature().SetPage(tab.id)
								v.Frame()
								v.Frame()
								if len(fitIssues) > 0 {
									t.Errorf("page %v at %dx%d clipped labels: %v", tab.id, sz.w, sz.h, fitIssues)
								}

								first, ok1 := v.Find(tabs[0].label)
								last, ok2 := v.Find(tabs[len(tabs)-1].label)
								if !ok1 || !ok2 {
									t.Fatalf("island tabs missing on page %v", tab.id)
								}
								islandLeft := first.X - appprefs.IslandPad
								islandRight := last.X + last.W + appprefs.IslandPad
								center := (islandLeft + islandRight) / 2
								if diff := math.Abs(float64(center - float32(sz.w)/2)); diff > 1.5 {
									t.Errorf("page %v at %dx%d: island center=%.1f, want %.1f",
										tab.id, sz.w, sz.h, center, float32(sz.w)/2)
								}
								if !tc.win && islandLeft < 78 {
									t.Errorf("page %v at %dx%d: island left=%.1f overlaps macOS traffic lights (<78)",
										tab.id, sz.w, sz.h, islandLeft)
								}
								if tc.win && !permissionsSupported && islandRight > float32(sz.w-138) {
									t.Errorf("page %v at %dx%d: island right=%.1f overlaps Windows caption buttons (>%.1f)",
										tab.id, sz.w, sz.h, islandRight, float32(sz.w-138))
								}
							}

							// At 1000px wide, content column must cap at 720pt centered (left edge at 140pt).
							if sz.w == 1000 {
								a.prefsFeature().SetPage(appprefs.PageGeneral)
								v.Frame()
								v.Frame()
								row, ok := v.Find(l.LanguageRow())
								if !ok {
									t.Fatal("LanguageRow missing")
								}
								// row is inside card with 14pt horizontal padding -> card left = row.X - 14.
								cardLeft := row.X - settingsui.RowPadX
								wantLeft := float32(sz.w-appprefs.MaxContentWidth) / 2
								if math.Abs(float64(cardLeft-wantLeft)) > 2.0 {
									t.Errorf("at width %d, card left=%.1f, want %.1f (content capped at %d)",
										sz.w, cardLeft, wantLeft, appprefs.MaxContentWidth)
								}
							}
						})
					}
				})
			}
		})
	}
}

func TestSettingsWindowMinSizeAddsBorderOnWindows(t *testing.T) {
	outer := mygo.Rectangle{X: 100, Y: 100, Width: 656, Height: 608}
	inner := mygo.Rectangle{X: 108, Y: 100, Width: 640, Height: 600}

	macW, macH := appprefs.SettingsWindowMinSize(false, outer, inner)
	if macW != appprefs.MinWidth || macH != appprefs.MinHeight {
		t.Fatalf("macOS min size = %dx%d, want %dx%d", macW, macH, appprefs.MinWidth, appprefs.MinHeight)
	}

	winW, winH := appprefs.SettingsWindowMinSize(true, outer, inner)
	if winW != appprefs.MinWidth+16 || winH != appprefs.MinHeight+8 {
		t.Fatalf("Windows min size = %dx%d, want %dx%d", winW, winH, appprefs.MinWidth+16, appprefs.MinHeight+8)
	}

	// Subtracting the window's non-client border leaves exact 600x420 content.
	if gotW, gotH := winW-(outer.Width-inner.Width), winH-(outer.Height-inner.Height); gotW != appprefs.MinWidth || gotH != appprefs.MinHeight {
		t.Fatalf("Windows min content = %dx%d, want %dx%d", gotW, gotH, appprefs.MinWidth, appprefs.MinHeight)
	}

	// Zero or negative frame delta never shrinks below appprefs.MinWidth x appprefs.MinHeight.
	clampedW, clampedH := appprefs.SettingsWindowMinSize(true, inner, outer)
	if clampedW != appprefs.MinWidth || clampedH != appprefs.MinHeight {
		t.Fatalf("clamped min size = %dx%d, want %dx%d", clampedW, clampedH, appprefs.MinWidth, appprefs.MinHeight)
	}
}
