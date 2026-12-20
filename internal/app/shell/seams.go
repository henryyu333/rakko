package shell

// shellSeams holds the shell's replaceable calls into the operating system, the UI
// runtime and the test observers. A shell reads them through seam(); every
// field zero means the real implementation, so a headless fixture may
// replace one without touching the rest.

import (
	"context"
	"os"
	"time"

	"github.com/egoist/mygo"

	appswitch "rakko/internal/app/appswitch"
	appcapture "rakko/internal/app/capture"
	appclipboard "rakko/internal/app/clipboard"
	appcompanion "rakko/internal/app/companion"
	appfileops "rakko/internal/app/fileops"
	appnote "rakko/internal/app/note"
	appprefs "rakko/internal/app/prefs"
	appsearch "rakko/internal/app/search"
	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	appupdate "rakko/internal/app/update"
	"rakko/internal/lyrics"
	"rakko/internal/platform"
)

// shellSeams is the shell's whole replaceable surface. Feature entries build the
// feature packages' own seam sets; the rest are the shell's OS calls and
// test observers.
type shellSeams struct {
	// The shell's Finder/browser and runtime hand-off.
	OpenExternal func(string) error
	SetAppLocale func(string)
	RunOnMain    func(func())
	GoWork       func(func())
	RelaunchApp  func()
	AppVersion   func() string

	// Displays and their camera housings.
	DisplayNearest       func(mygo.Point) mygo.Display
	ScreenDisplays       func() []mygo.Display
	NotchRect            func(int64) (int, int, int, int, bool)
	DisplayFriendlyNames func() map[int64]string
	DisplayIDMigrator    func(int64) int64
	ResolveUpperSegment  func([]mygo.Display, mygo.Display, int, int, int) (int, int, int, bool)

	// The overlay's native window calls.
	SetNativeWindowFrame   func(uintptr, int, int, int, int)
	SetOverlayAcceptsMouse func(uintptr, bool)
	SetWindowLayer         func(uintptr, platform.Layer)
	WindowOccluded         func(uintptr) bool
	ForegroundFullscreen   func() bool

	// Keyboard and pointer.
	RegisterKey        func(string, func()) error
	UnregisterKey      func(string)
	AppIsActive        func() bool
	ActivateApp        func(int) bool
	ResignSelf         func()
	FrontmostPID       func() int
	OwnPID             func() int
	CursorPoint        func() mygo.Point
	DragState          func() (bool, int64)
	DragLeftDown       func() bool
	DragTypes          func() []string
	ParkNotchFilter    func(bool)
	AccessibilityProbe func() bool

	// Status and windows.
	SendNotification func(string, string) bool
	MenuOpen         func(*rakko) bool
	ShareNearby      func([]string, []string) error
	PlayerShortcut   func(*rakko, platform.NowPlayingCommand)

	// Search, lyrics and the home page.
	FileIcon           func(string, int) []byte
	OpenNoteFront      func(*appnote.Feature) bool
	PreferredLanguages func() []string
	HomeFetch          func(context.Context, lyrics.Track) (lyrics.Result, error)

	// Pins and the desktop companion.
	PinDisplays             func() []mygo.Display
	PinOpenPreview          func(*pinItem)
	PinOpenPreviewInvisible func(*pinItem)
	PinOpenWindow           func(*pinItem)
	PinRedraw               func(*pinItem)

	// Snapping and the drag guard.
	SnapAXWindowAt func(float64, float64) (snapWindow, int, bool)
	SnapInvalidate func(*rakko)
	SnapOwnWindow  func(*rakko, platform.Rect) bool
	SnapWorkAreaAt func(mygo.Point) mygo.Rectangle

	// Frame observers; nil in production.
	PageSwitchPhase func(*rakko, time.Time) float32
	OnPageBlock     func(*rakko, pageID, bool, float32, float32)
	OnPageSwitch    func(*rakko)
	OnRowBlur       func(*rakko, string, float32)
	FrameTrace      func(float32, float32, mygo.Rectangle, bool)
	PeekKindTrace   func(peekKind)
	BlankFrameTrace func(bool)

	// Feature seam sets. Each builds the package's defaults; the shell
	// fills the entries that belong to the shell itself.
	AppSwitchSeams func() appswitch.Seams
	CaptureSeams   func() appcapture.Seams
	ClipboardSeams func() appclipboard.Seams
	CompanionSeams func() appcompanion.Seams
	FileopsSeams   func() appfileops.Seams
	NoteSeams      func() appnote.Seams
	PrefsSeams     func() appprefs.Seams
	SearchSeams    func() appsearch.Seams
	ToolsSeams     func() apptools.Seams
	TraySeams      func() apptray.Seams
	UpdateSeams    func() appupdate.Seams

	// The agent features' environment.
	UsageHome func() (string, error)
	UsageExe  func() (string, error)
}

// defaultSeams is the real seam set.
func defaultSeams() shellSeams {
	return shellSeams{
		OpenExternal: mygo.Shell.OpenExternal,
		SetAppLocale: mygo.App.SetLocale,
		RunOnMain:    mygo.RunOnMain,
		GoWork:       func(fn func()) { go fn() },
		RelaunchApp:  func() { mygo.App.Relaunch() },
		AppVersion:   mygo.App.Version,

		DisplayNearest: func(p mygo.Point) mygo.Display {
			return platform.StableDisplay(mygo.Screen.DisplayNearestPoint(p))
		},
		ScreenDisplays:       platform.StableDisplays,
		NotchRect:            platform.NotchRect,
		DisplayFriendlyNames: platform.DisplayFriendlyNames,
		DisplayIDMigrator:    platform.StableDisplayID,
		ResolveUpperSegment:  platformUpperSegment,

		SetNativeWindowFrame:   platform.SetWindowFrame,
		SetOverlayAcceptsMouse: platform.SetOverlayAcceptsMouse,
		SetWindowLayer:         platform.SetWindowLayer,
		WindowOccluded:         platform.WindowOccluded,
		ForegroundFullscreen:   platform.ForegroundFullscreen,

		RegisterKey:        mygo.GlobalShortcut.Register,
		UnregisterKey:      mygo.GlobalShortcut.Unregister,
		AppIsActive:        platform.AppActive,
		ActivateApp:        platform.ActivateApp,
		ResignSelf:         platform.DeactivateSelf,
		FrontmostPID:       platform.FrontmostPID,
		OwnPID:             platform.OwnPID,
		CursorPoint:        func() mygo.Point { return mygo.Screen.CursorScreenPoint() },
		DragState:          func() (bool, int64) { return platform.DragState() },
		DragLeftDown:       func() bool { return platform.LeftMouseDown() },
		DragTypes:          platform.DragTypes,
		ParkNotchFilter:    platform.ParkDragGuard,
		AccessibilityProbe: defaultAccessibilityProbe,

		SendNotification: func(title, body string) bool {
			if !mygo.App.IsReady() || !mygo.NotificationsSupported() {
				return false
			}
			note := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body, Silent: true})
			go func() { _ = note.Show() }()
			return true
		},
		MenuOpen:    func(a *rakko) bool { return platform.MenuOpen(a.winH) },
		ShareNearby: platform.ShareNearby,
		PlayerShortcut: func(a *rakko, cmd platform.NowPlayingCommand) {
			if p := a.playerWidget(); p != nil {
				p.Send(cmd)
			}
		},

		FileIcon:           platform.FileIcon,
		OpenNoteFront:      func(n *appnote.Feature) bool { return n.ShowFront() },
		PreferredLanguages: mygo.App.PreferredLanguages,
		HomeFetch: func(ctx context.Context, t lyrics.Track) (lyrics.Result, error) {
			f := lyrics.Fetcher{UserAgent: "Rakko/" + appprefs.VersionWith(mygo.App.Version) + " (https://github.com/henryyu333/rakko)"}
			return f.Fetch(ctx, t)
		},

		PinOpenPreview:          func(it *pinItem) { it.openWindow(true) },
		PinOpenPreviewInvisible: func(it *pinItem) { it.openWindowState(true, true, 0) },
		PinOpenWindow:           func(it *pinItem) { it.openWindow(false) },
		PinRedraw: func(it *pinItem) {
			if it.win != nil {
				it.win.Invalidate()
			}
		},

		SnapAXWindowAt: func(x, y float64) (snapWindow, int, bool) {
			w, pid, ok := platform.AppWindowAt(x, y)
			if !ok {
				return nil, 0, false
			}
			return w, pid, true
		},
		SnapInvalidate: func(a *rakko) {
			a.invalidatePanelView()
			if a.win != nil {
				a.win.Invalidate()
			}
		},
		SnapOwnWindow: func(a *rakko, f platform.Rect) bool {
			return a.snapOwnWindowFrame(f)
		},
		SnapWorkAreaAt: func(p mygo.Point) mygo.Rectangle {
			return mygo.Screen.DisplayNearestPoint(p).WorkArea
		},

		AppSwitchSeams: appswitch.DefaultSeams,
		CaptureSeams:   appcapture.DefaultSeams,
		ClipboardSeams: appclipboard.DefaultSeams,
		CompanionSeams: appcompanion.DefaultSeams,
		FileopsSeams:   appfileops.DefaultSeams,
		NoteSeams:      appnote.DefaultSeams,
		PrefsSeams:     appprefs.DefaultSeams,
		SearchSeams:    appsearch.DefaultSeams,
		ToolsSeams:     apptools.DefaultSeams,
		TraySeams:      apptray.DefaultSeams,
		UpdateSeams:    appupdate.DefaultSeams,

		UsageHome: os.UserHomeDir,
		UsageExe:  os.Executable,
	}
}

// launchSeams is the seam set shells start from. Production leaves it as
// defaultSeams; the test harness replaces fields before building a fixture
// and restores them afterwards, which is where the old package-level hooks
// lived. A shell made without its own set shares this one.
var launchSeams shellSeams

func init() { launchSeams = defaultSeams() }

// seam is the shell's seam set. Production and the shared fixture both use
// the one launchSeams value: the app is single-instance and every test
// overrides a field in place, so an instance copy would only hide overrides
// made after the fixture was built. The fixtures restore what they set.
func (a *rakko) seam() *shellSeams {
	if a.seams == nil {
		a.seams = &launchSeams
	}
	return a.seams
}
