//go:build darwin

package usage

// The card's buttons carry accessible names in both languages: deny,
// handle in the terminal and allow; a risky request asks to hold instead;
// the deny-reason state offers cancel and deny.

import (
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

func TestApprovalCardButtonAccessibleNames(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			l := locales.In(lang)
			a, f := approvalTestRakko(t)
			a.locale = lang

			draw := func(ap *ApprovalCard) *ui.Tester {
				view := ui.NewTester(func() {
					w, h := ap.Size()
					ap.Draw(w, h, 1)
				}, 420, 300)
				view.SetLocale(lang)
				view.Frame()
				view.Frame()
				return view
			}

			// Safe command: Deny, Handle in Terminal, Allow.
			safe := testApproval(t, f, testID(1), "claude", `{"command":"ls -la"}`)
			view := draw(safe)
			for _, name := range []string{l.LiveApprovalDeny(), l.LiveApprovalTerminal(), l.LiveApprovalAllow()} {
				if _, ok := view.AccessByRole(ui.RoleButton, name); !ok {
					t.Errorf("locale %s: missing safe approval button %q", lang, name)
				}
			}

			// Risky command: Hold to Allow.
			risky := testApproval(t, f, testID(2), "claude", `{"command":"rm -rf build"}`)
			riskyView := draw(risky)
			if _, ok := riskyView.AccessByRole(ui.RoleButton, l.LiveApprovalHold()); !ok {
				t.Errorf("locale %s: missing risky approval button %q", lang, l.LiveApprovalHold())
			}

			// Denying state: Cancel and Deny.
			denying := testApproval(t, f, testID(3), "claude", `{"command":"ls -la"}`)
			denying.state = approvalDenying
			denyView := draw(denying)
			for _, name := range []string{l.LiveApprovalCancel(), l.LiveApprovalDeny()} {
				if _, ok := denyView.AccessByRole(ui.RoleButton, name); !ok {
					t.Errorf("locale %s: missing denying button %q", lang, name)
				}
			}
			_ = time.Now
		})
	}
}

// A risky allow asks for a deliberate hold. Releasing the pointer before
// the hold fills must cancel it instead of letting the progress bar finish
// on its own: the pressed button has to stay mounted until the release.
func TestApprovalRiskyHoldCancel(t *testing.T) {
	_, f := approvalTestRakko(t)
	l := locales.In("zh-Hans")
	ap := testApproval(t, f, testID(7), "pi", `{"command":"echo rm -rf"}`)
	if !f.enqueue(ap) {
		t.Fatal("enqueue refused")
	}
	view := ui.NewTester(func() {
		w, h := ap.Size()
		ap.Draw(w, h, 1)
	}, 420, 360)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	btn, ok := view.AccessByRole(ui.RoleButton, l.LiveApprovalHold())
	if !ok {
		t.Fatal("risky hold button missing")
	}
	p := btn.Bounds.Center()
	view.PressButton(p, 0, 1)
	if ap.state != approvalHolding {
		t.Fatalf("after press state = %v, want holding", ap.state)
	}
	view.ReleaseButton(p, 0)
	if ap.state != approvalShown {
		t.Fatalf("after release state = %v, want shown (cancelled hold)", ap.state)
	}
	if !ap.holdFrom.IsZero() {
		t.Fatal("cancelled hold kept its start time")
	}
	if f.holdTick(ap, time.Now().Add(2*time.Second)) {
		t.Fatal("cancelled hold completed")
	}
	select {
	case d := <-ap.done:
		t.Fatalf("cancelled hold sent a decision: %+v", d)
	default:
	}
}

// Holding a risky allow must visibly respond: the press darkens the button
// at once and the fill moves across it while the pointer stays down. The
// button used to keep its old pixels because nothing asked it to repaint
// until the hold completed.
func TestApprovalRiskyHoldShowsProgress(t *testing.T) {
	_, f := approvalTestRakko(t)
	l := locales.In("zh-Hans")
	ap := testApproval(t, f, testID(8), "pi", `{"command":"echo rm -rf"}`)
	if !f.enqueue(ap) {
		t.Fatal("enqueue refused")
	}
	view := ui.NewTester(func() {
		w, h := ap.Size()
		ap.Draw(w, h, 1)
	}, 420, 360)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	btn, ok := view.AccessByRole(ui.RoleButton, l.LiveApprovalHold())
	if !ok {
		t.Fatal("risky hold button missing")
	}
	// Sample away from the label, near the left edge where the fill starts.
	pt := ui.Point{X: btn.Bounds.X + 8, Y: btn.Bounds.Y + btn.Bounds.H/2}
	pixel := func() color.RGBA {
		return color.RGBAModel.Convert(view.Image().At(int(pt.X), int(pt.Y))).(color.RGBA)
	}
	before := pixel()
	view.PressButton(btn.Bounds.Center(), 0, 1)
	view.Frame()
	pressed := pixel()
	if pressed == before {
		t.Fatalf("press did not repaint the allow button: still %v", pressed)
	}
	if ap.state != approvalHolding {
		t.Fatalf("after press state = %v, want holding", ap.state)
	}
	view.Advance(180 * time.Millisecond)
	view.Frame()
	mid := pixel()
	if mid == pressed {
		t.Fatalf("hold fill did not advance after 180 ms: still %v", mid)
	}
	if ap.state != approvalHolding {
		t.Fatalf("state after 180 ms = %v, want still holding", ap.state)
	}
}
