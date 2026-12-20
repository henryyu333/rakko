// Package l10n formats the app's language- and region-aware text. Views and
// native surfaces share it, so the same moment reads the same way in the
// panel, the settings window and the tray.
package l10n

import (
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

// Loc returns the messages of the language of c's window. A view that is
// built again every frame follows a language change with no restart; a
// headless Tester's SetLocale drives what a test reads.
func Loc() locales.Messages { c := ui.Current(); return locales.In(c.Locale()) }

// TLoc returns the messages of the language of c's window, formatted the way
// the user's regional settings say: dates and times follow the 12- or
// 24-hour clock and the first day of the week, whatever the language. A
// headless Tester has no region, so a test sees its language's CLDR default.
func TLoc() locales.Messages {
	c := ui.Current()
	tag, r := c.Locale(), c.Region().Get()
	if tag == "" || r == (i18n.Region{}) {
		return locales.In(tag)
	}
	return locales.In(r.FormatLocale(tag))
}

// StampIn is a moment in a clipboard row's title: the compact 「01-02 15:04」
// the source language has always shown, or the region's short date and time.
func StampIn(locale string, r i18n.Region, t time.Time) string {
	if strings.HasPrefix(locale, "zh") {
		return t.Format("01-02 15:04")
	}
	return i18n.FormatDate(r.FormatLocale(locale), t, i18n.DateOptions{
		Date: i18n.ShortStyle, Time: i18n.ShortStyle, HourCycle: r.HourCycle,
	})
}

// ClockIn is a time of day the way the user's regional settings write it:
// the 12- or 24-hour clock of the region, in the language's own digits and
// separators. A headless context has no region, so a test sees its
// language's CLDR default.
func ClockIn(locale string, r i18n.Region, t time.Time) string {
	if locale == "" || r == (i18n.Region{}) {
		if strings.HasPrefix(locale, "zh") {
			return t.Format("15:04")
		}
		locale = "en"
	}
	return i18n.FormatDate(r.FormatLocale(locale), t, i18n.DateOptions{
		Skeleton: "jm", HourCycle: r.HourCycle,
	})
}

// DayIn is just a calendar date the way the user's regional settings write
// it: the region's short date, else the language's compact form.
func DayIn(locale string, r i18n.Region, t time.Time) string {
	if locale == "" || r == (i18n.Region{}) {
		return t.Format("2006-01-02")
	}
	return i18n.FormatDate(r.FormatLocale(locale), t, i18n.DateOptions{
		Skeleton: "yMd",
	})
}
