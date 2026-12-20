//go:build windows

package tray

import (
	"testing"
	"time"
)

// A new drag session cancels the edge-open grace it did not arm: the panel
// must not keep waiting for an Offer that belongs to the previous drag.
func TestResetHoverOfferCancelsTheArmedWait(t *testing.T) {
	f, h := dropFeature(t, nil)
	h.dragging = true
	h.edgeOpened = true
	f.ArmHoverWait(true)
	if !f.AwaitingHoverOffer(time.Now()) {
		t.Fatal("the edge-open grace was not armed")
	}
	f.ResetHoverOffer(4)
	if f.AwaitingHoverOffer(time.Now()) {
		t.Fatal("the new session kept awaiting the previous drag's Offer")
	}
}
