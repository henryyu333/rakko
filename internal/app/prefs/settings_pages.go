package prefs

// The pages of the Settings window, matching design/explore/settings-v6.html
// ("小岛"): one centered single-column flow per page without page titles or
// hero banners, sharing identical geometry and typography across macOS and
// Windows.

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
)

// settingsGeneralPage: 启动 (open at login, language) and 搜索 (default
// search mode). Only the login item survives a broken settings.json.
func (f *Feature) settingsGeneralPage() {
	l := l10n.Loc()
	FirstGroup("startup", l.SettingsStartupGroup(), "", func() {
		loginCap, capColor := "", theme.SettingsInkMuted
		if f.loginErr != "" {
			loginCap, capColor = f.loginErr, theme.Danger
		}
		ToggleRowCap("login", l10n.OSText(l.SettingsLoginRow(), l.SettingsLoginRowWin()), loginCap, capColor, f.loginOn, f.applyOpenAtLogin)
		settingsui.Sep("login")
		ui.Column().Key("language").Style(mygostyle.Width(mygostyle.Fill)).Disabled(f.settingsBroken()).Children(func() {
			Row("language", l.LanguageRow(), "", func() {
				idx := ui.NewSignal(languageIndex(f.host.Settings().Language))
				sg := settingsui.Segmented("language", l.LanguageRow(), idx,
					l.LanguageFollowSystem(), l.LanguageChinese(), l.LanguageEnglish())
				sg.OnChange(func() {
					f.setLanguage(languageAt(idx.Peek()))
				})
			})
		})
	})

	GroupRows("search", l.SettingsSearchGroup(), "", f.settingsBroken(), func() {
		Row("searchmode", l.SettingsDefaultSearchMode(), "", func() {
			idx := ui.NewSignal(searchModeIndex(f.host.Settings().SearchMode))
			sg := settingsui.Segmented("searchmode", l.SettingsDefaultSearchMode(), idx,
				l.SearchModeAll(), l.SearchModeApps(), l.SearchModeFiles())
			sg.OnChange(func() {
				f.host.SetSearchMode(searchModeAt(idx.Peek()))
			})
		})
	})
}

// settingsNotchPage: 外形 (two preview tiles + optional island position row),
// 桌宠, 实时活动, and 窗口 snapping.
func (f *Feature) settingsNotchPage() {
	l := l10n.Loc()
	FirstGroupRows("shape", l.SettingsShapeGroup(), "", f.settingsBroken(), func() {
		islandSelected := f.host.Settings().ShellStyle.Normalized() == settings.ShellStyleIsland
		ui.Row().Key("shape-tiles").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(12), mygostyle.Gap(10)).Children(func() {
			settingsShapeTile("notch", l10n.OSText(l.ShellStyleNotch(), l.ShellStyleNotchWin()), false, !islandSelected, func() {
				f.host.SetShellStyle(settings.ShellStyleNotch)
			})
			settingsShapeTile("island", l.ShellStyleIsland(), true, islandSelected, func() {
				f.host.SetShellStyle(settings.ShellStyleIsland)
			})
		})
		if f.host.Island() {
			settingsui.Sep("islandpos")
			Row("islandpos", l.SettingsIslandPosRow(), "", func() {
				settingsui.Button("island-reset", l.SettingsIslandReset(), false, f.host.ResetIslandPosition)
			})
		}
		if f.host.NativeNotchGlass() {
			settingsui.Sep("liquid-glass")
			glass := f.host.Settings().LiquidGlass
			ToggleRow("liquid-glass", l.SettingsLiquidGlass(), "", glass.Enabled, func(on bool) bool {
				return f.host.UpdateSettings(func(s *settings.Settings) { s.LiquidGlass.Enabled = on })
			})
			if glass.Enabled {
				settingsui.Sep("liquid-glass-effect")
				Row("liquid-glass-effect", l.SettingsLiquidGlassEffect(), "", func() {
					index := ui.NewSignal(glass.SelectedEffect() - 1)
					sg := settingsui.Segmented("liquid-glass-effect", l.SettingsLiquidGlassEffect(), index,
						l.SettingsLiquidGlassEffectOne(), l.SettingsLiquidGlassEffectTwo())
					sg.OnChange(func() {
						effect := index.Peek() + 1
						f.host.UpdateSettings(func(s *settings.Settings) { s.LiquidGlass.Effect = effect })
					})
				})
			}
		}
	})

	if f.sections.Display != nil {
		f.sections.Display()
	}

	if f.sections.Pet != nil && f.host.HasPetArtwork() {
		f.sections.Pet()
	}

	GroupRows("live", l.SettingsLiveSection(), "", f.settingsBroken(), func() {
		ToggleRow("live-charging", l.SettingsLiveCharging(), "", f.host.Settings().LiveActivities.Charging,
			func(on bool) bool {
				f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Charging = on })
				return f.host.Settings().LiveActivities.Charging == on
			})
		settingsui.Sep("live-charging")
		ToggleRow("live-headphones", l.SettingsLiveHeadphones(), "", f.host.Settings().LiveActivities.Headphones,
			func(on bool) bool {
				f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Headphones = on })
				return f.host.Settings().LiveActivities.Headphones == on
			})
		settingsui.Sep("live-headphones")
		ToggleRow("live-downloads", l.SettingsLiveDownloads(), "", f.host.Settings().LiveActivities.Downloads,
			func(on bool) bool {
				f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Downloads = on })
				return f.host.Settings().LiveActivities.Downloads == on
			})
		settingsui.Sep("live-downloads")
		ToggleRow("live-nowplaying", l.NowPlaying(), "", f.host.Settings().LiveActivities.NowPlaying,
			func(on bool) bool {
				f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.NowPlaying = on })
				return f.host.Settings().LiveActivities.NowPlaying == on
			})
	})

	GroupRows("window", l.SettingsWindowGroup(), "", f.settingsBroken(), func() {
		ToggleRow("snap", l10n.OSText(l.SettingsSnapRow(), l.SettingsSnapRowWin()), "",
			f.host.Settings().SnapWindows, func(on bool) bool {
				f.host.SetSnapWindows(on)
				return f.host.Settings().SnapWindows == on
			})
	})

	f.settingsSysMonGroup()
}

func (f *Feature) settingsSysMonGroup() {
	l := l10n.Loc()
	mon := f.host.Settings().SysMon.Normalized()

	primaryOpts := []string{settings.SysMonMetricCPU, settings.SysMonMetricMem, settings.SysMonMetricNet}
	leftOpts := []string{settings.SysMonWingCPU, settings.SysMonWingMem, settings.SysMonWingNetDown, settings.SysMonWingDisk, settings.SysMonWingBattery}
	rightOpts := []string{settings.SysMonWingNetDown, settings.SysMonWingNetBoth, settings.SysMonWingMem, settings.SysMonWingCPU, settings.SysMonWingBattery}

	GroupRows("sysmon", l.SettingsSysMonGroup(), "", f.settingsBroken(), func() {
		Row("sysmon-primary", l.SettingsSysMonPrimaryRow(), "", func() {
			idx := ui.NewSignal(max(0, slices.Index(primaryOpts, mon.PrimaryMetric)))
			sg := settingsui.Segmented("sysmon-primary", l.SettingsSysMonPrimaryRow(), idx,
				l.SysMonCPU(), l.SysMonMem(), l.SysMonNet())
			sg.OnChange(func() {
				chosen := primaryOpts[idx.Peek()]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.PrimaryMetric = chosen })
			})
		})
		settingsui.Sep("sysmon-primary")
		ToggleRow("sysmon-top-procs", l.SettingsSysMonTopProcsRow(), "", mon.ShowTopProcs,
			func(on bool) bool {
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.ShowTopProcs = on })
				return f.host.Settings().SysMon.Normalized().ShowTopProcs == on
			})
		settingsui.Sep("sysmon-top-procs")
		ToggleRow("sysmon-wings", l10n.OSText(l.SettingsSysMonWingsRow(), l.SettingsSysMonWingsRowWin()), "", mon.WingsEnabled,
			func(on bool) bool {
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingsEnabled = on })
				return f.host.Settings().SysMon.Normalized().WingsEnabled == on
			})
		settingsui.Sep("sysmon-wings")
		Row("sysmon-wing-left", l.SettingsSysMonWingLeftRow(), "", func() {
			idx := ui.NewSignal(max(0, slices.Index(leftOpts, mon.WingLeft)))
			sg := settingsui.Segmented("sysmon-wing-left", l.SettingsSysMonWingLeftRow(), idx,
				l.SysMonCPU(), l.SysMonMem(), l.SysMonDown(), l.SysMonDisk(), l.SysMonBattery())
			if !mon.WingsEnabled {
				sg.Disabled(true)
			}
			sg.OnChange(func() {
				chosen := leftOpts[idx.Peek()]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingLeft = chosen })
			})
		})
		settingsui.Sep("sysmon-wing-left")
		Row("sysmon-wing-right", l.SettingsSysMonWingRightRow(), "", func() {
			idx := ui.NewSignal(max(0, slices.Index(rightOpts, mon.WingRight)))
			sg := settingsui.Segmented("sysmon-wing-right", l.SettingsSysMonWingRightRow(), idx,
				l.SysMonDown(), l.SysMonUpDown(), l.SysMonMem(), l.SysMonCPU(), l.SysMonBattery())
			if !mon.WingsEnabled {
				sg.Disabled(true)
			}
			sg.OnChange(func() {
				chosen := rightOpts[idx.Peek()]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingRight = chosen })
			})
		})
		settingsui.Sep("sysmon-wing-right")
		Row("sysmon-interval", l.SettingsSysMonIntervalRow(), "", func() {
			interval := 0
			if mon.IntervalSec == 2 {
				interval = 1
			}
			idx := ui.NewSignal(interval)
			sg := settingsui.Segmented("sysmon-interval", l.SettingsSysMonIntervalRow(), idx,
				l.SettingsSysMonInterval1s(), l.SettingsSysMonInterval2s())
			sg.OnChange(func() {
				sec := 1
				if idx.Peek() == 1 {
					sec = 2
				}
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.IntervalSec = sec })
			})
		})
	})
}

func settingsShapeTile(key, label string, island, selected bool, onSelect func()) {
	attrs := []mygostyle.Attr{
		mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Radius(10),
		mygostyle.Background(theme.SettingsTile), mygostyle.Padding(10, 10, 8, 10),
	}
	if selected {
		attrs = append(attrs, mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: theme.Accent, Inset: true}))
	} else {
		attrs = append(attrs, mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: theme.SettingsTileRim, Inset: true}))
	}
	b := ui.ButtonBase().Key("shape-" + key).Style(attrs...).Label(label)
	labelColor := theme.Ink2
	if selected {
		labelColor = theme.Ink
	}
	b.Children(func() {
		ui.Column().Key("tile").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(8)).Children(func() {
			scr := ui.Box().Key("scr").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(58), mygostyle.Radius(7), mygostyle.Overflow(mygostyle.Clip), ui.GradientFill(ui.LinearGradient{
				Angle: 165,
				Stops: []ui.GradientStop{
					{Color: mygostyle.Hex("#36456a"), At: 0},
					{Color: mygostyle.Hex("#1d2740"), At: 1},
				},
			}))
			scr.Children(func() {
				ui.Box().Key("bar").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Height(8), mygostyle.Background(mygostyle.RGBA(0, 0, 0, 0.22)))
				if island {
					ui.Row().Key("i-wrap").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(6), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Justify(mygostyle.Center)).Children(func() {
						ui.Box().Key("i").Style(mygostyle.Width(46), mygostyle.Height(15), mygostyle.Background(mygostyle.RGB(0, 0, 0)), mygostyle.Radius(8))
					})
				} else {
					ui.Row().Key("n-wrap").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(0), mygostyle.Left(0), mygostyle.Right(0), mygostyle.Justify(mygostyle.Center)).Children(func() {
						ui.Box().Key("n").Style(mygostyle.Width(52), mygostyle.Height(14), mygostyle.Background(mygostyle.RGB(0, 0, 0)), mygostyle.Radius(0, 0, 7, 7))
					})
				}
			})
			settingsui.Text(label, 12).Style(mygostyle.SingleLine(true), mygostyle.TextColor(labelColor))
		})
	})
	b.OnClick(onSelect)
}

// settingsTrayPage: 整理 (auto-clean retention and remove-after-drag).
func (f *Feature) settingsTrayPage() {
	l := l10n.Loc()
	FirstGroupRows("tidy", l.SettingsTidyGroup(), "", f.settingsBroken(), func() {
		days := max(0, f.host.Settings().RetentionDays)
		labels, values, selected := ChoiceSegments(days, settings.RetentionChoices, func(n int) string {
			if n <= 0 {
				return l.SettingsRetentionNever()
			}
			return l.SettingsRetentionDays(n)
		})
		Row("retention", l.SettingsRetentionRow(), l.SettingsRetentionCaption(), func() {
			idx := ui.NewSignal(selected)
			sg := settingsui.Segmented("retention", l.SettingsRetentionRow(), idx, labels...)
			sg.OnChange(func() {
				f.host.SetRetention(values[idx.Peek()])
			})
		})
		settingsui.Sep("retention")
		ToggleRow("dragout", l.SettingsDragOutRow(), l.SettingsDragOutCaption(),
			f.host.Settings().RemoveAfterDrag, func(on bool) bool {
				f.host.SetRemoveAfterDrag(on)
				return f.host.Settings().RemoveAfterDrag == on
			})
	})
}

// settingsClipboardPage: the recorder switch, 记录 (retention limit) and
// 不记录这些应用. Switching off disables the two groups below but never
// deletes their values or the recorded history.
func (f *Feature) settingsClipboardPage() {
	l := l10n.Loc()
	on := f.host.Settings().ClipboardOn()
	FirstGroupRows("record", l.SettingsClipGroup(), "", f.settingsBroken(), func() {
		ToggleRow("clipboard", l.SettingsClipboardEnableRow(), "", on, func(on bool) bool {
			f.host.SetClipboardEnabled(on)
			return f.host.Settings().ClipboardOn() == on
		})
		settingsui.Sep("clipboard")
		limit := f.host.Settings().ClipboardLimit
		if limit < 1 {
			limit = settings.Default().ClipboardLimit
		}
		labels, values, selected := ChoiceSegments(limit, settings.ClipboardLimits, strconv.Itoa)
		Row("limit", l.SettingsClipboardLimitRow(), "", func() {
			idx := ui.NewSignal(selected)
			sg := settingsui.Segmented("limit", l.SettingsClipboardLimitRow(), idx, labels...)
			if !on {
				sg.Disabled(true)
			}
			sg.OnChange(func() {
				f.host.SetClipboardLimit(values[idx.Peek()])
			})
		})
	})

	rows := func() {
		if len(f.host.Settings().ExcludedApps) == 0 {
			Row("excl-none", l.SettingsClipboardExcludedNone(), "", func() {})
			return
		}
		for i, id := range f.host.Settings().ExcludedApps {
			bundleID := id
			if i > 0 {
				settingsui.Sep("excl-" + bundleID)
			}
			settingsui.RowLine("app-" + bundleID).Children(func() {
				if icon := f.settingsAppIcon(bundleID); icon != nil {
					ui.Image(icon).Key("ic").Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.Radius(5))
				} else {
					ui.Box().Key("ic-slot").Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
						ui.Icon(icons.AppGlyph).Key("ic").Style(mygostyle.Width(20), mygostyle.Height(20), mygostyle.TextColor(theme.SettingsInkMuted))
					})
				}
				ui.Column().Key("id").Style(mygostyle.Gap(1), mygostyle.Grow(1), mygostyle.MinWidth(0)).Children(func() {
					settingsui.Label(f.host.AppName(bundleID), 13, 400).Style(mygostyle.TextColor(theme.Ink))
				})
				settingsui.Button("rm-"+bundleID, l.SettingsClipboardRemove(), false, func() {
					f.host.RemoveExcludedApp(bundleID)
				}).Label(l.SettingsClipboardRemoveLabel(bundleID))
			})
		}
	}
	GroupRows("excluded", l.SettingsClipboardExcludedRow(), "", f.settingsBroken() || !on, rows)
}

// settingsAIUsagePage: the enable group, then the quota, agent-notice and
// approval groups the usage feature provides. The enable group follows
// preferences writes; the usage section keeps its own editor mounted below.
func (f *Feature) settingsAIUsagePage() {
	ui.Dynamic(func() {
		_ = f.rev.Get()
		l := l10n.Loc()
		FirstGroupRows("ai", l.SettingsAIEnableGroup(), "", f.settingsBroken(), func() {
			ToggleRow("aiusage", l10n.OSText(l.SettingsAIEnableRow(), l.SettingsAIEnableRowWin()), "", f.host.Settings().AIUsage.Enabled,
				func(on bool) bool {
					return f.host.UpdateSettings(func(s *settings.Settings) { s.AIUsage.Enabled = on })
				})
			settingsui.Sep("aiusage")
			Row("quota-show", l.SettingsAIQuotaDisplayRow(), "", func() {
				shownValue := 0
				if f.host.Settings().AIUsage.QuotaLeft {
					shownValue = 1
				}
				shown := ui.NewSignal(shownValue)
				sg := settingsui.Segmented("quota-show", l.SettingsAIQuotaDisplayRow(), shown,
					l.SettingsAIQuotaUsed(), l.SettingsAIQuotaLeft())
				if !f.host.Settings().AIUsage.Enabled {
					sg.Disabled(true)
				}
				sg.OnChange(func() {
					left := shown.Peek() == 1
					f.host.UpdateSettings(func(s *settings.Settings) { s.AIUsage.QuotaLeft = left })
				})
			})
		})
	})

	if f.sections.AIUsage != nil {
		f.sections.AIUsage()
	}
}

// petSizeIndex and petSizeAt map the saved size to the segmented control's
// index and back.
func PetSizeIndex(size settings.PetSize) int {
	switch size.Normalized() {
	case settings.PetSizeSmall:
		return 0
	case settings.PetSizeLarge:
		return 2
	}
	return 1
}

func PetSizeAt(index int) settings.PetSize {
	switch index {
	case 0:
		return settings.PetSizeSmall
	case 2:
		return settings.PetSizeLarge
	}
	return settings.PetSizeMedium
}

// settingsShortcutsPage: 全局, 播放, 工具, and read-only panel shortcuts.
func (f *Feature) settingsShortcutsPage() {
	l := l10n.Loc()
	row := func(kind ShortcutKind, label, caption string) {
		ui.Dynamic(func() {
			_ = f.shortcutRev.Get()
			f.settingsShortcutRow(kind, label, caption)
		})
	}
	FirstGroupRows("keys-panel", l.SettingsKeysGlobalGroup(), "", f.settingsBroken(), func() {
		row(ShortcutToggle, l.SettingsShortcutTray(), "")
		settingsui.Sep("sc-toggle")
		row(ShortcutClipboard, l.SettingsShortcutClipboard(), "")
		settingsui.Sep("sc-clipboard")
		row(ShortcutOpenTray, l.SettingsShortcutOpenTray(), "")
	})

	GroupRows("keys-play", l.SettingsShortcutPlaybackGroup(), "", f.settingsBroken(), func() {
		row(ShortcutPlayPause, l.SettingsShortcutPlayPause(), "")
		settingsui.Sep("sc-play")
		row(ShortcutPrevious, l.SettingsShortcutPrevious(), "")
		settingsui.Sep("sc-prev")
		row(ShortcutNext, l.SettingsShortcutNext(), "")
	})

	GroupRows("keys-tools", l.SettingsShortcutToolsGroup(), "", f.settingsBroken(), func() {
		row(ShortcutCapture, l.SettingsShortcutOCR(), "")
		settingsui.Sep("sc-capture")
		row(ShortcutScreenshot, l.SettingsShortcutScreenshot(), "")
		settingsui.Sep("sc-shot")
		row(ShortcutTools, l.SettingsShortcutTools(), "")
		settingsui.Sep("sc-tools")
		row(ShortcutUsage, l.SettingsShortcutUsage(), "")
		settingsui.Sep("sc-usage")
		row(ShortcutAwake, l.SettingsShortcutAwake(), "")
		settingsui.Sep("sc-awake")
		row(ShortcutNote, l.SettingsShortcutNewNote(), "")
		settingsui.Sep("sc-board")
		row(ShortcutBoard, l.SettingsShortcutNewBoard(), "")
		settingsui.Sep("sc-note")
		row(ShortcutPet, l.SettingsShortcutPet(), "")
		settingsui.Sep("sc-pet")
		row(ShortcutAppSwitch, l.SettingsShortcutAppSwitch(), "")
	})

	Group("keys-notch", l10n.OSText(l.SettingsKeysNotchGroup(), l.SettingsKeysNotchGroupWin()), "", func() {
		settingsReadonlyShortcutRow("sc-esc", l.SettingsShortcutEscRow(), "",
			[]string{"Esc"})
		settingsui.Sep("sc-esc")
		settingsReadonlyShortcutRow("sc-select", l.SettingsShortcutSelectRow(), "",
			[]string{"↑", "↓", l10n.OSText("↩", "Enter")})
	})
}

func (f *Feature) settingsShortcutRow(kind ShortcutKind, label, caption string) {
	l := l10n.Loc()
	if p := f.confirm; p != nil && p.kind == kind {
		row := ui.Row().Key(fmt.Sprintf("sc-confirm-%d", kind)).Style(
			mygostyle.Width(mygostyle.Fill), mygostyle.Radius(0), mygostyle.MinHeight(settingsui.RowMinHeight),
			mygostyle.Align(mygostyle.Center), mygostyle.Gap(8), mygostyle.Padding(settingsui.RowPadY, settingsui.RowPadX),
		)
		row.Ref(&f.confirmRow)
		row.Children(func() {
			settingsui.Text(l.SettingsShortcutConfirm(l10n.ShortcutLabel(p.acc)), 12).Style(
				mygostyle.TextColor(theme.Ink2), mygostyle.Grow(1), mygostyle.MinWidth(0),
			)
			settingsConfirmButton(fmt.Sprintf("sc-use-%d", kind), l.SettingsShortcutUseAnyway(), true, f.ConfirmShortcut)
			settingsConfirmButton(fmt.Sprintf("sc-drop-%d", kind), l.SettingsShortcutCancel(), false, f.CancelShortcutConfirm)
		})
		return
	}
	rowCaption, captionColor := caption, theme.SettingsInkMuted
	if f.busy[kind] {
		rowCaption, captionColor = l.SettingsShortcutBusy(), theme.Danger
	}
	recording := f.recording == kind
	if recording {
		f.clearBtn = ui.Element{}
	}
	acc := f.shortcutAcc(kind)
	canClear := acc != ""
	row := ui.ButtonBase().Key(fmt.Sprintf("sc-%d", kind)).Style(
		mygostyle.Width(mygostyle.Fill), mygostyle.Radius(0), mygostyle.MinHeight(settingsui.RowMinHeight),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start), mygostyle.Gap(14),
		mygostyle.Padding(settingsui.RowPadY, settingsui.RowPadX),
		mygostyle.Hover(mygostyle.Background(theme.SettingsRowHover)),
	).Label(label)
	if acc != "" {
		row.Description(l10n.ShortcutLabel(acc))
	}
	rowHovered := ui.NewSignal(false)
	row.OnHover(func(in bool) { rowHovered.Set(in) })
	row.Children(func() {
		settingsui.RowTextColor(label, rowCaption, captionColor)
		ui.Row().Key("keys").Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(4), mygostyle.NoShrink(true)).Children(func() {
			// The clear button sits left of the keycaps, so the right edge
			// of every row stays put whether or not it shows.
			slot := ui.Box().Key("clear-slot").Style(mygostyle.Width(22), mygostyle.Height(22), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
			slot.Children(func() {
				ui.Dynamic(func() {
					hovered := rowHovered.Get()
					switch {
					case recording && canClear:
						// The key-capture layer holds the pointer while a row
						// records; its hit test answers this box.
						clear := settingsShortcutClearButton("clear-rec", l.SettingsShortcutClear(), false, nil)
						clear.Ref(&f.clearBtn)
					case !recording && canClear && hovered:
						settingsShortcutClearButton("clear", l.SettingsShortcutClear(), true, func() {
							f.ClearShortcut(kind)
						})
					}
				})
			})
			if recording {
				ui.Box().Key("rec").Style(mygostyle.Height(24), mygostyle.Radius(6), mygostyle.Padding(0, 10, 0, 10), mygostyle.BorderWidth(1.5), mygostyle.BorderColor(theme.Accent), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
					ui.Row().Key("rec-text").Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
						settingsui.Text(l.SettingsShortcutRecording(), 11.5).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.Accent))
						if canClear {
							// Only a bound row can clear from here; an unset
							// row says just 按下组合键.
							settingsui.Text(l10n.OSText(l.SettingsShortcutClearHint(), l.SettingsShortcutClearHintWin()), 11).Style(
								mygostyle.SingleLine(true), mygostyle.TextColor(theme.SettingsInkMuted),
							)
						}
					})
				})
				return
			}
			if tokens, ok := l10n.ShortcutTokens(acc); ok {
				for i, token := range tokens {
					settingsKeycap(fmt.Sprintf("k%d", i), token, false)
				}
				return
			}
			ui.Box().Key("none").Style(mygostyle.Height(24), mygostyle.Radius(6), mygostyle.Padding(0, 9, 0, 9), mygostyle.BorderWidth(1), mygostyle.BorderColor(theme.SettingsUnsetRim), mygostyle.BorderStyle(mygostyle.Dashed), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
				settingsui.Text(l.SettingsShortcutNoShortcut(), 11.5).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.SettingsInkMuted))
			})
		})
	})
	row.OnClick(func() {
		f.StartShortcutRecording(kind)
	})
}

// settingsShortcutClearButton is the 22pt × that unbinds a shortcut. live
// is false while its row records: the key-capture layer owns the pointer
// then, and answers the box f.clearBtn names.
func settingsShortcutClearButton(key, label string, live bool, fn func()) ui.Element {
	attrs := []mygostyle.Attr{
		mygostyle.Width(22), mygostyle.Height(22), mygostyle.Radius(6),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.NoShrink(true),
	}
	if live {
		attrs = append(attrs, mygostyle.Hover(mygostyle.Background(theme.SettingsControlHover)))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label)
	b.IgnoreInput(!live)
	hovered := ui.NewSignal(false)
	if live {
		b.OnHover(func(in bool) { hovered.Set(in) })
	}
	b.Children(func() {
		ui.Icon(icons.Close).Key("x").Style(
			mygostyle.Width(12), mygostyle.Height(12),
			mygostyle.Dynamic(func() mygostyle.Attr {
				if live && hovered.Get() {
					return mygostyle.TextColor(theme.Ink)
				}
				return mygostyle.TextColor(theme.SettingsInkMuted)
			}),
		)
	})
	if fn != nil {
		b.OnClick(fn)
	}
	return b
}

func settingsConfirmButton(key, label string, primary bool, fn func()) ui.Element {
	attrs := []mygostyle.Attr{
		mygostyle.Height(26), mygostyle.NoShrink(true), mygostyle.Radius(7),
		mygostyle.Padding(0, 12, 0, 12), mygostyle.Align(mygostyle.Center),
	}
	fg := theme.Ink
	if primary {
		fg = mygostyle.RGB(0, 0, 0)
		attrs = append(attrs, mygostyle.Background(theme.Ink))
	} else {
		attrs = append(attrs,
			mygostyle.Background(theme.SettingsControl),
			mygostyle.Hover(mygostyle.Background(theme.SettingsControlHover)),
		)
	}
	b := ui.ButtonBase().Key("btn-" + key).Style(attrs...).Label(label)
	b.Children(func() {
		t := settingsui.Text(label, 12).Style(mygostyle.SingleLine(true), mygostyle.TextColor(fg))
		if primary {
			t.Style(mygostyle.FontWeight(mygostyle.Weight(700)))
		}
	})
	b.OnClick(fn)
	return b
}

func settingsReadonlyShortcutRow(key, label, caption string, tokens []string) {
	settingsui.RowLine(key).Children(func() {
		settingsui.RowText(label, caption)
		ui.Row().Key("keys").Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(4), mygostyle.NoShrink(true)).Children(func() {
			for i, token := range tokens {
				settingsKeycap(fmt.Sprintf("%s-%d", key, i), token, false)
			}
		})
	})
}

// settingsKeycap is a 24pt v6 keycap: #24252A, 6pt corners, bottom hairline,
// 12pt regular label.
func settingsKeycap(key, label string, on bool) {
	attrs := []mygostyle.Attr{
		mygostyle.Height(24), mygostyle.MinWidth(24), mygostyle.Radius(6),
		mygostyle.Padding(0, 7, 0, 7), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
		mygostyle.Background(theme.SettingsControl),
	}
	if on {
		attrs = append(attrs, mygostyle.BorderWidth(1.5), mygostyle.BorderColor(theme.Accent))
	} else {
		attrs = append(attrs, mygostyle.Shadow(mygostyle.BoxShadow{X: 0, Y: -1, Blur: 0, Spread: 0, Color: mygostyle.RGBA(255, 255, 255, 0.06), Inset: true}))
	}
	box := ui.Box().Key("cap-" + key).Style(attrs...)
	box.Children(func() {
		settingsui.Text(label, 12).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.Ink))
	})
}

// settingsPermissionsPage: two untitled cards (live permission statuses and
// the guided-walk switch row).
func (f *Feature) settingsPermissionsPage() {
	l := l10n.Loc()
	permissions := f.SystemPermissionSet(l)
	missing := missingPermissions(permissions)

	FirstGroup("perm-list", "", "", func() {
		for i, p := range permissions {
			if i > 0 {
				settingsui.Sep("perm-" + p.ID)
			}
			granted := p.Enabled()
			row := settingsui.RowLine("perm-" + p.ID).Tooltip(p.Detail)
			row.Children(func() {
				settingsui.RowText(p.Short, "")
				ui.Row().Key("state").Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(14), mygostyle.NoShrink(true)).Children(func() {
					dot := theme.Success
					text := l.SettingsPermOn()
					if !granted {
						dot, text = theme.Warning, l.SettingsPermOff()
					}
					ui.Box().Key("dot").Style(mygostyle.Width(7), mygostyle.Height(7), mygostyle.Radius(4), mygostyle.Background(dot))
					settingsui.Text(text, 11.5).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.SettingsInkMuted))
				})
			})
		}
	})

	Group("perm-ctl", "", "", func() {
		f.settingsPermissionSwitch(permissions, missing)
	})
}

// settingsAboutPage: centered happy otter hero, the update card the update
// feature provides, and 隐私与源代码.
func (f *Feature) settingsAboutPage() {
	c := ui.Current()
	l := l10n.Loc()

	ui.Column().Key("about-hero").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(14, 0, 6, 0), mygostyle.Align(mygostyle.Center)).Children(func() {
		if b := f.host.OtterImage("happy"); b != nil {
			ui.Image(b).Fit(ui.Contain).Key("otter").Style(mygostyle.Width(112), mygostyle.Height(112))
		}
		settingsui.Text(f.host.ProductName(), 22).Style(mygostyle.SingleLine(true), mygostyle.FontWeight(mygostyle.Weight(700)), mygostyle.TextColor(theme.Ink), mygostyle.Margin(4, 0, 0, 0))
		settingsui.Text(l.SettingsAboutVersion(f.AppVersion(), runtime.GOARCH), 12).Style(
			mygostyle.SingleLine(true), mygostyle.TextColor(theme.SettingsInkMuted), mygostyle.Margin(1, 0, 0, 0),
		)
		if days, ok := f.host.CompanionDays(c.Now()); ok {
			text := l.CompanionAboutDays(days)
			if f.host.CompanionClicked() {
				text = l.CompanionAboutThanks(days)
			}
			settingsui.Text(text, 12).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.Ink2), mygostyle.Margin(4, 0, 0, 0))
		}
		ui.Row().Key("about-actions").Style(mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(8), mygostyle.Margin(14, 0, 0, 0)).Children(func() {
			// A staged version has nothing to check: the ready row below
			// owns the restart, and a check would only answer with it.
			settingsui.Button("update", l.SettingsUpdateCheckRow(), false, func() { f.host.CheckUpdates(true) }).
				Disabled(f.host.UpdateBusy())
			settingsui.Button("data", l.SettingsOpenDataFolder(), false, func() {
				if err := f.seams.OpenPath(f.host.DataDir()); err != nil {
					f.host.Report(err)
				}
			})
			settingsui.Button("coffee", l.CompanionAboutCoffee(), false, func() { f.host.OpenSupport() })
		})
	})

	if f.sections.Update != nil {
		f.sections.Update()
	}

	Group("privacy", l.SettingsAboutPrivacyGroup(), "", func() {
		Row("privacy", l.SettingsAboutPrivacy(), l.SettingsAboutPrivacyCaption(), func() {})
		settingsui.Sep("source")
		settingsui.RowLine("source").Tooltip(l.SettingsAboutSourceLicense()).Children(func() {
			settingsui.RowText(l.SettingsAboutSource(), l.SettingsAboutSourceCaption())
			settingsui.Button("source-open", l.SettingsAboutSourceOpen(), false, func() {
				if err := f.seams.OpenExternal(SourceURL); err != nil {
					f.host.Report(err)
				}
			})
		})
	})
}

// SourceURL is the app's public source page.
const SourceURL = "https://github.com/henryyu333/rakko"
