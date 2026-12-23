//go:build darwin

package shell

// A shell-side stand-in for a module-owned live card, for tests that care
// about the notch's queue rather than the card's content.

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appusage "rakko/internal/app/usage"
	"rakko/locales"
)

type fakeAskCard struct {
	active    bool
	deadline  time.Time
	offscreen int
}

func (c *fakeAskCard) Size() (float32, float32) { return 360, 120 }

func (c *fakeAskCard) Draw(w, h, k float32) ui.Element {
	return ui.Box().Key("fake-ask").Style(s.Width(w), s.Height(h))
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
