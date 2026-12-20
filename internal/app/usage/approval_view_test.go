//go:build darwin

package usage

// The card's buttons carry accessible names in both languages: deny,
// handle in the terminal and allow; a risky request asks to hold instead;
// the deny-reason state offers cancel and deny.

import (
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
				view := ui.NewTester(func(c *ui.Context) {
					w, h := ap.Size()
					ap.Draw(c, w, h, 1)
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
