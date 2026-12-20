package tray

// The system calls the tray feature makes. New fills them with the real
// implementations; a headless test replaces the ones it must fake so no
// workspace lookup or user file is touched.

import (
	"os"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// Seams are the OS calls behind the rows and, later in the batch, the drop
// zone, the basket and the service receiver.
type Seams struct {
	// AppIcon is the source app's icon, PNG bytes, for a clipboard row.
	AppIcon func(bundle string, size int) []byte
	// DragFiles is the drag pasteboard's paths.
	DragFiles func() []string
	// DragFilesChange is the pasteboard's cheap change counter.
	DragFilesChange func() int64
	// CursorPoint is the pointer's screen position.
	CursorPoint func() mygo.Point
	// Stat classifies a dragged path; a test blocks it to prove the render
	// thread never waits on slow I/O.
	Stat func(string) (os.FileInfo, error)
	// Work runs a function off the main thread.
	Work func(func())
	// Dispatch runs a function on the main thread.
	Dispatch func(func())
	// FileIcon is a file's system icon, PNG bytes.
	FileIcon func(path string, size int) []byte
	// AfterFunc runs fn once after d.
	AfterFunc func(d time.Duration, fn func())
}

// DefaultSeams is the real OS seam set. The app's headless tests take it and
// replace the calls they must fake.
func DefaultSeams() Seams {
	return Seams{
		AppIcon:         platform.AppIcon,
		DragFiles:       defaultDragFiles,
		DragFilesChange: defaultDragFilesChange,
		CursorPoint:     func() mygo.Point { return mygo.Screen.CursorScreenPoint() },
		Stat:            os.Stat,
		Work:            func(fn func()) { go fn() },
		Dispatch:        mygo.RunOnMain,
		FileIcon:        platform.FileIcon,
		AfterFunc:       func(d time.Duration, fn func()) { time.AfterFunc(d, fn) },
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.AppIcon == nil {
		s.AppIcon = d.AppIcon
	}
	if s.DragFiles == nil {
		s.DragFiles = d.DragFiles
	}
	if s.DragFilesChange == nil {
		s.DragFilesChange = d.DragFilesChange
	}
	if s.CursorPoint == nil {
		s.CursorPoint = d.CursorPoint
	}
	if s.Stat == nil {
		s.Stat = d.Stat
	}
	if s.Work == nil {
		s.Work = d.Work
	}
	if s.Dispatch == nil {
		s.Dispatch = d.Dispatch
	}
	if s.FileIcon == nil {
		s.FileIcon = d.FileIcon
	}
	if s.AfterFunc == nil {
		s.AfterFunc = d.AfterFunc
	}
	return s
}
