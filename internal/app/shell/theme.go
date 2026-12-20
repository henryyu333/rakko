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
	accent   = theme.Accent
	ink      = theme.Ink
	ink2     = theme.Ink2
	ink3     = theme.Ink3
	danger   = theme.Danger
	success  = theme.Success
	accent16 = accent.Alpha(0.16) // 网格选中底
	accent24 = theme.Accent24     // 列表选中底
)

// The panel's own colours, plus the inks and state colours every page uses.
var (
	fill1    = theme.Fill1    // 悬停底、搜索框、卡片底
	fill2    = theme.Fill2    // 激活胶囊、按钮悬停、分隔线
	fill3    = theme.Fill3    // 进度条与音量条轨道
	progress = theme.Progress // 进度条已播部分
	warning  = theme.Warning  // 进行中、5 小时额度、节奏告警

	// Surfaces outside the pure-black shell: raised cards over it, the ⊖
	// badge, and the glyph knockout inside a coloured dot.
	surface      = s.Hex("#000000")   // 外壳、固定项、篮子
	surfaceRaise = theme.SurfaceRaise // 悬停明细、目录卡片、格式角标
	surfaceBadge = s.Hex("#3A3A3C")   // ⊖ 移除角标
	knockout     = s.Hex("#000000")   // 彩色圆点上的字
)

// Corner radii, in points.
const (
	rPage = 24 // 页面外壳底角
	rCard = 14 // 卡片、投放区、明细浮层
	rTile = 12 // 托盘格子
	rRow  = 8  // 列表行、搜索框
	rPill = 11 // 22pt 胶囊
)

// Spacing, in points.
const (
	padX        = 12 // 外壳左右内边距
	padBottom   = 12 // 外壳底边
	bodyGap     = 6  // 顶栏到内容区
	cardGap     = 6  // 卡片之间的间距
	gapGrid     = 4  // 托盘格子、页面图标之间的间距
	bodyActions = 22 // 页面在内容区顶部的动作行
	actionsGap  = 4  // 动作行到页面内容
)

// Type sizes, in points (HIG: macOS body 13, small 11, footnote 10; no thin
// weights, 9pt floor).
const (
	typeTitle   = 15             // 正在播放页的歌名
	typeBody    = theme.TypeBody // 正文、行文字
	typeCallout = 12             // 动作卡标题、剪贴板正文
	typeSub     = 11             // 小标题、胶囊、返回行
	typeFoot    = 10.5           // 格子文件名、来源 · 时间
	typeMini    = 10             // 计数、单位
	typeMicro   = 9              // 图表标签
)

// Durations, in seconds of wall clock.
const (
	durTab       = 240 * time.Millisecond // 切页：胶囊滑动、旧页淡出后新页淡入
	durClose     = 220 * time.Millisecond // 收起外壳
	durCloseFade = 120 * time.Millisecond // 收起时内容先淡出
	durPeek      = 160 * time.Millisecond // 探头形态之间
	durCapsule   = 380 * time.Millisecond // 完成胶囊长出
	durSettle    = 300 * time.Millisecond // 松手吸附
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
	shakeSpring   = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0}}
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

// Symbols the pages share.
var (
	checkSymbol    = symbol(`<path d="M5 12.5l4.5 4.5L19 7.5"/>`)
	warnSymbol     = symbol(`<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5v5.5M12 16.5v.1"/>`)
	downloadSymbol = symbol(`<path d="M12 4v10m-4-4 4 4 4-4M5 19h14"/>`)
)
