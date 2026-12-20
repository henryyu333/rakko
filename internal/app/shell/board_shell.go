package shell

// The whiteboard's shell-side glue: the lazily created session, the tools
// page card it draws, the module the monitor ticks, and the flush points the
// shell owns. The whiteboard itself lives in internal/app/board.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/app/board"
	apptools "rakko/internal/app/tools"
	"rakko/internal/board/doc"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/textfit"
	"rakko/locales"
)

// boardSession lazily initializes the whiteboard store and editor under dataDir.
func (a *rakko) boardSession() *board.Feature {
	if a.board != nil {
		return a.board
	}
	b, err := board.New(a)
	if err != nil {
		a.report(err)
		return nil
	}
	a.board = b
	return b
}

// toggleBoard opens the whiteboard window or closes it when already open.
func (a *rakko) toggleBoard() bool {
	b := a.boardSession()
	if b == nil {
		return false
	}
	return b.Toggle()
}

// newBoard creates a fresh board and brings the whiteboard window to the front.
func (a *rakko) newBoard() {
	b := a.boardSession()
	if b == nil {
		return
	}
	if err := b.NewBoardDoc(); err != nil {
		a.report(err)
		return
	}
	a.hide(hideExplicit)
	b.ShowFront()
}

// boardModule is the module tick: it lands a debounced save when its delay is over.
type boardModule struct{ host *rakko }

func (boardModule) live() bool { return false }

func (m boardModule) tick(now time.Time) {
	if m.host.board == nil {
		return
	}
	m.host.board.Tick(now)
}

func (m boardModule) nextTick(now time.Time) time.Time {
	if m.host.board == nil {
		return time.Time{}
	}
	return m.host.board.NextTick(now)
}

func (a *rakko) boardSave() {
	if a.board == nil {
		return
	}
	if err := a.board.Save(); err != nil {
		a.report(err)
	}
}

func (a *rakko) boardFlush() {
	if a.board == nil {
		return
	}
	if err := a.board.Shutdown(); err != nil {
		a.report(err)
	}
}

func (a *rakko) boardLabel(l locales.Messages) string {
	if b := a.board; b != nil {
		if name, _ := b.CardStats(); name != "" {
			return name
		}
		return l.CardBoard()
	}
	if a.dataDir != "" {
		name, _ := doc.CardInfo(a.dataDir, l.CardBoard())
		return name
	}
	return l.CardBoard()
}

func (a *rakko) boardBody(c *ui.Context, card ui.Element, span int, surf apptools.Surface) {
	card.Children(func() {
		l := l10n.Loc(c)
		def := a.toolCardDefFor("board")
		wide := span > 1 || surf == apptools.SurfaceDesktop
		name := def.Title(l)
		sub := l.BoardEmpty()
		count := 0
		if b := a.board; b != nil {
			if own, n := b.CardStats(); own != "" {
				name, count = own, n
			}
		} else if a.dataDir != "" {
			// The card's first frame reads the metadata cache; opening the whole
			// board here would parse it just to draw a title.
			name, count = doc.CardInfo(a.dataDir, name)
		}
		if count > 0 {
			sub = l.BoardItemCount(count)
		}
		if !wide {
			a.playerFeature().Cards().GlyphLead(c, card, "board-lead", def.Icon, 20, 20, ink2).
				Absolute().Left(apptools.CardPad).Top(apptools.CardPad)
			textfit.FitText(c, def.Title(l), 12, 600, apptools.ColW(1)-2*apptools.CardPad).TextColor(ink).
				Absolute().Left(apptools.CardPad).Bottom(apptools.CardPad)
			return
		}
		w := cardW(layout.Card{ID: "board", Span: span}, surf)
		top := ui.Row(c.Key("board-head")).Absolute().Left(apptools.CardPad).Right(apptools.CardPad).
			Top(apptools.CardPad).Height(18).AlignItems(ui.Center).Gap(6)
		top.Children(func() {
			ui.Icon(c, def.Icon).Size(16, 16).TextColor(ink2)
			textfit.FitText(c, name, 12, 600, w-2*apptools.CardPad-22).TextColor(ink).Label(name)
		})
		ui.Text(c, sub).SingleLine().FontSize(11).TextColor(ink3).
			Absolute().Left(apptools.CardPad).Right(apptools.CardPad).Bottom(apptools.CardPad).Label(sub)
	})
}
