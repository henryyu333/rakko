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

	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
)

// settingsGeneralPage: 启动 (open at login, language) and 搜索 (default
// search mode). Only the login item survives a broken settings.json.
func (f *Feature) settingsGeneralPage(c *ui.Context) {
	l := l10n.Loc(c)
	FirstGroup(c, "startup", l.SettingsStartupGroup(), "", func() {
		loginCap, capColor := "", theme.SettingsInkMuted
		if f.loginErr != "" {
			loginCap, capColor = f.loginErr, theme.Danger
		}
		ToggleRowCap(c, "login", l10n.OSText(l.SettingsLoginRow(), l.SettingsLoginRowWin()), loginCap, capColor, f.loginOn, f.applyOpenAtLogin)
		settingsui.Sep(c, "login")
		ui.Column(c.Key("language")).FillWidth().Disabled(f.settingsBroken()).Children(func() {
			Row(c, "language", l.LanguageRow(), "", func() {
				idx := languageIndex(f.host.Settings().Language)
				if sg := settingsui.Segmented(c, "language", l.LanguageRow(), &idx,
					l.LanguageFollowSystem(), l.LanguageChinese(), l.LanguageEnglish()); sg.Changed() {
					f.setLanguage(languageAt(idx))
				}
			})
		})
	})

	GroupRows(c, "search", l.SettingsSearchGroup(), "", f.settingsBroken(), func() {
		Row(c, "searchmode", l.SettingsDefaultSearchMode(), "", func() {
			idx := searchModeIndex(f.host.Settings().SearchMode)
			if sg := settingsui.Segmented(c, "searchmode", l.SettingsDefaultSearchMode(), &idx,
				l.SearchModeAll(), l.SearchModeApps(), l.SearchModeFiles()); sg.Changed() {
				f.host.SetSearchMode(searchModeAt(idx))
			}
		})
	})
}

// settingsNotchPage: 外形 (two preview tiles + optional island position row),
// 桌宠, 实时活动, and 窗口 snapping.
func (f *Feature) settingsNotchPage(c *ui.Context) {
	l := l10n.Loc(c)
	FirstGroupRows(c, "shape", l.SettingsShapeGroup(), "", f.settingsBroken(), func() {
		islandSelected := f.host.Settings().ShellStyle.Normalized() == settings.ShellStyleIsland
		ui.Row(c.Key("shape-tiles")).FillWidth().Padding(12).Gap(10).Children(func() {
			settingsShapeTile(c, "notch", l10n.OSText(l.ShellStyleNotch(), l.ShellStyleNotchWin()), false, !islandSelected, func() {
				f.host.SetShellStyle(settings.ShellStyleNotch)
			})
			settingsShapeTile(c, "island", l.ShellStyleIsland(), true, islandSelected, func() {
				f.host.SetShellStyle(settings.ShellStyleIsland)
			})
		})
		if f.host.Island() {
			settingsui.Sep(c, "islandpos")
			Row(c, "islandpos", l.SettingsIslandPosRow(), "", func() {
				settingsui.Button(c, "island-reset", l.SettingsIslandReset(), false, f.host.ResetIslandPosition)
			})
		}
		if f.host.NativeNotchGlass() {
			settingsui.Sep(c, "liquid-glass")
			glass := f.host.Settings().LiquidGlass
			ToggleRow(c, "liquid-glass", l.SettingsLiquidGlass(), "", glass.Enabled, func(on bool) {
				f.host.UpdateSettings(func(s *settings.Settings) { s.LiquidGlass.Enabled = on })
			})
			if glass.Enabled {
				settingsui.Sep(c, "liquid-glass-effect")
				Row(c, "liquid-glass-effect", l.SettingsLiquidGlassEffect(), "", func() {
					index := glass.SelectedEffect() - 1
					if style := settingsui.Segmented(c, "liquid-glass-effect", l.SettingsLiquidGlassEffect(), &index,
						l.SettingsLiquidGlassEffectOne(), l.SettingsLiquidGlassEffectTwo()); style.Changed() {
						f.host.UpdateSettings(func(s *settings.Settings) { s.LiquidGlass.Effect = index + 1 })
					}
				})
			}
		}
	})

	if f.sections.Display != nil {
		f.sections.Display(c)
	}

	if f.sections.Pet != nil && f.host.HasPetArtwork() {
		f.sections.Pet(c)
	}

	GroupRows(c, "live", l.SettingsLiveSection(), "", f.settingsBroken(), func() {
		ToggleRow(c, "live-charging", l.SettingsLiveCharging(), "", f.host.Settings().LiveActivities.Charging,
			func(on bool) { f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Charging = on }) })
		settingsui.Sep(c, "live-charging")
		ToggleRow(c, "live-headphones", l.SettingsLiveHeadphones(), "", f.host.Settings().LiveActivities.Headphones,
			func(on bool) { f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Headphones = on }) })
		settingsui.Sep(c, "live-headphones")
		ToggleRow(c, "live-downloads", l.SettingsLiveDownloads(), "", f.host.Settings().LiveActivities.Downloads,
			func(on bool) { f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.Downloads = on }) })
		settingsui.Sep(c, "live-downloads")
		ToggleRow(c, "live-nowplaying", l.NowPlaying(), "", f.host.Settings().LiveActivities.NowPlaying,
			func(on bool) { f.host.SetLiveActivity(func(s *settings.Settings) { s.LiveActivities.NowPlaying = on }) })
	})

	GroupRows(c, "window", l.SettingsWindowGroup(), "", f.settingsBroken(), func() {
		ToggleRow(c, "snap", l10n.OSText(l.SettingsSnapRow(), l.SettingsSnapRowWin()), "",
			f.host.Settings().SnapWindows, f.host.SetSnapWindows)
	})

	f.settingsSysMonGroup(c)
}

func (f *Feature) settingsSysMonGroup(c *ui.Context) {
	l := l10n.Loc(c)
	s := f.host.Settings().SysMon.Normalized()

	primaryOpts := []string{settings.SysMonMetricCPU, settings.SysMonMetricMem, settings.SysMonMetricNet}
	leftOpts := []string{settings.SysMonWingCPU, settings.SysMonWingMem, settings.SysMonWingNetDown, settings.SysMonWingDisk, settings.SysMonWingBattery}
	rightOpts := []string{settings.SysMonWingNetDown, settings.SysMonWingNetBoth, settings.SysMonWingMem, settings.SysMonWingCPU, settings.SysMonWingBattery}

	GroupRows(c, "sysmon", l.SettingsSysMonGroup(), "", f.settingsBroken(), func() {
		Row(c, "sysmon-primary", l.SettingsSysMonPrimaryRow(), "", func() {
			idx := max(0, slices.Index(primaryOpts, s.PrimaryMetric))
			if sg := settingsui.Segmented(c, "sysmon-primary", l.SettingsSysMonPrimaryRow(), &idx,
				l.SysMonCPU(), l.SysMonMem(), l.SysMonNet()); sg.Changed() {
				chosen := primaryOpts[idx]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.PrimaryMetric = chosen })
			}
		})
		settingsui.Sep(c, "sysmon-primary")
		ToggleRow(c, "sysmon-top-procs", l.SettingsSysMonTopProcsRow(), "", s.ShowTopProcs,
			func(on bool) { f.host.SetSysMon(func(m *settings.SysMonSettings) { m.ShowTopProcs = on }) })
		settingsui.Sep(c, "sysmon-top-procs")
		ToggleRow(c, "sysmon-wings", l10n.OSText(l.SettingsSysMonWingsRow(), l.SettingsSysMonWingsRowWin()), "", s.WingsEnabled,
			func(on bool) { f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingsEnabled = on }) })
		settingsui.Sep(c, "sysmon-wings")
		Row(c, "sysmon-wing-left", l.SettingsSysMonWingLeftRow(), "", func() {
			idx := max(0, slices.Index(leftOpts, s.WingLeft))
			sg := settingsui.Segmented(c, "sysmon-wing-left", l.SettingsSysMonWingLeftRow(), &idx,
				l.SysMonCPU(), l.SysMonMem(), l.SysMonDown(), l.SysMonDisk(), l.SysMonBattery())
			if !s.WingsEnabled {
				sg.Disabled(true)
			}
			if sg.Changed() {
				chosen := leftOpts[idx]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingLeft = chosen })
			}
		})
		settingsui.Sep(c, "sysmon-wing-left")
		Row(c, "sysmon-wing-right", l.SettingsSysMonWingRightRow(), "", func() {
			idx := max(0, slices.Index(rightOpts, s.WingRight))
			sg := settingsui.Segmented(c, "sysmon-wing-right", l.SettingsSysMonWingRightRow(), &idx,
				l.SysMonDown(), l.SysMonUpDown(), l.SysMonMem(), l.SysMonCPU(), l.SysMonBattery())
			if !s.WingsEnabled {
				sg.Disabled(true)
			}
			if sg.Changed() {
				chosen := rightOpts[idx]
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.WingRight = chosen })
			}
		})
		settingsui.Sep(c, "sysmon-wing-right")
		Row(c, "sysmon-interval", l.SettingsSysMonIntervalRow(), "", func() {
			idx := 0
			if s.IntervalSec == 2 {
				idx = 1
			}
			if sg := settingsui.Segmented(c, "sysmon-interval", l.SettingsSysMonIntervalRow(), &idx,
				l.SettingsSysMonInterval1s(), l.SettingsSysMonInterval2s()); sg.Changed() {
				sec := 1
				if idx == 1 {
					sec = 2
				}
				f.host.SetSysMon(func(m *settings.SysMonSettings) { m.IntervalSec = sec })
			}
		})
	})
}

func settingsShapeTile(c *ui.Context, key, label string, island, selected bool, onSelect func()) {
	b := ui.ButtonBase(c.Key("shape-"+key)).Grow(1).MinWidth(0).Radius(10).
		Background(theme.SettingsTile).Padding(10, 10, 8, 10).Label(label)
	if selected {
		b.InsetShadow(0, 0, 0, 2, theme.Accent)
	} else {
		b.InsetShadow(0, 0, 0, 1, theme.SettingsTileRim)
	}
	labelColor := theme.Ink2
	if selected {
		labelColor = theme.Ink
	}
	b.Children(func() {
		ui.Column(c.Key("tile")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			scr := ui.Box(c.Key("scr")).FillWidth().Height(58).Radius(7).Clip().
				LinearGradient(ui.LinearGradient{
					Angle: 165,
					Stops: []ui.GradientStop{
						{Color: ui.Hex("#36456a"), At: 0},
						{Color: ui.Hex("#1d2740"), At: 1},
					},
				})
			scr.Children(func() {
				ui.Box(c.Key("bar")).Absolute().Top(0).Left(0).Right(0).Height(8).
					Background(ui.RGBA(0, 0, 0, 0.22))
				if island {
					ui.Row(c.Key("i-wrap")).Absolute().Top(6).Left(0).Right(0).Justify(ui.Center).Children(func() {
						ui.Box(c.Key("i")).Size(46, 15).Background(ui.RGB(0, 0, 0)).Radius(8)
					})
				} else {
					ui.Row(c.Key("n-wrap")).Absolute().Top(0).Left(0).Right(0).Justify(ui.Center).Children(func() {
						ui.Box(c.Key("n")).Size(52, 14).Background(ui.RGB(0, 0, 0)).Radius(0, 0, 7, 7)
					})
				}
			})
			settingsui.Text(c, label, 12).SingleLine().TextColor(labelColor)
		})
	})
	if b.Clicked() {
		onSelect()
	}
}

// settingsTrayPage: 整理 (auto-clean retention and remove-after-drag).
func (f *Feature) settingsTrayPage(c *ui.Context) {
	l := l10n.Loc(c)
	FirstGroupRows(c, "tidy", l.SettingsTidyGroup(), "", f.settingsBroken(), func() {
		days := max(0, f.host.Settings().RetentionDays)
		labels, values, selected := ChoiceSegments(days, settings.RetentionChoices, func(n int) string {
			if n <= 0 {
				return l.SettingsRetentionNever()
			}
			return l.SettingsRetentionDays(n)
		})
		Row(c, "retention", l.SettingsRetentionRow(), l.SettingsRetentionCaption(), func() {
			if sg := settingsui.Segmented(c, "retention", l.SettingsRetentionRow(), &selected, labels...); sg.Changed() {
				f.host.SetRetention(values[selected])
			}
		})
		settingsui.Sep(c, "retention")
		ToggleRow(c, "dragout", l.SettingsDragOutRow(), l.SettingsDragOutCaption(),
			f.host.Settings().RemoveAfterDrag, f.host.SetRemoveAfterDrag)
	})
}

// settingsClipboardPage: the recorder switch, 记录 (retention limit) and
// 不记录这些应用. Switching off disables the two groups below but never
// deletes their values or the recorded history.
func (f *Feature) settingsClipboardPage(c *ui.Context) {
	l := l10n.Loc(c)
	on := f.host.Settings().ClipboardOn()
	FirstGroupRows(c, "record", l.SettingsClipGroup(), "", f.settingsBroken(), func() {
		ToggleRow(c, "clipboard", l.SettingsClipboardEnableRow(), "", on, f.host.SetClipboardEnabled)
		settingsui.Sep(c, "clipboard")
		limit := f.host.Settings().ClipboardLimit
		if limit < 1 {
			limit = settings.Default().ClipboardLimit
		}
		labels, values, selected := ChoiceSegments(limit, settings.ClipboardLimits, strconv.Itoa)
		Row(c, "limit", l.SettingsClipboardLimitRow(), "", func() {
			sg := settingsui.Segmented(c, "limit", l.SettingsClipboardLimitRow(), &selected, labels...)
			if !on {
				sg.Disabled(true)
			}
			if sg.Changed() {
				f.host.SetClipboardLimit(values[selected])
			}
		})
	})

	rows := func() {
		if len(f.host.Settings().ExcludedApps) == 0 {
			Row(c, "excl-none", l.SettingsClipboardExcludedNone(), "", func() {})
			return
		}
		for i, id := range f.host.Settings().ExcludedApps {
			bundleID := id
			if i > 0 {
				settingsui.Sep(c, "excl-"+bundleID)
			}
			settingsui.RowLine(c, "app-"+bundleID).Children(func() {
				if icon := f.settingsAppIcon(bundleID); icon != nil {
					ui.Image(c.Key("ic"), icon).Size(20, 20).Radius(5)
				} else {
					ui.Box(c.Key("ic-slot")).Size(20, 20).Center().Children(func() {
						ui.Icon(c.Key("ic"), icons.AppGlyph).Size(20, 20).TextColor(theme.SettingsInkMuted)
					})
				}
				ui.Column(c.Key("id")).Gap(1).Grow(1).MinWidth(0).Children(func() {
					settingsui.Label(c, f.host.AppName(bundleID), 13, 400).TextColor(theme.Ink)
				})
				settingsui.Button(c, "rm-"+bundleID, l.SettingsClipboardRemove(), false, func() {
					f.host.RemoveExcludedApp(bundleID)
				}).Label(l.SettingsClipboardRemoveLabel(bundleID))
			})
		}
	}
	GroupRows(c, "excluded", l.SettingsClipboardExcludedRow(), "", f.settingsBroken() || !on, rows)
}

// settingsAIUsagePage: the enable group, then the quota, agent-notice and
// approval groups the usage feature provides.
func (f *Feature) settingsAIUsagePage(c *ui.Context) {
	l := l10n.Loc(c)
	FirstGroupRows(c, "ai", l.SettingsAIEnableGroup(), "", f.settingsBroken(), func() {
		ToggleRow(c, "aiusage", l10n.OSText(l.SettingsAIEnableRow(), l.SettingsAIEnableRowWin()), "", f.host.Settings().AIUsage.Enabled,
			func(on bool) { f.host.UpdateSettings(func(s *settings.Settings) { s.AIUsage.Enabled = on }) })
		settingsui.Sep(c, "aiusage")
		Row(c, "quota-show", l.SettingsAIQuotaDisplayRow(), "", func() {
			shown := 0
			if f.host.Settings().AIUsage.QuotaLeft {
				shown = 1
			}
			sg := settingsui.Segmented(c, "quota-show", l.SettingsAIQuotaDisplayRow(), &shown,
				l.SettingsAIQuotaUsed(), l.SettingsAIQuotaLeft())
			if !f.host.Settings().AIUsage.Enabled {
				sg.Disabled(true)
			}
			if sg.Changed() {
				f.host.UpdateSettings(func(s *settings.Settings) { s.AIUsage.QuotaLeft = shown == 1 })
			}
		})
	})

	if f.sections.AIUsage != nil {
		f.sections.AIUsage(c)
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
func (f *Feature) settingsShortcutsPage(c *ui.Context) {
	l := l10n.Loc(c)
	FirstGroupRows(c, "keys-panel", l.SettingsKeysGlobalGroup(), "", f.settingsBroken(), func() {
		f.settingsShortcutRow(c, ShortcutToggle, l.SettingsShortcutTray(), "")
		settingsui.Sep(c, "sc-toggle")
		f.settingsShortcutRow(c, ShortcutClipboard, l.SettingsShortcutClipboard(), "")
		settingsui.Sep(c, "sc-clipboard")
		f.settingsShortcutRow(c, ShortcutOpenTray, l.SettingsShortcutOpenTray(), "")
	})

	GroupRows(c, "keys-play", l.SettingsShortcutPlaybackGroup(), "", f.settingsBroken(), func() {
		f.settingsShortcutRow(c, ShortcutPlayPause, l.SettingsShortcutPlayPause(), "")
		settingsui.Sep(c, "sc-play")
		f.settingsShortcutRow(c, ShortcutPrevious, l.SettingsShortcutPrevious(), "")
		settingsui.Sep(c, "sc-prev")
		f.settingsShortcutRow(c, ShortcutNext, l.SettingsShortcutNext(), "")
	})

	GroupRows(c, "keys-tools", l.SettingsShortcutToolsGroup(), "", f.settingsBroken(), func() {
		f.settingsShortcutRow(c, ShortcutCapture, l.SettingsShortcutOCR(), "")
		settingsui.Sep(c, "sc-capture")
		f.settingsShortcutRow(c, ShortcutScreenshot, l.SettingsShortcutScreenshot(), "")
		settingsui.Sep(c, "sc-shot")
		f.settingsShortcutRow(c, ShortcutTools, l.SettingsShortcutTools(), "")
		settingsui.Sep(c, "sc-tools")
		f.settingsShortcutRow(c, ShortcutUsage, l.SettingsShortcutUsage(), "")
		settingsui.Sep(c, "sc-usage")
		f.settingsShortcutRow(c, ShortcutAwake, l.SettingsShortcutAwake(), "")
		settingsui.Sep(c, "sc-awake")
		f.settingsShortcutRow(c, ShortcutNote, l.SettingsShortcutNewNote(), "")
		settingsui.Sep(c, "sc-board")
		f.settingsShortcutRow(c, ShortcutBoard, l.SettingsShortcutNewBoard(), "")
		settingsui.Sep(c, "sc-note")
		f.settingsShortcutRow(c, ShortcutPet, l.SettingsShortcutPet(), "")
		settingsui.Sep(c, "sc-pet")
		f.settingsShortcutRow(c, ShortcutAppSwitch, l.SettingsShortcutAppSwitch(), "")
	})

	Group(c, "keys-notch", l10n.OSText(l.SettingsKeysNotchGroup(), l.SettingsKeysNotchGroupWin()), "", func() {
		settingsReadonlyShortcutRow(c, "sc-esc", l.SettingsShortcutEscRow(), "",
			[]string{"Esc"})
		settingsui.Sep(c, "sc-esc")
		settingsReadonlyShortcutRow(c, "sc-select", l.SettingsShortcutSelectRow(), "",
			[]string{"↑", "↓", l10n.OSText("↩", "Enter")})
	})
}

func (f *Feature) settingsShortcutRow(c *ui.Context, kind ShortcutKind, label, caption string) {
	l := l10n.Loc(c)
	if p := f.confirm; p != nil && p.kind == kind {
		ui.Row(c.Key(fmt.Sprintf("sc-confirm-%d", kind))).FillWidth().Radius(0).
			MinHeight(settingsui.RowMinHeight).AlignItems(ui.Center).Gap(8).
			Padding(settingsui.RowPadY, settingsui.RowPadX).Children(func() {
			settingsui.Text(c, l.SettingsShortcutConfirm(l10n.ShortcutLabel(p.acc)), 12).
				TextColor(theme.Ink2).Grow(1).MinWidth(0)
			settingsConfirmButton(c, fmt.Sprintf("sc-use-%d", kind), l.SettingsShortcutUseAnyway(), true, f.ConfirmShortcut)
			settingsConfirmButton(c, fmt.Sprintf("sc-drop-%d", kind), l.SettingsShortcutCancel(), false, f.CancelShortcutConfirm)
		})
		return
	}
	rowCaption, captionColor := caption, theme.SettingsInkMuted
	if f.busy[kind] {
		rowCaption, captionColor = l.SettingsShortcutBusy(), theme.Danger
	}
	recording := f.recording == kind
	if recording {
		f.clearRect = ui.Rect{}
	}
	acc := f.shortcutAcc(kind)
	canClear := acc != ""
	cleared := false
	row := ui.ButtonBase(c.Key(fmt.Sprintf("sc-%d", kind))).FillWidth().Radius(0).
		MinHeight(settingsui.RowMinHeight).AlignItems(ui.Center).Justify(ui.Start).
		Gap(14).Padding(settingsui.RowPadY, settingsui.RowPadX).Label(label)
	if row.Hovered() {
		row.Background(theme.SettingsRowHover)
	}
	if acc := f.shortcutAcc(kind); acc != "" {
		row.Description(l10n.ShortcutLabel(acc))
	}
	row.Children(func() {
		settingsui.RowTextColor(c, label, rowCaption, captionColor)
		ui.Row(c.Key("keys")).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			// The clear button sits left of the keycaps, so the right edge
			// of every row stays put whether or not it shows.
			slot := ui.Box(c.Key("clear-slot")).Size(22, 22).Shrink(0).Center()
			slot.Children(func() {
				switch {
				case recording && canClear:
					// The key-capture layer holds the pointer while a row
					// records; its hit test answers this box.
					f.clearRect = settingsShortcutClearButton(c, "clear-rec", l.SettingsShortcutClear(), false).Bounds()
				case !recording && canClear && row.Hovered():
					if settingsShortcutClearButton(c, "clear", l.SettingsShortcutClear(), true).Clicked() {
						cleared = true
					}
				}
			})
			if recording {
				ui.Box(c.Key("rec")).Height(24).Radius(6).Padding(0, 10, 0, 10).
					Border(1.5, theme.Accent).Center().Children(func() {
					ui.Row(c.Key("rec-text")).AlignItems(ui.Center).Gap(6).Children(func() {
						settingsui.Text(c, l.SettingsShortcutRecording(), 11.5).SingleLine().TextColor(theme.Accent)
						if canClear {
							// Only a bound row can clear from here; an unset
							// row says just 按下组合键.
							settingsui.Text(c, l10n.OSText(l.SettingsShortcutClearHint(), l.SettingsShortcutClearHintWin()), 11).SingleLine().
								TextColor(theme.SettingsInkMuted)
						}
					})
				})
				return
			}
			if tokens, ok := l10n.ShortcutTokens(acc); ok {
				for i, token := range tokens {
					settingsKeycap(c, fmt.Sprintf("k%d", i), token, false)
				}
				return
			}
			ui.Box(c.Key("none")).Height(24).Radius(6).Padding(0, 9, 0, 9).
				Border(1, theme.SettingsUnsetRim).BorderStyle(ui.BorderDashed).Center().Children(func() {
				settingsui.Text(c, l.SettingsShortcutNoShortcut(), 11.5).SingleLine().TextColor(theme.SettingsInkMuted)
			})
		})
	})
	if cleared {
		f.ClearShortcut(kind)
		return
	}
	if row.Clicked() {
		f.StartShortcutRecording(kind)
	}
}

// settingsShortcutClearButton is the 22pt × that unbinds a shortcut. live
// is false while its row records: the key-capture layer owns the pointer
// then, and answers the box f.clearRect names.
func settingsShortcutClearButton(c *ui.Context, key, label string, live bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(22, 22).Radius(6).Center().Shrink(0).Label(label)
	b.IgnoreInput(!live)
	fg := theme.SettingsInkMuted
	if live && b.Hovered() {
		b.Background(theme.SettingsControlHover)
		fg = theme.Ink
	}
	b.Children(func() {
		ui.Icon(c.Key("x"), icons.Close).Size(12, 12).TextColor(fg)
	})
	return b
}

func settingsConfirmButton(c *ui.Context, key, label string, primary bool, fn func()) ui.Element {
	b := ui.Row(c.Key("btn-"+key)).Height(26).Shrink(0).Radius(7).Padding(0, 12, 0, 12).
		AlignItems(ui.Center).Label(label)
	fg := theme.Ink
	if primary {
		b.Background(theme.Ink)
		fg = ui.RGB(0, 0, 0)
	} else {
		b.Background(theme.SettingsControl)
		if b.Hovered() {
			b.Background(theme.SettingsControlHover)
		}
	}
	bw, bh := b.Bounds().W, b.Bounds().H
	b.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			return true
		case ui.InputPointerUp:
			// Only the pointer letting go on the button chooses it: a
			// canceled press (the system took the pointer) and a release
			// outside the button decide nothing. Bounds is the box the
			// last frame laid out, read here rather than in the handler,
			// which runs on the element it would leave behind.
			if ev.Canceled {
				return true
			}
			if ev.X < 0 || ev.Y < 0 || ev.X > bw || ev.Y > bh {
				return true
			}
			fn()
			return true
		}
		return false
	})
	b.Children(func() {
		t := settingsui.Text(c, label, 12).SingleLine().TextColor(fg)
		if primary {
			t.FontWeight(700)
		}
	})
	return b
}

func settingsReadonlyShortcutRow(c *ui.Context, key, label, caption string, tokens []string) {
	settingsui.RowLine(c, key).Children(func() {
		settingsui.RowText(c, label, caption)
		ui.Row(c.Key("keys")).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			for i, token := range tokens {
				settingsKeycap(c, fmt.Sprintf("%s-%d", key, i), token, false)
			}
		})
	})
}

// settingsKeycap is a 24pt v6 keycap: #24252A, 6pt corners, bottom hairline,
// 12pt regular label.
func settingsKeycap(c *ui.Context, key, label string, on bool) {
	box := ui.Box(c.Key("cap-"+key)).Height(24).MinWidth(24).Radius(6).
		Padding(0, 7, 0, 7).Center().Background(theme.SettingsControl)
	if on {
		box.Border(1.5, theme.Accent)
	} else {
		box.InsetShadow(0, -1, 0, 0, ui.RGBA(255, 255, 255, 0.06))
	}
	box.Children(func() {
		settingsui.Text(c, label, 12).SingleLine().TextColor(theme.Ink)
	})
}

// settingsPermissionsPage: two untitled cards (live permission statuses and
// the guided-walk switch row).
func (f *Feature) settingsPermissionsPage(c *ui.Context) {
	l := l10n.Loc(c)
	permissions := f.SystemPermissionSet(l)
	missing := missingPermissions(permissions)

	FirstGroup(c, "perm-list", "", "", func() {
		for i, p := range permissions {
			if i > 0 {
				settingsui.Sep(c, "perm-"+p.ID)
			}
			granted := p.Enabled()
			row := settingsui.RowLine(c, "perm-"+p.ID).Tooltip(p.Detail)
			row.Children(func() {
				settingsui.RowText(c, p.Short, "")
				ui.Row(c.Key("state")).AlignItems(ui.Center).Gap(14).Shrink(0).Children(func() {
					dot := theme.Success
					text := l.SettingsPermOn()
					if !granted {
						dot, text = theme.Warning, l.SettingsPermOff()
					}
					ui.Box(c.Key("dot")).Size(7, 7).Radius(4).Background(dot)
					settingsui.Text(c, text, 11.5).SingleLine().TextColor(theme.SettingsInkMuted)
				})
			})
		}
	})

	Group(c, "perm-ctl", "", "", func() {
		f.settingsPermissionSwitch(c, permissions, missing)
	})
}

// settingsAboutPage: centered happy otter hero, the update card the update
// feature provides, and 隐私与源代码.
func (f *Feature) settingsAboutPage(c *ui.Context) {
	l := l10n.Loc(c)

	ui.Column(c.Key("about-hero")).FillWidth().Padding(14, 0, 6, 0).AlignItems(ui.Center).Children(func() {
		if b := f.host.OtterImage("happy"); b != nil {
			ui.Image(c.Key("otter"), b).Size(112, 112).Fit(ui.Contain)
		}
		settingsui.Text(c, f.host.ProductName(), 22).SingleLine().FontWeight(700).TextColor(theme.Ink).Margin(4, 0, 0, 0)
		settingsui.Text(c, l.SettingsAboutVersion(f.AppVersion(), runtime.GOARCH), 12).SingleLine().
			TextColor(theme.SettingsInkMuted).Margin(1, 0, 0, 0)
		if days, ok := f.host.CompanionDays(c.Now()); ok {
			text := l.CompanionAboutDays(days)
			if f.host.CompanionClicked() {
				text = l.CompanionAboutThanks(days)
			}
			settingsui.Text(c, text, 12).SingleLine().TextColor(theme.Ink2).Margin(4, 0, 0, 0)
		}
		ui.Row(c.Key("about-actions")).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Margin(14, 0, 0, 0).Children(func() {
			// A staged version has nothing to check: the ready row below
			// owns the restart, and a check would only answer with it.
			settingsui.Button(c, "update", l.SettingsUpdateCheckRow(), false, func() { f.host.CheckUpdates(true) }).
				Disabled(f.host.UpdateBusy())
			settingsui.Button(c, "data", l.SettingsOpenDataFolder(), false, func() {
				if err := f.seams.OpenPath(f.host.DataDir()); err != nil {
					f.host.Report(err)
				}
			})
			settingsui.Button(c, "coffee", l.CompanionAboutCoffee(), false, func() { f.host.OpenSupport() })
		})
	})

	if f.sections.Update != nil {
		f.sections.Update(c)
	}

	Group(c, "privacy", l.SettingsAboutPrivacyGroup(), "", func() {
		Row(c, "privacy", l.SettingsAboutPrivacy(), l.SettingsAboutPrivacyCaption(), func() {})
		settingsui.Sep(c, "source")
		settingsui.RowLine(c, "source").Tooltip(l.SettingsAboutSourceLicense()).Children(func() {
			settingsui.RowText(c, l.SettingsAboutSource(), l.SettingsAboutSourceCaption())
			settingsui.Button(c, "source-open", l.SettingsAboutSourceOpen(), false, func() {
				if err := f.seams.OpenExternal(SourceURL); err != nil {
					f.host.Report(err)
				}
			})
		})
	})
}

// SourceURL is the app's public source page.
const SourceURL = "https://github.com/henryyu333/rakko"
