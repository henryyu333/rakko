package prefs

// The preferences feature: the Settings window, the system-permission
// walk and the first-launch guide. They share one shell host, one settings
// file and one set of window rules, so they live in one package. The pages
// whose settings belong to another feature arrive through Sections; the
// feature never imports another internal/app package.

import (
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Feature is the preferences feature for one shell.
type Feature struct {
	host     Host
	seams    Seams
	sections Sections

	win   *mygo.Window // the 设置 window; nil while closed
	lastW int          // last Settings content size in this run; 0 = default
	lastH int

	// icons caches the 不记录这些应用 rows' decoded app icons; nil values
	// are cached too, so a bundle id that resolves to nothing is asked once.
	icons map[string]*ui.Bitmap
	prev  int // app to hand the keyboard back to when it closes

	loginOn  bool   // 开机时自动启动, read back each time the window opens
	loginErr string // last SetOpenAtLogin failure, shown inline

	scroll *ui.ScrollState
	page   Page
	// pageSig, rev, shortcutRev and the recording/confirm/login signals publish
	// preferences state to the retained Settings window and the guide.
	pageSig      *ui.Signal[Page]
	rev          *ui.Signal[int]
	shortcutRev  *ui.Signal[int]
	recording    ShortcutKind
	recordingSig *ui.Signal[ShortcutKind]
	confirm      *shortcutConfirmation
	confirmSig   *ui.Signal[*shortcutConfirmation]
	confirmRow   ui.Element
	clearBtn     ui.Element
	loginOnSig   *ui.Signal[bool]
	loginErrSig  *ui.Signal[string]

	busy      map[ShortcutKind]bool   // shortcuts the system refused
	reg       map[ShortcutKind]string // what the system holds per shortcut
	suspended bool                    // a recording released the shortcuts

	shortcutFires    uint64
	lastShortcutKind ShortcutKind
	lastShortcutAt   time.Time

	quota QuotaEditor // the AI-quota section's transient editor state

	perm        permissionFlow
	onb         *Onboarding
	onbKeysHeld map[string]bool
}

// QuotaEditor is the AI-quota section's transient edit and drag state. The
// section body is registered by the shell (it reads the usage feature), so
// the state lives with the Settings window it belongs to.
type QuotaEditor struct {
	EditTool     string  // tool editing a pasted API key
	KeyInput     string  // transient API key buffer
	DragPending  bool    // pressed a quota row, before slop
	DragActive   bool    // dragging a quota row to reorder
	DragTool     string  // tool being dragged
	DownX, DownY float32 // local pointer at press
}

// Quota returns the AI-quota section's editor state.
func (f *Feature) Quota() *QuotaEditor { return &f.quota }

// New is the feature with the real OS seams.
func New(host Host, sections Sections) *Feature {
	return NewWithSeams(host, sections, DefaultSeams())
}

// NewWithSeams is New with OS calls replaced, for a headless test.
func NewWithSeams(host Host, sections Sections, seams Seams) *Feature {
	f := &Feature{
		host:     host,
		sections: sections,
		seams:    seams.withDefaults(),
		icons:    map[string]*ui.Bitmap{},
	}
	if f.seams.OpenSettings == nil {
		f.seams.OpenSettings = f.Open
	}
	f.ensureSignals()
	return f
}

// ensureSignals lazily creates the signals the retained views bind to. A
// zero Feature (used by pure helpers and tests) gets the same defaults the
// constructor gives.
func (f *Feature) ensureSignals() {
	if f.rev == nil {
		f.rev = ui.NewSignal(0)
	}
	if f.pageSig == nil {
		f.pageSig = ui.NewSignal(f.page)
	}
	if f.recordingSig == nil {
		f.recordingSig = ui.NewSignal(f.recording)
	}
	if f.confirmSig == nil {
		f.confirmSig = ui.NewSignal(f.confirm)
	}
	if f.shortcutRev == nil {
		f.shortcutRev = ui.NewSignal(0)
	}
	if f.loginOnSig == nil {
		f.loginOnSig = ui.NewSignal(f.loginOn)
	}
	if f.loginErrSig == nil {
		f.loginErrSig = ui.NewSignal(f.loginErr)
	}
	if f.scroll == nil {
		f.scroll = ui.NewScrollState()
	}
}

func (f *Feature) bumpRev() {
	f.ensureSignals()
	f.rev.Set(f.rev.Peek() + 1)
}

func (f *Feature) bumpShortcuts() {
	f.ensureSignals()
	f.shortcutRev.Set(f.shortcutRev.Peek() + 1)
}

func (f *Feature) syncConfirm() {
	f.ensureSignals()
	f.confirmSig.Set(f.confirm)
}

func (f *Feature) syncLogin() {
	f.ensureSignals()
	f.loginOnSig.Set(f.loginOn)
	f.loginErrSig.Set(f.loginErr)
}

// OpenSettings opens (or focuses) the Settings window through the seam the
// headless fixtures replace. Production's seam is Open itself.
func (f *Feature) OpenSettings() { f.seams.OpenSettings() }

// Page is one destination of the Settings window's top island.
type Page int

const (
	PageGeneral Page = iota
	PageNotch
	PageTray
	PageClipboard
	PageAIUsage
	PageShortcuts
	PagePermissions
	PageAbout
)

// Page returns the destination the window shows.
func (f *Feature) Page() Page { return f.page }

// Window is the Settings window, nil while closed. The shell needs it for
// window z-order, diagnostics and title changes.
func (f *Feature) Window() *mygo.Window { return f.win }

// Repaint asks the window to draw again.
func (f *Feature) Repaint() { f.repaint() }

// Rev is the preference view's revision; host sections bind to it so a
// settings write from anywhere redraws their controls.
func (f *Feature) Rev() int {
	f.ensureSignals()
	return f.rev.Get()
}

func (f *Feature) repaint() {
	f.ensureSignals()
	f.bumpRev()
	f.bumpShortcuts()
	if f.win != nil {
		f.win.Invalidate()
	}
}

// settingsBroken is true when the file could not be read.
func (f *Feature) settingsBroken() bool { return f.host.SettingsBroken() }

// EnsureOnboarding builds the first-launch guide for this launch and
// persists its resume step, so a crash before the first step change still
// opens the guide where it was.
func (f *Feature) EnsureOnboarding() *Onboarding {
	if f.onb != nil {
		return f.onb
	}
	f.onb = newOnboarding(f)
	f.saveOnboarding(f.onb.Steps()[f.onb.Step])
	return f.onb
}

// Guide is the first-launch guide, nil when this install does not owe it.
func (f *Feature) Guide() *Onboarding { return f.onb }

// ShortcutDiagnostics is the recorder's state for the diagnostics report.
func (f *Feature) ShortcutDiagnostics() (fires uint64, kind ShortcutKind, at time.Time, suspended bool, reg map[ShortcutKind]string, busy map[ShortcutKind]bool) {
	reg = make(map[ShortcutKind]string, len(f.reg))
	for k, v := range f.reg {
		reg[k] = v
	}
	busy = make(map[ShortcutKind]bool, len(f.busy))
	for k, v := range f.busy {
		busy[k] = v
	}
	return f.shortcutFires, f.lastShortcutKind, f.lastShortcutAt, f.suspended, reg, busy
}

// RecordingShortcut reports the row recording keys, ShortcutNone when idle.
func (f *Feature) Recording() ShortcutKind { return f.recording }

// SetRecordingForTest places the recorder on kind without touching the
// keyboard; the shell's render tests show the recording and confirmation
// faces this way.
func (f *Feature) SetRecordingForTest(kind ShortcutKind) {
	f.recording = kind
	f.ensureSignals()
	f.recordingSig.Set(kind)
	f.bumpShortcuts()
}

// SetShortcutBusyForTest marks kind as refused; the shell's render tests
// show the busy caption this way.
func (f *Feature) SetShortcutBusyForTest(kind ShortcutKind, busy bool) {
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	if busy {
		f.busy[kind] = true
	} else {
		delete(f.busy, kind)
	}
	f.bumpShortcuts()
}

// SetShortcutStateForTest fills the diagnostics report's shortcut fields.
func (f *Feature) SetShortcutStateForTest(reg map[ShortcutKind]string, busy map[ShortcutKind]bool, fires uint64, kind ShortcutKind, at time.Time) {
	f.reg, f.busy, f.shortcutFires, f.lastShortcutKind, f.lastShortcutAt = reg, busy, fires, kind, at
	f.bumpShortcuts()
}

// PermissionBusy is true while the guided permission walk runs.
func (f *Feature) PermissionBusy() bool { return f.perm.stage != PermissionIdle }

// AppVersion is the running bundle's version for this feature.
func (f *Feature) AppVersion() string { return version(f.seams.AppVersion) }

// Version is the running bundle's version, "" when unknown; the same
// fallback the About page shows.
func Version() string { return VersionWith(DefaultSeams().AppVersion) }

// VersionWith is Version with the bundle-version probe replaced.
func VersionWith(probe func() string) string { return version(probe) }

// version is the version display: the bundle's own answer, then the module
// build stamp, then "dev" for a development run.
func version(probe func() string) string {
	if v := probe(); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// Held is the combination the system currently holds for kind, "" for
// none.
func (f *Feature) Held(k ShortcutKind) string { return f.reg[k] }

// SetWindowForTest makes the feature believe its window is open; the
// shell's keyboard tests use it without a window server.
func (f *Feature) SetWindowForTest(w *mygo.Window) { f.win = w }

// SetConfirmForTest shows a recorded combination waiting for confirmation;
// the shell's render tests show that row this way.
func (f *Feature) SetConfirmForTest(kind ShortcutKind, acc string) {
	f.confirm = &shortcutConfirmation{kind: kind, acc: acc}
	f.syncConfirm()
	f.bumpShortcuts()
}

// NewOnboardingForTest builds the guide at a chosen run location; the
// shell's render tests show each origin without moving a bundle.
func (f *Feature) NewOnboardingForTest(origin RunOrigin) *Onboarding {
	f.onb = &Onboarding{f: f, Origin: origin}
	return f.onb
}

// SetOpenForTest replaces the Settings window's opening step, so a headless
// test can exercise a path that would otherwise need a window server.
func (f *Feature) SetOpenForTest(fn func()) { f.seams.OpenSettings = fn }

// SetScrollForTest sets the page scroll position; the shell's layout tests
// audit the top and bottom of every page.
func (f *Feature) SetScrollForTest(y float32) {
	f.ensureSignals()
	f.scroll.ScrollTo(0, y)
}

// ScrollY is the page's current scroll offset.
func (f *Feature) ScrollY() float32 {
	f.ensureSignals()
	return f.scroll.Y()
}

// LastSize is the last content size the window remembered.
func (f *Feature) LastSize() (w, h int) { return f.lastW, f.lastH }

// SetLastSizeForTest sets the remembered content size.
func (f *Feature) SetLastSizeForTest(w, h int) { f.lastW, f.lastH = w, h }

// ScrollMaxY is how far the current page can scroll.
func (f *Feature) ScrollMaxY() float32 {
	f.ensureSignals()
	return f.scroll.MaxY()
}

// SetSeamsForTest replaces the feature's OS seams; the shell's guide and
// permission tests drive the real flow without a window server or a real
// bundle move. The Settings opener stays bound to this feature, exactly as
// NewWithSeams leaves it.
func (f *Feature) SetSeamsForTest(seams Seams) {
	f.seams = seams.withDefaults()
	if f.seams.OpenSettings == nil {
		f.seams.OpenSettings = f.Open
	}
	f.bumpRev()
}

// Confirm is the recorded combination waiting for a yes, if any.
func (f *Feature) Confirm() (ShortcutKind, string, bool) {
	if f.confirm == nil {
		return ShortcutNone, "", false
	}
	return f.confirm.kind, f.confirm.acc, true
}

// Busy reports whether the system refused kind's combination.
func (f *Feature) Busy(k ShortcutKind) bool { return f.busy[k] }

// LoginState is the login-item reading and its last failure, shown on the
// 启动 row.
func (f *Feature) LoginState() (on bool, err string) { return f.loginOn, f.loginErr }

// KeyboardPrevPID is the app the window will hand the keyboard back to.
func (f *Feature) KeyboardPrevPID() int { return f.prev }

// SetKeyboardPrevPIDForTest sets that app; the shell's keyboard tests use
// it without a running app.
func (f *Feature) SetKeyboardPrevPIDForTest(pid int) { f.prev = pid }
