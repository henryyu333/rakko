package settingsui

// The Settings window's shared visual primitives: the row frame, its 13pt
// label, the pinned text line box, the 26pt button and the 28pt segmented
// control. The Settings window and the 重新命名 window both draw with these,
// so the two stay pixel-identical while their sessions live in different
// packages.

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"rakko/internal/theme"
)

// Metrics from design/explore/settings-v6.html, shared by every page.
const (
	RowMinHeight = 44
	RowPadX      = 14
	RowPadY      = 7
	RowMark      = 18 // base artwork scale shared with home_page.go and agent_logos.go
	MarkSlot     = 20 // v6 .r .lg slot (16pt artwork inside 20×20)
	MarkArt      = 16
)

// Fit, when a test installs it, reports single-line labels wider than their
// layout box.
var Fit func(string)

// Line is the design's line height for a Settings font size: the mock's 1.35
// line-height in points. The macOS system font and Segoe UI + Microsoft YaHei
// UI have different ascent and descent at the same size (about two points at
// 12pt), which would move every row and the window's own content height apart;
// pinning the line box makes both platforms lay out to the same heights.
func Line(size float32) float32 { return size * 1.35 }

// Text is a Settings text at size with that pinned line box.
func Text(c *ui.Context, text string, size float32) ui.Element {
	return ui.Text(c, text).FontSize(size).FixedLineHeight(Line(size))
}

// Label is a single-line Settings text with an optional weight, checked for
// cutting when a test installed Fit.
func Label(c *ui.Context, text string, size float32, weight int) ui.Element {
	t := Text(c, text, size).SingleLine()
	if weight != 0 {
		t.FontWeight(weight)
	}
	if Fit != nil {
		if b := t.Bounds(); b.W > 0 {
			mw, _ := c.MeasureText(0, ui.Span{Text: text, Size: size, Weight: weight})
			if mw > b.W+0.5 {
				Fit(fmt.Sprintf("%q needs %.1fpt, box is %.1fpt (size %g): the label is cut", text, mw, b.W, size))
			}
		}
	}
	return t
}

// Sep is a 1pt hairline between two rows: inset 14pt on the left and flush on
// the right.
func Sep(c *ui.Context, key string) {
	ui.Row(c.Key("sep-"+key)).FillWidth().Padding(0, 0, 0, RowPadX).Children(func() {
		ui.Box(c.Key("line")).Height(1).FillWidth().Background(theme.SettingsSeparator)
	})
}

// RowLine is one row's frame: 44pt minimum height, 7pt vertical and 14pt
// horizontal padding, 14pt gap.
func RowLine(c *ui.Context, key string) ui.Element {
	return ui.Row(c.Key("row-"+key)).FillWidth().MinHeight(RowMinHeight).
		AlignItems(ui.Center).Gap(14).Padding(RowPadY, RowPadX)
}

// RowText is a row's 13pt label with an optional caption underneath.
func RowText(c *ui.Context, label, caption string) {
	RowTextColor(c, label, caption, theme.SettingsInkMuted)
}

// RowTextColor is RowText with the caption in captionColor.
func RowTextColor(c *ui.Context, label, caption string, captionColor ui.Color) {
	ui.Column(c.Key("text")).Gap(1).Grow(1).MinWidth(0).Children(func() {
		Label(c, label, 13, 400).TextColor(theme.Ink)
		if caption != "" {
			Text(c, caption, 11.5).TextColor(captionColor)
		}
	})
}

// Button is the 26pt v6 pill-rect button (#24252A, hover #2E2F35).
func Button(c *ui.Context, key, label string, primary bool, fn func()) ui.Element {
	b := ui.ButtonBase(c.Key("btn-"+key)).Height(26).Shrink(0).Radius(7).Padding(0, 12, 0, 12).
		AlignItems(ui.Center).Label(label)
	fg := theme.Ink
	if primary {
		b.Background(theme.Ink)
		fg = ui.RGB(0, 0, 0)
	} else {
		b.Background(theme.SettingsControl)
		if b.Hovered() {
			b.Background(theme.SettingsControlHover)
		}
	}
	b.Children(func() {
		t := Text(c, label, 12).SingleLine().TextColor(fg)
		if primary {
			t.FontWeight(700)
		}
	})
	if b.Clicked() {
		fn()
	}
	return b
}

// Segmented builds the 28pt v6 segmented control using one shared path across
// platforms. Each segment's text baseline is measured via ShapeText so mixed
// CJK/ASCII controls (e.g. 跟随系统 / 简体中文 / English) share one visual
// baseline inside their 24pt segments.
func Segmented(c *ui.Context, key, label string, selected *int, labels ...string) ui.Element {
	return SegmentedWidth(c, key, label, selected, false, labels...)
}

// SegmentedWidth is Segmented, optionally stretching each segment to an equal
// share of a full-width track (the rename window's mode picker); Settings'
// rows keep the control at its intrinsic width.
func SegmentedWidth(c *ui.Context, key, label string, selected *int, fill bool, labels ...string) ui.Element {
	const segH = float32(24)
	font := ui.Font{Family: c.Theme().Font, Size: 12}
	baselines := make([]float32, len(labels))
	var maxBaseline float32
	for i, segLabel := range labels {
		tl := ui.ShapeText(segLabel, font, 0)
		_, th := tl.Size()
		if lines := tl.Lines(); len(lines) > 0 {
			b := (segH-th)/2 + lines[0].Baseline
			baselines[i] = b
			if b > maxBaseline {
				maxBaseline = b
			}
		}
	}

	parts := ui.SegmentedBase(c.Key("seg-"+key), selected, len(labels))
	g := parts.Track.Height(28).AlignItems(ui.Stretch).
		Padding(2).Gap(2).Radius(8).Background(theme.SettingsControl).Label(label)
	if fill {
		g.FillWidth()
	} else {
		g.Shrink(0)
	}
	g.Children(func() {
		for i, segLabel := range labels {
			s := parts.Segment(i)
			top, bot := float32(0), float32(0)
			if dy := maxBaseline - baselines[i]; dy > 0.05 {
				// Centering a child shifts its y by (padTop - padBot)/2; doubling dy
				// moves the text down by dy so all segments share maxBaseline.
				top = dy * 2
			}
			s.Height(segH).Padding(top, 12, bot, 12).Radius(6)
			if fill {
				s.Grow(1)
			}
			fg := theme.Ink2
			switch {
			case i == *selected:
				s.Background(theme.SettingsSegmentSelected).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.25))
				fg = theme.Ink
			case s.Hovered():
				s.Background(ui.RGBA(255, 255, 255, 0.05))
			}
			s.Children(func() {
				ui.Text(c, segLabel).SingleLine().FontSize(12).TextColor(fg)
			})
		}
	})
	return g
}

// CapsuleRow builds the floating pill container shared by the panel's
// bottom page capsule and the Settings window's top island.
func CapsuleRow(c *ui.Context, key string, h, pad, gap float32) ui.Element {
	return ui.Row(c.Key(key)).Height(h).Radius(h/2).Padding(0, pad, 0, pad).
		Gap(gap).AlignItems(ui.Center).Border(0.5, ui.RGBA(255, 255, 255, 0.14))
}

// CapsuleButton builds one pill button inside a navigation island. Callers
// populate its children so both fixed-width and expanding-label tabs share
// the same pill construction.
func CapsuleButton(c *ui.Context, key, label string, w, h float32, activeBg, hoverBg ui.Color, active, tooltip bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(h).Radius(h / 2).Center().Label(label)
	if w > 0 {
		b.Width(w)
	}
	if tooltip {
		b.Tooltip(label)
	}
	switch {
	case active:
		b.Background(activeBg)
	case b.Hovered():
		b.Background(hoverBg)
	}
	return b
}
