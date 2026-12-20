package prefs

// The one reduced-motion rule the window shares with the shell: springs
// collapse to a plain fade.

import (
	"time"

	"github.com/egoist/mygo/ui"
)

var fadeAnimation = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}

// reduceMotion reports whether motion should collapse to fades only.
func reduceMotion(c *ui.Context) bool { return c.Preferences().ReduceMotion }

// fadeOr returns the spring-backed animation normally and the plain fade
// when the desktop asks for less motion: no scale, no travel, no bounce.
func fadeOr(c *ui.Context, a ui.Animation) ui.Animation {
	if reduceMotion(c) {
		return fadeAnimation
	}
	return a
}
