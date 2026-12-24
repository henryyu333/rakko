//go:build darwin

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	appusage "rakko/internal/app/usage"
)

// agentCardProbe mounts the retained panel in island mode with the live
// queue enabled, matching the path a Windows completion notice takes.
func agentCardProbe(t *testing.T) (*rakko, *ui.Tester) {
	t.Helper()
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = true
	a.win = &mygo.Window{}
	a.settings.AgentNotify.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	v := newRealTester(a.view, 800, 130)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	return a, v
}

// The completion card is laid out at the final shell shape while the peek
// grows: laying it out in the first frame's width squeezed the agent name
// and task into a narrow box inside a wide black shell.
func TestLiveAgentCardUsesFinalShellWidth(t *testing.T) {
	a, v := agentCardProbe(t)
	task := "整理发布说明并更新 CHANGELOG"
	a.usage.PushAgentDone(agentnotify.ToolCodex, task)
	for range 30 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if want := a.fx.w; want < 359 {
		t.Fatalf("shell width=%.1f, want the 360pt agent card", want)
	}
	rect, ok := v.Find(task)
	if !ok {
		t.Fatalf("task %q not rendered", task)
	}
	if rect.W < 150 {
		t.Fatalf("task laid out in %.1fpt, want the final card width (squeezed into the first peek frame)", rect.W)
	}
	name, ok := v.Find(agentnotify.ToolCodex.Name())
	if !ok || name.W < 30 {
		t.Fatalf("agent name rect=%+v ok=%v, want the full name", name, ok)
	}
}

// A completion card keeps its content mounted while the shell folds back:
// clearing the event first painted a full-sized black shell with no card.
func TestLiveAgentCardKeepsContentWhileFolding(t *testing.T) {
	a := liveRakko()
	a.locale = "zh-Hans"
	a.island = false
	a.win = &mygo.Window{}
	a.settings.AgentNotify.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	v := newRealTester(a.view, 800, 130)
	v.SetLocale("zh-Hans")
	v.Frame()
	v.Frame()
	task := "整理发布说明并更新 CHANGELOG"
	a.usage.PushAgentDone(agentnotify.ToolCodex, task)
	for range 20 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(task) {
		t.Fatalf("completion card is not shown while held")
	}
	folding := false
	for range 500 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
		if !a.panelD.peekFolding {
			continue
		}
		folding = true
		if a.fx.h > 40 && !v.HasText(task) {
			t.Fatalf("card content disappeared while the %.0fpt shell was still folding", a.fx.h)
		}
		if a.fx.h <= 32.1 {
			break
		}
	}
	if !folding {
		t.Fatalf("completion card never folded back")
	}
	if v.HasText(task) {
		t.Fatalf("completion card still rendered after folding")
	}
}

// A second completion replaces the first without the peek leaving its
// capsule shape; the retained view must follow the new card, not keep the
// first one's content.
func TestLiveAgentCardRefreshesForNextCompletion(t *testing.T) {
	a, v := agentCardProbe(t)
	first, second := "First finished task", "Second finished task"
	a.usage.PushAgentDone(agentnotify.ToolCodex, first)
	for range 20 {
		v.Advance(16 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(first) {
		t.Fatalf("first completion card is not shown")
	}
	a.usage.PushAgentDone(agentnotify.ToolCodex, second)
	// Let the first card's five-second hold end; the queued card takes the
	// same peek shape without going through the chevron.
	for range 20 {
		v.Advance(300 * time.Millisecond)
		v.Frame()
	}
	if !v.HasText(second) {
		t.Fatalf("second completion card did not replace the first")
	}
	if v.HasText(first) {
		t.Fatalf("first completion card is still rendered")
	}
}
