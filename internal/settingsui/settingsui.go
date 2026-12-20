package settingsui

// The Settings window's shared visual primitives: the row frame, its 13pt
// label, the pinned text line box, the 26pt button and the 28pt segmented
// control. The Settings window and the 重新命名 window both draw with these,
// so the two stay pixel-identical while their sessions live in different
// packages.

import (
	"fmt"

	"github.com/egoist/mygo/style"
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
func Text(text string, size float32) ui.Element {
	return ui.Text(text).Style(style.FontSize(size), style.FixedLineHeight(Line(size)))
}

// Label is a single-line Settings text with an optional weight, checked for
// cutting when a test installed Fit.
func Label(text string, size float32, weight int) ui.Element {
	t := Text(text, size).Style(style.SingleLine(true), style.FontWeight(style.Weight(weight)))
	if Fit != nil {
		el := t
		ui.AfterFrame(func() {
			b := el.Bounds()
			if b.W <= 0 {
				return
			}
			c := ui.Current()
			mw := c.ShapeText(text, style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight))), 0).Width
			if mw > b.W+0.5 {
				Fit(fmt.Sprintf("%q needs %.1fpt, box is %.1fpt (size %g): the label is cut", text, mw, b.W, size))
			}
		})
	}
	return t
}

// Sep is a 1pt hairline between two rows: inset 14pt on the left and flush on
// the right.
func Sep(key string) {
	ui.Row().Key("sep-"+key).Style(style.Width(style.Fill), style.Padding(0, 0, 0, RowPadX)).Children(func() {
		ui.Box().Key("line").Style(style.Height(1), style.Width(style.Fill), style.Background(theme.SettingsSeparator))
	})
}

// RowLine is one row's frame: 44pt minimum height, 7pt vertical and 14pt
// horizontal padding, 14pt gap.
func RowLine(key string) ui.Element {
	return ui.Row().Key("row-"+key).Style(style.Width(style.Fill), style.MinHeight(RowMinHeight), style.Align(style.Center), style.Gap(14), style.Padding(RowPadY, RowPadX))
}

// RowText is a row's 13pt label with an optional caption underneath.
func RowText(label, caption string) {
	RowTextColor(label, caption, theme.SettingsInkMuted)
}

// RowTextColor is RowText with the caption in captionColor.
func RowTextColor(label, caption string, captionColor style.Color) {
	ui.Column().Key("text").Style(style.Gap(1), style.Grow(1), style.MinWidth(0)).Children(func() {
		Label(label, 13, 400).Style(style.TextColor(theme.Ink))
		if caption != "" {
			Text(caption, 11.5).Style(style.TextColor(captionColor))
		}
	})
}

// Button is the 26pt v6 pill-rect button (#24252A, hover #2E2F35).
func Button(key, label string, primary bool, fn func()) ui.Element {
	fg := theme.Ink
	attrs := []style.Attr{style.Height(26), style.NoShrink(true), style.Radius(7), style.Padding(0, 12, 0, 12), style.Align(style.Center)}
	if primary {
		fg = style.RGB(0, 0, 0)
		attrs = append(attrs, style.Background(theme.Ink))
	} else {
		attrs = append(attrs, style.Background(theme.SettingsControl), style.Hover(style.Background(theme.SettingsControlHover)))
	}
	b := ui.ButtonBase().Key("btn-" + key).Style(attrs...).Label(label)
	b.Children(func() {
		textAttrs := []style.Attr{style.SingleLine(true), style.TextColor(fg)}
		if primary {
			textAttrs = append(textAttrs, style.FontWeight(style.Bold))
		}
		Text(label, 12).Style(textAttrs...)
	})
	b.OnClick(func() {
		fn()
	})
	return b
}

// Segmented builds the 28pt v6 segmented control using one shared path across
// platforms. Each segment's text baseline is measured via ShapeText so mixed
// CJK/ASCII controls (e.g. 跟随系统 / 简体中文 / English) share one visual
// baseline inside their 24pt segments.
func Segmented(key, label string, selected *ui.Signal[int], labels ...string) ui.Element {
	return SegmentedWidth(key, label, selected, false, labels...)
}

// SegmentedWidth is Segmented, optionally stretching each segment to an equal
// share of a full-width track (the rename window's mode picker); Settings'
// rows keep the control at its intrinsic width.
func SegmentedWidth(key, label string, selected *ui.Signal[int], fill bool, labels ...string) ui.Element {
	c := ui.Current()
	const segH = float32(24)
	fontStyle := style.FontSize(12)
	baselines := make([]float32, len(labels))
	var maxBaseline float32
	for i, segLabel := range labels {
		tl := c.ShapeText(segLabel, fontStyle, 0)
		th := tl.Height
		if len(tl.Lines) > 0 {
			b := (segH-th)/2 + tl.Lines[0].Baseline
			baselines[i] = b
			if b > maxBaseline {
				maxBaseline = b
			}
		}
	}

	parts := ui.SegmentedBase(selected)
	gAttrs := []style.Attr{
		style.Height(28), style.Align(style.Stretch), style.NoShrink(true),
		style.Padding(2), style.Gap(2), style.Radius(8), style.Background(theme.SettingsControl),
	}
	if fill {
		gAttrs = append(gAttrs, style.Width(style.Fill))
	}
	g := parts.Group.Key("seg-" + key).Style(gAttrs...).Label(label)
	g.Children(func() {
		for i, segLabel := range labels {
			seg := parts.Segment()
			top, bot := float32(0), float32(0)
			if dy := maxBaseline - baselines[i]; dy > 0.05 {
				// Centering a child shifts its y by (padTop - padBot)/2; doubling dy
				// moves the text down by dy so all segments share maxBaseline.
				top = dy * 2
			}
			segAttrs := []style.Attr{
				style.Height(segH), style.Padding(top, 12, bot, 12), style.Radius(6),
				style.Align(style.Center), style.Justify(style.Center),
				style.TextColor(theme.Ink2),
				style.Hover(style.Background(style.RGBA(255, 255, 255, 0.05))),
				style.Checked(
					style.Background(theme.SettingsSegmentSelected),
					style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, 0.25)}),
					style.TextColor(theme.Ink),
				),
			}
			if fill {
				segAttrs = append(segAttrs, style.Grow(1))
			}
			seg.Label(segLabel).Style(segAttrs...)
			seg.Children(func() {
				ui.Text(segLabel).Style(style.SingleLine(true), style.FontSize(12))
			})
		}
	})
	return g
}

// CapsuleRow builds the floating pill container shared by the panel's
// bottom page capsule and the Settings window's top island.
func CapsuleRow(key string, h, pad, gap float32) ui.Element {
	return ui.Row().Key(key).Style(style.Height(h), style.Radius(h/2), style.Padding(0, pad, 0, pad), style.Gap(gap), style.Align(style.Center), style.BorderWidth(0.5), style.BorderColor(style.RGBA(255, 255, 255, 0.14)))
}

// CapsuleButton builds one pill button inside a navigation island. Callers
// populate its children so both fixed-width and expanding-label tabs share
// the same pill construction.
func CapsuleButton(key, label string, w, h float32, activeBg, hoverBg style.Color, active, tooltip bool) ui.Element {
	attrs := []style.Attr{style.Height(h), style.Radius(h / 2), style.Align(style.Center), style.Justify(style.Center)}
	if w > 0 {
		attrs = append(attrs, style.Width(w))
	}
	if active {
		attrs = append(attrs, style.Background(activeBg), style.Hover(style.Background(activeBg)))
	} else {
		attrs = append(attrs, style.Hover(style.Background(hoverBg)))
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(label)
	if tooltip {
		b.Tooltip(label)
	}
	return b
}
