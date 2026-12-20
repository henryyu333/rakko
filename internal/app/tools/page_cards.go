package tools

// The tool cards' drawing and the catalogue's local half: the fill1 shell,
// the action-card glyph-and-name form, the widget cards this feature owns,
// the file-drop hot state, and the size choices. Cards other features put
// on the page arrive as CardProviders and draw their own bodies; their tap
// and drop go back to the shell by id. The persisted arrangement lives in
// internal/layout (layout.json); card ids are stable because it stores them.

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/textfit"
	"rakko/locales"
)

// Card glyphs the page itself owns; action cards bring their own.
var (
	ToolsNavSymbol = symbol(`<rect x="3.5" y="8" width="17" height="11.5" rx="2"/><path d="M9 8V6.5A1.5 1.5 0 0 1 10.5 5h3A1.5 1.5 0 0 1 15 6.5V8M3.5 13h17"/><path d="M10.5 12v2.5h3V12"/>`)
	plusSymbol     = icons.Plus
	pencilSymbol   = icons.Pencil
	// minusSymbol is the edit-mode ⊖ badge.
	minusSymbol = icons.Minus
)

// localCards is the catalogue half the tool feature owns: the widgets whose
// state and drawing live in this package. Their orders leave the action
// cards' and the providers' slots between them.
func (p *Page) localCards() []Card {
	music := func(l locales.Messages) string { return l.Music() }
	awake := func(l locales.Messages) string { return l.KeepAwake() }
	timer := func(l locales.Messages) string { return l.CardTimer() }
	stopwatch := func(l locales.Messages) string { return l.CardStopwatch() }
	sysmon := func(l locales.Messages) string { return l.CardSysMon() }
	return []Card{
		{ID: "playing", Order: 10, Kind: CardWidget, Span: 2, Rows: 2, Title: music, Icon: MusicSymbol,
			Available: func() bool { return p.host.Settings().LiveActivities.NowPlaying }},
		{ID: "awake", Order: 11, Kind: CardWidget, Span: 1, Rows: 1, VariableSpan: true, Title: awake, Icon: icons.Cup},
		{ID: "timer", Order: 15, Kind: CardWidget, Span: 2, Rows: 1, VariableSpan: true, Title: timer, Icon: TimerGlyph},
		{ID: "stopwatch", Order: 16, Kind: CardWidget, Span: 1, Rows: 1, VariableSpan: true, Title: stopwatch, Icon: WatchGlyph},
		{ID: "sysmon", Order: 17, Kind: CardWidget, Span: 2, Rows: 1, VariableSpan: true, Title: sysmon, Icon: SysMonSymbol},
	}
}

// cardPaint is the transient picture a card draws for the page: files it
// accepts hovering it, and its own conversion running.
type cardPaint struct {
	hot   bool
	count int
	busy  bool
}

// Card draws one card: the fill1 14-radius shell with the card's content
// for its surface, the hot treatment while dragged files it accepts hover
// it, and its own drop target so a release on it runs the card's action.
// The root identity is stable; the interior follows tick/editSig so a
// captured card press survives widget repaints and the edit-mode switch.
func (p *Page) Card(spec layout.Card, surf Surface, keySfx ...string) ui.Element {
	p.ensureSignals()
	def := p.card(spec.ID)
	titleOf := func(editing bool) string {
		l := l10n.Loc()
		title := spec.ID
		if def != nil {
			title = def.Title(l)
		}
		if def != nil && def.Label != nil {
			title = def.Label(spec)
		}
		if def != nil && def.ID == "awake" && p.f.awake != nil {
			title += " · " + p.f.awake.Hero(time.Now(), l)
		}
		if def != nil && def.ID == "timer" && p.f.clock != nil {
			title = p.f.clock.TimerCardTitle(l)
		}
		if def != nil && def.ID == "stopwatch" && p.f.clock != nil {
			title = p.f.clock.WatchCardTitle(l)
		}
		if def != nil && def.ID == "sysmon" {
			title = p.f.sysmon.CardTitle(l)
		}
		if surf != SurfaceDesktop && def != nil && !editing {
			n, class, live := p.host.DropSnapshot()
			if n > 0 && surfaceDragPaint(surf, live) && def.Accepts != nil && def.Accepts(class) {
				title += " · " + DropCountText(l, n, class)
			}
		}
		return title
	}
	key := "tc-" + spec.ID
	if len(keySfx) > 0 {
		key = "tc-" + keySfx[0] + "-" + spec.ID
	}
	hovered := ui.NewSignal(false)
	rootAttrs := []s.Attr{s.Radius(14), s.MinWidth(0), s.MinHeight(0), s.Origin(0.5, 0.5)}
	if surf != SurfaceDesktop {
		rootAttrs = append(rootAttrs, s.Pressed(s.Scale(0.97)))
	}
	card := ui.Column().Key(key).Style(rootAttrs...).Label(func() string {
		p.liveTick()
		return titleOf(p.liveEditing() && surf == SurfacePanel)
	})
	card.OnHover(func(in bool) { hovered.Set(in) })
	if def == nil {
		card.Style(s.Background(fill1), s.Opacity(func() float32 {
			p.liveTick()
			if surf != SurfaceDesktop {
				if d := p.Press; d != nil && d.ID == spec.ID && d.Dragging && !d.Fresh {
					return 0
				}
			}
			return 1
		}))
		return card
	}
	if surf != SurfaceDesktop {
		card.Tooltip(func() string {
			p.liveTick()
			return titleOf(p.liveEditing() && surf == SurfacePanel)
		})
	}
	// Dragged files hover: action cards that take this class get the accent
	// treatment; the rest dim to 38% (design §1). Only a live drag dims,
	// and widgets never dim — they take no files and stay as they are.
	dimmed := func() bool {
		p.liveTick()
		if surf == SurfaceDesktop {
			return false
		}
		n, class, live := p.host.DropSnapshot()
		if n <= 0 || !surfaceDragPaint(surf, live) {
			return false
		}
		busy := def.Kind == CardAction && p.host.ToolCardBusy(def.ID)
		return cardDimmed(def, class) && !busy
	}
	card.Style(s.Background(func() s.Color {
		p.liveTick()
		_ = hovered.Get()
		if surf != SurfaceDesktop {
			n, class, live := p.host.DropSnapshot()
			if n > 0 && surfaceDragPaint(surf, live) && def.Accepts != nil && def.Accepts(class) {
				return accent.Alpha(0.16)
			}
		}
		if surf != SurfaceDesktop && hovered.Get() {
			return CardHover
		}
		return fill1
	}))
	// One opacity binding: hiding the card a drag lifted takes priority over
	// the 38% dim of cards that cannot take the dragged class, while a busy
	// action card stays at full strength.
	card.Style(s.Opacity(func() float32 {
		p.liveTick()
		if surf == SurfaceDesktop {
			return 1
		}
		if d := p.Press; d != nil && d.ID == def.ID && d.Dragging && !d.Fresh {
			return 0
		}
		if dimmed() {
			return 0.38
		}
		return 1
	}))
	card.Disabled(dimmed)
	if surf != SurfaceDesktop {
		card.OnDataDrop(p.host.DropOptions(), func(drop transfer.Drop) {
			n, class, live := p.host.DropSnapshot()
			if !live || n <= 0 || def.Accepts == nil || !def.Accepts(class) {
				return
			}
			p.host.CardDrop(def.ID, drop.Data)
		})
	}
	card.Children(func() {
		ui.Dynamic(func() {
			p.liveTick()
			editing := surf == SurfacePanel && p.liveEditing()
			esurf := surf
			if surf == SurfacePanel {
				esurf = surfFor(editing)
			}
			holder := ui.Column().Key("tc-body").Style(s.Width(s.Fill), s.Height(s.Fill))
			if esurf == SurfaceEdit {
				p.cardEditBody(holder, def, spec)
				return
			}
			n, class, live := p.host.DropSnapshot()
			hovering := surf != SurfaceDesktop && n > 0
			dragPaint := surfaceDragPaint(surf, live)
			if !hovering {
				class = DropMixed
			}
			accepts := hovering && def.Accepts != nil && def.Accepts(class)
			hot := dragPaint && accepts
			busy := def.Kind == CardAction && p.host.ToolCardBusy(def.ID)
			p.cardBody(holder, def, cardPaint{hot: hot, count: n, busy: busy}, spec, esurf)
		})
	})
	return card
}

// CardDragBody populates card with the card's interior for surf without
// applying Card's background, hover, press, or drag-highlight wrappers, so
// the preview window can crossfade cleanly between SurfaceEdit and
// SurfaceDesktop.
func (p *Page) CardDragBody(card ui.Element, spec layout.Card, surf Surface) {
	def := p.card(spec.ID)
	if def == nil {
		return
	}
	if surf == SurfaceEdit {
		p.cardEditBody(card, def, spec)
		return
	}
	p.cardBody(card, def, cardPaint{}, spec, surf)
}

// cardEditBody is the card's editing form (v2 §6): the status graphic at
// the top left and the name at the bottom left, no live controls — a pause
// button must not fire while the card is dragged. The music card's 2 × 2
// rectangle is the exception: its player is the card's whole content, so it
// keeps the live rows (inset past the ⊖ badge and the size handle), and only
// a press outside those rows starts a reorder.
func (p *Page) cardEditBody(card ui.Element, def *Card, spec layout.Card) {
	card.Children(func() {
		if def.ID == "playing" && spec.Height() > 1 {
			p.f.player.TallCard(card, SurfaceEdit)
			return
		}
		glyph := p.f.cards.GlyphLead(card, "edit-lead", def.Icon, 20, 20, ink2)
		glyph.Label("edit-glyph:" + def.ID)
		glyph.Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad))
		textfit.FitText(def.Title(l10n.Loc()), 12, 600, toolColW(spec.Cols())-2*CardPad).
			Style(s.TextColor(ink), s.Position(s.Absolute), s.Left(CardPad), s.Bottom(CardPad))

	})
}

// cardBody is the live content: the feature's own widgets draw through the
// shared skeleton; a provider's widget draws its own body; an action card
// gets the shared glyph-and-name form.
func (p *Page) cardBody(card ui.Element, def *Card, paint cardPaint, spec layout.Card, surf Surface) {
	if def.Kind == CardAction {
		p.actionBody(card, def, paint, spec, surf)
		return
	}
	span, rows := spec.Cols(), spec.Height()
	w := p.cardW(spec, surf)
	switch def.ID {
	case "playing":
		if rows > 1 {
			p.f.player.TallCard(card, surf)
			return
		}
		if surf == SurfaceDesktop {
			span = 2
		}
		p.f.player.Card(card, w, span, surf)
	case "awake":
		p.f.awake.Card(card, w, span, rows, surf)
	case "timer":
		p.f.TimerCard(card, w, span, surf)
	case "stopwatch":
		p.f.StopwatchCard(card, w, span, surf)
	case "sysmon":
		p.f.sysmon.Card(card, w, span, rows, surf)
	default:
		if def.Body != nil {
			def.Body(card, span, surf)
			return
		}
		glyph := p.f.cards.GlyphLead(card, "def-lead", def.Icon, 20, 20, ink2)
		glyph.Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad))
		textfit.FitText(def.Title(l10n.Loc()), 12, 600, w-2*CardPad).
			Style(s.TextColor(ink), s.Position(s.Absolute), s.Left(CardPad), s.Bottom(CardPad))
	}
}

// actionBody is the action card: the glyph at the top left, the name at the
// bottom left (v2 §3), and — while files it accepts hover it — a blue glyph
// and the corner count badge.
func (p *Page) actionBody(card ui.Element, def *Card, paint cardPaint, spec layout.Card, surf Surface) {
	card.Children(func() {
		w := p.cardW(spec, surf)
		if paint.busy {
			p.f.cards.Spinner("act-spin", def.Icon).Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad))
		} else {
			col := ink2
			if paint.hot {
				col = CardAccentText
			}
			p.f.cards.GlyphLead(card, "act-lead", def.Icon, 20, 20, col).
				Style(s.Position(s.Absolute), s.Left(CardPad), s.Top(CardPad))
		}
		if paint.hot && paint.count > 0 {
			p.f.cards.CountBadge("act-count", paint.count)
		}
		textfit.FitText(def.Title(l10n.Loc()), 12, 600, w-2*CardPad).Style(s.TextColor(ink), s.Position(s.Absolute), s.Left(CardPad), s.Bottom(CardPad))

	})
}

// cardW is a card's width on a surface: the grid's cell or the desktop
// window's card width.
func (p *Page) cardW(spec layout.Card, surf Surface) float32 {
	if surf == SurfaceDesktop {
		return float32(p.host.Pins().CardWidth(spec.ID, spec.Cols()))
	}
	return toolColW(spec.Cols())
}

// surfaceDragPaint reports whether a card is painted by the panel's file
// drag at all: dimming and the count subtitle belong to the panel's tools
// page, never to a card floating on the desktop. A pin redraws whenever it
// is invalidated, and a drag over the panel must leave it exactly as it is.
func surfaceDragPaint(surf Surface, live bool) bool {
	return live && surf != SurfaceDesktop
}

// cardDimmed reports whether a card fades to 38% during a live drag: only
// an action card whose class the dragged files do not fit. Widgets never
// dim — they take no files and stay as they are.
func cardDimmed(def *Card, class DropClass) bool {
	return def.Kind == CardAction && (def.Accepts == nil || !def.Accepts(class))
}

// cardSizes are the rectangles a card cycles through with its handle, the
// card's current one first.
func (p *Page) cardSizes(id string) [][2]int {
	def := p.card(id)
	if def != nil && def.Kind == CardWidget {
		switch id {
		case "playing":
			return [][2]int{{2, 2}, {2, 1}, {1, 1}}
		case "awake":
			return [][2]int{{1, 1}, {2, 1}, {2, 2}}
		case "timer":
			return [][2]int{{2, 1}, {1, 1}}
		case "stopwatch":
			return [][2]int{{1, 1}, {2, 1}}
		case "sysmon":
			return [][2]int{{2, 1}, {2, 2}, {1, 1}}
		}
		if def.VariableSpan {
			return [][2]int{{1, 1}, {2, 1}}
		}
	}
	return [][2]int{{1, 1}}
}

// CardByID is the catalogue entry for id, nil when this build cannot draw
// it. The shell's desktop pins ask it to size a card.
func (p *Page) CardByID(id string) *Card { return p.card(id) }

// Catalog is the catalogue in library order.
func (p *Page) Catalog() []Card { return slices.Clone(p.catalog) }

// CardSizes are the rectangles a card cycles through with its handle.
func (p *Page) CardSizes(id string) [][2]int { return p.cardSizes(id) }
