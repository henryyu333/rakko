package tray

// The summon basket's placement and lifetime, headless: the card's frame
// stays on screen, its three faces say the right thing, and a drop the
// system already acknowledged survives the pending close.

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

func basketFeature(t *testing.T) (*Feature, *store.Store) {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	h := newFixtureHost()
	h.store = s
	return NewWithSeams(h, DefaultSeams()), s
}

// TestBasketFrameStaysInsideVisible clamps the card into the display's
// visible frame: never under the menu bar, never off-screen.
func TestBasketFrameStaysInsideVisible(t *testing.T) {
	vis := mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 920}
	fits := func(r mygo.Rectangle) bool {
		return r.X >= vis.X && r.Y >= vis.Y &&
			r.X+r.Width <= vis.X+vis.Width && r.Y+r.Height <= vis.Y+vis.Height
	}
	for _, c := range []mygo.Point{
		{X: 100, Y: 100},  // middle: card lands down-right
		{X: 1480, Y: 900}, // bottom-right corner: flips left/above
		{X: 0, Y: 25},     // top-left corner
		{X: 1510, Y: 25},  // top-right corner
		{X: 700, Y: 26},   // just under the menu bar
		{X: 1490, Y: 919}, // one point of room left/down
	} {
		if r := basketFrame(vis, c); !fits(r) {
			t.Fatalf("cursor %+v produced out-of-bounds frame %+v", c, r)
		}
	}
	// A display whose WorkArea starts away from the origin (secondary
	// screen above/beside the main one) still clamps inside itself.
	vis2 := mygo.Rectangle{X: -1440, Y: -1080, Width: 1440, Height: 1030}
	for _, c := range []mygo.Point{{X: -1400, Y: -1070}, {X: -20, Y: -60}} {
		r := basketFrame(vis2, c)
		if r.X < vis2.X || r.Y < vis2.Y || r.X+r.Width > vis2.X+vis2.Width || r.Y+r.Height > vis2.Y+vis2.Height {
			t.Fatalf("secondary display: cursor %+v produced out-of-bounds frame %+v", c, r)
		}
	}
}

// TestBasketViewStates covers the card's three visual states headlessly:
// idle prompt, then the confirmation after BasketReceive.
func TestBasketViewStates(t *testing.T) {
	f, s := basketFeature(t)
	view := ui.NewTester(f.BasketView, BasketWidth, BasketHeight)
	if !view.HasText("放到这里") {
		t.Fatal("basket card does not show the drop prompt")
	}
	f.BasketReceive(transfer.TextData("hello"))
	if len(s.Items) != 1 || s.Items[0].Text != "hello" {
		t.Fatal("drop on the basket did not reach the store")
	}
	view.Frame()
	if !view.HasText("已放入 Rakko") {
		t.Fatal("basket card does not show the confirmation")
	}
	if f.basket.hideAt.IsZero() {
		t.Fatal("confirmation did not arm the auto-close timer")
	}
}

// TestBasketViewFailedIntake: a drop the store rejects (here a malformed
// PNG) must surface as a failure in the card, never as "已放入 Rakko".
func TestBasketViewFailedIntake(t *testing.T) {
	f, s := basketFeature(t)
	f.BasketReceive(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, []byte("not a png")))))
	if len(s.Items) != 0 {
		t.Fatal("a malformed PNG was stored")
	}
	if !f.basket.failed || f.basket.dropped {
		t.Fatal("failed intake marked the card as confirmed")
	}
	if f.basket.hideAt.IsZero() {
		t.Fatal("failed intake did not arm the display timer")
	}
	view := ui.NewTester(f.BasketView, BasketWidth, BasketHeight)
	if view.HasText("已放入 Rakko") {
		t.Fatal("failed intake still shows the success confirmation")
	}
	if !view.HasText("放入失败") {
		t.Fatal("failed intake does not surface in the card")
	}
}

// TestBasketPendingCloseKeepsAcceptedDrop is the regression test for the
// pending-close window: a drop accepted by the card must reach the store
// even when the pointer has already left and the monitor has requested
// the close — the close only takes effect on the next render, after
// DropData has been consumed.
func TestBasketPendingCloseKeepsAcceptedDrop(t *testing.T) {
	f, s := basketFeature(t)
	f.basket = basketState{shown: true, frame: mygo.Rectangle{X: 100, Y: 100, Width: BasketWidth, Height: BasketHeight}}
	// Drag ends with the pointer already outside the card: the monitor
	// requests the close instead of destroying the window outright.
	f.host.(*fixtureHost).dragging = false
	f.BasketTick(time.Now(), mygo.Point{X: 900, Y: 900})
	if !f.basket.closing {
		t.Fatal("drag end with the pointer outside did not request a close")
	}
	if !f.basket.shown {
		t.Fatal("the close destroyed the card before its last render")
	}
	// The acknowledged drop lands during the closing render.
	f.BasketReceive(transfer.TextData("late drop"))
	if f.basket.closing {
		t.Fatal("an incoming drop failed to cancel the pending close")
	}
	if len(s.Items) != 1 || s.Items[0].Text != "late drop" {
		t.Fatal("the accepted drop was lost to the pending close")
	}
	if !f.basket.dropped || !f.basket.shown {
		t.Fatal("the card did not switch to its confirmation state")
	}
}

// TestBasketPendingCloseRendersAway: with no drop arriving, the requested
// close completes on the next render and releases the card.
func TestBasketPendingCloseRendersAway(t *testing.T) {
	f, _ := basketFeature(t)
	f.basket = basketState{shown: true, frame: mygo.Rectangle{X: 100, Y: 100, Width: BasketWidth, Height: BasketHeight}}
	view := ui.NewTester(f.BasketView, BasketWidth, BasketHeight)
	f.host.(*fixtureHost).dragging = false
	f.BasketTick(time.Now(), mygo.Point{X: 900, Y: 900})
	if !f.basket.closing {
		t.Fatal("drag end with the pointer outside did not request a close")
	}
	view.Frame()
	if f.basket.shown {
		t.Fatal("the pending close never took effect")
	}
}
