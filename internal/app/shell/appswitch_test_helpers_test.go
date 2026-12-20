//go:build darwin

package shell

// Shell fixtures for the app switcher's integration tests: a closed headless
// shell with the wing geometry, and a stubbed app world whose seams answer
// from maps. The mode's own model tests live in internal/app/appswitch.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appswitch "rakko/internal/app/appswitch"
	appcompanion "rakko/internal/app/companion"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// appSwitchRakko is a closed headless rakko on a 2560-wide display whose
// geometry is enough for the wing math: notch anchor 180 × 32 at (600,0).
func appSwitchRakko(t *testing.T) *rakko {
	t.Helper()
	a := &rakko{
		level:  2,
		notchX: 600,
		notchY: 0,
		notchW: 180,
		notchH: 32,
		x:      410,
		y:      0,
	}
	a.frame = mygo.Rectangle{X: 410, Y: 0, Width: 1000, Height: 70}
	a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 2560, Height: 1415}
	a.dispBounds = a.dispWork
	a.settings = settings.Default()
	return a
}

type appsStub struct {
	headless      bool
	running       []platform.RunningApp
	paths         map[string]string
	names         map[string]string
	installed     []mygo.InstalledApp
	installErr    error
	installedFunc func() ([]mygo.InstalledApp, error)
	activated     []int
	opened        []string
	actOK         map[int]bool
	openErr       error
	reopened      []string
	reopenErr     map[string]bool
	reg           map[string]func()
	regErr        map[string]error
}

// stubApps installs the world on a fresh feature built on a.
func stubApps(t *testing.T, a *rakko, s *appsStub) {
	t.Helper()
	seams := appswitch.DefaultSeams()
	seams.RunningApps = func() []platform.RunningApp { return s.running }
	seams.AppPath = func(id string) string { return s.paths[id] }
	seams.AppName = func(id string) string { return s.names[id] }
	seams.InstalledApps = func() ([]mygo.InstalledApp, error) {
		if s.installedFunc != nil {
			return s.installedFunc()
		}
		return s.installed, s.installErr
	}
	seams.OpenPath = func(path string) error {
		s.opened = append(s.opened, path)
		return s.openErr
	}
	seams.ReopenApp = func(bundleID string) bool {
		s.reopened = append(s.reopened, bundleID)
		return !s.reopenErr[bundleID]
	}
	seams.DispatchMain = mygo.RunOnMain
	if s.reg == nil {
		s.reg = map[string]func(){}
	}
	oldReg, oldUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	launchSeams.RegisterKey = func(acc string, fn func()) error {
		if err := s.regErr[acc]; err != nil {
			return err
		}
		s.reg[acc] = fn
		return nil
	}
	launchSeams.UnregisterKey = func(acc string) { delete(s.reg, acc) }
	t.Cleanup(func() { launchSeams.RegisterKey, launchSeams.UnregisterKey = oldReg, oldUnreg })
	launchSeams.AppSwitchSeams = func() appswitch.Seams { return seams }
	a.appsF = appswitch.NewWithSeams(a, seams)
}

func pinned(a *rakko) []string {
	if a.settings.PinnedApps == nil {
		return nil
	}
	return *a.settings.PinnedApps
}

// petTestRakko is the headless shell with the otter's artwork in place and
// its window stubbed: the shortcut test drives the real feature state.
func petTestRakko(t *testing.T) *rakko {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rakko-otter_pet_idle_v001.png"), testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	old := launchSeams.CompanionSeams
	launchSeams.CompanionSeams = func() appcompanion.Seams {
		seams := old()
		seams.OtterDir = func() string { return dir }
		seams.NewWindow = func(string, mygo.Rectangle, func(*ui.Context)) *mygo.Window { return nil }
		return seams
	}
	t.Cleanup(func() {
		launchSeams.CompanionSeams = old
	})

	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{store: s, dataDir: t.TempDir(), settings: settings.Default()}
	withPinDisplays(t, pinTestDisplays)
	return a
}

// TestPetShortcutShowsAndHidesTheOtter: 放出 / 收回海獭 toggles the same
// switch the tray menu carries.
func TestPetShortcutShowsAndHidesTheOtter(t *testing.T) {
	f := installFakeKeys(t)
	a := petTestRakko(t)
	a.settings.Pet.Shown = false
	a.settings.Shortcuts.Pet = "Ctrl+Alt+E"
	a.prefsFeature().RegisterShortcuts()
	f.press("Ctrl+Alt+E")
	if !a.settings.Pet.Shown || !a.companionFeature().Visible() {
		t.Fatalf("the shortcut did not show the otter: shown=%v pet=%v", a.settings.Pet.Shown, a.companionFeature().Visible())
	}
	f.press("Ctrl+Alt+E")
	if a.settings.Pet.Shown || a.companionFeature().Visible() {
		t.Fatalf("a second press did not hide it: shown=%v pet=%v", a.settings.Pet.Shown, a.companionFeature().Visible())
	}
}
