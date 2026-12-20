package tools

// The tool widgets behind the 工具 page's cards and the notch's live
// activities: the clock, keep-awake, the player, system monitoring, browser
// downloads, the weekly report and retention. One package because they share
// the card skeleton, the closed-notch wing geometry and one shell host; the
// page itself stays in the shell until its own batch.

import "rakko/internal/platform"

// Feature is the set of tool widgets for one shell.
type Feature struct {
	host  Host
	seams Seams
	cards Cards

	clock     *Clock
	awake     *Awake
	music     *Music
	player    *NowPlaying
	audio     *Audio
	power     *Power
	sysmon    *SysMon
	downloads *Downloads
	retention *Retention
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	return NewWithWidgets(host, seams, Widgets{})
}

// Widgets are the widgets a shell may supply ready-made. A nil entry is
// built from the seams; the shell's headless fixtures place a widget in a
// known state this way instead of mutating one after construction.
type Widgets struct {
	Clock     *Clock
	Awake     *Awake
	Player    *NowPlaying
	Downloads *Downloads
	SysMon    *SysMon
}

// NewWithWidgets is NewWithSeams with the named widgets used instead of
// building them. The other widgets are still built from the seams.
func NewWithWidgets(host Host, seams Seams, w Widgets) *Feature {
	f := &Feature{host: host, seams: seams.withDefaults()}
	f.clock = w.Clock
	if f.clock == nil {
		f.clock = NewClock(host, f.seams.Clock)
	}
	f.awake = w.Awake
	if f.awake == nil {
		f.awake = NewAwake(host, &f.cards, f.seams.Awake)
	}
	f.music = NewMusic(host, nil, f.seams.Music)
	f.player = w.Player
	if f.player == nil {
		f.player = NewNowPlaying(host, f.music, &f.cards, f.seams.NowPlaying)
	} else {
		f.player.music = f.music
	}
	f.music.np = f.player
	f.audio = NewAudio(host, f.seams.Audio)
	f.power = NewPower(host, f.seams.Power)
	f.sysmon = w.SysMon
	if f.sysmon == nil {
		f.sysmon = NewSysMon(host, f.seams.SysMon)
	}
	f.downloads = w.Downloads
	if f.downloads == nil {
		f.downloads = NewDownloads(host, f.seams.Downloads)
	}
	f.retention = NewRetention(host)
	return f
}

// Clock is the countdown and stopwatch.
func (f *Feature) Clock() *Clock { return f.clock }

// Awake is the keep-awake hold.
func (f *Feature) Awake() *Awake { return f.awake }

// Music is the player's seek and volume state.
func (f *Feature) Music() *Music { return f.music }

// Player is the now-playing source.
func (f *Feature) Player() *NowPlaying { return f.player }

// Audio posts the headphone notices.
func (f *Feature) Audio() *Audio { return f.audio }

// Power posts the battery notices.
func (f *Feature) Power() *Power { return f.power }

// SysMon is the system monitor.
func (f *Feature) SysMon() *SysMon { return f.sysmon }

// Downloads watches the browser download folder.
func (f *Feature) Downloads() *Downloads { return f.downloads }

// Retention schedules the store cleanup.
func (f *Feature) Retention() *Retention { return f.retention }

// Cards is the shared card skeleton and its hero roll state.
func (f *Feature) Cards() *Cards { return &f.cards }

// Seams are the OS calls the widgets make. New fills them with the real
// implementations; a headless test replaces the ones it must fake.
type Seams struct {
	Clock      ClockSeams
	Awake      AwakeSeams
	Music      MusicSeams
	NowPlaying NowPlayingSeams
	Audio      AudioSeams
	Power      PowerSeams
	SysMon     SysMonSeams
	Downloads  DownloadsSeams
}

// DefaultSeams is the real OS seam set.
func DefaultSeams() Seams {
	return Seams{Clock: ClockSeams{
		Now:       nil,
		PlaySound: func() { platform.PlayAlertSound() },
		StopSound: func() { platform.StopAlertSound() },
	}}
}

// withDefaults fills every seam group the caller left zero.
func (s Seams) withDefaults() Seams {
	s.Clock = s.Clock.withDefaults()
	s.Awake = s.Awake.withDefaults()
	s.Music = s.Music.withDefaults()
	s.NowPlaying = s.NowPlaying.withDefaults()
	s.Audio = s.Audio.withDefaults()
	s.Power = s.Power.withDefaults()
	s.SysMon = s.SysMon.withDefaults()
	s.Downloads = s.Downloads.withDefaults()
	return s
}
