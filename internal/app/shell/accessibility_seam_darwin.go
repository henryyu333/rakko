//go:build darwin

package shell

import "rakko/internal/platform"

// defaultAccessibilityProbe reports whether the app may send synthetic input.
func defaultAccessibilityProbe() bool { return platform.CanSendInput() }
