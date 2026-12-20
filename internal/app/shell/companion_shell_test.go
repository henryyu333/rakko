//go:build darwin

package shell

// The otter's shell-side behaviours: the 收进刘海 pill on the closed
// shell's peek, and the drop path through the real tray receive. The state
// machine itself is tested in internal/app/companion.

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	appcompanion "rakko/internal/app/companion"
)

// TestPetStowPeekDrawsThePill: carrying the otter to the notch grows the
// same pill a card gets there, saying 松开收进刘海 — the release reads the
// same zone, so the affordance must always be the pill it acts on.
func TestPetStowPeekDrawsThePill(t *testing.T) {
	a := motionWindow()
	a.hasNotch = true
	a.companionFeature().SetReturningForTest(true)
	a.peeking = true
	a.peekProgress, a.peekFrom = 1, 1
	view := ui.NewTester(a.view, sheetW, panelTestH)
	view.Frame()
	if !view.HasText("松开收进刘海") {
		t.Fatalf("the stow pill is not up while the otter is held at the notch; texts %v", view.Texts())
	}
	if a.fx.peekKind != peekPetStow {
		t.Fatalf("peek kind = %v, want the stow pill", a.fx.peekKind)
	}
	if w, h := a.peekSize(); w < float32(max(180, a.notchW))+dropPillExtraW || h <= float32(32) {
		t.Fatalf("stow peek is %v×%v, want the drop pill's shape", w, h)
	}
	// The release outside the zone clears it.
	a.companionFeature().SetReturningForTest(false)
	a.peeking = false
}

// TestPetReceiveCatchesIntoTheTray: files dropped on the otter land in the
// tray through the same path a drop on the notch takes, and the otter holds
// them for a moment. The transfer is built the way a file drag offers it.
func TestPetReceiveCatchesIntoTheTray(t *testing.T) {
	a := petTestRakko(t)
	a.companionFeature().Start()
	if !a.companionFeature().Visible() {
		t.Fatal("the otter did not start")
	}
	if len(a.store.Items) != 0 {
		t.Fatalf("the store starts with %d items", len(a.store.Items))
	}
	p := filepath.Join(t.TempDir(), "照片.png")
	if err := os.WriteFile(p, testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	u := (&url.URL{Scheme: "file", Path: p}).String()
	a.companionFeature().Receive(transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, []byte(u)))))
	if len(a.store.Items) != 1 {
		t.Fatalf("the tray holds %d items after the drop, want 1", len(a.store.Items))
	}
	if pose := a.companionFeature().Pose(time.Now(), false); pose != appcompanion.PetCaught {
		t.Fatalf("the otter did not hold what it caught: pose %q", pose)
	}
}

// TestPetOwnDragIsNotCaught: a drop from our own tray is already here — it
// is neither re-added at the front nor played as a catch.
func TestPetOwnDragIsNotCaught(t *testing.T) {
	a := petTestRakko(t)
	a.companionFeature().Start()
	p := filepath.Join(t.TempDir(), "自己的.png")
	if err := os.WriteFile(p, testPNGBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	u := (&url.URL{Scheme: "file", Path: p}).String()
	a.ownDrag = true
	before := len(a.store.Items)
	a.companionFeature().Receive(transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, []byte(u)))))
	if len(a.store.Items) != before {
		t.Fatalf("our own drag added %d items", len(a.store.Items)-before)
	}
	if pose := a.companionFeature().Pose(time.Now(), false); pose == appcompanion.PetCaught {
		t.Fatal("our own drag played the catch")
	}
}
