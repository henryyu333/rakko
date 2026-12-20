//go:build windows

package shell

// defaultAccessibilityProbe answers whether accessibility input may be sent.
// Windows has no Accessibility permission, so it is always true; the snap
// gesture's own window access is what the platform reports.
func defaultAccessibilityProbe() bool { return true }
