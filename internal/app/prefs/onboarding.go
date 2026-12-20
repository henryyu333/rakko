package prefs

// The first-launch guide: a page the panel shows instead of the search bar
// on a fresh install, walking the user through where Rakko lives, moving it
// to /Applications when it was launched from a download or a disk image,
// and the three system permissions. The permissions are the last step: the
// app is ready to use once they are offered. It is drawn with the panel's
// own surfaces — the band and the action row — because the guide's only job
// is teaching what the real rakko looks like.
//
// Lifecycle: a launch that found no settings.json owes the guide (main.go),
// which is written as onboarding.pending. Pending shows the guide, hides the
// page capsule, mutes the notch's transient activities, and keeps the desk
// pet off the desktop; it clears on finish or skip, never on a plain close —
// closing the panel mid-guide just pauses, and the next opening returns to
// the same step. A move or a permission grant that needs a restart persists
// the step to resume at, so the relaunched app opens on the permissions.
import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/theme"
	"rakko/locales"
)

// PageID is the guide's page id. The page is navless: it has no
// seat in the band or the capsule, and the capsule itself stays hidden
// while the guide runs.
const PageID = "onboarding"

// The guide's steps by name: the persisted resume point (settings
// onboarding.step) and the layout both key off these, so a later version
// can reorder or drop a step without stranding a saved position.
const (
	OnbStepIntro = "intro"
	OnbStepMove  = "move"
	OnbStepPerms = "perms"
)

// RunOrigin is where the running bundle lives, which decides whether the
// guide shows the move step and how its copy reads. The translocated path
// Gatekeeper runs a quarantined app from resolves back to the bundle the
// user opened.
type RunOrigin int

const (
	OriginInstalled    RunOrigin = iota // already in an Applications folder (or anywhere settled)
	OriginDownloads                     // in ~/Downloads
	OriginDiskImage                     // on a read-only /Volumes mount
	OriginTranslocated                  // App Translocation after a direct DMG launch
)

// Onboarding is the guide: its page state, the run-location answer
// and the pending move.
type Onboarding struct {
	f          *Feature
	Origin     RunOrigin
	Step       int       // index into Steps(), not a name
	Moved      bool      // the bundle sits at its destination
	Moving     bool      // a move is running in the background
	MoveErr    error     // the move's last failure, shown on the row
	RelaunchAt time.Time // a successful move quits to reopen at this moment
}

// newOnboarding builds the guide for this launch: the run location is
// probed once, the step resumes where settings left it, and a saved step
// the current run no longer offers (a saved "move" on an already-moved
// bundle, or a name a later build dropped) folds to the last step the
// guide has.
func newOnboarding(f *Feature) *Onboarding {
	o := &Onboarding{f: f, Origin: f.onboardingOrigin()}
	steps := o.Steps()
	want := f.host.Settings().Onboarding.Step
	o.Step = 0
	if want == "" {
		return o
	}
	for i, name := range steps {
		if name == want {
			o.Step = i
			return o
		}
	}
	// The saved step is gone: resume at the step it left for, or at the
	// last one when the name itself no longer exists.
	o.Step = len(steps) - 1
	for i, name := range steps {
		if stepAfter(want) == name {
			o.Step = i
			break
		}
	}
	return o
}

// stepAfter names the step a saved name leads to, for resuming a step the
// current run no longer offers.
func stepAfter(name string) string {
	switch name {
	case OnbStepIntro:
		return OnbStepMove
	case OnbStepMove:
		return OnbStepPerms
	default:
		return ""
	}
}

// steps is the guide's own order: the move step only exists for a bundle
// that should not stay where it runs, and the permissions are last, on the
// platforms that have them.
func (o *Onboarding) Steps() []string {
	steps := []string{OnbStepIntro}
	if o.Origin != OriginInstalled {
		steps = append(steps, OnbStepMove)
	}
	if permissionsSupported {
		steps = append(steps, OnbStepPerms)
	}
	return steps
}

func (o *Onboarding) Current() string { return o.Steps()[o.Step] }
func (o *Onboarding) Last() bool      { return o.Step == len(o.Steps())-1 }

// goTo switches the step and persists it, so a restart resumes here. The
// guide's pages switch through the same element fade the panel gives every
// page; the steps inside animate their own swap.
func (o *Onboarding) GoTo(step int) {
	steps := o.Steps()
	o.Step = min(max(step, 0), len(steps)-1)
	o.f.saveOnboarding(steps[o.Step])
	o.f.bumpRev()
	o.f.host.InvalidatePanel()
}

func (o *Onboarding) Next() {
	if o.Last() {
		o.f.OnboardingFinish()
		return
	}
	o.GoTo(o.Step + 1)
}

func (o *Onboarding) Back() {
	o.GoTo(o.Step - 1)
}

// saveOnboarding persists the guide's position without touching any other
// preference: the file the launch already wrote takes the step, and a
// broken file is left alone like every other write path.
func (f *Feature) saveOnboarding(step string) {
	if f.host.Settings().Onboarding.Step == step {
		return
	}
	f.host.UpdateSettings(func(s *settings.Settings) { s.Onboarding.Step = step })
}

// onboardingOwed is the first-launch rule: the guide is owed when this
// launch found no settings.json at all (a fresh install), or when the file
// it read still says so — a move or a permission grant relaunches the app
// mid-guide, and that launch must keep it. A file that could not be read
// never claims either: it is never rewritten behind the user's back.
func OnboardingOwed(fresh bool, loadErr error, saved bool) bool {
	if loadErr != nil {
		return false
	}
	return fresh || saved
}

// onboardingPending reports whether the guide is owed: set by a fresh
// install's first launch, cleared by finish or skip. Everything that
// quiets down for the guide — the capsule, live activities, the pet — and
// every path that routes to it reads this one bit.
func (f *Feature) OnboardingPending() bool {
	return f.host.Settings().Onboarding.Pending
}

// onboardingDone clears the pending flag: the guide never comes back for
// this install. The step clears with it.
func (f *Feature) OnboardingDone() {
	if !f.OnboardingPending() {
		return
	}
	f.host.UpdateSettings(func(s *settings.Settings) {
		s.Onboarding.Pending = false
		s.Onboarding.Step = ""
	})
	f.SyncOnboardingKeys()
	f.bumpRev()
	f.host.InvalidatePanel()
}

// onboardingFinish is the last step's 开始使用: the panel folds to the
// notch with the ready capsule on it, and the guide retires.
func (f *Feature) OnboardingFinish() {
	l := f.host.Loc()
	f.host.ToastOK(l.OnboardingReady(), time.Now().Add(3*time.Second))
	f.OnboardingDone()
	f.host.HidePanel()
	// The pet was held back while the guide was owed; its arrival belongs
	// to the first quiet moment after it.
	f.host.PetStart()
}

// onboardingSkip is 跳过 and Esc: the same fold to the notch with the
// neutral hint on it.
func (f *Feature) OnboardingSkip() {
	l := f.host.Loc()
	f.host.ToastInfo(l10n.OSText(l.OnboardingSkippedHint(), l.OnboardingSkippedHintWin()), time.Now().Add(3*time.Second))
	f.OnboardingDone()
	f.host.HidePanel()
	f.host.PetStart()
}

// --- page ------------------------------------------------------------------

func (o *Onboarding) Label() string   { return o.f.host.Loc().OnboardingPageTitle() }
func (o *Onboarding) Title() string   { return o.f.host.Loc().OnboardingPageTitle() }
func (o *Onboarding) Enabled() bool   { return o.f.OnboardingPending() }
func (o *Onboarding) Navless() bool   { return true }
func (o *Onboarding) FullBleed() bool { return true }
func (o *Onboarding) Icon(_ bool) ui.Element {
	return ui.Icon(icons.TrayNav)
}
func (o *Onboarding) Actions() []ui.Element { return nil }

// body draws the whole page area the sheet gives a full-bleed page: the
// 22pt action row (progress dots and 跳过), then the 144pt step over a 30pt
// button row, all inside the 416-pt content box.
func (o *Onboarding) Body(_ bool, _ bool) ui.Element {
	f := o.f
	root := ui.Column().Key("onb").Style(style.Width(style.Fill), style.Grow(1))
	root.Children(func() {
		ui.Dynamic(func() {
			_ = f.rev.Get()
			l := l10n.Loc()
			o.actionRow(l)
			ui.Box().Key("onb-gap").Style(style.Height(theme.PageActionGap))
			ui.Column().Key("onb-step").Style(style.Width(style.Fill), style.Height(onbStepH), style.Overflow(style.Clip)).Children(func() {
				switch o.Current() {
				case OnbStepIntro:
					o.stepIntro(l)
				case OnbStepMove:
					o.stepMove(l)
				case OnbStepPerms:
					o.stepPerms(l)
				}
			})
			o.buttonRow(l)
		})
	})
	return root
}

// onbStepH is the step area: the 174pt content box keeps 30pt for the
// button row.
const onbStepH = 144

// actionRow is the page's own 22pt row: the step dots on the left, 跳过 on
// the right.
func (o *Onboarding) actionRow(l locales.Messages) {
	f := o.f
	row := ui.Row().Key("onb-acts").Style(style.Height(theme.PageActionH), style.Width(style.Fill), style.Align(style.Center))
	row.Children(func() {
		ui.Row().Key("onb-dots").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			for i := range o.Steps() {
				attrs := []style.Attr{style.Height(5), style.Radius(3)}
				switch {
				case i < o.Step:
					attrs = append(attrs, style.Width(5), style.Background(theme.Progress.Alpha(0.45)))
				case i == o.Step:
					attrs = append(attrs, style.Width(15), style.Background(theme.Progress.Alpha(0.82)))
				default:
					attrs = append(attrs, style.Width(5), style.Background(theme.Progress.Alpha(0.22)))
				}
				ui.Box().Key(i).Style(attrs...)
			}
		})
		ui.Box().Key("onb-acts-mid").Style(style.Grow(1))
		skip := ui.ButtonBase().Key("onb-skip").Style(
			style.Height(20), style.Padding(0, 6, 0, 6), style.Radius(10),
			style.Align(style.Center), style.Justify(style.Center),
			style.Hover(style.Background(theme.Fill1)),
		).Label(l.OnboardingSkip()).Tooltip(l.OnboardingSkip())
		skip.Children(func() {
			ui.Text(l.OnboardingSkip()).Style(style.FontSize(10.5), style.FontWeight(style.Weight(600)), style.TextColor(theme.Ink2))
		})
		skip.OnClick(func() {
			f.OnboardingSkip()
		})
	})
}

// stepIntro is 住在刘海里: the neutral otter, the title, the keycaps of
// the toggle shortcut and the one-line note.
func (o *Onboarding) stepIntro(l locales.Messages) {
	f := o.f
	ui.Row().Key("onb-intro").Style(style.Width(style.Fill), style.Grow(1), style.Align(style.Center), style.Gap(16)).Children(func() {
		if otter := f.host.OtterImage("neutral"); otter != nil {
			ui.Column().Key("onb-otter").Style(style.Width(84), style.Height(112)).Children(func() {
				ui.Box().Style(style.Grow(1))
				ui.Image(otter).Fit(ui.Contain).Key("img").Style(style.Width(84), style.Height(84))
			})
		}
		ui.Column().Key("onb-tx").Style(style.Gap(6)).Children(func() {
			f.host.PanelLabel("onb-intro-title", l10n.OSText(l.OnboardingIntroTitle(), l.OnboardingIntroTitleWin()), 15, 650).Style(style.TextColor(theme.Ink))
			f.host.PanelLabel(nil, l10n.OSText(l.OnboardingIntroLead(), l.OnboardingIntroLeadWin()), 13, 0).Style(style.TextColor(theme.Ink2))
			ui.Row().Key("onb-keys").Style(style.Gap(4)).Children(func() {
				for i, k := range o.shortcutCaps() {
					ui.Box().Key(i).Style(style.Height(24), style.MinWidth(24), style.Padding(0, 6, 0, 6), style.Radius(6), style.Background(theme.Fill2), style.BorderWidth(0.5), style.BorderColor(style.RGBA(255, 255, 255, 0.14)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(k).Style(style.FontSize(12.5), style.TextColor(theme.Ink))
					})
				}
			})
			f.host.PanelLabel(nil, l10n.OSText(l.OnboardingIntroNote(), l.OnboardingIntroNoteWin()), 11, 0).Style(style.TextColor(theme.Ink3))
		})
	})
}

// shortcutCaps splits the panel's own toggle shortcut into the glyphs the
// keycaps show, so a remapped shortcut is never taught wrong.
func (o *Onboarding) shortcutCaps() []string {
	if t, ok := l10n.ShortcutTokens(o.f.host.Settings().Shortcuts.Toggle); ok {
		return t
	}
	if t, ok := l10n.ShortcutTokens(settings.DefaultShortcutToggle); ok {
		return t
	}
	if l10n.ForWindows {
		return []string{"Ctrl", "Alt", "Space"}
	}
	return []string{"⌃", "⌥", "Space"}
}

// stepMove is the conditional step: the path row from where the bundle
// runs to /Applications, the reason line under it, and the move itself.
func (o *Onboarding) stepMove(l locales.Messages) {
	f := o.f
	ui.Column().Key("onb-move").Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
		f.host.PanelLabel("onb-move-title", l.OnboardingMoveTitle(), 15, 650).Style(style.TextColor(theme.Ink))
		hovered := ui.NewSignal(false)
		row := ui.Row().Key("onb-path").Style(
			style.Width(style.Fill), style.Height(52), style.Radius(11), style.Margin(8, 0, 0, 0),
			style.Padding(0, 9, 0, 9), style.Gap(9), style.Align(style.Center),
			style.Dynamic(func() style.Attr {
				if o.Moved {
					return style.Background(theme.Success.Alpha(0.12))
				}
				if hovered.Get() {
					return style.Background(theme.Fill2)
				}
				return style.Background(theme.Fill1)
			}),
		)
		row.OnHover(func(in bool) { hovered.Set(in) })
		row.OnClick(func() {
			if !o.Moved && !o.Moving {
				f.onboardingMove()
			}
		})
		row.Children(func() {
			if icon := f.host.BundleIcon(); icon != nil {
				ui.Image(icon).Fit(ui.Contain).Key("appic").Style(style.Width(32), style.Height(32), style.Radius(8))
			}
			ui.Column().Key("onb-from").Style(style.Gap(1)).Children(func() {
				f.host.PanelLabel(nil, o.fromLabel(l), 10, 0).Style(style.TextColor(theme.Ink3))
				f.host.PanelLabel(nil, NewBundleName, 12, 600).Style(style.TextColor(theme.Ink))
			})
			ui.Box().Key("onb-arrow-gap").Style(style.Grow(1))
			if !o.Moved {
				// The design puts the folder on its own 30pt tile, the
				// same size as the app icon on the left.
				ui.Icon(arrowRightSymbol).Style(style.Width(13), style.Height(13), style.TextColor(theme.Ink3))
				ui.Row().Key("onb-dest").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Row().Key("onb-dest-tile").Style(style.Width(30), style.Height(30), style.Radius(9), style.Background(theme.Fill2), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Icon(folderSymbol).Style(style.Width(15), style.Height(15), style.TextColor(theme.Ink2))
					})
					f.host.PanelLabel(nil, l.OnboardingMoveDest(), 12, 600).Style(style.TextColor(theme.Ink))
				})
			} else {
				ui.Row().Key("onb-ok").Style(style.Width(17), style.Height(17), style.Radius(9), style.Background(theme.Success), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Icon(checkSymbol).Style(style.Width(10), style.Height(10), style.TextColor(style.Hex("#000000")))
				})
			}
		})
		ui.Box().Key("onb-move-sub").Style(style.Margin(8, 0, 0, 0)).Children(func() {
			switch {
			case o.MoveErr != nil:
				f.host.PanelLabel("onb-move-err", l.OnboardingMoveFailed(o.MoveErr.Error()), 11, 0).Style(style.TextColor(theme.Danger))
			case o.Moving:
				f.host.PanelLabel(nil, l.OnboardingMoving(), 11, 0).Style(style.TextColor(theme.Ink3))
			case o.Moved:
				f.host.PanelLabel(nil, l.OnboardingReopening(), 11, 0).Style(style.TextColor(theme.Ink3))
			default:
				f.host.PanelLabel("onb-move-why", o.whyLabel(l), 11, 0).Style(style.TextColor(theme.Ink3))
			}
		})
	})
}

// fromLabel is where the path row says the bundle runs now: 下载 inside
// ~/Downloads, 磁盘映像 on a mounted image or under translocation.
func (o *Onboarding) fromLabel(l locales.Messages) string {
	if o.Origin == OriginDownloads {
		return l.OnboardingMoveFromDownloads()
	}
	return l.OnboardingMoveFromDiskImage()
}

// whyLabel is the reason the step gives for moving: downloads stall
// updates, a mounted image cannot keep the app at all.
func (o *Onboarding) whyLabel(l locales.Messages) string {
	switch o.Origin {
	case OriginDownloads:
		return l.OnboardingMoveWhyDownloads()
	case OriginTranslocated:
		return l.OnboardingMoveWhyTranslocated()
	default:
		return l.OnboardingMoveWhyDiskImage()
	}
}

// stepPerms lists the three system permissions with their live grant
// state: a row click asks for that one permission through the same flow
// the Settings window's switch drives — the request is the system's, the
// state is the probe's, never a local toggle.
func (o *Onboarding) stepPerms(l locales.Messages) {
	f := o.f
	ui.Column().Key("onb-perms").Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
		f.host.PanelLabel("onb-perms-title", l.OnboardingPermsTitle(), 15, 650).Style(style.TextColor(theme.Ink))
		f.host.PanelLabel(nil, l.OnboardingPermsNote(), 11, 0).Style(style.TextColor(theme.Ink3), style.Margin(2, 0, 6, 0))
		perms := o.f.SystemPermissionSet(l)
		for i, p := range perms {
			p := p
			on := p.Enabled()
			ui.Column().Key("onb-perm-" + p.ID).Style(style.Width(style.Fill)).Children(func() {
				row := ui.Row().Key("row").Style(
					style.Width(style.Fill), style.Height(29), style.Gap(8), style.Align(style.Center),
					style.Hover(style.Background(theme.Fill1)),
				).Label(p.Short + " · " + p.Gloss).Tooltip(p.Detail)
				row.OnClick(func() {
					if !p.Enabled() && f.perm.stage == PermissionIdle {
						f.StartPermissionWalk([]string{p.ID})
					}
				})
				row.Children(func() {
					dotColor := theme.Warning
					if on {
						dotColor = theme.Success
					}
					ui.Box().Key("dot").Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dotColor))
					f.host.PanelLabel(nil, p.Short, 13, 500).Style(style.TextColor(theme.Ink))
					f.host.PanelLabel(nil, p.Gloss, 11, 0).Style(style.TextColor(theme.Ink3))
					ui.Box().Key("grow").Style(style.Grow(1))
					swAttrs := []style.Attr{style.Width(28), style.Height(17), style.Radius(9), style.Align(style.Center)}
					if on {
						swAttrs = append(swAttrs, style.Background(theme.Accent), style.Justify(style.End), style.Padding(0, 2, 0, 0))
					} else {
						swAttrs = append(swAttrs, style.Background(style.RGBA(255, 255, 255, 0.18)), style.Justify(style.Start), style.Padding(0, 0, 0, 2))
					}
					sw := ui.Row().Key("sw").Style(swAttrs...)
					sw.Children(func() {
						ui.Box().Key("knob").Style(style.Width(13), style.Height(13), style.Radius(7), style.Background(theme.Ink))
					})
				})
				if i < len(perms)-1 {
					ui.Box().Key("sep").Style(style.Height(0.5), style.Width(style.Fill), style.Background(style.RGBA(255, 255, 255, 0.06)))
				}
			})
		}
	})
}

// buttonRow is the 30pt row under the step area: 上一步 on the left past
// the first step, the primary action on the right — 继续 / 移到「应用程序」
// / 开始使用.
func (o *Onboarding) buttonRow(l locales.Messages) {
	f := o.f
	ui.Row().Key("onb-btns").Style(style.Width(style.Fill), style.Height(30), style.Align(style.Center), style.Justify(style.End), style.Gap(4)).Children(func() {
		ui.Box().Key("onb-btns-grow").Style(style.Grow(1))
		if o.Step > 0 {
			back := ui.ButtonBase().Key("onb-back").Style(
				style.Height(28), style.Padding(0, 10, 0, 10), style.Radius(14),
				style.Align(style.Center), style.Justify(style.Center),
				style.Hover(style.Background(theme.Fill1)),
			).Label(l.OnboardingBack()).Tooltip(l.OnboardingBack())
			back.Children(func() {
				ui.Text(l.OnboardingBack()).Style(style.FontSize(12.5), style.TextColor(theme.Ink2))
			})
			back.OnClick(func() {
				o.Back()
			})
		}
		var label string
		switch {
		case f.perm.stage == PermissionRelaunch:
			label = l.PermRelaunchButton()
		case o.Last():
			label = l.OnboardingStart()
		case o.Current() == OnbStepMove && !o.Moved:
			if o.MoveErr != nil {
				label = l.OnboardingMoveRetry()
			} else if o.Moving {
				label = l.OnboardingMoving()
			} else {
				label = l.OnboardingMoveButton()
			}
		default:
			label = l.OnboardingContinue()
		}
		primary := ui.ButtonBase().Key("onb-next").Style(
			style.Height(28), style.Padding(0, 14, 0, 14), style.Radius(14),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(theme.Accent), style.Hover(style.Background(style.Hex("#2B95FF"))),
		).Label(label).Tooltip(label)
		if o.Moving {
			primary.Disabled(true)
		}
		primary.Children(func() {
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(style.Weight(600)), style.TextColor(theme.Ink))
		})
		primary.OnClick(func() {
			o.Primary()
		})
	})
}

// --- keyboard --------------------------------------------------------------

// onbKeys are the global keys the guide holds while its page is on screen:
// → and ⏎ advance, ← goes back. Esc is the panel's own hold (f.escape
// routes it to skip); Space stays Quick Look's.
var onbKeys = []string{"Left", "Right", "Enter"}

// syncOnboardingKeys registers or releases the guide's keys: they are
// held only while the guide's page is the one drawn, so arrows and Enter
// never reach the guide from another page or from a closed panel.
func (f *Feature) SyncOnboardingKeys() {
	want := f.OnboardingPending() && f.host.PanelVisible() && f.host.PanelLevel() == 2 &&
		f.host.CurrentTab() == PageID && !f.host.ShotActive() && !f.host.OCRScanning()
	for _, k := range onbKeys {
		held := f.onbKeysHeld[k]
		switch {
		case want && !held:
			key := k
			if err := f.host.RegisterKey(key, func() { f.OnboardingKey(key) }); err == nil {
				if f.onbKeysHeld == nil {
					f.onbKeysHeld = map[string]bool{}
				}
				f.onbKeysHeld[key] = true
			}
		case !want && held:
			f.host.UnregisterKey(k)
			delete(f.onbKeysHeld, k)
		}
	}
}

// onboardingKey routes the guide's held keys.
func (f *Feature) OnboardingKey(key string) {
	if f.onb == nil || !f.OnboardingPending() {
		return
	}
	switch key {
	case "Left":
		f.onb.Back()
	case "Right", "Enter":
		f.onb.Primary()
	}
}

// primary is what the primary button does, for → and ⏎ and for the click:
// a move in flight is ignored, a pending relaunch restarts, the move step
// moves, 开始使用 on the last step, otherwise the next step.
func (o *Onboarding) Primary() {
	if o.Moving {
		return
	}
	switch {
	case o.f.perm.stage == PermissionRelaunch:
		o.f.RelaunchRakko()
	case o.Last():
		o.f.OnboardingFinish()
	case o.Current() == OnbStepMove && !o.Moved:
		o.f.onboardingMove()
	default:
		o.Next()
	}
}

// startupShowsPanel reports whether the launch opens the panel instead of
// resting in the hidden shell: a launch that asked for it, or a Windows
// first launch. The Windows shell is the hidden simulated notch, so a fresh
// install would otherwise face a blank desktop; the guide is what it owes
// the user. macOS shows its notch shell with the menu bar either way, so its
// first launch stays quiet, and a returning Windows install (guide done)
// keeps the same quiet start.
func StartupShowsPanel(show, windows, guide bool) bool {
	return show || (windows && guide)
}

// SetPermissionsOnForTest makes the three probes answer granted for one
// render; the gallery shows the all-granted face this way.
func (o *Onboarding) SetPermissionsOnForTest() {
	o.f.seams.FullDiskProbe = func() bool { return true }
	o.f.seams.AccessibilityProbe = func() bool { return true }
	o.f.seams.ScreenCaptureProbe = func() bool { return true }
}

// OnboardingKeys are the global keys the guide holds while its page is on
// screen.
func (f *Feature) OnboardingKeys() []string { return append([]string(nil), onbKeys...) }

// HoldsOnboardingKey reports whether this feature registered k.
func (f *Feature) HoldsOnboardingKey(k string) bool { return f.onbKeysHeld[k] }
