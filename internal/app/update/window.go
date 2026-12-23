package update

// The Sparkle-style update window: one titled window that shows every face
// of an update — the found version with its notes, the download, the
// ready-to-restart state, and the results of a manual check (up to date,
// failed). A manual check always opens it (starting on the short-lived
// 正在检查更新 face); an automatic check opens the found face only when the
// version was neither skipped nor deferred and UpdateAutoInstall is off.
// The window follows the system appearance: two palettes, one like the
// Settings window's dark chrome and one in system light, followed through
// the window's theme.
//
// Window management (open/close/keyboard handover) lives in updater.go
// with the rest of the update state; this file owns how the window looks
// and the small pure helpers around it.

import (
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/locales"
)

const (
	updateFoundW   = 520
	updateFoundH   = 420
	updateFoundMin = 420 - 224 // found without notes: no 206pt card and its 18pt gap
	updateSmallW   = 400
	updateSmallH   = 146
	updateBarH     = 28 // the self-drawn title strip under the traffic lights
	updateNotesH   = 206
	// updateWindowsTitleExtra is the page's title strip on Windows before
	// the view has measured one: mygo's caption row defaults to 32 DIP
	// where the faces budget the macOS strip (28). The first frame
	// replaces the guess with the measured height (updateTitleExtra).
	updateWindowsTitleExtra = 4
)

// updateTitleExtra is the page points the Windows caption row adds over
// the faces' updateBarH budget: the measured title bar height once the
// view has drawn, the documented default until then. Zero on any height
// at or under the budget.
func updateTitleExtra(titleBarH float32) int {
	if titleBarH <= 0 {
		return updateWindowsTitleExtra
	}
	return max(0, int(math.Ceil(float64(titleBarH)))-updateBarH)
}

// updateStage is which face the update window shows.
type updateStage int

const (
	updateStageChecking updateStage = iota
	updateStageFound
	updateStageDownloading
	updateStageReady
	updateStageLatest
	updateStageFailed
)

// updatePalette is one appearance's colors, assembled after the design's
// .theme-dark / .theme-light variables (design/explore/update/index.html).
type updatePalette struct {
	win, bar, barEdge     s.Color
	ink, ink2, ink3       s.Color
	card, cardEdge, dot   s.Color
	ctl, ctlHover, ghost  s.Color
	boxBg, boxEdge, track s.Color
	accent, danger        s.Color
	btnRadius             float32 // 7 in dark, a capsule in light
	btnPadX               float32
}

var (
	updateDark = updatePalette{
		win: updatePanel, bar: s.Hex("#17181B"), barEdge: s.RGBA(255, 255, 255, 0.07),
		ink: ink, ink2: ink2, ink3: ink3,
		card: updateCard, cardEdge: setCardEdge, dot: s.RGBA(245, 245, 247, 0.42),
		ctl: setCtl, ctlHover: setCtlHover, ghost: fill1,
		boxBg: setCtl, boxEdge: s.RGBA(255, 255, 255, 0.22), track: s.RGBA(255, 255, 255, 0.12),
		accent: accent, danger: danger, btnRadius: 7, btnPadX: 14,
	}
	updateLight = updatePalette{
		win: s.Hex("#FFFFFF"), bar: s.Hex("#F3F3F4"), barEdge: s.RGBA(0, 0, 0, 0.12),
		ink: s.Hex("#1D1D1F"), ink2: s.Hex("#55555A"), ink3: s.Hex("#86868B"),
		card: s.Hex("#FFFFFF"), cardEdge: s.Hex("#D9D9DE"), dot: s.Hex("#97979D"),
		ctl: s.Hex("#F0F0F2"), ctlHover: s.Hex("#E6E6E9"), ghost: s.RGBA(0, 0, 0, 0.05),
		boxBg: s.Hex("#FFFFFF"), boxEdge: s.Hex("#C9C9CE"), track: s.Hex("#E3E3E7"),
		accent: s.Hex("#007AFF"), danger: s.Hex("#D70015"), btnRadius: 999, btnPadX: 16,
	}
)

// updateViewState holds the signals the mounted window follows: a revision
// for structural and state changes, progress counters for the downloading
// face, the auto-install checkbox, and a source of truth for the scroll
// state so it can be reset on each found face.
type updateViewState struct {
	rev      *ui.Signal[int]
	progress *ui.Signal[float64]
	bytes    *ui.Signal[int64]
	total    *ui.Signal[int64]
	auto     *ui.Signal[bool]
}

func (f *Feature) ensureUpdateViewState() *updateViewState {
	if f.updateViewState == nil {
		f.updateViewState = &updateViewState{
			rev:      ui.NewSignal(0),
			progress: ui.NewSignal(f.updateProgress),
			bytes:    ui.NewSignal(f.updateBytes),
			total:    ui.NewSignal(f.updateTotal),
			auto:     ui.NewSignal(f.host.Settings().UpdateAutoInstall),
		}
	}
	return f.updateViewState
}

func (f *Feature) bumpUpdateView() {
	if v := f.updateViewState; v != nil {
		v.rev.Set(v.rev.Peek() + 1)
	}
}

func (f *Feature) syncUpdateProgress() {
	v := f.updateViewState
	if v == nil {
		return
	}
	v.progress.Set(f.updateProgress)
	v.bytes.Set(f.updateBytes)
	v.total.Set(f.updateTotal)
}

func (f *Feature) updateNotesState() *ui.ScrollState {
	if f.updateNotes == nil {
		f.updateNotes = ui.NewScrollState()
	}
	return f.updateNotes
}

func updatePaletteFor(dark bool) updatePalette {
	if dark {
		return updateDark
	}
	return updateLight
}

// updateWindowTitle is the window's native title (Mission Control and
// assistive technology read it) and the small faces' title-strip text.
func (f *Feature) updateWindowTitle() string {
	return updateWindowTitleIn(f.host.Loc(), f.updateWinStage)
}

// updateWindowTitleIn is updateWindowTitle's message-table form for the
// view, which reads the window's own language.
func updateWindowTitleIn(l locales.Messages, stage updateStage) string {
	switch stage {
	case updateStageDownloading, updateStageReady:
		return l.UpdateUpdatingWindowTitle()
	default:
		return l.UpdateWindowTitle()
	}
}

// updateView is the window's content: the parts that change follow the
// update state's signals, while the palette follows the window's theme.
func (f *Feature) updateView() {
	c := ui.Current()
	l := l10n.Loc()
	st := f.ensureUpdateViewState()
	pal := ui.NewMemo(func() updatePalette {
		return updatePaletteFor(c.Theme().Dark)
	})
	ui.Shortcut(0, ui.KeyEscape, f.updateEscape)
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { f.closeUpdateWindow() })
	root := ui.Column().Key("win").Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(func() s.Color { return pal.Get().win }),
	)
	root.Children(func() {
		f.updateBar(l, pal, st)
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageFound
		}, func() {
			f.updateFoundBody(l, pal, st)
		}, func() {
			f.updateSmallBody(l, pal, st)
		})
	})
}

// updateEscape is Esc on the window: while downloading it means cancel,
// anywhere else it just closes.
func (f *Feature) updateEscape() {
	if f.updateWinStage == updateStageDownloading {
		f.cancelUpdateInstall()
		return
	}
	f.closeUpdateWindow()
}

// updateBar is the strip the AppKit traffic lights sit over (they are
// positioned at TrafficLightPosition, inside it). It drags the window;
// only the small faces carry a title, as the design draws it. On Windows
// the strip is at least as tall as MyGo's caption controls, which take the
// top-right corner of the page, and the title starts at the left: there
// are no lights to leave room for.
func (f *Feature) updateBar(l locales.Messages, pal *ui.Memo[updatePalette], st *updateViewState) {
	c := ui.Current()
	titleH := ui.NewMemo(func() float32 { return c.TitleBar().Get().Height })
	if l10n.ForWindows {
		ui.Watch(func() float32 { return titleH.Get() }, func(h, _ float32) {
			if updateTitleExtra(h) == updateTitleExtra(f.updateWinTitleH) {
				return
			}
			// The caption row is taller (or shorter) than the height the
			// window was opened with. Remember the measured one and fit the
			// page to it once this frame is done — a resize from inside a
			// frame would re-enter the layout that is drawing it.
			f.updateWinTitleH = h
			f.seams.Schedule(func() {
				if f.updateWin != nil {
					f.updateSetStage(f.updateWinStage)
				}
			})
		})
	}
	bar := ui.Row().Key("bar").Style(
		s.Width(s.Fill),
		s.Height(func() float32 {
			height := float32(updateBarH)
			if l10n.ForWindows {
				height = max(height, titleH.Get())
			}
			return height
		}),
		s.Align(s.Center), s.Padding(0, 20, 0, 20),
		s.Background(func() s.Color { return pal.Get().bar }),
	).DragWindow()
	bar.Children(func() {
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage != updateStageFound
		}, func() {
			// The traffic lights float over this strip (20 in, three 12pt
			// circles 8 apart); the title starts 14pt after them, as the
			// design draws it.
			if !l10n.ForWindows {
				ui.Box().Key("lights").Style(s.Width(66))
			}
			ui.Text(func() string {
				st.rev.Get()
				return updateWindowTitleIn(l, f.updateWinStage)
			}).Style(
				s.SingleLine(true), s.FontSize(13), s.FontWeight(600),
				s.TextColor(func() s.Color { return pal.Get().ink }),
			)
		})
	})
	ui.Box().Key("bar-edge").Style(
		s.Width(s.Fill), s.Height(0.5),
		s.Background(func() s.Color { return pal.Get().barEdge }),
	)
}

// updateIcon is the app icon at the size one face asks for, or nothing
// when the icon is missing (dev builds without resources draw text only).
func (f *Feature) updateIcon(size float32) {
	if b := f.seams.AppIcon(); b != nil {
		ui.Image(b).Fit(ui.Contain).Key("icon").Style(s.Width(size), s.Height(size))
	}
}

// updateFoundBody is the tall face: headline, one version sentence, the
// notes card, the auto-install checkbox and the three actions.
func (f *Feature) updateFoundBody(l locales.Messages, pal *ui.Memo[updatePalette], st *updateViewState) {
	ui.Show(func() bool {
		st.rev.Get()
		return f.update != nil
	}, func() {
		ui.Column().Key("found").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(18, 22, 20, 22)).Children(func() {
			ui.Row().Key("head").Style(s.Gap(16)).Children(func() {
				f.updateIcon(56)
				ui.Column().Key("head-txt").Style(s.Padding(1, 0, 0, 0), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(l.UpdateFoundTitle()).Style(
						s.SingleLine(true), s.FontSize(15), s.FontWeight(600),
						s.TextColor(func() s.Color { return pal.Get().ink }),
					)
					ui.Text(func() string {
						st.rev.Get()
						if f.update == nil {
							return ""
						}
						return l.UpdateFoundBody(f.update.Version, f.seams.AppVersion())
					}).Style(
						s.FontSize(13), s.LineHeight(1.45), s.Padding(5, 0, 0, 0),
						s.TextColor(func() s.Color { return pal.Get().ink2 }),
					)
				})
			})
			ui.Show(func() bool {
				st.rev.Get()
				return f.update != nil && strings.TrimSpace(f.update.Notes) != ""
			}, func() {
				f.updateNotesCard(pal, st)
			})
			f.updateAutoRow(l, pal)
			f.updateFoundButtons(l, pal)
		})
	})
}

// updateNotesCard is the 206pt release-notes card: a scrolling Markdown
// view that fades at its bottom edge while more content sits below.
func (f *Feature) updateNotesCard(pal *ui.Memo[updatePalette], st *updateViewState) {
	box := ui.Column().Key("notes").Style(
		s.Width(s.Fill), s.Height(updateNotesH), s.Margin(18, 0, 0, 0), s.Radius(10),
		s.Background(func() s.Color { return pal.Get().card }),
		s.BorderWidth(0.5),
		s.BorderColor(func() s.Color { return pal.Get().cardEdge }),
		s.Overflow(s.Clip),
	)
	box.Children(func() {
		scState := f.updateNotesState()
		sc := ui.ScrollView().Key("scroll").Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(scState)
		// While content continues below, fade the last 42pt to transparent —
		// the same language as the clipboard page's scroll edge.
		ui.Watch(func() bool { return scState.MaxY() > 1 }, func(tall, _ bool) {
			if tall {
				black := s.RGB(0, 0, 0)
				sc.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
					{Color: black, At: 0},
					{Color: black, At: float32(updateNotesH-42-12) / updateNotesH},
					{Color: s.Transparent, At: float32(updateNotesH-12) / updateNotesH},
				}}})
				return
			}
			sc.Mask()
		})
		sc.Children(func() {
			ui.Column().Key("notes-pad").Style(s.Width(s.Fill), s.Padding(12, 20, 12, 12)).Children(func() {
				ui.Dynamic(func() {
					st.rev.Get()
					p := pal.Get()
					if f.update == nil {
						return
					}
					markdown.View(f.update.Notes, f.updateMarkdownOptions(p))
				})
			})
		})
	})
}

// updateMarkdownOptions builds the release notes' look from the palette:
// 12pt callout text in ink2, strong in ink, links in accent, and ### as a
// small section name, the CHANGELOG's bilingual separator. Rebuilt when
// the found face or the appearance changes, so the notes restyle with the
// window.
func (f *Feature) updateMarkdownOptions(p updatePalette) *markdown.Options {
	th := markdown.DefaultTheme(ui.DarkTheme())
	if !paletteIsDark(p) {
		th = markdown.DefaultTheme(ui.LightTheme())
	}
	th.FontSize = 12
	th.LineHeight = 1.6
	th.Text, th.Muted = p.ink2, p.ink3
	th.Link = p.accent
	th.Strong, th.StrongWeight = p.ink, 600
	th.Code, th.CodeBackground = p.ink, p.ghost
	th.Headings[2] = markdown.HeadingStyle{Size: 0.92, Weight: 600, Color: p.ink3, Top: 0.85, Bottom: 0.4}
	// Headings keep a body-line paragraph box (12pt × 1.6 = 19.2pt) with
	// the heading face only on the run. The default block path sizes the
	// paragraph's line box from the heading size (0.92 × 12pt), which
	// shortened every heading row and shifted the notes after it.
	block := func(d *parser.Document, i int) bool {
		b := d.Block(i)
		if b.Kind != parser.Heading {
			return false
		}
		h := th.Headings[b.Level-1]
		text := parser.PlainText(d.Inlines(i))
		ui.RichText(func() {
			ui.Text(text).Style(
				s.FontSize(th.FontSize*h.Size),
				s.FontWeight(h.Weight),
				s.TextColor(h.Color),
			)
		}).Style(
			s.FontSize(th.FontSize),
			s.LineHeight(th.LineHeight),
			s.FontWeight(h.Weight),
			s.TextColor(h.Color),
		).Role(ui.RoleHeading).Level(b.Level)
		return true
	}
	return &markdown.Options{Theme: th, Block: block, OnLink: func(u string) bool {
		_ = f.seams.OpenExternal(u)
		return true
	}}
}

// paletteIsDark reports whether p is the dark set — the palettes are
// package values, so comparing the window color is exact.
func paletteIsDark(p updatePalette) bool { return p.win == updateDark.win }

// updateAutoRow is the 以后自动下载并安装更新 checkbox: the setting's value,
// unchecked by default, written through applySettings like every
// preference.
func (f *Feature) updateAutoRow(l locales.Messages, pal *ui.Memo[updatePalette]) {
	st := f.ensureUpdateViewState()
	on := st.auto
	row := ui.ToggleBase(on).Key("auto").
		Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Margin(15, 0, 0, 0)).
		Disabled(f.host.SettingsBroken()).Label(l.UpdateAutoInstallRow())
	row.Children(func() {
		ui.Box().Key("box").Style(
			s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center),
			s.Background(func() s.Color {
				if on.Get() {
					return pal.Get().accent
				}
				return pal.Get().boxBg
			}),
			s.BorderWidth(func() float32 {
				if on.Get() {
					return 0
				}
				return 1
			}),
			s.BorderColor(func() s.Color { return pal.Get().boxEdge }),
		).Children(func() {
			ui.Show(func() bool { return on.Get() }, func() {
				ui.Icon(icons.Check16).Key("tick").Style(s.Width(16), s.Height(16), s.TextColor(s.Hex("#FFFFFF")))
			})
		})
		ui.Text(l.UpdateAutoInstallRow()).Style(
			s.FontSize(12),
			s.TextColor(func() s.Color { return pal.Get().ink2 }),
		)
	})
	row.OnChange(func() {
		want := on.Peek()
		if !f.setUpdateAutoInstall(want) {
			on.Set(f.host.Settings().UpdateAutoInstall)
		}
	})
}

// updateFoundButtons is the row 跳过这个版本 · · · 稍后提醒我 [安装更新].
func (f *Feature) updateFoundButtons(l locales.Messages, pal *ui.Memo[updatePalette]) {
	ui.Row().Key("buttons").Style(s.Width(s.Fill), s.Margin(16, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
		ghost := ui.ButtonBase().Key("skip").Style(
			s.Height(28), s.PaddingY(0), s.PaddingX(10), s.Align(s.Center),
			s.Dynamic(func() s.Attr {
				p := pal.Get()
				return s.Hover(s.Background(p.ghost), s.Radius(p.btnRadius))
			}),
		).Label(l.UpdateSkipVersion())
		ghost.Children(func() {
			ui.Text(l.UpdateSkipVersion()).Style(
				s.SingleLine(true), s.FontSize(13), s.FontWeight(500),
				s.TextColor(func() s.Color { return pal.Get().ink2 }),
			)
		})
		ghost.OnClick(func() {
			f.skipUpdateVersion()
		})
		ui.Box().Key("spacer").Style(s.Grow(1))
		f.updateButton("later", l.UpdateLater(), false, pal).OnClick(func() {
			f.remindUpdateLater()
		})
		f.updateButton("install", l.UpdateInstallNow(), true, pal).OnClick(func() {
			f.installFromWindow()
		})
	})
}

// updateButton is one 28pt control: the secondary kind on ctl, the primary
// on accent with white text. The light palette's capsule radius is carried
// in p.btnRadius.
func (f *Feature) updateButton(key, label string, primary bool, pal *ui.Memo[updatePalette]) ui.Element {
	attrs := []s.Attr{
		s.Height(28), s.Align(s.Center),
		s.Radius(func() float32 { return pal.Get().btnRadius }),
		s.PaddingY(0),
		s.PaddingX(func() float32 { return pal.Get().btnPadX }),
	}
	if primary {
		attrs = append(attrs, s.Background(func() s.Color { return pal.Get().accent }))
	} else {
		attrs = append(attrs,
			s.Background(func() s.Color { return pal.Get().ctl }),
			s.Dynamic(func() s.Attr {
				return s.Hover(s.Background(pal.Get().ctlHover))
			}),
		)
	}
	b := ui.ButtonBase().Key("btn-" + key).Style(attrs...).Label(label)
	b.Children(func() {
		textAttrs := []s.Attr{
			s.SingleLine(true), s.FontSize(13),
			s.TextColor(func() s.Color {
				if primary {
					return s.Hex("#FFFFFF")
				}
				return pal.Get().ink
			}),
		}
		if primary {
			textAttrs = append(textAttrs, s.FontWeight(500))
		}
		ui.Text(label).Style(textAttrs...)
	})
	return b
}

// updateSmallBody is the compact face shared by checking, downloading,
// ready, latest and failed: icon left, status + detail + progress +
// actions right.
func (f *Feature) updateSmallBody(l locales.Messages, pal *ui.Memo[updatePalette], st *updateViewState) {
	ui.Row().Key("body").Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(20), s.Padding(0, 22, 0, 22)).Children(func() {
		f.updateIcon(48)
		ui.Column().Key("col").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			f.updateSmallText(l, pal, st)
			ui.Show(func() bool {
				st.rev.Get()
				return f.updateWinStage == updateStageDownloading
			}, func() {
				f.updateProgressBar(pal, st)
			})
			f.updateSmallActions(l, pal, st)
		})
	})
}

// updateSmallText is the status line and, where the face has one, the
// detail line under it.
func (f *Feature) updateSmallText(l locales.Messages, pal *ui.Memo[updatePalette], st *updateViewState) {
	c := ui.Current()
	ui.Dynamic(func() {
		st.rev.Get()
		p := pal.Get()
		var status, detail string
		statusColor := p.ink
		switch f.updateWinStage {
		case updateStageChecking:
			status = l.UpdateCheckingShort()
		case updateStageDownloading:
			status = l.UpdateDownloadingShort()
		case updateStageReady:
			status = l.UpdateReadyShort()
		case updateStageLatest:
			status = l.UpdateUpToDateTitle()
			detail = l.UpdateUpToDateMeta(f.seams.AppVersion(), l10n.ClockIn(c.Locale(), c.Region().Get(), f.updateLastCheck))
		case updateStageFailed:
			status = l.UpdateFailedTitle()
			statusColor = p.danger
			detail = f.updateFailDetail
			if detail == "" {
				detail = l.UpdateFailedDetail()
			}
		}
		ui.Text(status).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(statusColor))
		if detail != "" {
			ui.Text(detail).Style(s.MaxLines(2), s.FontSize(12), s.TextColor(p.ink3), s.Padding(4, 0, 0, 0))
		}
	})
}

// updateProgressBar is the download's track and fill under the status
// line; a negative progress would draw mygo's moving bar, so only the
// known fraction fills.
func (f *Feature) updateProgressBar(pal *ui.Memo[updatePalette], st *updateViewState) {
	ui.Box().Key("track").Style(
		s.Width(s.Fill), s.Height(6), s.Radius(3), s.Margin(12, 0, 0, 0), s.Overflow(s.Clip),
		s.Background(func() s.Color { return pal.Get().track }),
	).Children(func() {
		ui.Show(func() bool { return st.progress.Get() > 0 }, func() {
			ui.Box().Key("fill").Style(
				s.Height(6), s.Radius(3),
				s.Background(func() s.Color { return pal.Get().accent }),
				s.Width(func() s.Length {
					return s.Percent(float32(math.Min(st.progress.Get(), 1) * 100))
				}),
			)
		})
	})
}

// updateSmallActions is the foot row of every compact face: the bytes (or
// nothing) left, buttons right.
func (f *Feature) updateSmallActions(l locales.Messages, pal *ui.Memo[updatePalette], st *updateViewState) {
	ui.Row().Key("foot").Style(s.Width(s.Fill), s.Margin(14, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageDownloading && st.total.Get() > 0
		}, func() {
			ui.Text(func() string {
				return l.UpdateDownloadBytes(l10n.FormatBytes(l, st.bytes.Get()), l10n.FormatBytes(l, st.total.Get()))
			}).Style(
				s.SingleLine(true), s.FontSize(12),
				s.TextColor(func() s.Color { return pal.Get().ink2 }),
			)
		})
		ui.Box().Key("spacer").Style(s.Grow(1))
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageChecking
		}, func() {
			f.updateButton("cancel-check", l.UpdateCancel(), false, pal).OnClick(func() {
				f.cancelUpdateCheck()
			})
		})
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageDownloading
		}, func() {
			f.updateButton("cancel", l.UpdateCancel(), false, pal).OnClick(func() {
				f.cancelUpdateInstall()
			})
		})
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageReady
		}, func() {
			f.updateButton("relaunch", l.UpdateInstallAndRelaunch(), true, pal).OnClick(func() {
				f.seams.RelaunchApp()
			})
		})
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageLatest
		}, func() {
			f.updateButton("ok", l.UpdateOK(), true, pal).OnClick(func() {
				f.closeUpdateWindow()
			})
		})
		ui.Show(func() bool {
			st.rev.Get()
			return f.updateWinStage == updateStageFailed
		}, func() {
			f.updateButton("dismiss", l.UpdateOK(), false, pal).OnClick(func() {
				f.closeUpdateWindow()
			})
			f.updateButton("retry", l.UpdateRetry(), true, pal).OnClick(func() {
				f.checkUpdates(true)
			})
		})
	})
}

// nextRemindUntil is the end of 稍后提醒我's quiet period: a day out, which
// covers exactly one automatic-check round. Pure; unit-tested.
func nextRemindUntil(now time.Time) time.Time { return now.Add(24 * time.Hour) }
