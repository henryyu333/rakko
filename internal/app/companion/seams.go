package companion

// The companion feature's OS seams: the window policy calls, the window
// frame, the sleep/occlusion answers, the support link and the artwork
// directory. The production values are DefaultSeams; a headless test builds
// the feature with NewWithSeams and replaces what it must fake.

import (
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
)

// Seams is every outside call the companion feature makes.
type Seams struct {
	// ConfigurePetWindow applies the non-activating panel policy.
	ConfigurePetWindow func(uintptr)
	// SetWindowFrame moves a native window.
	SetWindowFrame func(uintptr, int, int, int, int)
	// DisplayAsleep reports a dark display.
	DisplayAsleep func(int64) bool
	// WindowOccluded reports a window covered by something else.
	WindowOccluded func(uintptr) bool
	// OpenExternal opens the support page in the browser.
	OpenExternal func(string) error
	// CreationTime answers a folder's birth date.
	CreationTime func(string) (time.Time, bool)
	// OtterDir overrides the artwork folder; nil resolves the bundle's.
	OtterDir func() string
	// Now is the clock the slide and press sessions read.
	Now func() time.Time
	// NewWindow creates the otter's window; nil in a headless test marks the
	// state machine without a window server.
	NewWindow func(title string, frame mygo.Rectangle, view func(*ui.Context)) *mygo.Window
}

// DefaultSeams is the real OS seam set.
func DefaultSeams() Seams {
	return Seams{
		ConfigurePetWindow: platform.ConfigurePetWindow,
		SetWindowFrame:     platform.SetWindowFrame,
		DisplayAsleep:      platform.DisplayAsleep,
		WindowOccluded:     platform.WindowOccluded,
		OpenExternal:       mygo.Shell.OpenExternal,
		CreationTime:       platform.CreationTime,
		Now:                time.Now,
	}
}

// withDefaults fills every seam the caller left nil.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.ConfigurePetWindow == nil {
		s.ConfigurePetWindow = d.ConfigurePetWindow
	}
	if s.SetWindowFrame == nil {
		s.SetWindowFrame = d.SetWindowFrame
	}
	if s.DisplayAsleep == nil {
		s.DisplayAsleep = d.DisplayAsleep
	}
	if s.WindowOccluded == nil {
		s.WindowOccluded = d.WindowOccluded
	}
	if s.OpenExternal == nil {
		s.OpenExternal = d.OpenExternal
	}
	if s.CreationTime == nil {
		s.CreationTime = d.CreationTime
	}
	if s.Now == nil {
		s.Now = d.Now
	}
	if s.OtterDir == nil {
		s.OtterDir = func() string {
			dir, err := mygo.App.Path(mygo.PathResources)
			if err != nil {
				return ""
			}
			return filepath.Join(dir, "otter")
		}
	}
	return s
}
