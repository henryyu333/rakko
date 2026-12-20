//go:build darwin

package companion

import (
	"os"
	"path/filepath"
	"testing"
)

// TestOtterImageDecodesOnce: the same name is decoded once and cached.
func TestOtterImageDecodesOnce(t *testing.T) {
	f := newTestHost()
	t.Cleanup(func() {
	})
	dir := t.TempDir()
	f.seams.OtterDir = func() string { return dir }
	// Write one real PNG under the expected name.
	if err := os.WriteFile(filepath.Join(dir, "shelfu-otter_ui_happy_v001.png"), testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}

	first := f.Image("happy")
	if first == nil {
		t.Fatal("the picture did not decode")
	}
	if second := f.Image("happy"); second != first {
		t.Fatal("the picture was decoded twice")
	}
	if f.Image("not-a-state") != nil {
		t.Fatal("an unknown state answered a picture")
	}
}

// TestOtterFindsBothInstalledPrefixes: both installed prefixes are handled
// by one loader, so a local install never needs a rename to show either
// family.
func TestOtterFindsBothInstalledPrefixes(t *testing.T) {
	f := newTestHost()
	t.Cleanup(func() {
	})
	dir := t.TempDir()
	f.seams.OtterDir = func() string { return dir }
	for _, name := range []string{"shelfu-otter_ui_neutral_v001.png", "rakko-otter_pet_idle_v001.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), testPNGBytes(t), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if f.Image(otterNeutral) == nil {
		t.Fatal("the legacy-prefix bust did not decode")
	}
	if f.ArtAvailable() == false {
		t.Fatal("the rakko- pet pose did not decode")
	}
}
