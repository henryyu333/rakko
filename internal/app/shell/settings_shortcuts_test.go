//go:build darwin

package shell

// The 快捷键 page's recorder: a key press becomes an accelerator, saved in
// settings.json and registered at once; a combination the system refuses
// leaves the old one in place; Esc cancels and Delete clears.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fmt"
	appnote "rakko/internal/app/note"
	"rakko/internal/note"
	"rakko/internal/platform"

	appprefs "rakko/internal/app/prefs"
	appupdate "rakko/internal/app/update"
	"rakko/internal/settings"

	"rakko/locales"
)

// fakeKeys is the real registration layer, replaced: a registry that
// refuses combinations on demand, so a test can hold what the system would
// hold and press what the system would press.
type fakeKeys struct {
	held   map[string]func()
	fail   map[string]int // acc → remaining refusals
	regs   []string
	unregs []string
}

func installFakeKeys(t *testing.T) *fakeKeys {
	t.Helper()
	f := &fakeKeys{held: map[string]func(){}, fail: map[string]int{}}
	origReg, origUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	launchSeams.RegisterKey = func(acc string, fn func()) error {
		if f.fail[acc] > 0 {
			f.fail[acc]--
			return appprefs.ErrShortcutBusy
		}
		if _, ok := f.held[acc]; ok {
			return appprefs.ErrShortcutBusy
		}
		f.held[acc] = fn
		f.regs = append(f.regs, acc)
		return nil
	}
	launchSeams.UnregisterKey = func(acc string) {
		delete(f.held, acc)
		f.unregs = append(f.unregs, acc)
	}
	t.Cleanup(func() { launchSeams.RegisterKey, launchSeams.UnregisterKey = origReg, origUnreg })
	return f
}

func (f *fakeKeys) has(acc string) bool {
	_, ok := f.held[acc]
	return ok
}

// press delivers a registered combination the way the system would.
func (f *fakeKeys) press(acc string) {
	if fn := f.held[acc]; fn != nil {
		fn()
	}
}

// shortcutRakko is a fresh install with its three default shortcuts
// registered through the fake layer.
func shortcutRakko(t *testing.T) (*rakko, *ui.Tester, *fakeKeys) {
	t.Helper()
	stubSettingsSeams(t, false, nil, nil)
	f := installFakeKeys(t)
	a, view := newSettingsRakko(t)
	a.prefsFeature().RegisterShortcuts()
	return a, view, f
}

func hasConfirm(a *rakko) bool {
	_, _, ok := a.prefsFeature().Confirm()
	return ok
}

func confirmAcc(a *rakko) string {
	_, acc, _ := a.prefsFeature().Confirm()
	return acc
}

func confirmValue(a *rakko) string {
	kind, acc, ok := a.prefsFeature().Confirm()
	if !ok {
		return "<nil>"
	}
	return fmt.Sprintf("%d:%s", kind, acc)
}

func TestShortcutRecordingSavesAndRegisters(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")

	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutToggle {
		t.Fatalf("the row did not start recording: %v", a.prefsFeature().Recording())
	}
	view.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("the recorder did not end after a combination")
	}
	if got := a.settings.Shortcuts.Toggle; got != "Ctrl+Alt+K" {
		t.Fatalf("saved toggle = %q, want Ctrl+Alt+K", got)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.Shortcuts.Toggle != "Ctrl+Alt+K" {
		t.Fatalf("settings.json toggle = %q, %v", saved.Shortcuts.Toggle, err)
	}
	if !f.has("Ctrl+Alt+K") || f.has(settings.DefaultShortcutToggle) {
		t.Fatalf("registry after the change: %v", f.regs)
	}
	// The rows that stood down for the recording came back.
	if !f.has(settings.DefaultShortcutClipboard) || !f.has(settings.DefaultShortcutCapture) {
		t.Fatalf("the other shortcuts were not restored: %v", f.regs)
	}
}

// While a row listens, the app's own combinations must not run their old
// actions: they are released for the duration and claimed again after.
func TestShortcutRecordingSuspendsRegisteredKeys(t *testing.T) {
	a, view, f := shortcutRakko(t)
	a.visible = false
	openSettingsPage(t, view, "快捷键")
	if !f.has("Ctrl+Alt+Space") {
		t.Fatal("the toggle shortcut must start registered")
	}
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if f.has("Ctrl+Alt+Space") {
		t.Fatal("the registered combination still answers while recording")
	}
	// The system would deliver it to the recorder, not to the rakko.
	f.press("Ctrl+Alt+Space")
	if a.visible {
		t.Fatal("the old action ran during the recording")
	}
	// Pressing it reaches the recorder, which keeps the saved value and
	// claims it again for the other rows' sake.
	view.Key(ui.Ctrl|ui.Alt, ui.KeySpace)
	view.Frame()
	if got := a.settings.Shortcuts.Toggle; got != "Ctrl+Alt+Space" {
		t.Fatalf("saved toggle = %q", got)
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("the shortcuts did not come back: %v", f.regs)
	}
}

func TestShortcutRecordingCancelAndClear(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")

	// Esc cancels without touching the saved shortcut, and the suspended
	// combinations come back.
	if err := view.Click("剪贴板搜索"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("Esc did not end the recording")
	}
	if a.settings.Shortcuts.Clipboard != settings.DefaultShortcutClipboard {
		t.Fatalf("Esc changed the shortcut: %q", a.settings.Shortcuts.Clipboard)
	}
	for _, acc := range []string{"Ctrl+Alt+Space", "Ctrl+Alt+V", "Ctrl+Alt+O"} {
		if !f.has(acc) {
			t.Fatalf("Esc left %q unregistered; registry %v", acc, f.regs)
		}
	}

	// Delete clears it: the file holds "", the system holds nothing for
	// that row, and the rest stay.
	if err := view.Click("剪贴板搜索"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyBackspace)
	view.Frame()
	if got := a.settings.Shortcuts.Clipboard; got != "" {
		t.Fatalf("cleared clipboard shortcut = %q, want empty", got)
	}
	if f.has(settings.DefaultShortcutClipboard) {
		t.Fatal("clearing left the keys registered")
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("clearing took the other shortcuts down: %v", f.regs)
	}
}

// A key that types text arrives alone or with Shift only: the row asks
// before it takes that key from every app. 仍然使用 saves it; 取消, Esc and a
// click outside keep the previous combination.
func TestShortcutRecordingAsksForTypingKeys(t *testing.T) {
	a, view, f := shortcutRakko(t)
	l := locales.In("")
	openSettingsPage(t, view, "快捷键")
	if err := view.Click(l.SettingsShortcutOCR()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyJ)
	view.Frame()
	if !hasConfirm(a) || confirmAcc(a) != "J" {
		t.Fatalf("a bare letter did not ask: %+v", confirmValue(a))
	}
	if a.settings.Shortcuts.Capture != settings.DefaultShortcutCapture || f.has("J") {
		t.Fatalf("the question saved or registered the key: %q %v", a.settings.Shortcuts.Capture, f.regs)
	}
	if !view.HasText(l.SettingsShortcutConfirm("J")) || !view.HasText(l.SettingsShortcutUseAnyway()) {
		t.Fatalf("the row does not ask: %v", view.Texts())
	}
	if err := view.Click(l.SettingsShortcutUseAnyway()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone || hasConfirm(a) {
		t.Fatal("the answer did not end the recording")
	}
	if got := a.settings.Shortcuts.Capture; got != "J" {
		t.Fatalf("saved capture = %q, want J; confirm=%+v recording=%v busy=%v", got, confirmValue(a), a.prefsFeature().Recording(), a.prefsFeature().Busy(appprefs.ShortcutCapture))
	}
	if !f.has("J") {
		t.Fatalf("the confirmed key is not registered: %v", f.regs)
	}

	// Shift only counts as bare: ask again, then cancel with the button.
	if err := view.Click(l.SettingsShortcutOCR()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Shift, ui.KeyK)
	view.Frame()
	if !hasConfirm(a) || confirmAcc(a) != "Shift+K" {
		t.Fatalf("shift with a letter did not ask: %+v", confirmValue(a))
	}
	if err := view.Click(l.SettingsShortcutCancel()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if got := a.settings.Shortcuts.Capture; got != "J" {
		t.Fatalf("cancel changed the shortcut: %q", got)
	}
	if f.has("Shift+K") {
		t.Fatal("cancel registered the key")
	}
	// The recording is over, so a new click starts another question.
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("cancel left the row recording")
	}

	// Esc drops the question too.
	if err := view.Click(l.SettingsShortcutOCR()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyM)
	view.Frame()
	if !hasConfirm(a) {
		t.Fatal("the letter did not ask")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if hasConfirm(a) || a.prefsFeature().Recording() != appprefs.ShortcutNone || a.settings.Shortcuts.Capture != "J" {
		t.Fatalf("Esc did not drop the question: confirm=%+v recording=%v capture=%q",
			confirmValue(a), a.prefsFeature().Recording(), a.settings.Shortcuts.Capture)
	}
}

// A click outside the confirm row drops the question, like Esc.
func TestShortcutConfirmClickOutsideCancels(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyJ)
	view.Frame()
	if !hasConfirm(a) {
		t.Fatal("the letter did not ask")
	}
	view.ClickAt(ui.Point{X: 40, Y: appprefs.DefaultHeight - 40}) // an empty part of the window
	view.Frame()
	if hasConfirm(a) || a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatalf("the click kept the question: %+v %v", confirmValue(a), a.prefsFeature().Recording())
	}
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle || f.has("J") {
		t.Fatalf("the click saved the key: %q %v", a.settings.Shortcuts.Toggle, f.regs)
	}
}

// Control, Option or Command saves at once, as before.
func TestShortcutRecordingModifiersSaveAtOnce(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("框选文字"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Shift, ui.KeyJ)
	view.Frame()
	if hasConfirm(a) {
		t.Fatal("a real modifier asked for confirmation")
	}
	if got := a.settings.Shortcuts.Capture; got != "Ctrl+Shift+J" {
		t.Fatalf("saved capture = %q, want Ctrl+Shift+J", got)
	}
	if !f.has("Ctrl+Shift+J") || !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") {
		t.Fatalf("registry after the change: %v", f.regs)
	}
}

// Keys that type nothing — function keys and the navigation keys — save
// alone or with Shift, without a question.
func TestShortcutRecordingNonTypingKeysSaveAtOnce(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyF5)
	view.Frame()
	if hasConfirm(a) {
		t.Fatal("F5 asked for confirmation")
	}
	if got := a.settings.Shortcuts.Toggle; got != "F5" || !f.has("F5") {
		t.Fatalf("bare F5 = %q, registry %v", got, f.regs)
	}
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Shift, ui.KeyF5)
	view.Frame()
	if got := a.settings.Shortcuts.Toggle; got != "Shift+F5" || !f.has("Shift+F5") {
		t.Fatalf("shift F5 = %q, registry %v", got, f.regs)
	}
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyLeft)
	view.Frame()
	if got := a.settings.Shortcuts.Toggle; got != "Left" || !f.has("Left") {
		t.Fatalf("bare Left = %q, registry %v", got, f.regs)
	}
}

// The recorder's grammar and the question's rule: a named key always makes
// an accelerator; a text key without Control, Option or Command asks.
// Every new global shortcut ships unset: a fresh install registers only the
// three combinations it always had.
func TestShortcutRecordingClickCancels(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.ClickAt(ui.Point{X: appprefs.DefaultWidth - 80, Y: appprefs.DefaultHeight - 60})
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("a click outside the keycaps did not cancel")
	}
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("the click changed the shortcut: %q", a.settings.Shortcuts.Toggle)
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("the click left shortcuts unregistered: %v", f.regs)
	}
}

// Closing the window mid-recording gives the suspended shortcuts back.
func TestSettingsClosedRestoresSuspendedShortcuts(t *testing.T) {
	a, view, f := shortcutRakko(t)
	a.visible = true
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if f.has("Ctrl+Alt+Space") {
		t.Fatal("recording left the combination registered")
	}
	a.prefsFeature().WindowClosed()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("closing left a row recording")
	}
	for _, acc := range []string{"Ctrl+Alt+Space", "Ctrl+Alt+V", "Ctrl+Alt+O"} {
		if !f.has(acc) {
			t.Fatalf("closing left %q unregistered", acc)
		}
	}
}

// Leaving the window ends the recording: the suspended shortcuts are
// claimed back instead of staying dead while the user works elsewhere.
func TestSettingsRecordingEndsOnBlur(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if f.has("Ctrl+Alt+Space") {
		t.Fatal("recording did not suspend the combination")
	}
	a.prefsFeature().Blur()
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("blur left the row recording")
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("blur left shortcuts unregistered: %v", f.regs)
	}
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("blur changed the shortcut: %q", a.settings.Shortcuts.Toggle)
	}
}

// A later successful restore clears the busy note an earlier refusal left:
// the row must not keep saying the combination is taken once it is the
// app's again.
func TestRestoreSuccessClearsBusy(t *testing.T) {
	a, view, f := shortcutRakko(t)
	f.fail["Ctrl+Alt+O"] = 1
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	view.Frame()
	if !a.prefsFeature().Busy(appprefs.ShortcutCapture) {
		t.Fatal("the refused restore was not reported")
	}
	// The next recording restores again, and this time the keys are free.
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if !f.has("Ctrl+Alt+O") {
		t.Fatal("the retried restore did not claim the keys")
	}
	if a.prefsFeature().Busy(appprefs.ShortcutCapture) {
		t.Fatal("a successful restore left the row saying 已被占用")
	}
}

// A refused combination keeps the previous shortcut and says so on the row;
// the same combination as another row's counts as refused.
func TestShortcutRecordingBusyKeepsPrevious(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")

	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyV)
	view.Frame()
	if !a.prefsFeature().Busy(appprefs.ShortcutToggle) {
		t.Fatal("a duplicate combination must be reported busy")
	}
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("busy combination replaced the shortcut: %q", a.settings.Shortcuts.Toggle)
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("a refused combination left the registry inconsistent: %v", f.regs)
	}
	view.Frame()
	if !view.HasText(locales.In("").SettingsShortcutBusy()) {
		t.Fatalf("the row does not say the combination is in use: %v", view.Texts())
	}
	// A later successful change clears the note.
	view.Click("显示 / 收起")
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	view.Frame()
	if a.prefsFeature().Busy(appprefs.ShortcutToggle) {
		t.Fatal("the busy note survived a successful change")
	}
	if !f.has("Ctrl+Alt+K") || f.has("Ctrl+Alt+Space") {
		t.Fatalf("registry after the change: %v", f.regs)
	}
}

// A registration the system refuses (another app holds the keys) restores
// the previous registration and saves nothing.
func TestShortcutRecordingSystemRefusal(t *testing.T) {
	a, view, f := shortcutRakko(t)
	f.fail["Ctrl+Alt+P"] = 1
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyP)
	view.Frame()
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("refused combination was saved: %q", a.settings.Shortcuts.Toggle)
	}
	if !a.prefsFeature().Busy(appprefs.ShortcutToggle) {
		t.Fatal("the refusal was not reported on the row")
	}
	if f.has("Ctrl+Alt+P") {
		t.Fatal("the refused combination was registered")
	}
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+V") || !f.has("Ctrl+Alt+O") {
		t.Fatalf("the previous shortcuts were not restored: %v", f.regs)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("settings.json = %q, %v", saved.Shortcuts.Toggle, err)
	}
}

// Claiming the new keys never releases the old registration first: a
// refused change leaves the system exactly as it was.
func TestApplyShortcutClaimsBeforeReleasing(t *testing.T) {
	a, _, f := shortcutRakko(t)
	f.fail["Ctrl+Alt+X"] = 1
	if err := a.prefsFeature().ApplyShortcut(appprefs.ShortcutToggle, "Ctrl+Alt+X"); err == nil {
		t.Fatal("a refused combination was accepted")
	}
	if !f.has("Ctrl+Alt+Space") {
		t.Fatalf("the old shortcut is gone: %v", f.unregs)
	}
	if len(f.unregs) != 0 {
		t.Fatalf("the old registration was released before the new one was claimed: %v", f.unregs)
	}
}

// Restoring a suspended shortcut can fail too (another app took it while
// the row listened): the row says so, and the app knows nothing is held.
func TestShortcutRecordingRestoreFailure(t *testing.T) {
	a, view, f := shortcutRakko(t)
	f.fail["Ctrl+Alt+O"] = 1
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	view.Frame()
	if !a.prefsFeature().Busy(appprefs.ShortcutCapture) {
		t.Fatal("a failed restore was not reported on its row")
	}
	if f.has("Ctrl+Alt+O") {
		t.Fatal("the refused restore reported success")
	}
	if !f.has("Ctrl+Alt+K") || !f.has("Ctrl+Alt+V") {
		t.Fatalf("the rest of the registry: %v", f.regs)
	}
}

// A combination settings.json names but the system refused at launch is
// retried when the user records it again; "already saved" is not "held".
func TestShortcutRecordingRetriesRefusedAtLaunch(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	f := installFakeKeys(t)
	a, view := newSettingsRakko(t)
	f.fail["Ctrl+Alt+V"] = 1
	a.prefsFeature().RegisterShortcuts()
	if !a.prefsFeature().Busy(appprefs.ShortcutClipboard) || f.has("Ctrl+Alt+V") {
		t.Fatalf("the refused launch registration did not stick: busy=%v", a.prefsFeature().Busy(appprefs.ShortcutCapture))
	}
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("剪贴板搜索"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyV)
	view.Frame()
	if !f.has("Ctrl+Alt+V") {
		t.Fatal("recording the same combination did not retry it")
	}
	if a.prefsFeature().Busy(appprefs.ShortcutClipboard) {
		t.Fatal("the busy note survived the successful retry")
	}
	if a.settings.Shortcuts.Clipboard != settings.DefaultShortcutClipboard {
		t.Fatalf("the retry changed the saved value: %q", a.settings.Shortcuts.Clipboard)
	}
}

// A save that fails releases only the keys it claimed and leaves the file's
// shortcut registered, so the three places still agree afterwards.
func TestShortcutSaveFailureReleasesOnlyTheNewKeys(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	a.dataDir = filepath.Join(t.TempDir(), "gone") // settings.json cannot be written
	f.fail["Ctrl+Alt+Space"] = 1                   // and the old keys are taken meanwhile
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	view.Frame()
	if a.settings.Shortcuts.Toggle != settings.DefaultShortcutToggle {
		t.Fatalf("the unsaved combination was kept in memory: %q", a.settings.Shortcuts.Toggle)
	}
	if f.has("Ctrl+Alt+K") {
		t.Fatal("the unsaved combination stayed registered")
	}
	if f.has("Ctrl+Alt+Space") {
		t.Fatal("a restore the system refused was reported as held")
	}
	if !a.prefsFeature().Busy(appprefs.ShortcutToggle) {
		t.Fatal("the failed save was not reported on the row")
	}
	// With the file writable again, recording the same saved value claims
	// it: a value the system does not hold is never reported as success
	// without being registered.
	a.dataDir = t.TempDir()
	os.WriteFile(filepath.Join(a.dataDir, settings.FileName), []byte(`{}`), 0o600)
	a.settings.Shortcuts.Toggle = settings.DefaultShortcutToggle
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Key(ui.Ctrl|ui.Alt, ui.KeySpace)
	view.Frame()
	if !f.has("Ctrl+Alt+Space") || a.prefsFeature().Busy(appprefs.ShortcutToggle) {
		t.Fatalf("the retry did not claim the combination: %v busy=%v", f.regs, a.prefsFeature().Busy(appprefs.ShortcutCapture))
	}
}

// Launch registers what settings.json holds, including a cleared shortcut,
// and keeps a refused one on its row instead of stopping.
func TestRegisterShortcutsAtLaunch(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	f := installFakeKeys(t)
	f.fail["Ctrl+Alt+O"] = 1

	a := &rakko{settings: settings.Default()}
	a.settings.Shortcuts.Clipboard = ""
	a.settings.Shortcuts.Tray = "Ctrl+Alt+T"
	a.prefsFeature().RegisterShortcuts()
	if !f.has("Ctrl+Alt+Space") || !f.has("Ctrl+Alt+T") || f.has("Ctrl+Alt+O") {
		t.Fatalf("registry %v", f.regs)
	}
	if !a.prefsFeature().Busy(appprefs.ShortcutCapture) || a.prefsFeature().Busy(appprefs.ShortcutClipboard) {
		t.Fatalf("busy flags = %v", a.prefsFeature().Busy(appprefs.ShortcutCapture))
	}
}

// 「打开托盘」 puts the panel on the 托盘 page: it opens a closed rakko, grows
// the overview, and switches a panel that sits on another page.
func TestOpenTrayShortcutShowsTheTrayPage(t *testing.T) {
	a, _ := levelRakko(t)
	a.visible = false
	openTray := a.ShortcutAction(appprefs.ShortcutOpenTray)
	openTray()
	if !a.visible || a.currentLevel() != 2 || a.currentPage().id() != pageTray {
		t.Fatalf("open from closed: visible=%v level=%d page=%v",
			a.visible, a.currentLevel(), a.currentPage().id())
	}
	a.setTab(pageClipboard)
	if a.currentPage().id() != pageClipboard {
		t.Fatalf("the test did not switch pages: %v", a.currentPage().id())
	}
	openTray()
	if a.currentPage().id() != pageTray {
		t.Fatalf("open on 托盘 left the panel on %v", a.currentPage().id())
	}
	// The action the shortcut kind runs is this one.
	openTray()
	if a.currentPage().id() != pageTray {
		t.Fatalf("the shortcut left the panel on %v", a.currentPage().id())
	}
}

// 检查更新 is the About page's one check action: it runs the same check the
// menu runs, and it is locked while one runs or when this copy cannot update.
func TestSettingsAboutUpdateButton(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	// A build that can check: production, with an enabled updater and a
	// stubbed check. The window factory returns nil, so the manual check's
	// progress face runs as a headless mark instead of a real window.
	origSeams := launchSeams.UpdateSeams
	var calls int
	seamsFor := func(enabled bool) func() appupdate.Seams {
		return func() appupdate.Seams {
			seams := appupdate.DefaultSeams()
			seams.Enabled = func() bool { return enabled }
			seams.Check = func(ctx context.Context) (*mygo.Update, error) { calls++; return nil, nil }
			seams.MakeWindow = func() *mygo.Window { return nil }
			// The check runs on this goroutine: the click returns only
			// after the stubbed check and its main-thread dispatch have
			// both run, so the count is settled and nothing races.
			seams.GoWork = func(fn func()) { fn() }
			seams.DispatchMain = func(fn func()) { fn() }
			return seams
		}
	}
	launchSeams.UpdateSeams = seamsFor(true)
	t.Cleanup(func() { launchSeams.UpdateSeams = origSeams })

	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "关于")
	if err := view.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if calls != 1 {
		t.Fatalf("检查更新 did not start a check: calls=%d", calls)
	}

	// A check in flight locks the button: the click that just worked does
	// nothing now. A disabled control keeps its place in the tree, so the
	// tester still finds it; it just takes no click.
	a.updateFeature().SetFixtureForTest(appupdate.Fixture{Checking: true})
	view.Frame()
	_ = view.Click("检查更新")
	view.Frame()
	if calls != 1 {
		t.Fatalf("检查更新 started a second check while one was running: calls=%d", calls)
	}
	a.updateF = nil

	// So does a copy that cannot update, before any check can run.
	launchSeams.UpdateSeams = seamsFor(false)
	a.repaintPrefs()
	view.Frame()
	_ = view.Click("检查更新")
	view.Frame()
	if calls != 1 {
		t.Fatalf("a copy that cannot update still ran a check: calls=%d", calls)
	}
}

func TestRegisterShortcutsCoversNewKinds(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	f := installFakeKeys(t)
	a := &rakko{settings: settings.Default()}
	accs := map[appprefs.ShortcutKind]string{
		appprefs.ShortcutPlayPause: "Ctrl+Alt+P", appprefs.ShortcutPrevious: "Ctrl+Alt+Left",
		appprefs.ShortcutNext: "Ctrl+Alt+Right", appprefs.ShortcutTools: "Ctrl+Alt+G",
		appprefs.ShortcutUsage: "Ctrl+Alt+U", appprefs.ShortcutAwake: "Ctrl+Alt+W",
		appprefs.ShortcutNote: "Ctrl+Alt+N", appprefs.ShortcutPet: "Ctrl+Alt+E",
		appprefs.ShortcutAppSwitch: "Ctrl+Alt+J",
	}
	for k, acc := range accs {
		*k.Field(&a.settings.Shortcuts) = acc
	}
	a.prefsFeature().RegisterShortcuts()
	for k, acc := range accs {
		if !f.has(acc) || a.prefsFeature().Held(k) != acc {
			t.Fatalf("%v: registered=%v held=%q, want %q", k, f.has(acc), a.prefsFeature().Held(k), acc)
		}
	}
	for _, acc := range []string{"Ctrl+Alt+Space", "Ctrl+Alt+V", "Ctrl+Alt+O"} {
		if !f.has(acc) {
			t.Fatalf("the launch registration dropped %q: %v", acc, f.regs)
		}
	}
	a.prefsFeature().SuspendShortcuts()
	for k, acc := range accs {
		if f.has(acc) || a.prefsFeature().Held(k) != "" {
			t.Fatalf("%v stayed registered while recording", k)
		}
	}
	a.prefsFeature().RestoreShortcuts()
	for k, acc := range accs {
		if !f.has(acc) || a.prefsFeature().Held(k) != acc {
			t.Fatalf("%v was not restored: %v", k, f.regs)
		}
	}
}

// A recorded combination on one of the new rows lands in settings.json,
// registers at once and shows on the row.
func TestRecordingANewShortcutSavesAndRegisters(t *testing.T) {
	a, view, f := shortcutRakko(t)
	openSettingsPage(t, view, "快捷键")
	if err := view.Click(locales.In("").SettingsShortcutPlayPause()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutPlayPause {
		t.Fatalf("the row did not start recording: %v", a.prefsFeature().Recording())
	}
	view.Key(ui.Ctrl|ui.Alt, ui.KeyP)
	view.Frame()
	if got := a.settings.Shortcuts.PlayPause; got != "Ctrl+Alt+P" {
		t.Fatalf("saved play/pause = %q", got)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.Shortcuts.PlayPause != "Ctrl+Alt+P" {
		t.Fatalf("settings.json playPause = %q, %v", saved.Shortcuts.PlayPause, err)
	}
	if !f.has("Ctrl+Alt+P") {
		t.Fatalf("the recorded combination is not registered: %v", f.regs)
	}
}

// The three transport shortcuts reach the player with their own command,
// through the same channel the home player's buttons use.
func TestPlayerShortcutsSendTransportCommands(t *testing.T) {
	orig := launchSeams.PlayerShortcut
	var got []platform.NowPlayingCommand
	launchSeams.PlayerShortcut = func(_ *rakko, cmd platform.NowPlayingCommand) { got = append(got, cmd) }
	t.Cleanup(func() { launchSeams.PlayerShortcut = orig })

	f := installFakeKeys(t)
	a := &rakko{settings: settings.Default()}
	a.settings.Shortcuts.PlayPause, a.settings.Shortcuts.Previous, a.settings.Shortcuts.Next =
		"Ctrl+Alt+P", "Ctrl+Alt+Left", "Ctrl+Alt+Right"
	a.prefsFeature().RegisterShortcuts()
	for _, acc := range []string{"Ctrl+Alt+P", "Ctrl+Alt+Left", "Ctrl+Alt+Right"} {
		f.press(acc)
	}
	if !slices.Equal(got, []platform.NowPlayingCommand{platform.NPPlayPause, platform.NPPrevious, platform.NPNext}) {
		t.Fatalf("commands = %v", got)
	}
}

// 打开工具页 opens the panel on the tools page; 打开 AI 用量 opens its page
// while the feature is on, and the Settings page that turns it on while off.
func TestPageShortcutsOpenTheirPages(t *testing.T) {
	f := installFakeKeys(t)
	a, _ := levelRakko(t)
	a.settings.Shortcuts.Tools = "Ctrl+Alt+G"
	a.prefsFeature().RegisterShortcuts()
	a.visible = false
	f.press("Ctrl+Alt+G")
	if !a.visible || a.currentLevel() != 2 || a.currentPage().id() != pageTools {
		t.Fatalf("tools shortcut: visible=%v level=%d page=%v",
			a.visible, a.currentLevel(), a.currentPage().id())
	}

	// A fresh registry: the fixture rakko's own launch registration must
	// not share the previous rakko's combinations.
	usage := installFakeKeys(t)
	fx := newUsageShell(t, true)
	fx.a.settings.Shortcuts.Usage = "Ctrl+Alt+U"
	fx.a.prefsFeature().RegisterShortcuts()
	fx.a.visible, fx.a.level, fx.a.tab = true, 2, pageTray
	usage.press("Ctrl+Alt+U")
	if got := fx.a.currentPage().id(); got != pageUsage {
		t.Fatalf("usage shortcut landed on %v", got)
	}

	// Off: the page is not on the ear bar, so the shortcut opens the
	// Settings page that turns it on instead of landing on the tray.
	offReg := installFakeKeys(t)
	opened := false
	off, _ := newSettingsRakko(t)
	off.prefsFeature().SetOpenForTest(func() { opened = true })
	off.settings.Shortcuts.Usage = "Ctrl+Alt+U"
	off.prefsFeature().RegisterShortcuts()
	offReg.press("Ctrl+Alt+U")
	if !opened || off.prefsFeature().Page() != appprefs.PageAIUsage {
		t.Fatalf("disabled usage: opened=%v page=%v", opened, off.prefsFeature().Page())
	}
}

// 保持唤醒开 / 关 holds the same power assertion the card's tap does.
func TestAwakeShortcutTogglesTheHold(t *testing.T) {
	f := installFakeKeys(t)
	power := newFakePower()
	a := &rakko{settings: settings.Default()}
	mountAwake(a, newAwakeStub(power))
	a.awakeWidget().SetHost(a)
	a.settings.Shortcuts.Awake = "Ctrl+Alt+W"
	a.prefsFeature().RegisterShortcuts()
	f.press("Ctrl+Alt+W")
	if !a.awakeWidget().Active() || power.held() != 1 {
		t.Fatalf("the shortcut did not start the hold: active=%v held=%d", a.awakeWidget().Active(), power.held())
	}
	f.press("Ctrl+Alt+W")
	if a.awakeWidget().Active() || power.held() != 0 {
		t.Fatalf("a second press did not stop the hold: active=%v held=%d", a.awakeWidget().Active(), power.held())
	}
}

// 新建便利贴 writes a fresh empty note beside the current one and brings
// it to the window; the note it replaces keeps its text.
func TestNewNoteShortcutStartsANote(t *testing.T) {
	f := installFakeKeys(t)
	a := &rakko{dataDir: t.TempDir(), settings: settings.Default()}
	n := a.noteSession()
	if n == nil {
		t.Fatal("no note session")
	}
	oldID := n.ID()
	n.SetDraft("旧笔记\n")
	if err := n.Flush(); err != nil {
		t.Fatal(err)
	}
	origFront := launchSeams.OpenNoteFront
	opened := false
	launchSeams.OpenNoteFront = func(*appnote.Feature) bool { opened = true; return true }
	t.Cleanup(func() { launchSeams.OpenNoteFront = origFront })

	a.settings.Shortcuts.Note = "Ctrl+Alt+N"
	a.prefsFeature().RegisterShortcuts()
	f.press("Ctrl+Alt+N")
	if !opened {
		t.Fatal("the shortcut did not bring the new note up")
	}
	if a.note.ID() == oldID {
		t.Fatal("the shortcut kept editing the old note")
	}
	if got, _ := os.ReadFile(filepath.Join(a.dataDir, "notes", oldID+".md")); string(got) != "旧笔记\n" {
		t.Fatalf("the old note = %q", got)
	}
	docs, err := note.Docs(a.dataDir)
	if err != nil || len(docs) != 2 {
		t.Fatalf("notes after the shortcut = %d, %v", len(docs), err)
	}
	if a.note.Text() != "" || a.note.Draft() != "" {
		t.Fatalf("the new note is not empty: %q", a.note.Text())
	}
}

// The page groups the rows by what they act on and shows every new row
// unset on a fresh install.
func TestShortcutPageGroupsTheRows(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	_, view := newSettingsRakko(t)
	openSettingsPage(t, view, "快捷键")
	l := locales.In("")
	if !view.HasText(l.SettingsKeysGlobalGroup()) {
		t.Fatalf("the page lacks %q; texts %v", l.SettingsKeysGlobalGroup(), view.Texts())
	}
	for _, want := range []string{
		l.SettingsShortcutPlaybackGroup(), l.SettingsShortcutToolsGroup(),
		l.SettingsShortcutPlayPause(), l.SettingsShortcutPrevious(), l.SettingsShortcutNext(),
		l.SettingsShortcutTools(), l.SettingsShortcutUsage(), l.SettingsShortcutAwake(),
		l.SettingsShortcutNewNote(), l.SettingsShortcutPet(),
	} {
		if !view.HasText(want) {
			t.Fatalf("the page lacks %q; texts %v", want, view.Texts())
		}
	}
	if !view.HasText(l.SettingsShortcutNoShortcut()) {
		t.Fatalf("an unset row does not say %q; texts %v", l.SettingsShortcutNoShortcut(), view.Texts())
	}
}

// A page shortcut is a switch: the second press on the page the panel
// already shows folds the panel away; any other state opens or switches.
func TestPageShortcutsToggleTheirPage(t *testing.T) {
	cases := []struct {
		name  string
		kind  appprefs.ShortcutKind
		page  pageID
		build func(t *testing.T) *rakko
	}{
		{"tray", appprefs.ShortcutOpenTray, pageTray, func(t *testing.T) *rakko {
			a, _ := levelRakko(t)
			return a
		}},
		{"tools", appprefs.ShortcutTools, pageTools, func(t *testing.T) *rakko {
			a, _ := levelRakko(t)
			return a
		}},
		{"usage", appprefs.ShortcutUsage, pageUsage, func(t *testing.T) *rakko {
			fx := newUsageShell(t, true)
			return fx.a
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.build(t)
			a.visible, a.level = false, 0
			run := a.ShortcutAction(tc.kind)

			run()
			if !a.visible || a.currentLevel() != 2 || a.currentPage().id() != tc.page {
				t.Fatalf("open from closed: visible=%v level=%d page=%v", a.visible, a.currentLevel(), a.currentPage().id())
			}
			run()
			if a.visible {
				t.Fatalf("the second press did not fold the panel on %v", tc.page)
			}

			// From another page it switches rather than folds.
			run()
			other := pageTray
			if tc.page == pageTray {
				other = pageClipboard
			}
			a.setTab(other)
			if a.currentPage().id() != other {
				t.Fatalf("the test did not switch pages: %v", a.currentPage().id())
			}
			run()
			if !a.visible || a.currentPage().id() != tc.page {
				t.Fatalf("from %v: visible=%v page=%v", other, a.visible, a.currentPage().id())
			}
		})
	}
}

// The clipboard search has no window in a headless rakko, so its toggle is
// driven from the states it changes: the search bar opens it, the page
// folds it with or without a query, and another page switches to it.
func TestClipboardShortcutTogglesItsPage(t *testing.T) {
	a, _ := levelRakko(t)
	a.visible, a.level, a.tab = true, 1, pageClipboard
	run := a.ShortcutAction(appprefs.ShortcutClipboard)
	run()
	if !a.visible || a.currentLevel() != 2 || a.currentPage().id() != pageClipboard {
		t.Fatalf("the search bar did not open the clipboard page: visible=%v level=%d page=%v",
			a.visible, a.currentLevel(), a.currentPage().id())
	}
	a.search = "报告"
	run()
	if a.visible {
		t.Fatal("a second press on the clipboard page did not fold while searching")
	}
	a.visible, a.level, a.tab = true, 2, pageTray
	run()
	if !a.visible || a.currentPage().id() != pageClipboard {
		t.Fatalf("from the tray: visible=%v page=%v", a.visible, a.currentPage().id())
	}
}

// While AI 用量 is off the page is not in the panel: both presses open the
// Settings page that turns it on.
func TestUsageShortcutStaysOnSettingsWhileDisabled(t *testing.T) {
	a, _ := newSettingsRakko(t)
	opened := 0
	a.prefsFeature().SetOpenForTest(func() { opened++ })
	a.visible, a.level, a.tab = true, 2, pageTray
	run := a.ShortcutAction(appprefs.ShortcutUsage)
	run()
	run()
	if opened != 2 || a.prefsFeature().Page() != appprefs.PageAIUsage {
		t.Fatalf("disabled usage: opened=%d page=%v", opened, a.prefsFeature().Page())
	}
}

// The row's × unbinds the shortcut without starting a recording: the keys
// leave the registry, settings.json holds "", and the other shortcuts stay.
func TestShortcutClearButtonUnbinds(t *testing.T) {
	a, view, f := shortcutRakko(t)
	l := locales.In("")
	openSettingsPage(t, view, "快捷键")

	// No pointer on the row: the × is not built, so nothing to click.
	view.MoveTo(ui.Point{X: 4, Y: appprefs.DefaultHeight / 2})
	view.Frame()
	if _, ok := view.Find(l.SettingsShortcutClear()); ok {
		t.Fatal("the × showed without hovering the row")
	}

	row, ok := view.Find("显示 / 收起")
	if !ok {
		t.Fatalf("the toggle row did not draw: %v", view.Texts())
	}
	view.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	view.Frame()
	if _, ok := view.Find(l.SettingsShortcutClear()); !ok {
		t.Fatalf("hovering the set row did not show ×: %v", view.Texts())
	}
	if err := view.Click(l.SettingsShortcutClear()); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("the × started a recording instead of clearing")
	}
	if got := a.settings.Shortcuts.Toggle; got != "" {
		t.Fatalf("cleared toggle = %q, want empty", got)
	}
	if f.has(settings.DefaultShortcutToggle) {
		t.Fatalf("clearing left the keys registered: %v", f.regs)
	}
	if !f.has(settings.DefaultShortcutClipboard) || !f.has(settings.DefaultShortcutCapture) {
		t.Fatalf("clearing took the other shortcuts down: %v", f.regs)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.Shortcuts.Toggle != "" {
		t.Fatalf("settings.json toggle = %q, %v", saved.Shortcuts.Toggle, err)
	}
}

// While a row records, the capture layer owns the pointer: its hit test
// clears the row's shortcut (not cancel the recording), so the saved value
// and the registry lose the keys.
func TestShortcutClearWhileRecording(t *testing.T) {
	a, view, f := shortcutRakko(t)
	l := locales.In("")
	openSettingsPage(t, view, "快捷键")
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutToggle {
		t.Fatalf("the row did not start recording: %v", a.prefsFeature().Recording())
	}
	if !view.HasText(l.SettingsShortcutRecording()) || !view.HasText(l.SettingsShortcutClearHint()) {
		t.Fatalf("the recording row lacks its hint: %v", view.Texts())
	}
	clear, ok := view.Find(l.SettingsShortcutClear())
	if !ok {
		t.Fatalf("the recording row did not show ×: %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: clear.X + clear.W/2, Y: clear.Y + clear.H/2})
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutNone {
		t.Fatal("the × left the row recording")
	}
	if got := a.settings.Shortcuts.Toggle; got != "" {
		t.Fatalf("the × did not clear the saved toggle: %q", got)
	}
	if f.has(settings.DefaultShortcutToggle) {
		t.Fatalf("the × left the keys registered: %v", f.regs)
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.Shortcuts.Toggle != "" {
		t.Fatalf("settings.json toggle = %q, %v", saved.Shortcuts.Toggle, err)
	}
}

// Unbinding every default shortcut writes "" for each: a reload keeps them
// empty instead of reviving the defaults, and no key stays registered.
func TestShortcutClearAllDefaultsPersist(t *testing.T) {
	a, _, f := shortcutRakko(t)
	defaults := map[appprefs.ShortcutKind]string{
		appprefs.ShortcutToggle:     settings.DefaultShortcutToggle,
		appprefs.ShortcutClipboard:  settings.DefaultShortcutClipboard,
		appprefs.ShortcutCapture:    settings.DefaultShortcutCapture,
		appprefs.ShortcutScreenshot: settings.DefaultShortcutScreenshot,
	}
	for k := range defaults {
		a.prefsFeature().ClearShortcut(k)
	}
	if a.settings.Shortcuts.Toggle != "" || a.settings.Shortcuts.Clipboard != "" ||
		a.settings.Shortcuts.Capture != "" || a.settings.Shortcuts.Screenshot != "" {
		t.Fatalf("cleared shortcuts returned to defaults: %+v", a.settings.Shortcuts)
	}
	for k, acc := range defaults {
		if f.has(acc) {
			t.Errorf("kind %d still holds %q: %v", k, acc, f.regs)
		}
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Shortcuts.Toggle != "" || saved.Shortcuts.Clipboard != "" ||
		saved.Shortcuts.Capture != "" || saved.Shortcuts.Screenshot != "" {
		t.Fatalf("a reload revived cleared shortcuts: %+v", saved.Shortcuts)
	}
}

// An unset row recording has nothing to clear: it shows 按下组合键 alone,
// with no ⌫ 清除 and no ×, while a set row keeps both.
func TestShortcutUnsetRecordingHasNoClearHint(t *testing.T) {
	a, view, _ := shortcutRakko(t)
	l := locales.In("")
	openSettingsPage(t, view, "快捷键")
	a.prefsFeature().ClearShortcut(appprefs.ShortcutToggle)
	view.Frame()
	if err := view.Click("显示 / 收起"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.prefsFeature().Recording() != appprefs.ShortcutToggle {
		t.Fatalf("the unset row did not start recording: %v", a.prefsFeature().Recording())
	}
	if !view.HasText(l.SettingsShortcutRecording()) {
		t.Fatalf("the recording row lost its main hint: %v", view.Texts())
	}
	if view.HasText(l.SettingsShortcutClearHint()) {
		t.Fatalf("an unset row offered ⌫ 清除: %v", view.Texts())
	}
	if _, ok := view.Find(l.SettingsShortcutClear()); ok {
		t.Fatal("an unset recording row showed ×")
	}
}
