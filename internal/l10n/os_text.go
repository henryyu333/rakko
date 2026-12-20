package l10n

import "runtime"

// ForWindows says the app is built for Windows. Views read it to choose the
// wording and keycaps Windows users know; the macOS wording is the default.
// It is a variable so one test build can check both wordings.
var ForWindows = runtime.GOOS == "windows"

// OSText returns the Windows text when built for Windows, and the macOS text
// otherwise. Both are looked up in the same catalog: each platform's wording
// lives under its own key, and macOS keeps the original entries untouched.
func OSText(mac, win string) string {
	return OSTextFor(ForWindows, mac, win)
}

// OSTextFor returns the text for the platform the windows flag names.
func OSTextFor(windows bool, mac, win string) string {
	if windows {
		return win
	}
	return mac
}
