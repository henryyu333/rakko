package tray

// The tray's item presentation. Item rows come in two shapes: the tray
// tab's 5-column grid tile (thumbnail over the name), and the clipboard
// tab's list row (16pt source-app icon, text, 「应用 · 时间」 on the right).
// Both keep the same selection, click, context menu and drag-out
// behaviour.

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/store"
	"rakko/internal/theme"
	"rakko/locales"
)

// The palette the rows draw with. internal/theme is the one source.
var (
	ink          = theme.Ink
	ink2         = theme.Ink2
	ink3         = theme.Ink3
	fill1        = theme.Fill1
	fill2        = theme.Fill2
	fill3        = theme.Fill3
	accent       = theme.Accent
	accent24     = theme.Accent24
	accent16     = theme.Accent.Alpha(0.16)
	danger       = theme.Danger
	surface      = style.Hex("#000000")
	surfaceRaise = theme.SurfaceRaise
)

// appIconCacheLimit caps the source-app icon cache; rows re-resolve on
// the next paint after a flush, so a cap costs at most one repaint's
// worth of lookups.
const appIconCacheLimit = 64

// trayViewState is the mounted rows' revision of the shared selection and
// menu hold; each row binds its selected ring to it so a click updates all
// rows without remounting the list. The selection itself stays in host.
type trayViewState struct {
	sel *ui.Signal[int]
}

func (f *Feature) ensureTrayView() *trayViewState {
	if f.view == nil {
		f.view = &trayViewState{sel: ui.NewSignal(0)}
	}
	return f.view
}

func (f *Feature) bumpTraySelection() {
	if v := f.view; v != nil {
		v.sel.Set(v.sel.Peek() + 1)
	}
}

// NotifySelectionChanged tells the mounted rows that the host's shared
// selection changed, so their selected styling follows without a rebuild.
func (f *Feature) NotifySelectionChanged() { f.bumpTraySelection() }

// ItemSelected draws the pre-menu selection while a native menu is open;
// otherwise the live selection.
func (f *Feature) ItemSelected(id string) bool {
	if f.menuHoldSet && f.host.MenuOpen() {
		return f.menuHoldSel[id]
	}
	return f.host.Selection().Has(id)
}

// Tile draws one tray grid tile: a 40pt thumbnail (the stored image, or
// the file's Finder icon), the name under it, a pin badge top right and the
// accent ring while selected. Moved files dim to 38% and name 「· 已移动」.
func (f *Feature) Tile(item store.Item) {
	sel := f.ensureTrayView().sel
	hover := ui.NewSignal(false)
	l := l10n.Loc()
	title := l10n.ItemTitleShown(l, item)
	name := title
	if item.Missing {
		name = l.ClipMovedName(title)
	}
	attrs := []style.Attr{
		style.Height(TileH), style.Radius(12), style.Align(style.Center), style.Padding(6, 0, 0, 0),
		style.Hover(style.Background(fill1)),
		style.When(func() bool {
			sel.Get()
			return f.ItemSelected(item.ID)
		},
			style.Background(accent.Alpha(0.14)),
			style.BorderWidth(1),
			style.BorderColor(accent.Alpha(0.70)),
			style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0.5, Spread: 0, Color: style.RGBA(255, 255, 255, 0.10), Inset: true}),
			style.Hover(style.Background(accent.Alpha(0.14))),
		),
	}
	if item.Missing {
		attrs = append(attrs, style.Opacity(0.38))
	}
	tile := ui.Column().Key(item.ID).Style(attrs...).Label(name)
	if f.reveal == item.ID {
		// 键盘移动选中行后把它留在可见范围内。
		tile.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	tile.OnHover(func(in bool) { hover.Set(in) })
	if !item.Missing {
		tile.DragDataFrom(func() transfer.Data {
			return f.StartRowDrag(item, true)
		}, transfer.DragOptions{Operations: transfer.Copy, Done: f.DragCompleted})
	}
	tile.ContextMenu(func(m *ui.Menu) { f.ItemMenu(m, item) })
	tile.Children(func() {
		f.tileThumb(item)
		ui.Text(name).Style(style.SingleLine(true), style.TextAlign(style.Center), style.FontSize(10.5), style.TextColor(ink.Alpha(0.86)), style.Margin(5, 4, 0, 4), style.MaxWidth(70))
		if item.Pinned {
			// Keep the badge in the tile corner, clear of the thumbnail.
			ui.Row().Key("pin").Style(style.Position(style.Absolute), style.Top(2), style.Right(2), style.Width(16), style.Height(16), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(accent.Alpha(0.22))).Label(l.ClipPinned()).
				Children(func() {
					ui.Icon(icons.PinFilled).Style(style.Width(10), style.Height(10), style.TextColor(accent))
				})
		} else {
			ui.Show(func() bool { return hover.Get() }, func() {
				// A temporary tile clears its file in one click; the press is
				// this button's, so the tile never selects or copies.
				b := ui.ButtonBase().Key("tile-remove").Group().Style(
					style.Position(style.Absolute), style.Top(3), style.Right(3), style.Width(17), style.Height(17), style.Radius(9), style.Align(style.Center), style.Justify(style.Center),
					style.Background(style.RGBA(34, 35, 40, 0.92)),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 4, Spread: 0, Color: style.RGBA(0, 0, 0, 0.45)}, style.BoxShadow{X: 0, Y: 0, Blur: 0.5, Spread: 0, Color: style.RGBA(255, 255, 255, 0.14), Inset: true}),
					style.Hover(style.Background(danger)),
				).Label(l.TrayRemove())
				b.Children(func() {
					ui.Icon(icons.Close).Key("x").Style(
						style.Width(9), style.Height(9), style.TextColor(ink2),
						style.GroupHover(style.TextColor(style.Hex("#FFFFFF"))),
					)
				})
				b.OnClick(func() {
					f.host.RemoveFromTray([]store.Item{item})
					f.bumpTraySelection()
				})
			})
		}
	})
	tile.OnClick(func() {
		mods := ui.Current().Modifiers()
		// 显示顺序来自当前标签（两个标签都是置顶在前），⇧ 选择跟着它走。
		f.host.Selection().Click(f.host.VisibleItems(), item.ID, mods)
		f.bumpTraySelection()
		f.ClearReveal()
		if mods&(ui.Cmd|ui.Shift) == 0 && item.Kind == store.KindText {
			f.host.CopyText(item.Text)
		}
		f.host.InvalidatePanel()
	})
}

// tileThumb draws the tile's 40pt thumbnail: the stored image (rounded,
// shadowed), the file's system icon, or for text a fill2 note card showing
// the first lines of the text (DESIGN review: no bare glyph).
func (f *Feature) tileThumb(item store.Item) {
	box := ui.Row().Key("thumbnail").Style(style.Width(TileArt), style.Height(TileArt), style.Align(style.Center), style.Justify(style.Center))
	if item.Kind == store.KindText {
		// ItemTitle gives a bounded preview (whitespace folded, 160 chars);
		// the full text still goes to saving, copying and dragging out.
		text := l10n.ItemTitle(item)
		if text == "" {
			box.Style(style.Radius(8), style.Background(fill2))
			box.Children(func() {
				ui.Icon(icons.Text).Style(style.Width(18), style.Height(18), style.TextColor(ink3))
			})
			return
		}
		box.Style(style.Radius(8), style.Background(fill2), style.Padding(4, 4, 4, 4), style.Align(style.Start), style.Justify(style.Start), style.Overflow(style.Clip))
		box.Children(func() {
			ui.Text(text).Style(style.Width(TileArt-8), style.MaxLines(2), style.FontSize(7.5), style.TextColor(ink2))
		})
		return
	}
	box.Children(func() {
		ui.DynamicOn(func() *ui.Bitmap {
			_ = f.host.ThumbnailRev()
			return f.host.FileThumbnail(item)
		}, func(thumb *ui.Bitmap) {
			defer formatBadge(item)
			if thumb != nil {
				if item.Kind == store.KindImage || filekind.IsImagePath(item.Path) {
					// 图片缩略图：圆角 + 阴影，像 Finder 里的预览。
					ui.Image(thumb).Fit(ui.Cover).Key("bmp").Style(
						style.Width(TileArt), style.Height(TileArt), style.Radius(8),
						style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: style.RGBA(0, 0, 0, 0.45)}),
					)
				} else {
					// 文件/文件夹用系统图标：图标自带形状，不再裁圆角。
					ui.Image(thumb).Fit(ui.Contain).Key("bmp").Style(style.Width(TileArt), style.Height(TileArt))
				}
				return
			}
			if item.Kind == store.KindImage {
				ui.Icon(icons.File).Style(style.Width(26), style.Height(26), style.TextColor(ink3))
				return
			}
			ui.Icon(icons.File).Style(style.Width(30), style.Height(30), style.TextColor(ink3))
		})
	})
}

// formatBadge marks a converted picture's new format — 「JPG」, 「HEIC」,
// 「PNG」 — at the thumbnail's bottom-left corner, so a converted copy reads
// apart from its original. Documents carry their kind in their icon.
func formatBadge(item store.Item) {
	if !item.Converted || item.Missing {
		return
	}
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(item.Path), "."))
	switch ext {
	case "JPG", "PNG", "HEIC":
	default:
		return
	}
	ui.Row().Key("format").Style(style.Position(style.Absolute), style.Left(-4), style.Bottom(-4), style.Height(14), style.Padding(0, 4, 0, 4), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(surfaceRaise), style.BorderWidth(1), style.BorderColor(surface)).Children(func() {
		ui.Text(ext).Style(style.SingleLine(true), style.FontSize(8.5), style.FontWeight(700), style.TextColor(ink))
	})
}

// ClipRow draws one clipboard-tab list row: 30pt, the source app's icon (or
// a text glyph), the captured text single-line, 「应用 · 相对时间」 on the
// right, the pin mark on pinned rows and 「↩ 粘贴」 on the selected one
// while searching. number is the row's ⌘N shortcut (1..9) or 0; it is drawn
// as a muted digit so the shortcut needs no explaining.
func (f *Feature) ClipRow(item store.Item, number int) {
	c := ui.Current()
	sel := f.ensureTrayView().sel
	hover := ui.NewSignal(false)
	l := l10n.TLoc()
	title := l10n.ItemTitleShown(l, item)
	row := ui.Row().Key(item.ID).Style(
		style.Height(ClipRowH), style.Padding(0, 8, 0, 8), style.Gap(8), style.Radius(8), style.Align(style.Center),
		style.Hover(style.Background(fill1)),
		style.When(func() bool {
			sel.Get()
			return f.ItemSelected(item.ID)
		},
			style.Background(accent24),
			style.Hover(style.Background(accent24)),
		),
	).Label(title)
	if f.reveal == item.ID {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	row.OnHover(func(in bool) { hover.Set(in) })
	if !item.Missing {
		row.DragDataFrom(func() transfer.Data {
			return f.StartRowDrag(item, false)
		}, transfer.DragOptions{Operations: transfer.Copy, Done: f.DragCompleted})
	}
	row.ContextMenu(func(m *ui.Menu) { f.ItemMenu(m, item) })
	row.Children(func() {
		if number > 0 {
			ui.Box().Key("num").Style(style.Width(15), style.Height(15), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(255, 255, 255, 0.06))).
				Label(l10n.OSText(f.host.Loc().ClipShortcut(strconv.Itoa(number)), f.host.Loc().ClipShortcutWin(strconv.Itoa(number)))).
				Children(func() {
					ui.Text(strconv.Itoa(number)).Style(style.SingleLine(true), style.FontSize(10), style.TextColor(ink3), style.TextAlign(style.Center))
				})
		}
		f.clipRowIcon(item)
		text := title
		if item.Kind == store.KindImage {
			text = l.ClipScreenshot(l10n.StampIn(c.Locale(), ui.Untrack(c.Region().Get), item.CreatedAt.Local()))
		}
		if spans, matched := clipTitleSpans(text, f.host.ClipSearch()); matched {
			ui.Spans(spans).Style(style.MaxLines(1), style.Grow(1), style.MinWidth(0))
		} else {
			ui.Text(text).Style(style.SingleLine(true), style.FontSize(12), style.TextColor(ink), style.Grow(1), style.MinWidth(0))
		}
		ui.Show(func() bool {
			sel.Get()
			return f.ItemSelected(item.ID) && f.host.FocusMode()
		}, func() {
			ui.Text(l10n.OSText(l.ClipPasteHint(), l.ClipPasteHintWin())).Style(style.SingleLine(true), style.FontSize(10.5), style.TextColor(ink3))
		})
		ui.Show(func() bool { return hover.Get() }, func() {
			// Hovering swaps the meta line for the two frequent actions;
			// each button owns the press, so the row never copies.
			ui.Row().Key("acts").Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
				pinLabel, pinIcon := l.ItemPin(), icons.Pin
				if item.Pinned {
					pinLabel, pinIcon = l.ItemUnpin(), icons.PinFilled
				}
				pin := clipRowAction("pin-act", pinIcon, pinLabel, false, item.Pinned)
				pin.OnClick(func() {
					f.host.SetPinned([]store.Item{item}, !item.Pinned)
					f.bumpTraySelection()
				})
				del := clipRowAction("del-act", icons.Trash, l.ItemRemove(), true, false)
				del.OnClick(func() {
					f.host.RemoveFromClipboard([]store.Item{item})
					f.bumpTraySelection()
				})
			})
		}, func() {
			if item.Pinned {
				ui.Icon(icons.PinFilled).Key("pin").Style(style.Width(10), style.Height(10), style.TextColor(accent.Alpha(0.9))).Label(l.ClipPinned())
			}
			ui.Text(f.ClipRowMeta(l, item)).Style(style.SingleLine(true), style.FontSize(10.5), style.TextColor(ink3))
		})
	})
	row.OnClick(func() {
		mods := ui.Current().Modifiers()
		f.host.Selection().Click(f.host.VisibleItems(), item.ID, mods)
		f.bumpTraySelection()
		f.ClearReveal()
		if mods&(ui.Cmd|ui.Shift) == 0 && item.Kind == store.KindText {
			f.host.CopyText(item.Text)
		}
		f.host.InvalidatePanel()
	})
}

// parseColorSwatch reads a capture that is one solid colour: #RGB, #RRGGBB,
// or rgb(r, g, b) with byte values. Padding is ignored; anything else (a
// sentence that starts with a colour, several lines) is not a swatch.
func parseColorSwatch(text string) (style.Color, bool) {
	s := strings.TrimSpace(text)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return style.Color{}, false
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if strings.ContainsAny(h, " \t") {
			return style.Color{}, false
		}
		switch len(h) {
		case 3:
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		case 6:
		default:
			return style.Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return style.Color{}, false
		}
		return style.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), 255), true
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "rgb(") || !strings.HasSuffix(s, ")") {
		return style.Color{}, false
	}
	parts := strings.Split(s[4:len(s)-1], ",")
	if len(parts) != 3 {
		return style.Color{}, false
	}
	var rgb [3]uint8
	for i, part := range parts {
		n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 8)
		if err != nil {
			return style.Color{}, false
		}
		rgb[i] = uint8(n)
	}
	return style.RGBA(rgb[0], rgb[1], rgb[2], 255), true
}

// clipTitleSpans styles the first search hit in a row's title and reports
// whether it found one: a whole-title match is still a highlight, though it
// yields a single span. An empty query or no hit is one plain span, false.
func clipTitleSpans(text, query string) ([]ui.Span, bool) {
	plain := []ui.Span{{Text: text, Style: style.Of(style.FontSize(12), style.TextColor(ink))}}
	q := strings.TrimSpace(query)
	if q == "" {
		return plain, false
	}
	lower, lq := strings.ToLower(text), strings.ToLower(q)
	i := -1
	if len(lower) == len(text) && len(lq) == len(q) {
		i = strings.Index(lower, lq)
	} else {
		// Case folding changed either byte length: fall back to an exact
		// search rather than slice the wrong runes out of the title.
		i = strings.Index(text, q)
	}
	if i < 0 {
		return plain, false
	}
	end := i + len(q)
	if end > len(text) {
		return plain, false
	}
	out := make([]ui.Span, 0, 3)
	if i > 0 {
		out = append(out, ui.Span{Text: text[:i], Style: style.Of(style.FontSize(12), style.TextColor(ink))})
	}
	out = append(out, ui.Span{Text: text[i:end], Style: style.Of(style.FontSize(12), style.TextColor(style.Hex("#FFFFFF")), style.Background(accent.Alpha(0.34)), style.Radius(3), style.Padding(0, 2))})
	if end < len(text) {
		out = append(out, ui.Span{Text: text[end:], Style: style.Of(style.FontSize(12), style.TextColor(ink))})
	}
	return out, true
}

// clipRowAction is one 21pt icon button of a clipboard row's hover actions.
func clipRowAction(key string, icon *ui.SVG, label string, danger, on bool) ui.Element {
	fg := ink2
	if on {
		fg = accent
	}
	hoverBg, hoverFg := fill2, ink
	if danger {
		hoverBg, hoverFg = style.RGBA(255, 69, 58, 0.22), style.Hex("#FF6961")
	}
	b := ui.ButtonBase().Key(key).Group().Style(
		style.Width(21), style.Height(21), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.Hover(style.Background(hoverBg)),
	).Label(label)
	b.Children(func() {
		ui.Icon(icon).Key("ic").Style(
			style.Width(12), style.Height(12), style.TextColor(fg),
			style.GroupHover(style.TextColor(hoverFg)),
		)
	})
	return b
}

// clipRowIcon is the row's 16pt source-app icon, cached by bundle id, or
// the kind's glyph when no app is known.
func (f *Feature) clipRowIcon(item store.Item) {
	if item.Kind == store.KindText {
		if col, ok := parseColorSwatch(item.Text); ok {
			ui.Box().Key("swatch").Style(style.Width(13), style.Height(13), style.Radius(4), style.Background(col), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0.5, Spread: 0, Color: style.RGBA(255, 255, 255, 0.28), Inset: true}))
			return
		}
	}
	if item.Kind == store.KindImage {
		ui.DynamicOn(func() *ui.Bitmap {
			_ = f.host.ThumbnailRev()
			return f.host.FileThumbnail(item)
		}, func(*ui.Bitmap) {
			f.clipRowIconBody(item)
		})
		return
	}
	f.clipRowIconBody(item)
}

func (f *Feature) clipRowIconBody(item store.Item) {
	if item.Kind == store.KindImage {
		if thumb := f.host.FileThumbnail(item); thumb != nil {
			ui.Image(thumb).Fit(ui.Cover).Key("clip-thumb").Style(style.Width(16), style.Height(16), style.Radius(4))
			return
		}
	}
	if item.SourceApp == store.SourceOCR {
		// Rakko's own recognition has no app: the 框选文字 glyph says where
		// the words came from, like the tools card that produced them.
		ui.Box().Style(style.Width(16), style.Height(16), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(fill2)).Children(func() {
			ui.Icon(icons.OCR).Style(style.Width(10), style.Height(10), style.TextColor(ink3))
		})
		return
	}
	if item.SourceApp != "" {
		if icon := f.clipAppIcon(item.SourceApp); icon != nil {
			ui.Image(icon).Key("ai-"+item.SourceApp).Style(style.Width(16), style.Height(16))
			return
		}
	}
	icon := icons.Text
	if item.Kind == store.KindImage {
		icon = icons.File
	}
	ui.Box().Style(style.Width(16), style.Height(16), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(fill2)).Children(func() {
		ui.Icon(icon).Style(style.Width(10), style.Height(10), style.TextColor(ink3))
	})
}

// clipRowMeta is the row's 「应用 · 相对时间」 line.
func (f *Feature) ClipRowMeta(l locales.Messages, item store.Item) string {
	ago := l10n.RelativeTime(l, item.CreatedAt, time.Now())
	if item.SourceApp == "" {
		return ago
	}
	return l.ClipMeta(f.host.AppName(item.SourceApp), ago)
}

// clipAppIcon caches platform.AppIcon bitmaps per bundle id so a long list
// never asks the workspace twice for the same app. The cache is bounded:
// past appIconCacheLimit entries it is rebuilt on demand — clipboard rows
// re-resolve their icons on the next paint, apps gone from the list are
// simply never asked for again.
func (f *Feature) clipAppIcon(bundle string) *ui.Bitmap {
	if b, ok := f.appIcons[bundle]; ok {
		return b
	}
	if len(f.appIcons) >= appIconCacheLimit {
		f.appIcons = make(map[string]*ui.Bitmap)
	}
	var b *ui.Bitmap
	if png := f.seams.AppIcon(bundle, 32); len(png) > 0 {
		if decoded, err := ui.DecodeBitmap(png); err == nil {
			b = decoded
		}
	}
	f.appIcons[bundle] = b
	return b
}
