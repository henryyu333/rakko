package prefs

// The preferences feature's OS calls. New fills every field with the real
// implementation; a headless test replaces the ones it must fake.

import (
	"os"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// Seams are the platform calls the Settings window, the permission walk,
// the first-launch guide and their relaunches make.
type Seams struct {
	// OpenAtLogin reads the login-item state.
	OpenAtLogin func() bool
	// SetOpenAtLogin writes it.
	SetOpenAtLogin func(bool) error
	// OpenPath opens a folder in Finder/Explorer.
	OpenPath func(string) error
	// OpenExternal opens a URL in the browser.
	OpenExternal func(string) error
	// AppVersion is the running bundle's version, "" when unknown.
	AppVersion func() string
	// ActivateSelf brings the app forward before a window focuses.
	ActivateSelf func()
	// AppIcon is an app's icon, PNG bytes, for the excluded-apps rows.
	AppIcon func(bundle string, size int) []byte
	// OpenSettings shows (or focuses) the Settings window; the default is
	// the feature's own Open. Kept as a seam because opening the window
	// needs a running app loop, so a headless test can stub it and still
	// exercise the click path.
	OpenSettings func()

	// AccessibilityRequest is the user-initiated accessibility prompt.
	AccessibilityRequest func() bool
	// OpenPrivacyPane opens System Settings' privacy page.
	OpenPrivacyPane func()
	// FullDiskProbe opens the TCC database; only a granted process may
	// read it.
	FullDiskProbe func() bool
	// FullDiskRequest is the user-initiated Full Disk Access prompt.
	FullDiskRequest func() bool
	// AccessibilityProbe reports whether input may be sent.
	AccessibilityProbe func() bool
	// ScreenCaptureProbe reports the cached screen-recording answer.
	ScreenCaptureProbe func() bool
	// ScreenCaptureRequest is the user-initiated recording prompt.
	ScreenCaptureRequest func() bool
	// AfterFunc is the walk's clock.
	AfterFunc func(time.Duration, func()) Timer
	// RunOnMain runs a timer's callback on the UI thread.
	RunOnMain func(func())

	// RelaunchExecutable is this process's executable.
	RelaunchExecutable func() (string, error)
	// RelaunchStart starts a detached waiter that reopens the app.
	RelaunchStart func(RelaunchPlan) error
	// RelaunchQuit quits the running app.
	RelaunchQuit func()

	// MoveExecutable is the resolved bundle executable the guide probes.
	MoveExecutable func() (string, error)
	// MoveHome is the home directory ~/Downloads is looked under.
	MoveHome func() (string, error)
	// MoveApplicationsDir is where 移到「应用程序」 lands.
	MoveApplicationsDir func() string
	// MoveTrash sends an older bundle to the Trash and names the result.
	MoveTrash func(string) (string, error)
	// MoveCopyOnly reports a source that must be copied, not moved.
	MoveCopyOnly func(string) bool
	// MoveCopyBundle copies a bundle for a read-only source and clears the
	// copy's quarantine bit with the given strip.
	MoveCopyBundle func(src, dest string, strip func(string) (string, error)) error
	// MoveStripQuarantine clears the copied bundle's quarantine bit.
	MoveStripQuarantine func(string) (string, error)
	// MoveAfterFunc holds the post-move relaunch.
	MoveAfterFunc func(time.Duration, func()) Timer
	// MoveDispatch runs the move's result on the UI thread.
	MoveDispatch func(func())
}

// Timer is a cancellable one-shot clock, the subset the walks use.
type Timer interface {
	Stop() bool
}

// RelaunchPlan is how the Settings window restarts this exact app after the
// old process has released the data-directory lock.
type RelaunchPlan struct {
	Exec string
	Args []string
}

// withDefaults fills every seam the caller left nil.
func (s Seams) withDefaults() Seams {
	d := defaultSeams()
	if s.OpenAtLogin == nil {
		s.OpenAtLogin = d.OpenAtLogin
	}
	if s.SetOpenAtLogin == nil {
		s.SetOpenAtLogin = d.SetOpenAtLogin
	}
	if s.OpenPath == nil {
		s.OpenPath = d.OpenPath
	}
	if s.OpenExternal == nil {
		s.OpenExternal = d.OpenExternal
	}
	if s.AppVersion == nil {
		s.AppVersion = d.AppVersion
	}
	if s.ActivateSelf == nil {
		s.ActivateSelf = d.ActivateSelf
	}
	if s.AppIcon == nil {
		s.AppIcon = d.AppIcon
	}
	if s.AccessibilityRequest == nil {
		s.AccessibilityRequest = d.AccessibilityRequest
	}
	if s.OpenPrivacyPane == nil {
		s.OpenPrivacyPane = d.OpenPrivacyPane
	}
	if s.FullDiskProbe == nil {
		s.FullDiskProbe = d.FullDiskProbe
	}
	if s.FullDiskRequest == nil {
		s.FullDiskRequest = d.FullDiskRequest
	}
	if s.AccessibilityProbe == nil {
		s.AccessibilityProbe = d.AccessibilityProbe
	}
	if s.ScreenCaptureProbe == nil {
		s.ScreenCaptureProbe = d.ScreenCaptureProbe
	}
	if s.ScreenCaptureRequest == nil {
		s.ScreenCaptureRequest = d.ScreenCaptureRequest
	}
	if s.AfterFunc == nil {
		s.AfterFunc = d.AfterFunc
	}
	if s.RunOnMain == nil {
		s.RunOnMain = d.RunOnMain
	}
	if s.RelaunchExecutable == nil {
		s.RelaunchExecutable = d.RelaunchExecutable
	}
	if s.RelaunchStart == nil {
		s.RelaunchStart = d.RelaunchStart
	}
	if s.RelaunchQuit == nil {
		s.RelaunchQuit = d.RelaunchQuit
	}
	if s.MoveExecutable == nil {
		s.MoveExecutable = d.MoveExecutable
	}
	if s.MoveHome == nil {
		s.MoveHome = d.MoveHome
	}
	if s.MoveApplicationsDir == nil {
		s.MoveApplicationsDir = d.MoveApplicationsDir
	}
	if s.MoveTrash == nil {
		s.MoveTrash = d.MoveTrash
	}
	if s.MoveCopyOnly == nil {
		s.MoveCopyOnly = d.MoveCopyOnly
	}
	if s.MoveCopyBundle == nil {
		s.MoveCopyBundle = d.MoveCopyBundle
	}
	if s.MoveStripQuarantine == nil {
		s.MoveStripQuarantine = d.MoveStripQuarantine
	}
	if s.MoveAfterFunc == nil {
		s.MoveAfterFunc = d.MoveAfterFunc
	}
	if s.MoveDispatch == nil {
		s.MoveDispatch = d.MoveDispatch
	}
	return s
}

// baseSeams fills the OS calls both builds make the same way. Each build's
// defaultSeams starts here and adds only its own permission and move calls,
// so the shared entries cannot drift between the two platform files.
func baseSeams() Seams {
	return Seams{
		OpenAtLogin:        mygo.App.OpenAtLogin,
		SetOpenAtLogin:     mygo.App.SetOpenAtLogin,
		OpenPath:           mygo.Shell.OpenPath,
		OpenExternal:       mygo.Shell.OpenExternal,
		AppVersion:         mygo.App.Version,
		AppIcon:            platform.AppIcon,
		AfterFunc:          func(d time.Duration, fn func()) Timer { return time.AfterFunc(d, fn) },
		RunOnMain:          mygo.RunOnMain,
		RelaunchExecutable: os.Executable,
		RelaunchQuit:       mygo.App.Quit,
		MoveAfterFunc:      func(d time.Duration, fn func()) Timer { return time.AfterFunc(d, fn) },
		MoveDispatch:       mygo.RunOnMain,
	}
}

// DefaultSeams is the real OS seam set.
func DefaultSeams() Seams { return defaultSeams() }
