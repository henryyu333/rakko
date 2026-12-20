package companion

// The companion feature: the desktop otter's window and state machine, the
// brand artwork and the support line. The shell owns the settings write
// path, the pin geometry the otter shares with desktop cards, the tray's
// receive path and the windows around it.

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
)

// Feature is the companion feature for one shell.
type Feature struct {
	host  Host
	seams Seams

	pet          *petWindow
	petReturning bool
	lastAct      time.Time
	happyUntil   time.Time

	// The artwork decoded for this shell: one picture per pose stem, the
	// misses remembered so a pose the build does not ship costs one failed
	// stat per prefix, not one per frame.
	otterMu     sync.Mutex
	otterCache  map[string]*ui.Bitmap
	otterMisses map[string]bool
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	return &Feature{
		host:        host,
		seams:       seams.withDefaults(),
		otterCache:  map[string]*ui.Bitmap{},
		otterMisses: map[string]bool{},
	}
}

// Start opens the otter's window on its home display, at its remembered
// spot, or the first time at the default one.
func (f *Feature) Start() { f.petStart() }

// Close takes the window down; the placement stays in settings.
func (f *Feature) Close() { f.closePet() }

// Hide is 收进刘海: the otter leaves and the choice is remembered.
func (f *Feature) Hide() { f.hidePet() }

// SetShown is 显示海獭 from Settings or the tray menu.
func (f *Feature) SetShown(on bool) { f.setPetShown(on) }

// Toggle is the 放出 / 收回海獭 shortcut.
func (f *Feature) Toggle() { f.togglePet() }

// SetSize saves 小 / 中 / 大 and reshapes the window around the feet.
func (f *Feature) SetSize(size settings.PetSize) { f.setPetSize(size) }

// DisplaysChanged re-homes an otter whose display went away.
func (f *Feature) DisplaysChanged() { f.petDisplaysChanged() }

// Tick drives the otter from the monitor pass.
func (f *Feature) Tick(now time.Time, p mygo.Point, down bool) { f.petTick(now, p, down) }

// Release settles a moved otter at p.
func (f *Feature) Release(p mygo.Point) { f.petRelease(p) }

// Receive is a drop on the otter itself.
func (f *Feature) Receive(data transfer.Data) { f.petReceive(data) }

// Visible reports a standing otter.
func (f *Feature) Visible() bool { return f.pet != nil }

// Returning reports the carried otter over the shell's put-back zone.
func (f *Feature) Returning() bool { return f.petReturning }

// Pressing reports a press session: the monitor keeps its cadence while
// the otter follows the pointer.
func (f *Feature) Pressing() bool {
	return f.pet != nil && (f.pet.pressed || f.pet.moving || !f.pet.slideAt.IsZero())
}

// PinnedFrame is the otter's logical box, the frame union reads.
func (f *Feature) PinnedFrame() (mygo.Rectangle, bool) {
	if f.pet == nil {
		return mygo.Rectangle{}, false
	}
	return f.pet.frame, true
}

// LastActivity is when the user last touched the otter; the home line's
// sleepy pose and the monitor's next deadline read it.
func (f *Feature) LastActivity() time.Time { return f.lastAct }

// Sleeping reports the otter asleep after a long quiet spell.
func (f *Feature) Sleeping(now time.Time) bool {
	return !f.lastAct.IsZero() && now.Sub(f.lastAct) > otterSleepyAfter
}

// Pose is the picture for the moment.
func (f *Feature) Pose(now time.Time, hover bool) string { return f.petPoseFor(now, hover) }

// HappyUntil is the cheerful deadline, zero when none.
func (f *Feature) HappyUntil() time.Time { return f.happyUntil }

// NextTick is the next moment the otter's pose changes on its own: the end
// of good news, or the sleepy turn after a quiet spell. Zero when the otter
// is not standing or nothing is due.
func (f *Feature) NextTick(now time.Time) time.Time {
	if f.pet == nil {
		return time.Time{}
	}
	var next time.Time
	add := func(at time.Time) {
		if !at.After(now) {
			return
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	add(f.happyUntil)
	if !f.lastAct.IsZero() {
		add(f.lastAct.Add(otterSleepyAfter))
	}
	return next
}

// SetHappyUntilForTest arms the cheerful pose; nothing in production sets
// it yet, but the pose priority is part of the rendered surface.
func (f *Feature) SetHappyUntilForTest(t time.Time) { f.happyUntil = t }

// PetWindowForTest exposes the otter's window and state for the shell's
// native smoke tests.
func (f *Feature) PetWindowForTest() *mygo.Window {
	if f.pet == nil {
		return nil
	}
	return f.pet.win
}

// Touch records use of the app, keeping the otter awake.
func (f *Feature) Touch() { f.lastAct = f.seams.Now() }

// Wake re-reads the calendar after a suspend, so the companionship count
// does not stop growing while the laptop was shut.
func (f *Feature) Wake() {
	if s := f.host.CompanionStore(); s != nil {
		s.Wake()
	}
}

// SetLastActivityForTest sets the last-touch time the sleepy pose reads.
func (f *Feature) SetLastActivityForTest(t time.Time) { f.lastAct = t }

// SetReturningForTest raises the put-back pill without a drag.
func (f *Feature) SetReturningForTest(on bool) { f.petReturning = on }

// SetPressingForTest puts the otter in a press session for the monitor's
// condition tests.
func (f *Feature) SetPressingForTest(on bool) {
	if f.pet == nil {
		f.pet = &petWindow{owner: f}
	}
	f.pet.pressed = on
}

// PetSizeForTest is the window box for a size choice.
func (f *Feature) PetSizeForTest(size settings.PetSize) (w, h int) {
	return f.petBox(petPictureH(size))
}

// DefaultSpotForTest is where a display that never held the otter puts it.
func DefaultSpotForTest(area mygo.Rectangle, w, h int) mygo.Rectangle {
	return petDefaultSpot(area, w, h)
}

// SetPetPlacementForTest places the otter's window from a smoke fixture.
func (f *Feature) SetPetPlacementForTest(display int64, frame mygo.Rectangle) {
	if f.pet == nil {
		return
	}
	f.pet.display = display
	f.pet.frame = frame
	f.pet.slideAt = time.Time{}
	f.pet.applyFrame()
}

// PressPetForTest arms a press at window-local px,py.
func (f *Feature) PressPetForTest(px, py float64) {
	if f.pet != nil {
		f.pet.pressAt(px, py)
	}
}

// LockPetMoveForTest turns the press into a window move.
func (f *Feature) LockPetMoveForTest(dx, dy int) {
	if f.pet != nil {
		f.pet.lockMove(dx, dy)
	}
}

// PetDrawnForTest is the pose on screen last.
func (f *Feature) PetDrawnForTest() string {
	if f.pet == nil {
		return ""
	}
	return f.pet.drawn
}

// PetFrameForTest is the otter's logical box.
func (f *Feature) PetFrameForTest() (display int64, frame mygo.Rectangle, ok bool) {
	if f.pet == nil {
		return 0, mygo.Rectangle{}, false
	}
	return f.pet.display, f.pet.frame, true
}

// ViewForTest is the otter's window content for a headless tester.
func (f *Feature) ViewForTest(c *ui.Context) {
	if f.pet != nil {
		f.pet.view(c)
	}
}

// PressStateForTest is the press session's flags.
func (f *Feature) PressStateForTest() (pressed, moving bool) {
	if f.pet == nil {
		return false, false
	}
	return f.pet.pressed, f.pet.moving
}

// AtRestForTest reports no slide in flight.
func (f *Feature) AtRestForTest() bool { return f.pet == nil || f.pet.slideAt.IsZero() }

// AdvanceForTest steps a slide in flight.
func (f *Feature) AdvanceForTest(now time.Time) { f.petAdvance(now) }

// SetPressFlagsForTest edits the press session's flags.
func (f *Feature) SetPressFlagsForTest(pressed, moving bool) {
	if f.pet != nil {
		f.pet.pressed, f.pet.moving = pressed, moving
	}
}

// AreaForTest is the work area a display gives the otter.
func (f *Feature) AreaForTest(display int64) mygo.Rectangle { return f.petArea(display) }

// RepaintForTest repaints the otter's window.
func (f *Feature) RepaintForTest() {
	if f.pet != nil {
		f.pet.invalidate()
	}
}

// ReturnTarget reports whether a carried otter's frame counts as put back
// into the shell.
func (f *Feature) ReturnTarget(frame mygo.Rectangle) bool { return petReturnTarget(f, frame) }
