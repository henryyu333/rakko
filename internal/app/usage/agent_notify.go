package usage

// Agent completion notices: the app side of internal/agentnotify. The
// socket only reports; this file keeps each session's latest task in
// memory, drops a completion that repeats the same session within two
// seconds, and hands the rest to the notch's live queue.

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/settings"
	"rakko/internal/textfit"
	"rakko/locales"
)

// agentNotifyAgentWindow is how long two completions from one session are
// treated as the same report (Grok reads Claude's config too, a resumed
// turn can fire twice).
const agentNotifyAgentWindow = 2 * time.Second

// agentNotifyTaskTTL bounds the in-memory task table: a session that has
// not spoken for this long is forgotten, so a day of terminals does not
// grow without end.
const agentNotifyTaskTTL = 2 * time.Hour

// NeedsAppNote marks the one error the UI words itself: the switch is on
// but this build is not an installed app, so nothing was written.
const NeedsAppNote = "needs-app"

// agentDoneHold is the reading time of an agent completion card.
const agentDoneHold = 5 * time.Second

// agentStableExe is the path written into every tool's configuration: the
// canonical path of this installed app, or empty when this build runs from a
// development location (nothing may be written then).
func (f *Feature) agentStableExe() string {
	exe, err := f.seams.ExecutablePath()
	if err != nil {
		return ""
	}
	path, ok := agentnotify.StableExePath(exe)
	if !ok {
		return ""
	}
	return path
}

// agentTask is one session's latest prompt and when it arrived.
type agentTask struct {
	tool agentnotify.Tool
	task string
	at   time.Time
}

// AgentRun is one row of the home page's AGENT section: a running or a
// just-finished session. Tool and At are what the row shows beside the
// task.
type AgentRun struct {
	Tool agentnotify.Tool
	Task string
	At   time.Time
}

// agentFinishedWindow is how long a finished session stays in the home
// page's AGENT section.
const agentFinishedWindow = 30 * time.Minute

// agentSettingRows caches per-tool hook state and last action failure for the
// Agent Notify and Approval settings groups.
type agentSettingRows struct {
	mu        sync.Mutex
	states    map[agentnotify.Tool]agentnotify.State
	notes     map[agentnotify.Tool]string
	failed    map[agentnotify.Tool]string
	refreshed time.Time
}

func newAgentSettingRows() agentSettingRows {
	return agentSettingRows{
		states: map[agentnotify.Tool]agentnotify.State{},
		notes:  map[agentnotify.Tool]string{},
		failed: map[agentnotify.Tool]string{},
	}
}

func (r *agentSettingRows) detected(home string, approvableOnly bool) []agentnotify.Tool {
	var out []agentnotify.Tool
	for _, tool := range agentnotify.Tools() {
		if approvableOnly && !tool.Approvable() {
			continue
		}
		if agentnotify.Installed(home, tool) {
			out = append(out, tool)
		}
	}
	return out
}

func (r *agentSettingRows) setFailed(failed map[agentnotify.Tool]string) {
	r.mu.Lock()
	r.failed = failed
	r.mu.Unlock()
}

func (r *agentSettingRows) recordTool(tool agentnotify.Tool, err error) {
	r.mu.Lock()
	if err != nil {
		r.failed[tool] = err.Error()
	} else {
		delete(r.failed, tool)
	}
	r.mu.Unlock()
}

func (r *agentSettingRows) refresh(f *Feature, home, dataDir string, enabled, approvableOnly bool, status func(home, dir string, tool agentnotify.Tool) (agentnotify.State, string)) {
	stable := f.agentStableExe() != ""
	states := map[agentnotify.Tool]agentnotify.State{}
	notes := map[agentnotify.Tool]string{}
	r.mu.Lock()
	failed := make(map[agentnotify.Tool]string, len(r.failed))
	for tool, why := range r.failed {
		failed[tool] = why
	}
	r.mu.Unlock()
	for _, tool := range r.detected(home, approvableOnly) {
		st, note := agentnotify.StateNotInjected, ""
		if enabled {
			st, note = status(home, dataDir, tool)
			if st != agentnotify.StateInjected && !stable {
				// The switch is on but this build cannot own a hook entry.
				st, note = agentnotify.StateError, NeedsAppNote
			}
		}
		if why, bad := failed[tool]; bad {
			// The last explicit action on this tool did not work; that says
			// more than the file's state, which the action was meant to
			// change.
			st, note = agentnotify.StateError, why
		}
		states[tool] = st
		if note != "" {
			notes[tool] = note
		}
	}
	r.mu.Lock()
	r.states, r.notes, r.refreshed = states, notes, time.Now()
	r.mu.Unlock()
}

func (r *agentSettingRows) refreshIfStale(refresh func()) {
	r.mu.Lock()
	stale := r.states == nil || time.Since(r.refreshed) > time.Second
	r.mu.Unlock()
	if stale {
		refresh()
	}
}

func (r *agentSettingRows) row(tool agentnotify.Tool) (agentnotify.State, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.states[tool]
	return st, r.notes[tool], ok
}

// agentNotifyFeature holds the socket, the per-session task names and the
// settings rows' last known state.
type agentNotifyFeature struct {
	owner *Feature
	home  string
	dir   string
	srv   *agentnotify.Server

	mu       sync.Mutex
	tasks    map[string]agentTask // running: prompt seen, no completion yet
	finished map[string]agentTask // completed, kept for the home page
	posted   map[string]time.Time
	rows     agentSettingRows
	// node is the whole-group failure: the binary is not an installed app.
	node string
}

func newAgentNotifyFeature(owner *Feature) *agentNotifyFeature {
	home, _ := owner.seams.HomeDir()
	return &agentNotifyFeature{
		owner: owner, home: home, dir: owner.host.DataDir(),
		tasks: map[string]agentTask{}, finished: map[string]agentTask{},
		posted: map[string]time.Time{},
		rows:   newAgentSettingRows(),
	}
}

// agentFeature returns the feature, creating it on first use.
func (f *Feature) agentFeature() *agentNotifyFeature {
	if f.agent == nil {
		f.agent = newAgentNotifyFeature(f)
	}
	return f.agent
}

// startListening opens the socket; a failure is kept on the feature and
// shown in the settings group.
func (f *agentNotifyFeature) start() {
	if f.srv != nil {
		return
	}
	srv, err := agentnotify.Listen(f.dir, f.accept, f.owner.approvalFeature().ask)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		f.node = err.Error()
		return
	}
	f.node = ""
	f.srv = srv
}

// stop closes the socket. Entries already written into a tool's
// configuration are removed by the switch handler, not here.
func (f *agentNotifyFeature) stop() {
	f.mu.Lock()
	srv := f.srv
	f.srv = nil
	f.mu.Unlock()
	if srv != nil {
		srv.Close()
	}
}

// accept folds one hook event into the session table and posts a
// completion. It runs on the socket's goroutine.
func (f *agentNotifyFeature) accept(ev agentnotify.Event) {
	now := time.Now()
	key := string(ev.Tool) + "|" + ev.Session
	if agentnotify.PromptEvent(ev.Event) {
		if task := agentTaskName(ev.Prompt); task != "" {
			f.mu.Lock()
			f.tasks[key] = agentTask{tool: ev.Tool, task: task, at: now}
			delete(f.finished, key) // a new turn in this session
			f.pruneLocked(now)
			f.mu.Unlock()
		}
		return
	}
	if !agentnotify.DoneEvent(ev.Event) {
		return
	}
	f.mu.Lock()
	entry := f.tasks[key]
	delete(f.tasks, key)
	last, seen := f.posted[key]
	if seen && now.Sub(last) < agentNotifyAgentWindow {
		f.mu.Unlock()
		return // the same finish, reported twice
	}
	f.posted[key] = now
	f.pruneLocked(now)
	f.mu.Unlock()

	task := entry.task
	if task == "" {
		// Plugin tools (opencode, omp, pi) carry the prompt on the
		// completion event itself, because their module kept it in memory.
		task = agentTaskName(ev.Prompt)
	}
	if task == "" {
		task = filepath.Base(ev.Cwd)
		if task == "." || task == string(filepath.Separator) || task == "" {
			task = ""
		}
	}
	tool := ev.Tool
	if task != "" {
		f.mu.Lock()
		f.finished[key] = agentTask{tool: tool, task: task, at: now}
		f.mu.Unlock()
	}
	f.owner.seams.RunOnMain(func() {
		f.owner.PushAgentDone(tool, task)
		f.owner.host.Wake()
	})
}

// snapshot is the home page's AGENT section: the turns under way now,
// newest first, and the ones that finished in the last 30 minutes, newest
// first. Both are copies; the caller may run off the main thread's lock.
func (f *agentNotifyFeature) snapshot(now time.Time) (running, done []AgentRun) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.tasks {
		running = append(running, AgentRun{Tool: t.tool, Task: t.task, At: t.at})
	}
	for _, t := range f.finished {
		if now.Sub(t.at) <= agentFinishedWindow {
			done = append(done, AgentRun{Tool: t.tool, Task: t.task, At: t.at})
		}
	}
	byRecent := func(rows []AgentRun) {
		sort.Slice(rows, func(i, j int) bool {
			if !rows[i].At.Equal(rows[j].At) {
				return rows[i].At.After(rows[j].At)
			}
			if rows[i].Task != rows[j].Task {
				return rows[i].Task < rows[j].Task
			}
			return rows[i].Tool < rows[j].Tool
		})
	}
	byRecent(running)
	byRecent(done)
	return running, done
}

// pruneLocked forgets sessions and dedupe marks that aged out.
func (f *agentNotifyFeature) pruneLocked(now time.Time) {
	for key, t := range f.tasks {
		if now.Sub(t.at) > agentNotifyTaskTTL {
			delete(f.tasks, key)
		}
	}
	for key, t := range f.finished {
		if now.Sub(t.at) > agentNotifyTaskTTL {
			delete(f.finished, key)
		}
	}
	for key, at := range f.posted {
		if now.Sub(at) > agentNotifyTaskTTL {
			delete(f.posted, key)
		}
	}
}

// The agent completion card (design/explore/agent-done.html, option B): a
// first line with the tool's mark, its name and a green 完成, and the task
// on a second line under the name.
const (
	agentCardW     = 360
	agentCardBody  = 46 // both lines under the notch band
	agentCardPadX  = 16
	agentCardIsleH = 58 // the island's floating card
	agentCardCheck = 16
)

// AgentCard is one completion's card. The shell's live queue sizes, draws
// and holds it; the feature owns its content.
type AgentCard struct {
	owner *Feature
	tool  agentnotify.Tool
	agent string
	task  string
}

// PushAgentDone shows one completion capsule. Runs on the main thread.
func (f *Feature) PushAgentDone(tool agentnotify.Tool, task string) {
	if task == "" {
		task = f.host.Loc().LiveAgentTaskFallback()
	}
	f.host.PushLive(&AgentCard{owner: f, tool: tool, agent: tool.Name(), task: task}, agentDoneHold, time.Now())
}

// Size is the shell the card needs.
func (c *AgentCard) Size() (w, h float32) {
	baseW, _ := c.owner.host.AnchorSize()
	w = max(agentCardW, baseW+60)
	if c.owner.host.Island() {
		return w, agentCardIsleH
	}
	return w, float32(max(32, c.owner.host.NotchHeight())) + agentCardBody
}

// Draw draws the card's two lines inside the shell's lower band.
func (c *AgentCard) Draw(w, h float32, k float32) ui.Element {
	l := l10n.Loc()
	top := h - agentCardBody
	if c.owner.host.Island() {
		top = (h - (agentCardBody - 8)) / 2
	}
	card := ui.Column().Key("live-agent-card").Style(style.Width(w), style.Height(h), style.Padding(top, agentCardPadX, 0, agentCardPadX), style.Gap(5), style.Opacity(min(max(k*k, 0), 1))).Label(c.StatusLine(l))
	card.Children(func() {
		ui.Row().Key("live-agent-l1").Style(style.Width(style.Fill), style.Gap(9), style.Align(style.Center)).Children(func() {
			logo, tint, mark := AgentLogo(c.tool)
			icons.Mark(logo, tint, mark)
			ui.Text(c.agent).Style(style.SingleLine(true), style.FontSize(13), style.FontWeight(600), style.TextColor(ink), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
			ui.Box().Style(style.Grow(1))
			ui.Row().Key("live-agent-done").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				agentCheck()
				ui.Text(l.LiveAgentDone()).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(600), style.TextColor(success))
			})
		})
		ui.Text(c.task).Style(style.SingleLine(true), style.FontSize(12), style.FontWeight(500), style.TextColor(ink2), style.Margin(0, 0, 0, icons.RowMark+9), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"))
	})
	return card
}

// StatusLine is the card's one spoken sentence.
func (c *AgentCard) StatusLine(l locales.Messages) string {
	return l.LiveStatusAgentDone(c.agent, c.task)
}

// Task is the session's latest prompt line.
func (c *AgentCard) Task() string { return c.task }

// agentCheck is the green disc with a dark tick.
func agentCheck() {
	ui.Box().Key("live-agent-check").Style(style.Width(agentCardCheck), style.Height(agentCardCheck)).Draw(func(p *ui.Painter, r ui.Rect) {
		var disc ui.Path
		disc.Circle(r.X+r.W/2, r.Y+r.H/2, r.W/2)
		p.FillPath(&disc, success)
		var tick ui.Path
		tick.MoveTo(r.X+r.W*0.27, r.Y+r.H*0.52).LineTo(r.X+r.W*0.44, r.Y+r.H*0.69).LineTo(r.X+r.W*0.74, r.Y+r.H*0.34)
		p.StrokePath(&tick, 2, style.RGB(0, 0, 0))
	})
}

// SetAgentNotify saves the switch and applies it: on starts the socket and
// writes Rakko's entries into every installed tool, off removes every entry
// again.
func (f *Feature) SetAgentNotify(on bool) {
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.AgentNotify.Enabled = on }) {
		return
	}
	f.agentApply(on)
}

// agentApply is the switch's side effects, shared with startup.
func (f *Feature) agentApply(on bool) {
	a := f.agentFeature()
	cfg := f.host.Settings()
	if !on {
		if cfg.Approval.Enabled {
			a.start() // approvals keep the socket open
		} else {
			a.stop()
		}
		// Every tool, not only the detected ones: an entry written while a
		// tool looked installed must still go when it no longer does.
		// Disconnect leaves files without Rakko's marker untouched; one it
		// could not clean (unparseable now) keeps its row in 出错.
		failed := map[agentnotify.Tool]string{}
		for _, tool := range agentnotify.Tools() {
			if err := agentnotify.Disconnect(a.home, a.dir, tool); err != nil {
				failed[tool] = err.Error()
			}
		}
		a.rows.setFailed(failed)
		a.refresh()
		return
	}
	a.rows.setFailed(map[agentnotify.Tool]string{})
	a.start()
	exe := f.agentStableExe()
	failed := map[agentnotify.Tool]string{}
	if exe != "" {
		for _, tool := range agentnotify.Tools() {
			if !agentnotify.Installed(a.home, tool) {
				continue
			}
			if cfg.AgentNotify.ToolOff(string(tool)) {
				// Its own switch is off: an entry an earlier version wrote
				// (or a master-off left behind) goes, and none is added.
				if err := agentnotify.Disconnect(a.home, a.dir, tool); err != nil {
					failed[tool] = err.Error()
				}
				continue
			}
			if err := agentnotify.Connect(a.home, a.dir, exe, tool); err != nil {
				failed[tool] = err.Error()
			}
		}
	}
	a.rows.setFailed(failed)
	a.refresh()
}

// SetAgentNotifyTool stores one tool's own switch and applies it at once:
// on installs Rakko's entry for that tool, off removes it. Every other
// tool's configuration is left as it is.
func (f *Feature) SetAgentNotifyTool(tool agentnotify.Tool, on bool) {
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.AgentNotify.SetToolOn(string(tool), on) }) {
		return
	}
	f.agentApplyTool(tool, on)
}

// agentApplyTool is one tool's own switch: connect or disconnect that tool,
// and nothing else.
func (f *Feature) agentApplyTool(tool agentnotify.Tool, on bool) {
	a := f.agentFeature()
	var err error
	if on {
		a.start()
		if exe := f.agentStableExe(); exe != "" {
			err = agentnotify.Connect(a.home, a.dir, exe, tool)
		}
	} else {
		err = agentnotify.Disconnect(a.home, a.dir, tool)
	}
	a.rows.recordTool(tool, err)
	a.refresh()
}

// StartAgentNotify starts listening at launch when the switch is on. It
// writes nothing: entries belong to the switch being turned on.
func (f *Feature) StartAgentNotify() {
	cfg := f.host.Settings()
	if !cfg.AgentNotify.Enabled && !cfg.Approval.Enabled {
		return
	}
	a := f.agentFeature()
	a.start()
	a.refresh()
}

// refresh recomputes the settings rows' states. It reads only the files
// Rakko itself may have written, and only while the switch is on: with the
// switch off every row is simply 未注入 and none of the tools' files are
// opened.
func (f *agentNotifyFeature) refresh() {
	f.rows.refresh(f.owner, f.home, f.dir, f.owner.host.Settings().AgentNotify.Enabled, false, agentnotify.Status)
}

// refreshIfStale recomputes the rows at most once a second while the
// settings page redraws.
func (f *agentNotifyFeature) refreshIfStale() {
	f.rows.refreshIfStale(f.refresh)
}

// settingRow is one detected tool's row: its state and the reason.
func (f *agentNotifyFeature) settingRow(tool agentnotify.Tool) (agentnotify.State, string, bool) {
	return f.rows.row(tool)
}

// detected lists the installed tools in settings order.
func (f *agentNotifyFeature) detected() []agentnotify.Tool {
	return f.rows.detected(f.home, false)
}

// agentTaskName is the task line: the prompt's first line, whitespace
// collapsed, cut to about 40 display units (20 Chinese characters) with an
// ellipsis. Pure; unit-tested.
func agentTaskName(prompt string) string {
	first := prompt
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	first = strings.Join(strings.Fields(first), " ")
	return truncateAgentTask(first)
}

// truncateAgentTask cuts at the display width: a wide (CJK) rune counts
// two units, so 20 Chinese characters and 40 Latin ones end at the same
// place on the capsule.
func truncateAgentTask(s string) string {
	return textfit.Clip(s, 40)
}

// The shell-facing reads the Agent 完成提醒 settings group and home page use.

// AgentDetected lists the installed tools in settings order.
func (f *Feature) AgentDetected() []agentnotify.Tool { return f.agentFeature().detected() }

// AgentRow is one detected tool's hook state, note and whether the row exists.
func (f *Feature) AgentRow(tool agentnotify.Tool) (agentnotify.State, string, bool) {
	return f.agentFeature().settingRow(tool)
}

// RefreshAgentRows recomputes the settings rows at most once a second.
func (f *Feature) RefreshAgentRows() { f.agentFeature().refreshIfStale() }

// AgentSnapshot is the home page's running and recently finished sessions.
func (f *Feature) AgentSnapshot(now time.Time) (running, done []AgentRun) {
	return f.agentFeature().snapshot(now)
}

// StopAgentNotify closes the socket at shutdown.
func (f *Feature) StopAgentNotify() {
	if f.agent != nil {
		f.agent.stop()
	}
}

// HasPendingAsk reports whether a permission card is on screen and still
// waiting: the panel must not open over it.
func (f *Feature) HasPendingAsk() bool {
	return f.approval != nil && f.approval.currentAsk() != nil
}

// SeedAgentRuns fills the home page's AGENT section with known rows. The
// acceptance gallery and the home tests use it; the socket never does.
func (f *Feature) SeedAgentRuns(running, done []AgentRun) {
	a := f.agentFeature()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tasks = map[string]agentTask{}
	a.finished = map[string]agentTask{}
	for i, r := range running {
		a.tasks[string(r.Tool)+"|seed-running-"+strconv.Itoa(i)] = agentTask{tool: r.Tool, task: r.Task, at: r.At}
	}
	for i, r := range done {
		a.finished[string(r.Tool)+"|seed-done-"+strconv.Itoa(i)] = agentTask{tool: r.Tool, task: r.Task, at: r.At}
	}
}

// AgentHome is the home directory the hook tools live under.
func (f *Feature) AgentHome() string { return f.agentFeature().home }
