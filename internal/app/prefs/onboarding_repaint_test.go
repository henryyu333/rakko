//go:build darwin

package prefs

// The guide is drawn on the notch panel, not in the Settings window: every
// step change and every move state must repaint the panel even when the
// Settings window was never opened.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rakko/internal/settings"
)

type repaintHost struct {
	Host
	settings      settings.Settings
	invalidations int
}

func (h *repaintHost) Settings() settings.Settings { return h.settings }

func (h *repaintHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	mutate(&h.settings)
	return true
}

func (h *repaintHost) InvalidatePanel() { h.invalidations++ }

func (h *repaintHost) PanelVisible() bool { return false }
func (h *repaintHost) PanelLevel() int    { return 2 }
func (h *repaintHost) CurrentTab() string { return PageID }
func (h *repaintHost) ShotActive() bool   { return false }
func (h *repaintHost) OCRScanning() bool  { return false }
func (h *repaintHost) RegisterKey(string, func()) error {
	return nil
}
func (h *repaintHost) UnregisterKey(string) {}
func (h *repaintHost) ProductName() string  { return "Rakko" }

func onboardingRepaintFeature(t *testing.T) (*Feature, *repaintHost) {
	t.Helper()
	h := &repaintHost{settings: settings.Default()}
	h.settings.Onboarding.Pending = true
	f := NewWithSeams(h, Sections{}, DefaultSeams())
	f.onb = &Onboarding{f: f, Origin: OriginInstalled}
	return f, h
}

func TestOnboardingRepaintsWithoutTheSettingsWindow(t *testing.T) {
	f, h := onboardingRepaintFeature(t)
	if f.win != nil {
		t.Fatal("the fixture unexpectedly has a Settings window")
	}
	f.Guide().GoTo(1)
	if h.invalidations != 1 {
		t.Fatalf("GoTo repainted the panel %d times, want 1", h.invalidations)
	}
	f.OnboardingDone()
	if h.invalidations != 2 {
		t.Fatalf("OnboardingDone repainted the panel %d times, want 2", h.invalidations)
	}
}

func TestOnboardingMoveRepaintsWithoutTheSettingsWindow(t *testing.T) {
	bundle := func(t *testing.T) (exe, apps string) {
		t.Helper()
		tmp := t.TempDir()
		exe = filepath.Join(tmp, "Rakko.app", "Contents", "MacOS", "rakko")
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		apps = filepath.Join(tmp, "Applications")
		if err := os.MkdirAll(apps, 0o755); err != nil {
			t.Fatal(err)
		}
		return exe, apps
	}

	t.Run("unreadable bundle", func(t *testing.T) {
		f, h := onboardingRepaintFeature(t)
		f.seams.MoveExecutable = func() (string, error) { return "", errors.New("no bundle") }
		f.onboardingMove()
		if h.invalidations != 1 {
			t.Fatalf("the failed probe repainted the panel %d times, want 1", h.invalidations)
		}
	})

	t.Run("moving and moved", func(t *testing.T) {
		f, h := onboardingRepaintFeature(t)
		exe, apps := bundle(t)
		done := make(chan struct{})
		f.seams.MoveExecutable = func() (string, error) { return exe, nil }
		f.seams.MoveApplicationsDir = func() string { return apps }
		f.seams.MoveCopyOnly = func(string) bool { return false }
		f.seams.MoveDispatch = func(fn func()) { fn(); close(done) }
		f.seams.MoveAfterFunc = func(time.Duration, func()) Timer { return nil }
		f.onboardingMove()
		<-done
		if h.invalidations != 2 {
			t.Fatalf("moving and moved repainted the panel %d times, want 2", h.invalidations)
		}
		if !f.Guide().Moved {
			t.Fatal("the guide did not record the move")
		}
	})

	t.Run("copy failed", func(t *testing.T) {
		f, h := onboardingRepaintFeature(t)
		exe, _ := bundle(t)
		notDir := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		f.seams.MoveExecutable = func() (string, error) { return exe, nil }
		f.seams.MoveApplicationsDir = func() string { return notDir }
		f.seams.MoveCopyOnly = func(string) bool { return true }
		f.seams.MoveDispatch = func(fn func()) { fn(); close(done) }
		f.onboardingMove()
		<-done
		if h.invalidations != 2 {
			t.Fatalf("moving and failed repainted the panel %d times, want 2", h.invalidations)
		}
		if f.Guide().MoveErr == nil {
			t.Fatal("the guide did not record the copy failure")
		}
	})
}
