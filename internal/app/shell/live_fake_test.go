//go:build darwin

package shell

// A shell-side stand-in for a module-owned live card, for tests that care
// about the notch's queue rather than the card's content.

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appusage "rakko/internal/app/usage"
	"rakko/locales"
)

type fakeAskCard struct {
	active    bool
	deadline  time.Time
	offscreen int
	w, h      float32
	drawnW    float32
	drawnH    float32
}

func (c *fakeAskCard) Size() (float32, float32) {
	if c.w > 0 {
		return c.w, c.h
	}
	return 360, 120
}

func (c *fakeAskCard) Draw(w, h, k float32) ui.Element {
	c.drawnW, c.drawnH = w, h
	return ui.Box().Key("fake-ask").Style(s.Width(w), s.Height(h)).Label("fake-ask")
}

func (c *fakeAskCard) StatusLine(l locales.Messages) string { return "" }

func (c *fakeAskCard) Active() bool { return c.active }

func (c *fakeAskCard) Deadline() time.Time { return c.deadline }

func (c *fakeAskCard) Arm(now time.Time) bool { return true }

func (c *fakeAskCard) Expire(now time.Time) { c.active = false }

func (c *fakeAskCard) OnScreen() {}

func (c *fakeAskCard) OffScreen() { c.offscreen++ }

// The shell hiding a card on its own tells it, so a module never thinks a
// card it no longer shows still holds the notch or the keyboard.
func TestLiveQueueTellsTheCardItLeftTheScreen(t *testing.T) {
	now := time.Now()
	card := &fakeAskCard{active: true, deadline: now.Add(time.Second)}
	a := &rakko{live: liveQueue{
		cur:   liveEvent{kind: liveAgentAsk, card: card},
		until: now.Add(time.Second),
		shown: true,
	}}
	if ev, ok := a.liveNow(now.Add(2*time.Second), true); ok || ev.card != nil {
		t.Fatalf("an expired card stayed on screen: %+v ok=%v", ev, ok)
	}
	if card.offscreen != 1 {
		t.Fatalf("the hidden card was told %d times, want once", card.offscreen)
	}
}

var _ appusage.LiveAsk = (*fakeAskCard)(nil)

// A finished approval keeps its result on the notch for a short window;
// the shell keeps stepping frames for that window so the fold happens even
// if the single wake timer is late.
func TestPanelBusyKeepsFramesForApprovalResult(t *testing.T) {
	now := time.Now()
	card := &fakeAskCard{active: false}
	a := liveRakko()
	a.live = liveQueue{
		cur:   liveEvent{kind: liveAgentAsk, card: card},
		until: now.Add(800 * time.Millisecond),
		shown: true,
	}
	if !a.panelBusy(now) {
		t.Fatal("panelBusy is false while an approval result is still showing")
	}
	if a.panelBusy(now.Add(900 * time.Millisecond)) {
		t.Fatal("panelBusy stayed true after the approval result window")
	}
}

// A card that changes its own size (for example the approval card opening
// its deny-reason row) must be rebuilt at the new size, not keep the box
// it was first mounted in.
func TestLiveCardRebuildsWhenSizeChanges(t *testing.T) {
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = false
	a.win = &mygo.Window{}
	a.settings.Approval.Enabled = true
	v := newRealTester(a.view, 800, 360)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	now := time.Now()
	card := &fakeAskCard{active: true, w: 360, h: 120, deadline: now.Add(45 * time.Second)}
	a.pushLive(liveEvent{kind: liveAgentAsk, card: card}, 45*time.Second, now)
	for range 20 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if card.drawnH < 119 || card.drawnH > 121 {
		t.Fatalf("initial card drawn at height %.1f, want 120", card.drawnH)
	}
	card.h = 160
	a.invalidatePanelView()
	for range 30 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if card.drawnH != 160 {
		t.Fatalf("card after growing drawn at height %.1f, want 160", card.drawnH)
	}
}

// A status capsule covers a waiting request for four seconds. The request's
// result must still leave after its own short hold: the wait since the
// capsule used to be added to it, and the timed out card stayed for as long
// again, holding back the next request.
func TestApprovalResultHoldIgnoresAnEarlierCapsule(t *testing.T) {
	now := time.Now()
	start := now.Add(-45 * time.Second)
	const hold = 800 * time.Millisecond
	for name, capsuleAt := range map[string]time.Time{
		"capsule long gone":   start.Add(10 * time.Second),
		"capsule still there": now.Add(-time.Second),
	} {
		t.Run(name, func(t *testing.T) {
			card := &fakeAskCard{active: true, deadline: now}
			a := liveRakko()
			a.settings.Approval.Enabled = true
			a.live = liveQueue{cur: liveEvent{kind: liveAgentAsk, card: card}, until: now, shown: true}
			capsuleEnd := capsuleAt.Add(4 * time.Second)
			a.fb.show("已复制", statusOK, capsuleEnd, capsuleAt)
			a.fb.arm(capsuleAt)
			if _, ok := a.liveNow(capsuleAt, true); ok {
				t.Fatal("the card showed through the capsule")
			}
			if capsuleEnd.Before(now) {
				if _, ok := a.liveNow(capsuleEnd, true); !ok {
					t.Fatal("the card did not come back after the capsule")
				}
			}
			card.active = false
			a.SetLiveUntil(card, now.Add(hold))
			shownAt := now
			if capsuleEnd.After(now) {
				shownAt = capsuleEnd
			}
			if _, ok := a.liveNow(shownAt, true); !ok {
				t.Fatal("the result never showed")
			}
			if _, ok := a.liveNow(shownAt.Add(hold+50*time.Millisecond), true); ok {
				t.Fatalf("the result outlived its hold by %v", a.live.until.Sub(shownAt.Add(hold)))
			}
		})
	}
}
