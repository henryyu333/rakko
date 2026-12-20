//go:build darwin

package shell

// The home page: player and lyrics states, the two idle states, the drop
// refusal, and the evidence renders. Rendering is headless (ui.Tester); no
// test asks lrclib.net unless it installs its own seam.

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rakko/internal/agentnotify"
	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/lyrics"
	"rakko/internal/netproxy"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

// homeRakko builds a home page at level 2 with a track when st is not nil.
func homeRakko(t *testing.T, st *platform.NowPlayingState) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	return homeRakkoWith(t, st, sheetW+2*earR, nil)
}

// homeRakkoWith runs prep before the tester's first frame, so a test can
// fill the lyric cache (or the page's lines) before the page looks for them.
func homeRakkoWith(t *testing.T, st *platform.NowPlayingState, width int, prep func(*rakko, *homePage)) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageHome,
		appNames: map[string]string{},
	}
	if st != nil {
		st.Received = time.Now()
		mountPlayer(a, seededNowPlaying(a, *st))
	}
	a.setTab(pageHome)
	a.ensurePages()
	p, _ := a.page(pageHome).(*homePage)
	if prep != nil {
		prep(a, p)
	}
	view := newRealTester(a.view, float32(width), float32(panelTestH))
	return a, view, p
}

func homeTrack() platform.NowPlayingState {
	return platform.NowPlayingState{
		Title: "夜曲", Artist: "周杰伦", Album: "十一月的萧邦",
		Duration: 227, Elapsed: 56, Rate: 1, Playing: true,
	}
}

func TestHomePlayerWithoutLyrics(t *testing.T) {
	st := homeTrack()
	a, view, _ := homeRakko(t, &st)
	view.Frame()
	view.Frame()
	for _, text := range []string{"夜曲", "周杰伦", "0:56", "-2:51"} {
		if !view.HasText(text) {
			t.Fatalf("player lacks %q; texts %v", text, view.Texts())
		}
	}
	if _, ok := view.Find("播放进度"); !ok {
		t.Fatal("the player has no seek rail")
	}
	if view.HasText("托盘里 2 个文件") {
		t.Fatal("a loaded track must show the player, not the idle page")
	}
	if w := a.pageShellW(); w != sheetW {
		t.Fatalf("a player with the lyrics column closed is %.0f wide, want %.0f", w, float32(sheetW))
	}
	// The lyrics button opens the column beside the player, says when
	// nothing was found, and the choice is kept in settings.
	oldGo, oldMain := launchSeams.GoWork, launchSeams.RunOnMain
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.GoWork, launchSeams.RunOnMain = oldGo, oldMain })
	clickVisible(t, view, "歌词（来自 lrclib.net 和网易云音乐）")
	view.Resize(homeLyricsW+2*earR, panelTestH)
	view.Frame()
	view.Frame()
	if !a.settings.LyricsOn() || a.pageShellW() != homeLyricsW {
		t.Fatalf("lyrics button: on %v, width %.0f", a.settings.LyricsOn(), a.pageShellW())
	}
	if !view.HasText("没有找到这首歌的歌词") || !view.HasText("夜曲") {
		t.Fatalf("an empty lookup must say so beside the player; texts %v", view.Texts())
	}
}

func TestHomeLyricsWidenAndAdvance(t *testing.T) {
	st := homeTrack()
	st.Elapsed = 6
	a, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, p *homePage) {
		p.key = homeTrackKey(st)
		p.lines = lyrics.ParseLRC("[00:00.00]第一句\n[00:05.00]第二句\n[00:10.00]第三句\n[00:15.00]第四句")
		p.fetched = true
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if w := a.pageShellW(); w != homeLyricsW {
		t.Fatalf("with lyrics the page is %.0f wide, want %d", w, homeLyricsW)
	}
	if f := a.desiredFrame(); f.Width < homeLyricsW+2*earR {
		t.Fatalf("the native frame is %d wide, cannot hold the %d shell and its ears", f.Width, homeLyricsW)
	}
	for _, text := range []string{"第一句", "第二句", "第三句", "第四句"} {
		if !view.HasText(text) {
			t.Fatalf("lyrics lack %q; texts %v", text, view.Texts())
		}
	}
	if p.shown != 1 {
		t.Fatalf("at 0:56 the current line is %d, want 1 (第二句)", p.shown)
	}
	view.Advance(5 * time.Second)
	view.Frame()
	if p.shown != 2 {
		t.Fatalf("five seconds later the current line is %d, want 2 (第三句)", p.shown)
	}
	// Turning lyrics off narrows the page again and hides the block.
	a.setLyrics(false)
	view.Resize(sheetW+2*earR, panelTestH)
	view.Frame()
	view.Frame()
	if a.pageShellW() != sheetW || view.HasText("第二句") {
		t.Fatalf("lyrics off: width %.0f, lyrics shown %v", a.pageShellW(), view.HasText("第二句"))
	}
}

func TestHomeLyricsLookupFailureKeepsPlayer(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		return lyrics.Result{}, context.DeadlineExceeded
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	a, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if !p.failed {
		t.Fatal("a failed lookup must be recorded for this track")
	}
	if a.pageShellW() != homeLyricsW || !view.HasText("夜曲") || !view.HasText("歌词暂时取不到") {
		t.Fatalf("a failed lookup must say so beside the player: width %.0f, texts %v", a.pageShellW(), view.Texts())
	}
	// The failure is not retried on every frame.
	calls := 0
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) { calls++; return lyrics.Result{}, nil }
	view.Frame()
	if calls != 0 {
		t.Fatalf("a failed track was retried %d times", calls)
	}
}

// A failed track is asked again once the pause is over, while it is still
// playing and the lyrics column is open, and the answer then shows.
func TestHomeLyricsRetriesAfterPause(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	var calls int
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		calls++
		if calls == 1 {
			return lyrics.Result{}, context.DeadlineExceeded
		}
		return lyrics.Result{Synced: "[00:00.00]第二遍查到了"}, nil
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	_, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if !p.failed || calls != 1 {
		t.Fatalf("first lookup: failed %v, calls %d", p.failed, calls)
	}
	// Inside the pause nothing is asked, even with frames arriving.
	view.Frame()
	view.Frame()
	if calls != 1 {
		t.Fatalf("a failed track was retried %d times inside the pause", calls)
	}
	// The page asks for a frame at the end of the pause; prepare then
	// asks again. Move the failure back to stand at that frame.
	p.failedAt = time.Now().Add(-homeLyricsRetry - time.Second)
	p.host.invalidatePanelView()
	view.Frame()
	if calls != 2 {
		t.Fatalf("after the pause the track was asked %d times, want 2", calls)
	}
	if !view.HasText("第二遍查到了") {
		t.Fatalf("the retry's lyrics are not shown; texts %v", view.Texts())
	}
}

func TestHomeLyricsFirstRetryIsFasterThanLaterRetries(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	var calls int
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		calls++
		return lyrics.Result{}, context.DeadlineExceeded
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	_, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if !p.failed || calls != 1 {
		t.Fatalf("first lookup: failed %v, calls %d", p.failed, calls)
	}
	// First retry should happen within a few seconds (6s), not 30s.
	p.failedAt = time.Now().Add(-6 * time.Second)
	p.host.invalidatePanelView()
	view.Frame()
	if calls != 2 {
		t.Fatalf("after 6s on first failure calls = %d, want 2", calls)
	}
	// Second failure backs off longer, so 6s is not enough.
	p.failedAt = time.Now().Add(-6 * time.Second)
	p.host.invalidatePanelView()
	view.Frame()
	if calls != 2 {
		t.Fatalf("after 6s on second failure calls = %d, want 2 (backed off)", calls)
	}
}

func TestHomeCachedLyricsLoadWithoutNetwork(t *testing.T) {
	st := homeTrack()
	oldFetch := launchSeams.HomeFetch
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		t.Fatal("a cached track must not go online")
		return lyrics.Result{}, nil
	}
	t.Cleanup(func() { launchSeams.HomeFetch = oldFetch })

	a, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
		a.lyricsCache().Put(homeTrackKey(st), lyrics.Result{Synced: "[00:00.00]缓存第一句\n[00:05.00]缓存第二句"})
	})
	view.Frame()
	view.Frame()
	if !view.HasText("缓存第一句") || p.key != homeTrackKey(st) {
		t.Fatalf("cached lyrics did not load: %v", view.Texts())
	}
	if a.pageShellW() != homeLyricsW {
		t.Fatalf("cached lyrics did not widen the page: %.0f", pageShellWidth(p))
	}
}

// homeFixtureStore fills the tray with two pictures and the clipboard with
// one line of text, with thumbnails ready to draw.
func homeFixtureStore(t *testing.T, a *rakko) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a.store = st
	dir := t.TempDir()
	colors := []color.RGBA{{90, 60, 200, 255}, {220, 110, 120, 255}}
	for i, c := range colors {
		path := filepath.Join(dir, []string{"cover.png", "photo.png"}[i])
		img := image.NewRGBA(image.Rect(0, 0, 80, 80))
		for y := 0; y < 80; y++ {
			for x := 0; x < 80; x++ {
				img.Set(x, y, c)
			}
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if err := st.AddFiles([]string{path}); err != nil {
			t.Fatal(err)
		}
		bmp, err := ui.DecodeBitmap(mustPNG(t, img))
		if err != nil {
			t.Fatal(err)
		}
		a.fileopsFeature().SetThumbnailForTest(st.Items[0].ID, bmp)
	}
	if err := st.AddClipText("git merge --ff-only fix 之后再继续", "com.apple.Terminal"); err != nil {
		t.Fatal(err)
	}
	a.invalidatePanelView()
}

func mustPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "*.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// agentFixture puts one running and two finished sessions in the feature.
func agentFixture(a *rakko, now time.Time) {
	a.settings.AgentNotify.Enabled = true
	ensureUsage(a).SeedAgentRuns(
		[]appusage.AgentRun{{Tool: agentnotify.ToolCodex, Task: "整理发布说明并更新 CHANGELOG", At: now.Add(-3*time.Minute - 5*time.Second)}},
		[]appusage.AgentRun{
			{Tool: agentnotify.ToolClaude, Task: "修好解析器失败的测试", At: now.Add(-20 * time.Second)},
			{Tool: agentnotify.ToolCursor, Task: "重构设置页布局", At: now.Add(-12*time.Minute - 5*time.Second)},
		})
	a.invalidatePanelView()
}

func TestHomeIdleOtterAndStatus(t *testing.T) {
	a, view, _ := homeRakko(t, nil)
	homeFixtureStore(t, a)
	agentFixture(a, time.Now())
	view.Frame()
	view.Frame()
	l := a.appLoc()
	for _, text := range []string{l.HomeDate(time.Now()), l.HomeWeekday(time.Now()),
		"Codex 正在：整理发布说明并更新 CHANGELOG", "托盘里 2 个文件"} {
		if !view.HasText(text) {
			t.Fatalf("idle home lacks %q; texts %v", text, view.Texts())
		}
	}
	if _, ok := view.Find("0:56"); ok {
		t.Fatal("no track, but the player drew")
	}
	// With nothing running, the newest finished turn takes the line.
	ensureUsage(a).SeedAgentRuns(nil, []appusage.AgentRun{
		{Tool: agentnotify.ToolClaude, Task: "修好解析器失败的测试", At: time.Now().Add(-20 * time.Second)},
	})
	a.invalidatePanelView()
	view.Frame()
	if !view.HasText("Claude Code 刚完成：修好解析器失败的测试") {
		t.Fatalf("the newest finished turn is missing; texts %v", view.Texts())
	}
}

func TestHomeIdleAwakeThenQuota(t *testing.T) {
	a, view, _ := homeHelfCompact(t)
	view.Frame()
	view.Frame()
	if !view.HasText("保持唤醒 · 剩余 42:00") || view.HasText("Claude Code 额度剩 62%") {
		t.Fatalf("keep awake must take the third line while on; texts %v", view.Texts())
	}
	if view.HasText("Codex 正在：整理发布说明并更新 CHANGELOG") {
		t.Fatal("the agent line must not appear while the switch is off")
	}
	mountAwake(a, nil)
	a.invalidatePanelView()
	view.Frame()
	if !view.HasText("Claude Code 额度剩 62%") {
		t.Fatalf("with keep awake off the tightest quota shows; texts %v", view.Texts())
	}
}

func homeHelfCompact(t *testing.T) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	a, view, p := homeRakko(t, nil)
	homeFixtureStore(t, a)
	now := time.Now()
	aw := seededAwake(a, time.Hour, now.Add(42*time.Minute))
	aw.SetNow(func() time.Time { return now })
	a.settings.AIUsage.Enabled = true
	today := aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{{Name: "5h", Length: 5 * time.Hour, UsedPct: 38, ResetsAt: now.Add(2 * time.Hour)}}}
	a.usage = newUsageForTest(a, appusage.Deps{
		Now:         func() time.Time { return now },
		FetchClaude: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		FetchCodex:  func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		LoadLast:    func() []aiusage.Quota { return []aiusage.Quota{today} },
	})
	a.invalidatePanelView()
	return a, view, p
}

// The shell and the content share one width, and the drop refusal keeps a
// file drag from replacing the home page with the tray's drop zone.
func TestHomeWidthAndNoDrop(t *testing.T) {
	a, view, p := homeRakko(t, nil)
	view.Frame()
	if a.pageShellW() != sheetW || pageBoxW(p) != contentW {
		t.Fatalf("plain home = shell %.0f content %.0f", a.pageShellW(), pageBoxW(p))
	}
	old := os.Getenv("RAKKO_DEBUG_DROP_FILES")
	t.Setenv("RAKKO_DEBUG_DROP_FILES", "/etc/hosts")
	t.Cleanup(func() { os.Setenv("RAKKO_DEBUG_DROP_FILES", old) })
	view.Frame()
	view.Frame()
	if a.trayFeature().ZoneOn() {
		t.Fatal("the home page opened a drop zone")
	}
}

// --- evidence renders ----------------------------------------------------

const homeShotDir = "/tmp/rakko-home"

// homeShotContent is one language's fixtures, so neither screenshot shows
// Han characters in the English set.
type homeShotContent struct {
	title, artist, clip string
	lyrics              []string
	tasks               []string
	names               [2]string
}

var homeShots = map[string]homeShotContent{
	"zh": {
		title: "夜曲", artist: "周杰伦", clip: "git merge --ff-only fix 之后再继续",
		lyrics: []string{"为你弹奏萧邦的夜曲", "纪念我死去的爱情", "跟夜风一样的声音", "心碎的很好听", "手在键盘敲很轻"},
		tasks:  []string{"整理发布说明并更新 CHANGELOG", "修好解析器失败的测试", "重构设置页布局"},
		names:  [2]string{"封面.png", "照片.png"},
	},
	"en": {
		title: "Talking on the Phone", artist: "Olivia Rodrigo", clip: "git merge --ff-only fix, then keep going",
		lyrics: []string{"But I got a feeling", "Wounds are healing", "Talking on the phone", "I know everybody changes", "But I hope that we don't"},
		tasks:  []string{"Write the release notes", "Fix the failing parser test", "Rework the settings layout"},
		names:  [2]string{"cover.png", "photo.png"},
	},
}

// TestHomeScreenshots renders the four states in both languages at 2× into
// /tmp/rakko-home, and audits that no label on the page is cut or outside
// the shell. Run with RAKKO_HOME_SHOTS=1.
func TestHomeScreenshots(t *testing.T) {
	if os.Getenv("RAKKO_HOME_SHOTS") != "1" {
		t.Skip("set RAKKO_HOME_SHOTS=1 to write the home page renders")
	}
	if err := os.MkdirAll(homeShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"zh", "en"} {
		c := homeShots[lang]
		for _, state := range []struct {
			name string
			sel  func(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage)
			w    int
		}{
			{"1-lyrics", homeShotLyrics, homeLyricsW + 2*earR},
			{"2-player", homeShotPlayer, sheetW + 2*earR},
			{"3-agent", homeShotAgent, sheetW + 2*earR},
			{"3p-recent", homeShotCompact, sheetW + 2*earR},
		} {
			a, view, p := state.sel(t, c)
			view.SetLocale(map[string]string{"zh": "zh-Hans", "en": "en"}[lang])
			view.Resize(float32(state.w), float32(panelTestH))
			view.SetScale(2)
			view.Frame()
			view.Frame()
			view.Advance(700 * time.Millisecond) // let the lyric scroll settle
			view.Frame()
			auditHome(t, a, view, lang, state.name)
			img := view.Image()
			f, err := os.Create(filepath.Join(homeShotDir, "home-"+state.name+"-"+lang+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()
			if pageShellWidth(p) != float32(state.w-2*earR) {
				t.Errorf("%s/%s: page width %.0f in a %d window", lang, state.name, pageShellWidth(p), state.w)
			}
		}
	}
}

// shotArt is the gradient cover the evidence renders show; the real app
// decodes whatever the player publishes.
func shotArt() *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 160, 160))
	for y := range 160 {
		for x := range 160 {
			img.Set(x, y, color.RGBA{uint8(90 + x/3), uint8(50 + y/5), uint8(190 - x/4), 255})
		}
	}
	return ui.NewBitmap(img)
}

func homeShotLyrics(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	st := homeTrack()
	st.Title, st.Artist, st.Elapsed = c.title, c.artist, 10.2
	a, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, p *homePage) {
		a.settings.SetLyrics(true)
		p.key = homeTrackKey(st)
		var b []string
		for i, line := range c.lyrics {
			b = append(b, "["+[]string{"00:00", "00:05", "00:10", "00:15", "00:20"}[i]+".00]"+line)
		}
		p.lines = lyrics.ParseLRC(stJoin(b, "\n"))
		p.fetched = true
	})
	a.playerWidget().SetArtwork(shotArt(), s.Hex("#D86B9E"))
	return a, view, p
}

func homeShotPlayer(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	st := homeTrack()
	st.Title, st.Artist = c.title, c.artist
	a, view, p := homeRakko(t, &st)
	a.playerWidget().SetArtwork(shotArt(), s.Hex("#D86B9E"))
	return a, view, p
}

func homeShotAgent(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	a, view, p := homeRakko(t, nil)
	homeShotFixtureStore(t, a, c)
	now := time.Now()
	a.settings.AgentNotify.Enabled = true
	ensureUsage(a).SeedAgentRuns(
		[]appusage.AgentRun{{Tool: agentnotify.ToolCodex, Task: c.tasks[0], At: now.Add(-3*time.Minute - 5*time.Second)}},
		[]appusage.AgentRun{
			{Tool: agentnotify.ToolClaude, Task: c.tasks[1], At: now.Add(-20 * time.Second)},
			{Tool: agentnotify.ToolCursor, Task: c.tasks[2], At: now.Add(-12*time.Minute - 5*time.Second)},
		})
	a.invalidatePanelView()
	return a, view, p
}

func homeShotCompact(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	a, view, p := homeHelfCompactWith(t, c)
	return a, view, p
}

// homeHelfCompactWith is the ③′ fixture for one language.
func homeHelfCompactWith(t *testing.T, c homeShotContent) (*rakko, *ui.Tester, *homePage) {
	t.Helper()
	a, view, p := homeRakko(t, nil)
	homeShotFixtureStore(t, a, c)
	now := time.Now()
	aw := seededAwake(a, time.Hour, now.Add(42*time.Minute))
	aw.SetNow(func() time.Time { return now })
	a.settings.AIUsage.Enabled = true
	today := aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{{Name: "5h", Length: 5 * time.Hour, UsedPct: 38, ResetsAt: now.Add(2 * time.Hour)}}}
	a.usage = newUsageForTest(a, appusage.Deps{
		Now:         func() time.Time { return now },
		FetchClaude: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		FetchCodex:  func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		LoadLast:    func() []aiusage.Quota { return []aiusage.Quota{today} },
	})
	a.invalidatePanelView()
	return a, view, p
}

func homeShotFixtureStore(t *testing.T, a *rakko, c homeShotContent) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a.store = st
	dir := t.TempDir()
	for i, col := range []color.RGBA{{90, 60, 200, 255}, {220, 110, 120, 255}} {
		path := filepath.Join(dir, c.names[i])
		img := image.NewRGBA(image.Rect(0, 0, 80, 80))
		for y := range 80 {
			for x := range 80 {
				img.Set(x, y, col)
			}
		}
		data := mustPNG(t, img)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := st.AddFiles([]string{path}); err != nil {
			t.Fatal(err)
		}
		bmp, err := ui.DecodeBitmap(data)
		if err != nil {
			t.Fatal(err)
		}
		a.fileopsFeature().SetThumbnailForTest(st.Items[0].ID, bmp)
	}
	if err := st.AddClipText(c.clip, "com.apple.Terminal"); err != nil {
		t.Fatal(err)
	}
	a.invalidatePanelView()
}

// auditHome fails when a text on the page is cut or drawn outside the
// shell, and (English) when the page says Chinese.
func auditHome(t *testing.T, a *rakko, view *ui.Tester, lang, state string) {
	t.Helper()
	w := a.pageShellW()
	var texts []string
	for _, text := range view.Texts() {
		r, ok := view.Find(text)
		if !ok || r.Y >= sheetH {
			continue // the page capsule below the shell is not the page
		}
		texts = append(texts, text)
		if r.X < -0.5 || r.Y < -0.5 || r.X+r.W > w+0.5 || r.Y+r.H > sheetH+0.5 {
			t.Errorf("%s/%s: %q at %+v leaves the %.0f×%d shell", lang, state, text, r, w, sheetH)
		}
	}
	if lang == "en" {
		assertNoHan(t, state, texts)
	}
}

func stJoin(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// The music card's tap opens the home page, not a second player page.
func TestMusicCardOpensHome(t *testing.T) {
	a := &rakko{settings: settings.Default()}
	p := a.toolsPage()
	p.Tapped("playing")
	if a.tab != pageHome {
		t.Fatalf("the music card opened %q, want the home page", a.tab)
	}
	if a.page(pageHome) == nil {
		t.Fatal("the home page is not registered")
	}
}

// Leaving the home page and coming back keeps the lyric state and both
// widths; the shell target follows the page on screen.
func TestHomeSwitchAwayAndBack(t *testing.T) {
	st := homeTrack()
	st.Elapsed = 6
	a, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, p *homePage) {
		a.settings.SetLyrics(true)
		p.key = homeTrackKey(st)
		p.lines = lyrics.ParseLRC("[00:00.00]第一句\n[00:05.00]第二句\n[00:10.00]第三句")
		p.fetched = true
	})
	view.Frame()
	if a.pageShellW() != homeLyricsW {
		t.Fatalf("home with lyrics = %.0f, want %d", a.pageShellW(), homeLyricsW)
	}
	a.setTab(pageTray)
	view.Resize(sheetW+2*earR, panelTestH)
	view.Frame()
	view.Frame()
	if a.pageShellW() != sheetW {
		t.Fatalf("tray page = %.0f, want %d", a.pageShellW(), sheetW)
	}
	a.openHomePage()
	view.Resize(homeLyricsW+2*earR, panelTestH)
	view.Frame()
	view.Frame()
	if a.pageShellW() != homeLyricsW || !view.HasText("第二句") {
		t.Fatalf("back home: width %.0f, lyrics %v", a.pageShellW(), view.HasText("第二句"))
	}
	if p.shown < 0 {
		t.Fatal("the lyric line was lost on the way back")
	}
}

// A paused track keeps the player with the play glyph.
func TestHomePlayerPaused(t *testing.T) {
	st := homeTrack()
	st.Playing = false
	_, view, _ := homeRakko(t, &st)
	view.Frame()
	view.Frame()
	if !view.HasText("夜曲") || !view.HasText("播放") {
		t.Fatalf("paused player: %v", view.Texts())
	}
	if view.HasText("暂停") {
		t.Fatal("a paused track must offer play, not pause")
	}
}

// Repeated failures keep asking at the settled cadence: the page never
// gives up on the track it is showing, so a network that comes back
// mid-song is enough and no song change is needed.
func TestHomeLyricsRetryNeverStops(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	var calls int
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		calls++
		return lyrics.Result{}, context.DeadlineExceeded
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	_, view, p := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	// Far beyond the old three-retry limit the track is still asked again
	// once the settled pause has passed.
	p.failCount = 9
	p.failedAt = time.Now().Add(-homeLyricsRetry - time.Second)
	p.host.invalidatePanelView()
	view.Frame()
	if calls != 2 {
		t.Fatalf("after ten failures the track was asked %d times; a give-up limit survived", calls)
	}
	// The note still schedules its own frame, whichever failure it shows.
	if delay, ok := p.retryDelay(); !ok || delay != homeLyricsRetry {
		t.Fatalf("retryDelay after many failures = %v, %v; want %v, true", delay, ok, homeLyricsRetry)
	}
}

// A new track cancels the lookup still in flight: rapid song changes must
// not leave a trail of requests racing each other to the services.
func TestHomeLyricsSongChangeCancelsInflightLookup(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	started := make(chan context.Context, 4)
	applied := make(chan func(), 4)
	launchSeams.HomeFetch = func(ctx context.Context, _ lyrics.Track) (lyrics.Result, error) {
		started <- ctx
		<-ctx.Done()
		return lyrics.Result{}, ctx.Err()
	}
	launchSeams.GoWork = func(fn func()) { go fn() }
	launchSeams.RunOnMain = func(fn func()) { applied <- fn }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	a, view, _ := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	first := <-started
	// The track changes while the first lookup is still on its way.
	next := homeTrack()
	next.Title = "以父之名"
	next.Received = time.Now()
	a.playerWidget().Seed(next, true)
	a.invalidatePanelView()
	view.Frame()
	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the previous track's lookup was left running")
	}
	// The first lookup's answer arrives after the switch and is dropped
	// on the main thread, the way the running app would.
	select {
	case fn := <-applied:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("the canceled lookup never reported back")
	}
	// The new track asks on its own, with its own budget.
	second := <-started
	select {
	case <-second.Done():
		t.Fatal("the new track's lookup was canceled without a song change")
	default:
	}
}

// A proxy that demands authentication says so in the lyrics column, in
// the words of the setting's language, instead of the generic failure.
func TestHomeLyricsProxyAuthNote(t *testing.T) {
	st := homeTrack()
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		return lyrics.Result{}, netproxy.ErrProxyAuthRequired
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	_, view, _ := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if !view.HasText(locales.In("zh-Hans").HomeLyricsProxyAuth()) {
		t.Fatalf("the proxy-auth note is not shown: %v", view.Texts())
	}
	if view.HasText(locales.In("zh-Hans").HomeLyricsFailed()) {
		t.Fatalf("the generic failure hides the proxy reason: %v", view.Texts())
	}
}

// A track without a duration has no timeline worth drawing: no seek rail or
// clock labels, the lyrics column says why instead of looking lines up, and
// the home fetch is never called for it.
func TestHomeNoClockHidesProgressAndSkipsLyrics(t *testing.T) {
	st := homeTrack()
	st.Duration, st.Elapsed = 0, 0
	calls := 0
	oldFetch, oldGo, oldMain := launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain
	launchSeams.HomeFetch = func(context.Context, lyrics.Track) (lyrics.Result, error) {
		calls++
		return lyrics.Result{}, nil
	}
	launchSeams.GoWork = func(fn func()) { fn() }
	launchSeams.RunOnMain = func(fn func()) { fn() }
	t.Cleanup(func() { launchSeams.HomeFetch, launchSeams.GoWork, launchSeams.RunOnMain = oldFetch, oldGo, oldMain })

	_, view, _ := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, _ *homePage) {
		a.settings.SetLyrics(true)
	})
	view.Frame()
	view.Frame()
	if _, ok := view.Find("home-progress"); ok {
		t.Fatal("a track without a duration must not draw the seek rail")
	}
	if view.HasText("0:00") || view.HasText("-0:00") {
		t.Fatalf("a track without a duration must not draw clock labels: %v", view.Texts())
	}
	if !view.HasText(locales.In("zh-Hans").HomeLyricsNoClock()) {
		t.Fatalf("the lyrics column must explain the missing timeline: %v", view.Texts())
	}
	if calls != 0 {
		t.Fatalf("home fetch called %d times for a track with no clock", calls)
	}
	if !view.HasText("夜曲") {
		t.Fatalf("the player itself must stay up: %v", view.Texts())
	}
}
