//go:build windows

package capture

import "time"

// OCRPanelSettle is the wait after folding the panel before the picker
// opens: Windows shows the overlay immediately, so the closing shell would
// otherwise be the first thing the picker freezes.
const OCRPanelSettle = 300 * time.Millisecond
