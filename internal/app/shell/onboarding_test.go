//go:build darwin

package shell

// The first-launch guide: where the bundle runs, the move that settles it in
// /Applications, the pending bit that survives restarts, the page that owns
// the panel while it is owed, and the permissions step that ends it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	appprefs "rakko/internal/app/prefs"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// onboardingRakko is a visible rakko on the guide's page with pending set and
// a temporary data directory, so no test touches a real install.
func onboardingRakko(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	stubKeys(t)
	a := &rakko{
		store: s, dataDir: t.TempDir(), level: 2, visible: true,
		settings: settings.Default(),
		appNames: map[string]string{},
	}
	a.settings.Onboarding = settings.OnboardingSettings{Pending: true, Step: appprefs.OnbStepIntro}
	o := a.prefsFeature().EnsureOnboarding()
	a.registerPage(newOnboardingPage(o))
	a.tab, a.tabFrom = pageOnboarding, pageOnboarding
	return a, newRealTester(a.view, float32(sheetW), float32(panelTestH))
}

// stubKeys keeps the global hotkeys out of a headless test.
func stubKeys(t *testing.T) {
	t.Helper()
	reg, unreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	launchSeams.RegisterKey = func(string, func()) error { return nil }
	launchSeams.UnregisterKey = func(string) {}
	t.Cleanup(func() { launchSeams.RegisterKey, launchSeams.UnregisterKey = reg, unreg })
}

func TestOnboardingResumesAfterTheStepItLeft(t *testing.T) {
	cases := []struct {
		name string
		exe  string
		step string
		want string
	}{
		{"a move still pending", "/Users/me/Downloads/Rakko.app/Contents/MacOS/rakko", appprefs.OnbStepMove, appprefs.OnbStepMove},
		{"the move was finished by a launch from Applications", "/Applications/Rakko.app/Contents/MacOS/rakko", appprefs.OnbStepMove, appprefs.OnbStepPerms},
		{"a saved permissions step", "/Applications/Rakko.app/Contents/MacOS/rakko", appprefs.OnbStepPerms, appprefs.OnbStepPerms},
		{"a saved try step from an earlier build", "/Applications/Rakko.app/Contents/MacOS/rakko", "try", appprefs.OnbStepPerms},
		{"a saved try step on a bundle that still has to move", "/Users/me/Downloads/Rakko.app/Contents/MacOS/rakko", "try", appprefs.OnbStepPerms},
		{"a fresh install", "/Applications/Rakko.app/Contents/MacOS/rakko", "", appprefs.OnbStepIntro},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			host := &rakko{settings: settings.Default(), dataDir: t.TempDir()}
			host.settings.Onboarding = settings.OnboardingSettings{Pending: true, Step: tt.step}
			seams := appprefs.DefaultSeams()
			seams.MoveExecutable = func() (string, error) { return tt.exe, nil }
			seams.MoveHome = func() (string, error) { return "/Users/me", nil }
			host.prefsFeature().SetSeamsForTest(seams)
			o := host.prefsFeature().EnsureOnboarding()
			if got := o.Current(); got != tt.want {
				t.Fatalf("resumed at %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOnboardingFinishAndSkipPersist(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(f *appprefs.Feature)
		hint string
	}{
		{"finish", (*appprefs.Feature).OnboardingFinish, "Rakko 已就绪"},
		{"skip", (*appprefs.Feature).OnboardingSkip, "随时点刘海呼出"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, _ := onboardingRakko(t)
			tt.run(a.prefsFeature())
			if a.settings.Onboarding.Pending {
				t.Fatal("the guide is still owed after it ended")
			}
			if a.settings.Onboarding.Step != "" {
				t.Fatalf("the step stayed at %q", a.settings.Onboarding.Step)
			}
			// The file says the same, so a restart never reopens it.
			saved, err := settings.Load(a.dataDir)
			if err != nil {
				t.Fatal(err)
			}
			if saved.Onboarding.Pending || saved.Onboarding.Step != "" {
				t.Fatalf("settings.json still owes the guide: %+v", saved.Onboarding)
			}
			if a.status != tt.hint {
				t.Fatalf("status = %q, want %q", a.status, tt.hint)
			}
		})
	}
}

// The guide writes nothing of its own into the data directory: no sample
// picture, no onboarding folder. Walking every step and finishing leaves
// only the settings file the app itself saves.
func TestOnboardingWritesNoFilesIntoTheDataDir(t *testing.T) {
	a, view := onboardingRakko(t)
	for i := range a.prefsFeature().Guide().Steps() {
		a.prefsFeature().Guide().GoTo(i)
		view.Frame()
		view.Frame()
	}
	a.prefsFeature().OnboardingFinish()
	var names []string
	err := filepath.WalkDir(a.dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == a.dataDir {
			return nil
		}
		names = append(names, d.Name())
		if d.IsDir() || strings.HasSuffix(d.Name(), ".png") {
			t.Errorf("the guide wrote %s into the data directory", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name != settings.FileName {
			t.Errorf("the data directory holds %q, want only %q", name, settings.FileName)
		}
	}
}

// The permissions step is the guide's last: 开始使用 — the button and ⏎ / →
// — retires the guide and folds the panel to the notch with the ready
// capsule on it.
func TestOnboardingPermsStepStartsUsing(t *testing.T) {
	t.Run("button", func(t *testing.T) {
		a, view := onboardingRakko(t)
		a.prefsFeature().Guide().GoTo(len(a.prefsFeature().Guide().Steps()) - 1)
		if !a.prefsFeature().Guide().Last() || a.prefsFeature().Guide().Current() != appprefs.OnbStepPerms {
			t.Fatalf("last step = %q, want %q", a.prefsFeature().Guide().Current(), appprefs.OnbStepPerms)
		}
		view.Frame()
		view.Frame()
		if !view.HasText("上一步") {
			t.Fatalf("上一步 is missing from the permissions step; texts %v", view.Texts())
		}
		if err := view.Click("开始使用"); err != nil {
			t.Fatalf("start using: %v", err)
		}
		if a.settings.Onboarding.Pending || a.settings.Onboarding.Step != "" {
			t.Fatalf("开始使用 left the guide owed: %+v", a.settings.Onboarding)
		}
		if a.status != "Rakko 已就绪" {
			t.Fatalf("status = %q, want the ready capsule", a.status)
		}
	})
	t.Run("key", func(t *testing.T) {
		a, _ := onboardingRakko(t)
		a.prefsFeature().Guide().Step = len(a.prefsFeature().Guide().Steps()) - 1
		a.prefsFeature().OnboardingKey("Enter")
		if a.settings.Onboarding.Pending || a.settings.Onboarding.Step != "" {
			t.Fatalf("⏎ left the guide owed: %+v", a.settings.Onboarding)
		}
		if a.status != "Rakko 已就绪" {
			t.Fatalf("status = %q, want the ready capsule", a.status)
		}
	})
}

func TestOnboardingPageOwnsEveryOpening(t *testing.T) {
	a, _ := onboardingRakko(t)
	a.visible, a.level = false, 1
	a.show(false)
	if a.currentLevel() != 2 || a.currentPage().id() != pageOnboarding {
		t.Fatalf("opening landed on level %d page %s, want the guide", a.currentLevel(), a.currentPage().id())
	}
	// Another page cannot take the panel while the guide is owed.
	a.setTab(pageTray)
	if a.currentPage().id() != pageOnboarding {
		t.Fatalf("the tray took over the panel: %s", a.currentPage().id())
	}
	// Esc on the guide skips it rather than backing out to a search bar.
	a.escape()
	if a.settings.Onboarding.Pending {
		t.Fatal("Esc did not skip the guide")
	}
	// Once it is done the panel opens normally again.
	a.visible, a.level = false, 1
	a.show(false)
	if a.currentPage().id() != pageTray {
		t.Fatalf("after the guide the panel opens on %s", a.currentPage().id())
	}
}

func TestOnboardingCapsuleStaysHiddenWhilePending(t *testing.T) {
	a, view := onboardingRakko(t)
	view.Frame()
	if a.fx.navK != 0 {
		t.Fatalf("the page capsule showed during the guide: navK=%v", a.fx.navK)
	}
	a.prefsFeature().OnboardingDone()
	view.Frame()
	if a.fx.navK != 1 {
		t.Fatalf("the capsule did not come back once the guide retired: navK=%v", a.fx.navK)
	}
}

func TestOnboardingPermissionRowAsksOnlyItsOwn(t *testing.T) {
	st, clk := stubPermissions(t)
	a, view := onboardingRakko(t)
	a.prefsFeature().Guide().GoTo(1) // the permissions step when installed
	if a.prefsFeature().Guide().Current() != appprefs.OnbStepPerms {
		t.Fatalf("step = %s, want the permissions", a.prefsFeature().Guide().Current())
	}
	view.Frame()
	view.Frame()
	if err := view.Click("辅助功能 · 刘海拖放保护"); err != nil {
		t.Fatalf("permission row: %v", err)
	}
	if st.axRequests != 1 || st.fdaRequests != 0 || st.scRequests != 0 {
		t.Fatalf("the row asked for more than itself: fda=%d ax=%d screen=%d", st.fdaRequests, st.axRequests, st.scRequests)
	}
	if a.prefsFeature().PermissionStage() != appprefs.PermissionWaiting {
		t.Fatalf("the walk did not start: stage %v", a.prefsFeature().PermissionStage())
	}
	st.ax = true
	clk.fireLast(t)
	if a.prefsFeature().PermissionStage() != appprefs.PermissionIdle {
		t.Fatalf("the single-row walk did not end: stage %v", a.prefsFeature().PermissionStage())
	}
}

func TestEnglishOnboardingPagesSayEnglishAndFit(t *testing.T) {
	a, view := onboardingRakko(t)
	a.locale = "en"
	view.SetLocale("en")
	drain := fitSink(t)
	for i := range a.prefsFeature().Guide().Steps() {
		a.prefsFeature().Guide().GoTo(i)
		view.Frame()
		drain() // the first frame of a step has no boxes to measure
		view.Frame()
		where := string(a.prefsFeature().Guide().Current())
		assertNoHan(t, where, view.Texts())
		assertPageFits(t, view, where, drain(), a.sheetTop())
	}
}

func TestOnboardingMoveKeySettlesTheBundle(t *testing.T) {
	tmp := t.TempDir()
	bundle := filepath.Join(tmp, "Downloads", appprefs.NewBundleName)
	exe := filepath.Join(bundle, "Contents", "MacOS", "Rakko")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	apps := filepath.Join(tmp, "Applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	a, _ := onboardingRakko(t)
	a.prefsFeature().Guide().Origin = appprefs.OriginDownloads
	a.prefsFeature().Guide().GoTo(1)
	if a.prefsFeature().Guide().Current() != appprefs.OnbStepMove {
		t.Fatalf("step = %s, want the move", a.prefsFeature().Guide().Current())
	}

	// The move runs off the main thread and hands its results back through
	// the dispatch seam; the test plays the main thread by pumping them.
	queue := make(chan func(), 8)
	var plan appprefs.RelaunchPlan
	opened, quit := false, false
	seams := appprefs.DefaultSeams()
	seams.MoveExecutable = func() (string, error) { return exe, nil }
	seams.MoveApplicationsDir = func() string { return apps }
	seams.MoveDispatch = func(fn func()) { queue <- fn }
	seams.MoveAfterFunc = func(_ time.Duration, fn func()) appprefs.Timer {
		fn()
		return &fakePermissionTimer{}
	}
	seams.RelaunchStart = func(p appprefs.RelaunchPlan) error { opened, plan = true, p; return nil }
	seams.RelaunchQuit = func() { quit = true }
	a.prefsFeature().SetSeamsForTest(seams)

	a.prefsFeature().OnboardingKey("Enter")
	deadline := time.After(10 * time.Second)
	for !quit {
		select {
		case fn := <-queue:
			fn()
		case <-deadline:
			t.Fatalf("the move never finished; moveErr=%v", a.prefsFeature().Guide().MoveErr)
		}
	}
	dest := filepath.Join(apps, appprefs.NewBundleName)
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("the bundle did not land: %v (moveErr=%v)", err, a.prefsFeature().Guide().MoveErr)
	}
	if !a.prefsFeature().Guide().Moved {
		t.Fatal("the guide does not know the move succeeded")
	}
	if !opened {
		t.Fatal("the move did not reopen the app")
	}
	if !strings.Contains(strings.Join(plan.Args, " "), dest) {
		t.Fatalf("the relaunch plan does not name the moved bundle: %+v", plan)
	}
	if a.settings.Onboarding.Step != appprefs.OnbStepPerms {
		t.Fatalf("the step was not persisted before the relaunch: %q", a.settings.Onboarding.Step)
	}
}

// A page that is no longer offered falls back to the tray: once the guide
// ends its page is disabled, and nothing may land on it.
func TestSetLevelPageNeverLandsOnADisabledPage(t *testing.T) {
	a, _ := onboardingRakko(t)
	a.visible, a.level = true, 1
	a.prefsFeature().OnboardingDone()
	a.setLevelPage(2, pageOnboarding)
	if a.currentLevel() != 2 || a.currentPage().id() != pageTray {
		t.Fatalf("landed on level %d page %s, want the tray", a.currentLevel(), a.currentPage().id())
	}
}

// → and ⏎ run the same action as the button: a move in flight is ignored,
// and once a grant needs the restart, the key restarts instead of moving
// the guide on.
func TestOnboardingKeyFollowsThePrimaryButton(t *testing.T) {
	t.Run("moving", func(t *testing.T) {
		a, _ := onboardingRakko(t)
		a.prefsFeature().Guide().Origin = appprefs.OriginDownloads
		a.prefsFeature().Guide().Step = 1
		a.prefsFeature().Guide().Moving = true
		a.prefsFeature().OnboardingKey("Enter")
		if a.prefsFeature().Guide().Step != 1 || a.prefsFeature().Guide().Moved {
			t.Fatalf("a move in flight answered Enter: step=%d moved=%v", a.prefsFeature().Guide().Step, a.prefsFeature().Guide().Moved)
		}
	})
	t.Run("relaunch", func(t *testing.T) {
		a, _ := onboardingRakko(t)
		seams := appprefs.DefaultSeams()
		seams.RelaunchExecutable = func() (string, error) { return "/tmp/Rakko", nil }
		seams.RelaunchStart = func(appprefs.RelaunchPlan) error { return nil }
		quit := false
		seams.RelaunchQuit = func() { quit = true }
		a.prefsFeature().SetSeamsForTest(seams)

		a.prefsFeature().SetPermissionStageForTest(appprefs.PermissionRelaunch)
		a.prefsFeature().OnboardingKey("Enter")
		if !quit {
			t.Fatal("Enter on the relaunch stage did not restart")
		}
	})
}

// TestStartupPanelShowsTheWindowsGuide: only a Windows first launch opens
// the panel on its own — a Windows return starts hidden, and macOS keeps its
// quiet first launch behind the menu bar. An explicit show always opens it.
func TestStartupPanelShowsTheWindowsGuide(t *testing.T) {
	for _, tc := range []struct {
		name    string
		show    bool
		windows bool
		guide   bool
		want    bool
	}{
		{"windows first launch opens the guide", false, true, true, true},
		{"windows return keeps the hidden shell", false, true, false, false},
		{"macOS first launch stays quiet", false, false, true, false},
		{"an explicit show opens the panel", true, false, false, true},
		{"an explicit show wins over a finished guide", true, true, false, true},
	} {
		if got := appprefs.StartupShowsPanel(tc.show, tc.windows, tc.guide); got != tc.want {
			t.Errorf("%s: appprefs.StartupShowsPanel(%v, %v, %v) = %v, want %v",
				tc.name, tc.show, tc.windows, tc.guide, got, tc.want)
		}
	}
}
