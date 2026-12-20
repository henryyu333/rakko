//go:build darwin

package platform

//go:generate sh ../../native-glass/build.sh

import (
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	notchGlassOnce    sync.Once
	installNotchGlass func(uintptr) int32
	updateNotchGlass  func(uintptr, *NotchGlassFrame)
)

// Checking whether to offer the setting must not load Swift at startup.
func NotchGlassAvailable() bool {
	return notchGlassLibrary() != ""
}

func notchGlassLibrary() string {
	if objc.GetClass("NSGlassEffectView") == 0 {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return bundledNotchGlass(exe)
}

func bundledNotchGlass(exe string) string {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	bundle, ok := AppBundleForExecutable(exe)
	if !ok || filepath.Dir(exe) != filepath.Join(bundle, "Contents", "MacOS") {
		return ""
	}
	library := filepath.Join(bundle, "Contents", "Resources", "RakkoGlass.dylib")
	// Don't follow a replacement Resources directory or dylib outside the app.
	resolved, err := filepath.EvalSymlinks(library)
	if err != nil || resolved != library {
		return ""
	}
	if info, err := os.Stat(library); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return library
}

func loadNotchGlass() bool {
	notchGlassOnce.Do(func() {
		library := notchGlassLibrary()
		if library == "" {
			return
		}
		handle, err := purego.Dlopen(library, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			log.Printf("Rakko liquid glass: %v", err)
			return
		}
		install, installErr := purego.Dlsym(handle, "rakko_install_notch_glass")
		update, updateErr := purego.Dlsym(handle, "rakko_update_notch_glass")
		if installErr != nil || updateErr != nil {
			log.Printf("Rakko liquid glass: bridge unavailable (%v, %v)", installErr, updateErr)
			_ = purego.Dlclose(handle)
			return
		}
		purego.RegisterFunc(&installNotchGlass, install)
		purego.RegisterFunc(&updateNotchGlass, update)
	})
	return installNotchGlass != nil
}

func InstallNotchGlass(window uintptr) bool {
	return window != 0 && loadNotchGlass() && installNotchGlass(window) == 1
}

func UpdateNotchGlass(window uintptr, frame *NotchGlassFrame) {
	if window != 0 && updateNotchGlass != nil {
		updateNotchGlass(window, frame)
	}
}
