package tools

// The player's seek and volume rails, shared by every surface that draws
// them: the home page's player, the tools page's music cards and that card
// pinned to the desktop. One state means the three draw the same knob, and a
// drag begun on one is the drag the others would show; the command still
// goes out once, on release — one seek, one volume write.

import (
	"math"
	"time"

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
// under it, and the release commits it once.
type railDrag struct {
	drag bool
	frac float32
}

// shown is the value the rail draws: the drag's own while one is on, the
// track's otherwise.
func (d *railDrag) shown(idle float32) float32 {
	if d.drag {
		return d.frac
	}
	return idle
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
	return &Music{host: host, np: np, seams: seams.withDefaults()}
}

// SeekDrag reports a drag begun on the seek rail; its fraction is the value
// the knob shows.
func (m *Music) SeekDrag() (frac float32, drag bool) {
	if m == nil {
		return 0, false
	}
	return m.seek.frac, m.seek.drag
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
func rail(c *ui.Context, key, label string, frac float32, height, trackH float32, fill ui.Color, enabled bool, d *railDrag, commit func(float32)) ui.Element {
	if frac < 0 || frac != frac {
		frac = 0
	}
	frac = min(max(frac, 0), 1)
	bar := ui.Row(c.Key(key)).Height(height).Label(label)
	bar.PointerPosition()
	// Bounds is the box the last frame laid out, the one the user is
	// pressing: reading it here, in the build, keeps the handler off the
	// element it would leave behind for the next pass.
	w := bar.Bounds().W
	if enabled {
		bar.HandleInput(func(ev ui.InputEvent) bool {
			if w <= 0 {
				return false
			}
			f := min(max(ev.X/w, 0), 1)
			switch ev.Kind {
			case ui.InputPointerDown:
				d.drag, d.frac = true, f
				return true
			case ui.InputPointerMove:
				if d.drag {
					d.frac = f
				}
				return true
			case ui.InputPointerUp:
				if d.drag {
					d.drag = false
					// A canceled release (the system took the press) is
					// not a choice: the knob drops back to the track's
					// value and nothing is committed.
					if !ev.Canceled {
						d.frac = f
						commit(f)
					}
				}
				return true
			}
			return false
		})
	}
	active := d.drag || bar.Hovered()
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		y := r.Y + (r.H-trackH)/2
		pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: trackH}, fill3, trackH/2)
		if frac > 0 {
			pt.Fill(ui.Rect{X: r.X, Y: y, W: r.W * frac, H: trackH}, fill, trackH/2)
		}
		if active {
			pt.Fill(ui.Rect{X: r.X + r.W*frac - 5, Y: r.Y + r.H/2 - 5, W: 10, H: 10}, ink, 5)
		}
	})
	return bar
}

// SeekRail is the draggable timeline: a release seeks the loaded track once.
// dur <= 0 draws an inert rail (a stream without a duration).
func (m *Music) SeekRail(c *ui.Context, key string, frac float32, dur float64, height, trackH float32) ui.Element {
	return rail(c, key, l10n.Loc(c).PlaybackPosition(), frac, height, trackH, progress, dur > 0, &m.seek, func(f float32) {
		if m.np != nil && dur > 0 {
			m.np.SeekTo(float64(f) * dur)
		}
	})
}

// VolumeRail is the draggable output volume: a release writes the system
// volume once.
func (m *Music) VolumeRail(c *ui.Context, key string, frac float32, enabled bool, height float32) ui.Element {
	return rail(c, key, l10n.Loc(c).MusicVolume(), frac, height, 3, ui.RGBA(255, 255, 255, 0.75), enabled, &m.vol, func(f float32) {
		m.writeVolume(f, c.Now())
	})
}

// VolumeRow is the speaker pair and the volume rail; the row greys out and
// says why on a device with no settable volume. icon is the speaker glyph's
// size and gap the space around it.
func (m *Music) VolumeRow(c *ui.Context, key string, icon, gap float32) {
	// The row is the only place that knows about the output device, so
	// whenever a volume bar is actually rendered (main panel or a desktop
	// pinned card) it asks for the next frame at the poll's pace: a paused
	// player surface then still notices an external volume or device change.
	c.After(volumePoll)
	v, ok := m.outputVolume(c.Now())
	row := ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(gap).FillWidth()
	if !ok {
		row.Opacity(0.4).Tooltip(l10n.Loc(c).MusicVolumeUnsupported())
	}
	row.Children(func() {
		ui.Icon(c, volLoSymbol).Size(icon, icon).TextColor(ink3)
		m.VolumeRail(c, key+"-bar", m.vol.shown(v), ok, 14).Grow(1).MinWidth(0)
		ui.Icon(c, volHiSymbol).Size(icon, icon).TextColor(ink3)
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

// ClockLabelW is the width a time label of size pt needs, rounded up with a
// point of slack: the row spends exactly this much on the label.
func ClockLabelW(c *ui.Context, s string, size float32) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: 500})
	return float32(math.Ceil(float64(w))) + 1
}
