//go:build darwin

package capture

// OCRPanelSettle is the wait after folding the panel before the interactive
// picker opens. macOS launches screencapture -i interactively, so the fold
// and the picker overlap without a wait.
const OCRPanelSettle = 0
