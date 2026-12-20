package prefs

// The permission model both builds share. Windows has no equivalent grants,
// so its list is empty, but the guide and the Settings page compile against
// the same types either way; leaving them in each platform file let the two
// copies drift.

import "rakko/locales"

// SystemPermission is one item of the unified entry: the probe that reports
// the live state and the user-initiated request for that one permission.
// short names it inside a sentence (the row's caption and the group's note),
// gloss is the one-line reason that note gives for it. l is the language the
// copy is in, so a sentence built from a list of them (the group's note, the
// row's caption) uses that language's separators without asking again.
type SystemPermission struct {
	ID      string
	Title   string
	Short   string
	Gloss   string
	Detail  string
	L       locales.Messages
	Enabled func() bool
	Request func() bool
}

// PermissionStage is the guided flow's state. The zero value is idle.
type PermissionStage int

const (
	PermissionIdle PermissionStage = iota
	// PermissionWaiting: the current item's request has been made and the
	// flow is waiting for its grant. Accessibility is polled; the screen
	// recording step hands over to PermissionRelaunch after a pause.
	PermissionWaiting
	// PermissionRelaunch: a grant that a running process may keep answering
	// stale for — Full Disk Access or screen recording — was made during the
	// walk, so Rakko must be relaunched before it takes effect.
	PermissionRelaunch
)

// permissionFlow is the state of the guided walk. ids is the snapshot of
// what was missing when the flow started, so a grant landing mid-flow
// cannot shift the step index. relaunch remembers that a Full Disk Access
// grant landed while the walk was running: the remaining items are still
// walked, and the walk then ends on the relaunch stage instead of the
// ordinary all-granted one.
type permissionFlow struct {
	stage    PermissionStage
	ids      []string
	step     int
	relaunch bool
	timer    Timer
}

// PermissionStage reports the guided walk's stage for diagnostics and the
// settings page.
func (f *Feature) PermissionStage() PermissionStage { return f.perm.stage }

// SetPermissionStage moves the walk's stage; tests use it to reach the
// states a real grant would produce.
func (f *Feature) SetPermissionStageForTest(stage PermissionStage) {
	f.perm.stage = stage
	f.bumpRev()
}
