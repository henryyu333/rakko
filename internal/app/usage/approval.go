package usage

// Approvals on the notch: an agent's permission request becomes a card,
// and the hook process waits for one of three answers. The card never
// answers by itself: allowed only on a click or a deliberate hold, denied
// only on a click, and every timeout, disconnect or switch-off hands the
// decision back to the tool's own flow.

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	"rakko/internal/settings"
	"rakko/locales"
)

// approvalWait is how long a card stays before it is handed back to the
// terminal. The countdown starts when the card reaches the screen, so a
// request queued behind another keeps its full reading time; it is below
// the client's 110 s budget and the hook's 120 s.
var approvalWait = 45 * time.Second

// approvalTotalWait bounds how long a request may wait in the queue
// without ever being seen: at the client's own budget the hook gives up,
// and the request is handed back with a note on the notch instead of
// disappearing.
var approvalTotalWait = agentnotify.ApproveWait

// approvalResultHold is how long an answer stays on the card.
const (
	approvalResultHold   = 1200 * time.Millisecond
	approvalExpiredHold  = 800 * time.Millisecond
	approvalTerminalHold = 800 * time.Millisecond
	// approvalMaxPending bounds the requests waiting in Rakko. The ninth
	// is passed straight back.
	approvalMaxPending = 8
	// approvalDuplicateWindow is how close two identical requests must be
	// to count as one report from two injection paths.
	approvalDuplicateWindow = 2 * time.Second
	// approvalArmedWindow is the second press' window in the two-step
	// keyboard allow for a risky request.
	approvalArmedWindow = 800 * time.Millisecond
	// approvalHoldDelay is the deliberate hold for a risky allow.
	approvalHoldDelay = 600 * time.Millisecond
)

type approvalState int

const (
	approvalShown approvalState = iota
	approvalHolding
	approvalArmed
	approvalDenying
	approvalAllowed
	approvalDenied
	approvalExpired
	approvalTerminal
	approvalWithdrawn
)

// active reports whether the card may still take a decision.
func (s approvalState) active() bool {
	return s == approvalShown || s == approvalHolding || s == approvalArmed || s == approvalDenying
}

// ApprovalCard is one permission request and the card drawn for it.
type ApprovalCard struct {
	owner    *Feature
	id       string
	ask      agentnotify.Ask
	analysis agentnotify.Analysis
	done     chan agentnotify.Decision
	at       time.Time
	deadline time.Time

	// armed marks the first time the card reached the screen: the 45 s
	// countdown starts there, not at arrival. shownCh closes with it and
	// wakes the waiter, whose timer was armed against the total wall.
	armed   bool
	shownCh chan struct{}

	state       approvalState
	verdict     string
	decision    agentnotify.Decision
	reason      string
	expanded    bool
	holdFrom    time.Time
	armedUntil  time.Time
	resultUntil time.Time
	inPending   bool
	scroll      *ui.ScrollState
	viewRev     *ui.Signal[int]
	reasonSig   *ui.Signal[string]
	holdGen     int
	holdTicking bool
	// allowBtn is the mounted risky-allow button; the hold ticker repaints
	// it directly so progress moves without rebuilding the card.
	allowBtn ui.Element
}

// approvalFeature owns the waiting requests and the settings group's last
// known state. Requests arrive on the socket's goroutine and are admitted
// on the main thread.
type approvalFeature struct {
	owner *Feature
	home  string

	mu      sync.Mutex
	pending []*ApprovalCard
	ids     map[string]*ApprovalCard
	rows    agentSettingRows
	shown   *ApprovalCard

	enabled atomic.Bool
	// keyHeld is the card's ⌘↩ registration; main thread only.
	keyHeld bool
}

func newApprovalFeature(owner *Feature) *approvalFeature {
	home, _ := owner.seams.HomeDir()
	f := &approvalFeature{
		owner: owner, home: home,
		ids:  map[string]*ApprovalCard{},
		rows: newAgentSettingRows(),
	}
	f.enabled.Store(owner.host.Settings().Approval.Enabled)
	return f
}

func (f *Feature) approvalFeature() *approvalFeature {
	if f.approval == nil {
		f.approval = newApprovalFeature(f)
	}
	return f.approval
}

// main runs fn on the app's main thread.
func (f *approvalFeature) main(fn func()) {
	f.owner.seams.RunOnMain(func() { fn(); f.owner.host.Wake() })
}

// ask is the socket's blocking side: it admits the request on the main
// thread, then waits for an answer, a timeout or the peer hanging up.
func (f *approvalFeature) ask(ctx context.Context, a agentnotify.Ask) agentnotify.Decision {
	if !f.enabled.Load() {
		return agentnotify.Decision{ID: a.ID, Decision: agentnotify.DecisionPass}
	}
	an, ok := agentnotify.Analyze(a.Tool, a.ToolName, a.Input)
	if !ok {
		return agentnotify.Decision{ID: a.ID, Decision: agentnotify.DecisionPass}
	}
	now := time.Now()
	ap := &ApprovalCard{
		owner: f.owner,
		id:    a.ID, ask: a, analysis: an,
		done:     make(chan agentnotify.Decision, 1),
		shownCh:  make(chan struct{}),
		at:       now,
		deadline: now.Add(f.owner.approvalWait),
		state:    approvalShown,
	}
	if !f.admit(ctx, ap) {
		return agentnotify.Decision{ID: a.ID, Decision: agentnotify.DecisionPass}
	}
	return f.wait(ctx, ap)
}

// wait blocks one admitted request until it is answered, expires or the
// hook hangs up. It is ask's second half, so tests can admit on the test
// thread and then wait without a second goroutine touching the queue.
// While the card has not reached the screen the timer runs against the
// total wall; the display re-arms it to the card's own countdown.
func (f *approvalFeature) wait(ctx context.Context, ap *ApprovalCard) agentnotify.Decision {
	a := ap.ask
	pass := agentnotify.Decision{ID: a.ID, Decision: agentnotify.DecisionPass}
	outer := ap.at.Add(approvalTotalWait)
	displayed := ap.shownCh
	for {
		f.mu.Lock()
		armed, deadline := ap.armed, ap.deadline
		f.mu.Unlock()
		wait := time.Until(deadline)
		if !armed {
			// Still hidden behind another card: only the total wall can
			// end this wait, and the first display re-arms the timer.
			wait = time.Until(outer)
		}
		timer := time.NewTimer(wait)
		select {
		case d := <-ap.done:
			timer.Stop()
			return d
		case <-ctx.Done():
			timer.Stop()
			return f.conclude(ap, pass, approvalWithdrawn)
		case <-displayed:
			timer.Stop()
			displayed = nil
		case <-timer.C:
			timer.Stop()
			f.mu.Lock()
			armed, deadline = ap.armed, ap.deadline
			f.mu.Unlock()
			if armed {
				if time.Now().Before(deadline) {
					continue // the countdown started after this timer was armed
				}
				return f.conclude(ap, pass, approvalExpired)
			}
			// Still hidden: only the total wall governs this card.
			if time.Now().Before(outer) {
				continue
			}
			// The total wall ran out on a card the user never saw: hand
			// it back and say so on the notch.
			f.main(func() { f.owner.host.PushAgentBack(1, time.Now()) })
			return f.conclude(ap, pass, approvalExpired)
		}
	}
}

// approvalRevealMargin is the sliver of the client's budget kept back from
// a card's own deadline: the answer must leave in time for the hook to read
// it before the client gives up and the tool takes its own flow.
const approvalRevealMargin = 2 * time.Second

// approvalMinShow is the least budget a card must have left to be worth
// showing. Below it the answer could not reach the hook, so the request is
// handed back at once and counted with the others that were never seen.
const approvalMinShow = 10 * time.Second

// Arm (main thread) starts the card's own countdown at the moment it first
// reaches the screen, and wakes the waiter, whose timer was armed against
// the total wall while the card sat in the queue. The countdown is the
// reading time, but never past the client's remaining budget: a card that
// waited 90 s in the queue must not promise 45 s when its hook has 20 s
// left. It reports false when too little budget is left to show the card at
// all.
func (f *approvalFeature) armDeadline(ap *ApprovalCard, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ap.armed {
		return true
	}
	budget := ap.at.Add(approvalTotalWait - approvalRevealMargin).Sub(now)
	if budget < approvalMinShow {
		return false
	}
	deadline := now.Add(f.owner.approvalWait)
	if wall := now.Add(budget); deadline.After(wall) {
		deadline = wall
	}
	ap.armed = true
	ap.deadline = deadline
	if ap.shownCh != nil {
		close(ap.shownCh)
	}
	return true
}

// conclude tries to end a card from this side and returns the answer the
// card ended up with. A click at the same instant may have committed
// first: then this attempt changes nothing and the click's decision, which
// is what the hook is told, comes back instead. The card therefore always
// shows the answer the hook actually received.
func (f *approvalFeature) conclude(ap *ApprovalCard, d agentnotify.Decision, st approvalState) agentnotify.Decision {
	got := d
	f.main(func() { got = f.finish(ap, d, st, time.Now()) })
	return got
}

// admit puts the request in the queue on the main thread. False means the
// app is not taking requests (capacity, switch, shutdown).
func (f *approvalFeature) admit(ctx context.Context, ap *ApprovalCard) bool {
	ch := make(chan bool, 1)
	f.main(func() { ch <- f.enqueue(ap) })
	select {
	case ok := <-ch:
		return ok
	case <-ctx.Done():
		f.main(func() {
			f.finish(ap, agentnotify.Decision{ID: ap.id, Decision: agentnotify.DecisionPass}, approvalWithdrawn, time.Now())
		})
		return false
	}
}

// enqueue (main thread) appends the card, folds an open panel, and starts
// the queue. A duplicate of a request already waiting is passed back and
// replaced by this newer one.
func (f *approvalFeature) enqueue(ap *ApprovalCard) bool {
	if !f.enabled.Load() {
		return false
	}
	f.mu.Lock()
	if len(f.pending) >= approvalMaxPending {
		f.mu.Unlock()
		return false
	}
	dupes := make([]*ApprovalCard, 0, 1)
	for _, old := range f.pending {
		if old.id == ap.id {
			continue
		}
		if sameApproval(old, ap) && ap.at.Sub(old.at) < approvalDuplicateWindow {
			dupes = append(dupes, old)
		}
	}
	f.mu.Unlock()
	for _, old := range dupes {
		f.finish(old, agentnotify.Decision{ID: old.id, Decision: agentnotify.DecisionPass}, approvalWithdrawn, ap.at)
	}

	f.mu.Lock()
	f.pending = append(f.pending, ap)
	ap.inPending = true
	f.ids[ap.id] = ap
	f.mu.Unlock()

	// The card owns the notch: the panel folds before it appears and is not
	// reopened when the answer is in.
	if f.owner.host.PanelVisible() {
		f.owner.host.HidePanel()
	}
	// A completion or download notice already on screen gives the notch up
	// now: its hold ends this frame and the request takes the next.
	f.owner.host.PreemptLive(ap.at)
	f.owner.host.PushLive(ap, f.owner.approvalWait, ap.at)
	return true
}

// sameApproval reports whether two requests describe the same tool call.
func sameApproval(a, b *ApprovalCard) bool {
	return a.ask.Tool == b.ask.Tool && a.ask.Session == b.ask.Session &&
		a.ask.ToolName == b.ask.ToolName && a.analysis.Description == b.analysis.Description
}

// decide (main thread) answers one card. Only an active card may decide.
func (f *approvalFeature) decide(id, verdict, reason string) {
	f.mu.Lock()
	ap := f.ids[id]
	f.mu.Unlock()
	if ap == nil || !ap.state.active() {
		return
	}
	d := agentnotify.Decision{ID: id, Decision: verdict, Message: cleanReason(reason)}
	st := approvalAllowed
	switch verdict {
	case agentnotify.DecisionDeny:
		st = approvalDenied
	case agentnotify.DecisionPass:
		st = approvalTerminal
	}
	f.finish(ap, d, st, time.Now())
}

// finish (main thread) records the answer, wakes the waiting hook and turns
// the card into its result state. The decision channel is buffered, so a
// hook that already left does not block it. It returns the decision the card
// holds: the one this call committed, or the one that got there first.
func (f *approvalFeature) finish(ap *ApprovalCard, d agentnotify.Decision, st approvalState, now time.Time) agentnotify.Decision {
	f.mu.Lock()
	if !ap.state.active() {
		committed := ap.decision
		f.mu.Unlock()
		return committed
	}
	wasDenying := ap.state == approvalDenying
	ap.state = st
	ap.verdict = d.Decision
	ap.decision = d
	hold := approvalResultHold
	switch st {
	case approvalWithdrawn:
		hold = 0
	case approvalExpired:
		hold = approvalExpiredHold
	case approvalTerminal:
		hold = approvalTerminalHold
	}
	ap.resultUntil = now.Add(hold)
	if ap.inPending {
		for i, p := range f.pending {
			if p == ap {
				f.pending = append(f.pending[:i], f.pending[i+1:]...)
				break
			}
		}
		ap.inPending = false
	}
	delete(f.ids, ap.id)
	shown := f.shown == ap
	if shown {
		f.shown = nil
	}
	f.mu.Unlock()

	// The reason field was the only reason this card took the keyboard;
	// the answer (or the timeout) hands it back to the terminal.
	if wasDenying && f.owner.host.FocusMode() {
		f.owner.host.LeaveFocusMode()
	}
	if st == approvalWithdrawn {
		f.owner.host.DropLive(ap)
	} else if shown {
		f.owner.host.SetLiveUntil(ap, ap.resultUntil)
	} else {
		f.owner.host.DropLive(ap)
	}
	f.syncKey()
	f.owner.host.Invalidate()
	ap.bumpView()
	// The waiting hook hears last, once the card's state has settled: a
	// returned ask never races the next frame's read.
	select {
	case ap.done <- d:
	default:
	}
	return d
}

// failPending (main thread) hands every waiting request back to its tool.
func (f *approvalFeature) failPending(now time.Time) {
	f.mu.Lock()
	pending := append([]*ApprovalCard(nil), f.pending...)
	f.mu.Unlock()
	for _, ap := range pending {
		f.finish(ap, agentnotify.Decision{ID: ap.id, Decision: agentnotify.DecisionPass}, approvalWithdrawn, now)
	}
}

// currentAsk (main thread) is the card on screen, if any. The shell's queue
// is the source: a card whose hold ran out is gone even before finish runs.
func (f *approvalFeature) currentAsk() *ApprovalCard {
	if f.shown != nil && f.shown.state.active() && f.owner.host.ShownLive(f.shown) {
		return f.shown
	}
	return nil
}

// queueHead reports whether a card is up and still taking a decision.
func (f *approvalFeature) queueHead() *ApprovalCard { return f.currentAsk() }

// queueCount is how many further requests wait behind ap (the +N badge).
func (f *approvalFeature) queueCount(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(f.pending)
	for _, p := range f.pending {
		if p.id == id {
			n--
		}
	}
	return n
}

// keyAllow (main thread) is ⌘↩. A risky request needs a second press
// within 800 ms; a plain one is allowed at once.
func (f *approvalFeature) keyAllow() {
	ap := f.queueHead()
	if ap == nil {
		return
	}
	now := time.Now()
	if len(ap.analysis.Risks) == 0 {
		f.decide(ap.id, agentnotify.DecisionAllow, "")
		return
	}
	switch ap.state {
	case approvalArmed:
		if now.Before(ap.armedUntil) {
			f.decide(ap.id, agentnotify.DecisionAllow, "")
		} else {
			ap.state = approvalShown
		}
	case approvalShown:
		ap.state = approvalArmed
		ap.armedUntil = now.Add(approvalArmedWindow)
	}
	ap.bumpView()
	if f.owner.host.HasWindow() {
		f.owner.host.Invalidate()
	}
}

// syncKey keeps ⌘↩ registered exactly while a card can take it. A busy
// shortcut is a silent downgrade to the pointer.
func (f *approvalFeature) syncKey() {
	if !f.owner.host.HasWindow() {
		return // headless: nothing can own a global shortcut
	}
	active := f.queueHead() != nil
	if active && !f.keyHeld {
		if f.owner.host.RegisterKey("CmdOrCtrl+Return", f.keyAllow) == nil {
			f.keyHeld = true
		}
		return
	}
	if !active && f.keyHeld {
		f.owner.host.UnregisterKey("CmdOrCtrl+Return")
		f.keyHeld = false
	}
}

// holdProgress is the risky allow button's fill, 0…1.
func (ap *ApprovalCard) holdProgress(now time.Time) float32 {
	if ap.state != approvalHolding || ap.holdFrom.IsZero() {
		return 0
	}
	return min(float32(now.Sub(ap.holdFrom))/float32(approvalHoldDelay), 1)
}

// holdTick (main thread) advances the deliberate hold. It returns true
// when the hold completed.
func (f *approvalFeature) holdTick(ap *ApprovalCard, now time.Time) bool {
	if ap.state != approvalHolding || ap.holdFrom.IsZero() {
		return false
	}
	if now.Sub(ap.holdFrom) >= approvalHoldDelay {
		f.decide(ap.id, agentnotify.DecisionAllow, "")
		return true
	}
	return false
}

// holdRelease abandons a hold that did not fill: no progress is kept.
func (ap *ApprovalCard) holdRelease() {
	if ap.state == approvalHolding {
		ap.state = approvalShown
		ap.holdFrom = time.Time{}
		ap.bumpView()
	}
}

// The LiveAsk contract: the shell sizes and holds the card, starts its
// countdown on first display and asks it for the result window.

func (ap *ApprovalCard) Active() bool { return ap.state.active() }

func (ap *ApprovalCard) Deadline() time.Time { return ap.deadline }

func (ap *ApprovalCard) Arm(now time.Time) bool {
	return ap.owner.approvalFeature().armDeadline(ap, now)
}

func (ap *ApprovalCard) Expire(now time.Time) {
	ap.owner.approvalFeature().finish(ap, agentnotify.Decision{ID: ap.id, Decision: agentnotify.DecisionPass}, approvalExpired, now)
}

func (ap *ApprovalCard) OnScreen() {
	f := ap.owner.approvalFeature()
	f.mu.Lock()
	f.shown = ap
	f.mu.Unlock()
	f.syncKey()
}

// OffScreen clears a card the shell hid on its own: the global ⌘↩ goes
// with it, and a click on the notch no longer waits behind a ghost card.
func (ap *ApprovalCard) OffScreen() {
	f := ap.owner.approvalFeature()
	f.mu.Lock()
	shown := f.shown == ap
	if shown {
		f.shown = nil
	}
	f.mu.Unlock()
	if shown {
		f.syncKey()
	}
}

// SetApproval saves the group switch and applies it.
func (f *Feature) SetApproval(on bool) {
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.Approval.Enabled = on }) {
		return
	}
	f.approvalApply(on)
}

// SetApprovalTool stores one tool's approval switch and applies it alone.
func (f *Feature) SetApprovalTool(tool agentnotify.Tool, on bool) {
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.Approval.SetToolOn(string(tool), on) }) {
		return
	}
	ap := f.approvalFeature()
	var err error
	if on {
		f.agentFeature().start()
		if exe := f.agentStableExe(); exe != "" {
			err = agentnotify.ConnectApprove(ap.home, f.host.DataDir(), exe, tool)
		}
	} else {
		err = agentnotify.DisconnectApprove(ap.home, f.host.DataDir(), tool)
	}
	ap.rows.recordTool(tool, err)
	ap.refresh()
}

// approvalApply is the group switch's side effects, shared with startup.
func (f *Feature) approvalApply(on bool) {
	ap := f.approvalFeature()
	ap.enabled.Store(on)
	cfg := f.host.Settings()
	if !on {
		failed := map[agentnotify.Tool]string{}
		for _, tool := range agentnotify.Tools() {
			if !tool.Approvable() {
				continue
			}
			if err := agentnotify.DisconnectApprove(ap.home, f.host.DataDir(), tool); err != nil {
				failed[tool] = err.Error()
			}
		}
		ap.rows.setFailed(failed)
		ap.failPending(time.Now())
		if !cfg.AgentNotify.Enabled {
			f.agentFeature().stop()
		}
		ap.refresh()
		return
	}
	f.agentFeature().start()
	exe := f.agentStableExe()
	failed := map[agentnotify.Tool]string{}
	if exe != "" {
		for _, tool := range ap.detected() {
			if cfg.Approval.ToolOff(string(tool)) {
				if err := agentnotify.DisconnectApprove(ap.home, f.host.DataDir(), tool); err != nil {
					failed[tool] = err.Error()
				}
				continue
			}
			if err := agentnotify.ConnectApprove(ap.home, f.host.DataDir(), exe, tool); err != nil {
				failed[tool] = err.Error()
			}
		}
	}
	ap.rows.setFailed(failed)
	ap.refresh()
}

// StartApproval starts the socket at launch when the switch is on.
// It writes nothing: entries belong to the switch being turned on.
func (f *Feature) StartApproval() {
	cfg := f.host.Settings()
	if !cfg.Approval.Enabled {
		return
	}
	ap := f.approvalFeature()
	ap.enabled.Store(true)
	f.agentFeature().start()
	ap.refresh()
}

// refresh recomputes the settings rows' states.
func (f *approvalFeature) refresh() {
	f.rows.refresh(f.owner, f.home, f.owner.host.DataDir(), f.owner.host.Settings().Approval.Enabled, true, agentnotify.StatusApprove)
}

// refreshIfStale recomputes the rows at most once a second while the
// settings page redraws.
func (f *approvalFeature) refreshIfStale() {
	f.rows.refreshIfStale(f.refresh)
}

// settingRow is one detected tool's row state and note.
func (f *approvalFeature) settingRow(tool agentnotify.Tool) (agentnotify.State, string) {
	st, note, _ := f.rows.row(tool)
	return st, note
}

// detected lists installed, approvable tools in settings order.
func (f *approvalFeature) detected() []agentnotify.Tool {
	return f.rows.detected(f.home, true)
}

// cleanReason compresses a typed deny reason to one line of at most 500
// characters, the same shape the hook writes for the agent.
func cleanReason(reason string) string {
	s := strings.Join(strings.Fields(reason), " ")
	if r := []rune(s); len(r) > 500 {
		return string(r[:500])
	}
	return s
}

// approvalProject is the project name on the first line: the cwd's last
// element, or "~" when there is none.
func approvalProject(cwd string) string {
	base := filepath.Base(cwd)
	if base == "." || base == string(filepath.Separator) || base == "" {
		return "~"
	}
	return base
}

// The shell-facing reads the Agent 审批 settings group uses.

// NewApprovalCard analyzes ask and builds its card. The feature's socket
// path and the acceptance gallery both start here.
func NewApprovalCard(owner *Feature, ask agentnotify.Ask, at time.Time) (*ApprovalCard, bool) {
	an, ok := agentnotify.Analyze(ask.Tool, ask.ToolName, ask.Input)
	if !ok {
		return nil, false
	}
	return &ApprovalCard{
		owner: owner, id: ask.ID, ask: ask, analysis: an,
		done:     make(chan agentnotify.Decision, 1),
		shownCh:  make(chan struct{}),
		at:       at,
		deadline: at.Add(owner.approvalWait),
		state:    approvalShown,
	}, true
}

// Preview builds one card in a named acceptance-gallery state. The app
// never calls it; it exists for the screenshot gallery that checks the
// card's layout against the design.
func Preview(f *Feature, ask agentnotify.Ask, at time.Time, state string) (*ApprovalCard, bool) {
	ap, ok := NewApprovalCard(f, ask, at)
	if !ok {
		return nil, false
	}
	switch state {
	case "hold":
		ap.BeginHold(at.Add(-380 * time.Millisecond))
	case "late":
		ap.at = at.Add(-33 * time.Second)
	case "expired":
		ap.Expire(at)
		ap.resultUntil = at.Add(time.Minute)
	case "denied":
		ap.ShowAnswer(agentnotify.DecisionDeny, at)
	case "expanded":
		ap.SetExpanded(true)
	}
	return ap, true
}

// PreviewQueue puts n further requests behind the card, so the gallery can
// draw its +N badge.
func PreviewQueue(f *Feature, n int) {
	feat := f.approvalFeature()
	feat.mu.Lock()
	for range n {
		feat.pending = append(feat.pending, &ApprovalCard{owner: f, id: "preview", state: approvalShown})
	}
	feat.mu.Unlock()
}

// BeginHold starts the risky button's deliberate hold.
func (ap *ApprovalCard) BeginHold(now time.Time) {
	ap.state = approvalHolding
	ap.holdFrom = now
}

// SetExpanded shows or hides the raw detail.
func (ap *ApprovalCard) SetExpanded(on bool) {
	ap.expanded = on
	ap.bumpView()
}

// ShowAnswer turns the card into the result state its verdict produces.
func (ap *ApprovalCard) ShowAnswer(verdict string, now time.Time) {
	st := approvalAllowed
	switch verdict {
	case agentnotify.DecisionDeny:
		st = approvalDenied
	case agentnotify.DecisionPass:
		st = approvalTerminal
	}
	ap.state = st
	ap.verdict = verdict
	ap.resultUntil = now.Add(approvalResultHold)
	ap.bumpView()
}

// PendingApproval is the permission card on screen, nil when none is
// waiting.
func (f *Feature) PendingApproval() *ApprovalCard { return f.approvalFeature().currentAsk() }

// DecideApproval answers the card with id; only an active card decides.
func (f *Feature) DecideApproval(id, verdict, reason string) {
	f.approvalFeature().decide(id, verdict, reason)
}

// ID is the permission request's identifier.
func (ap *ApprovalCard) ID() string { return ap.id }

// Sentence is the agent's own one-line request.
func (ap *ApprovalCard) Sentence(l locales.Messages) string { return ap.analysis.Sentence(l) }

// Expired reports whether the card was handed back by its deadline.
func (ap *ApprovalCard) Expired() bool { return ap.state == approvalExpired }

// ApprovalDetected lists installed, approvable tools in settings order.
func (f *Feature) ApprovalDetected() []agentnotify.Tool { return f.approvalFeature().detected() }

// ApprovalRow is one detected tool's approval state and note.
func (f *Feature) ApprovalRow(tool agentnotify.Tool) (agentnotify.State, string) {
	return f.approvalFeature().settingRow(tool)
}

// RefreshApprovalRows recomputes the settings rows at most once a second.
func (f *Feature) RefreshApprovalRows() { f.approvalFeature().refreshIfStale() }
