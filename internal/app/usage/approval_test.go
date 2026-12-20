//go:build darwin

package usage

// The approval card's rules: arrival, queue, preemption, the hold, the
// keyboard's two-step allow, deny reasons, timeouts and withdrawal. The
// socket and the hook client are covered in internal/agentnotify; here the
// card and its decisions are tested through the live queue.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rakko/internal/agentnotify"
	"rakko/internal/settings"
	"rakko/locales"
)

func approvalTestRakko(t *testing.T) (*fixtureHost, *approvalFeature) {
	t.Helper()
	a, _, _ := agentRakko(t)
	a.settings.Approval.Enabled = true
	f := a.approvalFeature()
	f.enabled.Store(true)
	return a, f
}

func testAsk(id, tool, input string) agentnotify.Ask {
	return agentnotify.Ask{
		V: 2, Kind: "ask", ID: id, Tool: agentnotify.Tool(tool),
		Event: "PermissionRequest", Session: "session", Cwd: "/tmp/rakko-demo",
		ToolName: "Bash", Input: json.RawMessage(input),
	}
}

func testApproval(t *testing.T, f *approvalFeature, id, tool, input string) *ApprovalCard {
	t.Helper()
	ask := testAsk(id, tool, input)
	an, ok := agentnotify.Analyze(ask.Tool, ask.ToolName, ask.Input)
	if !ok {
		t.Fatal("analysis failed")
	}
	now := time.Now()
	return &ApprovalCard{
		owner: f.owner,
		id:    id, ask: ask, analysis: an,
		done:     make(chan agentnotify.Decision, 1),
		shownCh:  make(chan struct{}),
		at:       now,
		deadline: now.Add(approvalWait),
		state:    approvalShown,
	}
}

func testID(id int) string { return fmt.Sprintf("%032d", id) }

func TestApprovalCardRoundTrip(t *testing.T) {
	a, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(1), "claude", `{"command":"rm -rf build"}`)
	f.enqueue(ap)
	if ev, ok := a.liveNow(time.Now(), true); !ok || ev.kind != fixtureAgentAsk || ev.card != ap {
		t.Fatalf("live event %+v ok=%v", ev, ok)
	}
	go f.decide(ap.id, agentnotify.DecisionAllow, "")
	d := f.wait(context.Background(), ap)
	if d.ID != ap.id || d.Decision != agentnotify.DecisionAllow {
		t.Fatalf("decision %+v", d)
	}
	if ap.state != approvalAllowed {
		t.Fatalf("card state %v, want allowed", ap.state)
	}
}

// A card the shell hides on its own (its hold ran out) must release the
// global ⌘↩ and stop counting as pending, even before the timeout lands.
func TestApprovalOffScreenDropsTheKeyAndThePendingAsk(t *testing.T) {
	a, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(77), "claude", `{"command":"ls"}`)
	now := time.Now()
	if !f.enqueue(ap) {
		t.Fatal("enqueue refused")
	}
	if ev, ok := a.liveNow(now, true); !ok || ev.card != ap {
		t.Fatalf("the card did not show: %+v ok=%v", ev, ok)
	}
	if _, held := a.keyFn["CmdOrCtrl+Return"]; !held {
		t.Fatal("the shown card did not claim ⌘↩")
	}
	if !a.ShownLive(ap) || !f.owner.HasPendingAsk() {
		t.Fatal("the shown card is not the pending ask")
	}
	// The hold (the ask's deadline) passes; the shell drops the card.
	a.liveNow(ap.deadline.Add(time.Second), true)
	if a.ShownLive(ap) {
		t.Fatal("the shell still reports the card on screen")
	}
	if _, held := a.keyFn["CmdOrCtrl+Return"]; held {
		t.Fatal("⌘↩ stayed claimed after the card left the notch")
	}
	if f.owner.HasPendingAsk() {
		t.Fatal("a hidden card still blocks the notch click")
	}
}

func TestApprovalPreemptsNotice(t *testing.T) {
	a, f := approvalTestRakko(t)
	a.settings.AgentNotify.Enabled = true
	now := time.Now()
	a.f.PushAgentDone(agentnotify.ToolCodex, "Done")
	if ev, ok := a.liveNow(now, true); !ok || ev.kind != fixtureAgentDone {
		t.Fatalf("the completion card did not show: %+v", ev)
	}
	ap := testApproval(t, f, testID(5), "claude", `{"command":"ls"}`)
	if !f.enqueue(ap) {
		t.Fatal("enqueue refused")
	}
	if ev, ok := a.liveNow(ap.at.Add(time.Millisecond), true); !ok || ev.kind != fixtureAgentAsk {
		t.Fatalf("the request waited behind the completion: %+v ok=%v", ev, ok)
	}
}

func TestApprovalPanelPreempts(t *testing.T) {
	a, f := approvalTestRakko(t)
	a.visible = true
	a.f.PushAgentDone(agentnotify.ToolCodex, "Done")
	ap := testApproval(t, f, testID(2), "claude", `{"command":"ls"}`)
	if !f.enqueue(ap) {
		t.Fatal("enqueue refused")
	}
	if a.visible {
		t.Fatal("the panel did not fold for the card")
	}
	if ev, ok := a.liveNow(time.Now(), true); !ok || ev.kind != fixtureAgentAsk {
		t.Fatalf("the card is not on screen: %+v ok=%v", ev, ok)
	}
	f.decide(ap.id, agentnotify.DecisionAllow, "")
	a.liveNow(time.Now().Add(2*time.Second), true)
	if a.visible {
		t.Fatal("the panel reopened after the answer")
	}
}

func TestApprovalEOFWithdraws(t *testing.T) {
	a, f := approvalTestRakko(t)
	ctx, cancel := context.WithCancel(context.Background())
	ap := testApproval(t, f, testID(3), "claude", `{"command":"ls"}`)
	f.enqueue(ap)
	a.liveNow(time.Now(), true)
	cancel()
	if d := f.wait(ctx, ap); d.Decision != agentnotify.DecisionPass {
		t.Fatalf("withdrawn decision %q", d.Decision)
	}
	if ev, ok := a.liveNow(time.Now(), true); ok {
		t.Fatalf("the withdrawn card is still drawn: %+v", ev)
	}
	if a.live.cur.card != nil {
		t.Fatal("the withdrawn card is still the current event")
	}
}

func TestApprovalQueue(t *testing.T) {
	a, f := approvalTestRakko(t)
	first := testApproval(t, f, testID(10), "claude", `{"command":"ls"}`)
	second := testApproval(t, f, testID(11), "codex", `{"command":"pwd"}`)
	third := testApproval(t, f, testID(12), "qwen", `{"command":"date"}`)
	for _, x := range []*ApprovalCard{first, second, third} {
		if !f.enqueue(x) {
			t.Fatal("enqueue refused")
		}
	}
	now := time.Now()
	if ev, ok := a.liveNow(now, true); !ok || ev.card != first {
		t.Fatalf("first card %+v", ev)
	}
	if n := f.queueCount(first.id); n != 2 {
		t.Fatalf("queue count %d, want 2", n)
	}
	f.decide(first.id, agentnotify.DecisionAllow, "")
	now = now.Add(approvalResultHold + time.Millisecond)
	if ev, ok := a.liveNow(now, true); !ok || ev.card != second {
		t.Fatalf("second card %+v ok=%v", ev, ok)
	}
	if n := f.queueCount(second.id); n != 1 {
		t.Fatalf("queue count %d, want 1", n)
	}
}

func TestApprovalExpired(t *testing.T) {
	a, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(20), "claude", `{"command":"ls"}`)
	ap.deadline = time.Now().Add(150 * time.Millisecond)
	f.enqueue(ap)
	a.liveNow(time.Now(), true)
	if d := f.wait(context.Background(), ap); d.Decision != agentnotify.DecisionPass {
		t.Fatalf("expired decision %q, want pass", d.Decision)
	}
	if ap.state != approvalExpired {
		t.Fatalf("card state %v, want expired", ap.state)
	}
	if ev, ok := a.liveNow(time.Now().Add(approvalExpiredHold+time.Second), true); ok {
		t.Fatalf("the expired card outlived its result: %+v", ev)
	}
}

func TestApprovalDisabledPasses(t *testing.T) {
	_, f := approvalTestRakko(t)
	f.enabled.Store(false)
	d := f.ask(context.Background(), testAsk(testID(21), "claude", `{"command":"ls"}`))
	if d.Decision != agentnotify.DecisionPass {
		t.Fatalf("decision %q, want pass", d.Decision)
	}
}

func TestApprovalHold(t *testing.T) {
	a, f := approvalTestRakko(t)
	risky := testApproval(t, f, testID(30), "claude", `{"command":"rm -rf build"}`)
	if !f.enqueue(risky) {
		t.Fatal("enqueue refused")
	}
	now := time.Now()
	a.liveNow(now, true)
	risky.state = approvalHolding
	risky.holdFrom = now.Add(-300 * time.Millisecond)
	if f.holdTick(risky, now) {
		t.Fatal("a 300 ms hold decided")
	}
	risky.holdRelease()
	if risky.state != approvalShown {
		t.Fatalf("release left state %v", risky.state)
	}
	risky.state = approvalHolding
	risky.holdFrom = now.Add(-approvalHoldDelay)
	if !f.holdTick(risky, now) {
		t.Fatal("a full hold did not decide")
	}
	if d := <-risky.done; d.Decision != agentnotify.DecisionAllow {
		t.Fatalf("hold decision %q", d.Decision)
	}
}

func TestApprovalKeyboardGate(t *testing.T) {
	a, f := approvalTestRakko(t)
	plain := testApproval(t, f, testID(40), "claude", `{"command":"ls"}`)
	f.enqueue(plain)
	a.liveNow(time.Now(), true)
	f.keyAllow()
	if d := <-plain.done; d.Decision != agentnotify.DecisionAllow {
		t.Fatalf("plain keyboard decision %q", d.Decision)
	}

	risky := testApproval(t, f, testID(41), "claude", `{"command":"rm -rf build"}`)
	f.enqueue(risky)
	a.liveNow(time.Now().Add(2*time.Second), true)
	f.keyAllow()
	if risky.state != approvalArmed {
		t.Fatalf("first press left state %v, want armed", risky.state)
	}
	select {
	case d := <-risky.done:
		t.Fatalf("the first press decided: %+v", d)
	default:
	}
	f.keyAllow()
	if d := <-risky.done; d.Decision != agentnotify.DecisionAllow {
		t.Fatalf("second press decision %q", d.Decision)
	}
}

func TestApprovalKeyboardArmedExpires(t *testing.T) {
	a, f := approvalTestRakko(t)
	risky := testApproval(t, f, testID(42), "claude", `{"command":"rm -rf build"}`)
	f.enqueue(risky)
	now := time.Now()
	a.liveNow(now, true)
	f.keyAllow()
	risky.armedUntil = now.Add(-time.Second)
	f.keyAllow()
	if risky.state != approvalShown {
		t.Fatalf("an expired armed state left %v, want shown", risky.state)
	}
	select {
	case d := <-risky.done:
		t.Fatalf("an expired armed state decided: %+v", d)
	default:
	}
}

func TestApprovalDenyWithReason(t *testing.T) {
	_, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(50), "claude", `{"command":"ls"}`)
	f.enqueue(ap)
	f.decide(ap.id, agentnotify.DecisionDeny, "  先别删,\n留着我排查  ")
	d := <-ap.done
	if d.Decision != agentnotify.DecisionDeny || d.Message != "先别删, 留着我排查" {
		t.Fatalf("deny decision %+v", d)
	}
	empty := testApproval(t, f, testID(51), "claude", `{"command":"ls"}`)
	f.enqueue(empty)
	f.decide(empty.id, agentnotify.DecisionDeny, "  ")
	if d := <-empty.done; d.Decision != agentnotify.DecisionDeny || d.Message != "" {
		t.Fatalf("empty reason decision %+v", d)
	}
}

func TestApprovalAge(t *testing.T) {
	_, f := approvalTestRakko(t)
	now := time.Now()
	ap := testApproval(t, f, testID(60), "claude", `{"command":"ls"}`)
	l := locales.In("zh-Hans")
	for _, tc := range []struct {
		age  int
		want string
	}{{0, "已等 0 秒"}, {29, "已等 29 秒"}, {30, "已等 30 秒"}, {44, "已等 44 秒"}} {
		ap.at = now.Add(-time.Duration(tc.age) * time.Second)
		line := approvalStatusLine(l, ap, now)
		if !strings.Contains(line, tc.want) {
			t.Errorf("age %d: %q does not carry %q", tc.age, line, tc.want)
		}
	}
	if approvalAgeColor(29) == approvalWarnText || approvalAgeColor(30) != approvalWarnText {
		t.Fatal("the 30 second warning colour is wrong")
	}
}

func TestApprovalApplyIndependent(t *testing.T) {
	a, home, _ := agentRakko(t)
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.f.SetAgentNotify(true)
	claude := filepath.Join(home, ".claude", "settings.json")
	raw, err := os.ReadFile(claude)
	if err != nil || !strings.Contains(string(raw), "--agent-hook --tool claude") {
		t.Fatalf("completion entry missing: %v\n%s", err, raw)
	}
	a.f.SetApproval(true)
	raw, _ = os.ReadFile(claude)
	if !strings.Contains(string(raw), "--agent-approve --tool claude") {
		t.Fatalf("approval entry missing:\n%s", raw)
	}
	a.f.SetApproval(false)
	raw, _ = os.ReadFile(claude)
	if strings.Contains(string(raw), "--agent-approve --tool claude") {
		t.Fatalf("approval entry survived the switch:\n%s", raw)
	}
	if !strings.Contains(string(raw), "--agent-hook --tool claude") {
		t.Fatalf("the approval switch removed the completion entry:\n%s", raw)
	}
}

func TestApprovalSwitchOffPassesWaiting(t *testing.T) {
	a, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(80), "claude", `{"command":"ls"}`)
	f.enqueue(ap)
	a.f.SetApproval(false)
	if d := <-ap.done; d.Decision != agentnotify.DecisionPass {
		t.Fatalf("switch-off decision %q", d.Decision)
	}
	if ev, ok := a.liveNow(time.Now(), true); ok {
		t.Fatalf("card survived switch-off: %+v", ev)
	}
}

// The first-launch guide keeps live notices away (liveAllow is false and
// the panel opens on the guide), but an agent waiting for permission must
// still take the notch: the hook is blocked until the card is answered.
func TestApprovalDuringOnboarding(t *testing.T) {
	a, f := approvalTestRakko(t)
	a.settings.Onboarding = settings.OnboardingSettings{Pending: true}
	if a.liveAllow() {
		t.Fatal("the guide did not suppress live activities")
	}
	ap := testApproval(t, f, testID(93), "claude", `{"command":"ls"}`)
	f.enqueue(ap)
	if ev, ok := a.liveNow(time.Now(), a.liveAllow()); !ok || ev.kind != fixtureAgentAsk || ev.card != ap {
		t.Fatalf("the card did not appear during the guide: %+v ok=%v", ev, ok)
	}
	f.decide(ap.id, agentnotify.DecisionAllow, "")

	// If the guide is open when the request arrives, it folds for the card
	// and stays folded afterwards, so the user can finish the guide on the
	// next click instead of being trapped behind a waiting hook.
	a.visible, a.page = true, "onboarding"
	second := testApproval(t, f, testID(94), "claude", `{"command":"pwd"}`)
	f.enqueue(second)
	if a.visible {
		t.Fatal("the guide stayed open over a permission request")
	}
	if ev, ok := a.liveNow(time.Now(), a.liveAllow()); !ok || ev.kind != fixtureAgentAsk || ev.card != second {
		t.Fatalf("the card did not replace the open guide: %+v ok=%v", ev, ok)
	}
}

func TestApprovalCardSize(t *testing.T) {
	a, f := approvalTestRakko(t)
	plain := testApproval(t, f, testID(90), "claude", `{"command":"ls"}`)
	w, h := plain.Size()
	if w != 360 || h != 158 {
		t.Fatalf("plain card %0.fx%0.f, want 360x158", w, h)
	}
	risky := testApproval(t, f, testID(91), "claude", `{"command":"rm -rf build"}`)
	if _, h := risky.Size(); h != 184 {
		t.Fatalf("risky card height %0.f, want 184", h)
	}
	long := testApproval(t, f, testID(92), "claude", `{"command":"ls","description":"`+strings.Repeat("长", 100)+`"}`)
	if _, h := long.Size(); h != 176 {
		t.Fatalf("two-line card height %0.f, want 176", h)
	}
	a.island = true
	if _, h := plain.Size(); h != 132 {
		t.Fatalf("island card height %0.f, want 132", h)
	}
}

func TestApprovalDuplicateReplacesOld(t *testing.T) {
	_, f := approvalTestRakko(t)
	first := testApproval(t, f, testID(70), "claude", `{"command":"ls"}`)
	second := testApproval(t, f, testID(71), "claude", `{"command":"ls"}`)
	second.at = first.at.Add(500 * time.Millisecond)
	f.enqueue(first)
	f.enqueue(second)
	if d := <-first.done; d.Decision != agentnotify.DecisionPass {
		t.Fatalf("the duplicate was not passed back: %+v", d)
	}
	if n := f.queueCount(second.id); n != 0 {
		t.Fatalf("queue count %d after dedupe", n)
	}
}

// A card that waited behind another keeps its full reading time: the 45 s
// countdown starts when the card reaches the screen, not when it arrived.
func TestApprovalQueuedCardCountsFromDisplay(t *testing.T) {
	a, f := approvalTestRakko(t)
	first := testApproval(t, f, testID(11), "claude", `{"command":"ls one"}`)
	second := testApproval(t, f, testID(12), "claude", `{"command":"ls two"}`)
	// One request per report: outside the duplicate window, so the queue
	// treats this as a second, independent waiting request.
	second.at = second.at.Add(3 * time.Second)
	if !f.enqueue(first) || !f.enqueue(second) {
		t.Fatal("enqueue refused")
	}
	now := time.Now()
	if ev, ok := a.liveNow(now, true); !ok || ev.card != first {
		t.Fatalf("first card = %+v ok=%v", ev, ok)
	}
	// The first card is answered, and the second comes up long after its
	// arrival: an arrival-based deadline would already be spent here.
	f.decide(first.id, agentnotify.DecisionAllow, "")
	shown := now.Add(approvalWait + 5*time.Second)
	if ev, ok := a.liveNow(shown, true); !ok || ev.card != second {
		t.Fatalf("second card = %+v ok=%v", ev, ok)
	}
	if !second.armed {
		t.Fatal("the card reached the screen without arming its countdown")
	}
	if want := shown.Add(approvalWait); !second.deadline.Equal(want) {
		t.Fatalf("deadline = %v, want the display time plus %v (%v)", second.deadline, approvalWait, want)
	}
	if second.at.Add(approvalWait).After(shown) {
		t.Fatal("test premise: the arrival-based deadline had not passed yet")
	}
}

// A card the queue never showed hands itself back at the client's own
// budget, and the notch says so instead of the request vanishing.
func TestApprovalQueuedCardReturnsAtTheTotalWall(t *testing.T) {
	a, f := approvalTestRakko(t)
	first := testApproval(t, f, testID(21), "claude", `{"command":"ls one"}`)
	second := testApproval(t, f, testID(22), "claude", `{"command":"ls two"}`)
	second.at = second.at.Add(3 * time.Second)
	if !f.enqueue(first) || !f.enqueue(second) {
		t.Fatal("enqueue refused")
	}
	if ev, ok := a.liveNow(time.Now(), true); !ok || ev.card != first {
		t.Fatalf("first card = %+v ok=%v", ev, ok)
	}
	// The second card's total wall is up while it still waits unseen.
	second.at = time.Now().Add(-approvalTotalWait - time.Second)
	d := f.wait(context.Background(), second)
	if d.ID != second.id || d.Decision != agentnotify.DecisionPass {
		t.Fatalf("the unseen card's hook was told %+v, want pass", d)
	}
	if second.state != approvalExpired {
		t.Fatalf("the unseen card shows %v, want expired", second.state)
	}
	for _, ev := range a.live.queued {
		if ev.kind == fixtureAgentBack && ev.pct == 1 {
			return
		}
	}
	t.Fatalf("no note that the request went back to the terminal: %+v", a.live.queued)
}

// 排队很久的卡不能假装还有 45 秒：上屏时刻的倒计时取「上屏 + 45 秒」和
// 「到达 + 客户端预算 − 余量」里更早的那个。
func TestApprovalLateCardDeadlineStopsAtTheClientBudget(t *testing.T) {
	_, f := approvalTestRakko(t)
	ap := testApproval(t, f, testID(41), "claude", `{"command":"ls"}`)
	shown := time.Now()
	arrival := shown.Add(-90 * time.Second)
	ap.at = arrival
	if !f.armDeadline(ap, shown) {
		t.Fatal("a card with 20 s of budget left was refused")
	}
	want := arrival.Add(approvalTotalWait - approvalRevealMargin)
	if !ap.deadline.Equal(want) {
		t.Fatalf("deadline = %v, want the client's remaining budget (%v)", ap.deadline, want)
	}
	if !ap.deadline.Before(shown.Add(approvalWait)) {
		t.Fatalf("deadline = %v did not shrink below the reading time", ap.deadline)
	}
}

// 预算不够上屏的请求不画卡：直接交回终端，并计入「另有 N 个请求已交回」。
func TestApprovalCardWithoutBudgetNeverReachesTheScreen(t *testing.T) {
	a, f := approvalTestRakko(t)
	first := testApproval(t, f, testID(51), "claude", `{"command":"ls one"}`)
	second := testApproval(t, f, testID(52), "claude", `{"command":"ls two"}`)
	second.at = second.at.Add(3 * time.Second)
	if !f.enqueue(first) || !f.enqueue(second) {
		t.Fatal("enqueue refused")
	}
	now := time.Now()
	if ev, ok := a.liveNow(now, true); !ok || ev.card != first {
		t.Fatalf("first card = %+v ok=%v", ev, ok)
	}
	f.decide(first.id, agentnotify.DecisionAllow, "")
	// The second's hook has five seconds of budget left when the first card
	// finally clears the notch.
	later := now.Add(2 * time.Second)
	second.at = later.Add(-approvalTotalWait + 5*time.Second)
	ev, ok := a.liveNow(later, true)
	if ok && ev.card == second {
		t.Fatal("a card with 5 s of hook budget left was put on screen")
	}
	if second.state != approvalExpired || second.armed {
		t.Fatalf("the skipped card shows %v (armed=%v), want expired and never armed", second.state, second.armed)
	}
	select {
	case d := <-second.done:
		if d.ID != second.id || d.Decision != agentnotify.DecisionPass {
			t.Fatalf("the hook was told %+v, want pass", d)
		}
	default:
		t.Fatal("the skipped card left no decision for its hook")
	}
	if a.live.shown && a.live.cur.kind == fixtureAgentBack && a.live.cur.pct == 1 {
		return
	}
	for _, queued := range a.live.queued {
		if queued.kind == fixtureAgentBack && queued.pct == 1 {
			return
		}
	}
	t.Fatalf("no note that the request went back to the terminal: %+v", a.live.queued)
}
