package appswitch

// The app switcher: the wings that grow from the notch's flanks, the
// running-app snapshot, the global key hold and the 更多 / 编辑常用应用
// panes. The shell owns the panel, the frame and the pointer gate; this
// feature owns everything the mode shows and does.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/internal/settings"
)

// Feature is the app switcher for one shell.
type Feature struct {
	host  Host
	seams Seams
	apps  appSwitcher
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	return &Feature{host: host, seams: seams.withDefaults()}
}

// On reports whether the wings own the closed shell right now.
func (f *Feature) On() bool { return f.apps.on }

// More reports whether the 更多 pane is up.
func (f *Feature) More() bool { return f.apps.more }

// Manage reports whether the 编辑常用应用 pane is up.
func (f *Feature) Manage() bool { return f.apps.manage }

// Open expands the wings, or folds them when they are already open.
func (f *Feature) Open() { f.openAppSwitch() }

// End folds the wings and gives the held keys back.
func (f *Feature) End() { f.endAppSwitch() }

// Escape backs out one layer: the manage pane, then 更多, then the wings.
// The shell's Escape routing calls it while the mode owns the closed shell.
func (f *Feature) Escape() {
	if !f.apps.on {
		return
	}
	switch {
	case f.apps.manage:
		f.apps.manage = false
	case f.apps.more:
		f.apps.more = false
	default:
		f.endAppSwitch()
	}
	f.host.InvalidatePanel()
}

// Draw paints the wings inside the peek shell; shellW/shellH are the drawn
// shell this frame and k the peek reveal.
func (f *Feature) Draw(c *ui.Context, shellW, shellH, k float32) { f.appsView(c, shellW, shellH, k) }

// Popover paints the 更多 / 编辑常用应用 pane hung under the shell.
func (f *Feature) Popover(c *ui.Context, shellH float32) { f.appsPopView(c, shellH) }

// Size is the wings' peek shape.
func (f *Feature) Size() (w, h float32) { return f.appsSize() }

// DrawOffset is the drawn shell's offset from the anchor axis while the
// wings are the peek content.
func (f *Feature) DrawOffset() float32 { return f.appsDrawOff() }

// PopSpot is the popover's box on screen.
func (f *Feature) PopSpot(shellH float32) mygo.Rectangle { return f.appsPopSpot(shellH) }

// OverPop reports whether p is inside the popover.
func (f *Feature) OverPop(p mygo.Point) bool { return f.overAppsPop(p) }

// SettingsChanged marks the rows and the manage list stale after the shell
// saved a new settings copy.
func (f *Feature) SettingsChanged() {
	f.apps.rowsDirty = true
	f.apps.manageDirty = true
}

// PopRect is the open pane's screen box, the outside-press test's record.
func (f *Feature) PopRect() mygo.Rectangle { return f.apps.popRect }

// InstalledLoading reports an installed-apps scan in flight.
func (f *Feature) InstalledLoading() bool { return f.apps.installedLoad }

// Fixture is one whole wings state a shell render test needs: the mode
// flags, the selection, the app world and the installed catalogue.
type Fixture struct {
	On        bool
	More      bool
	Manage    bool
	Sel       int
	Running   []platform.RunningApp
	Paths     map[string]string
	Names     map[string]string
	Pinned    []string
	Installed []mygo.InstalledApp
}

// SetFixtureForTest fills the feature from a fixture: the app world becomes
// the seams, the pinned list the running settings copy, and every derived
// row is rebuilt. The shell's gallery, locale and native-shot tests draw
// real wings from it without querying the system.
func (f *Feature) SetFixtureForTest(x Fixture) {
	f.seams.RunningApps = func() []platform.RunningApp { return x.Running }
	f.seams.AppPath = func(id string) string { return x.Paths[id] }
	f.seams.AppName = func(id string) string { return x.Names[id] }
	if x.Pinned != nil {
		f.host.UpdateSettings(func(s *settings.Settings) {
			cp := make([]string, len(x.Pinned))
			copy(cp, x.Pinned)
			s.PinnedApps = &cp
		})
	}
	f.apps.list = f.appSnapshot()
	f.apps.sel = x.Sel
	f.apps.installed = x.Installed
	f.apps.on, f.apps.more, f.apps.manage = x.On, x.More, x.Manage
	f.apps.shownSlots = [2]int{-1, -1}
	f.refreshAppsDerived()
	f.apps.manageDirty = true
}

// Refresh rebuilds the snapshot after the shell changed the running
// settings copy outside UpdateSettings (a fixture load, a smoke reset).
func (f *Feature) Refresh() { f.refreshAppList() }

// SetStateForTest sets the mode flags a shell render fixture needs without
// touching the app world or the held keys.
func (f *Feature) SetStateForTest(on, more, manage bool, sel int) {
	f.apps.on, f.apps.more, f.apps.manage = on, more, manage
	f.apps.sel = sel
}

// Geometry is the wings' placement for the current display: how many seats
// each wing draws, their widths, and the drawn shell's centre offset.
type Geometry struct {
	LeftSeats, RightSeats int
	LeftWidth, RightWidth float32
	Offset                float32
}

// Geometry resolves the wings' placement.
func (f *Feature) Geometry() Geometry {
	g := f.appGeom()
	return Geometry{
		LeftSeats: g.ls, RightSeats: g.rs,
		LeftWidth: g.sideL, RightWidth: g.sideR, Offset: g.off,
	}
}

// Slots is how many button seats each wing draws.
func (f *Feature) Slots() (left, right int) {
	g := f.appGeom()
	return g.ls, g.rs
}

// MoreIDs is the 更多 pane's bundle ids, in order.
func (f *Feature) MoreIDs() []string {
	rows := f.moreRows()
	out := make([]string, len(rows))
	for i, e := range rows {
		out[i] = e.bundleID
	}
	return out
}

// HeldKeys is the global keys the mode holds right now.
func (f *Feature) HeldKeys() []string {
	out := make([]string, 0, len(f.apps.keys))
	for k := range f.apps.keys {
		out = append(out, k)
	}
	return out
}

// PinnedIDs is the pinned prefix of the snapshot.
func (f *Feature) PinnedIDs() []string {
	pinned, _ := f.appsSplit()
	out := make([]string, len(pinned))
	for i, e := range pinned {
		out[i] = e.bundleID
	}
	return out
}

// EffectivePinnedIDs is the pinned list the wings draw: the saved list, or
// the installed defaults when the user never edited it.
func (f *Feature) EffectivePinnedIDs() []string { return f.effectivePinnedIDs() }

// MoreNames is the 更多 pane's display names, in order.
func (f *Feature) MoreNames() []string {
	rows := f.moreRows()
	out := make([]string, len(rows))
	for i, e := range rows {
		out[i] = e.name
	}
	return out
}

// Key routes a global selection key while the mode is open; the shell's
// key callbacks and its native tests both come through here.
func (f *Feature) Key(key string) { f.appsKey(key) }
