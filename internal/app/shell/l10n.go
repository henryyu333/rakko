package shell

// Every string the interface says lives in the catalogs of locales/, in the
// source language zh-Hans and in English. Views read the messages of the
// language of their window, which mygo redraws when it changes; native
// surfaces (the tray, its menus and dialogs) read the language the rakko
// shows, which OnLocaleChanged keeps up to date.

import (
	"strings"

	"github.com/egoist/mygo/i18n"

	"rakko/locales"
)

// appLoc returns the messages of the language the rakko shows, for the
// native surfaces built outside a view: the tray, its menus and dialogs.
// A headless rakko keeps the source language until a test sets a.locale.
func (a *rakko) appLoc() locales.Messages { return locales.In(a.locale) }

// languageTag returns tag when it names one of the app's languages, else ""
// (follow the system): settings.json is user-editable, and mygo.App.SetLocale
// panics on a tag that names no language.
func languageTag(tag string) string {
	switch tag {
	case "zh-Hans", "en":
		return tag
	}
	return ""
}

// resolveLanguage is the one rule that picks the rakko's language: a language
// settings.json names is shown exactly as it says, never overridden; "" (follow
// the system) reads the system's first preferred language only, and shows
// Chinese to a Chinese first language (zh-Hans, zh-Hant, zh-TW, zh-HK…) and
// English to every other. mygo alone matches the whole list and falls back to
// the source language, so it reads a second language ([fr-FR, zh-Hans-CN]) as
// Chinese and a Traditional Chinese system as English; this rule does not.
func resolveLanguage(setting string, preferred []string) string {
	if tag := languageTag(setting); tag != "" {
		return tag
	}
	if len(preferred) > 0 {
		if lang := i18n.Normalize(preferred[0]); isChinese(lang) {
			return "zh-Hans"
		}
	}
	return "en"
}

// isChinese reports whether a BCP 47 tag names Chinese in any script or
// region: "zh", "zh-Hans", "zh-Hant-TW".
func isChinese(tag string) bool {
	return tag == "zh" || strings.HasPrefix(tag, "zh-")
}

// showLanguage shows the language settings.json names, or the one the system
// chooses when it follows the system, and returns it. The launch and a switch
// in Settings both run it, so the two cannot disagree: an explicit language is
// shown as it is, and Follow System reads the same rule as a launch does — not
// the source language mygo falls back to.
func (a *rakko) showLanguage() string {
	tag := resolveLanguage(a.settings.Language, a.seam().PreferredLanguages())
	a.seam().SetAppLocale(tag)
	return tag
}

// followSystemLanguage re-applies Follow System once the system's languages
// may have changed. mygo keeps the language the app chose (SetLocale) and
// reports a change of the user's languages only while the app follows them, so
// the rakko re-resolves when it becomes active — the moment the user comes
// back from System Settings, and the moment the window can show it.
func (a *rakko) followSystemLanguage() {
	// An explicit language wins; a rakko without a window (a headless view) or
	// that has not heard its language yet (before ready) has nothing to
	// re-resolve and nothing to draw it in.
	if a.settings.Language != "" || a.win == nil || a.locale == "" {
		return
	}
	if tag := resolveLanguage("", a.seam().PreferredLanguages()); tag != a.locale {
		a.showLanguage()
	}
}

// localeChanged follows the app's language as mygo changes it: the native
// surfaces that are built once — window titles and the tray's tooltip — say
// the new language; views redraw themselves because they are built per
// frame. It runs on the main thread, also when the app is not ready yet, so
// every window is checked.
func (a *rakko) localeChanged(tag string) {
	a.locale = tag
	a.retitleWindows()
}

// retitleWindows gives the windows that outlive a language change their
// title in the language the rakko now says.
func (a *rakko) retitleWindows() {
	m := a.appLoc()
	if w := a.prefsWindow(); w != nil {
		w.SetTitle(m.WindowSettings())
	}
	a.trayFeature().Retitle(m)
	if a.updateF != nil {
		a.updateF.RetitleWindow()
	}
	for _, p := range a.pins {
		if p.win != nil {
			p.win.SetTitle(m.WindowPins())
		}
	}
	for _, isl := range a.idleIslands {
		if isl.win != nil {
			isl.win.SetTitle(m.WindowIsland())
		}
	}
	if a.mainIdle != nil && a.mainIdle.win != nil {
		a.mainIdle.win.SetTitle(m.WindowIsland())
	}
	if a.fileops != nil && a.fileops.RenameOpen() {
		a.fileops.RetitleRename(m)
	}
}
