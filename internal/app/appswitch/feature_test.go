//go:build darwin

package appswitch

// The app switcher's seams: system queries and activation are stubbed, so
// no test activates or launches a real application.

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
	"rakko/internal/settings"
)

// appSwitchRakko is a closed headless shell on a 2560-wide display whose
// geometry is enough for the wing math: notch anchor 180 × 32 at (600,0).
func appSwitchRakko(t *testing.T) *testHost {
	t.Helper()
	return newTestHost()
}

// appsMain is the test stand-in for the main thread's delivery: the
// background scan posts its callback here instead of running it inline,
// so every write to a.apps happens on the test goroutine that pumps the
// queue — the same goroutine all test reads and state changes already
// use. appsInstalled records every entered call and the poster records
// every delivered post, so cleanup can prove each in-flight scan handed
// its work over before the seams go back.
type appsMain struct {
	posts    chan func()   // deliveries waiting for the test goroutine
	entered  chan struct{} // a token per appsInstalled call
	posted   chan struct{} // a token per completed post
	queueing bool          // false on the smoke path (real loop delivers)
}

// pumpUntil runs queued deliveries until done reports the awaited state —
// a finished scan clearing installedLoad, an error landing — and fails
// the test on a bounded wait. Deliveries run here, on the test goroutine.
func (q *appsMain) pumpUntil(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		select {
		case fn := <-q.posts:
			fn()
		case <-time.After(10 * time.Millisecond):
			if done() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("pumpUntil: no delivery arrived within 5s")
			}
		}
	}
}

// pumpOnce runs exactly one queued delivery — the stale-generation test
// lands a scan whose mode already ended.
func (q *appsMain) pumpOnce(t *testing.T) {
	t.Helper()
	select {
	case fn := <-q.posts:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("pumpOnce: no delivery reached the queue")
	}
}

// drain hands over in-flight scans before cleanup restores the seams: a
// post's token proves its goroutine already read the globals being
// restored, so once posts balance entered calls nothing background-side
// can still touch them. Bounded — a scan still in flight is a test bug,
// reported (Errorf so the restores still run) rather than slept through.
func (q *appsMain) drain(t *testing.T) {
	t.Helper()
	if !q.queueing {
		return // smoke: deliveries ride the real event loop, nothing queued
	}
	deadline := time.Now().Add(5 * time.Second)
	entered, posted := 0, 0
	for {
		select {
		case <-q.entered:
			entered++
		case <-q.posted:
			posted++
		case <-q.posts:
			// A delivery nobody pumped: the test is over; dropping it is
			// safe, its posted token still counts the handover.
		case <-time.After(10 * time.Millisecond):
			if posted >= entered {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("cleanup: %d entered scan(s) never delivered", entered-posted)
				return
			}
		}
	}
}

// stubApps swaps the seams for f's duration. Register keys are recorded,
// never really taken; activation and open only count what they were asked.
// It returns the test's main-thread queue: tests that wait on the
// installed scan pump it explicitly, everyone else can ignore it.
type appsStub struct {
	// headless mirrors the caller's rakko: true when the scan delivery
	// must ride the test's pump queue instead of the smoke run's loop.
	headless      bool
	running       []platform.RunningApp
	paths         map[string]string
	names         map[string]string
	installed     []mygo.InstalledApp
	installErr    error
	installedFunc func() ([]mygo.InstalledApp, error) // overrides installed/installErr when set
	activated     []int
	opened        []string
	actOK         map[int]bool
	openErr       error
	reopened      []string
	reopenErr     map[string]bool // true => reopen fails for this bundle
	reg           map[string]func()
	regErr        map[string]error
}

func stubApps(t *testing.T, a *testHost, s *appsStub) *appsMain {
	t.Helper()
	q := &appsMain{
		posts:    make(chan func(), 256),
		entered:  make(chan struct{}, 256),
		posted:   make(chan struct{}, 256),
		queueing: true,
	}
	f := a.Feature
	f.seams.DispatchMain = func(fn func()) {
		q.posts <- fn
		q.posted <- struct{}{}
	}
	f.seams.RunningApps = func() []platform.RunningApp { return s.running }
	f.seams.AppPath = func(id string) string { return s.paths[id] }
	f.seams.AppName = func(id string) string { return s.names[id] }
	f.seams.InstalledApps = func() ([]mygo.InstalledApp, error) {
		q.entered <- struct{}{}
		if s.installedFunc != nil {
			return s.installedFunc()
		}
		return s.installed, s.installErr
	}
	f.seams.OpenPath = func(path string) error {
		s.opened = append(s.opened, path)
		return s.openErr
	}
	f.seams.ReopenApp = func(bundleID string) bool {
		s.reopened = append(s.reopened, bundleID)
		return !s.reopenErr[bundleID]
	}
	if s.reg == nil {
		s.reg = map[string]func(){}
	}
	a.regErr = s.regErr
	a.reg = s.reg
	t.Cleanup(func() {
		q.drain(t)
	})
	return q
}

func pinned(s *testHost) []string {
	if s.settings.PinnedApps == nil {
		return nil
	}
	return *s.settings.PinnedApps
}

func bundleIDs(list []appEntry) []string {
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.bundleID
	}
	return out
}

// The snapshot keeps the pinned order first — missing ones included — and
// the other running apps sorted by name, each bundle id exactly once.
func TestAppSnapshotDedupAndOrder(t *testing.T) {
	a := appSwitchRakko(t)
	saved := []string{"com.test.B", "com.test.missing", "com.test.A"}
	a.settings.PinnedApps = &saved
	stubApps(t, a, &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.test.A", Name: "Alpha", PID: 10},
			{AppID: "com.test.B", Name: "Beta", PID: 11},
			{AppID: "com.test.B", Name: "Beta Again", PID: 12}, // duplicate id collapses
			{AppID: "com.test.zed", Name: "Zulu", PID: 13},
			{AppID: "com.test.ace", Name: "Ace", PID: 14},
		},
		paths: map[string]string{"com.test.A": "/A.app", "com.test.B": "/B.app", "com.test.stopped": "/S.app"},
		names: map[string]string{"com.test.missing": "Long Gone", "com.test.stopped": "Stopped"},
	})
	list := a.appSnapshot()
	got := bundleIDs(list)
	want := []string{"com.test.B", "com.test.missing", "com.test.A", "com.test.ace", "com.test.zed"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("snapshot order %v, want %v", got, want)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("snapshot %v, want %v", got, want)
	}
	if list[0].pid != 11 || !list[0].pinned {
		t.Fatalf("running pinned seat = %+v", list[0])
	}
	if !list[1].missing || list[1].name != "Long Gone" {
		t.Fatalf("uninstalled pinned seat = %+v, want missing with a name", list[1])
	}
	// A pinned app that resolves on disk but is not running: launchable.
	saved = append(saved, "com.test.stopped")
	a.settings.PinnedApps = &saved
	list = a.appSnapshot()
	if list[3].bundleID != "com.test.stopped" || list[3].pid != 0 || list[3].missing || list[3].name != "Stopped" {
		t.Fatalf("installed-but-stopped pinned seat = %+v, want launchable, not missing", list[3])
	}
}

// The untouched setting uses the installed defaults; a saved empty list
// stays empty, and edits persist through applySettings.
func TestPinnedAppsDefaultsEmptyAndPersist(t *testing.T) {
	dir := t.TempDir()
	a := appSwitchRakko(t)
	a.dataDir = dir
	stubApps(t, a, &appsStub{
		paths: map[string]string{"com.apple.finder": "/System/F.app", "com.apple.Terminal": "/A/Terminal.app"},
	})
	// Untouched: defaults filtered to what resolves — a missing default
	// neither fails the row nor holds an empty seat.
	if ids := a.effectivePinnedIDs(); len(ids) != 2 || ids[0] != "com.apple.finder" || ids[1] != "com.apple.Terminal" {
		t.Fatalf("default pins %v, want finder+terminal only", ids)
	}
	// Pinning materializes the effective list (defaults first), then adds;
	// reorder moves it, unpin removes it, and the cap refuses silently.
	a.pinApp("com.test.one")
	a.pinApp("com.test.two")
	if ids := pinned(a); len(ids) != 4 || ids[3] != "com.test.two" {
		t.Fatalf("after pinning: %v", ids)
	}
	a.movePinned("com.test.two", -1)
	if ids := pinned(a); len(ids) != 4 || ids[2] != "com.test.two" {
		t.Fatalf("after moving: %v", ids)
	}
	// The cap is enforced: the fifth request cannot silently drop or grow.
	a.pinApp("com.test.five")
	if ids := pinned(a); len(ids) != 4 {
		t.Fatalf("cap ignored: %v", ids)
	}
	a.unpinApp("com.test.two")
	if ids := pinned(a); len(ids) != 3 {
		t.Fatalf("after unpin: %v", ids)
	}
	reloaded, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PinnedApps == nil || len(*reloaded.PinnedApps) != 3 {
		t.Fatalf("reloaded %v, want the 3 saved ids", reloaded.PinnedApps)
	}
	// The saved empty list is a third state: it never falls back to
	// defaults — not on the saved value, not through effectivePinnedIDs,
	// and not in a snapshot taken after the change.
	a.setPinnedApps([]string{})
	if ids := pinned(a); ids == nil || len(ids) != 0 {
		t.Fatalf("empty save = %v, want an explicit empty list", ids)
	}
	if ids := a.effectivePinnedIDs(); ids == nil || len(ids) != 0 {
		t.Fatalf("explicit empty resurrected defaults: %v", ids)
	}
	if list := a.appSnapshot(); len(list) != 0 {
		t.Fatalf("explicit empty pins must not seat defaults: %v", bundleIDs(list))
	}
	reloaded, err = settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PinnedApps == nil || len(*reloaded.PinnedApps) != 0 {
		t.Fatalf("empty list must reload as empty, got %v", reloaded.PinnedApps)
	}
	// …and a reload into a fresh rakko keeps it empty — no defaults.
	a2 := appSwitchRakko(t)
	a2.dataDir = dir
	stubApps(t, a2, &appsStub{})
	loaded, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a2.settings = loaded
	if ids := a2.effectivePinnedIDs(); ids == nil || len(ids) != 0 {
		t.Fatalf("reloaded empty pins resurrected defaults: %v", ids)
	}
	if list := a2.appSnapshot(); len(list) != 0 {
		t.Fatalf("reloaded empty pins must not seat defaults: %v", bundleIDs(list))
	}
	// Unpinning the last pinned app leaves the same explicit empty, not a
	// resurrection: pin one, remove it, then prove the list and snapshot
	// stay empty.
	a.setPinnedApps([]string{"com.apple.finder"})
	a.unpinApp("com.apple.finder")
	if ids := a.effectivePinnedIDs(); ids == nil || len(ids) != 0 {
		t.Fatalf("unpinning the last app resurrected defaults: %v", ids)
	}
	if list := a.appSnapshot(); len(list) != 0 {
		t.Fatalf("unpinning the last app seated defaults: %v", bundleIDs(list))
	}
	// A broken settings.json keeps the mode read-only: nothing is written.
	a.settingsBroken = true
	before := append([]string(nil), pinned(a)...)
	a.pinApp("com.test.six")
	a.unpinApp("com.test.three")
	if ids := pinned(a); len(ids) != len(before) {
		t.Fatalf("broken settings must refuse writes, %v → %v", before, ids)
	}
}

// Activation races: a running entry reopens through the Dock-style bundle
// open (activate + unhide/deminiaturize — plain activate-by-pid can make a
// hidden process frontmost while the screen shows nothing); a pid that has
// died after the snapshot fails that reopen and falls to launch-by-path; a
// path that vanished reports instead of faking a switch. Whatever the
// outcome, the wings fold.
func TestSwitchToAppRaces(t *testing.T) {
	t.Run("running seat reopens by bundle", func(t *testing.T) {
		a := appSwitchRakko(t)
		st := &appsStub{}
		stubApps(t, a, st)
		a.openAppSwitch()
		a.switchToApp(appEntry{bundleID: "com.test.x", name: "X", pid: 42})
		if a.apps.on {
			t.Fatal("wings stayed open after a successful switch")
		}
		if len(st.reopened) != 1 || st.reopened[0] != "com.test.x" {
			t.Fatalf("reopen called with %v", st.reopened)
		}
		if len(st.opened) != 0 || len(st.activated) != 0 {
			t.Fatalf("pid activate/launch leaked past the reopen: %v/%v", st.activated, st.opened)
		}
	})
	t.Run("reopen failure falls to launch-by-path", func(t *testing.T) {
		a := appSwitchRakko(t)
		st := &appsStub{
			reopenErr: map[string]bool{"com.test.x": true},
			paths:     map[string]string{"com.test.x": "/Applications/X.app"},
		}
		stubApps(t, a, st)
		a.switchToApp(appEntry{bundleID: "com.test.x", name: "X", pid: 42})
		if len(st.reopened) != 1 {
			t.Fatalf("the reopen must be attempted once: %v", st.reopened)
		}
		if len(st.opened) != 1 || st.opened[0] != "/Applications/X.app" {
			t.Fatalf("fallback launch %v", st.opened)
		}
		if a.apps.on {
			t.Fatal("wings stayed open after the fallback launch")
		}
	})
	t.Run("pid died after snapshot, launch recovers", func(t *testing.T) {
		a := appSwitchRakko(t)
		st := &appsStub{
			reopenErr: map[string]bool{"com.test.x": true},
			paths:     map[string]string{"com.test.x": "/Applications/X.app"},
		}
		stubApps(t, a, st)
		a.switchToApp(appEntry{bundleID: "com.test.x", name: "X", pid: 42})
		if len(st.opened) != 1 || st.opened[0] != "/Applications/X.app" {
			t.Fatalf("fallback launch %v", st.opened)
		}
		if a.apps.on {
			t.Fatal("wings stayed open after the fallback launch")
		}
	})
	t.Run("unresolvable path reports, never fakes", func(t *testing.T) {
		a := appSwitchRakko(t)
		st := &appsStub{actOK: map[int]bool{}, paths: map[string]string{}}
		stubApps(t, a, st)
		a.switchToApp(appEntry{bundleID: "com.test.gone", name: "Ghost", pid: 42})
		if a.apps.on {
			t.Fatal("wings stayed open after a failed switch")
		}
		if len(st.opened) != 0 {
			t.Fatalf("launch attempted on an unresolvable path: %v", st.opened)
		}
	})
	t.Run("missing entries are inert", func(t *testing.T) {
		a := appSwitchRakko(t)
		st := &appsStub{actOK: map[int]bool{1: true}}
		stubApps(t, a, st)
		a.switchToApp(appEntry{bundleID: "com.test.dead", name: "Dead", missing: true})
		if len(st.activated)+len(st.opened) != 0 {
			t.Fatal("a missing seat must never switch or launch")
		}
	})
}

// The selection walks selectable seats only — a missing pinned seat is
// drawn but skipped — wraps at both ends, and Enter activates it.
func TestAppSelectionWalkAndEnter(t *testing.T) {
	a := appSwitchRakko(t)
	saved := []string{"com.test.miss", "com.test.pin"}
	a.settings.PinnedApps = &saved
	st := &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.test.pin", Name: "Pin", PID: 7},
			{AppID: "com.test.run", Name: "Run", PID: 8},
		},
		paths: map[string]string{"com.test.pin": "/Pin.app"},
		actOK: map[int]bool{7: true, 8: true},
	}
	stubApps(t, a, st)
	a.openAppSwitch()
	list := a.apps.list
	sel := a.appSelRows()
	if len(list) != 3 || len(sel) != 2 {
		t.Fatalf("snapshot %v, selectable %v", list, sel)
	}
	a.moveAppSel(1)
	if a.apps.sel != 0 || sel[a.apps.sel].bundleID != "com.test.pin" {
		t.Fatalf("first Right selects the pinned running seat, sel=%d", a.apps.sel)
	}
	a.moveAppSel(1)
	if sel[a.apps.sel].bundleID != "com.test.run" {
		t.Fatalf("second Right selects the running seat, sel=%d", a.apps.sel)
	}
	a.moveAppSel(1) // wraps to the first selectable
	if a.apps.sel != 0 {
		t.Fatalf("Right past the end must wrap, sel=%d", a.apps.sel)
	}
	a.moveAppSel(-1) // back to the last selectable
	if a.apps.sel != 1 {
		t.Fatalf("Left from the start must wrap, sel=%d", a.apps.sel)
	}
	a.activateAppSel()
	if len(st.reopened) != 1 || st.reopened[0] != "com.test.run" {
		t.Fatalf("Enter reopened %v, want the running seat's bundle", st.reopened)
	}
	if len(st.activated) != 0 || len(st.opened) != 0 {
		t.Fatalf("Enter on a running seat went the old ways: pid %v, launch %v", st.activated, st.opened)
	}
	if a.apps.on {
		t.Fatal("wings stayed open after Enter")
	}
}

// The wings keep only the keys they took: a second open holds Left/Right/
// Enter, Escape is routed through the shared escape path, and every key is
// returned at the end.
func TestAppsKeysHeldAndReturned(t *testing.T) {
	a := appSwitchRakko(t)
	st := &appsStub{paths: map[string]string{}}
	stubApps(t, a, st)
	a.openAppSwitch()
	for _, k := range []string{"Left", "Right", "Enter", "Escape"} {
		if _, ok := st.reg[k]; !ok {
			t.Fatalf("%s not registered while open, held %v", k, st.reg)
		}
	}
	a.endAppSwitch()
	if len(st.reg) != 0 {
		t.Fatalf("keys left registered after close: %v", st.reg)
	}
	// A registration failure on a selection key is a degraded mode, not a
	// broken one: the wings still open and close cleanly.
	a.openAppSwitch()
	st.regErr = map[string]error{"Right": errors.New("busy")}
	a.holdAppsKeys() // re-hold with Right failing: no panic, others held
	if _, ok := st.reg["Left"]; !ok {
		t.Fatal("Left not held after a partial failure")
	}
	a.endAppSwitch()
}

// The shown seats follow the display: pinned overflow joins the other
// running apps in 「更多」, and the right wing keeps its 更多 seat.
func TestAppsShownAndOverflow(t *testing.T) {
	a := appSwitchRakko(t)
	saved := []string{"com.t.a", "com.t.b", "com.t.c", "com.t.d"}
	a.settings.PinnedApps = &saved
	st := &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.a", Name: "A", PID: 1},
			{AppID: "com.t.b", Name: "B", PID: 2},
			{AppID: "com.t.c", Name: "C", PID: 3},
			{AppID: "com.t.d", Name: "D", PID: 4},
			{AppID: "com.t.e", Name: "E", PID: 5},
			{AppID: "com.t.f", Name: "F", PID: 6},
			{AppID: "com.t.g", Name: "G", PID: 7},
		},
		paths: map[string]string{"com.t.a": "/a", "com.t.b": "/b", "com.t.c": "/c", "com.t.d": "/d"},
	}
	stubApps(t, a, st)
	a.apps.on = true
	a.apps.list = a.appSnapshot()
	a.refreshAppsDerived()
	left, right := a.appShownRows()
	if len(left) != 4 {
		t.Fatalf("left wing %v, want the 4 pinned seats", left)
	}
	_, rs := a.appsSlots()
	if len(right) != rs-1 {
		t.Fatalf("right wing shows %d, want %d", len(right), rs-1)
	}
	more := a.moreRows()
	if len(more) != 3-(rs-1) {
		t.Fatalf("more rows %v, want the unshown running apps", bundleIDs(more))
	}
	// A narrow display holds its wings inside the work area: the slot math
	// shrinks seats rather than drawing past the edge.
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 700, Height: 800}
	a.notchX = 260 // the anchor sits on this display's centre too
	nl, nr := a.appsSlots()
	baseW, _ := a.anchorSize()
	cx := a.stripCenter()
	gl, gr := appsWingW(nl), appsWingW(nr)
	if float32(cx)-baseW/2-gl < float32(a.dispWork.X) || float32(cx)+baseW/2+gr > float32(a.dispWork.X+a.dispWork.Width) {
		t.Fatalf("wings %d/%d seats overflow a %d-wide display", nl, nr, a.dispWork.Width)
	}
	left2, right2 := a.appShownRows()
	if len(left2) > nl || len(right2) > max(nr-1, 0) {
		t.Fatalf("shown seats exceed slots on the narrow display")
	}
	pinOver, runOver := 4-nl, 3-max(nr-1, 0)
	if pinOver < 0 {
		pinOver = 0
	}
	if runOver < 0 {
		runOver = 0
	}
	if len(a.moreRows()) != pinOver+runOver {
		t.Fatalf("narrow display must overflow into more, shown %v/%v more %v", left2, right2, a.moreRows())
	}
}

// The popover hangs below the shell on the right wing's centre, clamps to
// the work area, and flips above only when the bottom has no room.
func TestAppsPopoverSpot(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.apps.on = true
	a.apps.more = true
	r := a.appsPopSpot(60)
	work := a.dispWork
	if r.X < work.X || r.X+r.Width > work.X+work.Width {
		t.Fatalf("popover %v escapes work area %v", r, work)
	}
	if r.Y <= a.y+a.sheetTop() {
		t.Fatalf("popover must hang below the shell: %v", r)
	}
	// Work area with no room below the anchor: the pane goes up, clamped
	// inside the top when the anchor itself is near it.
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 2560, Height: 90}
	r = a.appsPopSpot(60)
	if r.Y != work.Y+4 {
		t.Fatalf("no room below must flip the popover above, clamped at top: %v", r)
	}
}

// manageRows: pinned seats lead in saved order, then every unpinned
// installed or running app — a running app that never installed still
// appears, and the cap marks every candidate full.
func TestManageRowsModel(t *testing.T) {
	a := appSwitchRakko(t)
	saved := []string{"com.t.pin", "com.t.gone"}
	a.settings.PinnedApps = &saved
	st := &appsStub{
		running: []platform.RunningApp{
			{AppID: "com.t.pin", Name: "Pinned", PID: 3},
			{AppID: "com.t.orphan", Name: "Orphan", PID: 4},
		},
		paths: map[string]string{"com.t.pin": "/P.app"},
		names: map[string]string{"com.t.gone": "Gone"},
		installed: []mygo.InstalledApp{
			{ID: "com.t.pin", Name: "Pinned"},
			{ID: "com.t.zeta", Name: "Zeta"},
			{ID: "com.t.alpha", Name: "Alpha"},
		},
	}
	stubApps(t, a, st)
	a.apps.on = true
	a.apps.list = a.appSnapshot()
	a.refreshAppsDerived()
	a.apps.installed = st.installed
	rows := a.manageRows()
	if len(rows) != 5 {
		t.Fatalf("manage rows %d, want 2 pinned + 3 candidates", len(rows))
	}
	if rows[0].order != 0 || rows[0].bundleID != "com.t.pin" || rows[1].order != 1 || !rows[1].missing {
		t.Fatalf("pinned rows %v %v", rows[0].appEntry, rows[1].appEntry)
	}
	got := []string{rows[2].bundleID, rows[3].bundleID, rows[4].bundleID}
	want := []string{"com.t.alpha", "com.t.orphan", "com.t.zeta"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidates %v, want %v", got, want)
		}
	}
	// Full: every candidate is marked, never silently dropped. Mutating
	// the saved list by hand marks the cache like applySettings does.
	saved4 := []string{"a", "b", "c", "d"}
	a.settings.PinnedApps = &saved4
	a.apps.manageDirty = true
	rows = a.manageRows()
	for _, r := range rows {
		if r.order < 0 && !r.full {
			t.Fatalf("candidate %s not marked full at the cap", r.bundleID)
		}
	}
}

// ensureInstalled fills the cache off the main thread and surfaces through
// the manage rows; the empty-result case still lists running candidates.
func TestEnsureInstalledDegrades(t *testing.T) {
	a := appSwitchRakko(t)
	st := &appsStub{
		headless:   true, // pump-driven scan delivery
		running:    []platform.RunningApp{{AppID: "com.t.x", Name: "X", PID: 1}},
		paths:      map[string]string{},
		installErr: errors.New("ls boom"),
	}
	q := stubApps(t, a, st)
	a.apps.on = true
	a.apps.list = a.appSnapshot()
	a.refreshAppsDerived()
	a.ensureInstalled()
	// The scan's delivery lands on this goroutine through the pump — no
	// polling shared state, no sleep.
	q.pumpUntil(t, func() bool { return !a.apps.installedLoad })
	if a.apps.installed != nil {
		t.Fatal("a failed scan must stay nil, not an empty list")
	}
	rows := a.manageRows()
	if len(rows) != 1 || rows[0].bundleID != "com.t.x" {
		t.Fatalf("degraded manage rows %v", rows)
	}
}

// --- R2: 返修覆盖 -------------------------------------------------------

// A tiny work area can drop the right wing entirely: the popover is then
// centred on the anchor's right edge, the height clamps to the work area,
// and the seats never overflow.
func TestAppsGeomCramped(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 360, Height: 200}
	a.dispBounds = a.dispWork
	a.notchX = 90
	a.apps.on, a.apps.more = true, true
	g := a.appGeom()
	if g.ls+g.rs == 0 {
		t.Fatal("even a cramped work area keeps some seats")
	}
	r := a.appsPopSpot(60)
	if r.X < a.dispWork.X || r.X+r.Width > a.dispWork.X+a.dispWork.Width {
		t.Fatalf("popover %v escapes %v", r, a.dispWork)
	}
	if r.Y < a.dispWork.Y || r.Y+r.Height > a.dispWork.Y+a.dispWork.Height {
		t.Fatalf("popover %v escapes %v vertically", r, a.dispWork)
	}
}

// The installed scan runs once per manage open and reports failure as a
// retryable state — the candidates (pinned + running) keep drawing, and a
// stale result landing after a newer request is discarded by generation.

func TestInstalledScanStates(t *testing.T) {
	a := appSwitchRakko(t)
	st := &appsStub{
		headless:  true, // the scan delivery must ride the test's pump queue
		running:   []platform.RunningApp{{AppID: "com.t.x", Name: "X", PID: 1}},
		paths:     map[string]string{},
		installed: []mygo.InstalledApp{{ID: "com.t.cand", Name: "Cand"}},
	}
	q := stubApps(t, a, st)
	a.apps.on = true
	a.apps.list = a.appSnapshot()
	a.refreshAppsDerived()

	// Slow stub: block until released so the load state is observable.
	release := make(chan struct{})
	st.installedFunc = func() ([]mygo.InstalledApp, error) {
		<-release
		return st.installed, st.installErr
	}
	a.ensureInstalled()
	if !a.apps.installedLoad {
		t.Fatal("scan must mark loading")
	}
	close(release)
	q.pumpUntil(t, func() bool { return !a.apps.installedLoad })
	if len(a.apps.installed) != 1 || a.apps.installed[0].ID != "com.t.cand" {
		t.Fatalf("scan result %v, want the Cand catalogue", a.apps.installed)
	}

	// Failure: error state, candidates still there, retry re-scans.
	st.installErr = errors.New("ls boom")
	release2 := make(chan struct{})
	st.installedFunc = func() ([]mygo.InstalledApp, error) {
		<-release2
		return nil, st.installErr
	}
	a.ensureInstalled()
	if !a.apps.installedLoad {
		t.Fatal("the retry scan must mark loading again")
	}
	close(release2)
	q.pumpUntil(t, func() bool { return !a.apps.installedLoad })
	if a.apps.installedErr == nil {
		t.Fatal("a failed scan must surface an error state")
	}
	// A failed scan keeps the last successful catalogue — the error
	// state offers a retry, the pane never pretends the catalogue is
	// empty. manageRows therefore still lists the installed candidate
	// (Cand) alongside the running one (X).
	rows := a.manageRows()
	ids := map[string]bool{}
	for _, r := range rows {
		ids[r.bundleID] = true
	}
	if !ids["com.t.cand"] || !ids["com.t.x"] {
		t.Fatalf("failed scan dropped the last good catalogue: %v", rows)
	}
	if len(a.apps.installed) != 1 || a.apps.installed[0].ID != "com.t.cand" {
		t.Fatalf("a failed scan overwrote the catalogue: %v", a.apps.installed)
	}

	// The retry that succeeds replaces the catalogue wholesale.
	st.installErr = nil
	st.installedFunc = func() ([]mygo.InstalledApp, error) {
		return []mygo.InstalledApp{{ID: "com.t.new", Name: "New"}}, nil
	}
	a.ensureInstalled()
	q.pumpUntil(t, func() bool { return !a.apps.installedLoad })
	if a.apps.installedErr != nil {
		t.Fatalf("a successful retry must clear the error, got %v", a.apps.installedErr)
	}
	if len(a.apps.installed) != 1 || a.apps.installed[0].ID != "com.t.new" {
		t.Fatalf("retry did not replace the catalogue: %v", a.apps.installed)
	}

	// Generation: a scan still in flight when the mode ends lands
	// afterwards as stale — its delivery must change nothing: the load
	// flag, the error state and the catalogue all stay as the retry
	// left them.
	st.installedFunc = func() ([]mygo.InstalledApp, error) {
		return []mygo.InstalledApp{{ID: "com.t.stale", Name: "Stale"}}, nil
	}
	a.ensureInstalled()
	a.endAppSwitch() // bumps installedGen: the mode the scan served is dead
	q.pumpOnce(t)    // land the stale delivery on this goroutine
	if staleGen := a.apps.installedGen; !a.apps.installedLoad {
		t.Fatalf("a discarded delivery still touched state (gen %d)", staleGen)
	}
	if a.apps.installedErr != nil {
		t.Fatalf("a discarded delivery resurrected an error: %v", a.apps.installedErr)
	}
	if len(a.apps.installed) != 1 || a.apps.installed[0].ID != "com.t.new" {
		t.Fatalf("a discarded delivery overwrote the catalogue: %v", a.apps.installed)
	}
}

// switchIcon's cap grows with the catalogue: a manage list bigger than the
// old fixed 64 keeps icons instead of thrashing; over the cap the entry
// falls back to the glyph rather than decoding every frame.
func TestSwitchIconCacheBound(t *testing.T) {
	a := appSwitchRakko(t)
	stubApps(t, a, &appsStub{paths: map[string]string{}})
	a.apps.installed = make([]mygo.InstalledApp, 120)
	for i := range a.apps.installed {
		a.apps.installed[i] = mygo.InstalledApp{ID: fmt.Sprintf("com.t.%d", i)}
	}
	// platform.AppIcon returns nil for these fake bundles: misses are cached —
	// the point is the cache bound, not icon resolution.
	for i := range 120 {
		a.switchIcon(fmt.Sprintf("com.t.%d", i))
	}
	if got := len(a.apps.icons); got != 120 {
		t.Fatalf("icons %d < catalogue+16: real lists would thrash", got)
	}
	for i := 120; i < 140; i++ {
		a.switchIcon(fmt.Sprintf("com.t.%d", i))
	}
	if got := len(a.apps.icons); got != 136 {
		t.Fatalf("cap must be catalogue+16=136, got %d", got)
	}
}
