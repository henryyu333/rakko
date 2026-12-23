//go:build !windows

// The Windows transport (named pipes, process identity) and its CLI
// arrive with the agent-approval batch; these tests drive the Unix
// socket and shell forms.

package agentnotify

// Behavioral checks for the three module tools: each rendered module is run
// by the real Node runtime against a fake Rakko binary that records the JSON
// it receives. The event sequences are the ones each host documents.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordedHook is what the fake binary received.
type recordedHook struct {
	Event   string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Cwd     string `json:"cwd"`
	Prompt  string `json:"prompt"`
}

func decodeHook(t *testing.T, line string) recordedHook {
	t.Helper()
	var h recordedHook
	if err := json.Unmarshal([]byte(line), &h); err != nil {
		t.Fatalf("%q is not one hook payload: %v", line, err)
	}
	return h
}

// moduleHarness writes a fake Rakko binary that appends each hook payload as
// one line to events, the rendered module as module.mjs, and driver.mjs.
func moduleHarness(t *testing.T, tool Tool, driver string) (dir, events string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir = t.TempDir()
	events = filepath.Join(dir, "events")
	exe := filepath.Join(dir, "fake-rakko")
	// One O_APPEND write per payload: detach: true lets two completions run
	// at once, so a cat plus a printf could interleave.
	script := "#!/bin/sh\npayload=$(cat)\nprintf '%s\\n' \"$payload\" >> " + shellQuote(events) + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := specFor(tool)
	body := renderModule(s.module, tool, exe, "")
	if err := os.WriteFile(filepath.Join(dir, "module.mjs"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "driver.mjs"), []byte(driver), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, events
}

func runNodeDriver(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("node", "driver.mjs")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node driver: %v\n%s", err, out)
	}
	return string(out)
}

// waitEvents waits until path holds want newline-terminated records.
func waitEvents(t *testing.T, path string, want int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		body, _ := os.ReadFile(path)
		text := strings.TrimSpace(string(body))
		var lines []string
		if text != "" {
			lines = strings.Split(text, "\n")
		}
		if len(lines) == want {
			return lines
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s holds %d events, want %d:\n%s", path, len(lines), want, body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// omp reports through session_stop only: a subagent never announces, and
// the handler returns nothing so omp reads no decision from it.
func TestOmpModuleUsesSessionStop(t *testing.T) {
	dir, events := moduleHarness(t, ToolOmp, `
import mod from "./module.mjs";
const seen = [];
const handlers = {};
mod({ on(name, fn) { seen.push(name); handlers[name] = fn; } });
handlers["before_agent_start"]({ prompt: "Fix the subagent bug\nsecond line" });
const returned = handlers["session_stop"]({}, { cwd: "/tmp/proj" });
console.log(JSON.stringify({ seen, returned: returned === undefined ? "undefined" : typeof returned }));
if (!seen.includes("session_stop") || seen.includes("agent_end")) process.exit(3);
`)
	out := runNodeDriver(t, dir)
	if !strings.Contains(out, `"returned":"undefined"`) {
		t.Fatalf("session_stop returned something:\n%s", out)
	}
	lines := waitEvents(t, events, 1)
	h := decodeHook(t, lines[0])
	if h.Event != "session_stop" || h.Cwd != "/tmp/proj" || h.Prompt != "Fix the subagent bug\nsecond line" {
		t.Fatalf("event = %+v", h)
	}
	body := readFile(t, filepath.Join(dir, "module.mjs"))
	if strings.Contains(body, `pi.on("agent_end"`) {
		t.Fatal("the omp module still listens to agent_end")
	}
}

// pi keeps agent_end but ignores an end that is only waiting for the
// session's own background work.
func TestPiModuleWaitsForAsyncWork(t *testing.T) {
	dir, events := moduleHarness(t, ToolPi, `
import mod from "./module.mjs";
const handlers = {};
mod({ on(name, fn) { handlers[name] = fn; } });
handlers["before_agent_start"]({ prompt: "Ship it" });
handlers["agent_end"]({ awaitingAsyncWork: true }, { cwd: "/tmp/proj" });
wait(120).then(() => {
  handlers["agent_end"]({ awaitingAsyncWork: false }, { cwd: "/tmp/proj" });
});
function wait(ms) { return new Promise(r => setTimeout(r, ms)); }
`)
	runNodeDriver(t, dir)
	lines := waitEvents(t, events, 1)
	// The paused end must not have produced a second record.
	time.Sleep(200 * time.Millisecond)
	if again, _ := os.ReadFile(events); strings.Count(string(again), "hook_event_name") != 1 {
		t.Fatalf("a paused agent_end announced as finished:\n%s", again)
	}
	if h := decodeHook(t, lines[0]); h.Event != "agent_end" || h.Prompt != "Ship it" || h.Cwd != "/tmp/proj" {
		t.Fatalf("event = %+v", h)
	}
}

// opencode's V2 plugin subscribes to the event stream and names the session
// after the newest prompt, not its first one.
func TestOpencodeModuleNamesTheLatestPrompt(t *testing.T) {
	var turn = func(id, text string) string {
		return `{type:"message.updated", properties:{info:{id:"` + id + `", role:"user", sessionID:"s1"}}},
{type:"message.part.updated", properties:{part:{type:"text", messageID:"` + id + `", text:"` + text + `", sessionID:"s1"}}},
{type:"session.idle", properties:{sessionID:"s1", cwd:"/tmp/proj"}}`
	}
	dir, events := moduleHarness(t, ToolOpencode, `
import mod from "./module.mjs";
const events = [`+turn("m1", "first task")+`,`+turn("m2", "second task")+`];
let cleanup;
const ctx = {
  location: { directory: "/tmp/proj" },
  event: {
    subscribe() {
      return (async function* () { for (const event of events) yield event; })();
    },
  },
};
cleanup = await mod.setup(ctx);
await new Promise((resolve) => setTimeout(resolve, 300));
if (typeof cleanup === "function") cleanup();
`)
	// The module imports @opencode/plugin; the real package is not part of
	// this repository, so the harness supplies the one symbol it uses.
	stub := filepath.Join(dir, "node_modules", "@opencode", "plugin")
	if err := os.MkdirAll(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "package.json"),
		[]byte(`{"name":"@opencode/plugin","type":"module","exports":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "index.js"),
		[]byte("export const Plugin = { define: (plugin) => plugin };\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runNodeDriver(t, dir)
	lines := waitEvents(t, events, 2)
	// Detached children may reach the recorder in either order; both turns
	// must name their own prompt.
	prompts := map[string]bool{}
	for _, line := range lines {
		h := decodeHook(t, line)
		if h.Event != "session.idle" || h.Cwd != "/tmp/proj" || h.Session != "s1" {
			t.Fatalf("event = %+v", h)
		}
		prompts[h.Prompt] = true
	}
	if !prompts["first task"] || !prompts["second task"] {
		t.Fatalf("turns named %v, want both prompts", prompts)
	}
}

// TestOpencodeV2EventFormat verifies opencode 2.x's data-wrapped
// session.inbox.enqueued and session.execution.succeeded events.
func TestOpencodeV2EventFormat(t *testing.T) {
	dir, events := moduleHarness(t, ToolOpencode, `
import mod from "./module.mjs";
const events = [
  {type:"session.inbox.enqueued", location:{directory:"/tmp/proj"}, data:{sessionID:"s2", item:{type:"user", payload:{text:"reply with just OK"}}}},
  {type:"session.execution.succeeded", location:{directory:"/tmp/proj"}, data:{sessionID:"s2"}}
];
const ctx = {
  location: { directory: "/tmp/proj" },
  event: {
    subscribe() {
      return (async function* () { for (const event of events) yield event; })();
    },
  },
};
const cleanup = await mod.setup(ctx);
await new Promise((resolve) => setTimeout(resolve, 300));
if (typeof cleanup === "function") cleanup();
`)
	stub := filepath.Join(dir, "node_modules", "@opencode", "plugin")
	if err := os.MkdirAll(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "package.json"),
		[]byte(`{"name":"@opencode/plugin","type":"module","exports":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "index.js"),
		[]byte("export const Plugin = { define: (plugin) => plugin };\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runNodeDriver(t, dir)
	lines := waitEvents(t, events, 1)
	h := decodeHook(t, lines[0])
	if h.Event != "session.idle" || h.Cwd != "/tmp/proj" || h.Session != "s2" || h.Prompt != "reply with just OK" {
		t.Fatalf("event = %+v", h)
	}
}

// approveModuleHarness writes a fake Rakko approve binary and one rendered
// approval module. The binary denies a command containing rm -rf and allows
// everything else, so the module's deny/allow wiring is visible from the
// driver's result.
func approveModuleHarness(t *testing.T, tool Tool, driver string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-rakko")
	script := "#!/bin/sh\npayload=$(cat)\ncase \"$payload\" in\n  *\"rm -rf\"*) printf '%s' '{\"decision\":\"deny\",\"message\":\"stop\"}' ;;\n  *) printf '%s' '{\"decision\":\"allow\"}' ;;\nesac\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := specFor(tool)
	body := renderApproveModule(s.approve.module, tool, exe, "")
	if err := os.WriteFile(filepath.Join(dir, "module.mjs"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "driver.mjs"), []byte(driver), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// omp's tool_approval_requested handler answers with the denial/allowance
// from Rakko and returns before the child finishes, so omp's own dialog
// stays available. The input comes from the earlier tool_call event.
func TestOmpApproveModule(t *testing.T) {
	dir := approveModuleHarness(t, ToolOmp, `
import mod from "./module.mjs";
const handlers = {};
const resolved = [];
const ctx = {
  cwd: "/tmp/proj",
  resolveToolApproval(id, answer) { resolved.push([id, answer]); return true; },
};
mod({ on(name, fn) { handlers[name] = fn; } });
handlers["tool_call"]({type:"tool_call", toolCallId:"c1", toolName:"bash", input:{command:"rm -rf build"}}, ctx);
const returned = handlers["tool_approval_requested"]({
  type:"tool_approval_requested", answerable:true, approvalId:"a1",
  toolCallId:"c1", toolName:"bash", sessionId:"s1",
}, ctx);
handlers["tool_call"]({type:"tool_call", toolCallId:"c2", toolName:"bash", input:{command:"ls"}}, ctx);
handlers["tool_approval_requested"]({
  type:"tool_approval_requested", answerable:true, approvalId:"a2",
  toolCallId:"c2", toolName:"bash", sessionId:"s1",
}, ctx);
handlers["tool_approval_requested"]({
  type:"tool_approval_requested", answerable:false, approvalId:"a3",
  toolCallId:"c3", toolName:"bash", sessionId:"s1",
}, ctx);
for (let i = 0; i < 100 && resolved.length < 2; i++) await new Promise((r) => setTimeout(r, 20));
await new Promise((r) => setTimeout(r, 100));
console.log(JSON.stringify({ returned: returned === undefined ? "undefined" : typeof returned, resolved }));
`)
	out := runNodeDriver(t, dir)
	if !strings.Contains(out, `"returned":"undefined"`) {
		t.Fatalf("tool_approval_requested handler did not return before asking:\n%s", out)
	}
	for _, want := range []string{`["a1","deny"]`, `["a2","once"]`} {
		if !strings.Contains(out, want) {
			t.Fatalf("omp approval did not resolve %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, `"a3"`) {
		t.Fatalf("omp answered an unanswerable approval:\n%s", out)
	}
}

// The approval event carries no shellCommand in this test; an empty input
// falls back to an empty object rather than a crash.
func TestOmpApproveModuleWithoutRecordedInput(t *testing.T) {
	dir := approveModuleHarness(t, ToolOmp, `
import mod from "./module.mjs";
const handlers = {};
const resolved = [];
mod({ on(name, fn) { handlers[name] = fn; } });
handlers["tool_approval_requested"]({
  type:"tool_approval_requested", answerable:true, approvalId:"a9",
  toolCallId:"missing", toolName:"bash", sessionId:"s1",
}, { cwd: "/tmp/proj", resolveToolApproval(id, answer) { resolved.push([id, answer]); } });
for (let i = 0; i < 100 && resolved.length < 1; i++) await new Promise((r) => setTimeout(r, 20));
console.log(JSON.stringify({ resolved }));
`)
	out := runNodeDriver(t, dir)
	if !strings.Contains(out, `["a9","once"]`) {
		t.Fatalf("omp approval without a tool_call record did not still ask:\n%s", out)
	}
}

// pi's tool_call handler blocks only on a deny; an allow returns nothing,
// which is pi's normal flow.
func TestPiApproveModule(t *testing.T) {
	dir := approveModuleHarness(t, ToolPi, `
import mod from "./module.mjs";
const handlers = {};
mod({ on(name, fn) { handlers[name] = fn; } });
const denied = await handlers["tool_call"]({toolName:"bash", input:{command:"rm -rf build"}}, {cwd:"/tmp/proj"});
const allowed = await handlers["tool_call"]({toolName:"bash", input:{command:"ls"}}, {cwd:"/tmp/proj"});
console.log(JSON.stringify({denied, allowed: allowed === undefined ? "none" : allowed}));
`)
	out := runNodeDriver(t, dir)
	if !strings.Contains(out, `"denied":{"block":true,"reason":"stop"}`) {
		t.Fatalf("pi did not block the denied call:\n%s", out)
	}
	if !strings.Contains(out, `"allowed":"none"`) {
		t.Fatalf("pi blocked an allowed call:\n%s", out)
	}
}

// opencode's evaluate hook changes effect only when Rakko denies; another
// effect is left alone.
func TestOpencodeApproveModule(t *testing.T) {
	dir := approveModuleHarness(t, ToolOpencode, `
import mod from "./module.mjs";
let evaluate;
const ctx = {
  location: { directory: "/tmp/proj" },
  permission: { hook(name, fn) { if (name === "evaluate") evaluate = fn; } },
};
await mod.setup(ctx);
const denied = {action:"bash", resources:["rm -rf build"], sessionID:"s1", effect:"ask"};
await evaluate(denied);
const allowed = {action:"read", resources:["/tmp/a"], sessionID:"s1", effect:"allow"};
await evaluate(allowed);
console.log(JSON.stringify({denied, allowed}));
`)
	// The module imports @opencode/plugin; the harness supplies its define.
	stub := filepath.Join(dir, "node_modules", "@opencode", "plugin")
	if err := os.MkdirAll(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "package.json"),
		[]byte(`{"name":"@opencode/plugin","type":"module","exports":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stub, "index.js"),
		[]byte("export const Plugin = { define: (plugin) => plugin };\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := runNodeDriver(t, dir)
	if !strings.Contains(out, `"effect":"deny","message":"stop"`) {
		t.Fatalf("opencode did not deny:\n%s", out)
	}
	if !strings.Contains(out, `"allowed":{"action":"read","resources":["/tmp/a"],"sessionID":"s1","effect":"allow"}`) {
		t.Fatalf("opencode changed an allow:\n%s", out)
	}
}
