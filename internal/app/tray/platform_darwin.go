//go:build darwin

package tray

import "rakko/internal/platform"

// FilesFromOffer is true where the drag's paths arrive on hover through
// ui.DataDragOver's offer, not from the pasteboard.
const FilesFromOffer = false

// The Mac build reads the drag pasteboard itself.
var (
	defaultDragFiles       = platform.DragFiles
	defaultDragFilesChange = platform.DragFilesChange
)

// AirDrop is macOS-only; Windows omits Apple-specific sharing entry points.
const AirDrop = true
