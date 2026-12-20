package shell

// The note's shell-side glue: the lazily created session, the tools page
// cards it draws, the module the monitor ticks, and the flush points the
// shell owns. The note itself lives in internal/app/note.

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appnote "rakko/internal/app/note"
	apptools "rakko/internal/app/tools"
	"rakko/internal/l10n"
	"rakko/internal/layout"
	"rakko/internal/note"
	"rakko/internal/textfit"
	"rakko/locales"
)

// noteSession is the note behind the card, created — with its file and
// its change watch — the first time the card is drawn or opened. Nil
// without a data directory or when the folder cannot be made; the card
// then shows an empty note.
func (a *rakko) noteSession() *appnote.Feature {
	if a.note != nil {
		return a.note
	}
	n, err := appnote.NewWithSeams(a, a.seam().NoteSeams())
	if err != nil {
		a.report(err)
		return nil
	}
	a.note = n
	return n
}

// newNote starts a fresh note beside the current one, loads it and brings
// its window up — the global shortcut's action.
func (a *rakko) newNote() {
	n := a.noteSession()
	if n == nil {
		return
	}
	if err := n.NewNote(); err != nil {
		a.report(err)
		return
	}
	a.hide(hideExplicit)
	a.seam().OpenNoteFront(n)
}

// noteModule is the module tick: it lands a debounced save when its delay is over.
type noteModule struct{ host *rakko }

func (noteModule) live() bool { return false }

func (m noteModule) tick(now time.Time) {
	if m.host.note == nil {
		return
	}
	m.host.note.Tick(now)
}

// nextTick is the pending autosave after typing stops.
func (m noteModule) nextTick(now time.Time) time.Time {
	if m.host.note == nil {
		return time.Time{}
	}
	return m.host.note.NextTick(now)
}

// noteFlush lands anything unsaved; the panel folding away and the app
// quitting both call it.
func (a *rakko) noteFlush() {
	if a.note == nil {
		return
	}
	if err := a.note.Flush(); err != nil {
		a.report(err)
	}
}

// toggleNote opens the 便利贴 window, or closes it when it is up — the
// card's tap, and the same tap on the pinned card.
func (a *rakko) toggleNote() bool {
	n := a.noteSession()
	if n == nil {
		return false
	}
	return n.Toggle()
}

// noteLabel is the card's accessible name: the note's heading, or 便利贴
// while it is blank.
func (a *rakko) noteLabel(l locales.Messages) string {
	n := a.noteSession()
	if n != nil {
		if title := note.Title(n.Text()); title != "" {
			return title
		}
	}
	return l.CardNote()
}

// noteBody draws the card's content (v2 §3): the 1 × 1 form is the glyph
// and the name; the wide form — 2 × 1 in the grid, every pinned card — is
// the heading row and up to three lines of preview, starting at the
// skeleton's 34pt line under the header.
func (a *rakko) noteBody(card ui.Element, span int, surf apptools.Surface) {
	card.Children(func() {
		def := a.toolCardDefFor("note")
		wide := span > 1 || surf == apptools.SurfaceDesktop
		n := a.noteSession()
		title, lines := "", []string(nil)
		if n != nil {
			if t := note.Title(n.Text()); t != "" {
				title = t
			}
			lines = note.Preview(n.Text(), appnote.PreviewLines)
		}
		if !wide {
			glyph := a.playerFeature().Cards().GlyphLead(card, "note-lead", def.Icon, 20, 20, ink2)
			glyph.Style(s.Position(s.Absolute), s.Left(apptools.CardPad), s.Top(apptools.CardPad))
			textfit.FitText(def.Title(l10n.Loc()), 12, 600, apptools.ColW(1)-2*apptools.CardPad).Style(s.TextColor(ink), s.Position(s.Absolute), s.Left(apptools.CardPad), s.Bottom(apptools.CardPad))
			return
		}
		w := cardW(layout.Card{ID: "note", Span: span}, surf)
		top := ui.Row().Key("note-head").Style(s.Position(s.Absolute), s.Left(apptools.CardPad), s.Right(apptools.CardPad), s.Top(apptools.CardPad), s.Height(18), s.Align(s.Center), s.Gap(6))
		top.Children(func() {
			ui.Icon(def.Icon).Style(s.Width(16), s.Height(16), s.TextColor(ink2))
			name := title
			if name == "" {
				name = def.Title(l10n.Loc())
			}
			textfit.FitText(name, 12, 600, w-2*apptools.CardPad-22).Style(s.TextColor(ink)).Label(name)
		})
		ui.Column().Key("note-lines").Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Top(34), s.Gap(1)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, line := range lines {
				ui.Text(line).Key("note-line-"+string(rune('a'+i))).Style(s.SingleLine(true), s.FontSize(11), s.LineHeight(1.45), s.TextColor(ink2)).Label(line)
			}
		})

	})
}
