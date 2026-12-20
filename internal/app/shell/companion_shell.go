package shell

// The companion feature's shell-side glue: the lazily created otter and
// support line, its seams, and the pin/panel facts its Host contract reads.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	appcompanion "rakko/internal/app/companion"
	apptray "rakko/internal/app/tray"
	"rakko/internal/companion"
)

// companionFeature is the desktop otter and the support line, created on
// first use.
func (a *rakko) companionFeature() *appcompanion.Feature {
	if a.petF == nil {
		seams := a.seam().CompanionSeams()
		seams.OpenExternal = a.seam().OpenExternal
		a.petF = appcompanion.NewWithSeams(a, seams)
	}
	return a.petF
}

// petReturningNow is the carried otter's put-back answer without creating
// the feature on a cold path.
func (a *rakko) petReturningNow() bool {
	return a.petF != nil && a.petF.Returning()
}

// The companion Host contract, as the shell implements it.

// CompanionStore is the loaded companionship record.
func (a *rakko) CompanionStore() *companion.Store { return a.companion }

// OnboardingPending is true while the first-launch guide is owed.
func (a *rakko) OnboardingPending() bool { return a.prefsFeature().OnboardingPending() }

// OpenSettings shows the Settings window.
func (a *rakko) OpenSettings() { a.prefsFeature().OpenSettings() }

// Displays is the display list the desktop cards measure against.
func (a *rakko) Displays() []mygo.Display { return a.pinDisplays() }

// DisplayKey is a display's stable settings key.
func (a *rakko) DisplayKey(display int64) string { return pinDisplayID(display) }

// PinArea is a display's work area for desktop cards and the otter.
func (a *rakko) PinArea(display int64) mygo.Rectangle {
	return pinArea(display, a.pinDisplays())
}

// PinReturnZone reports a carried thing put back into the shell.
func (a *rakko) PinReturnZone(frame mygo.Rectangle, p mygo.Point) bool {
	return a.pinReturnZone(frame, p)
}

// PinTouches reports two boxes overlapping with the pin tolerance.
func (a *rakko) PinTouches(frame, r mygo.Rectangle) bool { return pinTouches(frame, r) }

// IslandRect is the floating island's box.
func (a *rakko) IslandRect() mygo.Rectangle { return a.islandRect() }

// DisplayIDAt is the display p falls on, keeping fallback when none.
func (a *rakko) DisplayIDAt(p mygo.Point, fallback int64) int64 {
	return displayIDAt(p, fallback, a.pinDisplays())
}

// DesktopDropOptions is the transfer contract every desktop drop zone reads.
func (a *rakko) DesktopDropOptions() transfer.DropOptions { return apptray.DropOptions }
