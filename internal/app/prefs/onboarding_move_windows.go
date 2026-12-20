//go:build windows

package prefs

// NewBundleName is what the guide calls the app the user runs: on Windows
// the installer's executable keeps this name.
const NewBundleName = "Rakko.exe"

// The first-launch guide on Windows: the app is always settled where the
// installer or the archive put it, so there is no move step, and Windows
// has no system-permission grants, so there is no permissions step either.
// Every install answered here is OriginInstalled.
func (f *Feature) onboardingOrigin() RunOrigin { return OriginInstalled }

// onboardingMove is the macOS bundle move. The Windows guide never offers
// the step, so the action is unreachable; it stays for the shared button
// path.
func (f *Feature) onboardingMove() {}
