package tray

// The menu-bar template icon in the app's resources.

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
)

// trayIconFile is the menu-bar template icon in the app's resources.
const trayIconFile = "tray.png"

// trayIcon loads the menu-bar icon from the resource directory dir. The
// image is black-and-transparent so macOS can tint it as a template; a
// missing or unreadable file returns nil and the tray then shows its title
// instead, which keeps the menu-bar item clickable.
func trayIcon(dir string) []byte {
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, trayIconFile))
	if err != nil {
		return nil
	}
	// A file that is not a PNG would make the tray fail to install; the
	// title fallback is better than a menu-bar item that never appears.
	if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
		return nil
	}
	return b
}
