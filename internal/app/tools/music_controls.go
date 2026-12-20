package tools

// The player's seek and volume rails, shared by every surface that draws
// them: the home page's player, the tools page's music cards and that card
// pinned to the desktop. One state means the three draw the same knob, and a
// drag begun on one is the drag the others would show; the command still
// goes out once, on release — one seek, one volume write.

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/platform"
)

// Speaker glyphs for the volume row.
var (
	volLoSymbol = symbol(`<path d="M4 10h3l4-3.5v11L7 14H4z"/>`)
	volHiSymbol = symbol(`<path d="M4 10h3l4-3.5v11L7 14H4z"/><path d="M15 9a4.5 4.5 0 0 1 0 6M17.5 6.5a8 8 0 0 1 0 11"/>`)
)

// MusicSeams are the output device's reads and writes; a headless test
// replaces them so no test ever changes the machine's volume.
type MusicSeams struct {
	Level func() (float32, bool)
	Set   func(float32) error
}

func (s MusicSeams) withDefaults() MusicSeams {
	if s.Level == nil {
		s.Level = platform.OutputVolume
	}
	if s.Set == nil {
		s.Set = platform.SetOutputVolume
	}
	return s
}

// volumePoll is how often a drawn rail re-reads the output device: the
// monitor tick's pace, not every frame, so switching the system output while
// the panel is open reaches the bar without a read per repaint.
const volumePoll = 500 * time.Millisecond

// railDrag is one rail's pointer state. While a drag is on, frac is the
// value under the pointer: the knob follows it without the track moving
// under it, and the release commits it once. rev publishes every pointer
// state change so mounted rails and clock labels follow in place without
// remounting the node that captured the press.
type railDrag struct {
	drag bool
	frac float32
	rev  *ui.Signal[int]
}

func (d *railDrag) ensureRev() *ui.Signal[int] {
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
	return d.rev
}

func (d *railDrag) revision() int { return d.ensureRev().Get() }

func (d *railDrag) changed() {
	s := d.ensureRev()
	s.Set(s.Peek() + 1)
}

func clampRailFrac(f float32) float32 {
	if f < 0 || f != f {
		return 0
	}
	return min(max(f, 0), 1)
}

// shown is the value the rail draws: the drag's own while one is on, the
// track's otherwise.
func (d *railDrag) shown(idle float32) float32 {
	if d.drag {
		return clampRailFrac(d.frac)
	}
	return clampRailFrac(idle)
}

// volumeState is the output device's last read and whether it accepts
// writes: a device that refuses greys the row and says why.
type volumeState struct {
	loaded bool
	ok     bool
	v      float32
	at     time.Time
}

// Music is the player pointer state: both rails and the output volume they
// read and write.
type Music struct {
	host  Host
	np    *NowPlaying
	seams MusicSeams

	seek railDrag
	vol  railDrag
	out  volumeState
}

// NewMusic wires the player's rails.
func NewMusic(host Host, np *NowPlaying, seams MusicSeams) *Music {
	m := &Music{host: host, np: np, seams: seams.withDefaults()}
	m.seek.ensureRev()
	m.vol.ensureRev()
	return m
}

// SeekDrag reports a drag begun on the seek rail; its fraction is the value
// the knob shows.
func (m *Music) SeekDrag() (frac float32, drag bool) {
	if m == nil {
		return 0, false
	}
	return clampRailFrac(m.seek.frac), m.seek.drag
}

// SeekSeconds returns the clock position shown by the bound seek labels.
// A drag owns the value and renders its clamped fraction of dur; otherwise
// the live track position stays in its original float64 seconds (or the
// caller's fallback), so a float32 fraction round trip cannot lose a whole
// rounded second, and a release or cancel immediately reads the state the
// command left instead of a stale build-time position.
func (m *Music) SeekSeconds(now time.Time, fallbackPos, dur float64) float64 {
	if m == nil {
		return max(fallbackPos, 0)
	}
	_ = m.seek.revision()
	if m.seek.drag {
		return float64(clampRailFrac(m.seek.frac)) * dur
	}
	if m.np != nil {
		if st, ok := m.np.Track(); ok && st.Duration > 0 {
			pos := max(st.Position(now), 0)
			if dur > 0 {
				pos = min(pos, dur)
			}
			return pos
		}
	}
	return max(fallbackPos, 0)
}

// ResetOutput forgets the last volume reading: the output device may have
// changed while the panel was closed.
func (m *Music) ResetOutput() {
	if m == nil {
		return
	}
	m.out.loaded = false
}

// rail draws one draggable bar: a trackH-thick rail the full width of the
// element, a 10pt knob while the pointer is on it or dragging, and height as
// the hit area. enabled false draws the bar but takes no pointer, so a
// disabled rail never starts a drag. commit runs once, on release, with the
// fraction the pointer let go at.
func rail(key, label string, frac float32, height, trackH float32, fill style.Color, enabled bool, d *railDrag, commit func(float32)) ui.Element {
	return railWithIdle(key, label, func() float32 { return frac }, height, trackH, fill, enabled, d, commit)
}

// railWithIdle is rail with a live idle fraction: the draw reads it each
// paint, so a finished drag shows the value the commit recorded without
// remounting the rail. Pointer moves only publish the drag revision; the
// captured node repaints in place and never sends a command until release.
func railWithIdle(key, label string, idle func() float32, height, trackH float32, fill style.Color, enabled bool, d *railDrag, commit func(float32)) ui.Element {
	rev := d.ensureRev()
	bar := ui.Row().Key(key).Style(style.Height(height)).Label(label)
	if enabled {
		bar.OnPointer(func(ev ui.PointerEvent) {
			w := bar.Bounds().W
			if w <= 0 {
				return
			}
			f := clampRailFrac(ev.X / w)
			switch ev.Kind {
			case ui.PointerPress:
				d.drag, d.frac = true, f
				d.changed()
			case ui.PointerMove:
				if d.drag && d.frac != f {
					d.frac = f
					d.changed()
				}
			case ui.PointerCancel:
				if d.drag {
					d.drag = false
					d.changed()
				}
			case ui.PointerRelease:
				if d.drag {
					d.drag = false
					d.frac = f
					commit(f)
					d.changed()
				}
			}
		})
	}
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		frac := d.shown(idle())
		y := r.Y + (r.H-trackH)/2
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: trackH}, fill3, trackH/2)
		if frac > 0 {
			pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * frac, H: trackH}, fill, trackH/2)
		}
		if d.drag {
			pt.Fill(ui.Rect{X: r.X + r.W*frac - 5, Y: r.Y + r.H/2 - 5, W: 10, H: 10}, ink, 5)
		}
	})
	ui.Effect(func() {
		_ = rev.Get()
		bar.Repaint()
	})
	return bar
}

// SeekRail is the draggable timeline: a release seeks the loaded track once.
// dur <= 0 draws an inert rail (a stream without a duration).
func (m *Music) SeekRail(key string, frac float32, dur float64, height, trackH float32) ui.Element {
	c := ui.Current()
	idleFallback := frac
	return railWithIdle(key, l10n.Loc().PlaybackPosition(), func() float32 {
		if m != nil && m.np != nil {
			if st, ok := m.np.Track(); ok && st.Duration > 0 {
				now := time.Now()
				if c != nil {
					now = c.Now()
				}
				pos := min(max(st.Position(now), 0), st.Duration)
				return float32(pos / st.Duration)
			}
		}
		return idleFallback
	}, height, trackH, progress, dur > 0, &m.seek, func(f float32) {
		if m.np != nil && dur > 0 {
			m.np.SeekTo(float64(f) * dur)
		}
	})
}

// VolumeRail is the draggable output volume: a release writes the system
// volume once.
func (m *Music) VolumeRail(key string, frac float32, enabled bool, height float32) ui.Element {
	c := ui.Current()
	idleFallback := frac
	return railWithIdle(key, l10n.Loc().MusicVolume(), func() float32 {
		if m != nil && m.out.loaded {
			return m.out.v
		}
		return idleFallback
	}, height, 3, style.RGBA(255, 255, 255, 0.75), enabled, &m.vol, func(f float32) {
		m.writeVolume(f, c.Now())
	})
}

// VolumeRow is the speaker pair and the volume rail; the row greys out and
// says why on a device with no settable volume. icon is the speaker glyph's
// size and gap the space around it.
func (m *Music) VolumeRow(key string, icon, gap float32) {
	// The row is the only place that knows about the output device, so
	// whenever a volume bar is actually rendered (main panel or a desktop
	// pinned card) it asks for the next frame at the poll's pace: a paused
	// player surface then still notices an external volume or device change.
	c := ui.Current()
	var cancel func()
	var poll func()
	poll = func() {
		m.outputVolume(c.Now())
		if m.host != nil && !m.vol.drag {
			m.host.InvalidatePanel()
		}
		cancel = c.After(volumePoll, poll)
	}
	cancel = c.After(volumePoll, poll)
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	v, ok := m.outputVolume(c.Now())
	row := ui.Row().Key(key).Style(style.Align(style.Center), style.Gap(gap), style.Width(style.Fill))
	if !ok {
		row.Style(ui.LiveOpacity(float32(0.4))).Tooltip(l10n.Loc().MusicVolumeUnsupported())
	}
	row.Children(func() {
		ui.Icon(volLoSymbol).Style(style.Width(icon), style.Height(icon), style.TextColor(ink3))
		m.VolumeRail(key+"-bar", v, ok, 14).Style(style.Grow(1), style.MinWidth(0))
		ui.Icon(volHiSymbol).Style(style.Width(icon), style.Height(icon), style.TextColor(ink3))
	})
}

// outputVolume reads the system volume: once, then on volumePoll's pace. A
// drag owns the shown value, so a poll never moves the knob under the
// pointer.
func (m *Music) outputVolume(now time.Time) (float32, bool) {
	s := &m.out
	if m.vol.drag {
		return s.v, s.ok
	}
	if s.loaded && now.Sub(s.at) < volumePoll {
		return s.v, s.ok
	}
	s.at = now
	if v, ok := m.seams.Level(); ok {
		s.v, s.ok = v, true
	} else {
		s.ok = false
	}
	s.loaded = true
	return s.v, s.ok
}

// writeVolume writes the chosen volume; a device that refuses greys the row
// and says why.
func (m *Music) writeVolume(v float32, now time.Time) {
	s := &m.out
	if err := m.seams.Set(v); err != nil {
		s.ok, s.at, s.loaded = false, now, true
		m.host.ToastInfo(m.host.Loc().MusicVolumeUnsupported(), now.Add(2*time.Second))
		return
	}
	s.v, s.ok, s.at, s.loaded = v, true, now, true
}

// ClockLabelW is the width of a time label of size pt needs, rounded up with a
// point of slack: the row spends exactly this much on the label.
func ClockLabelW(s string, size float32) float32 {
	l := ui.ShapeText(s, style.Of(style.FontSize(size), style.FontWeight(500)), 0)
	return float32(math.Ceil(float64(l.Width))) + 1
}

// ClockTextW is ClockLabelW with tabular digits, matching the tnum style
// used by the seek clock labels so the rail width does not shift when the
// displayed time changes under a held pointer.
func ClockTextW(s string, size float32) float32 {
	l := ui.ShapeText(s, style.Of(style.FontSize(size), style.FontWeight(500), style.FontFeatures("tnum")), 0)
	return float32(math.Ceil(float64(l.Width))) + 1
}
