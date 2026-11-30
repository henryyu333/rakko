//go:build darwin

package main

// Tests for 设置 → 剪贴板's master switch: the recorder and its observer
// stop, the page and home search hide, and the global shortcut is handed
// back — then all of it returns on the way on. The history stays put.

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"rakko/internal/settings"
	"rakko/internal/store"
)

// countingClipReader records how often the recorder polls the pasteboard,
// so a paused module can be shown to stop reading it at all.
type countingClipReader struct {
	copyEventReader
	reads atomic.Int64
}

func (b *countingClipReader) changeCount() int64 {
	b.reads.Add(1)
	return b.copyEventReader.changeCount()
}

func clipboardSwitchShelf(t *testing.T) (*shelf, *clipboardModule, *countingClipReader) {
	t.Helper()
	a, _, _ := clipShelf(t)
	a.settings = settings.Default()
	board := &countingClipReader{copyEventReader: copyEventReader{app: "com.example.Source"}}
	m := &clipboardModule{host: a, board: board, count: board.changeCount()}
	a.clip = m
	a.modules = append(a.modules, m)
	return a, m, board
}

func TestClipboardSwitchStopsAndResumesRecorder(t *testing.T) {
	f := installFakeKeys(t)
	_ = f
	a, m, board := clipboardSwitchShelf(t)
	if err := a.store.AddClipText("kept while off", "com.example.Old"); err != nil {
		t.Fatal(err)
	}
	a.tab, a.visible = pageClipboard, true

	a.setClipboardEnabled(false)
	if a.settings.ClipboardOn() {
		t.Fatal("switch stayed on")
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || saved.ClipboardOn() {
		t.Fatalf("off switch did not persist: %+v, %v", saved, err)
	}
	if !m.halted || m.background || m.stopObserve != nil || m.pending != nil || m.bgPending {
		t.Fatalf("paused module still live: halted=%v background=%v observe=%v pending=%v bg=%v",
			m.halted, m.background, m.stopObserve != nil, m.pending != nil, m.bgPending)
	}
	if a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page stayed on the ear")
	}
	if a.currentPage().id() != pageTray || a.tab != pageTray {
		t.Fatalf("current page = %s/%s, want tray", a.currentPage().id(), a.tab)
	}
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "kept while off" }) {
		t.Fatal("switching off dropped the recorded history")
	}

	// Copies made while off are neither read nor recorded.
	before := board.reads.Load()
	board.formats, board.value = []string{"public.utf8-plain-text"}, "during off"
	board.serial++
	now := time.Now()
	m.tick(now)
	a.tickModules(now)
	if got := board.reads.Load(); got != before {
		t.Fatalf("paused module read the pasteboard: %d -> %d", before, got)
	}
	if slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "during off" }) {
		t.Fatal("a copy made while off was recorded")
	}

	a.setClipboardEnabled(true)
	if !a.settings.ClipboardOn() || m.halted {
		t.Fatal("switch on did not resume the recorder")
	}
	saved, err = settings.Load(a.dataDir)
	if err != nil || !saved.ClipboardOn() {
		t.Fatalf("on switch did not persist: %+v, %v", saved, err)
	}
	if slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "during off" }) {
		t.Fatal("resuming backfilled a copy made while off")
	}
	board.formats, board.value = []string{"public.utf8-plain-text"}, "after on"
	board.serial++
	m.tick(now.Add(time.Second))
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == "after on" }) {
		t.Fatal("a copy after switching on was not recorded")
	}
	if !a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page did not return to the ear")
	}
}

func TestClipboardOffAtLaunchCreatesNoModule(t *testing.T) {
	a, _, _ := clipShelf(t)
	off := false
	a.settings.ClipboardEnabled = &off
	a.applyClipboardHistory()
	if a.clip != nil {
		t.Fatal("a recorder module was created with the switch off")
	}
	if a.page(pageClipboard).enabled() {
		t.Fatal("clipboard page enabled with the switch off")
	}
}

func TestClipboardSwitchReleasesAndReclaimsShortcut(t *testing.T) {
	f := installFakeKeys(t)
	a, _, _ := clipboardSwitchShelf(t)
	acc := a.settings.Shortcuts.Clipboard
	a.registerShortcuts()
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q not registered", acc)
	}

	a.setClipboardEnabled(false)
	if f.has(acc) {
		t.Fatalf("clipboard shortcut %q still held while off", acc)
	}
	if got := a.shortcutHeld(shortcutClipboard); got != "" {
		t.Fatalf("held shortcut = %q after release", got)
	}
	if got := a.shortcutAcc(shortcutClipboard); got != acc {
		t.Fatalf("saved shortcut = %q, want %q kept", got, acc)
	}

	a.setClipboardEnabled(true)
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q was not reclaimed", acc)
	}

	// The action itself is a no-op while the switch is off.
	a.setClipboardEnabled(false)
	a.visible, a.focusMode = false, false
	a.openClipboardSearch()
	if a.visible || a.tab == pageClipboard {
		t.Fatal("the clipboard action opened the page while the switch was off")
	}
}

func TestClipboardSwitchHidesHomeSearch(t *testing.T) {
	f := installFakeKeys(t)
	_ = f
	a, _, _ := clipboardSwitchShelf(t)
	if err := a.store.AddClipText("alpha-secret", "com.example.Editor"); err != nil {
		t.Fatal(err)
	}
	a.homeQuery = "alpha-secret"
	hits := a.computeHomeHits()
	if !slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search did not find the clipboard capture while on")
	}
	a.setClipboardEnabled(false)
	hits = a.computeHomeHits()
	if slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search still returned clipboard captures while off")
	}
	a.setClipboardEnabled(true)
	hits = a.computeHomeHits()
	if !slices.ContainsFunc(hits, func(h homeHit) bool { return h.hasItem && h.item.Source == store.SourceClipboard }) {
		t.Fatal("home search did not return clipboard captures after switching on")
	}
}

func TestClipboardOffDisablesTrayLimitAndDefersShortcut(t *testing.T) {
	f := installFakeKeys(t)
	a, _, _ := clipboardSwitchShelf(t)
	a.setClipboardEnabled(false)
	for _, it := range a.clipboardMenu() {
		if !it.Disabled {
			t.Fatalf("clipboard menu item %q stayed enabled while off", it.Label)
		}
	}

	acc := "Ctrl+Alt+K"
	if err := a.applyShortcut(shortcutClipboard, acc); err != nil {
		t.Fatalf("saving the clipboard shortcut while off: %v", err)
	}
	if f.has(acc) {
		t.Fatalf("clipboard shortcut %q was registered while off", acc)
	}
	if got := a.shortcutAcc(shortcutClipboard); got != acc {
		t.Fatalf("saved clipboard shortcut = %q, want %q", got, acc)
	}
	loaded, err := settings.Load(a.dataDir)
	if err != nil || loaded.Shortcuts.Clipboard != acc {
		t.Fatalf("persisted clipboard shortcut = %q, %v; want %q", loaded.Shortcuts.Clipboard, err, acc)
	}

	a.setClipboardEnabled(true)
	if !f.has(acc) {
		t.Fatalf("clipboard shortcut %q was not claimed when switched back on", acc)
	}
	for _, it := range a.clipboardMenu() {
		if it.Disabled {
			t.Fatalf("clipboard menu item %q stayed disabled after switching on", it.Label)
		}
	}
}

func TestClipboardPauseStopsBackgroundPoller(t *testing.T) {
	a, m, board := clipboardSwitchShelf(t)
	a.stop = make(chan struct{})
	m.startBackground()
	deadline := time.Now().Add(time.Second)
	for board.reads.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if board.reads.Load() == 0 {
		t.Fatal("background poller never read the changeCount")
	}
	m.pause()
	if m.background {
		t.Fatal("pause left the background flag set")
	}
	settled := board.reads.Load()
	time.Sleep(3 * clipPollInterval)
	if got := board.reads.Load(); got != settled {
		t.Fatalf("paused poller kept reading: %d -> %d", settled, got)
	}
}

// TestV1192ClipboardEvidenceScreenshots writes the Settings page in both
// switch states and the panel's ear bar with the clipboard tab hidden.
// Set RAKKO_SHOTS to a directory to write them.
func TestV1192ClipboardEvidenceScreenshots(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	outDir := usageEvidenceDir(t, "Rakko-v1192-clip-usage")

	a, view := newSettingsShelf(t)
	view.SetLocale("zh-Hans")
	openSettingsPage(t, view, "剪贴板")
	view.SetScale(2)
	view.Frame()
	view.Frame()
	saveTestPNG(t, outDir, "settings-clipboard-on.png", view)

	off := false
	a.settings.ClipboardEnabled = &off
	view.Advance(350 * time.Millisecond)
	view.Frame()
	view.Frame()
	saveTestPNG(t, outDir, "settings-clipboard-off.png", view)

	pa, pview, _ := clipShelf(t, "示例文本")
	pa.level, pa.visible, pa.tab = 2, true, pageTray
	pview.SetLocale("zh-Hans")
	pview.SetScale(2)
	pview.Frame()
	pview.Frame()
	saveTestPNG(t, outDir, "panel-clipboard-on.png", pview)
	pa.setClipboardEnabled(false)
	pview.Frame()
	pview.Frame()
	if pa.page(pageClipboard).enabled() {
		t.Fatal("clipboard tab stayed enabled in the off screenshot")
	}
	saveTestPNG(t, outDir, "panel-clipboard-off.png", pview)
}
