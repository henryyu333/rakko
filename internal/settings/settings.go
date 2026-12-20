// Package settings keeps the user's preferences in settings.json inside the
// data directory, next to the shelf's own state.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"rakko/internal/agentnotify"
	"rakko/internal/aiusage"
	"rakko/internal/atomicfile"
)

// FileName is the preferences file inside the data directory.
const FileName = "settings.json"

// RetentionChoices are the periods offered in the menu-bar and settings
// menus; 0 (keep everything) is offered separately by the callers.
var RetentionChoices = []int{1, 7, 30}

// ClipboardLimits are the unpinned text limits offered in the menus.
var ClipboardLimits = []int{30, 100, 300}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Settings are the user-adjustable preferences. Every field must have its
// default in Default: a key missing from the file keeps that default.
type Settings struct {
	// RetentionDays removes items older than this many days; 0 or less
	// keeps everything.
	RetentionDays int `json:"retentionDays"`
	// ClipboardLimit caps how many unpinned clipboard texts are kept;
	// values below 1 load as the default.
	ClipboardLimit int `json:"clipboardLimit"`
	// ClipboardEnabled runs the clipboard recorder. A settings.json
	// written before the switch existed has no value and means on.
	ClipboardEnabled *bool `json:"clipboardEnabled,omitempty"`
	// ExcludedApps lists bundle identifiers whose copies are never
	// recorded into the shelf.
	ExcludedApps []string `json:"excludedApps"`
	// AutoCheckUpdates checks the GitHub release feed for a newer version
	// in the background.
	AutoCheckUpdates bool `json:"autoCheckUpdates"`
	// UpdateAutoInstall downloads and stages a found version without
	// asking, so only the ready-to-restart window appears. Off by default:
	// the notes live only in the found window.
	UpdateAutoInstall bool `json:"updateAutoInstall"`
	// UpdateSkippedVersion is the version 跳过这个版本 declined; automatic
	// checks never prompt for it again.
	UpdateSkippedVersion string `json:"updateSkippedVersion"`
	// UpdateRemindVersion is the version 稍后提醒我 deferred, until
	// UpdateRemindUntil.
	UpdateRemindVersion string `json:"updateRemindVersion"`
	// UpdateRemindUntil is when the 稍后提醒我 quiet period ends, in unix
	// seconds of the local clock; 0 means no quiet period.
	UpdateRemindUntil int64 `json:"updateRemindUntil"`
	// RemoveAfterDrag takes an item off the tray once it was dragged out
	// and dropped; pinned items stay.
	RemoveAfterDrag bool `json:"removeAfterDrag"`
	// ShellStyle is the closed shelf's outer shape on a screen with a
	// camera housing. Screens without one always draw the island.
	ShellStyle  ShellStyle          `json:"shellStyle"`
	LiquidGlass LiquidGlassSettings `json:"liquidGlass"`
	// Display pins the shelf to a screen: "" follows the pointer, "main"
	// stays on the primary display, and a decimal display id pins to that
	// display (falling back to primary while unplugged).
	Display string `json:"display,omitempty"`
	// SnapWindows lets a window dragged by its title bar to the notch pick
	// one of six arrangements.
	SnapWindows bool `json:"snapWindows"`
	// Language is the language the interface says: "" follows the system,
	// else a tag of a language the app ships ("zh-Hans", "en"). The app
	// keeps it here, not in the system's language settings.
	Language string `json:"language"`
	// AIUsage is the AI 用量 page: off by default; each source (quota and
	// local usage) can be switched separately.
	AIUsage AIUsageSettings `json:"aiUsage"`
	// LiveActivities is the 实时活动 group: the charging, headphone, download
	// and now-playing switches on the notch. Every switch is on for a fresh
	// install; a settings.json without the object keeps all four.
	LiveActivities LiveActivitySettings `json:"liveActivities"`
	// AgentNotify is the 设置 → AI group that announces a finished
	// agent turn on the notch. Off by default: while it is on, Rakko's hook
	// entries live in the installed agents' own configuration files.
	AgentNotify AgentNotifySettings `json:"agentNotify"`
	// Approval is the 设置 → AI group that puts an agent's permission
	// requests on the notch. Off by default and independent of AgentNotify:
	// it is a separate opt-in writing its own hook entries.
	Approval ApprovalSettings `json:"approval"`
	// Lyrics remembers whether the home page's lyrics column is open (the
	// player's lyrics button). A missing object keeps it closed: nothing is
	// asked of lrclib.net until the user opens it.
	Lyrics *LyricsSettings `json:"lyrics,omitempty"`
	// IslandPos is where the floating island was left on each display, by
	// display id. A display with no entry keeps the default position; the
	// notch style ignores the whole map.
	IslandPos map[string]IslandPos `json:"islandPos,omitempty"`
	// Pet is the desktop otter: whether it is out at all, and its size.
	Pet PetSettings `json:"pet"`
	// PetPos is where the otter was left on each display, by display id,
	// measured from that display's origin like IslandPos. A display with
	// no entry gets the default spot — bottom right, above the Dock — and
	// that absence is also how the first launch knows to play its arrival.
	PetPos map[string]IslandPos `json:"petPos,omitempty"`
	// PetDisplay is the display the otter was last left on, by the same id
	// PetPos uses. The spots of every display stay remembered, so a display
	// that comes back keeps its place; this decides which one the otter
	// returns to.
	PetDisplay string `json:"petDisplay,omitempty"`
	// Shortcuts are the global keyboard shortcuts. They are user-editable
	// in the Settings window, and every one is an Electron-style
	// accelerator ("Ctrl+Alt+Space").
	Shortcuts ShortcutSettings `json:"shortcuts"`
	// SearchMode is the mode the home search bar opens on: 全部, 应用 or
	// 文件. It is the default for the next opening, not a memory of the
	// last search: Tab changes one search without saving here. A file
	// without the key (an older version, a hand edit) keeps 全部.
	SearchMode SearchMode `json:"searchMode"`
	// PinnedApps is the app switcher's 固定常用 list of bundle identifiers,
	// in the order the wings show them. nil means the user never edited it
	// and the switcher shows its defaults; an explicit empty list (the
	// user unpinned everything or saved none) stays empty — a missing key
	// and "none" are different states, like Lyrics's pointer.
	PinnedApps *[]string `json:"pinnedApps,omitempty"`
	// Onboarding is the first-launch guide: Pending is set only by a
	// launch that found no settings.json (a fresh install) and cleared
	// when the guide finishes or is skipped. A file without the object —
	// every install that upgraded to this version — keeps Pending false,
	// so the guide is never replayed for users who already know the app.
	Onboarding OnboardingSettings `json:"onboarding"`

	// Weekly is the 每周简报. AppStats is the explicit consent to collect
	// frontmost-app time; it is off until the user turns it on in the
	// report and nothing turns it on for them.
	Weekly WeeklySettings `json:"weekly"`

	// SysMon configures the 系统性能监控 tool card, detail popover, and
	// optional resting notch/island wings.
	SysMon SysMonSettings `json:"sysMon"`
}

// LiquidGlassSettings remembers the selected effect while glass is off.
type LiquidGlassSettings struct {
	Enabled bool `json:"enabled"`
	Effect  int  `json:"effect"`
}

func (s LiquidGlassSettings) SelectedEffect() int {
	if s.Effect == 2 {
		return 2
	}
	return 1
}

// 1×1 tool card primary metric options and notch/island wing metrics.
const (
	SysMonMetricCPU = "cpu"
	SysMonMetricMem = "mem"
	SysMonMetricNet = "net"

	SysMonWingCPU     = "cpu"
	SysMonWingMem     = "mem"
	SysMonWingNetDown = "netDown"
	SysMonWingNetBoth = "netBoth"
	SysMonWingDisk    = "disk"
	SysMonWingBattery = "batt"
)

// SysMonSettings configures the v1.18.0 system performance monitor.
type SysMonSettings struct {
	PrimaryMetric string `json:"primaryMetric"`
	ShowTopProcs  bool   `json:"showTopProcs"`
	WingsEnabled  bool   `json:"wingsEnabled"`
	WingLeft      string `json:"wingLeft"`
	WingRight     string `json:"wingRight"`
	IntervalSec   int    `json:"intervalSec"`
}

// Normalized returns a copy with valid enum choices and sampling interval.
func (s SysMonSettings) Normalized() SysMonSettings {
	switch s.PrimaryMetric {
	case SysMonMetricCPU, SysMonMetricMem, SysMonMetricNet:
	default:
		s.PrimaryMetric = SysMonMetricCPU
	}
	s.WingLeft = normalizeSysMonWingLeft(s.WingLeft)
	s.WingRight = normalizeSysMonWingRight(s.WingRight)
	if s.IntervalSec != 2 {
		s.IntervalSec = 1
	}
	return s
}

func normalizeSysMonWingLeft(v string) string {
	switch v {
	case SysMonWingCPU, SysMonWingMem, SysMonWingNetDown, SysMonWingDisk, SysMonWingBattery:
		return v
	default:
		return SysMonWingCPU
	}
}

func normalizeSysMonWingRight(v string) string {
	switch v {
	case SysMonWingNetDown, SysMonWingNetBoth, SysMonWingMem, SysMonWingCPU, SysMonWingBattery:
		return v
	default:
		return SysMonWingNetDown
	}
}

// OnboardingSettings is the onboarding object in settings.json: the
// first-launch guide's pending flag and the step it reached. Pending is
// true only after a launch that found no settings.json at all (a fresh
// install wrote it into the defaults); an upgraded install's file simply
// lacks the object, which reads as pending=false, so the guide never
// reappears. Step names the page to resume at after a relaunch (a move to
// /Applications or a permission grant that needs a restart); "" starts at
// the first step.
type OnboardingSettings struct {
	Pending bool   `json:"pending"`
	Step    string `json:"step,omitempty"`
}

// WeeklySettings is the 每周简报's preferences. AppStats is the user's
// consent to sample the frontmost app and the idle clock; without it the
// report still shows AI usage and Rakko completions, and the app section
// asks to be turned on instead of drawing an empty chart.
type WeeklySettings struct {
	AppStats bool `json:"appStats"`
}

// ShortcutSettings are the global keyboard shortcuts. A missing key keeps
// its default (see Default); an explicit empty string turns that shortcut
// off, which is what Delete in the Settings window saves.
type ShortcutSettings struct {
	Toggle     string `json:"toggle"`
	Clipboard  string `json:"clipboard"`
	Capture    string `json:"capture"`
	Screenshot string `json:"screenshot"`
	Tray       string `json:"tray"`
	// PlayPause, Previous and Next drive the system's now-playing app.
	PlayPause string `json:"playPause"`
	Previous  string `json:"previous"`
	Next      string `json:"next"`
	// Tools and Usage open a panel page.
	Tools string `json:"tools"`
	Usage string `json:"usage"`
	// Awake toggles 保持唤醒, Note starts a new 便利贴, Board opens a new 白板,
	// and Pet shows or hides the desktop otter.
	Awake string `json:"awake"`
	Note  string `json:"note"`
	Board string `json:"board"`
	Pet   string `json:"pet"`
	// AppSwitch opens the app switcher wings on the notch; empty by default.
	AppSwitch string `json:"appSwitch"`
}

// The shortcut defaults: the tray toggle, clipboard search and text
// capture ship set; every other shortcut has none.
const (
	DefaultShortcutToggle     = "Ctrl+Alt+Space"
	DefaultShortcutClipboard  = "Ctrl+Alt+V"
	DefaultShortcutCapture    = "Ctrl+Alt+O"
	DefaultShortcutScreenshot = "Ctrl+Alt+A"
	DefaultShortcutTray       = ""
)

// IslandPos is the floating island's place on one display: the shell's
// centre X and its top Y, measured from the display's origin. Storing the
// spot rather than a delta keeps it meaningful when a display's origin
// moves in 显示器 settings.
type IslandPos struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// LiveActivitySettings switches the realtime activities. A missing
// key keeps the default (on), so an older settings.json shows all of them
// after the update.
type LiveActivitySettings struct {
	Charging   bool `json:"charging"`
	Headphones bool `json:"headphones"`
	Downloads  bool `json:"downloads"`
	NowPlaying bool `json:"nowPlaying"`
}

// ToolSwitches stores a feature-group master switch alongside the list of
// detected tools the user individually turned off.
type ToolSwitches struct {
	Enabled bool     `json:"enabled"`
	Off     []string `json:"off,omitempty"`
}

// ToolOff reports whether the user switched one tool off on its own row.
func (s ToolSwitches) ToolOff(id string) bool {
	for _, off := range s.Off {
		if off == id {
			return true
		}
	}
	return false
}

// SetToolOn stores one tool's own switch: on drops the tool from Off, off
// adds it. The slice is rebuilt, never edited in place, so the settings
// value a caller copied earlier keeps its meaning.
func (s *ToolSwitches) SetToolOn(id string, on bool) {
	off := make([]string, 0, len(s.Off)+1)
	for _, v := range s.Off {
		if v != id {
			off = append(off, v)
		}
	}
	if !on {
		off = append(off, id)
	}
	if len(off) == 0 {
		off = nil
	}
	s.Off = off
}

// pruneOff drops repeated IDs and tools that fail keep, so a hand-edited
// settings.json cannot keep a phantom tool switched off forever.
func (s *ToolSwitches) pruneOff(keep func(agentnotify.Tool) bool) {
	off := make([]string, 0, len(s.Off))
	seen := make(map[string]bool, len(s.Off))
	for _, id := range s.Off {
		if seen[id] || !keep(agentnotify.Tool(id)) {
			continue
		}
		seen[id] = true
		off = append(off, id)
	}
	if len(off) == 0 {
		off = nil
	}
	s.Off = off
}

// AgentNotifySettings is the agentNotify object in settings.json. Enabled
// is off for a fresh install: turning it on writes Rakko's hook entries
// into the agents' own configuration files, and turning it off removes them
// again.
//
// Off lists the tools whose own switch the user turned off while the group
// switch stays on. Empty, or a missing key, means every detected tool is on
// — the behaviour settings.json had before the per-tool switches existed.
type AgentNotifySettings struct {
	ToolSwitches
}

func (s *AgentNotifySettings) pruneOff() { s.ToolSwitches.pruneOff(agentnotify.Tool.Valid) }

// ApprovalSettings is the approval object in settings.json. Enabled is off
// for a fresh install. Off lists the tools whose approval row the user
// switched off while the group switch stays on; empty means every detected
// tool is on.
type ApprovalSettings struct {
	ToolSwitches
}

func (s *ApprovalSettings) pruneOff() {
	s.ToolSwitches.pruneOff(func(t agentnotify.Tool) bool { return t.Valid() && t.Approvable() })
}

// LyricsSettings is the lyrics object in settings.json: whether the home
// page's lyrics column is open, which is also the only time it asks
// lrclib.net for synced lyrics. Closed for a fresh install and for a file
// that has no lyrics object; the player's lyrics button opens it.
type LyricsSettings struct {
	Enabled bool `json:"enabled"`
}

// LyricsOn reports whether the lyrics column is open.
func (s Settings) LyricsOn() bool {
	return s.Lyrics != nil && s.Lyrics.Enabled
}

// SetLyrics stores the switch.
func (s *Settings) SetLyrics(on bool) {
	s.Lyrics = &LyricsSettings{Enabled: on}
}

// PetSettings is the pet object in settings.json: 显示海獭 and its size.
// A missing object keeps the default (shown, medium), so an older
// settings.json gets the otter after the update.
type PetSettings struct {
	Shown bool    `json:"shown"`
	Size  PetSize `json:"size"`
}

// PetSize picks how tall the otter stands on the desktop: 72, 96 or 128
// points for the picture.
type PetSize string

const (
	PetSizeSmall  PetSize = "small"
	PetSizeMedium PetSize = "medium"
	PetSizeLarge  PetSize = "large"
)

// Normalized maps an unknown or empty value (an older settings.json, a
// hand edit) to the default, medium.
func (p PetSize) Normalized() PetSize {
	switch p {
	case PetSizeSmall, PetSizeLarge:
		return p
	}
	return PetSizeMedium
}

// ShellStyle picks the closed shelf's outer shape on a screen with a
// camera housing. A screen without one always draws the island, whatever
// this says ("notch" is the default).
type ShellStyle string

const (
	ShellStyleNotch  ShellStyle = "notch"
	ShellStyleIsland ShellStyle = "island"
)

// Normalized maps an unknown or empty value (an older settings.json, a
// hand edit) to the default style.
func (s ShellStyle) Normalized() ShellStyle {
	if s == ShellStyleIsland {
		return ShellStyleIsland
	}
	return ShellStyleNotch
}

// DisplayFollow and DisplayMain are the symbolic values of Settings.Display;
// any other valid value is a decimal stable display id.
const (
	DisplayFollow = ""
	DisplayMain   = "main"
)

// NormalizeDisplay maps a saved display choice to its canonical form: "" for
// follow-mouse, "main" for the primary display, or a positive decimal display
// id. Unknown strings fall back to follow-mouse.
func NormalizeDisplay(v string) string {
	v = strings.TrimSpace(v)
	switch v {
	case DisplayFollow, DisplayMain:
		return v
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return DisplayFollow
	}
	return strconv.FormatInt(id, 10)
}

// SearchMode is the mode the home search bar opens on. It is a default,
// not a memory of the last search: every opening starts here, and Tab
// changes only the search on screen.
type SearchMode string

const (
	SearchModeAll   SearchMode = "all"
	SearchModeApps  SearchMode = "apps"
	SearchModeFiles SearchMode = "files"
)

// Normalized maps an unknown or empty value (an older settings.json, a
// hand edit) to the default, all.
func (m SearchMode) Normalized() SearchMode {
	switch m {
	case SearchModeApps, SearchModeFiles:
		return m
	}
	return SearchModeAll
}

// AIUsageSettings is the aiUsage object in settings.json. Enabled turns
// the AI 用量 page on; QuotaCards picks subscription/balance cards in display
// order (nil falls back to QuotaCodex/QuotaClaude for older files);
// QuotaOrder keeps the service order in settings; QuotaLeft picks the quota display.
type AIUsageSettings struct {
	Enabled     bool      `json:"enabled"`
	QuotaCodex  bool      `json:"quotaCodex"`
	QuotaClaude bool      `json:"quotaClaude"`
	QuotaCards  *[]string `json:"quotaCards,omitempty"`
	QuotaOrder  []string  `json:"quotaOrder,omitempty"`
	// QuotaLeft shows how much of a quota window is left instead of how
	// much is used; the used share is the default, as Magpie shows it.
	QuotaLeft bool `json:"quotaLeft"`
}

// OrderedQuotaTools returns all quota-panel tools in the saved settings order,
// appending any newly added tools at the end.
func (a AIUsageSettings) OrderedQuotaTools() []aiusage.Tool {
	defaults := aiusage.QuotaPanelTools()
	if len(a.QuotaOrder) == 0 {
		return defaults
	}
	valid := make(map[aiusage.Tool]bool, len(defaults))
	for _, t := range defaults {
		valid[t] = true
	}
	seen := make(map[aiusage.Tool]bool, len(defaults))
	out := make([]aiusage.Tool, 0, len(defaults))
	for _, raw := range a.QuotaOrder {
		t := aiusage.Tool(raw)
		if valid[t] && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, t := range defaults {
		if !seen[t] {
			out = append(out, t)
		}
	}
	return out
}

// SelectedQuotaTools returns the enabled quota-card tools in the same order
// as OrderedQuotaTools.
func (a AIUsageSettings) SelectedQuotaTools() []aiusage.Tool {
	if a.QuotaCards == nil {
		var out []aiusage.Tool
		for _, t := range a.OrderedQuotaTools() {
			if (t == aiusage.ToolCodex && a.QuotaCodex) || (t == aiusage.ToolClaude && a.QuotaClaude) {
				out = append(out, t)
			}
		}
		return out
	}
	selected := make(map[aiusage.Tool]bool, len(*a.QuotaCards))
	for _, raw := range *a.QuotaCards {
		t := aiusage.Tool(raw)
		if aiusage.IsQuotaTool(t) {
			selected[t] = true
		}
	}
	var out []aiusage.Tool
	for _, t := range a.OrderedQuotaTools() {
		if selected[t] {
			out = append(out, t)
		}
	}
	return out
}

// QuotaCardEnabled reports whether tool is selected for the panel.
func (a AIUsageSettings) QuotaCardEnabled(tool aiusage.Tool) bool {
	return slices.Contains(a.SelectedQuotaTools(), tool)
}

func (a *AIUsageSettings) materializeQuotaCards() {
	if a.QuotaCards != nil {
		return
	}
	cur := a.SelectedQuotaTools()
	list := make([]string, len(cur))
	for i, t := range cur {
		list[i] = string(t)
	}
	a.QuotaCards = &list
}

func (a *AIUsageSettings) syncLegacyQuotaFlags() {
	a.QuotaCodex = a.QuotaCardEnabled(aiusage.ToolCodex)
	a.QuotaClaude = a.QuotaCardEnabled(aiusage.ToolClaude)
}

// SetQuotaCard enables or disables a quota card in the panel.
// Returns false if tool is not a quota-panel tool.
func (a *AIUsageSettings) SetQuotaCard(tool aiusage.Tool, on bool) bool {
	if !aiusage.IsQuotaTool(tool) {
		return false
	}
	a.materializeQuotaCards()
	cur := a.SelectedQuotaTools()
	if on {
		if slices.Contains(cur, tool) {
			return true
		}
		cur = append(cur, tool)
	} else {
		cur = slices.DeleteFunc(cur, func(t aiusage.Tool) bool { return t == tool })
	}
	selected := make(map[aiusage.Tool]bool, len(cur))
	for _, t := range cur {
		selected[t] = true
	}
	var ordered []string
	for _, t := range a.OrderedQuotaTools() {
		if selected[t] {
			ordered = append(ordered, string(t))
		}
	}
	if ordered == nil {
		ordered = []string{}
	}
	a.QuotaCards = &ordered
	a.syncLegacyQuotaFlags()
	return true
}

// MoveQuotaTool reorders a tool in OrderedQuotaTools from index from to to,
// and keeps QuotaCards in the same order.
func (a *AIUsageSettings) MoveQuotaTool(from, to int) {
	order := a.OrderedQuotaTools()
	if from < 0 || from >= len(order) || to < 0 || to >= len(order) || from == to {
		return
	}
	item := order[from]
	order = slices.Delete(order, from, from+1)
	order = slices.Insert(order, to, item)
	raw := make([]string, len(order))
	for i, t := range order {
		raw[i] = string(t)
	}
	a.QuotaOrder = raw
	if a.QuotaCards != nil {
		cur := a.SelectedQuotaTools()
		list := make([]string, len(cur))
		for i, t := range cur {
			list[i] = string(t)
		}
		a.QuotaCards = &list
	}
}

// defaultClipboardLimit is the clipboard text history cap a fresh
// install uses.
const defaultClipboardLimit = 30

// ClipboardOn reports whether the recorder should run. The switch is a
// pointer so a file written before it existed keeps its old behaviour.
func (s Settings) ClipboardOn() bool { return s.ClipboardEnabled == nil || *s.ClipboardEnabled }

// Default is what a fresh install uses.
func Default() Settings {
	clipboardOn := true
	return Settings{
		ClipboardLimit:   defaultClipboardLimit,
		ClipboardEnabled: &clipboardOn,
		AutoCheckUpdates: true,
		RemoveAfterDrag:  false,
		SnapWindows:      true,
		ShellStyle:       defaultShellStyle,
		LiquidGlass:      LiquidGlassSettings{Effect: 1},
		SearchMode:       SearchModeAll,
		LiveActivities: LiveActivitySettings{
			Charging:   true,
			Headphones: true,
			Downloads:  true,
			NowPlaying: true,
		},
		AIUsage: AIUsageSettings{
			Enabled:     false,
			QuotaCodex:  true,
			QuotaClaude: true,
		},
		AgentNotify: AgentNotifySettings{},
		Approval:    ApprovalSettings{},
		Pet:         PetSettings{Shown: true, Size: PetSizeMedium},
		Weekly:      WeeklySettings{AppStats: false},
		SysMon: SysMonSettings{
			PrimaryMetric: SysMonMetricCPU,
			ShowTopProcs:  true,
			WingsEnabled:  false,
			WingLeft:      SysMonWingCPU,
			WingRight:     SysMonWingNetDown,
			IntervalSec:   1,
		},
		Shortcuts: ShortcutSettings{
			Toggle:     DefaultShortcutToggle,
			Clipboard:  DefaultShortcutClipboard,
			Capture:    DefaultShortcutCapture,
			Screenshot: DefaultShortcutScreenshot,
			Tray:       DefaultShortcutTray,
		},
	}
}

// Save replaces dir/settings.json with s, atomically.
func Save(dir string, s Settings) error {
	if err := write(dir, s); err != nil {
		return fmt.Errorf("settings: saving %s: %w", FileName, err)
	}
	return nil
}

// Load reads dir/settings.json over the defaults.
//
// A missing file is created with the defaults so the user can find and edit
// it. A file that cannot be read or parsed is never rewritten: Load returns
// the defaults together with the error, and the caller decides how to tell
// the user.
func Load(dir string) (Settings, error) {
	s := Default()
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if werr := write(dir, s); werr != nil {
			return s, fmt.Errorf("settings: creating %s: %w", FileName, werr)
		}
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("settings: reading %s: %w", FileName, err)
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if err := json.Unmarshal(data, &s); err != nil {
		return Default(), fmt.Errorf("settings: %s is not valid JSON, using defaults: %w", FileName, err)
	}
	if s.ClipboardLimit < 1 {
		s.ClipboardLimit = defaultClipboardLimit
	}
	s.ShellStyle = s.ShellStyle.Normalized()
	s.Display = NormalizeDisplay(s.Display)
	s.SearchMode = s.SearchMode.Normalized()
	s.Pet.Size = s.Pet.Size.Normalized()
	s.SysMon = s.SysMon.Normalized()
	s.AgentNotify.pruneOff()
	s.Approval.pruneOff()
	s.PinnedApps = normalizePinnedApps(s.PinnedApps)
	return s, nil
}

// PinnedAppsMax is the app switcher's 固定常用 cap: the wings have four seats.
const PinnedAppsMax = 4

// normalizePinnedApps drops blank and repeated bundle ids and applies the
// wing cap, keeping the saved order. nil stays nil: an untouched setting is
// not the same as a saved empty list.
func normalizePinnedApps(apps *[]string) *[]string {
	if apps == nil {
		return nil
	}
	seen := make(map[string]bool, len(*apps))
	out := make([]string, 0, len(*apps))
	for _, id := range *apps {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > PinnedAppsMax {
		out = out[:PinnedAppsMax]
	}
	return &out
}

// LanguageOf reads the language dir/settings.json names, without creating,
// rewriting or otherwise touching the file: the startup path that cannot open
// the data directory still has to say its refusal in the user's language, and
// it must leave the directory as it found it. ok is false when the file is
// missing, unreadable or not JSON, so the caller can try another directory; a
// file that parses reports its language, "" for follow the system.
func LanguageOf(dir string) (language string, ok bool) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return "", false
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	var s struct {
		Language string `json:"language"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return "", false
	}
	return s.Language, true
}

// Exists reports whether dir/settings.json is there, without creating or
// reading it. The first-launch check needs the bare fact, and it must run
// before Load because Load writes the file when it is missing — after Load
// the answer is always yes.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, FileName))
	return err == nil
}

// write saves s atomically: a temporary file in dir renamed over the target,
// so a crash never leaves a half-written settings.json.
func write(dir string, s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.WriteFile(dir, FileName, data, 0o600)
}
