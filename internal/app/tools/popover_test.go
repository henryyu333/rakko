package tools

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
)

type popoverHost struct {
	PageHost
}

func (h *popoverHost) PageShellW() float32         { return 440 }
func (h *popoverHost) PageShellH() float32         { return 600 }
func (h *popoverHost) Settings() settings.Settings { return settings.Default() }

// The popover's data readers are guarded: a page without the tools feature
// still draws (with empty data) instead of dereferencing nil.
func TestSysmonPopoverWithoutTheFeature(t *testing.T) {
	p := &Page{host: &popoverHost{}, metrics: PageMetrics{BandH: 30}, SysmonHoveredThisFrame: true}
	view := ui.NewTester(func(c *ui.Context) { p.sysmonPopoverOverlay(c, true) }, 440, 600)
	view.Frame()
}
