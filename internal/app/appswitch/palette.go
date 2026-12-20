package appswitch

// The wings' palette: the panel inks and fills, read from the shared theme
// so the mode and the rest of the shell cannot drift.

import "rakko/internal/theme"

var (
	ink   = theme.Ink
	ink2  = theme.Ink2
	ink3  = theme.Ink3
	fill1 = theme.Fill1
	fill2 = theme.Fill2
	fill3 = theme.Fill3
)
