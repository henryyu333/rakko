package usage

// The approval card: three layers — the agent's own sentence, the risks
// that were matched, and the raw command, file list or URL one click away.
// The card owns the notch, never the keyboard: its only shortcut is ⌘↩.

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/textfit"
	"rakko/locales"
)

const (
	approvalCardW     = 360
	approvalPadX      = 16
	approvalPadBot    = 12
	approvalGap       = 6
	approvalRow1H     = 18
	approvalLineH     = 18
	approvalRiskH     = 20
	approvalCmdH      = 28
	approvalBtnH      = 32
	approvalBtnR      = 8
	approvalDetailMax = 118
	approvalMono      = "SF Mono, Menlo, monospace"
)

// The warning and danger text tones from the design; the shell's own
// warning colour is the fill.
var (
	approvalWarnText   = s.Hex("#FFB340")
	approvalDangerText = s.Hex("#FF6961")
	approvalHoldBase   = s.Hex("#B96F00")
	approvalHoldFill   = s.Hex("#FFC561")
	approvalHoldInk    = s.Hex("#140D02")
)

var (
	approvalChevSym   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 12 12" xmlns="http://www.w3.org/2000/svg"><path d="M3 4.5 6 7.5l3-3" stroke="currentColor" stroke-width="1.4" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	approvalCheckSym  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 14 14" xmlns="http://www.w3.org/2000/svg"><path d="M2.6 7.4 5.6 10.4 11.4 4.2" stroke="currentColor" stroke-width="1.9" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	approvalCrossSym  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 14 14" xmlns="http://www.w3.org/2000/svg"><path d="M3.6 3.6l6.8 6.8M10.4 3.6l-6.8 6.8" stroke="currentColor" stroke-width="1.9" fill="none" stroke-linecap="round"/></svg>`))
	approvalClockSym  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 14 14" xmlns="http://www.w3.org/2000/svg"><circle cx="7" cy="7" r="5.2" stroke="currentColor" stroke-width="1.3" fill="none"/><path d="M7 4.3V7l1.9 1.2" stroke="currentColor" stroke-width="1.3" fill="none" stroke-linecap="round"/></svg>`))
	approvalReturnSym = ui.MustParseSVG([]byte(`<svg viewBox="0 0 14 14" xmlns="http://www.w3.org/2000/svg"><path d="M5 3.2 2.2 7 5 10.8M9 3.2 11.8 7 9 10.8" stroke="currentColor" stroke-width="1.3" fill="none" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
)

func (ap *ApprovalCard) ensureViewSignals() {
	if ap.viewRev == nil {
		ap.viewRev = ui.NewSignal(0)
	}
	if ap.reasonSig == nil {
		ap.reasonSig = ui.NewSignal(ap.reason)
	}
	if ap.scroll == nil {
		ap.scroll = ui.NewScrollState()
	}
}

func (ap *ApprovalCard) bumpView() {
	ap.ensureViewSignals()
	ap.viewRev.Set(ap.viewRev.Peek() + 1)
}

func (ap *ApprovalCard) liveView() int {
	if ap.viewRev == nil {
		return 0
	}
	return ap.viewRev.Get()
}

func (ap *ApprovalCard) reasonInput() *ui.Signal[string] {
	ap.ensureViewSignals()
	return ap.reasonSig
}

func (ap *ApprovalCard) scrollState() *ui.ScrollState {
	ap.ensureViewSignals()
	return ap.scroll
}

// startHoldTicker advances the deliberate hold while the risky allow
// button is pressed. The button's own Draw repaints the fill through
// RepaintNext; rebuilding the card here would replace the pressed button
// and drop its release, so a cancelled hold would still complete.
func (ap *ApprovalCard) startHoldTicker() {
	if ap.holdTicking || ap.state != approvalHolding {
		return
	}
	ctx := ui.Current()
	if ctx == nil {
		return
	}
	ap.holdTicking = true
	clockNow := ctx.Now
	var tick func()
	tick = func() {
		if ap.state != approvalHolding {
			ap.holdTicking = false
			return
		}
		if ap.owner.approvalFeature().holdTick(ap, clockNow()) {
			ap.holdTicking = false
			return
		}
		ap.repaintAllowButton()
		ctx.After(16*time.Millisecond, tick)
	}
	ctx.After(16*time.Millisecond, tick)
}

// repaintAllowButton marks the mounted risky-allow button for redraw without
// remounting it, which would drop its pointer release.
func (ap *ApprovalCard) repaintAllowButton() {
	if ap.allowBtn.Valid() {
		ap.allowBtn.Repaint()
	}
}

// Size is the shell a card needs: the notch band plus the body, or the
// island's floating box.
func (ap *ApprovalCard) Size() (w, h float32) {
	baseW, _ := ap.owner.host.AnchorSize()
	// The 380 pt cap keeps the card from growing beyond the design, but a
	// notch wider than that still needs its own width.
	w = min(max(approvalCardW, baseW+60), max(ap.owner.host.MaxCardWidth(), baseW))
	body := ap.bodyHeight(w)
	if ap.owner.host.Island() {
		// The island has no notch band: 6 pt above the body, whose own
		// bottom padding is the card's lower inset.
		return w, body + 6
	}
	return w, float32(max(32, ap.owner.host.NotchHeight())) + body
}

// bodyHeight is the content under the notch band. It is computed from the
// same constants the layout uses, so the buttons never fall out of the
// shell; the sentence's height comes from both languages, because the shell
// is sized before the locale is known.
func (ap *ApprovalCard) bodyHeight(w float32) float32 {
	textW := w - 2*approvalPadX - 27
	lines := max(
		approvalSentenceLines(ap.analysis.Sentence(locales.In("zh-Hans")), textW),
		approvalSentenceLines(ap.analysis.Sentence(locales.In("en")), textW),
	)
	body := float32(approvalRow1H+approvalGap) + float32(lines*approvalLineH+approvalGap)
	if rows := ap.riskRows(w); rows > 0 {
		body += float32(rows*approvalRiskH+(rows-1)*4) + approvalGap
	}
	body += ap.detailHeight() + approvalGap
	if ap.state == approvalDenying {
		body += approvalBtnH + approvalGap + approvalBtnH
	} else {
		body += approvalBtnH
	}
	body += approvalPadBot
	return body
}

// riskRows is how many chip lines the risks take. Both languages are
// measured, because the shell is sized before the locale is known.
func (ap *ApprovalCard) riskRows(w float32) int {
	if len(ap.analysis.Risks) == 0 {
		return 0
	}
	avail := w - 2*approvalPadX
	count := func(l locales.Messages) int {
		rows, used := 1, float32(0)
		for _, r := range ap.analysis.Risks {
			label := r.Label(l)
			cw := float32(16) + textfit.Width(label, 11, 6.2) // 8 pt padding per side
			if used > 0 && used+4+cw > avail {
				rows++
				used = 0
			}
			if used > 0 {
				used += 4
			}
			used += cw
		}
		return rows
	}
	return max(count(locales.In("zh-Hans")), count(locales.In("en")))
}

// approvalSentenceLines estimates the wrapped line count at 13 pt, capped
// at the card's two lines.
func approvalSentenceLines(text string, width float32) int {
	return min(textfit.Lines(text, width, 13, 7.2), 2)
}

// detailHeight is the collapsed one-line box or the expanded panel.
func (ap *ApprovalCard) detailHeight() float32 {
	if !ap.expanded || !ap.state.active() {
		return approvalCmdH
	}
	switch ap.analysis.Detail.Kind {
	case agentnotify.DetailFiles:
		h := float32(12 + len(ap.analysis.Detail.Files)*18)
		if ap.analysis.Detail.More > 0 {
			h += 16
		}
		return min(h, approvalDetailMax)
	default:
		return 112
	}
}

// Draw draws the request at the shell's final size.
func (ap *ApprovalCard) Draw(shellW, shellH, k float32) ui.Element {
	ctx := ui.Current()
	ap.ensureViewSignals()
	clockNow := ctx.Now
	l := l10n.Loc()
	top, padBot := float32(max(32, ap.owner.host.NotchHeight())), float32(approvalPadBot)
	if ap.owner.host.Island() {
		top, padBot = 6, 0
	}
	card := ui.Column().Key("approval-card").Style(s.Width(shellW), s.Height(shellH), s.Padding(top, approvalPadX, padBot, approvalPadX), s.Gap(approvalGap), s.Overflow(s.Clip), s.Opacity(min(max(k*k, 0), 1))).Label(func() string {
		_ = ap.liveView()
		return ap.StatusLine(l)
	})
	// The age and the armed window are time-driven: tick once a second while
	// the card can still take a decision.
	if ap.state.active() {
		stopped := false
		var cancel func()
		var tick func()
		tick = func() {
			if stopped || !ap.state.active() {
				return
			}
			if ap.state == approvalArmed && clockNow().After(ap.armedUntil) {
				ap.state = approvalShown
			}
			// While the risky allow button is held, rebuilding the card
			// would drop the pointer's release event.
			if ap.state != approvalHolding {
				ap.bumpView()
			}
			cancel = ctx.After(time.Second, tick)
		}
		cancel = ctx.After(time.Second, tick)
		ui.OnCleanup(func() {
			stopped = true
			if cancel != nil {
				cancel()
			}
		})
	}
	card.Children(func() {
		ui.Dynamic(func() {
			_ = ap.liveView()
			if ap.owner != nil {
				_ = ap.owner.liveView()
			}
			now := clockNow()
			ap.row1(now)
			ap.sentence()
			if len(ap.analysis.Risks) > 0 {
				ap.risks()
			}
			ap.detail()
			ap.tail(now)
		})
	})
	return card
}

// StatusLine is the card's one spoken sentence.
func (ap *ApprovalCard) StatusLine(l locales.Messages) string {
	return approvalStatusLine(l, ap, time.Now())
}

// approvalResultLabel is the spoken result state, when the card has one.
func approvalResultLabel(l locales.Messages, state approvalState) (string, bool) {
	switch state {
	case approvalAllowed:
		return l.LiveApprovalAllowed(), true
	case approvalDenied:
		return l.LiveApprovalDenied(), true
	case approvalExpired:
		return l.LiveApprovalExpired(), true
	case approvalTerminal:
		return l.LiveApprovalTerminalDone(), true
	}
	return "", false
}

// approvalAgeColor warns once the request has waited 30 seconds.
func approvalAgeColor(age int) s.Color {
	if age >= 30 {
		return approvalWarnText
	}
	return ink3
}

// approvalStatusLine is the card's one spoken sentence.
func approvalStatusLine(l locales.Messages, ap *ApprovalCard, now time.Time) string {
	if label, ok := approvalResultLabel(l, ap.state); ok {
		return l.LiveStatusAgentAsk(ap.ask.Tool.Name(), label)
	}
	what := ap.analysis.Sentence(l)
	for _, r := range ap.analysis.Risks {
		what += " · " + r.Label(l)
	}
	age := int(now.Sub(ap.at).Seconds())
	return l.LiveStatusAgentAsk(ap.ask.Tool.Name(), what) + " · " + l.LiveApprovalAge(age)
}

func (ap *ApprovalCard) row1(now time.Time) {
	l := l10n.Loc()
	age := int(now.Sub(ap.at).Seconds())
	ageColor := approvalAgeColor(age)
	row := ui.Row().Key("approval-row1").Style(s.Width(s.Fill), s.Height(approvalRow1H), s.Gap(6), s.Align(s.Center))
	row.Children(func() {
		logo, tint, mark := AgentLogo(ap.ask.Tool)
		icons.Mark(logo, tint, mark)
		ui.Text(ap.ask.Tool.Name()).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(ink), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		ui.Box().Key("approval-dot").Style(s.Width(3), s.Height(3), s.Radius(1.5), s.Background(ink3))
		ui.Text(approvalProject(ap.ask.Cwd)).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(400), s.TextColor(ink3), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
		if n := ap.owner.approvalFeature().queueCount(ap.id); n > 0 {
			badge := ui.Box().Key("approval-queue").Style(s.Height(17), s.MinWidth(17), s.Radius(9), s.Padding(0, 5), s.Align(s.Center), s.Justify(s.Center), s.Background(fill2))
			badge.Children(func() {
				ui.Text("+"+strconv.Itoa(n)).Style(s.SingleLine(true), s.FontSize(10), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(ink2))
			})
		}
		ui.Box().Style(s.Grow(1))
		ui.Text(l.LiveApprovalAge(age)).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), s.FontFeatures("tnum"), s.TextColor(ageColor))
	})
}

func (ap *ApprovalCard) sentence() {
	l := l10n.Loc()
	ui.Text(ap.analysis.Sentence(l)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(ink2), s.MaxLines(2), s.FixedLineHeight(approvalLineH), s.Margin(0, 0, 0, 27), s.Shrink(1), s.MinWidth(0))
}

func (ap *ApprovalCard) risks() {
	l := l10n.Loc()
	row := ui.Row().Key("approval-risks").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center))
	row.Children(func() {
		for _, r := range ap.analysis.Risks {
			bg, fg := s.RGBA(255, 159, 10, 0.16), approvalWarnText
			if r.Danger {
				bg, fg = s.RGBA(255, 69, 58, 0.17), approvalDangerText
			}
			chip := ui.Box().Key("approval-risk-"+strconv.Itoa(int(r.Kind))).Style(s.Height(approvalRiskH), s.Radius(6), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.Center), s.Background(bg))
			chip.Children(func() {
				ui.Text(r.Label(l)).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(600), s.TextColor(fg))
			})
		}
	})
}

// detail is the collapsed one-line block or the expanded raw data.
// Clicking it never decides anything.
func (ap *ApprovalCard) detail() {
	l := l10n.Loc()
	h := ap.detailHeight()
	bg := fill1
	if len(ap.analysis.Risks) > 0 {
		bg = s.RGBA(255, 159, 10, 0.07)
	}
	box := ui.Box().Key("approval-detail").Style(s.Width(s.Fill), s.Height(h), s.Radius(7), s.Padding(6, 8), s.Background(bg), s.Overflow(s.Clip)).Label(approvalDetailLabel(ap))
	if ap.state.active() {
		box.OnClick(func() {
			ap.expanded = !ap.expanded
			ap.bumpView()
			ap.owner.host.Invalidate()
		})
	}
	if !ap.expanded || !ap.state.active() {
		box.Children(func() {
			row := ui.Row().Key("approval-detail-one").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
			row.Children(func() {
				ui.Text(approvalCollapsed(l, ap)).Style(s.Font(approvalMono), s.FontSize(12), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				ui.Icon(approvalChevSym).Style(s.Width(12), s.Height(12), s.TextColor(ink3))
			})
		})
		return
	}
	box.Children(func() {
		row := ui.Row().Key("approval-detail-expanded").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start))
		row.Children(func() {
			scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(h-12))
			scroll.TrackScroll(ap.scrollState()).Children(func() {
				switch ap.analysis.Detail.Kind {
				case agentnotify.DetailFiles:
					ap.files()
				case agentnotify.DetailURL:
					ui.Text(ap.analysis.Detail.URL).Style(s.Font(approvalMono), s.FontSize(12), s.TextColor(ink))
				default:
					ui.Text(ap.analysis.Detail.Command).Style(s.Font(approvalMono), s.FontSize(12), s.FixedLineHeight(16), s.TextColor(ink))
				}
			})
			ui.Icon(approvalChevSym).Style(s.Width(12), s.Height(12), s.TextColor(ink3), s.Rotate(180))
		})
	})
}

// approvalCollapsed is the one-line summary of the raw detail.
func approvalCollapsed(l locales.Messages, ap *ApprovalCard) string {
	switch ap.analysis.Detail.Kind {
	case agentnotify.DetailFiles:
		n := len(ap.analysis.Detail.Files) + ap.analysis.Detail.More
		if n == 1 {
			return ap.analysis.Detail.Files[0].Path
		}
		return l.LiveFiles(n)
	case agentnotify.DetailURL:
		return ap.analysis.Detail.URL
	default:
		return ap.analysis.Detail.Command
	}
}

func (ap *ApprovalCard) files() {
	l := l10n.Loc()
	column := ui.Column().Key("approval-files").Style(s.Width(s.Fill), s.Gap(3))
	column.Children(func() {
		for _, f := range ap.analysis.Detail.Files {
			row := ui.Row().Key("approval-file-"+f.Path).Style(s.Width(s.Fill), s.Align(s.Baseline), s.Gap(8))
			row.Children(func() {
				ui.Text(f.Path).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(ink), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				ui.Box().Style(s.Grow(1))
				if f.CountsKnown {
					if f.Add > 0 {
						ui.Text("+"+strconv.Itoa(f.Add)).Style(s.SingleLine(true), s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(success))
					}
					if f.Del > 0 {
						ui.Text("−"+strconv.Itoa(f.Del)).Style(s.SingleLine(true), s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(approvalDangerText))
					}
				}
			})
		}
		if ap.analysis.Detail.More > 0 {
			ui.Text(l.LiveApprovalMore(ap.analysis.Detail.More)).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink3))
		}
	})
}

// tail is the buttons, the deny input or the result line.
func (ap *ApprovalCard) tail(now time.Time) {
	_ = now
	l := l10n.Loc()
	f := ap.owner.approvalFeature()
	switch ap.state {
	case approvalAllowed, approvalDenied, approvalExpired, approvalTerminal:
		ap.result()
		return
	}
	if ap.state == approvalDenying {
		column := ui.Column().Key("approval-deny").Style(s.Width(s.Fill), s.Gap(approvalGap))
		column.Children(func() {
			sig := ap.reasonInput()
			in := ui.TextInput(sig)
			in.Placeholder(l.LiveApprovalReason())
			in.OnChange(func() {
				ap.reason = sig.Peek()
			})
			in.Style(s.Width(s.Fill), s.Height(approvalBtnH), s.FontSize(13), s.Padding(0, 10), s.Radius(approvalBtnR), s.Background(fill1), s.CaretColor(accent)).AutoFocus()
			row := ui.Row().Key("approval-deny-row").Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End))
			row.Children(func() {
				approvalTextButton("approval-cancel", l.LiveApprovalCancel(), ink2).OnClick(func() {
					ap.state = approvalShown
					ap.bumpView()
					ap.owner.host.LeaveFocusMode()
					ap.owner.host.Invalidate()
				})
				approvalFillButton("approval-deny-ok", l.LiveApprovalDeny(), fill2, ink, 500).OnClick(func() {
					f.decide(ap.id, agentnotify.DecisionDeny, sig.Peek())
				})
			})
		})
		return
	}
	row := ui.Row().Key("approval-actions").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
	row.Children(func() {
		approvalFillButton("approval-deny", l.LiveApprovalDeny(), fill2, ink, 500).OnClick(func() {
			ap.state = approvalDenying
			ap.bumpView()
			// Only the reason field takes the keyboard; the card itself
			// never does. The hand-back happens on cancel or on the answer.
			ap.owner.host.TakeKeyboard()
			ap.owner.host.Invalidate()
		})
		term := ui.Box().Key("approval-terminal").Style(s.Height(approvalBtnH), s.Radius(approvalBtnR), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.Center)).Role(ui.RoleButton).Label(l.LiveApprovalTerminal())
		term.Children(func() {
			ui.Text(l.LiveApprovalTerminal()).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(ink2))
		})
		term.OnClick(func() {
			f.decide(ap.id, agentnotify.DecisionPass, "")
		})
		ui.Box().Style(s.Grow(1))
		ap.allow(now)
	})
}

// allow draws the one button whose meaning depends on risk: a plain click,
// a 600 ms hold, or the keyboard's second press.
func (ap *ApprovalCard) allow(now time.Time) {
	ctx := ui.Current()
	clockNow := ctx.Now
	l := l10n.Loc()
	f := ap.owner.approvalFeature()
	risky := len(ap.analysis.Risks) > 0
	label := l.LiveApprovalAllow()
	base := accent
	fg := s.RGB(255, 255, 255)
	if risky {
		label = l.LiveApprovalHold()
		base = warning
		fg = approvalHoldInk
	}
	if ap.state == approvalArmed {
		label = l10n.OSText(l.LiveApprovalAgain(), l.LiveApprovalAgainWin())
	}
	if ap.state == approvalHolding {
		base = approvalHoldBase
	}
	btn := ui.Box().Key("approval-allow").Style(s.Height(approvalBtnH), s.MinWidth(92), s.Radius(approvalBtnR), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center)).Role(ui.RoleButton).Label(label)
	ap.allowBtn = btn
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		holdBase := base
		if ap.state == approvalHolding {
			holdBase = approvalHoldBase
		}
		p.FillPath(paint.RoundPath(r.X, r.Y, r.W, r.H, approvalBtnR), holdBase)
		progress := ap.holdProgress(clockNow())
		if progress > 0 {
			p.FillPath(paint.RoundPath(r.X, r.Y, r.W*progress, r.H, approvalBtnR), approvalHoldFill)
		}
		if ap.state == approvalHolding {
			p.RepaintNext()
		}
	})
	btn.Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(fg))
	})
	if risky {
		btn.OnPress(func(down bool) {
			if down {
				if ap.state == approvalShown || ap.state == approvalArmed {
					ap.BeginHold(clockNow())
					ap.repaintAllowButton()
					ap.startHoldTicker()
				}
				return
			}
			if ap.state == approvalHolding {
				ap.holdRelease()
				ap.owner.host.Invalidate()
			}
		})
		return
	}
	btn.OnClick(func() {
		f.decide(ap.id, agentnotify.DecisionAllow, "")
	})
}

func (ap *ApprovalCard) result() {
	l := l10n.Loc()
	label := l.LiveApprovalAllowed()
	color := success
	var icon *ui.SVG
	switch ap.state {
	case approvalDenied:
		label, color, icon = l.LiveApprovalDenied(), approvalDangerText, approvalCrossSym
	case approvalExpired:
		label, color, icon = l.LiveApprovalExpired(), ink2, approvalClockSym
	case approvalTerminal:
		label, color, icon = l.LiveApprovalTerminalDone(), ink2, approvalReturnSym
	default:
		icon = approvalCheckSym
	}
	row := ui.Row().Key("approval-result").Style(s.Width(s.Fill), s.Height(approvalBtnH), s.Justify(s.Center), s.Align(s.Center), s.Gap(6)).Label(label)
	row.Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(color))
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.TextColor(color))
	})
}

// approvalFillButton is a 32 pt button with a background.
func approvalFillButton(key, text string, bg, fg s.Color, weight int) ui.Element {
	btn := ui.Box().Key(key).Style(s.Height(approvalBtnH), s.Radius(approvalBtnR), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center), s.Background(bg)).Role(ui.RoleButton).Label(text)
	btn.Children(func() {
		ui.Text(text).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(fg))
	})
	return btn
}

// approvalTextButton is the quiet action: no fill until hovered.
func approvalTextButton(key, text string, fg s.Color) ui.Element {
	btn := ui.Box().Key(key).Style(s.Height(approvalBtnH), s.Radius(approvalBtnR), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.Center)).Role(ui.RoleButton).Label(text)
	btn.Children(func() {
		ui.Text(text).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(500), s.TextColor(fg))
	})
	return btn
}

// approvalDetailLabel is what assistive technology reads for the raw block.
func approvalDetailLabel(ap *ApprovalCard) string {
	switch ap.analysis.Detail.Kind {
	case agentnotify.DetailFiles:
		return strings.Join(fileNames(ap.analysis.Detail.Files), ", ")
	case agentnotify.DetailURL:
		return ap.analysis.Detail.URL
	default:
		return ap.analysis.Detail.Command
	}
}

func fileNames(files []agentnotify.FileChange) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = filepath.Base(f.Path)
	}
	return out
}
