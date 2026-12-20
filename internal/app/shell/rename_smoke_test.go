//go:build darwin

package shell

// Real-window proof for 批量改名: five temporary entries (a
// folder and a Chinese name among them) are renamed by all three modes,
// each undone, and disk and tray paths are compared entry by entry. The
// test shoots the real 重新命名 window (a conflict row included) and the
// native item menu and the completion pill with 撤销, and checks the
// keyboard goes back to the app the window was opened from. Everything lives under /tmp/rakko-rename and
// the smoke data dir; user files and the real data directory are never
// touched. Run with RAKKO_BASKET_SMOKE=1.

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"

	appfileops "rakko/internal/app/fileops"
	"rakko/internal/platform"
	"rakko/internal/store"
)

func renameShotDir(t *testing.T) string { return smokeShotDir(t, "rename") }

// renameShot screenshots the native window w to /tmp/rakko-rename/name.png.
func renameShot(t *testing.T, w *mygo.Window, name string) string {
	t.Helper()
	num := platform.WindowNumber(w.NativeHandle())
	if num == 0 {
		t.Fatalf("%s: window has no CGWindowID", name)
	}
	time.Sleep(400 * time.Millisecond) // let the drawn frame settle
	if err := os.MkdirAll(renameShotDir(t), 0o755); err != nil {
		t.Fatal(err)
	}
	shot := filepath.Join(renameShotDir(t), name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), shot).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, shot)
	return shot
}

// postRightClick posts a real secondary click at a screen point through
// the HID tap, as clickAt does for the primary button.
func postRightClick(t *testing.T, x, y float64) {
	t.Helper()
	requireOwnMouseTarget(t, x, y)
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreGraphics: %v", err)
	}
	var (
		create func(source uintptr, typ uint32, p platform.CGPoint, button uint32) uintptr
		post   func(tap uint32, ev uintptr)
		setF   func(ev uintptr, field uint32, value int64)
		rel    func(cf uintptr)
	)
	purego.RegisterLibFunc(&create, lib, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	purego.RegisterLibFunc(&setF, lib, "CGEventSetIntegerValueField")
	libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatalf("CoreFoundation: %v", err)
	}
	purego.RegisterLibFunc(&rel, libCF, "CFRelease")
	const (
		rightDown = 3
		rightUp   = 4
		hidTap    = 0
	)
	for _, typ := range []uint32{rightDown, rightUp} {
		ev := create(0, typ, platform.CGPoint{X: x, Y: y}, 1)
		if ev == 0 {
			t.Fatal("CGEventCreateMouseEvent returned nil")
		}
		setF(ev, 1 /* kCGMouseEventClickState */, 1)
		post(hidTap, ev)
		rel(ev)
		time.Sleep(60 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
}

// postEscape presses a real Escape, closing a native menu.
func postEscape(t *testing.T) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	var (
		createKey func(source uintptr, key uint16, down bool) uintptr
		post      func(tap uint32, ev uintptr)
		rel       func(cf uintptr)
	)
	purego.RegisterLibFunc(&createKey, lib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&post, lib, "CGEventPost")
	libCF, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&rel, libCF, "CFRelease")
	for _, down := range []bool{true, false} {
		ev := createKey(0, 53 /* Escape */, down)
		if ev == 0 {
			t.Fatal("CGEventCreateKeyboardEvent returned nil")
		}
		post(0, ev)
		rel(ev)
	}
	time.Sleep(300 * time.Millisecond)
}

// diskNames lists a directory.
func diskNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// trayNames lists the store's file names by item path, in tray order.
func trayNames(a *rakko) []string {
	var out []string
	for _, it := range a.store.Items {
		out = append(out, filepath.Base(it.Path))
	}
	return out
}

// sameSet compares two name lists regardless of order.
func sameSet(t *testing.T, got, want []string, what string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	seen := map[string]int{}
	for _, n := range got {
		seen[n]++
	}
	for _, n := range want {
		seen[n]--
	}
	for _, c := range seen {
		if c != 0 {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

// TestRenameSmoke runs the real window through the three modes and one
// undo each, with a folder and a Chinese name in the batch.
func TestRenameSmoke(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native rename smoke test")
	}
	a := resetShellFixture(t)
	// Esc/Space must not bind real global keys from the test process.
	origReg, origUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	launchSeams.RegisterKey = func(string, func()) error { return nil }
	launchSeams.UnregisterKey = func(string) {}
	t.Cleanup(func() {
		launchSeams.RegisterKey, launchSeams.UnregisterKey = origReg, origUnreg
		onMain(func() {
			if a.fileops != nil && a.fileops.RenameOpen() {
				a.fileops.RenameWindow().Close()
			}
		})
	})

	dir := t.TempDir()
	names := []string{"照片 1.jpg", "照片 2.jpg", "说明.txt", "资料 夹", "报告.pdf"}
	for _, n := range names {
		p := filepath.Join(dir, n)
		if n == "资料 夹" {
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(p, "里面.txt"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if problem := onMainProblem(func() string {
		for _, it := range a.store.Items {
			if it.Pinned {
				_ = a.store.SetPinned(it.ID, false)
			}
		}
		_ = a.store.Clear()
		var paths []string
		for i := len(names) - 1; i >= 0; i-- { // first name ends frontmost
			paths = append(paths, filepath.Join(dir, names[i]))
		}
		if err := a.store.AddFiles(paths); err != nil {
			return err.Error()
		}
		return ""
	}); problem != "" {
		t.Fatal(problem)
	}
	if got := trayNames(a); len(got) != 5 {
		t.Fatalf("tray names = %v", got)
	}
	if a.win == nil {
		onMain(func() { a.newNotchWindow() })
	}
	expandRakko(t, a)
	time.Sleep(700 * time.Millisecond)

	// Real context menu: right-click the first tile. The tile grid starts
	// 24pt in and ~74pt down from the panel's (drawn shell's) top-left
	// (DESIGN.md layout), and cells are ~99×100 with the first center at
	// half that. The open panel's native window is the session envelope, so
	// the shell's box is read from the drawn shell, not the window corner.
	var shellX, shellY int
	onMain(func() {
		w := int(math.Ceil(float64(a.fx.w)))
		shellX = a.shellCentreX(a.fx.openK) - w/2
		shellY = a.win.Bounds().Y + int(math.Round(float64(a.shellTopLocal(a.fx.h, a.fx.openK))))
	})
	tileX := float64(shellX + 24 + 50)
	tileY := float64(shellY + 74 + 50)
	postRightClick(t, tileX, tileY)
	if err := os.MkdirAll(renameShotDir(t), 0o755); err != nil {
		t.Fatal(err)
	}
	menuShot := filepath.Join(renameShotDir(t), "menu.png")
	if out, err := exec.Command("screencapture", "-x", menuShot).CombinedOutput(); err != nil {
		t.Fatalf("full-screen shot failed (%v): %s", err, out)
	}
	if fi, err := os.Stat(menuShot); err != nil || fi.Size() == 0 {
		t.Fatalf("menu screenshot missing: %v", err)
	}
	t.Logf("menu shot -> %s (tile at %.0f,%.0f)", menuShot, tileX, tileY)
	postEscape(t)

	// The rename window, opened by the same function the menu item calls.
	before := platform.FrontmostPID()
	var items []store.Item
	onMain(func() {
		items = a.visibleItems()
		a.fileopsFeature().OpenRename(items)
	})
	if !a.fileops.RenameOpen() {
		t.Fatal("rename window was not created")
	}
	if a.visible {
		t.Fatal("the panel stayed visible after opening rename")
	}
	renameShot(t, a.fileops.RenameWindow(), "form")
	r := a.fileops

	// A conflict renders in red: an existing 旅行 1.jpg blocks the replace.
	if err := os.WriteFile(filepath.Join(dir, "旅行 1.jpg"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	onMain(func() {
		r.SetRenameModeForTest(int(appfileops.ModeReplace), "照片", "旅行")
		r.RenameWindow().Invalidate()
	})
	time.Sleep(400 * time.Millisecond)
	renameShot(t, a.fileops.RenameWindow(), "conflict")
	if r.RenameConflictsForTest() == 0 {
		t.Fatalf("want a conflict, plan=%+v", r.RenameRowNamesForTest())
	}
	if err := os.Remove(filepath.Join(dir, "旅行 1.jpg")); err != nil {
		t.Fatal(err)
	}

	// 1) 添加文字：prefix everything (folder included), then undo.
	onMain(func() {
		r.SetRenameAddForTest("新-", true)
		r.RenameWindow().Invalidate()
	})
	time.Sleep(200 * time.Millisecond)
	onMain(func() { r.RenameApplyForTest() })
	if r.RenameDoneForTest() == 0 {
		t.Fatalf("add apply failed: %s", r.RenameErrForTest())
	}
	want := []string{"新-照片 1.jpg", "新-照片 2.jpg", "新-说明.txt", "新-资料 夹", "新-报告.pdf"}
	sameSet(t, diskNames(t, dir), want, "add: disk")
	sameSet(t, trayNames(a), want, "add: tray")
	renameShot(t, a.fileops.RenameWindow(), "done")

	// Closing must leave the 撤销 pill in the panel: shot it, then undo
	// from there (the panel pill outlives the window).
	if r.RenameUndoUntilForTest().Before(time.Now().Add(9 * time.Second)) {
		t.Fatalf("pill deadline too soon: %v", r.RenameUndoUntilForTest())
	}
	onMain(func() { r.RenameWindow().Close() })
	time.Sleep(500 * time.Millisecond)
	if r.RenameWindow() != nil {
		t.Fatal("closing did not release the window")
	}
	onMain(func() {
		a.place(mygo.Screen.CursorScreenPoint())
		a.show(false)
		a.progress, a.animationFrom = 1, 1
		a.syncWindowFrame()
		a.win.Invalidate()
	})
	time.Sleep(700 * time.Millisecond)
	renameShot(t, a.win, "toast")
	onMain(func() { r.RenameUndoForTest() })
	sameSet(t, diskNames(t, dir), names, "add undo: disk")
	sameSet(t, trayNames(a), names, "add undo: tray")

	// 2) 名称加序号：custom name + two-digit numbers, then undo. The
	// window is opened again, which must keep working after a close.
	var folderItems []store.Item
	onMain(func() {
		for _, it := range a.visibleItems() {
			folderItems = append(folderItems, it)
		}
		a.fileopsFeature().OpenRename(folderItems)
	})
	if !a.fileops.RenameOpen() {
		t.Fatal("re-opening after a close did not create the window")
	}
	onMain(func() {
		r.SetRenameFormatForTest("批次", "1", 1, 1)
		r.RenameWindow().Invalidate()
	})
	time.Sleep(200 * time.Millisecond)
	onMain(func() { r.RenameApplyForTest() })
	if r.RenameDoneForTest() == 0 {
		t.Fatalf("format apply failed: %s", r.RenameErrForTest())
	}
	// The exact names are the plan's own rows, in tray order.
	var wantFormat []string
	onMain(func() {
		wantFormat = append(wantFormat, r.RenameRowNamesForTest()...)
	})
	sameSet(t, diskNames(t, dir), wantFormat, "format: disk")
	sameSet(t, trayNames(a), wantFormat, "format: tray")
	for _, n := range wantFormat {
		if !strings.HasPrefix(n, "批次 0") {
			t.Fatalf("format name %q lacks the two-digit name", n)
		}
	}
	onMain(func() { r.RenameUndoForTest() })
	sameSet(t, diskNames(t, dir), names, "format undo: disk")
	sameSet(t, trayNames(a), names, "format undo: tray")

	// 3) 替换文字：photos only, then undo.
	onMain(func() {
		r.SetRenameModeForTest(int(appfileops.ModeReplace), "照片", "图片")
		r.RenameWindow().Invalidate()
	})
	time.Sleep(200 * time.Millisecond)
	onMain(func() { r.RenameApplyForTest() })
	if r.RenameDoneForTest() == 0 {
		t.Fatalf("replace apply failed: %s", r.RenameErrForTest())
	}
	want = []string{"图片 1.jpg", "图片 2.jpg", "说明.txt", "资料 夹", "报告.pdf"}
	sameSet(t, diskNames(t, dir), want, "replace: disk")
	sameSet(t, trayNames(a), want, "replace: tray")
	onMain(func() { r.RenameUndoForTest() })
	sameSet(t, diskNames(t, dir), names, "replace undo: disk")
	sameSet(t, trayNames(a), names, "replace undo: tray")

	// Closing hands the keyboard back to the app the window came from.
	if before != 0 && before != platform.OwnPID() {
		onMain(func() { r.RenameWindow().Close() })
		back := false
		for range 40 {
			if platform.FrontmostPID() == before {
				back = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !back {
			t.Fatalf("frontmost app after close = %d, want %d", platform.FrontmostPID(), before)
		}
	} else {
		t.Logf("skipping focus handback: frontmost before open was self (%d)", before)
	}
}
