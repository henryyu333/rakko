package icons

// The marks the settings rows and the notch cards draw: a tool's own logo
// centred in a 20pt slot at the 16pt artwork size. RowMark is the artwork
// scale those logos report, so a caller that draws its own box uses it for
// the same proportion.

import (
	"github.com/egoist/mygo/ui"
)

// The settings row's mark sizes, shared by the rows, the home strip and
// the notch cards.
const (
	RowMark  = 18 // base artwork scale a logo reports
	markSlot = 20 // the slot the row draws (16pt artwork inside 20×20)
	markArt  = 16
)

// Mark draws logo inside the row's 20×20 slot, scaled from mark to
// markArt. A nil logo leaves the slot empty.
func Mark(c *ui.Context, logo *ui.SVG, color ui.Color, mark float32) ui.Element {
	slot := ui.Box(c.Key("mark")).Size(markSlot, markSlot)
	slot.Children(func() {
		if logo == nil {
			return
		}
		scaled := mark * markArt / RowMark
		off := (markSlot - scaled) / 2
		ui.Icon(c, logo).Size(scaled, scaled).TextColor(color).Absolute().Left(off).Top(off)
	})
	return slot
}

// Check16 is the 16pt tick the settings rows and the update window use.
var Check16 = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4.2 8.3 6.8 10.9 11.8 5.2"/></svg>`))
