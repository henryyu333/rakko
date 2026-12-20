//go:build darwin

package shell

// Real-window evidence for the Agent 完成提醒 capsule: the installed hook
// command is read back out of Claude Code's settings in a temporary home,
// run through /bin/sh with a real Claude Code Stop payload, and the notch
// shows the capsule. A second session finishes while the first capsule is
// up, so the queue is exercised too. Run with RAKKO_BASKET_SMOKE=1; the
// PNGs land in /tmp/rakko-agent/.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rakko/internal/agentnotify"
	appusage "rakko/internal/app/usage"
)

const agentShotDir = "/tmp/rakko-agent"

// claudeHookCommand reads Rakko's Stop command back from the settings file
// the switch wrote.
func claudeHookCommand(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	for _, group := range doc.Hooks["Stop"] {
		for _, h := range group.Hooks {
			if strings.Contains(h.Command, "--agent-hook --tool claude") {
				return h.Command
			}
		}
	}
	t.Fatalf("no Stop command in %s:\n%s", path, data)
	return ""
}

// runHook runs the installed command exactly as Claude Code does: through
// the shell, with the payload on stdin.
func runHook(t *testing.T, command, payload string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Stdin = strings.NewReader(payload)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the installed hook failed: %v (%s)", err, out)
	} else if len(out) != 0 {
		t.Fatalf("the installed hook wrote to stdout: %q", out)
	}
}

// waitAgentTask waits until the feature's session table has the prompt's
// task: Stop may arrive before the prompt's socket goroutine finished, and
// the completion would then fall back to the directory name.
func waitAgentTask(t *testing.T, a *rakko, task string, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		running, _ := a.usage.AgentSnapshot(time.Now())
		for _, run := range running {
			if run.Tool == agentnotify.ToolClaude && run.Task == task {
				return true
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	return false
}

// waitAgentCapsule waits until the capsule on screen names task. The
// monitor's own tick advances the queue; a test that pumps liveNow here
// would hide a missing repaint or wake.
func waitAgentCapsule(t *testing.T, a *rakko, task string, within time.Duration) appusage.LiveCard {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		var got appusage.LiveCard
		onMain(func() {
			if a.live.shown {
				got = a.live.cur.card
			}
		})
		if c, ok := got.(*appusage.AgentCard); ok && c.Task() == task {
			return c
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("no capsule for %q within %v", task, within)
	return nil
}

func TestAgentNotifySmoke(t *testing.T) {
	a := liveSmokeRakko(t)
	if err := os.MkdirAll(agentShotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	stubUsageEnv(t, home, os.Args[0])
	prevUsage := a.usage
	onMain(func() {
		a.usage = appusage.NewWithSeams(a, appusage.Deps{
			GoWork: launchSeams.GoWork,
		}, usageSeams(&launchSeams))
		a.settings.AgentNotify.Enabled = true
		a.usage.SetAgentNotify(true)
	})
	t.Cleanup(func() {
		onMain(func() {
			a.usage.StopAgentNotify()
			a.usage = prevUsage
		})
	})
	// The temporary home has no agent config yet; install the single hook
	// entry explicitly so the installed command is the one tested.
	if err := agentnotify.Connect(home, a.dataDir, os.Args[0], agentnotify.ToolClaude); err != nil {
		t.Fatal(err)
	}

	path := agentnotify.ConfigPath(home, agentnotify.ToolClaude)
	command := claudeHookCommand(t, path)
	t.Logf("installed command: %s", command)

	// Session 1: the prompt names the task, Stop finishes the turn.
	runHook(t, command, `{"session_id":"smoke-1","hook_event_name":"UserPromptSubmit","cwd":"/tmp/rakko-agent/proj","prompt":"Fix the failing parser test\nand then rerun the suite"}`)
	if !waitAgentTask(t, a, "Fix the failing parser test", 3*time.Second) {
		t.Fatal("the prompt event never reached the app")
	}
	runHook(t, command, `{"session_id":"smoke-1","hook_event_name":"Stop","cwd":"/tmp/rakko-agent/proj"}`)
	waitAgentCapsule(t, a, "Fix the failing parser test", 3*time.Second)
	shot := liveShot(t, a, "agent-claude-done")
	copyShot(t, shot, "agent-claude-done.png")

	// Session 2 finishes while the first is still up: it waits its turn.
	runHook(t, command, `{"session_id":"smoke-2","hook_event_name":"UserPromptSubmit","cwd":"/tmp/rakko-agent/notes","prompt":"Ship the release notes"}`)
	runHook(t, command, `{"session_id":"smoke-2","hook_event_name":"Stop","cwd":"/tmp/rakko-agent/notes"}`)
	waitAgentCapsule(t, a, "Ship the release notes", 10*time.Second)
	shot = liveShot(t, a, "agent-claude-queued")
	copyShot(t, shot, "agent-claude-queued.png")
	onMain(func() { a.clearLive() })
}

// copyShot keeps the evidence in the task's own directory; liveShot writes
// into the shared live-activity folder.
func copyShot(t *testing.T, from, name string) {
	t.Helper()
	body, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentShotDir, name), body, 0o644); err != nil {
		t.Fatal(err)
	}
}
