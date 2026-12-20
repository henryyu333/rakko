package tools

// The palette names the card and notch views use. internal/theme is the one
// source: the shell's own aliases point at the same values.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/theme"
)

var (
	ink      = theme.Ink
	ink2     = theme.Ink2
	ink3     = theme.Ink3
	fill1    = theme.Fill1
	fill2    = theme.Fill2
	fill3    = theme.Fill3
	accent   = theme.Accent
	accent24 = theme.Accent24
	warning  = theme.Warning
	success  = theme.Success
	danger   = theme.Danger
	progress = theme.Progress

	surface      = s.Hex("#000000")   // the shell and the cards floating on the desktop
	surfaceRaise = theme.SurfaceRaise // hover details, library cards
	surfaceBadge = s.Hex("#3A3A3C")   // the ⊖ remove badge
)

// reduceMotion reads the desktop's motion preference.
func reduceMotion() bool { c := ui.Current(); return c.Preferences().ReduceMotion }
