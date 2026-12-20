package shell

// Installing a tool widget in a known state: the shell's integration tests
// build the feature once with the widget supplied, instead of reaching into
// it after construction. Production never supplies widgets.

import (
	apptools "rakko/internal/app/tools"
)

// installToolWidgets rebuilds the tools feature, keeping the widgets that
// already exist and replacing the ones mutate names.
func installToolWidgets(a *rakko, mutate func(*apptools.Widgets)) {
	var w apptools.Widgets
	if a.tools != nil {
		w = apptools.Widgets{
			Clock:     a.tools.Clock(),
			Awake:     a.tools.Awake(),
			Player:    a.tools.Player(),
			Downloads: a.tools.Downloads(),
			SysMon:    a.tools.SysMon(),
		}
	}
	mutate(&w)
	a.tools = apptools.NewWithWidgets(a, a.seam().ToolsSeams(), w)
	// The page draws the feature it was built with; drop it so the next
	// draw rebuilds around the widgets just mounted.
	if a.toolsPageF != nil {
		a.toolsPageF = nil
	}
}

func mountClock(a *rakko, c *apptools.Clock) {
	installToolWidgets(a, func(w *apptools.Widgets) { w.Clock = c })
}

func mountAwake(a *rakko, m *apptools.Awake) {
	installToolWidgets(a, func(w *apptools.Widgets) { w.Awake = m })
}

func mountPlayer(a *rakko, m *apptools.NowPlaying) {
	installToolWidgets(a, func(w *apptools.Widgets) { w.Player = m })
}

func mountDownloads(a *rakko, m *apptools.Downloads) {
	installToolWidgets(a, func(w *apptools.Widgets) { w.Downloads = m })
}

func mountSysMon(a *rakko, m *apptools.SysMon) {
	installToolWidgets(a, func(w *apptools.Widgets) { w.SysMon = m })
}
