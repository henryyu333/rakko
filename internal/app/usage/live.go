package usage

// The cards this feature draws on the notch: an agent's completion and its
// permission request. The shell's live queue sizes, draws and holds them;
// the feature keeps their state. The interfaces use only plain values and
// exported methods, so the shell can hold them without knowing the types.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

// LiveCard is one card the shell shows in the notch's lower band.
type LiveCard interface {
	// Size is the shell box the card needs at the current notch geometry.
	Size() (w, h float32)
	// Draw paints the card inside that box; k is the peek's progress.
	Draw(c *ui.Context, w, h, k float32) ui.Element
	// StatusLine is the card's one spoken sentence.
	StatusLine(l locales.Messages) string
}

// LiveAsk is a LiveCard that waits for a decision. The shell starts its
// countdown when the card first reaches the screen and hands it the
// keyboard's ⌘↩ while it can still be answered.
type LiveAsk interface {
	LiveCard
	// Active reports whether the card may still take a decision.
	Active() bool
	// Deadline is when an unanswered card is handed back.
	Deadline() time.Time
	// Arm starts the countdown on first display; false when the hook's
	// remaining budget is too small to show the card.
	Arm(now time.Time) bool
	// Expire turns an armed card into its timed-out result.
	Expire(now time.Time)
	// OnScreen tells the card its feature that the shell is showing it.
	OnScreen()
	// OffScreen tells it the shell stopped showing it before the feature
	// finished the card: its hold ran out or another event took the notch.
	OffScreen()
}
