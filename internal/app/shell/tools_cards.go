package shell

// The cards other shell features put on the tool page: the action cards
// (框选文字, 截图 and the file conversions), 便利贴, 白板 and AI 用量. Their
// ids and sizes are the page's catalogue; the shell supplies each card's
// title, glyph, availability, body and file classes, and runs its tap and
// drop by id. The page itself never imports another feature package.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"strings"

	"rakko/internal/aiusage"
	appfileops "rakko/internal/app/fileops"
	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	appusage "rakko/internal/app/usage"
	"rakko/internal/filekind"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/paint"
	"rakko/internal/store"
	"rakko/internal/textfit"
	"rakko/locales"
)

// toolCards are the cards this shell contributes, in catalogue order.
func (a *rakko) toolCards() []apptools.Card {
	cards := []apptools.Card{
		{ID: "ocr", Order: 0, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardOcr() }, Icon: icons.OCR,
			Accepts: cardImagesOnly},
		{ID: "shot", Order: 1, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardShot() }, Icon: icons.Screenshot},
		{ID: "fit1m", Order: 2, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardFit1M() }, Icon: icons.Shrink,
			Accepts: cardImagesOnly},
		{ID: "topdf", Order: 3, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardToPDF() }, Icon: icons.PDF,
			Accepts: cardImagesOnly},
		{ID: "tojpeg", Order: 4, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardToJPEG() }, Icon: icons.Image,
			Accepts: cardImagesOnly},
		{ID: "toword", Order: 5, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardToWord() }, Icon: icons.Doc,
			Accepts: cardImagesOrPDFs},
		{ID: "extract", Order: 6, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardExtract() }, Icon: icons.Unzip,
			Accepts: cardArchivesOnly},
		{ID: "resize", Order: 7, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardResize() }, Icon: icons.Shrink,
			Accepts: cardImagesOnly},
		{ID: "zip", Order: 8, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardZip() }, Icon: icons.Zip,
			Accepts: cardAnyClass},
	}
	if apptray.AirDrop {
		cards = append(cards, apptools.Card{ID: "airdrop", Order: 9, Kind: apptools.CardAction, Span: 1, Rows: 1,
			Title: func(l locales.Messages) string { return l.CardAirDrop() }, Icon: icons.Share,
			Accepts: cardAnyClass})
	}
	return append(cards,
		apptools.Card{ID: "note", Order: 12, Kind: apptools.CardWidget, Span: 1, Rows: 1, VariableSpan: true,
			Title: func(l locales.Messages) string { return l.CardNote() }, Icon: icons.Note,
			Label: func(_ layout.Card) string { return a.noteLabel(l10n.Loc()) }, Body: func(card ui.Element, span int, surf apptools.Surface) {
				a.noteBody(card, span, surf)
			}},
		apptools.Card{ID: "board", Order: 13, Kind: apptools.CardWidget, Span: 1, Rows: 1, VariableSpan: true,
			Title: func(l locales.Messages) string { return l.CardBoard() }, Icon: icons.Board,
			Label: func(_ layout.Card) string { return a.boardLabel(l10n.Loc()) }, Body: func(card ui.Element, span int, surf apptools.Surface) {
				a.boardBody(card, span, surf)
			}},
		apptools.Card{ID: "usage", Order: 14, Kind: apptools.CardWidget, Span: 1, Rows: 1, VariableSpan: true,
			Title: func(l locales.Messages) string { return l.AiUsage() }, Icon: icons.Gauge,
			Label: func(spec layout.Card) string {
				if spec.Cols() > 1 {
					return a.usageCardLeftLabel()
				}
				return a.usageCardLabel()
			},
			Available: func() bool { return a.settings.AIUsage.Enabled },
			Body: func(card ui.Element, span int, surf apptools.Surface) {
				a.toolUsageBody(card, span, surf)
			}},
	)
}

// toolCardProviders is what the shell hands the tool page when it builds
// it: one provider with every card above.
func (a *rakko) toolCardProviders() []apptools.CardProvider {
	return []apptools.CardProvider{shellToolCards{host: a}}
}

type shellToolCards struct{ host *rakko }

func (p shellToolCards) ToolCards() []apptools.Card { return p.host.toolCards() }

// The file classes each action card takes, in the page's vocabulary. They
// are the same rules as the drop zone's (dropactions.go).
var (
	cardImagesOnly   = func(class apptools.DropClass) bool { return class == apptools.DropImages }
	cardImagesOrPDFs = func(class apptools.DropClass) bool {
		return class == apptools.DropImages || class == apptools.DropPDFs
	}
	cardArchivesOnly = func(class apptools.DropClass) bool { return class == apptools.DropArchives }
	cardAnyClass     = func(class apptools.DropClass) bool { return true }
)

// toolCatalog is every card in library order, through the page's own
// catalogue: the shell's cards and the tool widgets' merged.
func (a *rakko) toolCatalog() []apptools.Card {
	return a.toolsPage().Catalog()
}

// toolCardDefFor answers the catalogue entry for id, or nil: a layout file
// can name a card this build does not know.
func (a *rakko) toolCardDefFor(id string) *apptools.Card {
	return a.toolsPage().CardByID(id)
}

// CardTap runs a card's whole-card tap. The page handles its own widgets;
// everything else lands here by id.
func (a *rakko) CardTap(id string) bool { return a.runToolCard(id) }

// CardDrop runs a file release on a card using the panel's frozen drop
// snapshot.
func (a *rakko) CardDrop(id string, data transfer.Data) { a.runToolCardDrop(id, data) }

// toolCardDropAction is the drop zone cell a release on the card runs
// (design: 规则和投放区动作格相同). Images onto 转成 PDF merge into one
// PDF past the first; the other targets map 1:1.
func (a *rakko) toolCardDropAction(id string, paths []string) apptray.DropAction {
	l := a.appLoc()
	def := a.toolCardDefFor(id)
	if def == nil {
		return apptray.ZipAction(l, len(paths))
	}
	switch id {
	case "ocr":
		// 识别文字并复制：不走转换管线，走 isOCRCopy 通道
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: l.DropRecognizeCopy(), Sub: apptray.DropCountTextIn(l, len(paths), apptray.ClassImages), IsOCRCopy: true}
	case "fit1m":
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: l.DropWithin(), Target: apptray.ToFit1M}
	case "tojpeg":
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: l.DropPerFile(), Target: apptray.ToJPEG}
	case "resize":
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: l.DropResizeSub(), Target: apptray.ToMedium}
	case "topdf":
		if len(paths) > 1 {
			return apptray.DropAction{ID: id, Icon: def.Icon, Label: l.DropPdfMerged(), Sub: l.DropPdfMergedSub(), Target: apptray.ToMergedPDF}
		}
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: l.DropPdfPage(), Target: apptray.ToPDF}
	case "toword":
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: l.DropRecognizeSub(), Target: apptray.ToWord}
	case "extract":
		sub := filepath.Base(paths[0])
		if len(paths) > 1 {
			sub = l.DropCountItems(len(paths))
		}
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), Sub: sub, Target: apptray.ToExtract}
	case "airdrop":
		return apptray.DropAction{ID: id, Icon: def.Icon, Label: def.Title(l), IsShare: true}
	default: // zip and any future any-class action
		return apptray.ZipAction(l, len(paths))
	}
}

// runToolCardDrop executes a release on a tools-page card using the panel's
// frozen drop snapshot. Desktop pins receive their own transfer data through
// pinReceive instead.
func (a *rakko) runToolCardDrop(id string, data transfer.Data) {
	def := a.toolCardDefFor(id)
	if def == nil || def.Kind != apptools.CardAction {
		return
	}
	// The card answered the release: clear the drag snapshot so the hot
	// state and subtitles do not linger through the hold grace.
	a.trayFeature().MarkDropConsumed()
	files, class := a.trayFeature().DropFiles(), a.trayFeature().DropClass()
	if len(files) == 0 {
		f, err := data.Files()
		if err != nil || len(f) == 0 {
			return
		}
		files, class = f, apptray.ClassifyPaths(f)
	}
	if !toolAccepts(def, class) {
		return
	}
	a.trayFeature().RunDropAction(a.toolCardDropAction(id, files), data)
}

// toolAccepts maps the shell's drop class onto the card's own rule.
func toolAccepts(def *apptools.Card, class apptray.DropClass) bool {
	if def.Accepts == nil {
		return false
	}
	return def.Accepts(pageDropClass(class))
}

// pageDropClass is the one mapping from the shell's drop-zone class onto
// the page's vocabulary.
func pageDropClass(class apptray.DropClass) apptools.DropClass {
	switch class {
	case apptray.ClassImages:
		return apptools.DropImages
	case apptray.ClassPDFs:
		return apptools.DropPDFs
	case apptray.ClassArchives:
		return apptools.DropArchives
	}
	return apptools.DropMixed
}

// runToolCard runs the card's tap action: an action card converts or
// AirDrops the tray's current selection, the widget cards do their own
// toggle/copy/jump. It reports whether the tap did something — the page
// uses the answer to jiggle a card that had nothing to act on.
func (a *rakko) runToolCard(id string) bool {
	def := a.toolCardDefFor(id)
	if def == nil {
		return false
	}
	if a.clockWidget() != nil && a.clockWidget().Editing() {
		// The first tap outside the editor only closes it; it does not
		// also run this card's action.
		a.clockWidget().EndEdit()
		a.leaveFocusMode()
		return true
	}
	switch def.ID {
	case "ocr":
		a.startScreenOCR() // 开始框选（设计 §5）；面板会先收起
		return true
	case "shot":
		a.startScreenshot()
		return true
	case "awake":
		if a.awakeWidget() == nil {
			return false
		}
		a.toggleAwake()
		return true
	case "note":
		return a.toggleNote()
	case "board":
		return a.toggleBoard()
	case "usage":
		if a.usage != nil {
			a.setTab(pageUsage)
			return true
		}
		return false
	case "timer":
		if a.clockWidget() == nil {
			return false
		}
		a.clockWidget().ToggleTimer(a.clockWidget().Now())
		return true
	case "stopwatch":
		if a.clockWidget() == nil {
			return false
		}
		a.clockWidget().ToggleWatch(a.clockWidget().Now())
		return true
	case "sysmon":
		return a.runSysMonTap(a.sysmonSpanForTap())
	}
	items := a.toolCardTargets(id)
	if len(items) == 0 {
		return false
	}
	if id == "airdrop" {
		paths, _ := apptray.Usable(items)
		if len(paths) == 0 {
			return false
		}
		if err := a.Share(paths, nil); err != nil {
			a.report(err)
		}
		return true
	}
	target := a.toolCardTarget(id, len(items))
	if target < 0 {
		return false
	}
	if a.fileops != nil && a.fileops.Busy() {
		return false // the tap was valid; the one running job is taken
	}
	a.fileopsFeature().Start(items, target)
	return true // consumed: the job runs, or its failure already reported
}

// toolCardTarget is the conversion a tap on the action card starts;
// -1 where the card does not convert.
func (a *rakko) toolCardTarget(id string, n int) appfileops.Target {
	switch id {
	case "fit1m":
		return appfileops.ToFit1M
	case "tojpeg":
		return appfileops.ToJPEG
	case "resize":
		return appfileops.ToMedium
	case "topdf":
		if n > 1 {
			return appfileops.ToMergedPDF
		}
		return appfileops.ToPDF
	case "toword":
		return appfileops.ToWord
	case "extract":
		return appfileops.ToExtract
	case "zip":
		return appfileops.ToZip
	}
	return -1
}

// toolCardTargets is the tray selection an action card applies to,
// filtered to what the card can run on: the same class rules as a file
// drop (convertible images, PDFs, archives, or any on-disk item for zip
// and AirDrop). Nothing fitting means no selection the card could use.
func (a *rakko) toolCardTargets(id string) []store.Item {
	def := a.toolCardDefFor(id)
	if def == nil || def.Kind != apptools.CardAction {
		return nil
	}
	var out []store.Item
	for _, it := range a.selection.Chosen(a.itemsFor(pageTray)) {
		switch id {
		case "ocr", "fit1m", "tojpeg", "resize", "topdf":
			if filekind.Convertible(it) {
				out = append(out, it)
			}
		case "toword":
			if filekind.Convertible(it) || filekind.IsPDF(it) {
				out = append(out, it)
			}
		case "extract":
			if appfileops.IsArchive(it) {
				out = append(out, it)
			}
		default: // zip, airdrop: any file still on disk
			if !it.Missing && (it.Kind == store.KindFile || it.Kind == store.KindImage) {
				out = append(out, it)
			}
		}
	}
	return out
}

// toolUsageBody is the AI 用量 widget (v2 §3). The 1 × 1 card is only the
// least-remaining tool's double ring — the page's quota ring at 64pt,
// centred, no text at all. The 2 × 1 card is the hero share plus the two
// thin rails: weekly green and 5-hour orange. With no quota data the rails
// are bare and the hero says so.
func (a *rakko) toolUsageBody(card ui.Element, span int, surf apptools.Surface) {
	card.Children(func() {
		var five, week, month *aiusage.Window
		var tool aiusage.Tool
		stale, ok := false, false
		if a.usage != nil {
			five, week, month, tool, ok = a.usage.LeastWindow()
			if ok {
				_, stale = a.usage.QuotaShown(tool)
			}
		}
		if span < 2 {
			card.Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				a.toolUsageRing(tool, five, week, month, stale, ok)
			})
			return
		}
		w := cardW(layout.Card{ID: "usage", Span: span}, surf)
		top := a.playerFeature().Cards().Top(card, "usage-top")
		top.Children(func() {
			a.playerFeature().Cards().GlyphLead(card, "usage-lead", icons.Gauge, 18, 18, ink2)
			textfit.FitText(l10n.Loc().AiUsage(), 12, 600, 70).Style(s.TextColor(ink2))
			ui.Box().Style(s.Grow(1))
			hero := l10n.Loc().NoData()
			if heroPct, _, _, have := a.usageWideShares(); have {
				hero = appusage.QuotaPctText(heroPct)
			}
			a.playerFeature().Cards().Hero(card, "usage-hero", hero, 26, 22, w-2*apptools.CardPad-18-7-70-7, ink2, false)
		})
		foot := ui.Column().Key("usage-rails").Style(s.Position(s.Absolute), s.Left(apptools.CardPad), s.Right(apptools.CardPad), s.Bottom(apptools.CardPad), s.Height(apptools.CardCtrlH), s.Justify(s.Center), s.Gap(5))
		foot.Children(func() {
			_, weekPct, fivePct, _ := a.usageWideShares()
			apptools.Rail("usage-week-rail", float32(weekPct)/100, success).Style(s.Width(s.Fill))
			apptools.Rail("usage-five-rail", float32(fivePct)/100, warning).Style(s.Width(s.Fill))
		})

	})
}

// toolUsageRingSize is the 1 × 1 card's ring diameter: the page's 64pt
// quota ring, which leaves 10pt above and below in the 84pt cell.
const toolUsageRingSize = 64

// toolUsageRing draws the 1 × 1 card's rings (28 / 20pt radii, 5pt
// stroke, white even-pace tick): weekly outside, 5-hour inside; a
// three-cycle plan adds the month ring. mark puts the selected tool's own
// mark in the middle; without it — and whenever there is no quota data —
// the gauge does. A stale fetch dims the arcs as the quota card does.
func (a *rakko) toolUsageRing(tool aiusage.Tool, five, week, month *aiusage.Window, stale, mark bool) {
	const outer, inner, lw, gauge = float32(28), float32(20), float32(5), float32(20)
	e := ui.Box().Key("tc-ring").Style(s.Width(toolUsageRingSize), s.Height(toolUsageRingSize), s.Align(s.Center), s.Justify(s.Center))
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if a.usage == nil {
			paint.RingTrack(p, cx, cy, outer, lw)
			paint.RingTrack(p, cx, cy, inner, lw)
			return
		}
		if month != nil {
			// The quota card's three-cycle rings at this card's 64pt.
			a.usage.DrawWindowRing(p, r, 29.5, 3.6, month, appusage.MonthlyColor, stale, true)
			a.usage.DrawWindowRing(p, r, 23.5, 3.6, week, appusage.WeeklyColor, stale, true)
			a.usage.DrawWindowRing(p, r, 17.5, 3.6, five, appusage.FiveColor, stale, true)
			return
		}
		outerCol, innerCol := appusage.WeeklyColor, appusage.FiveColor
		if week != nil {
			outerCol = appusage.WindowColor(*week)
		}
		if five != nil {
			innerCol = appusage.WindowColor(*five)
		}
		a.usage.DrawWindowRing(p, r, outer, lw, week, outerCol, stale, true)
		a.usage.DrawWindowRing(p, r, inner, lw, five, innerCol, stale, true)
	})
	e.Children(func() {
		if !mark {
			ui.Icon(icons.Gauge).Style(s.Width(gauge), s.Height(gauge), s.TextColor(ink3))
			return
		}
		logo, col, box := appusage.ToolLogo(tool)
		// TODO(mygo 1.0): .Size(box) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(col) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(logo).Style(s.Width(box), s.Height(box), s.TextColor(col))
	})
}

func (a *rakko) usageCardLabelWith(l locales.Messages, fmtWin func(aiusage.Window) string) string {
	if a.usage == nil {
		return l.AiUsage() + " · " + l.NoData()
	}
	five, week, month, tool, ok := a.usage.LeastWindow()
	if !ok {
		return l.AiUsage() + " · " + l.NoData()
	}
	parts := []string{appusage.ToolName(tool)}
	if five != nil {
		parts = append(parts, l.UsageWindowFive()+" "+fmtWin(*five))
	}
	if week != nil {
		parts = append(parts, l.UsageWindowWeekly()+" "+fmtWin(*week))
	}
	if month != nil {
		parts = append(parts, l.UsageMonthLabel()+" "+fmtWin(*month))
	}
	return strings.Join(parts, " · ")
}

// usageCardLabel is the AI 用量 card's accessible name and hover tip: the
// least-remaining tool, then each window's shown share — used, or left
// when the setting asks — or 暂无数据 before any quota answer.
func (a *rakko) usageCardLabel() string {
	l := l10n.Loc()
	return a.usageCardLabelWith(l, func(w aiusage.Window) string {
		return a.usage.ShownShort(l, w)
	})
}

// usageWideShares are the 2 × 1 card's values: the tightest window's
// remaining share (month included on a three-cycle plan) for the hero, and
// the weekly and 5-hour remaining shares for the two rails. They ignore
// the usage page's used/left setting by design (v2 §3).
func (a *rakko) usageWideShares() (hero, week, five float64, ok bool) {
	if a.usage == nil {
		return 0, 0, 0, false
	}
	f, w, m, _, have := a.usage.LeastWindow()
	if !have {
		return 0, 0, 0, false
	}
	hero = 100
	if f != nil {
		five = a.usage.WindowLeft(*f)
		hero = min(hero, five)
	}
	if w != nil {
		week = a.usage.WindowLeft(*w)
		hero = min(hero, week)
	}
	if m != nil {
		hero = min(hero, a.usage.WindowLeft(*m))
	}
	if f == nil && w == nil && m == nil {
		return 0, 0, 0, false
	}
	return hero, week, five, true
}

// usageCardLeftLabel is the accessible name of the 2 × 1 card: its visible
// value and rails are the remaining share regardless of the usage page's
// used/left setting, so the name says 剩余 too.
func (a *rakko) usageCardLeftLabel() string {
	l := l10n.Loc()
	return a.usageCardLabelWith(l, func(w aiusage.Window) string {
		return l.UsageShownLeft(appusage.QuotaPctText(a.usage.WindowLeft(w)))
	})
}
