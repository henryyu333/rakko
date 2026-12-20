//go:build windows

package tray

// FilesFromOffer is true where the drag's paths arrive on hover through
// ui.DataDragOver's offer, not from the pasteboard.
const FilesFromOffer = true

// The Windows build takes the dragged paths from the OLE offer a frame
// sees; there is no pasteboard read of its own.
var (
	defaultDragFiles       func() []string
	defaultDragFilesChange func() int64
)

// AirDrop is macOS-only; Windows omits Apple-specific sharing entry points.
const AirDrop = false
