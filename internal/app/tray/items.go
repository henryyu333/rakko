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
	surface      = ui.Hex("#000000")
	surfaceRaise = theme.SurfaceRaise
)

// appIconCacheLimit caps the source-app icon cache; rows re-resolve on
// the next paint after a flush, so a cap costs at most one repaint's
// worth of lookups.
const appIconCacheLimit = 64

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
func (f *Feature) Tile(c *ui.Context, item store.Item) {
	l := l10n.Loc(c)
	title := l10n.ItemTitleShown(l, c, item)
	name := title
	if item.Missing {
		name = l.ClipMovedName(title)
	}
	tile := ui.Column(c.Key(item.ID)).Height(TileH).Radius(12).AlignItems(ui.Center).
		Padding(6, 0, 0, 0).Label(name)
	if f.reveal == item.ID {
		// 键盘移动选中行后把它留在可见范围内。
		tile.ScrollIntoView()
	}
	selected := f.ItemSelected(item.ID)
	switch {
	case selected:
		tile.Background(accent.Alpha(0.14)).Border(1, accent.Alpha(0.70)).
			InsetShadow(0, 0, 0.5, 0, ui.RGBA(255, 255, 255, 0.10))
	case tile.Hovered():
		tile.Background(fill1)
	}
	var removed bool
	if !item.Missing {
		tile.DragDataFrom(func() transfer.Data {
			return f.StartRowDrag(item, true)
		}, transfer.DragOptions{Operations: transfer.Copy, Done: f.DragCompleted})
	}
	tile.ContextMenu(func(m *ui.Menu) { f.ItemMenu(m, item) })
	tile.Children(func() {
		f.tileThumb(c, item)
		ui.Text(c, name).SingleLine().TextAlign(ui.Center).FontSize(10.5).
			TextColor(ink.Alpha(0.86)).Margin(5, 4, 0, 4).MaxWidth(70)
		if item.Pinned {
			// Keep the badge in the tile corner, clear of the thumbnail.
			ui.Row(c.Key("pin")).Absolute().Top(2).Right(2).Size(16, 16).Radius(8).Center().
				Background(accent.Alpha(0.22)).Label(l.ClipPinned()).
				Children(func() {
					ui.Icon(c, icons.PinFilled).Size(10, 10).TextColor(accent)
				})
		} else if tile.Hovered() {
			// A temporary tile clears its file in one click; the press is
			// this button's, so the tile never selects or copies.
			b := ui.ButtonBase(c.Key("tile-remove")).Absolute().Top(3).Right(3).
				Size(17, 17).Radius(9).Center().Label(l.TrayRemove()).
				Background(ui.RGBA(34, 35, 40, 0.92)).
				Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.45)).
				InsetShadow(0, 0, 0.5, 0, ui.RGBA(255, 255, 255, 0.14))
			fg := ink2
			if b.Hovered() {
				b.Background(danger)
				fg = ui.Hex("#FFFFFF")
			}
			b.Children(func() { ui.Icon(c.Key("x"), icons.Close).Size(9, 9).TextColor(fg) })
			if b.Clicked() {
				removed = true
			}
		}
	})
	if removed {
		f.host.RemoveFromTray([]store.Item{item})
		return
	}
	if item.Missing {
		tile.Opacity(0.38)
	}
	if tile.Clicked() {
		mods := tile.ClickModifiers()
		// 显示顺序来自当前标签（两个标签都是置顶在前），⇧ 选择跟着它走。
		f.host.Selection().Click(f.host.VisibleItems(), item.ID, mods)
		f.ClearReveal()
		if mods&(ui.Cmd|ui.Shift) == 0 && item.Kind == store.KindText {
			f.host.CopyText(item.Text)
		}
		f.host.InvalidatePanel()
	}
}

// tileThumb draws the tile's 40pt thumbnail: the stored image (rounded,
// shadowed), the file's system icon, or for text a fill2 note card showing
// the first lines of the text (DESIGN review: no bare glyph).
func (f *Feature) tileThumb(c *ui.Context, item store.Item) {
	box := ui.Row(c.Key("thumbnail")).Size(TileArt, TileArt).Center()
	if item.Kind == store.KindText {
		// ItemTitle gives a bounded preview (whitespace folded, 160 chars);
		// the full text still goes to saving, copying and dragging out.
		text := l10n.ItemTitle(item)
		if text == "" {
			box.Radius(8).Background(fill2).Children(func() {
				ui.Icon(c, icons.Text).Size(18, 18).TextColor(ink3)
			})
			return
		}
		box.Radius(8).Background(fill2).Padding(4, 4, 4, 4).AlignItems(ui.Start).Justify(ui.Start).Clip().Children(func() {
			ui.Text(c, text).Width(TileArt - 8).MaxLines(2).FontSize(7.5).TextColor(ink2)
		})
		return
	}
	box.Children(func() {
		defer formatBadge(c, item)
		if thumb := f.host.FileThumbnail(item); thumb != nil {
			im := ui.Image(c.Key("bmp"), thumb).Size(TileArt, TileArt).Fit(ui.Cover)
			if item.Kind == store.KindImage || filekind.IsImagePath(item.Path) {
				// 图片缩略图：圆角 + 阴影，像 Finder 里的预览。
				im.Radius(8).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.45))
			} else {
				// 文件/文件夹用系统图标：图标自带形状，不再裁圆角。
				im.Radius(0).Fit(ui.Contain)
			}
			return
		}
		if item.Kind == store.KindImage {
			ui.Icon(c, icons.File).Size(26, 26).TextColor(ink3)
			return
		}
		ui.Icon(c, icons.File).Size(30, 30).TextColor(ink3)
	})
}

// formatBadge marks a converted picture's new format — 「JPG」, 「HEIC」,
// 「PNG」 — at the thumbnail's bottom-left corner, so a converted copy reads
// apart from its original. Documents carry their kind in their icon.
func formatBadge(c *ui.Context, item store.Item) {
	if !item.Converted || item.Missing {
		return
	}
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(item.Path), "."))
	switch ext {
	case "JPG", "PNG", "HEIC":
	default:
		return
	}
	ui.Row(c.Key("format")).Absolute().Left(-4).Bottom(-4).Height(14).Padding(0, 4, 0, 4).Radius(4).
		Center().Background(surfaceRaise).Border(1, surface).Children(func() {
		ui.Text(c, ext).SingleLine().FontSize(8.5).FontWeight(700).TextColor(ink)
	})
}

// ClipRow draws one clipboard-tab list row: 30pt, the source app's icon (or
// a text glyph), the captured text single-line, 「应用 · 相对时间」 on the
// right, the pin mark on pinned rows and 「↩ 粘贴」 on the selected one
// while searching. number is the row's ⌘N shortcut (1..9) or 0; it is drawn
// as a muted digit so the shortcut needs no explaining.
func (f *Feature) ClipRow(c *ui.Context, item store.Item, number int) {
	l := l10n.TLoc(c)
	title := l10n.ItemTitleShown(l, c, item)
	row := ui.Row(c.Key(item.ID)).Height(ClipRowH).Padding(0, 8, 0, 8).Gap(8).Radius(8).
		AlignItems(ui.Center).Label(title)
	if f.reveal == item.ID {
		row.ScrollIntoView()
	}
	selected := f.ItemSelected(item.ID)
	switch {
	case selected:
		row.Background(accent24)
	case row.Hovered():
		row.Background(fill1)
	}
	if !item.Missing {
		row.DragDataFrom(func() transfer.Data {
			return f.StartRowDrag(item, false)
		}, transfer.DragOptions{Operations: transfer.Copy, Done: f.DragCompleted})
	}
	row.ContextMenu(func(m *ui.Menu) { f.ItemMenu(m, item) })
	var togglePin, remove bool
	row.Children(func() {
		if number > 0 {
			ui.Box(c.Key("num")).Size(15, 15).Radius(4).Center().
				Background(ui.RGBA(255, 255, 255, 0.06)).
				Label(l10n.OSText(f.host.Loc().ClipShortcut(strconv.Itoa(number)), f.host.Loc().ClipShortcutWin(strconv.Itoa(number)))).
				Children(func() {
					ui.Text(c, strconv.Itoa(number)).SingleLine().FontSize(10).TextColor(ink3).TextAlign(ui.Center)
				})
		}
		f.clipRowIcon(c, item)
		text := title
		if item.Kind == store.KindImage {
			text = l.ClipScreenshot(l10n.StampIn(c.Locale(), c.Region(), item.CreatedAt.Local()))
		}
		if spans, matched := clipTitleSpans(text, f.host.ClipSearch()); matched {
			ui.RichText(c, spans...).MaxLines(1).Grow(1).MinWidth(0)
		} else {
			ui.Text(c, text).SingleLine().FontSize(12).TextColor(ink).Grow(1).MinWidth(0)
		}
		if selected && f.host.FocusMode() {
			ui.Text(c, l10n.OSText(l.ClipPasteHint(), l.ClipPasteHintWin())).SingleLine().FontSize(10.5).TextColor(ink3)
		}
		if row.Hovered() {
			// Hovering swaps the meta line for the two frequent actions;
			// each button owns the press, so the row never copies.
			ui.Row(c.Key("acts")).AlignItems(ui.Center).Gap(2).Shrink(0).Children(func() {
				pinLabel, pinIcon := l.ItemPin(), icons.Pin
				if item.Pinned {
					pinLabel, pinIcon = l.ItemUnpin(), icons.PinFilled
				}
				pin := clipRowAction(c, "pin-act", pinIcon, pinLabel, false, item.Pinned)
				if pin.Clicked() {
					togglePin = true
				}
				del := clipRowAction(c, "del-act", icons.Trash, l.ItemRemove(), true, false)
				if del.Clicked() {
					remove = true
				}
			})
			return
		}
		if item.Pinned {
			ui.Icon(c.Key("pin"), icons.PinFilled).Size(10, 10).TextColor(accent.Alpha(0.9)).Label(l.ClipPinned())
		}
		ui.Text(c, f.ClipRowMeta(l, item)).SingleLine().FontSize(10.5).TextColor(ink3)
	})
	switch {
	case togglePin:
		f.host.SetPinned([]store.Item{item}, !item.Pinned)
		return
	case remove:
		f.host.RemoveFromClipboard([]store.Item{item})
		return
	}
	if row.Clicked() {
		mods := row.ClickModifiers()
		f.host.Selection().Click(f.host.VisibleItems(), item.ID, mods)
		f.ClearReveal()
		if mods&(ui.Cmd|ui.Shift) == 0 && item.Kind == store.KindText {
			f.host.CopyText(item.Text)
		}
		f.host.InvalidatePanel()
	}
}

// parseColorSwatch reads a capture that is one solid colour: #RGB, #RRGGBB,
// or rgb(r, g, b) with byte values. Padding is ignored; anything else (a
// sentence that starts with a colour, several lines) is not a swatch.
func parseColorSwatch(text string) (ui.Color, bool) {
	s := strings.TrimSpace(text)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return ui.Color{}, false
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if strings.ContainsAny(h, " \t") {
			return ui.Color{}, false
		}
		switch len(h) {
		case 3:
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		case 6:
		default:
			return ui.Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		return ui.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), 255), true
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "rgb(") || !strings.HasSuffix(s, ")") {
		return ui.Color{}, false
	}
	parts := strings.Split(s[4:len(s)-1], ",")
	if len(parts) != 3 {
		return ui.Color{}, false
	}
	var rgb [3]uint8
	for i, part := range parts {
		n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 8)
		if err != nil {
			return ui.Color{}, false
		}
		rgb[i] = uint8(n)
	}
	return ui.RGBA(rgb[0], rgb[1], rgb[2], 255), true
}

// clipTitleSpans styles the first search hit in a row's title and reports
// whether it found one: a whole-title match is still a highlight, though it
// yields a single span. An empty query or no hit is one plain span, false.
func clipTitleSpans(text, query string) ([]ui.Span, bool) {
	plain := []ui.Span{{Text: text, Size: 12, Color: ink}}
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
		out = append(out, ui.Span{Text: text[:i], Size: 12, Color: ink})
	}
	out = append(out, ui.Span{Text: text[i:end], Size: 12, Color: ui.Hex("#FFFFFF"),
		Background: accent.Alpha(0.34), Radius: 3, PaddingX: 2})
	if end < len(text) {
		out = append(out, ui.Span{Text: text[end:], Size: 12, Color: ink})
	}
	return out, true
}

// clipRowAction is one 21pt icon button of a clipboard row's hover actions.
func clipRowAction(c *ui.Context, key string, icon *ui.SVG, label string, danger, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(21, 21).Radius(6).Center().Shrink(0).Label(label)
	fg := ink2
	if on {
		fg = accent
	}
	if b.Hovered() {
		if danger {
			b.Background(ui.RGBA(255, 69, 58, 0.22))
			fg = ui.Hex("#FF6961")
		} else {
			b.Background(fill2)
			fg = ink
		}
	}
	b.Children(func() {
		ui.Icon(c.Key("ic"), icon).Size(12, 12).TextColor(fg)
	})
	return b
}

// clipRowIcon is the row's 16pt source-app icon, cached by bundle id, or
// the kind's glyph when no app is known.
func (f *Feature) clipRowIcon(c *ui.Context, item store.Item) {
	if item.Kind == store.KindText {
		if col, ok := parseColorSwatch(item.Text); ok {
			ui.Box(c.Key("swatch")).Size(13, 13).Radius(4).Background(col).
				InsetShadow(0, 0, 0.5, 0, ui.RGBA(255, 255, 255, 0.28))
			return
		}
	}
	if item.Kind == store.KindImage {
		if thumb := f.host.FileThumbnail(item); thumb != nil {
			ui.Image(c.Key("clip-thumb"), thumb).Size(16, 16).Radius(4).Fit(ui.Cover)
			return
		}
	}
	if item.SourceApp == store.SourceOCR {
		// Rakko's own recognition has no app: the 框选文字 glyph says where
		// the words came from, like the tools card that produced them.
		ui.Box(c).Size(16, 16).Radius(4).Center().Background(fill2).Children(func() {
			ui.Icon(c, icons.OCR).Size(10, 10).TextColor(ink3)
		})
		return
	}
	if item.SourceApp != "" {
		if icon := f.clipAppIcon(item.SourceApp); icon != nil {
			ui.Image(c.Key("ai-"+item.SourceApp), icon).Size(16, 16)
			return
		}
	}
	icon := icons.Text
	if item.Kind == store.KindImage {
		icon = icons.File
	}
	ui.Box(c).Size(16, 16).Radius(4).Center().Background(fill2).Children(func() {
		ui.Icon(c, icon).Size(10, 10).TextColor(ink3)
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
