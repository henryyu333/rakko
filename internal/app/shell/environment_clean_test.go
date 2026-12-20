//go:build darwin

package shell

// The gate's environment preflight: before a real-window run starts, list
// the windows WindowServer has on screen and refuse to start when one of
// them can steal the test's clicks or cover the notch. The known offender
// is a leftover UserNotificationCenter prompt; another copy of Rakko or any
// other floating overlay is just as bad.
//
// Run through the native gate:
//
//	RAKKO_SMOKE_ENV_CHECK=1 go test -count=1 -run '^TestSmokeEnvironmentClean$' ./internal/app/shell
//
// The gate runs this before the smoke command and exits with
// "environment not clean" when it fails, instead of discovering the window
// twenty minutes into the suite.

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// onscreenWindow is one window as CGWindowList reports it.
type onscreenWindow struct {
	Number int
	PID    int
	Layer  int
	Owner  string
	Name   string
	X, Y   int
	W, H   int
}

// screenCheckBlockedOwners own the system's alert and prompt windows. They
// can appear on any layer, and every one of them blocks a test that clicks
// near it, so the owner alone decides.
var screenCheckBlockedOwners = map[string]bool{
	"UserNotificationCenter":  true,
	"NotificationCenter":      true,
	"SecurityAgent":           true,
	"CoreServicesUIAgent":     true,
	"UniversalAccessAuthWarn": true,
	"Rakko":                   true, // an installed copy, or a leftover test window
}

// screenCheckSystemChrome are the floating windows macOS itself always has
// on screen: the menu bar, the Dock and their agents. They are not foreign
// and must not stop a run.
var screenCheckSystemChrome = map[string]bool{
	"Window Server":      true,
	"Dock":               true,
	"Control Center":     true,
	"SystemUIServer":     true,
	"Spotlight":          true,
	"loginwindow":        true,
	"WindowManager":      true,
	"TextInputMenuAgent": true,
	"Siri":               true,
	"TextInputSwitcher":  true,
	"Keyboard Viewer":    true,
}

// blockingWindows returns the windows that make the screen unclean: a
// prompt owner at any layer, or any other floating window (layer 3 and up)
// that system chrome does not own. Ordinary layer-0 app windows are the
// user's expected surroundings and are listed but not blocking.
func blockingWindows(windows []onscreenWindow, self int) []onscreenWindow {
	var out []onscreenWindow
	for _, w := range windows {
		if w.PID == self {
			continue
		}
		if screenCheckBlockedOwners[w.Owner] {
			out = append(out, w)
			continue
		}
		if w.Layer >= 3 && !screenCheckSystemChrome[w.Owner] {
			out = append(out, w)
		}
	}
	return out
}

func describeOnscreenWindow(w onscreenWindow) string {
	return fmt.Sprintf("pid %d layer %d %q %dx%d at %d,%d %q",
		w.PID, w.Layer, w.Owner, w.W, w.H, w.X, w.Y, w.Name)
}

// describeWindowNumber names the onscreen window a routed press landed on,
// so a refused synthetic event says which app or leaked test window took it.
func describeWindowNumber(t *testing.T, num int) string {
	t.Helper()
	for _, w := range onscreenWindows(t) {
		if w.Number == num {
			return describeOnscreenWindow(w)
		}
	}
	return "not on screen"
}

// TestBlockingWindows pins the preflight's rules: a prompt at layer 0 is
// blocking, a third-party floating window is blocking, system chrome and
// ordinary app windows are not, and the test process' own windows never
// block.
func TestBlockingWindows(t *testing.T) {
	self := 4242
	windows := []onscreenWindow{
		{PID: 1, Layer: 0, Owner: "UserNotificationCenter", Name: "提示", W: 260, H: 235},
		{PID: 2, Layer: 25, Owner: "SomeMenuBarApp", Name: "panel"},
		{PID: 3, Layer: 24, Owner: "Window Server", Name: "Menubar"},
		{PID: 4, Layer: 20, Owner: "Dock", Name: "Dock"},
		{PID: 5, Layer: 0, Owner: "Safari", Name: "Window"},
		{PID: self, Layer: 3, Owner: "Rakko", Name: "own window"},
	}
	got := blockingWindows(windows, self)
	if len(got) != 2 {
		t.Fatalf("blocking windows = %v, want the prompt and the floating app", got)
	}
	if got[0].Owner != "UserNotificationCenter" || got[1].Owner != "SomeMenuBarApp" {
		t.Fatalf("blocking windows = %v, want the prompt then the floating app", got)
	}
	if none := blockingWindows([]onscreenWindow{
		{PID: 3, Layer: 24, Owner: "Window Server"},
		{PID: 4, Layer: 20, Owner: "Dock"},
		{PID: 5, Layer: 0, Owner: "Safari"},
		// A negative layer is below the desktop, never above it; decoding
		// it as unsigned used to turn -1 into 4294967295.
		{PID: 6, Layer: -1, Owner: "DeskWidget"},
	}, self); len(none) != 0 {
		t.Fatalf("clean screen reported %v", none)
	}
}

// TestSmokeEnvironmentClean is the gate's preflight. It only runs when the
// gate asks for it, so a normal test run does not read the window server.
func TestSmokeEnvironmentClean(t *testing.T) {
	if os.Getenv("RAKKO_SMOKE_ENV_CHECK") != "1" {
		t.Skip("set RAKKO_SMOKE_ENV_CHECK=1 to check the screen before a native run")
	}
	windows := onscreenWindows(t)
	for _, w := range windows {
		t.Logf("%s", describeOnscreenWindow(w))
	}
	blocking := blockingWindows(windows, os.Getpid())
	if len(blocking) == 0 {
		t.Logf("environment clean: %d onscreen windows, none blocking", len(windows))
		return
	}
	var b strings.Builder
	for _, w := range blocking {
		fmt.Fprintf(&b, "\n  %s", describeOnscreenWindow(w))
	}
	t.Fatalf("environment not clean: %d blocking window(s); close them and run again:%s", len(blocking), b.String())
}

// onscreenWindows lists every onscreen window through CGWindowList. It needs
// no app loop and no permission beyond listing windows; window titles may be
// empty without the screen-recording grant, which does not affect the
// owner/layer rules.
func onscreenWindows(t *testing.T) []onscreenWindow {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("load CoreGraphics: %v", err)
	}
	var copyList func(uint32, uint32) uintptr
	purego.RegisterLibFunc(&copyList, lib, "CGWindowListCopyWindowInfo")
	// kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements.
	list := objc.ID(copyList(1|16, 0))
	if list == 0 {
		t.Fatal("CGWindowListCopyWindowInfo returned no list")
	}
	defer objcSend(list, "release")
	get := func(d objc.ID, key string) objc.ID { return objcSend(d, "objectForKey:", objcStr(key)) }
	// integerValue is NSInteger (64-bit signed): intValue is a 32-bit
	// signed value that purego's uintptr return would zero-extend, turning
	// every negative layer or off-screen coordinate into a large positive
	// number.
	integer := func(d objc.ID, key string) int { return int(objcSend(get(d, key), "integerValue")) }
	var out []onscreenWindow
	for i, n := 0, int(objcSend(list, "count")); i < n; i++ {
		d := objcSend(list, "objectAtIndex:", i)
		b := get(d, "kCGWindowBounds")
		out = append(out, onscreenWindow{
			Number: integer(d, "kCGWindowNumber"),
			PID:    integer(d, "kCGWindowOwnerPID"),
			Layer:  integer(d, "kCGWindowLayer"),
			Owner:  objcGoStr(get(d, "kCGWindowOwnerName")),
			Name:   objcGoStr(get(d, "kCGWindowName")),
			X:      integer(b, "X"),
			Y:      integer(b, "Y"),
			W:      integer(b, "Width"),
			H:      integer(b, "Height"),
		})
	}
	return out
}
