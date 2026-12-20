package shell

// The preferences feature's shell-side glue: the lazily created feature,
// its host contract, the Settings groups the other features own, and the
// page adapter for the first-launch guide.

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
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
	a.bumpPrefsShell()
	if a.prefs != nil {
		a.prefs.Repaint()
	}
	if w := a.prefsWindow(); w != nil {
		w.Invalidate()
	}
}

func (a *rakko) livePrefsShellRev() int {
	if a.prefsShellRev == nil {
		a.prefsShellRev = ui.NewSignal(0)
	}
	v := a.prefsShellRev.Get()
	if a.prefs != nil {
		v += a.prefs.Rev()
	}
	return v
}

func (a *rakko) bumpPrefsShell() {
	if a.prefsShellRev != nil {
		a.prefsShellRev.Set(a.prefsShellRev.Peek() + 1)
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
func (a *rakko) prefsDisplaySection() {
	ui.Dynamic(func() {
		_ = a.livePrefsShellRev()
		a.prefsDisplaySectionBody()
	})
}

func (a *rakko) prefsDisplaySectionBody() {
	l := l10n.Loc()
	if opts := a.displaySettingOptions(l); len(opts) > 0 {
		appprefs.GroupRows("display", l.SettingsDisplayGroup(), "", a.settingsBroken, func() {
			for i, opt := range opts {
				opt := opt
				if i > 0 {
					settingsui.Sep("disp-" + opt.key)
				}
				row := ui.ButtonBase().Key("disp-"+opt.key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Radius(0), mygostyle.MinHeight(settingsui.RowMinHeight), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start), mygostyle.Gap(14), mygostyle.Padding(settingsui.RowPadY, settingsui.RowPadX), mygostyle.Hover(mygostyle.Background(theme.SettingsRowHover))).Label(opt.a11yLabel)
				row.Children(func() {
					ui.Row().Key("lbl").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Align(mygostyle.Baseline), mygostyle.Gap(4)).Children(func() {
						settingsui.Label(opt.name, 13, 400).Style(mygostyle.TextColor(ink), mygostyle.MinWidth(0), mygostyle.Shrink(1))
						if opt.suffix != "" {
							settingsui.Text(opt.suffix, 12).Style(mygostyle.SingleLine(true), mygostyle.TextColor(theme.SettingsInkMuted), mygostyle.NoShrink(true))
						}
					})
					ui.Box().Key("chk").Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
						if opt.selected {
							ui.Icon(icons.Check16).Key("tick").Style(mygostyle.Width(14), mygostyle.Height(14), mygostyle.TextColor(accent))
						}
					})
				})
				row.OnClick(func() {
					a.setDisplay(opt.key)
				})
			}
		})
	}
}

// prefsPetSection is the 桌宠 group: its switch and size.
func (a *rakko) prefsPetSection() {
	ui.Dynamic(func() {
		_ = a.livePrefsShellRev()
		a.prefsPetSectionBody()
	})
}

func (a *rakko) prefsPetSectionBody() {
	l := l10n.Loc()
	appprefs.GroupRows("pet", l.SettingsPetGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow("pet-show", l.SettingsPetShowRow(), "", a.settings.Pet.Shown, func(on bool) bool {
			a.companionFeature().SetShown(on)
			return a.settings.Pet.Shown == on
		})
		settingsui.Sep("pet-show")
		appprefs.Row("pet-size", l.PetSizeRow(), "", func() {
			index := ui.NewSignal(appprefs.PetSizeIndex(a.settings.Pet.Size))
			sg := settingsui.Segmented("pet-size", l.PetSizeRow(), index,
				l.PetSizeSmall(), l.PetSizeMedium(), l.PetSizeLarge())
			sg.OnChange(func() {
				a.companionFeature().SetSize(appprefs.PetSizeAt(index.Peek()))
			})
		})
	})
}

// prefsAIUsageSection is the quota reorder list, the Agent notices and the
// approval queues; the enable group above it belongs to the window.
func (a *rakko) prefsAIUsageSection() {
	ui.Dynamic(func() {
		_ = a.livePrefsShellRev()
		a.prefsAIUsageSectionBody()
	})
}

func (a *rakko) prefsAIUsageSectionBody() {
	q := a.quotaEditor()
	l := l10n.Loc()
	if a.usage != nil {
		a.usage.RefreshSources(false)
	}
	quotaLocked := a.settingsBroken || !a.settings.AIUsage.Enabled
	tools := a.settings.AIUsage.OrderedQuotaTools()

	appprefs.GroupRows("quota", l.SettingsAIQuotaGroup(), l.SettingsAIQuotaOrderFoot(), quotaLocked, func() {
		if (q.DragPending || q.DragActive) && (quotaLocked || !a.seam().DragLeftDown()) {
			q.DragPending = false
			q.DragActive = false
			q.DragTool = ""
		}
		for i, tool := range tools {
			if i > 0 {
				settingsui.Sep("quota-" + string(tool))
			}
			t := tool
			panelOn := a.settings.AIUsage.QuotaCardEnabled(t)

			row := settingsui.RowLine("quota-" + string(t)).Label(settingsQuotaToolTitle(t, l))
			row.Children(func() {
				handle := ui.Row().Key("drag-"+string(t)).Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(14), mygostyle.Grow(1), mygostyle.MinWidth(0))
				handle.OnPointer(func(ev ui.PointerEvent) {
					if quotaLocked {
						return
					}
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							q.DragPending = true
							q.DragActive = false
							q.DragTool = string(t)
							q.DownX = ev.X
							q.DownY = ev.Y
						}
					case ui.PointerMove:
						if !q.DragPending && !q.DragActive {
							return
						}
						if !a.seam().DragLeftDown() {
							q.DragPending = false
							q.DragActive = false
							q.DragTool = ""
							return
						}
						if q.DragPending {
							dx := ev.X - q.DownX
							dy := ev.Y - q.DownY
							const quotaDragSlop = 5
							if dx*dx+dy*dy < quotaDragSlop*quotaDragSlop {
								return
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
								return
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
					case ui.PointerCancel:
						q.DragPending, q.DragActive, q.DragTool = false, false, ""
					case ui.PointerRelease:
						q.DragPending, q.DragActive, q.DragTool = false, false, ""
					}
				})
				handle.Children(func() {
					logo, color, mark := appusage.ToolLogo(t)
					icons.Mark(logo, color, mark)
					settingsui.Label(settingsQuotaToolTitle(t, l), 13, 400).Style(mygostyle.TextColor(ink), mygostyle.Grow(1), mygostyle.MinWidth(0))
				})
				a.settingsQuotaSourceControl(t, quotaLocked)
				onSig := ui.NewSignal(panelOn)
				sw := appprefs.Switch(onSig, settingsQuotaToolTitle(t, l)+" "+l.SettingsAIQuotaGroup()).Key("panel-" + string(t))
				if !quotaLocked {
					sw.OnChange(func() {
						want := onSig.Peek()
						if !a.UpdateSettings(func(s *settings.Settings) { s.AIUsage.SetQuotaCard(t, want) }) {
							onSig.Set(!want)
						}
					})
				}
			})

			if q.EditTool == string(t) {
				a.settingsQuotaKeyEditor(t)
			}
		}
	})

	a.settingsAgentGroup()
	a.settingsApprovalGroup()

	appprefs.Footnote("ai-foot", l.SettingsAILocalFoot())
}

func (a *rakko) settingsAgentGroup() {
	l := l10n.Loc()
	f := a.usageFeature()
	f.RefreshAgentRows()
	appprefs.GroupRows("agentnotify", l.SettingsAgentGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow("agentnotify", l10n.OSText(l.SettingsAgentRow(), l.SettingsAgentRowWin()), "",
			a.settings.AgentNotify.Enabled, func(on bool) bool {
				f.SetAgentNotify(on)
				return a.settings.AgentNotify.Enabled == on
			})
		tools := f.AgentDetected()
		if len(tools) == 0 {
			settingsui.Sep("agent-none")
			settingsui.RowLine("agent-none").Children(func() {
				settingsui.RowText(l.SettingsAgentNone(), "")
			})
			return
		}
		for _, tool := range tools {
			settingsui.Sep("agent-" + string(tool))
			state, note, _ := f.AgentRow(tool)
			toolOn := !a.settings.AgentNotify.ToolOff(string(tool))
			status, color, caption, capColor := agentRowStatus(l, tool, state, note,
				a.settings.AgentNotify.Enabled, toolOn, agentnotify.DisplayPath(f.AgentHome(), tool))
			a.settingsAgentToolRow("agent", tool, caption, capColor, status, color,
				toolOn, !a.settings.AgentNotify.Enabled, func(tool agentnotify.Tool, on bool) bool {
					f.SetAgentNotifyTool(tool, on)
					return !a.settings.AgentNotify.ToolOff(string(tool)) == on
				})
		}
	})
}

func (a *rakko) settingsApprovalGroup() {
	l := l10n.Loc()
	f := a.usageFeature()
	f.RefreshApprovalRows()
	appprefs.GroupRows("approval", l.SettingsApprovalGroup(), "", a.settingsBroken, func() {
		appprefs.ToggleRow("approval", l10n.OSText(l.SettingsApprovalRow(), l.SettingsApprovalRowWin()), "",
			a.settings.Approval.Enabled, func(on bool) bool {
				f.SetApproval(on)
				return a.settings.Approval.Enabled == on
			})
		tools := f.ApprovalDetected()
		if len(tools) == 0 {
			settingsui.Sep("approval-none")
			settingsui.RowLine("approval-none").Children(func() {
				settingsui.RowText(l.SettingsApprovalNone(), "")
			})
			return
		}
		for _, tool := range tools {
			settingsui.Sep("approval-" + string(tool))
			state, note := f.ApprovalRow(tool)
			toolOn := !a.settings.Approval.ToolOff(string(tool))
			status, color, caption, capColor := agentRowStatus(l, tool, state, note,
				a.settings.Approval.Enabled, toolOn, agentnotify.ApproveDisplayPath(f.AgentHome(), tool))
			a.settingsAgentToolRow("approval", tool, caption, capColor, status, color,
				toolOn, !a.settings.Approval.Enabled, func(tool agentnotify.Tool, on bool) bool {
					f.SetApprovalTool(tool, on)
					return !a.settings.Approval.ToolOff(string(tool)) == on
				})
		}
	})
}

// agentRowStatus is one detected tool's row state, shared by the 提醒 and
// 审批 groups.
func agentRowStatus(l locales.Messages, tool agentnotify.Tool, state agentnotify.State, note string, groupOn, toolOn bool, caption string) (status string, color mygostyle.Color, cap string, capColor mygostyle.Color) {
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

func (a *rakko) settingsAgentToolRow(prefix string, tool agentnotify.Tool, caption string, capColor mygostyle.Color, status string, color mygostyle.Color, on, locked bool, apply func(agentnotify.Tool, bool) bool) {
	key := prefix + "-" + string(tool)
	onSig := ui.NewSignal(on)
	rowAttrs := []mygostyle.Attr{mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(14), mygostyle.MinHeight(settingsui.RowMinHeight), mygostyle.Padding(settingsui.RowPadY, settingsui.RowPadX)}
	if !locked {
		rowAttrs = append(rowAttrs, mygostyle.Hover(mygostyle.Background(theme.SettingsRowHover)))
	}
	row := ui.ToggleBase(onSig).Key("toggle-" + key).Style(rowAttrs...).
		Label(tool.Name()).Disabled(locked)
	var sw ui.Element
	row.Children(func() {
		logo, tint, mark := appusage.AgentLogo(tool)
		markBox := ui.Box().Key("lg-box").Style(mygostyle.Width(settingsui.MarkSlot), mygostyle.Height(settingsui.MarkSlot))
		if locked {
			markBox.Style(ui.LiveOpacity(float32(0.4)))
		}
		markBox.Children(func() {
			icons.Mark(logo, tint, mark)
		})
		textCol := ui.Column().Key("text").Style(mygostyle.Gap(1), mygostyle.Grow(1), mygostyle.MinWidth(0))
		if locked {
			textCol.Style(ui.LiveOpacity(float32(0.4)))
		}
		textCol.Children(func() {
			settingsui.Label(tool.Name(), 13, 400).Style(mygostyle.TextColor(ink))
			if caption != "" {
				settingsui.Text(caption, 11.5).Style(mygostyle.TextColor(capColor))
			}
		})
		settingsui.Text(status, 11.5).Style(mygostyle.SingleLine(true), mygostyle.TextColor(color))
		if !locked {
			sw = appprefs.Switch(onSig, tool.Name())
		}
	})
	if !locked {
		changed := func() {
			want := onSig.Peek()
			if !apply(tool, want) {
				onSig.Set(!want)
			}
		}
		row.OnChange(changed)
		if sw.Valid() {
			sw.OnChange(changed)
		}
	}
}

func settingsQuotaToolTitle(t aiusage.Tool, l locales.Messages) string {
	if t == aiusage.ToolDeepSeek {
		return "DeepSeek " + l.UsageBalanceLabel()
	}
	return appusage.ToolName(t)
}

func (a *rakko) settingsQuotaSourceControl(t aiusage.Tool, locked bool) {
	q := a.quotaEditor()
	l := l10n.Loc()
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
		settingsui.Label(txt+planSuffix, 11, 0).Style(mygostyle.TextColor(col))
	case aiusage.SourceLocalKey:
		ui.Row().Key("src-local-"+string(t)).Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
			settingsui.Label(l.SettingsAISourceLocalKey()+planSuffix, 11, 0).Style(mygostyle.TextColor(success))
			if !locked && canPaste {
				a.settingsQuotaReplaceButton(t)
			}
		})
	case aiusage.SourceSavedKey:
		ui.Row().Key("src-saved-"+string(t)).Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(6)).Children(func() {
			settingsui.Label(l.SettingsAISourceSavedKey()+planSuffix, 11, 0).Style(mygostyle.TextColor(success))
			if !locked && canPaste {
				a.settingsQuotaReplaceButton(t)
				settingsui.Button("clr-"+string(t), l.SettingsAIClearKey(), false, func() {
					if a.usage != nil {
						a.usage.SaveAPIKey(t, "")
					}
					if q.EditTool == string(t) {
						q.EditTool = ""
						q.KeyInput = ""
					}
					a.bumpPrefsShell()
				})
			}
		})
	default:
		if !canPaste {
			settingsui.Label(l.SettingsAISourceMissing()+planSuffix, 11, 0).Style(mygostyle.TextColor(theme.SettingsInkMuted))
			return
		}
		btAttrs := []mygostyle.Attr{mygostyle.Padding(2, 6, 2, 6), mygostyle.Radius(5)}
		if !locked {
			btAttrs = append(btAttrs, mygostyle.Hover(mygostyle.Background(fill1)))
		}
		btn := ui.ButtonBase().Key("paste-" + string(t)).Style(btAttrs...).Label(l.SettingsAISourcePasteKey())
		btn.Children(func() {
			settingsui.Label(l.SettingsAISourcePasteKey(), 11, 0).Style(mygostyle.TextColor(theme.SettingsInkMuted))
		})
		if !locked {
			btn.OnClick(func() {
				if q.EditTool == string(t) {
					q.EditTool = ""
					q.KeyInput = ""
				} else {
					q.EditTool = string(t)
					q.KeyInput = ""
				}
				a.bumpPrefsShell()
			})
		}
	}
}

func (a *rakko) settingsQuotaReplaceButton(t aiusage.Tool) {
	q := a.quotaEditor()
	l := l10n.Loc()
	settingsui.Button("rep-"+string(t), l.SettingsAIReplaceKey(), false, func() {
		if q.EditTool == string(t) {
			q.EditTool = ""
			q.KeyInput = ""
		} else {
			q.EditTool = string(t)
			q.KeyInput = ""
		}
		a.bumpPrefsShell()
	})
}

func (a *rakko) settingsQuotaKeyEditor(t aiusage.Tool) {
	q := a.quotaEditor()
	l := l10n.Loc()
	ui.Row().Key("key-edit-"+string(t)).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 14, 8, 44), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		keySig := ui.NewSignal(q.KeyInput)
		inp := ui.TextInput(keySig)
		inp.OnChange(func() { q.KeyInput = keySig.Peek() })
		inp.Placeholder(l.SettingsAIPasteKeyHint()).Key("key-inp-"+string(t)).
			Style(mygostyle.Grow(1), mygostyle.Height(26), mygostyle.Padding(4, 8, 4, 8), mygostyle.Radius(6), mygostyle.Background(fill1), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.RGBA(255, 255, 255, 0.14)), mygostyle.FontSize(12), mygostyle.TextColor(ink), mygostyle.CaretColor(accent))
		settingsui.Button("key-save-"+string(t), l.SettingsAISaveKey(), true, func() {
			key := strings.TrimSpace(q.KeyInput)
			q.EditTool = ""
			q.KeyInput = ""
			if key != "" && a.usage != nil {
				a.usage.SaveAPIKey(t, key)
			}
			a.bumpPrefsShell()
		})
	})
}

// prefsUpdateSection is the 关于 page's 更新 card: the two switches, the
// last check and a staged version's restart.
func (a *rakko) prefsUpdateSection() {
	ui.Dynamic(func() {
		_ = a.livePrefsShellRev()
		a.prefsUpdateSectionBody()
	})
}

func (a *rakko) prefsUpdateSectionBody() {
	c := ui.Current()
	l := l10n.Loc()
	appprefs.Group("update", l.SettingsUpdateGroup(), "", func() {
		ui.Column().Key("update-rows").Style(mygostyle.Width(mygostyle.Fill)).Disabled(a.settingsBroken).Children(func() {
			appprefs.ToggleRow("autocheck", l.SettingsAutoCheckRow(), "",
				a.settings.AutoCheckUpdates, a.updateFeature().SetAutoCheck)
			settingsui.Sep("autocheck")
			appprefs.ToggleRow("autoinstall", l.UpdateAutoInstallSettingsRow(), "",
				a.settings.UpdateAutoInstall, a.updateFeature().SetAutoInstall)
			settingsui.Sep("autoinstall")
			appprefs.Row("check", l.SettingsUpdateLastRow(), a.updateFeature().Caption(c.Locale(), ui.Untrack(c.Region().Get), l), func() {})
			if v, ok := a.updateFeature().ReadyVersion(); ok {
				settingsui.Sep("ready")
				appprefs.Row("ready", l.UpdateReady(v), "", func() {
					settingsui.Button("restart", l.PanelRestart(), true, a.seam().RelaunchApp).Label(l.PanelRestartLabel())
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

func (p *onboardingPage) id() pageID                  { return pageOnboarding }
func (p *onboardingPage) label() string               { return p.o.Label() }
func (p *onboardingPage) title() string               { return p.o.Title() }
func (p *onboardingPage) enabled() bool               { return p.o.Enabled() }
func (p *onboardingPage) icon(active bool) ui.Element { return p.o.Icon(active) }
func (p *onboardingPage) actions() []ui.Element       { return p.o.Actions() }
func (p *onboardingPage) body(over, live bool) ui.Element {
	return p.o.Body(over, live)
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
