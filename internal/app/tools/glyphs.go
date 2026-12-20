package tools

// The glyph constructors the feature views use; internal/icons owns the SVG
// shapes so the shell and the features draw the same ones.

import (
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
)

func symbol(paths string) *ui.SVG { return icons.Symbol(paths) }

func fillSymbol(paths string) *ui.SVG { return icons.FillSymbol(paths) }
