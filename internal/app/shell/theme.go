package shell

// The panel's design tokens, in one place: colours, corner radii, spacing,
// type sizes, springs and durations. Everything else references these; a
// number that describes the design belongs here, not in a page.
//
// Colours are white opacities on the black shell, so one palette serves both
// appearances. The only accent is the system blue; the state colours (green,
// orange, red) are the documented exception and appear only where the design
// puts them (status dots, quota rings, cost figures).

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/theme"
)

// Colours. The values the Settings and Rename windows share come from
// internal/theme; the app's own pages keep reading them unqualified.
var (
	accent  = theme.Accent
	ink     = theme.Ink
	ink2    = theme.Ink2
	ink3    = theme.Ink3
	danger  = theme.Danger
	success = theme.Success
)

// The panel's own colours, plus the inks and state colours every page uses.
var (
	fill1   = theme.Fill1   // 悬停底、搜索框、卡片底
	fill2   = theme.Fill2   // 激活胶囊、按钮悬停、分隔线
	fill3   = theme.Fill3   // 进度条与音量条轨道
	warning = theme.Warning // 进行中、5 小时额度、节奏告警

	surface = s.Hex("#000000") // 外壳、固定项、篮子
)

// Corner radii, in points.
const (
	rPage = 24 // 页面外壳底角
	rTile = 12 // 托盘格子
)

// Spacing, in points.
const (
	padX       = 12 // 外壳左右内边距
	padBottom  = 12 // 外壳底边
	bodyGap    = 6  // 顶栏到内容区
	gapGrid    = 4  // 托盘格子、页面图标之间的间距
	actionsGap = 4  // 动作行到页面内容
)

// Durations, in seconds of wall clock.
const (
	durClose     = 220 * time.Millisecond // 收起外壳
	durPeek      = 160 * time.Millisecond // 探头形态之间
	durCapsule   = 380 * time.Millisecond // 完成胶囊长出
	durLongPress = 500 * time.Millisecond // 长按进入编辑
	durFade      = 150 * time.Millisecond // 减少动态效果时唯一保留的淡入淡出
	durToast     = 2500 * time.Millisecond
	durToastFade = 220 * time.Millisecond
)

// Springs: the shell's motion is one vocabulary of overshoot.
var (
	panelOpenSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: 0.18}}
	// levelSpring sizes the shell between the search bar and a page. No
	// bounce: the two content phases already carry the change, and an
	// overshooting height would bounce the content's clip line.
	levelSpring   = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0}}
	contentSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0}, Delay: 40 * time.Millisecond}
	openSpring    = ui.Animation{Spring: ui.SpringOptions{Duration: durCapsule, Bounce: 0.28}}
	closeSpring   = ui.Animation{Spring: ui.SpringOptions{Duration: durClose, Bounce: 0}}
	peekSpring    = ui.Animation{Spring: ui.SpringOptions{Duration: durPeek, Bounce: 0.15}}
	retractSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0}}
	fadeAnimation = ui.Animation{Duration: durFade, Ease: ui.EaseOut}
	// focusDropAnim carries the island's search drop between its own row and
	// the row below the menu bar: 33pt on a bare screen, and it has to travel
	// them without a single frame jumping (issue #6). A spring puts most of
	// its distance into the first frames (the 220ms close spring moved 6pt of
	// it in one), so the channel runs on a trapezoid instead: at 60Hz its
	// fastest frame moves the shell's top 2.5pt, and it rests before the fold
	// does.
	focusDropAnim = ui.Animation{Duration: 280 * time.Millisecond, Ease: focusDropEase}
)

// focusDropEase is focusDropAnim's curve, a trapezoid in normalized time: a
// short start, a steady middle, a short stop. Its slope never exceeds
// 1/(1-ramp) = 1.28, so 33pt over 280ms peaks at 151pt/s — under 3pt in
// one 60Hz frame. Pure; unit-tested.
func focusDropEase(t float32) float32 {
	const ramp = float32(0.22)
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	v := 1 / (1 - ramp)
	switch {
	case t < ramp:
		return v * t * t / (2 * ramp)
	case t <= 1-ramp:
		return v * (t - ramp/2)
	default:
		u := 1 - t
		return 1 - v*u*u/(2*ramp)
	}
}

// reduceMotion reports whether motion should collapse to fades only.
func reduceMotion() bool { c := ui.Current(); return c.Preferences().ReduceMotion }

// fadeOr returns the spring-backed animation normally and the plain fade
// when the desktop asks for less motion: no scale, no travel, no bounce.
func fadeOr(a ui.Animation) ui.Animation {
	if reduceMotion() {
		return fadeAnimation
	}
	return a
}
