package l10n

// The names a stored item shows: a text preview, a screenshot's timestamp
// or the file's own name, and the clipboard row's 「· 相对时间」. The tray
// grid, the clipboard list and the home page's recents all read them here,
// so one item is named the same everywhere.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
	"rakko/locales"
)

// ItemTitleShown is ItemTitleIn for a drawn row: a screenshot's name is a
// time, so it follows the region and hour cycle like every other time on
// screen. The file dragged out keeps its fixed name.
func ItemTitleShown(l locales.Messages, item store.Item) string {
	if item.Kind == store.KindImage {
		c := ui.Current()
		return l.ClipScreenshot(StampIn(c.Locale(), c.Region().Get(), item.CreatedAt.Local()))
	}
	return ItemTitleIn(l, item)
}

// ItemTitle is ItemTitleIn in the language the app shows, for the surfaces
// outside a view (home widgets, tool cards, drag-out names).
func ItemTitle(item store.Item) string { return ItemTitleIn(locales.In(i18n.Locale()), item) }

// ItemTitleIn is the item's title — a text preview, a screenshot's name or
// the file's own — in the language of l.
func ItemTitleIn(l locales.Messages, item store.Item) string {
	if item.Kind == store.KindText {
		// 只缩短显示摘要；保存、复制和拖出仍使用完整文字。
		const limit = 160
		var preview strings.Builder
		preview.Grow(min(len(item.Text), limit*3))
		count, space := 0, false
		for _, r := range item.Text {
			if unicode.IsSpace(r) {
				space = count > 0
				continue
			}
			if count >= limit || space && count+1 >= limit {
				preview.WriteRune('…')
				break
			}
			if space {
				preview.WriteByte(' ')
				count++
				space = false
			}
			preview.WriteRune(r)
			count++
		}
		return preview.String()
	}
	if item.Kind == store.KindImage {
		return l.ClipScreenshot(item.CreatedAt.Local().Format("01-02 15:04:05"))
	}
	return filepath.Base(item.Path)
}

// RelativeTime renders the clipboard row's 「· 相对时间」: 刚刚 / N 分钟前 /
// 今天 15:04 / 昨天 / N 天前 / M月D日, in the language of l — the clock
// and the calendar follow the message's language.
func RelativeTime(l locales.Messages, t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	local := t.Local()
	d := now.Sub(local)
	switch {
	case d < time.Minute:
		return l.ClipJustNow()
	case d < time.Hour:
		return l.ClipMinutesAgo(int(d.Minutes()))
	case d < 24*time.Hour && local.Day() == now.Day() && local.Month() == now.Month():
		return l.ClipTodayAt(local)
	case d < 48*time.Hour:
		return l.ClipYesterday()
	case d < 7*24*time.Hour:
		return l.ClipDaysAgo(int(d.Hours() / 24))
	default:
		return l.ClipDate(local)
	}
}

// FormatBytes renders a size the way Finder does (decimal units): 「812 KB」,
// 「4.2 MB」, with the byte count in the language of l. The update window and
// the file operations both name sizes this way, so the format has one home.
func FormatBytes(l locales.Messages, n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
	return l.ConvBytes(int(n))
}
