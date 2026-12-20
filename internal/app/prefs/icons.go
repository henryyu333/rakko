package prefs

// The line symbols the Settings window and the first-launch guide draw.

import (
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
)

func symbol(paths string) *ui.SVG { return icons.Symbol(paths) }

var (
	checkSymbol = symbol(`<path d="M5 12.5l4.5 4.5L19 7.5"/>`)
	// The guide's move step borrows an arrow and a folder.
	arrowRightSymbol = symbol(`<path d="M4 12h15M14 7l5 5-5 5"/>`)
	folderSymbol     = symbol(`<path d="M3 6.5h6l2 2.5h10V18a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18z"/>`)
)
