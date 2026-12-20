//go:build darwin

package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
)

// stubNowPlaying builds a module whose helper is a pair of pipes: the
// test writes helper lines into it and reads the commands sent back, so
// no perl and no real MediaRemote are involved.
type stubNowPlaying struct {
	mod   *NowPlaying
	lines io.WriteCloser // test → module: helper stdout
	cmds  chan string    // module → test: commands the module sent
}

func newStubNowPlaying(t *testing.T) *stubNowPlaying {
	t.Helper()
	// module → test (commands the module sends)
	cmdR, cmdW := io.Pipe()
	// test → module (helper stdout lines)
	lineR, lineW := io.Pipe()
	s := &stubNowPlaying{lines: lineW, cmds: make(chan string, 8)}
	// Drain the command pipe on its own goroutine: a click handler writes
	// synchronously, so a full pipe must never block the UI thread.
	go func() {
		sc := bufio.NewScanner(cmdR)
		for sc.Scan() {
			s.cmds <- sc.Text()
		}
		close(s.cmds)
	}()
	host := platform.NewNowPlayingHostWithSource(func(ctx context.Context) (io.WriteCloser, io.ReadCloser, func() error, error) {
		// The stub child "exits" when the host is stopped, so Stop does
		// not wait out its one-second grace period.
		wait := func() error { lineR.Close(); return nil }
		return cmdW, lineR, wait, nil
	})
	h := newFixtureHost()
	music := NewMusic(h, nil, MusicSeams{})
	s.mod = NewNowPlaying(h, music, &Cards{}, NowPlayingSeams{})
	music.np = s.mod
	s.mod.np = host
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	s.mod.started = true
	t.Cleanup(func() {
		host.Stop()
		lineW.Close()
		cmdW.Close()
	})
	return s
}

// feed pushes one helper line and steps refreshes until the module has
// folded it in (the helper runs on its own goroutine, so the line is
// never there instantly).
func (s *stubNowPlaying) feed(t *testing.T, line string) platform.NowPlayingState {
	t.Helper()
	s.mod.refresh(time.Now())
	before := s.mod.snap
	if _, err := io.WriteString(s.lines, line+"\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mod.refresh(time.Now())
		if s.mod.snap != before {
			return s.mod.last
		}
		if time.Now().After(deadline) {
			t.Fatalf("line %s did not change the module state", line)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestNPSnapOf(t *testing.T) {
	now := time.Now()
	if got := npSnapOf(platform.NowPlayingState{}, false, true, now); got != (npSnap{}) {
		t.Fatalf("no state must project to the zero snapshot, got %+v", got)
	}
	st := platform.NowPlayingState{Playing: true, Title: "T", Artist: "A", ArtID: "id",
		Elapsed: 10, Rate: 1, Received: now.Add(-2 * time.Second)}
	got := npSnapOf(st, true, true, now)
	want := npSnap{have: true, playing: true, title: "T", artist: "A", artID: "id", position: 12}
	if got != want {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
	// Panel closed: the same state is still live but the moving position
	// is not compared, so the tick does not wake once a second.
	closed := npSnapOf(st, true, false, now)
	if !closed.have || closed.position != 0 {
		t.Fatalf("closed-panel snapshot = %+v", closed)
	}
	if closed == got {
		t.Fatal("a position-bearing snapshot must differ from a closed one")
	}
	// A paused track keeps its frozen position but reports not playing.
	paused := npSnapOf(platform.NowPlayingState{Title: "T", Elapsed: 10, Received: now.Add(-time.Hour)}, true, true, now)
	if paused.playing || paused.position != 10 {
		t.Fatalf("paused snapshot = %+v", paused)
	}
}

func TestNowPlayingTrackWhilePlayingAndPaused(t *testing.T) {
	s := newStubNowPlaying(t)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","artist":"A","duration":100,"elapsed":5}`)
	// Music never owns the collapsed notch: it feeds only the peek wings
	// and the panel card, so playing must report a track while paused does
	// too — the controls are most useful while paused.
	if !s.mod.HasTrack() {
		t.Fatal("playing music must still feed the peek wings and card")
	}
	// Paused: the peek wings and card stay for resuming.
	s.feed(t, `{"ok":true,"isPlaying":false,"appState":2,"title":"T","artist":"A","duration":100,"elapsed":5}`)
	if !s.mod.HasTrack() {
		t.Fatal("paused playback must still have a card")
	}
}

func TestNowPlayingClearsOnEmptyStateAndRedecodesSameTrack(t *testing.T) {
	s := newStubNowPlaying(t)
	artB64 := base64.StdEncoding.EncodeToString(testPNG(t))
	songLine := `{"ok":true,"isPlaying":true,"appState":1,"title":"夜曲","artist":"周杰伦","duration":227,"elapsed":10,"artID":"track-a","art":"` + artB64 + `"}`
	emptyLine := `{"ok":true,"isPlaying":false,"appState":0,"title":"","artist":"","album":"","duration":0,"elapsed":0,"app":"","artID":""}`

	s.feed(t, songLine)
	if !s.mod.HasTrack() {
		t.Fatal("expected active track after song line")
	}
	if s.mod.art == nil {
		t.Fatal("expected decoded cover art after song line")
	}

	// Player quits -> helper sends empty snapshot -> track and artwork must clear.
	s.feed(t, emptyLine)
	if s.mod.HasTrack() || s.mod.Playing() {
		t.Fatalf("empty snapshot must clear track; have=%v last=%+v", s.mod.have, s.mod.last)
	}
	if _, ok := s.mod.Track(); ok {
		t.Fatal("track() must return false after empty snapshot")
	}
	if s.mod.art != nil {
		t.Fatal("artwork bitmap must be cleared when no player is playing")
	}

	// Same song returns after an idle gap -> artwork must decode again.
	s.feed(t, songLine)
	if !s.mod.HasTrack() {
		t.Fatal("expected track to return after replay")
	}
	if s.mod.art == nil {
		t.Fatal("cover art was not re-decoded when the same track returned after idle")
	}
}

func TestPlayPausePressHoldsUntilHelperAgrees(t *testing.T) {
	s := newStubNowPlaying(t)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","duration":100,"elapsed":5,"hasRate":true,"rate":1}`)
	s.mod.Send(platform.NPPlayPause)
	s.expectCommand(t, "toggle")
	if s.mod.last.Playing {
		t.Fatal("the press must flip the shown state at once")
	}
	// A line the app emitted before processing the command still says
	// playing: it must not flip the button back to "pause".
	s.push(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","duration":100,"elapsed":6,"hasRate":true,"rate":1}`)
	if s.mod.last.Playing {
		t.Fatal("a stale helper line overwrote the press")
	}
	// The helper catches up. Agreement clears the override.
	s.push(t, `{"ok":true,"isPlaying":false,"appState":2,"title":"T","duration":100,"elapsed":6,"hasRate":true,"rate":0}`)
	if s.mod.last.Playing {
		t.Fatal("the helper's paused state was not adopted")
	}
	// With the override settled, the next real state is trusted, so the
	// user's later play (from the app) is not masked.
	s.push(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","duration":100,"elapsed":6,"hasRate":true,"rate":1}`)
	if !s.mod.last.Playing {
		t.Fatal("a settled override must not mask real playback")
	}
}

func TestNowPlayingDecodesWebPArtwork(t *testing.T) {
	webp, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	m := newTestNowPlaying()
	m.decodeArt(platform.NowPlayingState{ArtID: "w", Art: webp, App: "com.netease.163music"})
	if m.art == nil || m.artIsIcon || m.artDone != "w" {
		t.Fatalf("WebP artwork: art=%v icon=%v done=%q, want the decoded cover", m.art, m.artIsIcon, m.artDone)
	}
}

func TestNowPlayingDecodeArtOncePerTrack(t *testing.T) {
	m := newTestNowPlaying()
	pngBytes := testPNG(t)
	m.decodeArt(platform.NowPlayingState{ArtID: "a", Art: pngBytes})
	if m.art == nil || m.artIsIcon {
		t.Fatal("a valid PNG must decode as the cover")
	}
	if m.artDone != "a" || m.artState() != npArtCover {
		t.Fatalf("artDone = %q state = %d, want a/cover", m.artDone, m.artState())
	}
	// The same track never re-decodes.
	bitmap := m.art
	m.decodeArt(platform.NowPlayingState{ArtID: "a", Art: pngBytes})
	if m.art != bitmap {
		t.Fatal("the same track must reuse the decoded bitmap")
	}
	// A new track whose blob cannot be decoded drops the old artwork. Until
	// a line names the app it is retried rather than latched.
	m.decodeArt(platform.NowPlayingState{ArtID: "b", Art: []byte("not an image")})
	if m.art != nil || m.artDone == "b" {
		t.Fatalf("an undecodable blob without an app must clear the art and stay retryable: art=%v tried=%q", m.art, m.artDone)
	}
	// The helper declares the artwork missing (after its grace window) but
	// no line has named an app yet: nothing to draw and nothing is latched,
	// so a later line naming the bundle still gets its chance.
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true})
	if m.art != nil || m.iconFor != "" || m.artDone == "c" {
		t.Fatalf("artwork-less track without an app: art=%v iconFor=%q done=%q", m.art, m.iconFor, m.artDone)
	}
	var lookups []string
	m.seams.NewIcon = func(bundle string) *ui.Bitmap {
		lookups = append(lookups, bundle)
		return nil
	}
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true})
	if m.iconFor != "" || len(lookups) != 0 {
		t.Fatal("an app-less line must not look up or latch an icon")
	}
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true, App: "com.example.player"})
	if m.iconFor != "c" || len(lookups) != 1 || lookups[0] != "com.example.player" {
		t.Fatalf("the named app must be looked up once: iconFor=%q lookups=%v", m.iconFor, lookups)
	}
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true, App: "com.example.player"})
	if len(lookups) != 1 {
		t.Fatal("the fallback must be looked up once per track")
	}
	// Artwork that arrives late for a track still decodes (the helper's
	// artMissing deadline is not the reader's last word).
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true, Art: pngBytes})
	if m.art == nil || m.artDone != "c" {
		t.Fatal("late artwork must still decode and replace the fallback")
	}
	if m.artIsIcon || m.artState() != npArtCover {
		t.Fatal("late artwork must be shown as the cover, not an icon")
	}
	// A later missing line for the same track must not clear the cover.
	m.decodeArt(platform.NowPlayingState{ArtID: "c", ArtMissing: true})
	if m.art == nil {
		t.Fatal("a repeated missing line must not drop a decoded cover")
	}
	// An empty artwork without artMissing (title-first sample) is not
	// remembered as tried, so its own late blob decodes.
	m.decodeArt(platform.NowPlayingState{ArtID: "d"})
	if m.artDone == "d" {
		t.Fatal("an empty artwork without artMissing must not be remembered as done")
	}
	m.decodeArt(platform.NowPlayingState{ArtID: "d", Art: pngBytes})
	if m.art == nil {
		t.Fatal("late artwork must still decode")
	}
}

func TestNowPlayingFallsBackToTheAppIcon(t *testing.T) {
	icon := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	m := newTestNowPlaying()
	m.seams.NewIcon = func(bundle string) *ui.Bitmap {
		if bundle != "com.example.player" {
			t.Fatalf("looked up %q", bundle)
		}
		return icon
	}
	m.decodeArt(platform.NowPlayingState{ArtID: "x", ArtMissing: true, App: "com.example.player"})
	if m.art != icon || !m.artIsIcon || m.artState() != npArtIcon {
		t.Fatalf("app icon fallback: art=%p isIcon=%v state=%d", m.art, m.artIsIcon, m.artState())
	}
}

func TestNowPlayingStopsWhenHelperDies(t *testing.T) {
	s := newStubNowPlaying(t)
	s.feed(t, `{"ok":true,"isPlaying":true,"appState":1,"title":"T","elapsed":1}`)
	if !s.mod.Playing() {
		t.Fatal("state must be live")
	}
	// The helper's stdout ends: the module must notice, drop the state
	// and schedule a restart rather than showing a frozen track.
	if err := s.lines.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !s.mod.np.Dead() {
		if time.Now().After(deadline) {
			t.Fatal("host did not notice the helper exit")
		}
		time.Sleep(2 * time.Millisecond)
	}
	s.mod.Tick(time.Now())
	if s.mod.Playing() || s.mod.np != nil || s.mod.started {
		t.Fatal("a dead helper must clear the state and stop the module")
	}
	// The restart is delayed, not immediate (no process churn).
	if s.mod.retryAt.IsZero() {
		t.Fatal("a restart must be scheduled with a delay")
	}
}

func TestNowPlayingStartFailureIsRetriedLater(t *testing.T) {
	m := newTestNowPlaying()
	m.seams.NewHost = func() *platform.NowPlayingHost {
		return platform.NewNowPlayingHostWithSource(func(context.Context) (io.WriteCloser, io.ReadCloser, func() error, error) {
			return nil, nil, nil, errors.New("no helper here")
		})
	}
	now := time.Now()
	m.Tick(now)
	if m.started || m.np != nil {
		t.Fatal("a failed start must not leave a host behind")
	}
	if m.retryAt.IsZero() || !m.retryAt.After(now) {
		t.Fatal("a failed start must schedule a retry")
	}
	// The next ticks inside the delay must not even try again.
	tries := 0
	m.seams.NewHost = func() *platform.NowPlayingHost {
		tries++
		return platform.NewNowPlayingHostWithSource(func(context.Context) (io.WriteCloser, io.ReadCloser, func() error, error) {
			return nil, nil, nil, errors.New("still nothing")
		})
	}
	m.Tick(now.Add(npRetryDelay / 2))
	if tries != 0 {
		t.Fatal("a tick inside the retry delay must not restart the helper")
	}
	m.Tick(now.Add(npRetryDelay + time.Second))
	if tries != 1 {
		t.Fatal("a tick past the delay must retry once")
	}
	if m.HasTrack() {
		t.Fatal("a module that never started must stay silent")
	}
}

// newTestNowPlaying is a player with a fixture host and no real helper.
func newTestNowPlaying() *NowPlaying {
	h := newFixtureHost()
	music := NewMusic(h, nil, MusicSeams{})
	m := NewNowPlaying(h, music, &Cards{}, NowPlayingSeams{})
	music.np = m
	return m
}

// push writes one helper line and refreshes once it has been read. Unlike
// feed it does not require the visible snapshot to change: a contradicted
// optimistic state is folded in and then overridden, which is exactly the
// case under test.
func (s *stubNowPlaying) push(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(s.lines, line+"\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	s.mod.refresh(time.Now())
}

// expectCommand checks the next command the module sent to the helper.
func (s *stubNowPlaying) expectCommand(t *testing.T, want string) {
	t.Helper()
	select {
	case got, ok := <-s.cmds:
		if !ok {
			t.Fatalf("the command pipe closed before %q arrived", want)
		}
		if got != want {
			t.Fatalf("the module sent %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no %q command arrived", want)
	}
}

// testPNG is a tiny valid PNG for the artwork decode path.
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
