package shell

// 首页（design/explore/home-v3.html、home-v4.html）：点刘海仍是搜索条，页面
// 胶囊最左边的「首页」进这里。它只看「此刻」：有正在播放时就是播放器，左下
// 角的歌词按钮开着时加宽到 640，右边滚动歌词（找不到时写一行原因）；没有
// 播放时是海獭陪着：今天的日期和几行状态。没有方格、不接受拖入、没有编辑
// 模式。

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appcompanion "rakko/internal/app/companion"
	apptools "rakko/internal/app/tools"
	appusage "rakko/internal/app/usage"
	"rakko/internal/companion"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/lyrics"
	"rakko/internal/netproxy"
	"rakko/internal/platform"
	"rakko/internal/settingsui"
	"rakko/internal/store"
	"rakko/locales"
)

const (
	homeLyricsW          = 640              // the page beside the lyrics column
	homePlayerCol        = 300              // the player's column there
	homeLineH            = 28               // one lyric line
	homeLyricsBtn        = 30               // the player's lyrics button
	homeOtterW           = 112              // the idle page's otter
	homeLyricsWait       = 10 * time.Second // lrclib, its retries and netease
	homeLyricsFirstRetry = 5 * time.Second  // quick retry after an initial failure
	homeLyricsRetry      = 30 * time.Second // backoff for repeated failures
)

var (
	// homeSymbol is the house glyph in the capsule.
	homeSymbol = symbol(`<path d="M4 11l8-6 8 6v8H4z"/><path d="M10 19v-5h4v5"/>`)
	// lyricsSymbol is the player's lyrics button: lines of text and a note.
	lyricsSymbol = symbol(`<path d="M4 6h11M4 10h11M4 14h7"/><circle cx="16.5" cy="17" r="2.2"/><path d="M18.7 17V9l2.3 1.2"/>`)
)

// homePage is the home page. The lyric state belongs to the page, not the
// now-playing module: it depends on the track that is loaded, and a new
// track starts a new lookup while the old answer stays in the cache.
type homePage struct {
	host *rakko

	key       string // the track the state below belongs to
	lines     []lyrics.Line
	synced    string
	none      bool // a completed lookup with nothing to show
	loading   bool
	failed    bool      // this track's lookup failed: stay on the player
	failedAt  time.Time // when it failed; a retry waits retryDelay()
	failedErr error     // why it failed; the note's wording follows it
	failCount int       // consecutive failures for this track
	fetched   bool      // the fetch for key was started
	shown     int       // lyric line the scroll was last moved to
	scrollTo  int       // line to centre once the scroll has a measured range

	fetchCancel context.CancelFunc // the lookup in flight for this page, if any
	lscroll     *ui.ScrollState
	dragKey     string // last page-body key while not seeking, kept stable under a seek drag
}

func (p *homePage) id() pageID                        { return pageHome }
func (p *homePage) label() string                     { return locales.PageHome() }
func (p *homePage) labelIn(l locales.Messages) string { return l.PageHome() }
func (p *homePage) title() string                     { return locales.PageHome() }
func (p *homePage) titleIn(l locales.Messages) string { return l.PageHome() }
func (p *homePage) enabled() bool                     { return true }
func (p *homePage) fullBleed() bool                   { return true }
func (p *homePage) icon(_ bool) ui.Element {
	return ui.Icon(homeSymbol)
}
func (p *homePage) actions() []ui.Element { return nil }

// width is the shell width this page needs now: 640 while the lyrics
// column is open beside a track, otherwise the sheet's 440. layout calls it
// before the body, so the shell, the window frame and the content agree on
// one width.
func (p *homePage) width() float32 {
	p.prepare(false)
	if _, ok := p.track(); !ok || !p.host.settings.LyricsOn() {
		return sheetW
	}
	return homeLyricsW
}

// track is the system's current sound, when the now-playing feature is on.
func (p *homePage) track() (platform.NowPlayingState, bool) {
	np := p.host.playerFeature().Player()
	if !np.HasTrack() {
		return platform.NowPlayingState{}, false
	}
	return np.Track()
}

// body draws the state for what is playing now.
func (p *homePage) body(_ bool, live bool) ui.Element {
	p.prepare(live)
	w := pageBoxW(p)
	st, ok := p.track()
	if !ok {
		return p.idleBody(w)
	}
	if p.host.settings.LyricsOn() {
		return p.lyricsBody(w, st)
	}
	return p.playerBody(w, st)
}

// prepare keeps the lyric state for the loaded track: a new track resets
// it and reads the cache; a live page asks for one lookup when the cache
// has nothing. It is safe to call from width() (live false) and the body.
func (p *homePage) prepare(live bool) {
	st, ok := p.track()
	if !ok {
		p.key, p.lines, p.none, p.loading, p.failed, p.failedAt, p.failedErr, p.failCount, p.fetched, p.shown, p.scrollTo = "", nil, false, false, false, time.Time{}, nil, 0, false, -1, -1
		p.cancelFetch()
		return
	}
	key := homeTrackKey(st)
	if key != p.key {
		p.key, p.lines, p.none, p.loading, p.failed, p.failedAt, p.failedErr, p.failCount, p.fetched, p.shown, p.scrollTo = key, nil, false, false, false, time.Time{}, nil, 0, false, -1, -1
		// The new track makes the old lookup's answer irrelevant: stop it
		// instead of letting a whole request round finish on its own.
		p.cancelFetch()
		if r, ok := p.host.lyricsCache().Get(key); ok {
			p.adopt(r)
		}
	}
	if p.failed && !p.failedAt.IsZero() {
		if delay, ok := p.retryDelay(); ok && time.Since(p.failedAt) >= delay {
			// The service was busy or down; ask again with bounded backoff
			// instead of blacklisting the track for as long as it plays.
			p.failed, p.failedErr, p.fetched = false, nil, false
		}
	}
	if !live || !st.HasClock() || !p.host.settings.LyricsOn() || p.loading || p.fetched || p.failed || len(p.lines) > 0 || p.none {
		return
	}
	p.fetched, p.loading = true, true
	t := lyrics.Track{
		Title: st.Title, Artist: st.Artist, Album: st.Album,
		Duration: int(math.Round(st.Duration)),
	}
	ctx, cancel := context.WithTimeout(context.Background(), homeLyricsWait)
	p.fetchCancel = cancel
	seams := p.host.seam()
	seams.GoWork(func() {
		defer cancel()
		res, err := seams.HomeFetch(ctx, t)
		seams.RunOnMain(func() { p.apply(key, res, err) })
	})
}

// cancelFetch stops the lookup this page no longer needs — no track, or a
// new one — so a rapid song change does not leave a trail of requests
// racing each other to the same services.
func (p *homePage) cancelFetch() {
	if p.fetchCancel != nil {
		p.fetchCancel()
		p.fetchCancel = nil
	}
}

// adopt folds one answer into the page's lines: only synced words count,
// and an instrumental or empty answer leaves the player up.
func (p *homePage) adopt(r lyrics.Result) {
	lines := lyrics.ParseLRC(r.Synced)
	if r.Instrumental || len(lines) == 0 {
		r = lyrics.Result{None: true, Instrumental: r.Instrumental}
		lines = nil
	}
	p.lines, p.none = lines, r.None
}

// apply stores a lookup answer and asks for the frame that widens the page
// to its lyrics. Errors leave the player up — and ask for their own frame,
// because a paused track is the one case where nothing else redraws.
func (p *homePage) apply(key string, r lyrics.Result, err error) {
	if key != p.key {
		return // the track changed while the answer was on its way
	}
	p.loading = false
	p.fetchCancel = nil
	if err != nil {
		p.failed, p.failedAt, p.failedErr = true, time.Now(), err
		p.failCount++
		// The loading line must give way to the failure line even while
		// paused: nothing else animates this page then.
		p.host.homeChanged()
		return
	}
	p.failCount = 0
	p.adopt(r)
	p.host.lyricsCache().Put(key, r)
	p.host.homeChanged()
}

// retryDelay is the pause before this track is asked again. It never
// gives up on the track: after the quick first retries the cadence settles
// at homeLyricsRetry, so a network that comes back mid-song is enough — no
// song change needed to restart the asking.
func (p *homePage) retryDelay() (time.Duration, bool) {
	switch p.failCount {
	case 0, 1:
		return homeLyricsFirstRetry, true
	case 2:
		return 15 * time.Second, true
	default:
		return homeLyricsRetry, true
	}
}

// homeTrackKey is the cache key for a track: title, artist, the album when
// the player reports one, and the rounded duration LRCLIB matches on.
func homeTrackKey(st platform.NowPlayingState) string {
	return lyrics.Key(lyrics.Track{Title: st.Title, Artist: st.Artist, Album: st.Album, Duration: int(math.Round(st.Duration))})
}

// openHomePage opens the home page (the tools page's music card, or a
// caller that wants the player). The notch's expand gestures still open the
// search bar.
func (a *rakko) openHomePage() {
	if !a.visible {
		a.show(false)
	}
	a.openPage(pageHome)
}

// homeChanged re-asks the window for the page's new width and one frame.
func (a *rakko) homeChanged() {
	a.syncWindowFrame()
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
}

// setLyrics opens or closes the lyrics column (the player's lyrics button).
// The page reads it before the next layout, so closing narrows the page at
// once and stops any later request; a lookup already in flight is ignored.
func (a *rakko) setLyrics(on bool) {
	next := a.settings
	next.SetLyrics(on)
	if !a.applySettings(next) {
		return
	}
	if p, ok := a.page(pageHome).(*homePage); ok {
		p.shown = -1
	}
	a.homeChanged()
}

// lyricsCache is the per-rakko cache in the data directory.
func (a *rakko) lyricsCache() *lyrics.Cache {
	if a.lyrCache == nil {
		a.lyrCache = lyrics.NewCache(a.dataDir)
	}
	return a.lyrCache
}

// playerBody is state ②: cover, title/artist, equalizer, the seek rail and
// the transport, centred in the page.
func (p *homePage) playerBody(w float32, st platform.NowPlayingState) ui.Element {
	ui.Column().Key("home-player").Style(style.Width(w), style.Height(pageBodyH), style.Justify(style.Center), style.Translate(0, 23)).Children(func() {
		p.player(w, st)
	})
	return ui.Box().Style(style.Width(0), style.Height(0))
}

// player draws the player in w points: one row of artwork and names, the
// seek row, and the three transport buttons.
func (p *homePage) player(w float32, st platform.NowPlayingState) {
	c := ui.Current()
	m := p.host.playerFeature().Player()
	music := p.host.music()
	l := l10n.Loc()
	now := c.Now()
	dur, pos := st.Duration, st.Position(now)
	if dur > 0 {
		pos = min(max(pos, 0), dur)
	}
	idleFrac := float32(0)
	if dur > 0 {
		idleFrac = float32(pos / dur)
	}
	ui.Row().Key("home-art-row").Style(style.Width(w), style.Align(style.Center), style.Gap(14)).Children(func() {
		m.CoverArt("home-art", 64, 12)
		ui.Column().Key("home-names").Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(st.Title).Key("home-title").Style(style.SingleLine(true), style.FontSize(15), style.FontWeight(600), style.TextColor(ink))
			if st.Artist != "" {
				ui.Text(st.Artist).Key("home-artist").Style(style.SingleLine(true), style.FontSize(13), style.TextColor(ink2))
			}
		})
		if st.Playing {
			ui.Box().Key("home-eq").Style(style.Width(34)).Children(func() { m.EqBars(true) })
		}
	})
	if !st.HasClock() {
		ui.Box().Key("home-seek").Style(style.Height(14), style.Margin(14, 0, 0, 0))
	} else {
		ui.Row().Key("home-seek").Style(style.Margin(14, 0, 0, 0), style.Width(w), style.Align(style.Center), style.Gap(8)).Children(func() {
			nowText := func() string {
				return apptools.FormatClock(music.SeekSeconds(c.Now(), pos, dur))
			}
			remText := func() string {
				return "-" + apptools.FormatClock(max(0, dur-music.SeekSeconds(c.Now(), pos, dur)))
			}
			nowW := apptools.ClockTextW(apptools.FormatClock(dur), 11.5)
			remW := apptools.ClockTextW("-"+apptools.FormatClock(dur), 11.5)
			ui.Text(nowText).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(ink3), style.Width(nowW))
			music.SeekRail("home-progress", idleFrac, dur, 14, 5).Style(style.Grow(1), style.MinWidth(0))
			ui.Text(remText).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(ink3), style.Width(remW))
		})
	}
	// The lyrics button sits at the left and an empty slot of the same
	// width at the right, so the transport stays centred.
	ui.Row().Key("home-ctrl").Style(style.Margin(16, 0, 0, 0), style.Width(w), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		p.lyricsButton()
		ui.Row().Key("home-transport").Style(style.Align(style.Center), style.Gap(26)).Children(func() {
			m.ControlButton("home-prev", apptools.PrevFill, l.PreviousTrack(), platform.NPPrevious, 30, 17)
			m.ControlButton("home-toggle", apptools.ToggleSymbol(st.Playing), apptools.PlayPauseText(l, st.Playing), platform.NPPlayPause, 38, 22)
			m.ControlButton("home-next", apptools.NextFill, l.NextTrack(), platform.NPNext, 30, 17)
		})
		if p.host.weekly != nil {
			// The report keeps a door on the playing home too: the idle
			// entry is not on screen while music is.
			lw := l.WeeklyEntryTitle()
			rb := ui.ButtonBase().Key("home-weekly-btn").Style(style.Width(homeLyricsBtn), style.Height(homeLyricsBtn), style.Radius(homeLyricsBtn/2), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(fill1))).Label(lw).Tooltip(lw)
			rb.Children(func() { ui.Icon(apptools.WeeklySymbol).Style(style.Width(16), style.Height(16), style.TextColor(ink2)) })
			rb.OnClick(func() {
				p.host.weekly.OpenLastWeekPage()
			})
		} else {
			ui.Box().Key("home-ctrl-pad").Style(style.Width(homeLyricsBtn), style.Height(homeLyricsBtn))
		}
	})
	if st.Playing {
		p.host.schedulePanelHomeWake(c.Now()) // the clock and the lyric line move on
	}
}

// lyricsButton opens and closes the lyrics column; lit while it is open.
func (p *homePage) lyricsButton() {
	on := p.host.settings.LyricsOn()
	attrs := []style.Attr{style.Width(homeLyricsBtn), style.Height(homeLyricsBtn), style.Radius(homeLyricsBtn / 2), style.Align(style.Center), style.Justify(style.Center)}
	if on {
		attrs = append(attrs, style.Background(fill2))
	} else {
		attrs = append(attrs, style.Hover(style.Background(fill1)))
	}
	b := ui.ButtonBase().Key("home-lyrics-btn").Style(attrs...).Label(l10n.Loc().HomeLyrics())
	b.Children(func() {
		col := ink2
		if on {
			col = ink
		}
		ui.Icon(lyricsSymbol).Style(style.Width(17), style.Height(17), style.TextColor(col))
	})
	b.OnClick(func() {
		p.host.setLyrics(!on)
	})
}

// lyricsBody is state ①: the player in a 300pt column, a rule, and the
// scrolling lyrics beside it.
func (p *homePage) lyricsBody(w float32, st platform.NowPlayingState) ui.Element {
	right := w - homePlayerCol - 1 - 2*18
	ui.Row().Key("home-with-lyrics").Style(style.Width(w), style.Height(pageBodyH), style.Gap(18)).Children(func() {
		ui.Column().Key("home-left").Style(style.Width(homePlayerCol), style.Height(pageBodyH), style.Justify(style.Center), style.Translate(0, 23)).Children(func() {
			p.player(homePlayerCol, st)
		})
		ui.Box().Key("home-rule").Style(style.Width(1), style.Height(150), style.Background(style.RGBA(255, 255, 255, 0.09)))
		ui.Column().Key("home-lyrics-col").Style(style.Width(right), style.Height(pageBodyH)).Children(func() {
			if !st.HasClock() || len(p.lines) == 0 {
				p.lyricsNote(right, st)
				return
			}
			p.lyricsView(st, right)
		})
	})
	return ui.Box().Style(style.Width(0), style.Height(0))
}

// lyricsNote fills the lyrics column while there are no lines to show: the
// player published no timeline, still looking, nothing found for this track,
// or the service unreachable.
func (p *homePage) lyricsNote(w float32, st platform.NowPlayingState) {
	c := ui.Current()
	l := l10n.Loc()
	text := l.HomeLyricsNone()
	switch {
	case !st.HasClock():
		text = l.HomeLyricsNoClock()
	case p.loading || (!p.fetched && !p.none && !p.failed):
		text = l.HomeLyricsLoading()
	case p.failed:
		text = l.HomeLyricsFailed()
		if netproxy.IsProxyAuthRequired(p.failedErr) {
			// The one failure with a reason worth saying: the proxy wants
			// credentials, and no retry will change that.
			text = l.HomeLyricsProxyAuth()
		}
		// Nothing else animates on this page, so ask for the frame that
		// lets prepare ask again at the end of the pause.
		if delay, ok := p.retryDelay(); ok {
			if wait := time.Until(p.failedAt.Add(delay)); wait > 0 {
				c.After(wait, func() { p.host.InvalidatePanel() })
			}
		}
	}
	ui.Column().Key("home-lyrics-note").Style(style.Width(w), style.Height(pageBodyH), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		panelLabel(nil, text, 13, 500).Style(style.TextColor(ink3))
	})
}

// lyricsView is the scrolling lyric block: the current line bold and
// centred, the others in ink3 fading with distance and toward both edges.
// A change of line scrolls the block smoothly to centre it.
func (p *homePage) lyricsView(st platform.NowPlayingState, w float32) {
	c := ui.Current()
	idx := lyrics.LineAt(p.lines, time.Duration(st.Position(c.Now())*float64(time.Second)))
	if idx < 0 {
		return
	}
	viewH := float32(pageBodyH)
	pad := (viewH - homeLineH) / 2
	if idx != p.shown {
		p.shown = idx
		p.scrollTo = idx
	}
	if p.lscroll == nil {
		p.lscroll = ui.NewScrollState()
	}
	// ScrollTo reads the range the last layout measured; on the first
	// frame of a new track it is still zero, so the request waits for the
	// frame that knows how far the block can move.
	if p.scrollTo >= 0 && p.lscroll.MaxY() > 0 {
		p.lscroll.ScrollTo(0, float32(p.scrollTo)*homeLineH, ui.Smooth)
		p.scrollTo = -1
	}
	if p.scrollTo >= 0 || p.lscroll.Scrolling() {
		c.After(16*time.Millisecond, func() { p.host.InvalidatePanel() })
	}
	ui.ScrollView().Key("home-lyrics").Style(style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(p.lscroll).Children(func() {
		ui.Column().Key("home-lyrics-lines").Style(style.Width(style.Fill)).Children(func() {
			ui.Box().Key("home-lyrics-pad-top").Style(style.Height(pad))
			for i, line := range p.lines {
				ii := i
				ui.Row().Key(i).Style(style.Height(homeLineH), style.Width(w), style.Justify(style.Center), style.Align(style.Center), style.Opacity(func() float32 {
					return homeLineOpacity(ii, idx, p.lscroll.Y(), pad, viewH)
				})).Children(func() {
					if i == idx {
						ui.Text(line.Text).Style(style.SingleLine(true), style.TextAlign(style.Center), style.MaxWidth(w-8), style.Ellipsis("…"), style.FontSize(16), style.FontWeight(700), style.TextColor(ink))
					} else {
						ui.Text(line.Text).Style(style.SingleLine(true), style.TextAlign(style.Center), style.MaxWidth(w-8), style.Ellipsis("…"), style.FontSize(14), style.TextColor(ink3))
					}
				})
			}
			ui.Box().Key("home-lyrics-pad-bottom").Style(style.Height(pad))
		})
	})
}

// homeLineOpacity fades a lyric line by its distance from the current one
// and by how near an edge it sits: 1 in the middle, about 0.2 at an edge.
func homeLineOpacity(i, cur int, scrollY, pad, viewH float32) float32 {
	d := i - cur
	if d < 0 {
		d = -d
	}
	base := float32(1)
	switch d {
	case 0:
		base = 1
	case 1:
		base = 0.62
	case 2:
		base = 0.36
	default:
		base = 0.2
	}
	y := pad + float32(i)*homeLineH - scrollY
	edge := min(1, (y+homeLineH)/44) * min(1, (viewH-y)/44)
	return base * max(0, min(1, edge))
}

// contentKey names everything the home page's visible content depends on:
// the body switches between idle, player and lyrics, and the lyrics and
// status lines change without a page switch. The shell rebuilds only the
// page body when this key changes.
func (p *homePage) contentKey() string {
	if _, drag := p.host.music().SeekDrag(); drag && p.dragKey != "" {
		return p.dragKey
	}
	key := p.liveContentKey()
	if _, drag := p.host.music().SeekDrag(); !drag {
		p.dragKey = key
	}
	return key
}

func (p *homePage) liveContentKey() string {
	a := p.host
	now := ui.Current().Now()
	l := l10n.Loc()
	var b strings.Builder
	st, ok := p.track()
	if !ok {
		b.WriteString("idle|")
		fmt.Fprintf(&b, "%s|", now.Format("2006-01-02 15:04"))
		days, dok := a.CompanionDays(now)
		fmt.Fprintf(&b, "cmp%v:%d:%v:%v|", dok, days, a.CompanionClicked(), a.companionFeature().Sleeping(now))
		fmt.Fprintf(&b, "weekly%v|", a.weekly != nil)
		if a.settings.AgentNotify.Enabled && a.usage != nil {
			running, done := a.usage.AgentSnapshot(now)
			if len(running) > 0 {
				fmt.Fprintf(&b, "ag%v:%s;", running[0].Tool, running[0].Task)
			} else if len(done) > 0 {
				fmt.Fprintf(&b, "ag%v:%s;", done[0].Tool, done[0].Task)
			}
		}
		fmt.Fprintf(&b, "tray%d;", a.homeTrayCount())
		if aw := a.awakeWidget(); aw != nil && aw.Active() {
			fmt.Fprintf(&b, "aw%s;", aw.RemainTextIn(l, now))
		}
		if a.settings.AIUsage.Enabled && a.usage != nil {
			five, week, month, tool, ok := a.usage.LeastWindow()
			win := five
			if win == nil {
				win = week
			}
			if month != nil && (win == nil || month.LeftPct() < win.LeftPct()) {
				win = month
			}
			if ok && win != nil {
				fmt.Fprintf(&b, "q%v:%d;", appusage.ToolName(tool), int(math.Round(win.LeftPct())))
			}
		}
		return b.String()
	}
	pos := st.Position(now)
	fmt.Fprintf(&b, "track|%s|%s|%s|%s|%v|%d|%d|%v|", p.key, st.Title, st.Artist, st.Album, st.Playing, int(st.Duration), int(pos), st.HasClock())
	lyricsOn := a.settings.LyricsOn()
	fmt.Fprintf(&b, "lyrics%v|", lyricsOn)
	if lyricsOn {
		fmt.Fprintf(&b, "l%v:%v:%v:%v:%v:%d:%d:%d:", p.loading, p.fetched, p.none, p.failed, p.failedErr, p.failCount, p.failedAt.UnixNano(), len(p.lines))
		for _, ln := range p.lines {
			fmt.Fprintf(&b, "%d:%s;", ln.At, ln.Text)
		}
		if st.HasClock() && len(p.lines) > 0 {
			idx := lyrics.LineAt(p.lines, time.Duration(pos*float64(time.Second)))
			fmt.Fprintf(&b, "i%d", idx)
		}
	}
	return b.String()
}

// idleBody is the page with nothing playing (design/explore/home-v4.html,
// B): the otter on the left — standing, or asleep after a quiet spell —
// and today's date with a few lines of what is going on beside it.
func (p *homePage) idleBody(w float32) ui.Element {
	c := ui.Current()
	now := c.Now()
	f := p.host.companionFeature()
	pose := appcompanion.PetIdle
	if f.Sleeping(now) {
		pose = appcompanion.PetSleep
	}
	otter := f.Image(pose)
	if otter == nil {
		otter = f.Image(appcompanion.PetIdle)
	}
	ui.Row().Key("home-idle").Style(style.Width(w), style.Height(pageBodyH), style.Align(style.Center), style.Gap(20)).Children(func() {
		if otter != nil {
			ui.Row().Key("home-otter").Style(style.Width(homeOtterW+18), style.Justify(style.Center)).Children(func() {
				ui.Image(otter).Fit(ui.Contain).Key("home-otter-img").Style(style.Width(homeOtterW), style.Height(homeOtterW*640/491))
			})
		}
		ui.Column().Key("home-today").Style(style.Grow(1), style.MinWidth(0), style.Gap(12)).Children(func() {
			ui.Column().Key("home-date").Style(style.Gap(2)).Children(func() {
				ui.Text(func() string { return homeClockText(l10n.TLoc(), c.Now()) }).Style(style.SingleLine(true), style.FontSize(26), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(ink))
				ui.Text(func() string { return l10n.TLoc().HomeDateLine(c.Now()) }).Style(style.SingleLine(true), style.FontSize(13), style.TextColor(ink2))
			})
			p.statusLines(now)
			if p.host.weekly != nil {
				p.host.weekly.HomeEntry()
			}
		})
	})
	c.After(nextMinute(now), func() { p.host.InvalidatePanel() }) // the clock, the otter's pose and the times move on
	return ui.Box().Style(style.Width(0), style.Height(0))
}

// homeClockText is the current time in l's format. Chinese hour cycles
// write the day period against the hour ("下午9:47"); the design keeps the
// space macOS's Clock shows, so the one this page draws adds it.
func homeClockText(l locales.Messages, now time.Time) string {
	s := l.HomeClock(now)
	for _, period := range []string{"凌晨", "早上", "上午", "中午", "下午", "晚上"} {
		if rest, ok := strings.CutPrefix(s, period); ok && rest != "" && rest[0] >= '0' && rest[0] <= '9' {
			return period + " " + rest
		}
	}
	return s
}

// nextMinute is the wait until the wall clock's next whole minute: the
// home clock repaints on the minute's own boundary, not 60s after the
// page appeared.
func nextMinute(now time.Time) time.Duration {
	return now.Truncate(time.Minute).Add(time.Minute).Sub(now)
}

// statusLines are at most three lines under the date: the newest agent
// turn (running or just finished), how much the tray holds, and keep
// awake's remaining time or else the tightest AI quota. A line only
// appears when it has something to say. In a milestone week the support
// line joins them and the last resident line (keep awake or quota) makes
// room for it.
func (p *homePage) statusLines(now time.Time) {
	l := l10n.Loc()
	a := p.host
	line := func(key string, lead func(), text string) {
		ui.Row().Key(key).Style(style.Width(style.Fill), style.Gap(9), style.Align(style.Center)).Children(func() {
			ui.Row().Key("lead").Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center)).Children(lead)
			ui.Text(text).Style(style.SingleLine(true), style.FontSize(12.5), style.TextColor(ink2), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"))
		})
	}
	var rows []func()
	if a.settings.AgentNotify.Enabled && a.usage != nil {
		running, done := a.usage.AgentSnapshot(now)
		var row appusage.AgentRun
		text := ""
		switch {
		case len(running) > 0:
			row = running[0]
			text = l.HomeAgentRunning(row.Tool.Name(), row.Task)
		case len(done) > 0:
			row = done[0]
			text = l.HomeAgentDone(row.Tool.Name(), row.Task)
		}
		if text != "" {
			rows = append(rows, func() {
				line("home-agent", func() {
					logo, tint, mark := appusage.AgentLogo(row.Tool)
					box := mark * 16 / settingsui.RowMark
					ui.Box().Key("mark").Style(style.Width(16), style.Height(16)).Children(func() {
						off := (16 - box) / 2
						ui.Icon(logo).Style(style.Width(box), style.Height(box), style.TextColor(tint), style.Position(style.Absolute), style.Left(off), style.Top(off))
					})
				}, text)
			})
		}
	}
	if n := a.homeTrayCount(); n > 0 {
		rows = append(rows, func() {
			line("home-tray", func() { ui.Icon(trayNavSymbol).Style(style.Width(14), style.Height(14), style.TextColor(ink3)) }, l.HomeTrayCount(n))
		})
	}
	switch {
	case a.awakeWidget() != nil && a.awakeWidget().Active():
		rows = append(rows, func() {
			line("home-awake", func() { ui.Icon(icons.Cup).Style(style.Width(14), style.Height(14), style.TextColor(ink3)) },
				l.AwakeLine(l.AwakeTitle(), a.awakeWidget().RemainTextIn(l, now)))
		})
	case a.settings.AIUsage.Enabled && a.usage != nil:
		five, week, month, tool, ok := a.usage.LeastWindow()
		win := five
		if win == nil {
			win = week
		}
		if month != nil && (win == nil || month.LeftPct() < win.LeftPct()) {
			win = month
		}
		if ok && win != nil {
			pct := int(math.Round(win.LeftPct()))
			rows = append(rows, func() {
				line("home-quota", func() {
					ui.Box().Key("ring").Style(style.Width(13), style.Height(13)).Draw(func(pt *ui.Painter, r ui.Rect) {
						a.usage.DrawWindowRing(pt, r, r.W/2-1.5, 2.5, win, appusage.WindowColor(*win), false, false)
					})
				}, l.HomeQuotaLeft(appusage.ToolName(tool), strconv.Itoa(pct)))
			})
		}
	}
	if row := p.companionRow(now); row != nil {
		if len(rows) >= 3 {
			rows = rows[:2]
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		row()
	}
}

// companionRow is the support line for a milestone's seven days: the days
// so far with a request, or — after the page was opened once — only
// thanks. The whole line opens the page before the first click; after it,
// nothing on it is clickable. The caller draws it as one of the status
// lines; it is nil on every other day.
func (p *homePage) companionRow(now time.Time) func() {
	day, ok := p.host.CompanionDays(now)
	if !ok {
		return nil
	}
	_, show := companion.Milestone(day)
	if !show {
		return nil
	}
	l := l10n.Loc()
	clicked := p.host.CompanionClicked()
	days, second := l.CompanionDays(day), l.CompanionCoffee()
	if clicked {
		second = l.CompanionThanks()
	}
	content := func() {
		ui.Row().Key("row").Style(style.Width(style.Fill), style.Gap(9), style.Align(style.Center)).Children(func() {
			ui.Row().Key("lead").Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(appcompanion.Heart).Style(style.Width(14), style.Height(14), style.TextColor(ink3))
			})
			ui.Row().Key("txt").Style(style.Gap(5), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(days).Style(style.SingleLine(true), style.FontSize(12.5), style.TextColor(ink2), style.NoShrink(true))
				ui.Text("·").Style(style.SingleLine(true), style.FontSize(12.5), style.TextColor(ink3))
				if clicked {
					ui.Text(second).Style(style.SingleLine(true), style.FontSize(12.5), style.TextColor(ink2))
					return
				}
				ui.Text(second).Style(style.SingleLine(true), style.FontSize(12.5), style.FontWeight(600), style.TextColor(ink), style.MinWidth(0), style.Ellipsis("…"))
			})
		})
	}
	if clicked {
		return func() {
			ui.Row().Key("home-companion").Style(style.Width(style.Fill)).Children(content)
		}
	}
	return func() {
		b := ui.ButtonBase().Key("home-companion").Style(style.Width(style.Fill), style.Radius(6), style.Padding(0, 0, 0, 0), style.Hover(style.Background(fill1))).
			Label(days + " · " + second)
		b.Children(content)
		b.OnClick(func() {
			p.host.OpenSupport()
		})
	}
}

// homeTrayCount is how many files and folders the tray holds now.
func (a *rakko) homeTrayCount() int {
	if a.store == nil {
		return 0
	}
	n := 0
	for _, it := range a.store.Items {
		if it.OffTray || it.Missing || it.Kind == store.KindText || a.isLeaving(it) {
			continue
		}
		n++
	}
	return n
}
