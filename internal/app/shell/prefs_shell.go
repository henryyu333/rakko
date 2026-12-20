package shell

// The preferences feature's shell-side glue: the lazily created feature,
// its host contract, the Settings groups the other features own, and the
// page adapter for the first-launch guide.

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	"rakko/internal/aiusage"
	appprefs "rakko/internal/app/prefs"
	appusage "rakko/internal/app/usage"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/settingsui"
	"rakko/internal/theme"
	"rakko/locales"
)

// prefsFeature is the Settings window, the permission walk and the guide,
// created on first use.
func (a *rakko) prefsFeature() *appprefs.Feature {
	if a.prefs == nil {
		a.prefs = appprefs.NewWithSeams(a, appprefs.Sections{
			Display: a.prefsDisplaySection,
			Pet:     a.prefsPetSection,
			AIUsage: a.prefsAIUsageSection,
			Update:  a.prefsUpdateSection,
		}, a.seam().PrefsSeams())
	}
	return a.prefs
}

// prefsWindow is the Settings window, nil while closed.
// quotaEditor is the AI-quota section's transient editor state, owned by
// the preferences feature with the window it belongs to.
func (a *rakko) quotaEditor() *appprefs.QuotaEditor { return a.prefsFeature().Quota() }

func (a *rakko) prefsWindow() *mygo.Window {
	if a.prefs == nil {
		return nil
	}
	return a.prefs.Window()
}

// repaintPrefs repaints the Settings window, if open.
func (a *rakko) repaintPrefs() {
	if w := a.prefsWindow(); w != nil {
		w.Invalidate()
	}
}

// The prefs Host contract, as the shell implements it.

// ProductName is the app's display name.
func (a *rakko) ProductName() string { return AppName }

// CurrentTab is the page id the panel switched to.
func (a *rakko) CurrentTab() string { return string(a.tab) }

// RefreshDisplayOptions re-reads the display list for the 显示 group.
func (a *rakko) RefreshDisplayOptions() { a.refreshDisplayOptions(a.appLoc()) }

// HasPetArtwork reports the desktop pet's artwork on this platform.
func (a *rakko) HasPetArtwork() bool { return a.companionFeature().ArtAvailable() }

// OtterImage is the bundled otter pose named name.
func (a *rakko) OtterImage(name string) *ui.Bitmap { return a.companionFeature().Image(name) }

// BundleIcon is this app's own icon.
func (a *rakko) BundleIcon() *ui.Bitmap { return bundleIcon() }

// CompanionDays is the companionship day count.
func (a *rakko) CompanionDays(now time.Time) (int, bool) { return a.companionFeature().Day(now) }

// CompanionClicked reports the support button was clicked this run.
func (a *rakko) CompanionClicked() bool { return a.companionFeature().Clicked() }

// OpenSupport opens the support page.
func (a *rakko) OpenSupport() { a.companionFeature().OpenSupport() }

// UpdateBusy is true while a check, download or staged install owns the
// update row.
func (a *rakko) UpdateBusy() bool { return a.updateFeature().Busy() }

// CheckUpdates asks the update feature for a check.
func (a *rakko) CheckUpdates(manual bool) { a.updateFeature().Check(manual) }

// PetStart admits the desktop pet after the guide retires.
func (a *rakko) PetStart() { a.companionFeature().Start() }

// OCRScanning is true while the screen-text reader runs.
func (a *rakko) OCRScanning() bool { return a.ocrScanning() }

// ShotActive is true while a screenshot is being taken.
func (a *rakko) ShotActive() bool { return a.shotActive() }

// SetLanguage applies and persists a language tag.
func (a *rakko) SetLanguage(tag string) {
	tag = languageTag(tag)
	if tag == a.settings.Language {
		return
	}
	next := a.settings
	next.Language = tag
	if !a.applySettings(next) {
		return
	}
	a.showLanguage()
}

// SetSearchMode applies and persists the default search scope.
func (a *rakko) SetSearchMode(mode settings.SearchMode) { a.setSearchMode(mode) }

// SetShellStyle switches the closed shell's shape.
func (a *rakko) SetShellStyle(style settings.ShellStyle) { a.setShellStyle(style) }

// ResetIslandPosition returns the dragged island to its rest spot.
func (a *rakko) ResetIslandPosition() { a.resetIslandPosition() }

// NativeNotchGlass reports whether this build can render the notch with
// the system's Liquid Glass material.
func (a *rakko) NativeNotchGlass() bool { return a.nativeNotchGlass }

// SetLiveActivity mutates one live-activity switch and applies it. Turning
// now-playing off retires the player and the desktop card that shows it.
func (a *rakko) SetLiveActivity(mutate func(*settings.Settings)) {
	wasNowPlaying := a.settings.LiveActivities.NowPlaying
	next := a.settings
	mutate(&next)
	if !a.applySettings(next) {
		return
	}
	if wasNowPlaying && !next.LiveActivities.NowPlaying && a.playerWidget() != nil {
		a.playerWidget().Stop()
	}
	if wasNowPlaying != next.LiveActivities.NowPlaying {
		a.invalidatePins("playing")
	}
}

// SetSnapWindows turns window snapping on or off.
func (a *rakko) SetSnapWindows(on bool) { a.setSnapWindows(on) }

// SetSysMon mutates the system-monitor settings and applies them.
func (a *rakko) SetSysMon(mutate func(*settings.SysMonSettings)) { a.setSysMon(mutate) }

// SetRetention applies and persists the cleanup retention.
func (a *rakko) SetRetention(days int) { a.setRetention(days) }

// SetRemoveAfterDrag applies and persists the drag-out switch.
func (a *rakko) SetRemoveAfterDrag(on bool) { a.setRemoveAfterDrag(on) }

// SetClipboardLimit applies and persists the history limit.
func (a *rakko) SetClipboardLimit(n int) { a.setClipboardLimit(n) }

// SetClipboardEnabled applies and persists the recorder switch.
func (a *rakko) SetClipboardEnabled(on bool) { a.setClipboardEnabled(on) }

// RemoveExcludedApp removes a bundle id from the clipboard exclusions.
func (a *rakko) RemoveExcludedApp(bundleID string) { a.removeExcludedApp(bundleID) }

// --- the sections other features own -------------------------------------

// prefsDisplaySection is the 显示 group: every display the shell may sit on.
func (a *rakko) prefsDisplaySection(c *ui.Context) {
	l := l10n.Loc(c)
	if opts := a.displaySettingOptions(l); len(opts) > 0 {
		appprefs.GroupRows(c, "display", l.SettingsDisplayGroup(), "", a.settingsBroken, func() {
			for i, opt := range opts {
				opt := opt
				if i > 0 {
					settingsui.Sep(c, "disp-"+opt.key)
				}
				row := ui.ButtonBase(c.Key("disp-"+opt.key)).FillWidth().Radius(0).
					MinHeight(settingsui.RowMinHeight).AlignItems(ui.Center).Justify(ui.Start).
					Gap(14).Padding(settingsui.RowPadY, settingsui.RowPadX).Label(opt.a11yLabel)
				if row.Hovered() {
					row.Background(theme.SettingsRowHover)
				}
				row.Children(func() {
					ui.Row(c.Key("lbl")).Grow(1).MinWidth(0).AlignItems(ui.Baseline).Gap(4).Children(func() {
						settingsui.Label(c, opt.name, 13, 400).TextColor(ink).MinWidth(0).Shrink(1)
						if opt.suffix != "" {
							settingsui.Text(c, opt.suffix, 12).SingleLine().TextColor(theme.SettingsInkMuted).Shrink(0)
						}
					})
					ui.Box(c.Key("chk")).Size(18, 18).Shrink(0).Center().Children(func() {
						if opt.selected {
							ui.Icon(c.Key("tick"), icons.Check16).Size(14, 14).TextColor(accent)
						}
					})
				})
				if row.Clicked() {
					a.setDisplay(opt.key)
				}
			}
		})
	}
}

// prefsPetSection is the 桌宠 group: its switch and size.
func (a *rakko) prefsPetSection(c *ui.Context) {
	l := l10n.Loc(c)
	appprefs.GroupRows(c, "pet", l.SettingsPetGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow(c, "pet-show", l.SettingsPetShowRow(), "", a.settings.Pet.Shown, a.companionFeature().SetShown)
		settingsui.Sep(c, "pet-show")
		appprefs.Row(c, "pet-size", l.PetSizeRow(), "", func() {
			index := appprefs.PetSizeIndex(a.settings.Pet.Size)
			if sg := settingsui.Segmented(c, "pet-size", l.PetSizeRow(), &index,
				l.PetSizeSmall(), l.PetSizeMedium(), l.PetSizeLarge()); sg.Changed() {
				a.companionFeature().SetSize(appprefs.PetSizeAt(index))
			}
		})
	})
}

// prefsAIUsageSection is the quota reorder list, the Agent notices and the
// approval queues; the enable group above it belongs to the window.
func (a *rakko) prefsAIUsageSection(c *ui.Context) {
	q := a.quotaEditor()
	l := l10n.Loc(c)
	if a.usage != nil {
		a.usage.RefreshSources(false)
	}
	quotaLocked := a.settingsBroken || !a.settings.AIUsage.Enabled
	tools := a.settings.AIUsage.OrderedQuotaTools()

	appprefs.GroupRows(c, "quota", l.SettingsAIQuotaGroup(), l.SettingsAIQuotaOrderFoot(), quotaLocked, func() {
		if (q.DragPending || q.DragActive) && (quotaLocked || !a.seam().DragLeftDown()) {
			q.DragPending = false
			q.DragActive = false
			q.DragTool = ""
		}
		for i, tool := range tools {
			if i > 0 {
				settingsui.Sep(c, "quota-"+string(tool))
			}
			t := tool
			panelOn := a.settings.AIUsage.QuotaCardEnabled(t)

			row := settingsui.RowLine(c, "quota-"+string(t)).Label(settingsQuotaToolTitle(t, l))
			row.Children(func() {
				handle := ui.Row(c.Key("drag-" + string(t))).AlignItems(ui.Center).Gap(14).Grow(1).MinWidth(0)
				handle.HandleInput(func(ev ui.InputEvent) bool {
					if quotaLocked {
						return false
					}
					switch ev.Kind {
					case ui.InputPointerDown:
						if ev.Button == 0 {
							q.DragPending = true
							q.DragActive = false
							q.DragTool = string(t)
							q.DownX = ev.X
							q.DownY = ev.Y
							return true
						}
					case ui.InputPointerMove:
						if !q.DragPending && !q.DragActive {
							return false
						}
						if !a.seam().DragLeftDown() {
							q.DragPending = false
							q.DragActive = false
							q.DragTool = ""
							return false
						}
						if q.DragPending {
							dx := ev.X - q.DownX
							dy := ev.Y - q.DownY
							const quotaDragSlop = 5
							if dx*dx+dy*dy < quotaDragSlop*quotaDragSlop {
								return true
							}
							q.DragActive = true
							q.DragPending = false
						}
						if q.DragActive {
							curTools := a.settings.AIUsage.OrderedQuotaTools()
							curIdx := slices.Index(curTools, aiusage.Tool(q.DragTool))
							if curIdx < 0 {
								q.DragActive = false
								q.DragTool = ""
								return false
							}
							const rowStep = float32(settingsui.RowMinHeight + 1)
							target := curIdx
							if ev.Y < -rowStep/2 && curIdx > 0 {
								steps := max(1, int((-ev.Y+rowStep/2)/rowStep))
								target = max(0, curIdx-steps)
							} else if ev.Y > float32(settingsui.RowMinHeight)+rowStep/2 && curIdx < len(curTools)-1 {
								steps := max(1, int((ev.Y-float32(settingsui.RowMinHeight)+rowStep/2)/rowStep))
								target = min(len(curTools)-1, curIdx+steps)
							}
							if target != curIdx {
								a.UpdateSettings(func(s *settings.Settings) { s.AIUsage.MoveQuotaTool(curIdx, target) })
							}
						}
						return true
					case ui.InputPointerUp:
						if q.DragPending || q.DragActive {
							q.DragPending = false
							q.DragActive = false
							q.DragTool = ""
							return true
						}
					}
					return false
				})
				handle.Children(func() {
					logo, color, mark := appusage.ToolLogo(t)
					icons.Mark(c, logo, color, mark)
					settingsui.Label(c, settingsQuotaToolTitle(t, l), 13, 400).TextColor(ink).Grow(1).MinWidth(0)
				})
				a.settingsQuotaSourceControl(c, t, quotaLocked)
				on := panelOn
				sw := appprefs.Switch(c.Key("panel-"+string(t)), &on, settingsQuotaToolTitle(t, l)+" "+l.SettingsAIQuotaGroup())
				if !quotaLocked && sw.Changed() {
					a.UpdateSettings(func(s *settings.Settings) { s.AIUsage.SetQuotaCard(t, on) })
				}
			})

			if q.EditTool == string(t) {
				a.settingsQuotaKeyEditor(c, t)
			}
		}
	})

	a.settingsAgentGroup(c)
	a.settingsApprovalGroup(c)

	appprefs.Footnote(c, "ai-foot", l.SettingsAILocalFoot())
}

func (a *rakko) settingsAgentGroup(c *ui.Context) {
	l := l10n.Loc(c)
	f := a.usageFeature()
	f.RefreshAgentRows()
	appprefs.GroupRows(c, "agentnotify", l.SettingsAgentGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow(c, "agentnotify", l10n.OSText(l.SettingsAgentRow(), l.SettingsAgentRowWin()), "",
			a.settings.AgentNotify.Enabled, f.SetAgentNotify)
		tools := f.AgentDetected()
		if len(tools) == 0 {
			settingsui.Sep(c, "agent-none")
			settingsui.RowLine(c, "agent-none").Children(func() {
				settingsui.RowText(c, l.SettingsAgentNone(), "")
			})
			return
		}
		for _, tool := range tools {
			settingsui.Sep(c, "agent-"+string(tool))
			state, note, _ := f.AgentRow(tool)
			toolOn := !a.settings.AgentNotify.ToolOff(string(tool))
			status, color, caption, capColor := agentRowStatus(l, tool, state, note,
				a.settings.AgentNotify.Enabled, toolOn, agentnotify.DisplayPath(f.AgentHome(), tool))
			a.settingsAgentToolRow(c, "agent", tool, caption, capColor, status, color,
				toolOn, !a.settings.AgentNotify.Enabled, f.SetAgentNotifyTool)
		}
	})
}

func (a *rakko) settingsApprovalGroup(c *ui.Context) {
	l := l10n.Loc(c)
	f := a.usageFeature()
	f.RefreshApprovalRows()
	appprefs.GroupRows(c, "approval", l.SettingsApprovalGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow(c, "approval", l10n.OSText(l.SettingsApprovalRow(), l.SettingsApprovalRowWin()), "",
			a.settings.Approval.Enabled, f.SetApproval)
		tools := f.ApprovalDetected()
		if len(tools) == 0 {
			settingsui.Sep(c, "approval-none")
			settingsui.RowLine(c, "approval-none").Children(func() {
				settingsui.RowText(c, l.SettingsApprovalNone(), "")
			})
			return
		}
		for _, tool := range tools {
			settingsui.Sep(c, "approval-"+string(tool))
			state, note := f.ApprovalRow(tool)
			toolOn := !a.settings.Approval.ToolOff(string(tool))
			status, color, caption, capColor := agentRowStatus(l, tool, state, note,
				a.settings.Approval.Enabled, toolOn, agentnotify.ApproveDisplayPath(f.AgentHome(), tool))
			a.settingsAgentToolRow(c, "approval", tool, caption, capColor, status, color,
				toolOn, !a.settings.Approval.Enabled, f.SetApprovalTool)
		}
	})
}

// agentRowStatus is one detected tool's row state, shared by the 提醒 and
// 审批 groups.
func agentRowStatus(l locales.Messages, tool agentnotify.Tool, state agentnotify.State, note string, groupOn, toolOn bool, caption string) (status string, color ui.Color, cap string, capColor ui.Color) {
	status, color = l.SettingsAgentNotInjected(), theme.SettingsInkMuted
	switch state {
	case agentnotify.StateInjected:
		status = l.SettingsAgentInjected()
		if tool == agentnotify.ToolCodex {
			status = l.SettingsAgentCodexTrust()
		}
	case agentnotify.StateUnsupported:
		status = l.SettingsAgentUnsupported()
	case agentnotify.StateError:
		status, color = l.SettingsAgentError(), danger
	}
	if state == agentnotify.StateNotInjected && groupOn && toolOn {
		status, color = l.SettingsAgentRewritten(), warning
	}
	cap, capColor = caption, theme.SettingsInkMuted
	if state == agentnotify.StateError && note != "" {
		cap, capColor = note, danger
		if note == appusage.NeedsAppNote {
			cap = l10n.OSText(l.SettingsAgentNeedsApp(), l.SettingsAgentNeedsAppWin())
		}
	}
	return status, color, cap, capColor
}

func (a *rakko) settingsAgentToolRow(c *ui.Context, prefix string, tool agentnotify.Tool, caption string, capColor ui.Color, status string, color ui.Color, on, locked bool, apply func(agentnotify.Tool, bool)) {
	key := prefix + "-" + string(tool)
	row := ui.ToggleBase(c.Key("toggle-"+key), &on).FillWidth().AlignItems(ui.Center).
		Gap(14).MinHeight(settingsui.RowMinHeight).Padding(settingsui.RowPadY, settingsui.RowPadX).
		Label(tool.Name()).Disabled(locked)
	if !locked && row.Hovered() {
		row.Background(theme.SettingsRowHover)
	}
	var sw ui.Element
	row.Children(func() {
		logo, tint, mark := appusage.AgentLogo(tool)
		markBox := ui.Box(c.Key("lg-box")).Size(settingsui.MarkSlot, settingsui.MarkSlot)
		if locked {
			markBox.Opacity(0.4)
		}
		markBox.Children(func() {
			icons.Mark(c, logo, tint, mark)
		})
		textCol := ui.Column(c.Key("text")).Gap(1).Grow(1).MinWidth(0)
		if locked {
			textCol.Opacity(0.4)
		}
		textCol.Children(func() {
			settingsui.Label(c, tool.Name(), 13, 400).TextColor(ink)
			if caption != "" {
				settingsui.Text(c, caption, 11.5).TextColor(capColor)
			}
		})
		settingsui.Text(c, status, 11.5).SingleLine().TextColor(color)
		if !locked {
			sw = appprefs.Switch(c, &on, tool.Name())
		}
	})
	if !locked && (row.Changed() || sw.Changed()) {
		apply(tool, on)
	}
}

func settingsQuotaToolTitle(t aiusage.Tool, l locales.Messages) string {
	if t == aiusage.ToolDeepSeek {
		return "DeepSeek " + l.UsageBalanceLabel()
	}
	return appusage.ToolName(t)
}

func (a *rakko) settingsQuotaSourceControl(c *ui.Context, t aiusage.Tool, locked bool) {
	q := a.quotaEditor()
	l := l10n.Loc(c)
	var src aiusage.QuotaSource
	var planSuffix string
	if a.usage != nil {
		src = a.usage.SourceOf(t)
		if q, _ := a.usage.QuotaShown(t); q.Plan != "" {
			planSuffix = " · " + q.Plan
		}
	}
	canPaste := t != aiusage.ToolCodex && t != aiusage.ToolClaude
	switch src.Kind {
	case aiusage.SourceLocalLogin:
		txt := l.SettingsAISourceLocalLogin()
		if t == aiusage.ToolCodex {
			txt = l.SettingsAISourceCodexLogin()
		} else if t == aiusage.ToolClaude {
			txt = l.SettingsAISourceClaudeLogin()
		}
		col := success
		if t == aiusage.ToolCodex || t == aiusage.ToolClaude {
			col = theme.SettingsInkMuted
		}
		settingsui.Label(c, txt+planSuffix, 11, 0).TextColor(col)
	case aiusage.SourceLocalKey:
		ui.Row(c.Key("src-local-" + string(t))).AlignItems(ui.Center).Gap(6).Children(func() {
			settingsui.Label(c, l.SettingsAISourceLocalKey()+planSuffix, 11, 0).TextColor(success)
			if !locked && canPaste {
				a.settingsQuotaReplaceButton(c, t)
			}
		})
	case aiusage.SourceSavedKey:
		ui.Row(c.Key("src-saved-" + string(t))).AlignItems(ui.Center).Gap(6).Children(func() {
			settingsui.Label(c, l.SettingsAISourceSavedKey()+planSuffix, 11, 0).TextColor(success)
			if !locked && canPaste {
				a.settingsQuotaReplaceButton(c, t)
				settingsui.Button(c, "clr-"+string(t), l.SettingsAIClearKey(), false, func() {
					if a.usage != nil {
						a.usage.SaveAPIKey(t, "")
					}
					if q.EditTool == string(t) {
						q.EditTool = ""
						q.KeyInput = ""
					}
				})
			}
		})
	default:
		if !canPaste {
			settingsui.Label(c, l.SettingsAISourceMissing()+planSuffix, 11, 0).TextColor(theme.SettingsInkMuted)
			return
		}
		btn := ui.ButtonBase(c.Key("paste-"+string(t))).Padding(2, 6, 2, 6).Radius(5).Label(l.SettingsAISourcePasteKey())
		if btn.Hovered() && !locked {
			btn.Background(fill1)
		}
		btn.Children(func() {
			settingsui.Label(c, l.SettingsAISourcePasteKey(), 11, 0).TextColor(theme.SettingsInkMuted)
		})
		if !locked && btn.Clicked() {
			if q.EditTool == string(t) {
				q.EditTool = ""
				q.KeyInput = ""
			} else {
				q.EditTool = string(t)
				q.KeyInput = ""
			}
		}
	}
}

func (a *rakko) settingsQuotaReplaceButton(c *ui.Context, t aiusage.Tool) {
	q := a.quotaEditor()
	l := l10n.Loc(c)
	settingsui.Button(c, "rep-"+string(t), l.SettingsAIReplaceKey(), false, func() {
		if q.EditTool == string(t) {
			q.EditTool = ""
			q.KeyInput = ""
		} else {
			q.EditTool = string(t)
			q.KeyInput = ""
		}
	})
}

func (a *rakko) settingsQuotaKeyEditor(c *ui.Context, t aiusage.Tool) {
	q := a.quotaEditor()
	l := l10n.Loc(c)
	ui.Row(c.Key("key-edit-"+string(t))).FillWidth().Padding(4, 14, 8, 44).Gap(6).AlignItems(ui.Center).Children(func() {
		inp := ui.TextInput(c.Key("key-inp-"+string(t)), &q.KeyInput).
			Grow(1).Height(26).Padding(4, 8, 4, 8).Radius(6).
			Background(fill1).Border(1, ui.RGBA(255, 255, 255, 0.14)).
			Placeholder(l.SettingsAIPasteKeyHint()).FontSize(12).TextColor(ink)
		_ = inp
		settingsui.Button(c, "key-save-"+string(t), l.SettingsAISaveKey(), true, func() {
			key := strings.TrimSpace(q.KeyInput)
			q.EditTool = ""
			q.KeyInput = ""
			if key != "" && a.usage != nil {
				a.usage.SaveAPIKey(t, key)
			}
		})
	})
}

// prefsUpdateSection is the 关于 page's 更新 card: the two switches, the
// last check and a staged version's restart.
func (a *rakko) prefsUpdateSection(c *ui.Context) {
	l := l10n.Loc(c)
	appprefs.Group(c, "update", l.SettingsUpdateGroup(), "", func() {
		ui.Column(c.Key("update-rows")).FillWidth().Disabled(a.settingsBroken).Children(func() {
			appprefs.ToggleRow(c, "autocheck", l.SettingsAutoCheckRow(), "",
				a.settings.AutoCheckUpdates, a.updateFeature().SetAutoCheck)
			settingsui.Sep(c, "autocheck")
			appprefs.ToggleRow(c, "autoinstall", l.UpdateAutoInstallSettingsRow(), "",
				a.settings.UpdateAutoInstall, a.updateFeature().SetAutoInstall)
			settingsui.Sep(c, "autoinstall")
			appprefs.Row(c, "check", l.SettingsUpdateLastRow(), a.updateFeature().Caption(c.Locale(), c.Region(), l), func() {})
			if v, ok := a.updateFeature().ReadyVersion(); ok {
				settingsui.Sep(c, "ready")
				appprefs.Row(c, "ready", l.UpdateReady(v), "", func() {
					settingsui.Button(c, "restart", l.PanelRestart(), true, a.seam().RelaunchApp).Label(l.PanelRestartLabel())
				})
			}
		})
	})
}

// --- the first-launch guide's page adapter ---------------------------------

// onboardingPage adapts the guide to the panel's page contract. The page
// ids and interfaces stay in the shell; the feature only knows its own
// name.
type onboardingPage struct{ o *appprefs.Onboarding }

func newOnboardingPage(o *appprefs.Onboarding) *onboardingPage { return &onboardingPage{o: o} }

func (p *onboardingPage) id() pageID                                 { return pageOnboarding }
func (p *onboardingPage) label() string                              { return p.o.Label() }
func (p *onboardingPage) title() string                              { return p.o.Title() }
func (p *onboardingPage) enabled() bool                              { return p.o.Enabled() }
func (p *onboardingPage) icon(c *ui.Context, active bool) ui.Element { return p.o.Icon(c, active) }
func (p *onboardingPage) actions(c *ui.Context) []ui.Element         { return p.o.Actions(c) }
func (p *onboardingPage) body(c *ui.Context, over, live bool) ui.Element {
	return p.o.Body(c, over, live)
}
func (p *onboardingPage) navless() bool   { return p.o.Navless() }
func (p *onboardingPage) fullBleed() bool { return p.o.FullBleed() }

// pageOnboarding is the guide's page id in the shell's registry.
const pageOnboarding pageID = appprefs.PageID

// --- shortcuts -------------------------------------------------------------

// ShortcutAction is what pressing kind's shortcut runs. The registry,
// recording and settings.json live in the preferences feature; the
// actions are the app's own.
func (a *rakko) ShortcutAction(kind appprefs.ShortcutKind) func() {
	switch kind {
	case appprefs.ShortcutToggle:
		return a.toggle
	case appprefs.ShortcutClipboard:
		return func() { a.togglePageShortcut(pageClipboard, a.openClipboardSearch) }
	case appprefs.ShortcutCapture:
		return a.startScreenOCR
	case appprefs.ShortcutScreenshot:
		return a.startScreenshot
	case appprefs.ShortcutOpenTray:
		return func() { a.togglePageShortcut(pageTray, a.openTray) }
	case appprefs.ShortcutPlayPause:
		return a.runPlayerShortcut(platform.NPPlayPause)
	case appprefs.ShortcutPrevious:
		return a.runPlayerShortcut(platform.NPPrevious)
	case appprefs.ShortcutNext:
		return a.runPlayerShortcut(platform.NPNext)
	case appprefs.ShortcutTools:
		return func() { a.togglePageShortcut(pageTools, func() { a.showPage(pageTools) }) }
	case appprefs.ShortcutUsage:
		return func() { a.togglePageShortcut(pageUsage, a.openUsagePage) }
	case appprefs.ShortcutAwake:
		return a.toggleAwake
	case appprefs.ShortcutNote:
		return a.newNote
	case appprefs.ShortcutBoard:
		return a.newBoard
	case appprefs.ShortcutPet:
		return func() { a.companionFeature().Toggle() }
	case appprefs.ShortcutAppSwitch:
		return func() { a.appSwitch().Open() }
	}
	return nil
}

// togglePageShortcut is a page shortcut's second press: while the panel is
// open on that page at the sheet level, the same key folds it away through
// the ordinary hide path; every other state opens or switches to the page,
// as the key always did.
func (a *rakko) togglePageShortcut(p pageID, open func()) {
	if a.visible && a.currentLevel() == 2 && a.currentPage().id() == p {
		a.hide(hideExplicit)
		return
	}
	open()
}

// runPlayerShortcut returns a global shortcut callback that forwards cmd only
// while LiveActivities.NowPlaying is enabled.
func (a *rakko) runPlayerShortcut(cmd platform.NowPlayingCommand) func() {
	return func() {
		if a.settings.LiveActivities.NowPlaying {
			a.seam().PlayerShortcut(a, cmd)
		}
	}
}

// openTray shows the panel on the 托盘 page: it opens the rakko when it is
// closed, grows it from the search bar, and switches it when another page is
// showing.
func (a *rakko) openTray() {
	if !a.visible {
		a.show(false)
	}
	if a.currentLevel() == 1 {
		a.setLevel(2)
	}
	a.setTab(pageTray)
	if a.win != nil {
		a.win.Invalidate()
	}
}
