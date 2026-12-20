//go:build darwin

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	apptools "rakko/internal/app/tools"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/locales"
)

func TestNowPlayingChipDrawsTrackAndToggle(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{settings: settings.Default()}
	s.attach(a)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":100,"elapsed":5}`)
	a.modules = []module{nowPlayingModule{s.mod}, retentionModule{apptools.NewRetentionAt(a, time.Time{})}}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	// The chip is a 22pt capsule: cover, bars and play/pause, named by the
	// track (the words themselves live in the tooltip).
	if _, ok := view.Find("夜曲"); !ok {
		t.Fatalf("the chip must carry the track's name; texts %v", view.Texts())
	}
	// The chip sits in the band above every page, not only the tray.
	a.tab = pageClipboard
	a.invalidatePanelView()
	view.Frame()
	if _, ok := view.Find("夜曲"); !ok {
		t.Fatal("the clipboard page must keep the activity chip")
	}
	a.tab = pageTray
	a.invalidatePanelView()
	view.Frame()
	// Clicking the play/pause button must send the toggle command to the
	// helper; the button is reachable by its accessibility label.
	if err := view.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	s.expectCommand(t, "toggle")
	// The button flips on the press itself, before any helper line: a
	// paused source must never leave the glyph on "pause".
	if s.mod.Playing() {
		t.Fatal("the press must optimistically pause the shown state")
	}
	view.Frame()
	if err := view.Click("播放"); err != nil {
		t.Fatalf("the button must now offer play: %v", err)
	}
	s.expectCommand(t, "toggle")
	// The second press optimistically resumes.
	if !s.mod.Playing() {
		t.Fatal("the second press must optimistically resume the shown state")
	}
}

// TestHomeDropsThePlayerChip: on the home page the player already shows
// the track, so the band's right ear must not repeat it with a chip. Other
// activities keep their place and move up; leaving the page brings the
// chip back. A switch whose arrival page is the home page counts too.
func TestHomeDropsThePlayerChip(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{settings: settings.Default(), level: 2, tab: pageHome}
	s.attach(a)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":100,"elapsed":5}`)
	a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now().Add(-time.Second), "", 0, 1, false)
	a.modules = []module{nowPlayingModule{s.mod}, fileopsModule{host: a}}
	acts := a.liveActivities()
	if len(acts) != 1 {
		t.Fatalf("playing page activities = %d, want the conversion alone", len(acts))
	}
	if _, ok := acts[0].(fileopsModule); !ok {
		t.Fatalf("the first activity is %T, want the conversion", acts[0])
	}
	// Leaving the page restores the chip, in module order.
	a.tab = pageTray
	acts = a.liveActivities()
	if len(acts) != 2 || acts[0] != liveActivity(nowPlayingModule{s.mod}) {
		t.Fatalf("tray-page activities = %v, want the player first", acts)
	}
	// The arrival page decides during a switch, not the page fading out.
	a.visible = true
	a.startPageSwitch(pageTray, pageHome)
	if acts := a.liveActivities(); len(acts) != 1 {
		t.Fatalf("a switch to the playing page kept %d chips", len(acts))
	}
}

func TestPeekGrowsIntoTheWingsForATrack(t *testing.T) {
	a := &rakko{settings: settings.Default(), notchW: 180, notchH: 32}
	if w, h := a.peekSize(); w != 220 || h != 32+peekBody {
		t.Fatalf("idle peek = %.0fx%.0f, want 220x%d (notch +40/+%d)", w, h, 32+peekBody, peekBody)
	}
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{Title: "T"}))
	// A track grows the peek into two wings; the exact share is an
	// implementation detail — the invariant is bigger than idle and
	// contained by the resident strip.
	pw, ph := a.peekSize()
	// The idle peek for this notch is notchW + 2*peekWingsGrow.
	if pw <= float32(a.notchW) || ph != 36 {
		t.Fatalf("with a track the notch must grow two wings past idle, got %.0fx%.0f", pw, ph)
	}
	// The resident strip already holds the wings, so hovering never
	// resizes the native window.
	if f := a.desiredFrame(); f.Width < int(pw)+2*earR || f.Height < int(ph) {
		t.Fatalf("idle strip %dx%d cannot hold the wings %.0fx%.0f", f.Width, f.Height, pw, ph)
	}
	// A file drag inside the notch band needs the drop pill — its
	// 「松开放入」 line wholly below the hardware notch. Outside the band
	// the drag only gets the band-height hint. The wings are always on, so
	// they return as soon as the drag ends.
	a.dragging = true
	if w, h := a.peekSize(); w != 180+dropHintExtraW || h != 32 {
		t.Fatalf("a drag outside the band must show only the hint, got %.0fx%.0f", w, h)
	}
	a.dropHot = true
	if w, h := a.peekSize(); w != 180+dropPillExtraW || h != 32+dropPillBody {
		t.Fatalf("a drag inside the band must show the drop pill, got %.0fx%.0f", w, h)
	}
	a.dragging = false
	if w, _ := a.peekSize(); w != pw {
		t.Fatalf("the wings must return after the drag, got %.0f != %.0f", w, pw)
	}
}

// The chevron bulge and the band-high drag hint must fit the resident
// strip without a native resize. The drop pill no longer needs to fit:
// on an incoming drag the window shrinks to the notch band first, then
// grows only once the pointer is inside the band (task D).
func TestPeekShapesFitTheIdleStrip(t *testing.T) {
	a := &rakko{notchW: 185, notchH: 38}
	strip := a.desiredFrame()
	w, h := a.peekSize()
	if int(w+0.5) > strip.Width || int(h+0.5) > strip.Height {
		t.Fatalf("idle peek %.0fx%.0f exceeds the strip %dx%d", w, h, strip.Width, strip.Height)
	}
	// An incoming drag deliberately remaps the surface to the band.
	a.dragging = true
	drag := a.desiredFrame()
	if drag == strip {
		t.Fatal("incoming drag kept the full strip — it must shrink to the band")
	}
	if drag.Height > max(32, a.notchH) {
		t.Fatalf("drag band %dpt tall exceeds the menu bar", drag.Height)
	}
	// The hint stays inside the band it draws for.
	w, h = a.peekSize()
	if int(w+0.5)+2*earR > drag.Width || int(h+0.5) > drag.Height {
		t.Fatalf("drag hint %.0fx%.0f exceeds its frame %+v", w, h, drag)
	}
}

func TestPeekWingsShowCoverAndBarsOnly(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{
		settings:     settings.Default(),
		notchX:       500,
		notchW:       180,
		notchH:       32,
		peeking:      true,
		peekProgress: 1,
	}
	s.attach(a)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":100,"elapsed":5}`)
	a.modules = []module{nowPlayingModule{s.mod}}
	stubApps(t, a, &appsStub{}) // a stray press on the entry can never block on Register
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	// The wings carry no title, artist, clock or transport: the only
	// label is the accessibility one, which opens the rakko.
	for _, txt := range []string{"夜曲", "周杰伦", "暂停", "上一首", "下一首"} {
		for _, got := range view.Texts() {
			if got == txt {
				t.Fatalf("the hover wings drew %q; they show cover and bars only", txt)
			}
		}
	}
	const label = "正在播放：夜曲 · 展开 Rakko"
	if _, ok := view.Find(label); !ok {
		t.Fatalf("the wings lack their accessibility label; texts %v", view.Texts())
	}
	// A press anywhere on the shell opens the rakko and sends nothing —
	// the empty middle, the cover and the bars alike (the wings have no
	// in-place controls).
	r, _ := view.Find(label)
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	if !a.visible {
		t.Fatal("a press on the wings must expand the panel")
	}
	select {
	case got := <-s.cmds:
		t.Fatalf("a wings press sent %q; the wings have no controls", got)
	case <-time.After(50 * time.Millisecond):
	}
	for _, p := range []struct {
		name string
		x, y float32
	}{
		{"cover", r.X + apptools.NPWingsPad + apptools.NPWingsArt/2, r.Y + r.H/2 - 2},
		{"bars", r.X + r.W - apptools.NPWingsPad - apptools.EqBars*apptools.EqBarW - (apptools.EqBars-1)*apptools.EqBarGap + 2, r.Y + r.H/2 - 2},
	} {
		// A closed panel: the previous click took the keyboard, and hide()
		// would have given it back (headless tests skip the hide).
		a.visible, a.focusMode, a.progress = false, false, 0
		view.Frame()
		view.ClickAt(ui.Point{X: p.x, Y: p.y})
		if !a.visible {
			t.Fatalf("a press on the %s must expand the panel too", p.name)
		}
		if a.tab != pageTray || a.currentLevel() != 1 {
			t.Fatalf("a press on the %s landed on %s (level %d): every expand opens the search bar",
				p.name, a.tab, a.currentLevel())
		}
	}
}

// TestExpandingWithMusicNeverOpensThePlayer: with a track loaded, every
// expand gesture — the hover wings, the shortcut's toggle and a plain open
// — lands on the search bar, never on the player page.
func TestExpandingWithMusicNeverOpensThePlayer(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{
		settings:     settings.Default(),
		notchX:       500,
		notchW:       180,
		notchH:       32,
		peeking:      true,
		peekProgress: 1,
	}
	s.attach(a)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":100,"elapsed":5}`)
	a.modules = []module{nowPlayingModule{s.mod}}
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if err := view.Click("正在播放：夜曲 · 展开 Rakko"); err != nil {
		t.Fatalf("the wings: %v", err)
	}
	if !a.visible || a.currentLevel() != 1 || a.tab != pageTray {
		t.Fatalf("the wings opened %s (level %d, visible %v), want the search bar",
			a.tab, a.currentLevel(), a.visible)
	}
	view.Frame()
	for _, txt := range []string{"播放进度", "音量"} {
		if _, ok := view.Find(txt); ok {
			t.Fatalf("the wings drew the player's %q: the overview must not carry the page", txt)
		}
	}
	// The shortcut closes and opens again: the second open is the search
	// bar too, never the page the panel was last on.
	a.toggle()
	if a.visible {
		t.Fatal("the shortcut did not close the panel")
	}
	a.toggle()
	if !a.visible || a.tab != pageTray || a.currentLevel() != 1 {
		t.Fatalf("the shortcut opened %s (level %d), want the search bar", a.tab, a.currentLevel())
	}
}

// The wings' label drops the track when there is nothing to name, so the
// automation surface still reads 「展开 Rakko」.
func TestPeekWingsLabelWithoutATitle(t *testing.T) {
	a := &rakko{
		settings:     settings.Default(),
		notchW:       180,
		notchH:       32,
		peeking:      true,
		peekProgress: 1,
	}
	mountPlayer(a, seededNowPlaying(a, platform.NowPlayingState{Playing: true}))
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if _, ok := view.Find("展开 Rakko"); !ok {
		t.Fatalf("the untitled wings must still be labeled; texts %v", view.Texts())
	}
	if view.HasText("正在播放") {
		t.Fatal("a track without a title must not read 「正在播放：」")
	}
}

func TestPeekPressExpandsAndSendsNoCommand(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{
		settings:     settings.Default(),
		notchX:       500,
		notchW:       180,
		notchH:       32,
		peeking:      true,
		peekProgress: 1,
	}
	s.attach(a)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","artist":"A","duration":100,"elapsed":5}`)
	a.modules = []module{nowPlayingModule{s.mod}}
	_ = newRealTester(a.view, float32(sheetW), float32(panelTestH)) // draws the pill
	origReg, origUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	launchSeams.RegisterKey = func(string, func()) error { return nil }
	launchSeams.UnregisterKey = func(string) {}
	defer func() { launchSeams.RegisterKey, launchSeams.UnregisterKey = origReg, origUnreg }()
	// WindowServer delivered the press to the menu bar (inside=false): the
	// player never saw it, so the observer expands and sends nothing.
	pill := a.peekPillRect()
	a.mouseDown(false, 0, mygo.Point{X: pill.X + pill.Width - 12, Y: pill.Y + pill.Height/2})
	if !a.visible {
		t.Fatal("a press on the pill must expand the panel")
	}
	select {
	case got := <-s.cmds:
		t.Fatalf("a pill press sent %q; the pill has no controls", got)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestNowPlayingActivityHiddenWithoutTrack(t *testing.T) {
	s := newStubNowPlaying(t)
	a := &rakko{settings: settings.Default()}
	s.attach(a)
	if s.mod.Live() {
		t.Fatal("no track: the activity must not be live")
	}
	// A helper line with nothing playing is not a track either.
	s.feed(t, `{"ok":true,"isPlaying":false,"appState":2,"title":"","artist":""}`)
	if s.mod.Live() {
		t.Fatal("an empty state must not show an activity")
	}
}

// NetEase publishes its covers as WebP; they must show as the cover, not
// fall through to a glyph.
func TestPlayPauseAffordances(t *testing.T) {
	if apptools.ToggleSymbol(true) != apptools.PauseFill || apptools.ToggleSymbol(false) != apptools.PlayFill {
		t.Fatal("the toggle glyph must match the playing state")
	}
	if apptools.PlayPauseText(locales.In(""), true) != "暂停" || apptools.PlayPauseText(locales.In(""), false) != "播放" {
		t.Fatal("the toggle label must name the action it will take")
	}
}

// expectCommand checks the next command the module sent to the helper.
