package prefs

// The Settings window's size: 640×600 default, resizable down to 600×420,
// with page content capped at 720pt wide.
const (
	// DefaultWidth and DefaultHeight are the window's opening content size.
	DefaultWidth  = settingsWidth
	DefaultHeight = settingsHeight
	// MinWidth and MinHeight are its minimum content size.
	MinWidth  = settingsMinWidth
	MinHeight = settingsMinHeight
	// MaxContentWidth caps the page column.
	MaxContentWidth = settingsMaxContentW
	// PagePadX is the page column's horizontal padding.
	PagePadX = settingsPagePadX
	// TopBarHeight is the draggable top bar.
	TopBarHeight = settingsTopH
)

const (
	settingsWidth       = 640
	settingsHeight      = 600
	settingsMinWidth    = 600
	settingsMinHeight   = 420
	settingsMaxContentW = 720
	settingsTopH        = 64
)
