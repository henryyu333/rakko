package prefs

// The one reduced-motion rule the window shares with the shell: springs
// collapse to a plain fade.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var fadeAnimation = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}

// reduceMotion reports whether motion should collapse to fades only. It is
// read when a view or control is made, so the value is intentionally read
// once for that control's animation choice.
func reduceMotion() bool {
	return ui.Untrack(func() bool {
		c := ui.Current()
		return c.Preferences().ReduceMotion
	})
}

// fadeOr returns the spring-backed animation normally and the plain fade
// when the desktop asks for less motion: no scale, no travel, no bounce.
func fadeOr(a ui.Animation) ui.Animation {
	if reduceMotion() {
		return fadeAnimation
	}
	return a
}
