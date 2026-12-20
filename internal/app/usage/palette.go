package usage

// The panel's palette as this feature reads it. The values live in
// internal/theme; these names keep the page's drawing code as it was.

import (
	"rakko/internal/theme"
)

var (
	accent       = theme.Accent
	ink          = theme.Ink
	ink2         = theme.Ink2
	ink3         = theme.Ink3
	success      = theme.Success
	warning      = theme.Warning
	danger       = theme.Danger
	fill1        = theme.Fill1
	fill2        = theme.Fill2
	fill3        = theme.Fill3
	progress     = theme.Progress
	chartGrid    = theme.ChartGrid
	chartBase    = theme.ChartBase
	popoverEdge  = theme.PopoverEdge
	surfaceRaise = theme.SurfaceRaise
)
