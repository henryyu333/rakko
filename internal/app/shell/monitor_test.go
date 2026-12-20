//go:build darwin

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	appclipboard "rakko/internal/app/clipboard"
	appfileops "rakko/internal/app/fileops"
	appnote "rakko/internal/app/note"
	apptools "rakko/internal/app/tools"
	appusage "rakko/internal/app/usage"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/internal/weekly"
)

// monitorRakko is a headless rakko with just enough geometry for the
// pointer zones. No timers, windows or modules run.
// clipboardPending gives a the recorder with one unreadable change pending
// at now: the condition the monitor's fast cadence and deadline cover.
func clipboardPending(a *rakko, now time.Time) {
	if a.store == nil {
		a.store = &store.Store{}
	}
	board := &copyEventReader{}
	old := launchSeams.ClipboardSeams
	launchSeams.ClipboardSeams = func() appclipboard.Seams { return appclipboard.Seams{Reader: board} }
	a.clip = appclipboard.NewWithSeams(a, launchSeams.ClipboardSeams())
	launchSeams.ClipboardSeams = old
	board.serial++
	a.clip.Tick(now)
	if !a.clip.Pending() {
		panic("the clipboard change did not stay pending")
	}
}

func monitorRakko() *rakko {
	a := &rakko{
		settings:   settings.Default(),
		dispBounds: mygo.Rectangle{X: 0, Y: 0, Width: 1470, Height: 956},
	}
	a.x, a.y = 455, 0
	a.notchX, a.notchY, a.notchW, a.notchH, a.hasNotch = 700, 0, 200, 32, true
	return a
}

type weeklyPageStub struct{ fakePage }

func (weeklyPageStub) id() pageID { return pageWeekly }

type usagePageStub struct{ fakePage }

func (usagePageStub) id() pageID { return pageUsage }

func TestMonitorActiveConditionsEnterCadence(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		set  func(*rakko)
	}{
		{"panel-visible", func(a *rakko) { a.visible = true }},
		{"panel-opening", func(a *rakko) { a.fx.openK = 0.5 }},
		{"panel-spring", func(a *rakko) { a.animationStart = now.Add(-time.Millisecond) }},
		{"panel-fade", func(a *rakko) { a.closeAt = now.Add(-10 * time.Millisecond) }},
		{"drag-active", func(a *rakko) { a.dragging = true }},
		{"button-held", func(a *rakko) { a.ownPress = true }},
		{"island-gesture", func(a *rakko) { a.islandPress.active = true }},
		{"peek", func(a *rakko) { a.peeking = true }},
		{"feedback", func(a *rakko) { a.fb.drawn = true }},
		{"app-switcher", func(a *rakko) { a.appSwitch().SetStateForTest(true, false, false, -1) }},
		{"live-activity", func(a *rakko) { a.live.shown = true }},
		{"snap-session", func(a *rakko) { a.snap.armed = true }},
		{"drop-zone", func(a *rakko) { a.trayFeature().SetZoneOnForTest(true) }},
		{"basket", func(a *rakko) { a.trayFeature().SetBasketForTest(true, false, false, "") }},
		{"pins", func(a *rakko) { a.pins = []*pinItem{{pressed: true}} }},
		{"pet", func(a *rakko) { a.companionFeature().SetPressingForTest(true) }},
		{"pet-return-zone", func(a *rakko) { a.companionFeature().SetReturningForTest(true) }},
		{"converter", func(a *rakko) { a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now(), "", 0, 1, false) }},
		{"usage-page", func(a *rakko) {
			a.visible, a.level, a.tab = true, 2, pageUsage
			a.usage = newUsageForTest(a, appusage.Deps{})
			a.registerPage(&usagePageStub{fakePage{on: true}})
		}},
		{"weekly-page", func(a *rakko) {
			a.visible, a.level, a.tab = true, 2, pageWeekly
			a.weekly = apptools.NewWeekly(a, apptools.WeeklyDeps{}, nil, nil)
			a.registerPage(&weeklyPageStub{fakePage{on: true}})
		}},
		{"clipboard-pending", func(a *rakko) { clipboardPending(a, now) }},
		{"pointer-near", func(a *rakko) { a.pointerNear = true }},
	}
	if got, want := len(cases), len(monitorActiveConditions); got != want {
		t.Fatalf("condition table has %d cases, scheduler has %d conditions", got, want)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := monitorRakko()
			c.set(a)
			if !a.monitorActive(now) {
				t.Fatalf("%s did not enter the active cadence: %v", c.name, a.monitorActiveNames(now))
			}
			if d := a.monitorDelay(now); d > pointerInterval || d < 0 {
				t.Fatalf("%s cadence = %v, want %v", c.name, d, pointerInterval)
			}
			found := false
			for _, n := range a.monitorActiveNames(now) {
				found = found || n == c.name
			}
			if !found {
				t.Fatalf("%s missing from %v", c.name, a.monitorActiveNames(now))
			}
		})
	}
}

func TestMonitorIdleHasNoCadence(t *testing.T) {
	old := launchSeams.DragLeftDown
	launchSeams.DragLeftDown = func() bool { return false }
	t.Cleanup(func() { launchSeams.DragLeftDown = old })
	a := monitorRakko()
	if names := a.monitorActiveNames(time.Now()); len(names) != 0 {
		t.Fatalf("an untouched rakko is active: %v", names)
	}
	if d := a.monitorDelay(time.Now()); d != time.Second {
		t.Fatalf("idle fallback = %v, want 1s", d)
	}
}

// TestMonitorPointerNearWakes drives the pointer event path: far away is
// idle, the notch hot zone switches the cadence on, leaving it switches
// back off.
func TestMonitorPointerNearWakes(t *testing.T) {
	oldCursor := launchSeams.CursorPoint
	t.Cleanup(func() { launchSeams.CursorPoint = oldCursor })
	// The probe drives the pointer path only; the live hardware button
	// would otherwise wake the cadence on its own.
	oldDown := launchSeams.DragLeftDown
	launchSeams.DragLeftDown = func() bool { return false }
	t.Cleanup(func() { launchSeams.DragLeftDown = oldDown })
	a := monitorRakko()
	p := mygo.Point{X: 100, Y: 800}
	launchSeams.CursorPoint = func() mygo.Point { return p }
	a.pointerMoved()
	if a.monitorActive(time.Now()) {
		t.Fatalf("a far pointer must not wake the cadence: %v", a.monitorActiveNames(time.Now()))
	}
	p = mygo.Point{X: 800, Y: 10}
	a.pointerMoved()
	if !a.pointerNear || !a.monitorActive(time.Now()) {
		t.Fatalf("a pointer on the notch must wake the cadence")
	}
	p = mygo.Point{X: 100, Y: 800}
	a.pointerMoved()
	if a.pointerNear || a.monitorActive(time.Now()) {
		t.Fatalf("leaving the notch must return to idle: %v", a.monitorActiveNames(time.Now()))
	}
}

func TestMonitorDragAndClipboardSwitchToActive(t *testing.T) {
	now := time.Now()
	old := launchSeams.DragLeftDown
	t.Cleanup(func() { launchSeams.DragLeftDown = old })
	a := monitorRakko()
	launchSeams.DragLeftDown = func() bool { return true }
	if !a.monitorActive(now) {
		t.Fatal("a held button must keep the cadence")
	}
	launchSeams.DragLeftDown = func() bool { return false }
	clipboardPending(a, now)
	if !a.monitorActive(now) {
		t.Fatal("an unreadable clipboard change must keep the cadence")
	}
}

// TestMonitorDeadlines checks that every timed source reports its next due
// time into the one scheduler. Each case starts from a fresh rakko.
func TestMonitorDeadlines(t *testing.T) {
	now := time.Now()
	noteDir := t.TempDir()
	cases := []struct {
		name string
		set  func(*rakko)
		want time.Duration
	}{
		{"clipboard", func(a *rakko) {
			clipboardPending(a, now)
			a.modules = append(a.modules, clipboardModule{host: a})
		}, 100 * time.Millisecond},
		{"audio", func(a *rakko) {
			am := apptools.NewAudio(a, apptools.AudioSeams{})
			am.SetNext(now.Add(time.Second))
			a.modules = append(a.modules, audioModule{am})
		}, time.Second},
		{"power", func(a *rakko) {
			pm := apptools.NewPower(a, apptools.PowerSeams{})
			pm.SetNext(now.Add(2 * time.Second))
			a.modules = append(a.modules, powerModule{pm})
		}, 2 * time.Second},
		{"downloads", func(a *rakko) {
			dm := apptools.NewDownloads(a, apptools.DownloadsSeams{})
			dm.SetNext(now.Add(time.Second))
			a.modules = append(a.modules, downloadsModule{dm})
		}, time.Second},
		{"retention", func(a *rakko) { a.modules = append(a.modules, retentionModule{apptools.NewRetentionAt(a, now)}) }, apptools.RetentionCheck},
		{"ocr", func(a *rakko) {
			s, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			a.store = s
			if err := s.AddClipImage(testPNG(t), "com.example.Shot"); err != nil {
				t.Fatal(err)
			}
			f := captureTestFeature(t, a, nil)
			f.TickOCR(now)
			a.modules = append(a.modules, captureModule{host: a})
		}, 2 * time.Second},
		{"awake", func(a *rakko) {
			mountAwake(a, apptools.NewAwakeForTest(a))
			a.awakeWidget().SetState(platform.PowerAssertionID(1), false, 0, now.Add(5*time.Second))
			a.modules = append(a.modules, awakeModule{a.awakeWidget()})
		}, 5 * time.Second},
		{"leaving", func(a *rakko) {
			a.leaving = map[string]time.Time{"x": now.Add(-time.Second)}
			a.modules = append(a.modules, &leavingModule{host: a})
		}, 9 * time.Second},
		{"note", func(a *rakko) {
			a.dataDir = noteDir
			n, err := appnote.NewWithSeams(a, launchSeams.NoteSeams())
			if err != nil {
				t.Fatal(err)
			}
			if n == nil {
				t.Fatal("no note session")
			}
			n.SeedText("a")
			n.SetDraft("ab")
			n.Tick(now.Add(-time.Second))
			a.note = n
			a.modules = append(a.modules, noteModule{host: a})
		}, 0},
		{"rename", func(a *rakko) {
			a.fileopsFeature().SetRenameUndoForTest(0, now.Add(3*time.Second))
			a.modules = append(a.modules, fileopsModule{host: a})
		}, 3 * time.Second},
		{"now-playing-retry", func(a *rakko) {
			mountPlayer(a, apptools.NewNowPlayingForTest(a, platform.NowPlayingState{}))
			a.playerWidget().SetRetryAt(now.Add(4 * time.Second))
			a.modules = append(a.modules, nowPlayingModule{a.playerWidget()})
		}, 4 * time.Second},
		{"now-playing-position", func(a *rakko) {
			mountPlayer(a, apptools.NewNowPlayingForTest(a, platform.NowPlayingState{Playing: true}))
			a.playerWidget().SetStarted(true)
			a.playerWidget().SetPositionNext(now.Add(700 * time.Millisecond))
			a.visible = true
			a.modules = append(a.modules, nowPlayingModule{a.playerWidget()})
		}, 700 * time.Millisecond},
		{"weekly-sample", func(a *rakko) {
			a.settings.Weekly.AppStats = true
			f := apptools.NewWeekly(a, apptools.WeeklyDeps{}, nil, nil)
			f.SetSamplerForTest(weekly.NewSampler(nil, weekly.Probe{}))
			f.SetLastSampleForTest(now.Add(-time.Second))
			a.modules = append(a.modules, weeklyModule{f})
		}, weekly.SampleInterval - time.Second},
		{"status", func(a *rakko) { a.visible = true; a.status = "ok"; a.statusUntil = now.Add(3 * time.Second) }, 3 * time.Second},
		{"basket", func(a *rakko) {
			a.trayFeature().SetBasketForTest(true, false, false, "")
			a.trayFeature().SetBasketDeadlineForTest(now.Add(2 * time.Second))
		}, 2 * time.Second},
		{"snap-confirm", func(a *rakko) {
			a.snap.confirm = &snapConfirm{at: now.Add(500 * time.Millisecond), until: now.Add(2 * time.Second)}
		}, 500 * time.Millisecond},
		{"pin-hide", func(a *rakko) {
			a.pins = []*pinItem{{edge: pinLeft, expanded: true, leftAt: now.Add(-500 * time.Millisecond)}}
		}, pinHideDelay - 500*time.Millisecond},
		{"pet-happy", func(a *rakko) {
			f := a.companionFeature()
			f.SetPressingForTest(false)
			f.SetHappyUntilForTest(now.Add(4 * time.Second))
		}, 4 * time.Second},
		{"pet-sleepy", func(a *rakko) {
			f := a.companionFeature()
			f.SetPressingForTest(false)
			f.SetLastActivityForTest(now.Add(-time.Minute))
		}, 9 * time.Minute},
		{"update", func(a *rakko) { a.settings.AutoCheckUpdates = true; a.updateFeature().Tick(now) }, 10 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := monitorRakko()
			c.set(a)
			got := a.monitorDeadline(now)
			if got.IsZero() {
				t.Fatalf("%s reported no deadline", c.name)
			}
			d := got.Sub(now)
			if d < 0 {
				d = 0
			}
			// The OCR index sets its next pause when the recognition
			// finishes, a few milliseconds after now; the others arm a
			// fixed deadline.
			if c.name == "ocr" {
				// The stubbed recognizer finishes at once; only the real
				// clock between the tick and the finish remains.
				if d < 2*time.Second || d >= 2*time.Second+500*time.Millisecond {
					t.Fatalf("%s deadline = %v, want 2s after the finish", c.name, d)
				}
			} else if d != c.want {
				t.Fatalf("%s deadline = %v, want %v", c.name, d, c.want)
			}
		})
	}
}

// TestGatePollingFollowsMovement: the 10 ms gate poll runs only inside the
// window opened by a move event, and only while an overlay is on screen.
func TestGatePollingFollowsMovement(t *testing.T) {
	oldCursor := launchSeams.CursorPoint
	t.Cleanup(func() { launchSeams.CursorPoint = oldCursor })
	now := time.Now()
	gateMoveUntil.Store(now.Add(-time.Millisecond).UnixNano())
	if gateShouldPoll(now) {
		t.Fatal("an old move kept the gate poller awake")
	}
	a := monitorRakko()
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 100, Y: 800} }
	a.pointerMoved()
	if !gateShouldPoll(time.Now()) {
		t.Fatal("a fresh move did not open the poll window")
	}
	if gateShouldPoll(time.Now().Add(gatePollWindow + time.Millisecond)) {
		t.Fatal("the poll window did not close")
	}
}

// TestMonitorDeadlineTakesEarliest: the loop arms one timer at the earliest
// due item, not one timer per module.
func TestMonitorDeadlineTakesEarliest(t *testing.T) {
	now := time.Now()
	a := monitorRakko()
	clipboardPending(a, now)
	a.modules = append(a.modules, clipboardModule{host: a})
	am := apptools.NewAudio(a, apptools.AudioSeams{})
	am.SetNext(now.Add(time.Second))
	a.modules = append(a.modules, audioModule{am})
	a.pins = []*pinItem{{edge: pinLeft, expanded: true, leftAt: now.Add(-550 * time.Millisecond)}}
	if got := a.monitorDeadline(now).Sub(now); got != pinHideDelay-550*time.Millisecond {
		t.Fatalf("earliest deadline = %v, want the pin's %v", got, pinHideDelay-550*time.Millisecond)
	}
}

// TestPointerMovedFollowsDisplayOnlyWhenClosed: a closed rakko follows the
// pointer to another display; an open panel stays where it is, matching
// monitorDrag's rule.
func TestPointerMovedFollowsDisplayOnlyWhenClosed(t *testing.T) {
	oldDisplay, oldNotch, oldCursor := launchSeams.DisplayNearest, launchSeams.NotchRect, launchSeams.CursorPoint
	t.Cleanup(func() {
		launchSeams.DisplayNearest, launchSeams.NotchRect, launchSeams.CursorPoint = oldDisplay, oldNotch, oldCursor
	})
	launchSeams.DisplayNearest = func(p mygo.Point) mygo.Display {
		if p.X < 200 {
			return mygo.Display{ID: 1, Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: 200}}
		}
		return mygo.Display{ID: 2, Bounds: mygo.Rectangle{X: 200, Y: 0, Width: 200, Height: 200}}
	}
	launchSeams.NotchRect = func(int64) (int, int, int, int, bool) { return 0, 0, 0, 0, false }
	a := monitorRakko()
	a.dispID, a.dispBounds = 1, mygo.Rectangle{X: 0, Y: 0, Width: 200, Height: 200}
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 300, Y: 20} }
	a.pointerMoved()
	if a.dispID != 2 {
		t.Fatalf("closed rakko did not follow the pointer: dispID=%d", a.dispID)
	}
	a.visible = true
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 20, Y: 20} }
	a.pointerMoved()
	if a.dispID != 2 {
		t.Fatalf("open panel moved to another display: dispID=%d", a.dispID)
	}
}

// TestWakeAndTimerJobsBothRun: a timer wake and a wakeMonitor wake queued
// before the main thread runs must both execute, and the coalescing flag
// must return to false so later event wakes are not swallowed.
func TestWakeAndTimerJobsBothRun(t *testing.T) {
	a := monitorRakko()
	a.monitorStarted.Store(true)
	runs := 0
	a.monitorRunFn = func() { runs++ }
	var queued []func()
	a.wakeMainFn = func(fn func()) { queued = append(queued, fn) }
	a.postMain(func() { runs++ })
	a.wakeMonitor()
	if len(queued) != 2 {
		t.Fatalf("queued %d jobs, want timer + wake", len(queued))
	}
	for _, fn := range queued {
		fn()
	}
	if runs != 2 {
		t.Fatalf("ran %d jobs, want 2", runs)
	}
	if a.monitorWakeQueued.Load() {
		t.Fatal("monitorWakeQueued stayed true")
	}
}

func TestStayAwakeClosedPanelIdleCadence(t *testing.T) {
	oldDown := launchSeams.DragLeftDown
	launchSeams.DragLeftDown = func() bool { return false }
	t.Cleanup(func() { launchSeams.DragLeftDown = oldDown })

	now := time.Now()
	for _, tc := range []struct {
		name  string
		until time.Time
	}{
		{"timed", now.Add(time.Hour)},
		{"forever", time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := monitorRakko()
			mountAwake(a, apptools.NewAwakeForTest(a))
			a.awakeWidget().SetState(platform.PowerAssertionID(1), false, 0, tc.until)
			a.modules = append(a.modules, awakeModule{a.awakeWidget()})

			if a.monitorActive(now) {
				t.Fatalf("closed panel with stay-awake active stayed in 30ms cadence: %v", a.monitorActiveNames(now))
			}
			delay := a.monitorDelay(now)
			if delay < time.Second {
				t.Fatalf("closed panel with stay-awake delay = %v (%.1f Hz), want >= 1s (<= 1 Hz)", delay, 1/delay.Seconds())
			}

			// When panel is visible or an awake pin is expanded on desktop,
			// nextTick schedules 1s countdown updates (not 1h or 0).
			a.visible = true
			due := a.awakeWidget().NextTick(now)
			if due.IsZero() || due.Sub(now) > time.Second {
				t.Fatalf("visible panel awake nextTick = %v, want <= 1s", due.Sub(now))
			}
			a.visible = false
			a.pins = []*pinItem{{cardID: "awake", edge: pinFree, expanded: true}}
			due = a.awakeWidget().NextTick(now)
			if due.IsZero() || due.Sub(now) > time.Second {
				t.Fatalf("expanded awake pin nextTick = %v, want <= 1s", due.Sub(now))
			}
		})
	}
}
