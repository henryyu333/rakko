//go:build darwin

package shell

// Mounted rail tests: while a seek or volume drag is held, the drawn track
// and the clock labels follow the pointer without remounting the captured
// rail, moves send no command, cancel restores, and release commits once.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
)

func homePlayerStubRakko(t *testing.T, playing bool) (*rakko, *ui.Tester, *stubNowPlaying) {
	t.Helper()
	line := `{"ok":true,"isPlaying":false,"appState":2,"title":"夜曲","artist":"周杰伦","duration":200,"elapsed":20}`
	if playing {
		line = `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":200,"elapsed":20}`
	}
	return homePlayerStubRakkoLine(t, line)
}

func homePlayerStubRakkoLine(t *testing.T, line string) (*rakko, *ui.Tester, *stubNowPlaying) {
	t.Helper()
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(),
		level: 2, visible: true, tab: pageHome, appNames: map[string]string{},
	}
	s := newStubNowPlaying(t)
	s.attach(a)
	s.feed(t, line)
	a.setTab(pageHome)
	view := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
	view.Frame()
	view.Frame()
	return a, view, s
}

// An idle clock reads the track's original float64 seconds. Converting its
// position through a float32 fraction must not lose a whole rounded second
// (0.5s of 100s has to show 0:01, not 0:00).
func TestHomePlayerClockKeepsIdleFloat64Seconds(t *testing.T) {
	_, view, _ := homePlayerStubRakkoLine(t, `{"ok":true,"isPlaying":false,"appState":2,"title":"夜曲","artist":"周杰伦","duration":100,"elapsed":0.5}`)
	if !view.HasText("0:01") || !view.HasText("-1:40") {
		t.Fatalf("idle clock = %v, want 0:01 / -1:40 from the raw seconds", view.Texts())
	}
}

func requiredRect(t *testing.T, view *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := view.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("no %q rail on screen; texts %v", label, view.Texts())
	}
	return r
}

// railLit reports whether the rail's light fill (progress or volume)
// covers the point at frac along its width.
func railLit(view *ui.Tester, r ui.Rect, frac float32) bool {
	img := view.Image()
	x := int(r.X + r.W*frac)
	y := int(r.Y + r.H/2)
	if x < img.Bounds().Min.X || x >= img.Bounds().Max.X || y < img.Bounds().Min.Y || y >= img.Bounds().Max.Y {
		return false
	}
	c := img.RGBAAt(x, y)
	return c.A > 200 && c.R > 130 && c.G > 130 && c.B > 130
}

func TestHomeSeekRailFollowsPointerWhileHeldAndCommitOnce(t *testing.T) {
	for _, tc := range []struct {
		name    string
		playing bool
	}{
		{"paused", false},
		{"playing", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, view, s := homePlayerStubRakko(t, tc.playing)
			rail := requiredRect(t, view, "播放进度")
			cy := rail.Y + rail.H/2
			at := func(frac float32) ui.Point {
				return ui.Point{X: rail.X + rail.W*frac, Y: cy}
			}
			if railLit(view, rail, 0.4) {
				t.Fatal("the rail drew fill past its idle position before the drag")
			}
			view.PressButton(at(0.25), 0, 1)
			view.MoveTo(at(0.5))
			// Still held: the clock and the drawn track follow the pointer.
			if !view.HasText("1:40") || !view.HasText("-1:40") {
				t.Fatalf("held seek drag clock = %v, want 1:40 / -1:40", view.Texts())
			}
			if !railLit(view, rail, 0.4) {
				t.Fatal("held seek drag did not move the drawn fill to the pointer")
			}
			select {
			case cmd := <-s.cmds:
				t.Fatalf("a seek move sent command %q", cmd)
			default:
			}

			view.CancelPress()
			view.Frame()
			if view.HasText("1:40") || view.HasText("-1:40") {
				t.Fatalf("canceled seek kept the drag clock: %v", view.Texts())
			}
			if !view.HasText("0:20") || !view.HasText("-3:00") {
				t.Fatalf("canceled seek clock = %v, want the track's 0:20 / -3:00", view.Texts())
			}
			if railLit(view, rail, 0.4) {
				t.Fatal("canceled seek did not restore the track fill")
			}
			select {
			case cmd := <-s.cmds:
				t.Fatalf("a canceled seek sent command %q", cmd)
			default:
			}

			// Release commits the pointer position once; clamping keeps an
			// over-drag inside the track.
			view.PressButton(at(0.25), 0, 1)
			view.MoveTo(ui.Point{X: rail.X + rail.W*1.5, Y: cy})
			view.ReleaseButton(ui.Point{X: rail.X + rail.W*1.5, Y: cy}, 0)
			secs := seekTarget(t, s.cmds)
			if secs < 198 || secs > 202 {
				t.Fatalf("clamped release seeked to %.2fs, want 200s", secs)
			}
			select {
			case cmd := <-s.cmds:
				t.Fatalf("release sent a second seek command %q", cmd)
			case <-time.After(50 * time.Millisecond):
			}
			if !view.HasText("3:20") || !view.HasText("-0:00") {
				t.Fatalf("seek release showed stale clock before the next frames: %v", view.Texts())
			}
		})
	}
}

func TestToolsMusicCardRailsFollowPointerMidDrag(t *testing.T) {
	_, view, vol, s := musicCardRakko(t)
	seek := requiredRect(t, view, "播放进度")
	at := func(r ui.Rect, frac float32) ui.Point {
		return ui.Point{X: r.X + r.W*frac, Y: r.Y + r.H/2}
	}

	view.PressButton(at(seek, 0.25), 0, 1)
	view.MoveTo(at(seek, 0.5))
	if !view.HasText("1:40") || !view.HasText("-1:40") {
		t.Fatalf("held card seek clock = %v, want 1:40 / -1:40", view.Texts())
	}
	if !railLit(view, seek, 0.4) {
		t.Fatal("held card seek did not move the drawn fill")
	}
	select {
	case cmd := <-s.cmds:
		t.Fatalf("card seek move sent %q", cmd)
	default:
	}
	view.CancelPress()
	view.Frame()
	if view.HasText("1:40") || view.HasText("-1:40") {
		t.Fatalf("canceled card seek kept the drag clock: %v", view.Texts())
	}
	if railLit(view, seek, 0.4) {
		t.Fatal("canceled card seek did not restore the track fill")
	}
	select {
	case cmd := <-s.cmds:
		t.Fatalf("canceled card seek sent %q", cmd)
	default:
	}

	view.PressButton(at(seek, 0.25), 0, 1)
	view.MoveTo(at(seek, 0.5))
	view.ReleaseButton(at(seek, 0.5), 0)
	if secs := seekTarget(t, s.cmds); secs < 98 || secs > 102 {
		t.Fatalf("card seek release = %.2fs, want 100s", secs)
	}
	select {
	case cmd := <-s.cmds:
		t.Fatalf("card seek release sent a second command %q", cmd)
	case <-time.After(50 * time.Millisecond):
	}

	// Volume: the fill follows the pointer, moves/cancel write nothing,
	// release writes once and the knob stays at the released value.
	view.Frame()
	volume := requiredRect(t, view, "音量")
	if railLit(view, volume, 0.6) {
		t.Fatal("the volume rail drew fill past its idle 0.4 before the drag")
	}
	view.PressButton(at(volume, 0.5), 0, 1)
	view.MoveTo(at(volume, 0.75))
	if len(vol.sets) != 0 {
		t.Fatalf("holding the volume rail wrote %v", vol.sets)
	}
	if !railLit(view, volume, 0.6) {
		t.Fatal("held volume drag did not move the drawn fill to the pointer")
	}
	view.CancelPress()
	view.Frame()
	if len(vol.sets) != 0 {
		t.Fatalf("canceled volume drag wrote %v", vol.sets)
	}
	if railLit(view, volume, 0.6) {
		t.Fatal("canceled volume drag did not restore the 0.4 fill")
	}

	view.PressButton(at(volume, 0.5), 0, 1)
	view.MoveTo(at(volume, 0.75))
	view.ReleaseButton(at(volume, 0.75), 0)
	view.Frame()
	if len(vol.sets) != 1 || vol.sets[0] < 0.7 || vol.sets[0] > 0.8 {
		t.Fatalf("volume release wrote %v, want exactly one write about 0.75", vol.sets)
	}
	if !railLit(view, volume, 0.6) {
		t.Fatal("released volume rail snapped away from the chosen value")
	}
	select {
	case cmd := <-s.cmds:
		t.Fatalf("volume drag sent player command %q", cmd)
	default:
	}
}
