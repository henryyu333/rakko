package update

// The update window's palette names: the panel inks and fills it shares
// with the rest of the app come from internal/theme, and the two surfaces
// only this window draws stay here.

import (
	s "github.com/egoist/mygo/style"

	"rakko/internal/theme"
)

var (
	accent = theme.Accent
	ink    = theme.Ink
	ink2   = theme.Ink2
	ink3   = theme.Ink3
	danger = theme.Danger
	fill1  = theme.Fill1

	setCtl      = theme.Control
	setCtlHover = theme.ControlHover
	setCardEdge = theme.CardEdge

	// The dark faces the design gives this window: its page panel is a
	// step lighter than the Settings window's, and its notes card a step
	// above that.
	updatePanel = s.Hex("#0E0F11")
	updateCard  = s.Hex("#18191C")
)
