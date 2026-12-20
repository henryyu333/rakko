package prefs

// The global shortcuts, as preferences: the Settings window's 快捷键 page
// records one by key press, saves it in settings.json and re-registers it
// on the spot, so a change applies without a restart. The registry and the
// file are one: a combination the system refuses (another app holds it, a
// typo a hand-edited file) never replaces the registered one, and the row
// says so.
//
// The shortcuts the panel itself answers — Esc, ↑ ↓ ↩ — are not global keys
// and are not preferences: the page shows them read-only.

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/settings"
)

// ShortcutKind names one of the editable global shortcuts.
type ShortcutKind int

const (
	// ShortcutNone is the zero value, and settingsRecording's while no row
	// records.
	ShortcutNone ShortcutKind = iota
	ShortcutToggle
	ShortcutClipboard
	ShortcutOpenTray
	ShortcutPlayPause
	ShortcutPrevious
	ShortcutNext
	ShortcutCapture
	ShortcutScreenshot
	ShortcutTools
	ShortcutUsage
	ShortcutAwake
	ShortcutNote
	ShortcutBoard
	ShortcutPet
	ShortcutAppSwitch
	ShortcutKindCount
)

// shortcutConfirmation is a recorded combination that would take a typing
// key from every app: the row asks before it saves.
type shortcutConfirmation struct {
	kind ShortcutKind
	acc  string
}

// ErrShortcutBusy is what a save reports when the combination is taken: by
// another of the app's shortcuts, or by the system or another app.
var ErrShortcutBusy = errors.New("shortcut is in use")

// field is the settings.json field that holds the kind's combination.
func (k ShortcutKind) Field(s *settings.ShortcutSettings) *string {
	switch k {
	case ShortcutToggle:
		return &s.Toggle
	case ShortcutClipboard:
		return &s.Clipboard
	case ShortcutCapture:
		return &s.Capture
	case ShortcutScreenshot:
		return &s.Screenshot
	case ShortcutOpenTray:
		return &s.Tray
	case ShortcutPlayPause:
		return &s.PlayPause
	case ShortcutPrevious:
		return &s.Previous
	case ShortcutNext:
		return &s.Next
	case ShortcutTools:
		return &s.Tools
	case ShortcutUsage:
		return &s.Usage
	case ShortcutAwake:
		return &s.Awake
	case ShortcutNote:
		return &s.Note
	case ShortcutBoard:
		return &s.Board
	case ShortcutPet:
		return &s.Pet
	case ShortcutAppSwitch:
		return &s.AppSwitch
	}
	return nil
}

// shortcutAction is what pressing kind's shortcut runs: the shell's action
// with this feature's fire statistics around it.
func (f *Feature) shortcutAction(k ShortcutKind) func() {
	run := f.host.ShortcutAction(k)
	if run == nil {
		return nil
	}
	return func() {
		f.shortcutFires++
		f.lastShortcutKind, f.lastShortcutAt = k, time.Now()
		run()
	}
}

// shortcutAcc is the kind's saved combination, "" for none.
func (f *Feature) shortcutAcc(k ShortcutKind) string {
	s := f.host.Settings()
	if p := k.Field(&s.Shortcuts); p != nil {
		return *p
	}
	return ""
}

// shortcutHeld is the combination the system currently holds for the kind,
// "" for none. The saved value and this one differ exactly when the system
// refused a combination settings.json still names (a hand edit, another app
// holding it at launch).
func (f *Feature) shortcutHeld(k ShortcutKind) string {
	return f.reg[k]
}

// heldShortcut records what the system now holds for the kind. It is the
// one place shortcutReg changes, so no register or unregister can leave it
// stale.
func (f *Feature) heldShortcut(k ShortcutKind, acc string) {
	if f.reg == nil {
		f.reg = map[ShortcutKind]string{}
	}
	if acc == "" {
		delete(f.reg, k)
	} else {
		f.reg[k] = acc
	}
	f.bumpShortcuts()
}

// registerShortcuts registers every saved shortcut at launch, and keeps a
// failure on its row instead of stopping the launch: the menu bar icon
// still opens the rakko, and the 快捷键 page says which combination is
// taken.
func (f *Feature) RegisterShortcuts() {
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	l := f.host.Loc()
	for k := ShortcutToggle; k < ShortcutKindCount; k++ {
		if k == ShortcutClipboard && !f.host.Settings().ClipboardOn() {
			continue
		}
		acc := f.shortcutAcc(k)
		if acc == "" {
			continue
		}
		if err := f.host.RegisterKey(acc, f.shortcutAction(k)); err != nil {
			f.busy[k] = true
			switch k {
			case ShortcutToggle:
				f.host.Notice(l10n.OSText(l.StartupShortcutBusy(err.Error()), l.StartupShortcutBusyWin(err.Error())))
			case ShortcutClipboard:
				f.host.Notice(l10n.OSText(l.StartupClipboardShortcutBusy(err.Error()), l.StartupClipboardShortcutBusyWin(err.Error())))
			case ShortcutCapture:
				f.host.Notice(l10n.OSText(l.StartupCaptureShortcutBusy(err.Error()), l.StartupCaptureShortcutBusyWin(err.Error())))
			default:
				f.host.Notice(l10n.OSText(l.StartupShortcutBusy(err.Error()), l.StartupShortcutBusyWin(err.Error())))
			}
			continue
		}
		f.heldShortcut(k, acc)
	}
}

// suspendShortcuts releases every registered shortcut, and restoreShortcuts
// claims them back. Recording uses the pair: while a row listens for keys, a
// key the app already holds must reach the recorder instead of running its
// old action.
func (f *Feature) SuspendShortcuts() {
	f.suspended = true
	for k := ShortcutToggle; k < ShortcutKindCount; k++ {
		acc := f.shortcutHeld(k)
		if acc == "" {
			continue
		}
		f.host.UnregisterKey(acc)
		f.heldShortcut(k, "")
	}
}

// restoreShortcuts claims every saved shortcut the system does not hold any
// more, and keeps a refusal on the row: the combination is taken while the
// app needed it back.
func (f *Feature) RestoreShortcuts() {
	if !f.suspended {
		// Nothing stood down: a rakko that never registered (a headless
		// window, a test) must not claim the user's combinations here.
		return
	}
	f.suspended = false
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	for k := ShortcutToggle; k < ShortcutKindCount; k++ {
		if k == ShortcutClipboard && !f.host.Settings().ClipboardOn() {
			continue
		}
		acc := f.shortcutAcc(k)
		if acc == "" || f.shortcutHeld(k) == acc {
			continue
		}
		if err := f.host.RegisterKey(acc, f.shortcutAction(k)); err != nil {
			f.busy[k] = true
			continue
		}
		f.heldShortcut(k, acc)
		// The combination is the app's again: whatever kept it busy before
		// — a refused launch registration, a failed restore — is over.
		delete(f.busy, k)
	}
}

// ReleaseClipboardShortcut gives the clipboard hotkey back to the system
// when 设置 → 剪贴板 is switched off, so another clipboard tool can claim
// it. The saved combination stays in settings.json.
func (f *Feature) ReleaseClipboardShortcut() {
	acc := f.shortcutHeld(ShortcutClipboard)
	if acc == "" {
		return
	}
	f.host.UnregisterKey(acc)
	f.heldShortcut(ShortcutClipboard, "")
	delete(f.busy, ShortcutClipboard)
}

// ClaimClipboardShortcut registers the saved clipboard hotkey again when
// the switch returns, keeping a refusal on the 快捷键 row like the launch
// registration does.
func (f *Feature) ClaimClipboardShortcut() {
	if !f.host.Settings().ClipboardOn() {
		return
	}
	acc := f.shortcutAcc(ShortcutClipboard)
	if acc == "" || f.shortcutHeld(ShortcutClipboard) == acc {
		return
	}
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	if err := f.host.RegisterKey(acc, f.shortcutAction(ShortcutClipboard)); err != nil {
		f.busy[ShortcutClipboard] = true
		return
	}
	f.heldShortcut(ShortcutClipboard, acc)
	delete(f.busy, ShortcutClipboard)
}

// clearShortcut unbinds the kind's shortcut from its row's ×: the keys are
// released, settings.json loses the value and the row reads 未设置. While
// the row records, the same × is the recorder's ⌫: finishShortcut("") ends
// the recording as well as clearing.
func (f *Feature) ClearShortcut(k ShortcutKind) {
	if f.recording == k {
		f.FinishShortcut("")
		return
	}
	if f.recording != ShortcutNone {
		return
	}
	err := f.ApplyShortcut(k, "")
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	delete(f.busy, k)
	if err != nil {
		f.busy[k] = true
	}
	f.repaint()
}

// settingsBlur ends a recording when the Settings window stops being key —
// the user switched to another app or window: the suspended shortcuts go
// back at once instead of staying dead while the user works elsewhere.
func (f *Feature) Blur() {
	if f.host.Quitting() || f.recording == ShortcutNone {
		return
	}
	f.CancelShortcutRecording()
}

// startShortcutRecording puts one row in listening mode: the app's own
// shortcuts stand down so the keys reach the recorder.
func (f *Feature) StartShortcutRecording(k ShortcutKind) {
	if f.recording != ShortcutNone {
		return
	}
	f.SuspendShortcuts()
	f.ensureSignals()
	f.recording = k
	f.clearBtn = ui.Element{}
	f.recordingSig.Set(k)
	f.repaint()
}

// cancelShortcutRecording ends the listening mode without a change and
// claims the suspended shortcuts back.
func (f *Feature) CancelShortcutRecording() {
	active := f.recording != ShortcutNone
	f.ensureSignals()
	f.recording = ShortcutNone
	f.recordingSig.Set(ShortcutNone)
	f.confirm = nil
	f.syncConfirm()
	f.RestoreShortcuts()
	if active {
		f.repaint()
	}
}

// endShortcutRecording ends a listening row without repainting: the window
// is closing or leaving the page, which repaint themselves.
func (f *Feature) EndShortcutRecording() {
	f.ensureSignals()
	f.confirm = nil
	f.syncConfirm()
	if f.recording == ShortcutNone {
		return
	}
	f.recording = ShortcutNone
	f.recordingSig.Set(ShortcutNone)
	f.bumpShortcuts()
	if f.host.Quitting() {
		// The app is going away: nothing may claim keys on the way out.
		f.suspended = false
		return
	}
	f.RestoreShortcuts()
}

// applyShortcut makes acc the kind's shortcut. It claims the new keys
// before it releases the old ones and before it writes the file, so a
// refused combination changes nothing: the registry, settings.json and the
// running app stay on the previous one. A file that cannot be written
// releases the keys it just claimed.
func (f *Feature) ApplyShortcut(k ShortcutKind, acc string) error {
	curSaved := f.shortcutAcc(k)
	if acc == curSaved && f.shortcutHeld(k) == acc {
		// Saved and held: nothing to do. A saved value the system refused
		// ("" held) is not this case: recording it again retries it.
		return nil
	}
	if f.settingsBroken() {
		// The page is locked while the file is unreadable; this is the
		// belt to that suspenders.
		return errors.New("settings.json is not readable")
	}
	if acc != "" {
		for other := ShortcutToggle; other < ShortcutKindCount; other++ {
			if other != k && f.shortcutAcc(other) == acc {
				return ErrShortcutBusy
			}
		}
	}
	held := f.shortcutHeld(k)
	alreadyHeld := held == acc
	// With the clipboard recorder off its hotkey stays a saved preference:
	// recording a new combination must not claim it back from other tools.
	saveOnly := k == ShortcutClipboard && !f.host.Settings().ClipboardOn()
	register := acc != "" && !alreadyHeld && !saveOnly
	if register {
		if err := f.host.RegisterKey(acc, f.shortcutAction(k)); err != nil {
			// The old registration was never released: nothing to undo.
			return ErrShortcutBusy
		}
	}
	if !f.host.UpdateSettings(func(s *settings.Settings) { *k.Field(&s.Shortcuts) = acc }) {
		if register {
			f.host.UnregisterKey(acc)
		}
		return errors.New("settings.json could not be saved")
	}
	if saveOnly {
		if held != "" {
			f.host.UnregisterKey(held)
		}
		f.heldShortcut(k, "")
		return nil
	}
	f.heldShortcut(k, acc)
	if held != "" && held != acc {
		f.host.UnregisterKey(held)
	}
	return nil
}

// finishShortcut ends a recording with acc ("" clears the shortcut) and
// keeps a failure visible on the row.
func (f *Feature) FinishShortcut(acc string) {
	k := f.recording
	f.ensureSignals()
	f.recording = ShortcutNone
	f.recordingSig.Set(ShortcutNone)
	if k == ShortcutNone {
		return
	}
	if f.busy == nil {
		f.busy = map[ShortcutKind]bool{}
	}
	err := f.ApplyShortcut(k, acc)
	// Whatever happened, the rows that stood down for the recording come
	// back; a refusal stays on its row.
	f.RestoreShortcuts()
	if err != nil {
		f.busy[k] = true
	} else {
		delete(f.busy, k)
	}
	f.repaint()
}

// settingsCaptureLayer is the transparent layer that holds the keyboard
// while a shortcut records: every key reaches the recorder, and none of it
// reaches the window's own Esc/⌘W or the controls underneath.
func (f *Feature) settingsCaptureLayer() {
	ui.Box().Key("rec-capture").Style(
		style.Position(style.Absolute), style.Top(0), style.Left(0),
		style.Width(style.Fill), style.Height(style.Fill), style.ZIndex(10),
	).Focusable().AutoFocus().
		OnKey(func(k ui.KeyEvent) bool { return f.captureKey(k) }).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress || ev.Button != 0 || f.recording == ShortcutNone {
				return
			}
			b := f.clearBtn.Bounds()
			if b.W > 0 && ev.Window.X >= b.X && ev.Window.X <= b.X+b.W &&
				ev.Window.Y >= b.Y && ev.Window.Y <= b.Y+b.H {
				f.FinishShortcut("")
				return
			}
			f.CancelShortcutRecording()
		})
}

// captureKey is the recorder's key handling for the focused capture layer.
func (f *Feature) captureKey(k ui.KeyEvent) bool {
	if f.recording == ShortcutNone {
		return false
	}
	if k.Repeat {
		return true
	}
	switch k.Key {
	case ui.KeyEscape:
		f.CancelShortcutRecording()
		return true
	case ui.KeyBackspace, ui.KeyDelete:
		f.FinishShortcut("")
		return true
	}
	acc, ok := ShortcutAccelerator(k.Mods, k.Key)
	if !ok {
		return true
	}
	if ShortcutNeedsConfirm(k.Mods, k.Key) {
		f.ensureSignals()
		f.confirm = &shortcutConfirmation{kind: f.recording, acc: acc}
		f.syncConfirm()
		f.repaint()
		return true
	}
	f.FinishShortcut(acc)
	return true
}

// ShortcutCaptureInput is the recorder: Esc cancels, Delete clears, and a
// named key saves its combination — with Control, Option or Command at
// once, alone or with Shift only after the row asks first for a key that
// types text.
func (f *Feature) ShortcutCaptureInput(ev ui.InputEvent) bool {
	if f.recording == ShortcutNone {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyDown:
	case ui.InputText, ui.InputCompose:
		return true
	case ui.InputPointerDown:
		// The recording row's × clears the shortcut; a click anywhere else
		// cancels, as Esc does.
		b := f.clearBtn.Bounds()
		if b.W > 0 && ev.X >= b.X && ev.X <= b.X+b.W && ev.Y >= b.Y && ev.Y <= b.Y+b.H {
			f.FinishShortcut("")
			return true
		}
		f.CancelShortcutRecording()
		return true
	default:
		return false
	}
	switch ev.Key {
	case ui.KeyEscape:
		f.CancelShortcutRecording()
		return true
	case ui.KeyBackspace, ui.KeyDelete:
		f.FinishShortcut("")
		return true
	}
	acc, ok := ShortcutAccelerator(ev.Mods, ev.Key)
	if !ok {
		return true
	}
	if ShortcutNeedsConfirm(ev.Mods, ev.Key) {
		f.ensureSignals()
		f.confirm = &shortcutConfirmation{kind: f.recording, acc: acc}
		f.syncConfirm()
		f.repaint()
		return true
	}
	f.FinishShortcut(acc)
	return true
}

// confirmShortcut saves the combination the row is asking about.
func (f *Feature) ConfirmShortcut() {
	c := f.confirm
	if c == nil {
		return
	}
	f.confirm = nil
	f.syncConfirm()
	f.FinishShortcut(c.acc)
}

// cancelShortcutConfirm drops the question and returns the rows to their
// saved combinations; Esc and a click outside do the same.
func (f *Feature) CancelShortcutConfirm() {
	if f.confirm == nil {
		return
	}
	f.ensureSignals()
	f.confirm = nil
	f.syncConfirm()
	f.CancelShortcutRecording()
	f.repaint()
}

// ShortcutNeedsConfirm reports whether a recorded key could be typed: a
// bare letter, digit, punctuation key, Space, Tab or Enter would be taken
// from every app, so it asks first. A real modifier or a key that types
// nothing — a function key, an arrow, Home/End/PageUp/PageDown/Insert — is
// saved at once.
func ShortcutNeedsConfirm(mods ui.Modifiers, key ui.Key) bool {
	return ShortcutTypesText(key) && mods&(ui.Ctrl|ui.Alt|ui.Super) == 0
}

// ShortcutTypesText reports whether the key types text, or edits a text
// field as Space, Tab and Enter do.
func ShortcutTypesText(key ui.Key) bool {
	switch {
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return false
	case key >= ui.KeyA && key <= ui.KeyZ, key >= ui.Key0 && key <= ui.Key9:
		return true
	}
	switch key {
	case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight,
		ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown, ui.KeyInsert:
		return false
	}
	return true
}

// ShortcutAccelerator renders a key press as the accelerator mygo's global
// shortcuts take ("Ctrl+Alt+Space"), in the order its canonical form uses.
// A named key needs no modifier: mygo registers bare function and arrow
// keys too. ok is false only for keys the accelerator grammar has no name
// for.
func ShortcutAccelerator(mods ui.Modifiers, key ui.Key) (string, bool) {
	token, ok := AcceleratorKey(key)
	if !ok {
		return "", false
	}
	var parts []string
	if mods&ui.Super != 0 {
		parts = append(parts, "Super")
	}
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, token), "+"), true
}

// AcceleratorKey names one key the way accelerator syntax does.
func AcceleratorKey(key ui.Key) (string, bool) {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return string(rune('A' + int(key-ui.KeyA))), true
	case key >= ui.Key0 && key <= ui.Key9:
		return string(rune('0' + int(key-ui.Key0))), true
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return fmt.Sprintf("F%d", int(key-ui.KeyF1)+1), true
	}
	named := map[ui.Key]string{
		ui.KeySpace: "Space", ui.KeyTab: "Tab", ui.KeyEnter: "Enter",
		ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete", ui.KeyInsert: "Insert",
		ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
		ui.KeyUp: "Up", ui.KeyDown: "Down", ui.KeyLeft: "Left", ui.KeyRight: "Right",
		ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".",
		ui.KeySlash: "/", ui.KeySemicolon: ";", ui.KeyQuote: "'",
		ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeyBackslash: "\\", ui.KeyBackquote: "`",
	}
	name, ok := named[key]
	return name, ok
}
