//go:build darwin

package shell

// Shared test seams.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// panelTestH is a headless panel surface's height: the sheet and the page
// capsule hung under it, so a test can click the capsule's page buttons.
const panelTestH = sheetH + navGap + navH + 2

// toolsTester is a headless surface at the tools page's current shell box,
// plus the ear corners and the page capsule hung under it. The page hugs
// its cards, so the surface has to be built after whatever state changes
// its packing (a card added, editing on) — a fixed 440 × 298 surface would
// clip a wider or taller panel.
func toolsTester(a *rakko) *ui.Tester {
	w := int(math.Ceil(float64(a.pageShellW()))) + 2*earR
	h := int(math.Ceil(float64(a.pageShellH()))) + navGap + navH + 2
	return newRealTester(a.view, float32(w), float32(h))
}

// fakeVolume is the replaceable volume seam: tests never touch the
// machine's real output volume.
type fakeVolume struct {
	v    float32
	ok   bool
	err  error
	sets []float32
}

// withMusic routes the player's volume rails to a fake for this test. The
// shell builds the tool widgets from ToolsSeams, so the fake goes in there.
func withMusic(t *testing.T, vol *fakeVolume) {
	t.Helper()
	old := launchSeams.ToolsSeams
	launchSeams.ToolsSeams = func() apptools.Seams {
		s := old()
		s.Music.Level, s.Music.Set = vol.level, vol.set
		return s
	}
	t.Cleanup(func() { launchSeams.ToolsSeams = old })
}

func (f *fakeVolume) level() (float32, bool) { return f.v, f.ok }
func (f *fakeVolume) set(v float32) error {
	f.sets = append(f.sets, v)
	if f.err != nil {
		return f.err
	}
	f.v = v
	return nil
}

// musicRakko builds a rakko with a real track and a page tester: the home
// page's player controls live in a real layout.
func musicRakko(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s, dataDir: t.TempDir(), settings: settings.Default()}
	flushToolsLayoutOnCleanup(t, a)
	vol := &fakeVolume{v: 0.4, ok: true}
	withMusic(t, vol)
	seededNowPlaying(a, platform.NowPlayingState{
		Title: "座右铭", Artist: "吴雨霏", Duration: 200, Elapsed: 20,
		Rate: 1, Received: time.Now(),
	})
	a.setTab(pageHome)
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	return a, view
}

// cardByID finds a card in the grid.
func cardByID(cards []layout.Card, id string) (layout.Card, bool) {
	for _, c := range cards {
		if c.ID == id {
			return c, true
		}
	}
	return layout.Card{}, false
}

// pinWindowRect is a convenient empty frame for pin seams in tests.
func pinWindowRect() mygo.Rectangle { return mygo.Rectangle{Width: 200, Height: 100} }

// settingsForTest is the default settings without touching the disk.
func settingsForTest() settings.Settings { return settings.Default() }

// testPNG is a tiny valid PNG for the shell tests' artwork paths.
func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.Set(x, y, color.RGBA{R: 200, G: 30, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// seededAwake installs a keep-awake hold without IOKit.
func seededAwake(a *rakko, duration time.Duration, until time.Time) *apptools.Awake {
	aw := apptools.NewAwakeForTest(a)
	aw.SetState(platform.PowerAssertionID(1), false, duration, until)
	mountAwake(a, aw)
	return aw
}

// fakePower replaces IOKit for the shell tests that exercise the awake hold.
type fakePower struct {
	live  map[platform.PowerAssertionID]bool
	next  platform.PowerAssertionID
	fail  error
	kinds []platform.PowerAssertionKind
}

func newFakePower() *fakePower {
	return &fakePower{live: map[platform.PowerAssertionID]bool{}, next: 1}
}

func (f *fakePower) create(kind platform.PowerAssertionKind) (platform.PowerAssertionID, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.kinds = append(f.kinds, kind)
	f.next++
	f.live[f.next] = true
	return f.next, nil
}

func (f *fakePower) release(id platform.PowerAssertionID) { delete(f.live, id) }
func (f *fakePower) held() int                            { return len(f.live) }

func newAwakeStub(p *fakePower) *apptools.Awake {
	return apptools.NewAwake(&rakko{}, &apptools.Cards{}, apptools.AwakeSeams{Create: p.create, Release: p.release})
}

// updateRakko is the bare shell the update-window render tests draw on:
// one running settings copy and nothing else.
func updateRakko() *rakko { return &rakko{settings: settings.Default()} }
