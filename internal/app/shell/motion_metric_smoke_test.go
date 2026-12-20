//go:build darwin

package shell

// Motion metrics for the shell's animations, collected from the real
// window: every frame the overlay built (its canvas size and the native
// frame at that moment), the springs' drawn values and the content's
// opacity. Run with RAKKO_BASKET_SMOKE=1 through the native gate; CSVs land
// in $MOTION_METRIC_DIR (default /tmp/Rakko-anim-fix/metrics).
//
// MOTION_METRIC_COLLECT=1 only records (the pre-fix code points); without
// it the test also holds the acceptance checks of the motion work.

import (
	"encoding/csv"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	appsearch "rakko/internal/app/search"
	"rakko/internal/platform"
	"rakko/internal/settings"
)

type motionFrame struct {
	rep                  int
	phase                string
	ms                   float64
	canvasW, canvasH     float32
	winX, winY           int
	winW, winH           int
	w, h                 float32
	openK, levelK, peekK float32
	revealK              float32
	homeW, resultsH      float32
	navK, tabK           float32
	openMoving           bool
	sizeMoving           bool
	progress, peekProg   float32
	visible              bool
	blank                bool
	cover                bool // the resting capsule's picture is up over a blank frame
}

type motionMeter struct {
	a     *rakko
	mu    sync.Mutex
	rep   int
	phase string
	start time.Time
	rows  []motionFrame
}

// frame is the view seam's callback; it runs on the main thread at the end
// of every built frame.
func (m *motionMeter) frame(canvasW, canvasH float32, native mygo.Rectangle, blank bool) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	fx := m.a.fx
	m.rows = append(m.rows, motionFrame{
		rep: m.rep, phase: m.phase, ms: float64(now.Sub(m.start)) / float64(time.Millisecond),
		canvasW: canvasW, canvasH: canvasH,
		winX: native.X, winY: native.Y, winW: native.Width, winH: native.Height,
		w: fx.w, h: fx.h,
		openK: fx.openK, levelK: fx.levelK, peekK: fx.peekK,
		revealK: fx.revealK, homeW: fx.homeW, resultsH: fx.resultsH, navK: fx.navK,
		tabK:       m.a.tabPhase(now),
		openMoving: fx.openMoving, sizeMoving: fx.sizeMoving,
		progress: m.a.progress, peekProg: m.a.peekProgress, visible: m.a.visible,
		blank: blank,
		cover: m.a.mainIdle != nil && m.a.mainIdle.shown,
	})
}

// nextRep marks the frames after this call as a new repetition.
func (m *motionMeter) nextRep() {
	m.mu.Lock()
	m.rep++
	m.mu.Unlock()
}

// mark starts a phase (open, close, a tab switch) whose frames are
// measured on their own.
func (m *motionMeter) mark(phase string) {
	m.mu.Lock()
	m.phase = phase
	m.mu.Unlock()
}

func (m *motionMeter) take() []motionFrame {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.rows
	m.rows = nil
	return out
}

func saveMotionFrames(t *testing.T, dir, name string, rows []motionFrame) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".csv")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := csv.NewWriter(f)
	head := []string{"rep", "phase", "ms", "canvas_w", "canvas_h", "win_x", "win_y", "win_w", "win_h",
		"shell_w", "shell_h", "open_k", "level_k", "peek_k", "reveal_k", "home_w", "results_h", "nav_k", "tab_k",
		"open_moving", "size_moving", "progress", "peek_progress", "visible", "blank"}
	if err := out.Write(head); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		row := []string{
			strconv.Itoa(r.rep), r.phase, fmt.Sprintf("%.3f", r.ms),
			fmt.Sprintf("%.2f", r.canvasW), fmt.Sprintf("%.2f", r.canvasH),
			strconv.Itoa(r.winX), strconv.Itoa(r.winY), strconv.Itoa(r.winW), strconv.Itoa(r.winH),
			fmt.Sprintf("%.2f", r.w), fmt.Sprintf("%.2f", r.h),
			fmt.Sprintf("%.5f", r.openK), fmt.Sprintf("%.5f", r.levelK), fmt.Sprintf("%.5f", r.peekK),
			fmt.Sprintf("%.5f", r.revealK), fmt.Sprintf("%.2f", r.homeW), fmt.Sprintf("%.2f", r.resultsH),
			fmt.Sprintf("%.5f", r.navK), fmt.Sprintf("%.5f", r.tabK), fmt.Sprint(r.openMoving), fmt.Sprint(r.sizeMoving),
			fmt.Sprintf("%.5f", r.progress), fmt.Sprintf("%.5f", r.peekProg), fmt.Sprint(r.visible), fmt.Sprint(r.blank),
		}
		if err := out.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d frames -> %s", name, len(rows), path)
	return path
}

// startMotionTicker runs the 30 ms tick production's monitoring runs: the
// timer-driven progress and the native frame sync that follows the springs.
func startMotionTicker(a *rakko) func() {
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(pointerInterval)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				onMain(func() {
					a.animate(now)
					a.syncWindowFrame()
				})
			}
		}
	}()
	return func() { close(stop); <-stopped }
}

func openSheetNow(a *rakko) {
	onMain(func() {
		a.show(false)
		a.setLevel(2)
		a.jumpLevel = true
	})
}

func hideNow(a *rakko) {
	onMain(func() { a.hide(hidePassive) })
}

func settle(a *rakko, d time.Duration) { time.Sleep(d) }

// setMotionStyle switches the shell style the way 设置 does, without
// saving it, and re-places on the display the rakko lives on.
func setMotionStyle(a *rakko, island bool) {
	onMain(func() {
		style := settings.ShellStyleNotch
		if island {
			style = settings.ShellStyleIsland
		}
		a.settings.ShellStyle = style
		a.applyShellStyle()
		a.place(mygo.Screen.CursorScreenPoint())
		a.win.Invalidate()
	})
}

func resetHomeQuery(a *rakko) {
	onMain(func() {
		a.homeQuery = ""
		a.homeSel = 0
		a.homeQueryChanged()
	})
}

// startHomeQuery shows the bar's typed state without asking the real index:
// done=false keeps the results sheet shut while the bar widens.
func startHomeQuery(a *rakko, q string, done bool, hits []platform.SearchHit) {
	onMain(func() {
		restore := overrideSearchSeams(func(base appsearch.Seams) appsearch.Seams {
			base.After = func(_ time.Duration, fn func()) *time.Timer {
				fn()
				return time.NewTimer(time.Hour)
			}
			base.Start = func(_ string, _ platform.SearchScope, _ int, emit func([]platform.SearchHit), doneFn func()) func() {
				if len(hits) > 0 {
					emit(hits)
				}
				if done {
					doneFn()
				}
				return func() {}
			}
			return base
		})
		if a.spot != nil {
			a.spot.Cancel()
		}
		a.spot = nil
		a.homeQuery = q
		a.homeSel = 0
		// The index stand-in runs inline: a windowed query would queue its
		// callbacks into the measured animation, which no real typing does.
		win := a.win
		a.win = nil
		a.homeQueryChanged()
		a.win = win
		restore()
		a.invalidateHome()
	})
}

func fakeHits(n int) []platform.SearchHit {
	hits := make([]platform.SearchHit, 0, n)
	for i := range n {
		hits = append(hits, platform.SearchHit{
			Path: fmt.Sprintf("/tmp/Rakko-anim-fix/hits/file-%02d.txt", i),
			Name: fmt.Sprintf("file-%02d", i),
		})
	}
	return hits
}

// frameDelta reports whether the frame moved any spring the shell, the
// search bar, the results sheet or the content follows.
func frameDelta(prev, cur motionFrame) bool {
	const eps = 1e-4
	d := func(a, b float32) bool {
		return math.Abs(float64(a-b)) > eps*float64(max(1, float32(math.Abs(float64(b)))))
	}
	return d(prev.openK, cur.openK) || d(prev.levelK, cur.levelK) || d(prev.peekK, cur.peekK) ||
		d(prev.homeW, cur.homeW) || d(prev.resultsH, cur.resultsH) || d(prev.navK, cur.navK) ||
		d(prev.revealK, cur.revealK) || d(prev.tabK, cur.tabK) || d(prev.w, cur.w) || d(prev.h, cur.h) ||
		cur.openMoving || cur.sizeMoving
}

// motionRepStats is one repetition's pacing: frame intervals while a spring
// moved and the largest single-frame opacity change. Wall-clock pacing is a
// property of the machine, not the scenario, so it is judged per repetition
// and a single slow repeat does not fail the scene.
type motionRepStats struct {
	rep        int
	frames     int
	motion     int
	drops      int
	p50, p95   float64
	maxGap     float64
	revealJump float64
}

// motionStats summarises one scenario across its repetitions: frame pacing
// while a spring moved, native resizes that happened while it moved, and
// frames whose native size did not match the canvas they were built in.
// The structural counts (resizes, stale canvases, lost frames, reverse
// motion) are exact: one occurrence is a bug. The pacing numbers are per
// repetition and judged by the median: a single delayed frame is a stall in
// the machine, not a regression in the animation.
type motionStats struct {
	name        string
	reps        int
	frames      int
	motion      int
	drops       int
	midResizes  int // between two frames with the spring moving on both sides
	edgeResizes int // at a transition's first or last frame
	staleHits   int // frame pairs whose native size differs from the canvas
	reverse     int
	lost        int // frames that should have shown content and showed none
	maxW, maxH  float32
	windowAuth  []string
	perRep      []motionRepStats
}

func metricsFrom(name string, rows []motionFrame) motionStats {
	st := motionStats{name: name}
	reps := map[int]map[string][]motionFrame{}
	for _, r := range rows {
		if reps[r.rep] == nil {
			reps[r.rep] = map[string][]motionFrame{}
		}
		reps[r.rep][r.phase] = append(reps[r.rep][r.phase], r)
	}
	st.reps = len(reps)
	for rep, phases := range reps {
		rs := motionRepStats{rep: rep}
		var all []motionFrame
		for _, fs := range phases {
			all = append(all, fs...)
		}
		// The content's opacity is a continuity check across the phase
		// edges too (open cut short by close); the springs within a phase
		// are measured on their own.
		sortFrames(all)
		for i := 1; i < len(all); i++ {
			a, b := all[i-1], all[i]
			if b.ms-a.ms < 1.5 {
				continue // a rebuild pass of the same frame
			}
			if j := math.Abs(float64(b.revealK - a.revealK)); j > rs.revealJump {
				rs.revealJump = j
			}
		}
		var gaps []float64
		for phase, fs := range phases {
			if phase == "" {
				continue // setup and settle frames
			}
			// A frame may build twice (a consumed action rebuilds the
			// view); passes of one frame land within a millisecond.
			frames := dedupePasses(fs)
			rs.frames += len(frames)
			if len(frames) < 2 {
				continue
			}
			moving := make([]bool, len(frames)-1)
			for i := 1; i < len(frames); i++ {
				moving[i-1] = frameDelta(frames[i-1], frames[i])
			}
			for i := 1; i < len(frames); i++ {
				a, b := frames[i-1], frames[i]
				if moving[i-1] {
					rs.motion++
					gap := b.ms - a.ms
					gaps = append(gaps, gap)
					if gap > 2*motionFrameMS {
						rs.drops++
					}
					if b.h < a.h-1 && (b.openK > a.openK || b.levelK > a.levelK || b.peekK > a.peekK) {
						st.reverse++
					}
				}
				if b.winW == a.winW && b.winH == a.winH {
					continue
				}
				// The resize that takes the envelope (rest → first moving
				// frame) and the one that drops it (last moving → rest) are
				// edges; only a resize with the spring moving on both sides
				// is a mid-flight resize.
				prevMoving := i >= 2 && moving[i-2]
				nextMoving := i+1 < len(frames) && frameDelta(frames[i], frames[i+1])
				if prevMoving && nextMoving {
					st.midResizes++
				} else {
					st.edgeResizes++
				}
			}
		}
		for _, fs := range phases {
			for _, b := range fs {
				if b.w > st.maxW {
					st.maxW = b.w
				}
				if b.h > st.maxH {
					st.maxH = b.h
				}
				// A frame that should have had something on screen and drew
				// nothing. Only the drawn values say what the canvas was
				// meant to hold: the tick's eased progress still reads >0
				// for a frame after the notch folded to its empty resting
				// strip. The deliberate transparent frame before an island
				// resize counts only when the resting capsule's picture is
				// not covering it.
				expected := b.visible || b.peekK > 0.01 || b.openK > 0.002
				if expected && ((b.blank && !b.cover) || b.w <= 0 || b.h <= 0) {
					st.lost++
				}
				if b.winW != int(math.Round(float64(b.canvasW))) || b.winH != int(math.Round(float64(b.canvasH))) {
					st.staleHits++
					if len(st.windowAuth) < 8 {
						st.windowAuth = append(st.windowAuth, fmt.Sprintf("%.1fms win %dx%d canvas %.1fx%.1f", b.ms, b.winW, b.winH, b.canvasW, b.canvasH))
					}
				}
			}
		}
		if len(gaps) > 0 {
			sort.Float64s(gaps)
			at := func(p float64) float64 {
				i := int(p * float64(len(gaps)-1))
				return gaps[i]
			}
			rs.p50, rs.p95, rs.maxGap = at(0.5), at(0.95), gaps[len(gaps)-1]
		}
		st.frames += rs.frames
		st.motion += rs.motion
		st.drops += rs.drops
		st.perRep = append(st.perRep, rs)
	}
	sort.Slice(st.perRep, func(i, j int) bool { return st.perRep[i].rep < st.perRep[j].rep })
	return st
}

// repMetrics returns one value per repetition, in repetition order.
func (st motionStats) repMetrics(value func(motionRepStats) float64) []float64 {
	out := make([]float64, 0, len(st.perRep))
	for _, rs := range st.perRep {
		out = append(out, value(rs))
	}
	return out
}

// medianOf returns the middle value of xs (the mean of the two middle
// values for an even count), or 0 for an empty slice.
func medianOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := append([]float64(nil), xs...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

// maxOf returns the largest value of xs, or 0 for an empty slice.
func maxOf(xs []float64) float64 {
	var top float64
	for _, x := range xs {
		if x > top {
			top = x
		}
	}
	return top
}

func sortFrames(fs []motionFrame) {
	sort.Slice(fs, func(i, j int) bool { return fs[i].ms < fs[j].ms })
}

// dedupePasses keeps one row per built frame: a second pass of one frame
// lands within a millisecond of the first.
func dedupePasses(fs []motionFrame) []motionFrame {
	sortFrames(fs)
	var frames []motionFrame
	for _, r := range fs {
		if n := len(frames); n > 0 && r.ms-frames[n-1].ms < 1.5 {
			frames[n-1] = r
			continue
		}
		frames = append(frames, r)
	}
	return frames
}

const (
	motionFrameMS    = 1000.0 / 60.0 // the display's refresh: 60 Hz here
	motionMetric     = 1.5 * motionFrameMS
	motionRevealJump = 0.5 // one frame may not change content opacity by more
)

type motionScenario struct {
	name string
	run  func(rep int)
}

// motionScenarios drives the shell the way the user does: opening and
// closing, a close in the middle of an opening, a hover morph, three page
// switches, a widening search bar and a growing results sheet.
func motionScenarios(a *rakko, m *motionMeter) []motionScenario {
	return []motionScenario{
		{"open-close", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			m.mark("open")
			openSheetNow(a)
			settle(a, 700*time.Millisecond)
			m.mark("close")
			hideNow(a)
			settle(a, 700*time.Millisecond)
		}},
		{"mid-open-close", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			m.mark("open")
			openSheetNow(a)
			settle(a, 120*time.Millisecond)
			m.mark("close")
			hideNow(a)
			settle(a, 700*time.Millisecond)
		}},
		{"peek-morph", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			onMain(func() {
				a.settings.LiveActivities.NowPlaying = true
				fakeTrack(a, true)
			})
			m.mark("peek")
			onMain(func() { a.setPeek(true) })
			settle(a, 420*time.Millisecond)
			m.mark("retract")
			onMain(func() { a.setPeek(false); mountPlayer(a, nil) })
			settle(a, 420*time.Millisecond)
		}},
		{"page-switch", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			openSheetNow(a)
			settle(a, 800*time.Millisecond)
			for i, id := range []pageID{pageClipboard, pageHome, pageTray} {
				id := id
				m.mark(fmt.Sprintf("tab-%d", i+1))
				onMain(func() { a.setTab(id) })
				settle(a, 340*time.Millisecond)
			}
			m.mark("close")
			hideNow(a)
			settle(a, 500*time.Millisecond)
		}},
		{"search-widen", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			onMain(func() { a.show(false) })
			settle(a, 700*time.Millisecond)
			resetHomeQuery(a)
			settle(a, 120*time.Millisecond)
			m.mark("widen")
			startHomeQuery(a, "rakko", false, nil)
			settle(a, 520*time.Millisecond)
			m.mark("close")
			hideNow(a)
			settle(a, 500*time.Millisecond)
		}},
		{"capsule", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			m.mark("capsule")
			onMain(func() {
				a.toastStatus("已复制 2 项", time.Now().Add(700*time.Millisecond), statusOK)
			})
			settle(a, 1100*time.Millisecond)
			m.mark("close")
			motionClosed(a)
			settle(a, 320*time.Millisecond)
		}},
		{"live-wings", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			onMain(func() {
				a.settings.LiveActivities.Charging = true
				a.settings.LiveActivities.Headphones = true
				a.settings.LiveActivities.Downloads = true
			})
			settle(a, 220*time.Millisecond)
			m.mark("live")
			onMain(func() {
				a.pushLive(liveEvent{kind: liveCharging, label: "正在充电", pct: 80}, 500*time.Millisecond, time.Now())
			})
			settle(a, 900*time.Millisecond)
			m.mark("retract")
			onMain(a.clearLive)
			settle(a, 420*time.Millisecond)
		}},
		{"apps-wings", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			m.mark("wings")
			onMain(func() { a.appSwitch().Open() })
			settle(a, 480*time.Millisecond)
			m.mark("retract")
			onMain(func() { a.appSwitch().End() })
			settle(a, 480*time.Millisecond)
		}},
		{"results-grow", func(rep int) {
			m.nextRep()
			m.mark("")
			motionClosed(a)
			settle(a, 220*time.Millisecond)
			onMain(func() { a.show(false) })
			settle(a, 700*time.Millisecond)
			resetHomeQuery(a)
			startHomeQuery(a, "rakko", false, nil)
			settle(a, 420*time.Millisecond)
			m.mark("grow")
			startHomeQuery(a, "rakko", true, fakeHits(9))
			settle(a, 520*time.Millisecond)
			m.mark("close")
			hideNow(a)
			settle(a, 500*time.Millisecond)
		}},
	}
}

// TestMotionMetricSmoke records the animations' frames and checks the
// motion acceptance: no native resize under a moving spring, no frame built
// in a canvas the window did not have, frame intervals inside 1.5 display
// refreshes and content opacity that moves frame by frame.
func TestMotionMetricSmoke(t *testing.T) {
	a := redesignRakko(t)
	t.Cleanup(func() { clearHomeQuery(a) })
	dir := os.Getenv("MOTION_METRIC_DIR")
	if dir == "" {
		dir = "/tmp/Rakko-anim-fix/metrics"
	}
	// Frame logs carry microseconds so their pacing can be read beside
	// the traces.
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	collectOnly := os.Getenv("MOTION_METRIC_COLLECT") == "1"
	m := &motionMeter{a: a, start: time.Now()}
	onMain(func() { launchSeams.FrameTrace = m.frame })
	defer onMain(func() { launchSeams.FrameTrace = nil })
	stop := startMotionTicker(a)
	defer stop()
	motionClosed(a)
	settle(a, 500*time.Millisecond)

	// The shell's two styles animate the same scenes: the notch hangs the
	// panel from the screen's top edge, the island from its own row.
	styles := []struct {
		name   string
		island bool
	}{
		{"notch", false},
		{"island", true},
	}
	var prevLive settings.LiveActivitySettings
	onMain(func() { prevLive = a.settings.LiveActivities })
	restoreStyle := func() {
		setMotionStyle(a, false)
		onMain(func() { a.settings.LiveActivities = prevLive })
	}
	t.Cleanup(restoreStyle)

	var stats []motionStats
	for _, style := range styles {
		setMotionStyle(a, style.island)
		motionClosed(a)
		// First openings pay the GPU's pipeline setup (a 300 ms first frame
		// in MYGO_FRAME_STATS): warm the surfaces up before a measured scene.
		for range 3 {
			motionClosed(a)
			settle(a, 200*time.Millisecond)
			openSheetNow(a)
			settle(a, 600*time.Millisecond)
			hideNow(a)
			settle(a, 600*time.Millisecond)
		}
		m.take()

		const reps = 10

		scenarios := motionScenarios(a, m)
		for _, sc := range scenarios {
			m.take() // the settled frames before the scene are not its data
			for rep := range reps {
				sc.run(rep)
			}
			rows := m.take()
			name := style.name + "-" + sc.name
			saveMotionFrames(t, dir, name, rows)
			st := metricsFrom(name, rows)
			stats = append(stats, st)
		}
	}
	restoreStyle()

	for _, st := range stats {
		p95s := st.repMetrics(func(rs motionRepStats) float64 { return rs.p95 })
		jumps := st.repMetrics(func(rs motionRepStats) float64 { return rs.revealJump })
		overP95, overJump := 0, 0
		for _, rs := range st.perRep {
			if rs.p95 > motionMetric {
				overP95++
			}
			if rs.revealJump > motionRevealJump {
				overJump++
			}
		}
		t.Logf("%-15s reps=%d frames=%d motion=%d p95 median=%.2f worst=%.2f over=%d/%d drops=%d mid-resizes=%d edge-resizes=%d canvas-mismatch=%d reverse=%d reveal median=%.3f worst=%.3f over=%d/%d lost=%d max-shell=%.0fx%.0f",
			st.name, st.reps, st.frames, st.motion, medianOf(p95s), maxOf(p95s), overP95, len(st.perRep),
			st.drops, st.midResizes, st.edgeResizes, st.staleHits, st.reverse,
			medianOf(jumps), maxOf(jumps), overJump, len(st.perRep), st.lost, st.maxW, st.maxH)
		for _, line := range st.windowAuth {
			t.Logf("  mismatch: %s", line)
		}
		if collectOnly {
			continue
		}
		if st.staleHits != 0 {
			t.Errorf("%s: %d frames were built in a canvas the native frame did not have", st.name, st.staleHits)
		}
		if st.midResizes != 0 {
			t.Errorf("%s: %d native resizes happened while a spring ran", st.name, st.midResizes)
		}
		if st.reverse != 0 {
			t.Errorf("%s: %d frames shrank the shell while its spring grew", st.name, st.reverse)
		}
		// A frame interval is the machine's scheduling as much as the
		// animation's: one delayed frame in one pass is a background stall.
		// The scene fails when the median repetition exceeds the same 1.5
		// display refreshes; half the repetitions being slow is not a
		// scheduling accident.
		if medianOf(p95s) > motionMetric {
			t.Errorf("%s: frame interval p95 median is %.2fms, over %.2fms (%d of %d repetitions over, worst %.2fms)",
				st.name, medianOf(p95s), motionMetric, overP95, len(st.perRep), maxOf(p95s))
		}
		if medianOf(jumps) > motionRevealJump {
			t.Errorf("%s: content opacity jump median is %.3f, over %.2f (%d of %d repetitions over, worst %.3f)",
				st.name, medianOf(jumps), motionRevealJump, overJump, len(st.perRep), maxOf(jumps))
		}
		if st.lost != 0 {
			t.Errorf("%s: %d frames should have shown content and drew none", st.name, st.lost)
		}
	}
}
