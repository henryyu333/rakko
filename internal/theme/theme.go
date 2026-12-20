// Package theme holds the dark theme of the Settings and Rename windows and
// the palette values they share with the panel, so a window never has to
// call back into the app for its colours.
//
// The panel's own radii, spacing, type sizes, durations and springs live in
// internal/app/shell/theme.go; only the values these two windows need are here.
package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The palette the windows share with the panel.
var (
	Accent        = s.Hex("#0A84FF") // 唯一的强调色
	AccentHover   = Accent.Mix(s.RGB(255, 255, 255), 0.18)
	AccentPressed = Accent.Mix(s.RGB(0, 0, 0), 0.16)
	Accent24      = Accent.Alpha(0.24)          // 列表选中底
	Ink           = s.Hex("#F5F5F7")            // 主文字、主图标
	Ink2          = s.RGBA(255, 255, 255, 0.62) // 次文字、非激活图标
	Ink3          = s.RGBA(255, 255, 255, 0.48) // 辅助说明、时间、计数（4.9:1，HIG 4.5:1）
	Fill2         = s.RGBA(255, 255, 255, 0.10) // 激活胶囊、按钮悬停、分隔线
	// Fill1 is the panel's 6% white: hover fills, search boxes, card backs.
	Fill1 = s.RGBA(255, 255, 255, 0.06)
	// Fill3 is the progress and volume track; Progress is its played part.
	Fill3    = s.RGBA(255, 255, 255, 0.16)
	Progress = s.RGBA(255, 255, 255, 0.88)
	// ChartGrid and ChartBase draw a usage chart's grid and baseline;
	// PopoverEdge outlines a floating detail card.
	ChartGrid   = s.RGBA(255, 255, 255, 0.08)
	ChartBase   = s.RGBA(255, 255, 255, 0.12)
	PopoverEdge = s.RGBA(255, 255, 255, 0.12)
	// PinEdge outlines a desktop pin — a tool card or a pinned picture —
	// so it reads on any wallpaper.
	PinEdge = s.RGBA(255, 255, 255, 0.14)
	Danger  = s.Hex("#FF453A") // 错误、额度告急
	Success = s.Hex("#30D158") // 成功、费用绿
	// Warning is the panel's in-progress orange: 5-hour quota, pace alarms.
	Warning       = s.Hex("#FF9F0A")
	Control       = s.Hex("#1F2024")             // 按钮、分段轨道、键帽
	ControlHover  = s.Hex("#2A2C31")             // 悬停
	controlActive = s.Hex("#34363C")             // 分段选中
	CardEdge      = s.RGBA(255, 255, 255, 0.035) // 卡片描边
)

// Surfaces outside the pure-black shell and the body type size every feature
// page shares.
const (
	TypeBody = 13 // 正文、行文字

	// SheetW and SheetH are the expanded panel's resting size; pages that
	// need another size ask the shell for it.
	SheetW = 440
	SheetH = 250

	// PageActionH is a page's action row height and PageActionGap the gap
	// under it before the content box. The 首次引导 draws its own action
	// row at the same metrics as every other page.
	PageActionH   = 22
	PageActionGap = 4
)

var SurfaceRaise = s.Hex("#1C1C1E") // 悬停明细、目录卡片、格式角标

// The Settings window's own surfaces. Its page panel and the cards inside
// sit a step above the black shell, and its controls have tints the panel's
// black-on-black cards never needed.
var (
	SettingsBackground       = s.Hex("#0B0B0D")
	SettingsIslandBackground = s.Hex("#1B1C1F")
	SettingsCardBackground   = s.Hex("#17181B")
	SettingsInkMuted         = s.RGBA(255, 255, 255, 0.45)
	SettingsSeparator        = s.RGBA(255, 255, 255, 0.07)
	SettingsControl          = s.Hex("#24252A")
	SettingsControlHover     = s.Hex("#2E2F35")
	SettingsSegmentSelected  = s.Hex("#3B3C42")
	SettingsRowHover         = s.RGBA(255, 255, 255, 0.03)
	SettingsTile             = s.Hex("#0F1012")
	SettingsTileRim          = s.RGBA(255, 255, 255, 0.06)
	SettingsSwitchOff        = s.RGBA(255, 255, 255, 0.17)
	SettingsUnsetRim         = s.RGBA(255, 255, 255, 0.16)
	SettingsIslandOn         = s.RGBA(255, 255, 255, 0.12)
)

// settingsTheme is the base theme; SettingsThemeFor sets the platform font.
var settingsTheme = func() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = SettingsBackground
	t.Accent = Accent
	t.AccentHover = AccentHover
	t.AccentPressed = AccentPressed
	t.Surface = Control
	t.SurfaceHover = ControlHover
	t.SurfacePressed = controlActive
	t.Border = CardEdge
	t.Text = Ink
	t.TextMuted = Ink2
	t.Danger = Danger
	t.Success = Success
	t.Focus = s.RGBA(10, 132, 255, 0.55)
	t.Scrollbar = s.RGBA(255, 255, 255, 0.18)
	t.ScrollbarWidth = 3
	t.Radius = 9
	t.Spacing = 42.0 / 9
	t.FontSize = 12.5
	return t
}()

// SettingsThemeFor is the dark theme used by the Settings and Rename
// windows. Windows sets Segoe UI + Microsoft YaHei UI so CJK/ASCII typography
// aligns cleanly; macOS keeps the system UI font.
func SettingsThemeFor(windows bool) *ui.Theme {
	t := *settingsTheme
	if windows {
		t.Font = "Segoe UI, Microsoft YaHei UI"
	} else {
		t.Font = ""
	}
	return &t
}
