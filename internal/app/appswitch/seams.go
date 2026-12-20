package appswitch

// The app switcher's OS seams: the running-app queries, the launch/activate
// calls, the installed-app catalogue, the main-thread hand-off and opening
// a path. The production values are DefaultSeams; a headless test builds the
// feature with NewWithSeams and replaces what it must fake.

import (
	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// Seams is every outside call the app switcher makes.
type Seams struct {
	// RunningApps is the running GUI app list.
	RunningApps func() []platform.RunningApp
	// AppPath resolves a bundle id to an installed app path, "" if absent.
	AppPath func(string) string
	// AppName resolves a bundle id to its display name.
	AppName func(string) string
	// ReopenApp activates a running app or launches it like a Dock click.
	ReopenApp func(string) bool
	// InstalledApps scans the catalogue for the manage pane.
	InstalledApps func() ([]mygo.InstalledApp, error)
	// DispatchMain runs a scan's result on the UI thread.
	DispatchMain func(func())
	// OpenPath opens a path with its default app.
	OpenPath func(string) error
}

// DefaultSeams is the real OS seam set.
func DefaultSeams() Seams {
	return Seams{
		RunningApps: platform.RunningApps,
		AppPath:     platform.AppPath,
		AppName:     platform.AppName,
		ReopenApp:   platform.ReopenApp,
		InstalledApps: func() ([]mygo.InstalledApp, error) {
			return mygo.Shell.InstalledApps()
		},
		DispatchMain: mygo.RunOnMain,
		OpenPath:     mygo.Shell.OpenPath,
	}
}

// withDefaults fills every seam the caller left nil.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.RunningApps == nil {
		s.RunningApps = d.RunningApps
	}
	if s.AppPath == nil {
		s.AppPath = d.AppPath
	}
	if s.AppName == nil {
		s.AppName = d.AppName
	}
	if s.ReopenApp == nil {
		s.ReopenApp = d.ReopenApp
	}
	if s.InstalledApps == nil {
		s.InstalledApps = d.InstalledApps
	}
	if s.DispatchMain == nil {
		s.DispatchMain = d.DispatchMain
	}
	if s.OpenPath == nil {
		s.OpenPath = d.OpenPath
	}
	return s
}
