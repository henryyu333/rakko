package update

// The update feature's OS and test seams: the signed-update calls, the
// background/main-thread hand-off, the two window-opening and repaint
// steps that need the shell, and the two timeouts. The production values
// are DefaultSeams; a headless test builds the feature with NewWithSeams
// and replaces what it must fake.

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Seams is every outside call the update feature makes.
type Seams struct {
	// Enabled reports a build with a feed and a public key.
	Enabled func() bool
	// DevBuild reports a development or go test build (mygo.IsDev): a
	// build with no feed explains itself as a dev build, while a packaged
	// copy that cannot write its bundle asks to be moved.
	DevBuild func() bool
	// Check asks the feed for the latest release.
	Check func(context.Context) (*mygo.Update, error)
	// Install downloads and stages an update.
	Install func(context.Context, *mygo.Update, func(downloaded, total int64)) error
	// DispatchMain runs a worker's result on the UI thread.
	DispatchMain func(func())
	// GoWork runs a blocking call off the UI thread.
	GoWork func(func())
	// RelaunchApp restarts the app so a staged update takes effect.
	RelaunchApp func()
	// OpenExternal opens a link in the browser.
	OpenExternal func(string) error
	// AppVersion is the running bundle's version, "" when unknown.
	AppVersion func() string
	// AppIcon is the running app's icon, nil when the build has none.
	AppIcon func() *ui.Bitmap
	// Schedule runs a refit after the frame that asked for it; the default
	// defers through DispatchMain.
	Schedule func(func())
	// MakeWindow creates the update window; the default is the feature's
	// own window factory, and nil in a headless test keeps it marked open
	// without a native window.
	MakeWindow func() *mygo.Window

	// CheckTimeout bounds one feed request.
	CheckTimeout time.Duration
	// InstallTimeout is the install's generous backstop.
	InstallTimeout time.Duration
}

// DefaultSeams is the real OS seam set.
func DefaultSeams() Seams {
	return Seams{
		Enabled:  mygo.Updater.Enabled,
		DevBuild: mygo.IsDev,
		Check:    mygo.Updater.Check,
		Install: func(ctx context.Context, up *mygo.Update, progress func(int64, int64)) error {
			return up.Install(ctx, progress)
		},
		DispatchMain:   mygo.RunOnMain,
		GoWork:         func(fn func()) { go fn() },
		RelaunchApp:    func() { mygo.App.Relaunch() },
		OpenExternal:   mygo.Shell.OpenExternal,
		AppVersion:     mygo.App.Version,
		AppIcon:        func() *ui.Bitmap { return nil },
		Schedule:       nil, // filled from DispatchMain by withDefaults
		CheckTimeout:   30 * time.Second,
		InstallTimeout: 60 * time.Minute,
	}
}

// withDefaults fills every seam the caller left nil. MakeWindow is bound
// to the feature after construction, in NewWithSeams.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.Enabled == nil {
		s.Enabled = d.Enabled
	}
	if s.DevBuild == nil {
		s.DevBuild = d.DevBuild
	}
	if s.Check == nil {
		s.Check = d.Check
	}
	if s.Install == nil {
		s.Install = d.Install
	}
	if s.DispatchMain == nil {
		s.DispatchMain = d.DispatchMain
	}
	if s.GoWork == nil {
		s.GoWork = d.GoWork
	}
	if s.RelaunchApp == nil {
		s.RelaunchApp = d.RelaunchApp
	}
	if s.OpenExternal == nil {
		s.OpenExternal = d.OpenExternal
	}
	if s.AppVersion == nil {
		s.AppVersion = d.AppVersion
	}
	if s.AppIcon == nil {
		s.AppIcon = d.AppIcon
	}
	if s.Schedule == nil {
		dispatch := s.DispatchMain
		s.Schedule = func(fn func()) {
			time.AfterFunc(0, func() { dispatch(fn) })
		}
	}
	if s.CheckTimeout == 0 {
		s.CheckTimeout = d.CheckTimeout
	}
	if s.InstallTimeout == 0 {
		s.InstallTimeout = d.InstallTimeout
	}
	return s
}
