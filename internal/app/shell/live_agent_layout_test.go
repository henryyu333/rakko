//go:build darwin

package shell

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	appusage "rakko/internal/app/usage"
)

// agentCardProbe mounts the retained panel in island mode with the live
// queue enabled, matching the path a Windows completion notice takes.
func agentCardProbe(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = true
	a.win = &mygo.Window{}
	a.settings.AgentNotify.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	v := newRealTester(a.view, 800, 130)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	return a, v
}

// The completion card is laid out at the final shell shape while the peek
// grows: laying it out in the first frame's width squeezed the agent name
// and task into a narrow box inside a wide black shell.
func TestLiveAgentCardUsesFinalShellWidth(t *testing.T) {
	a, v := agentCardProbe(t)
	task := "整理发布说明并更新 CHANGELOG"
	a.usage.PushAgentDone(agentnotify.ToolCodex, task)
	for range 30 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if want := a.fx.w; want < 359 {
		t.Fatalf("shell width=%.1f, want the 360pt agent card", want)
	}
	rect, ok := v.Find(task)
	if !ok {
		t.Fatalf("task %q not rendered", task)
	}
	if rect.W < 150 {
		t.Fatalf("task laid out in %.1fpt, want the final card width (squeezed into the first peek frame)", rect.W)
	}
	name, ok := v.Find(agentnotify.ToolCodex.Name())
	if !ok || name.W < 30 {
		t.Fatalf("agent name rect=%+v ok=%v, want the full name", name, ok)
	}
}

// A completion card keeps its content mounted while the shell folds back:
// clearing the event first painted a full-sized black shell with no card.
func TestLiveAgentCardKeepsContentWhileFolding(t *testing.T) {
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = false
	a.win = &mygo.Window{}
	a.settings.AgentNotify.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	v := newRealTester(a.view, 800, 130)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	task := "整理发布说明并更新 CHANGELOG"
	a.usage.PushAgentDone(agentnotify.ToolCodex, task)
	for range 20 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(task) {
		t.Fatalf("completion card is not shown while held")
	}
	folding := false
	for range 500 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
		if !a.panelD.peekFolding {
			continue
		}
		folding = true
		if a.fx.h > 40 && !v.HasText(task) {
			t.Fatalf("card content disappeared while the %.0fpt shell was still folding", a.fx.h)
		}
		if a.fx.h <= 32.1 {
			break
		}
	}
	if !folding {
		t.Fatalf("completion card never folded back")
	}
	if v.HasText(task) {
		t.Fatalf("completion card still rendered after folding")
	}
}

// A second completion replaces the first without the peek leaving its
// capsule shape; the retained view must follow the new card, not keep the
// first one's content.
func TestLiveAgentCardRefreshesForNextCompletion(t *testing.T) {
	a, v := agentCardProbe(t)
	first, second := "First finished task", "Second finished task"
	a.usage.PushAgentDone(agentnotify.ToolCodex, first)
	for range 20 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(first) {
		t.Fatalf("first completion card is not shown")
	}
	a.usage.PushAgentDone(agentnotify.ToolCodex, second)
	// Let the first card's five-second hold end; the queued card takes the
	// same peek shape without going through the chevron.
	for range 20 {
		v.Advance(300 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(second) {
		t.Fatalf("second completion card did not replace the first")
	}
	if v.HasText(first) {
		t.Fatalf("first completion card is still rendered")
	}
}

// keylessAsk is a real approval card that leaves the global shortcut alone:
// registering one needs the app's main loop, which a headless test has not.
type keylessAsk struct{ *appusage.ApprovalCard }

func (keylessAsk) OnScreen()  {}
func (keylessAsk) OffScreen() {}

// askCardProbe is a closed notch with approvals on, plus one real request
// ready to be pushed.
func askCardProbe(t *testing.T) (*rakko, *ui.Tester, keylessAsk) {
	t.Helper()
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = false
	a.win = &mygo.Window{}
	a.settings.AgentNotify.Enabled = true
	a.settings.Approval.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	v := newRealTester(a.view, 800, 260)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	ap, ok := appusage.NewApprovalCard(a.usage, agentnotify.Ask{
		V: 2, Kind: "ask", ID: "0123456789abcdef0123456789abcdef", Tool: agentnotify.ToolOmp,
		Event: "tool_approval_requested", Session: "s", Cwd: "/tmp/workspace",
		ToolName: "bash", Input: json.RawMessage(`{"command":"echo rm -rf"}`),
	}, time.Now())
	if !ok {
		t.Fatal("the request was not analyzed")
	}
	return a, v, keylessAsk{ap}
}

// runFrames runs display frames for d.
func runFrames(v *ui.Tester, d time.Duration) {
	for range int(d / (16 * time.Millisecond)) {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
}

// foldedNotice shows a status capsule and lets it end; settled says whether
// its fold finishes too.
func foldedNotice(t *testing.T, a *rakko, v *ui.Tester, settled bool) {
	t.Helper()
	a.toastStatus("已复制", time.Now().Add(3*time.Second), statusOK)
	grownCapsule(a, v)
	if !v.HasText("已复制") {
		t.Fatal("the notice never drew")
	}
	a.fb.until = time.Now().Add(-time.Second)
	a.invalidatePanelView()
	v.Frame()
	v.Advance(48 * time.Millisecond)
	v.Frame()
	if settled {
		runFrames(v, 1200*time.Millisecond)
	}
}

// A card that follows a status capsule must draw its content, whether the
// capsule finished folding or is still on its way out. The fold mark used to
// outlive the fold, and every later card was an empty black shell.
func TestApprovalCardDrawsAfterNotice(t *testing.T) {
	for name, settled := range map[string]bool{"folded": true, "mid-fold": false} {
		t.Run(name, func(t *testing.T) {
			a, v, ap := askCardProbe(t)
			foldedNotice(t, a, v, settled)
			if settled && a.fb.retracting {
				t.Error("the capsule finished folding and still counts as retracting")
			}
			a.PushLive(ap, 45*time.Second, time.Now())
			runFrames(v, 800*time.Millisecond)
			if a.fx.h < 100 {
				t.Fatalf("the card's shell never grew: %.0f", a.fx.h)
			}
			if !v.HasText("echo rm -rf") {
				t.Fatalf("a %.0fx%.0f shell holds no card", a.fx.w, a.fx.h)
			}
		})
	}
}

// A card that a status capsule covered for a while still leaves after it
// timed out, with the pointer away from the notch or resting on it, and the
// shell never shrinks around other content while it is still card-sized.
func TestExpiredApprovalCardLeaves(t *testing.T) {
	for _, hover := range []bool{false, true} {
		for _, covered := range []bool{false, true} {
			t.Run(fmt.Sprintf("hover=%v/covered=%v", hover, covered), func(t *testing.T) {
				a, v, ap := askCardProbe(t)
				a.PushLive(ap, 45*time.Second, time.Now())
				runFrames(v, 800*time.Millisecond)
				if covered {
					a.toastStatus("已截图", time.Now().Add(3*time.Second), statusOK)
					runFrames(v, 800*time.Millisecond)
					a.fb.until = time.Now().Add(-time.Second)
					a.invalidatePanelView()
					// The wait after the notice must not be added to the
					// result's own short hold.
					runFrames(v, 10*time.Second)
				}
				if !v.HasText("echo rm -rf") {
					t.Fatal("the card is not up")
				}
				a.peeking = hover
				ap.Expire(v.Now())
				a.SetLiveUntil(ap, v.Now().Add(800*time.Millisecond))
				a.invalidatePanelView()
				v.Frame()
				if !v.HasText("已超时 · 已交回终端") {
					t.Fatal("the card does not say it timed out")
				}
				for range 125 {
					v.Advance(16 * time.Millisecond)
					v.Frame()
					if a.fx.h > 100 && !v.HasText("echo rm -rf") {
						t.Fatalf("a %.0fpt shell lost its card while folding", a.fx.h)
					}
				}
				if a.live.shown || a.fx.h > 60 || v.HasText("echo rm -rf") {
					t.Fatalf("the timed out card is still up: shown=%v h=%.0f", a.live.shown, a.fx.h)
				}
			})
		}
	}
}
