//go:build darwin

package shell

// Tests for the clipboard tab: filtering, search, pinned-first order, the
// pin and exclude-app menu items, and the ↑/↓/⏎ keyboard flow. They run
// headless through ui.Tester with a temporary store and data dir; copying
// goes to a test recorder instead of the system clipboard.

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"time"

	appclipboard "rakko/internal/app/clipboard"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// recordClip collects copies for assertions; rakko.writer picks it over
// the system clipboard.
type recordClip struct {
	text string
	png  []byte
}

func (r *recordClip) writeText(text string) error { r.text = text; return nil }
func (r *recordClip) writeImage(b []byte) error   { r.png = b; return nil }

// clipRakko returns a rakko showing texts as clipboard captures (newest
// first, matching store order) plus a headless view and the copy recorder.
func clipRakko(t *testing.T, texts ...string) (*rakko, *ui.Tester, *recordClip) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// 倒序加入，使 texts[0] 最终在列表最前（newest first）。
	for i := len(texts) - 1; i >= 0; i-- {
		if err := s.AddClipText(texts[i], "com.example.Source"); err != nil {
			t.Fatal(err)
		}
	}
	rec := &recordClip{}
	a := &rakko{
		store: s, dataDir: dir, visible: true, settings: settings.Default(),
		appNames: map[string]string{}, write: rec,
	}
	return a, newRealTester(a.view, float32(sheetW), float32(panelTestH)), rec
}

func clipTexts(a *rakko) []string {
	var out []string
	for _, it := range a.visibleItems() {
		out = append(out, it.Text)
	}
	return out
}

func TestClipboardTabFiltersToCaptures(t *testing.T) {
	a, view, _ := clipRakko(t, "从剪贴板来的")
	if err := a.store.AddText("拖进来的文字"); err != nil {
		t.Fatal(err)
	}
	a.changed(nil) // the production notification a store write ends with
	view.Frame()
	if !view.HasText("拖进来的文字") {
		t.Fatal("tray tab should show dropped text")
	}
	if view.HasText("从剪贴板来的") {
		t.Fatal("tray tab showed an unpinned clipboard capture")
	}
	a.setTab(pageClipboard)
	view.Frame()
	if view.HasText("拖进来的文字") {
		t.Fatal("clipboard tab showed a non-clipboard item")
	}
	if !view.HasText("从剪贴板来的") {
		t.Fatal("clipboard tab missing a capture")
	}
	if !view.HasText("搜索剪贴板") {
		t.Fatal("clipboard tab has no search field")
	}
}

// 搜索是大小写不敏感的子串匹配：只筛文字项，图片在非空查询下不显示，
// 清空搜索后恢复。
func TestClipboardSearchFiltersBySubstring(t *testing.T) {
	a, view, _ := clipRakko(t, "需要退回的购物清单", "Dentist on Tuesday")
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := a.store.AddClipImage(buf.Bytes(), "com.apple.screenshot"); err != nil {
		t.Fatal(err)
	}
	a.setTab(pageClipboard)
	view.Frame()
	if len(a.visibleItems()) != 3 {
		t.Fatalf("want 3 clipboard rows, got %d", len(a.visibleItems()))
	}
	a.setClipSearch("dentist")
	view.Frame()
	if got := clipTexts(a); !slices.Equal(got, []string{"Dentist on Tuesday"}) {
		t.Fatalf("search by substring+case failed: %v", got)
	}
	if view.HasText("购物清单") {
		t.Fatal("search left a non-matching row")
	}
	a.setClipSearch("清单")
	view.Frame()
	if got := clipTexts(a); !slices.Equal(got, []string{"需要退回的购物清单"}) {
		t.Fatalf("CJK substring search failed: %v", got)
	}
	a.setClipSearch("")
	view.Frame()
	if len(a.visibleItems()) != 3 {
		t.Fatalf("empty search must restore images too, got %v", clipTexts(a))
	}
}

// 搜索把选中项移出可见结果时自动选中第一条命中；仍在结果里的选择保留，
// 清空搜索后选中项保持不动。
func TestClipboardSearchSelectsFirstMatch(t *testing.T) {
	a, view, _ := clipRakko(t, "git rebase main", "Dentist on Tuesday", "git status")
	a.setTab(pageClipboard)
	view.Frame()
	a.setClipSearch("git")
	view.Frame()
	matches := a.clipboardItems()
	if len(matches) != 2 {
		t.Fatalf("git matches = %d, want 2", len(matches))
	}
	if got := a.selection.Anchor(); got != matches[0].ID {
		t.Fatalf("search selected %q, want first match %q", got, matches[0].ID)
	}
	if !a.trayFeature().ItemSelected(matches[0].ID) {
		t.Fatal("auto-selected row is not reported selected")
	}
	// A selection already inside the matches stays put when the query
	// narrows or changes without dropping it.
	second := matches[1].ID
	a.moveClipSelection(1)
	if got := a.selection.Anchor(); got != second {
		t.Fatalf("keyboard move selected %q, want the second match %q", got, second)
	}
	a.setClipSearch("git status")
	view.Frame()
	if got := a.selection.Anchor(); got != second {
		t.Fatalf("search dropped an in-result selection: %q, want %q", got, second)
	}
	// A query that drops the anchor selects its own first match...
	a.setClipSearch("dentist")
	view.Frame()
	if got := a.selection.Anchor(); got != a.clipboardItems()[0].ID || !view.HasText("Dentist on Tuesday") {
		t.Fatalf("dentist search selection = %q", got)
	}
	kept := a.selection.Anchor()
	// ...and clearing the query keeps that selection.
	a.setClipSearch("")
	view.Frame()
	if got := a.selection.Anchor(); got != kept {
		t.Fatalf("clearing search changed selection to %q, want %q", got, kept)
	}
}

// 置顶行排在列表最前，带小图钉；取消置顶后回到原来的位置。
func TestClipboardPinnedFirstAndPinMenu(t *testing.T) {
	a, view, _ := clipRakko(t, "alpha top", "beta mid", "gamma bottom")
	a.setTab(pageClipboard)
	view.Frame()

	// Pin the last item; it must move to the top of the visible list.
	if err := view.RightClick("gamma bottom"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), "置顶") {
		t.Fatalf("no pin item in %v", view.Menu())
	}
	if err := view.ChooseMenuItem("置顶"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if got := clipTexts(a); !slices.Equal(got, []string{"gamma bottom", "alpha top", "beta mid"}) {
		t.Fatalf("pinned item did not come first: %v", got)
	}
	if !view.HasText("已置顶") {
		t.Fatal("pinned row shows no pin mark")
	}

	// Unpin it again from the context menu.
	if err := view.RightClick("gamma bottom"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("取消置顶"); err != nil {
		t.Fatalf("unpin item: %v (%v)", err, view.Menu())
	}
	view.Frame()
	if got := clipTexts(a); !slices.Equal(got, []string{"alpha top", "beta mid", "gamma bottom"}) {
		t.Fatalf("unpinned item did not go back: %v", got)
	}
}

// 托盘页同样把置顶项排最前（同组内保持原顺序），⇧ 范围选择跟着显示顺序走；
// 取消置顶后回到原来的位置。
func TestTrayPinnedFirst(t *testing.T) {
	// 托盘标签排除未置顶的剪贴板文字，所以钉住那条剪贴板文字后它出现
	// 在托盘最前；拖入的两条文字保持其后。
	a, view, _ := clipRakko(t)
	for _, txt := range []string{"alpha top", "beta mid"} {
		if err := a.store.AddText(txt); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.AddClipText("gamma bottom", "com.example.Source"); err != nil {
		t.Fatal(err)
	}
	a.changed(nil)
	view.Frame()
	if a.tab != pageTray {
		t.Fatal("expected the tray tab")
	}
	// Items are newest-first: beta mid, alpha top; the unpinned capture
	// stays off the tray.
	if got := clipTexts(a); !slices.Equal(got, []string{"beta mid", "alpha top"}) {
		t.Fatalf("unpinned clipboard text must stay off the tray: %v", got)
	}
	if err := a.store.SetPinned(a.store.Items[0].ID, true); err != nil {
		t.Fatal(err)
	}
	a.changed(nil)
	view.Frame()
	if got := clipTexts(a); !slices.Equal(got, []string{"gamma bottom", "beta mid", "alpha top"}) {
		t.Fatalf("pinned item did not come first on the tray tab: %v", got)
	}

	// ⇧-选择覆盖显示顺序里的整段：点击第一行再 ⇧ 点第三行 = 全部三行。
	if err := view.Click("gamma bottom"); err != nil {
		t.Fatal(err)
	}
	view.HoldModifiers(ui.Shift)
	err := view.Click("alpha top")
	view.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	if n := a.selection.Count(); n != 3 {
		t.Fatalf("⇧ range over the displayed order selected %d rows, want 3", n)
	}

	a.selection.Clear()
	if err := view.RightClick("gamma bottom"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem("取消置顶"); err != nil {
		t.Fatalf("unpin item: %v (%v)", err, view.Menu())
	}
	view.Frame()
	// 取消置顶后剪贴板文字回到剪贴板标签，托盘又只剩拖入的两条。
	if got := clipTexts(a); !slices.Equal(got, []string{"beta mid", "alpha top"}) {
		t.Fatalf("unpinned capture did not leave the tray tab: %v", got)
	}
}

// 右键剪贴板条目可以把来源应用加入排除列表并写入 settings.json。
func TestExcludeAppMenuWritesSettings(t *testing.T) {
	a, view, _ := clipRakko(t, "from the recorder")
	a.setTab(pageClipboard)
	view.Frame()
	a.appNames["com.example.Source"] = "Recorder" // 模拟已解析的显示名
	if err := view.RightClick("from the recorder"); err != nil {
		t.Fatal(err)
	}
	want := "不再记录来自「Recorder」的内容"
	if !slices.Contains(view.Menu(), want) {
		t.Fatalf("no exclude item in %v", view.Menu())
	}
	if err := view.ChooseMenuItem(want); err != nil {
		t.Fatal(err)
	}
	prefs, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(prefs.ExcludedApps, "com.example.Source") {
		t.Fatalf("settings.json lacks the excluded app: %+v", prefs.ExcludedApps)
	}
	// 菜单不再重复显示同一应用的条目。
	if err := view.RightClick("from the recorder"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(view.Menu(), want) {
		t.Fatalf("exclude item missing on second open: %v", view.Menu())
	}
	view.CloseMenu()
	// 已排除后来源仍显示同样的标签（选择器按位置+标签匹配）；真正跳过
	// 由 clipCapture 负责。
	a.settingsBroken = true
	if err := view.RightClick("from the recorder"); err != nil {
		t.Fatal(err)
	}
	if err := view.ChooseMenuItem(want); err == nil {
		t.Fatal("a broken settings file must disable the exclude item")
	}
	view.CloseMenu()
}

// ↑/↓ 在剪贴板标签移动选中行，⏎ 把它复制到剪贴板并收起托盘。
func TestClipboardKeyboardFlow(t *testing.T) {
	a, view, rec := clipRakko(t, "first clip", "second clip", "third clip")
	a.setTab(pageClipboard)
	a.focusMode = true
	view.Frame()

	if !view.Focused(searchLabel) {
		t.Fatal("search field did not take the keyboard")
	}
	view.Key(0, ui.KeyDown)
	if a.selection.Anchor() != a.visibleItems()[0].ID {
		t.Fatal("↓ did not select the first row")
	}
	view.Key(0, ui.KeyDown)
	if got, want := a.selection.Anchor(), a.visibleItems()[1].ID; got != want {
		t.Fatalf("second ↓ landed on %q, want %q", got, want)
	}
	view.Key(0, ui.KeyUp)
	if got, want := a.selection.Anchor(), a.visibleItems()[0].ID; got != want {
		t.Fatalf("↑ landed on %q, want %q", got, want)
	}
	view.Key(0, ui.KeyEnter)
	if rec.text != "first clip" {
		t.Fatalf("⏎ copied %q, want %q", rec.text, "first clip")
	}
	if a.visible {
		t.Fatal("⏎ did not collapse the rakko")
	}
	view.Advance(time.Second)
	view.Frame()
	if a.tab != pageTray || a.search != "" {
		t.Fatal("⏎ did not settle back to the search bar after the fade")
	}
}

// 搜索框里的 Esc 先清空搜索，再收一次才收起托盘。
func TestEscapeClearsSearchBeforeHiding(t *testing.T) {
	a, view, _ := clipRakko(t, "find me")
	a.setTab(pageClipboard)
	a.focusMode = true
	a.search = "find"
	view.Frame()

	view.Key(0, ui.KeyEscape)
	if !a.visible {
		t.Fatal("Esc hid the rakko while the search still held text")
	}
	if a.search != "" {
		t.Fatal("Esc did not clear the search")
	}
	if !view.Focused(searchLabel) {
		t.Fatal("clearing the search lost the field's focus")
	}
	// The second Esc backs out to the search bar, which takes the keyboard
	// for its own field; the third one closes.
	view.Key(0, ui.KeyEscape)
	if !a.visible || a.currentLevel() != 1 || !a.focusMode {
		t.Fatalf("second Esc: visible=%v level=%d focus=%v, want the search bar", a.visible, a.currentLevel(), a.focusMode)
	}
	view.Key(0, ui.KeyEscape)
	if a.visible {
		t.Fatal("a third Esc did not collapse the rakko")
	}
	// 收起会重置回托盘标签；捕获本身仍在存储里。
	if a.store == nil || len(a.store.Items) != 1 || a.store.Items[0].Text != "find me" {
		t.Fatal("clearing the search dropped the capture from the store")
	}
}

// 切换到剪贴板标签会把不在其中的选择丢掉；⇧ 选择范围跟着可见列表走。
func TestSelectionFollowsTheVisibleList(t *testing.T) {
	a, view, _ := clipRakko(t, "clip a", "clip b")
	if err := a.store.AddText("tray only"); err != nil {
		t.Fatal(err)
	}
	a.changed(nil)
	view.Frame()
	if err := view.Click("tray only"); err != nil {
		t.Fatal(err)
	}
	if a.selection.Count() != 1 {
		t.Fatal("click did not select")
	}
	a.setTab(pageClipboard)
	view.Frame()
	if a.selection.Count() != 0 {
		t.Fatal("the tray selection survived into the clipboard tab")
	}
	// ⇧ on the clipboard tab spans the visible (pinned-first) order.
	if err := view.Click("clip a"); err != nil {
		t.Fatal(err)
	}
	view.HoldModifiers(ui.Shift)
	err := view.Click("clip b")
	view.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	if a.selection.Count() != 2 {
		t.Fatalf("⇧ over the visible list selected %d, want 2", a.selection.Count())
	}
}

// 剪贴板图片经 ⏎ 以 PNG 形式写入剪贴板；没有可回到的应用时只复制并收起。
func TestEnterPastesImageAsPNG(t *testing.T) {
	a, _, _ := clipRakko(t)
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := a.store.AddClipImage(buf.Bytes(), "com.apple.screenshot"); err != nil {
		t.Fatal(err)
	}
	a.setTab(pageClipboard)
	a.selection.Only(a.visibleItems()[0].ID)
	a.pasteClipSelection()
	got := a.write.(*recordClip).png
	if len(got) == 0 {
		t.Fatal("⏎ on an image wrote no PNG")
	}
	if _, err := png.Decode(bytes.NewReader(got)); err != nil {
		t.Fatalf("⏎ on an image did not write a PNG: %v", err)
	}
	if a.visible {
		t.Fatal("the paste flow did not collapse the rakko")
	}
	if !strings.Contains(a.status, "⌘V") {
		t.Fatalf("status %q does not say how to paste without a target app", a.status)
	}
}

// hide() 的键盘模式清理：内容淡出（120 ms）后回到总览并交还焦点标记。
func TestHideLeavesKeyboardMode(t *testing.T) {
	// The keyboard hand-back must never reach the real activation seams
	// from a UI test: settings_window_test.go's stub pattern, and — after
	// the HID case's own ActivateSelf rounds in this binary — a real
	// ActivateApp/DeactivateSelf on a fake pid would crash the run
	// (SIGTRAP inside NSApp hide:).
	var act []int
	oldActive, oldActivate, oldResign := launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.ResignSelf
	launchSeams.AppIsActive = func() bool { return true }
	launchSeams.ActivateApp = func(pid int) bool { act = append(act, pid); return false }
	launchSeams.ResignSelf = func() {}
	t.Cleanup(func() {
		launchSeams.AppIsActive, launchSeams.ActivateApp, launchSeams.ResignSelf = oldActive, oldActivate, oldResign
	})

	a, view, _ := clipRakko(t, "x")
	a.tab, a.search, a.focusMode, a.prevAppPID = pageClipboard, "q", true, 999999
	a.hide(hideExplicit)
	view.Advance(time.Second)
	view.Frame()
	if a.tab != pageTray || a.search != "" || a.focusMode || a.prevAppPID != 0 {
		t.Fatalf("hide left keyboard state: tab=%s search=%q focus=%v", a.tab, a.search, a.focusMode)
	}
}

// 菜单的「保留 N 条」写进设置并立即生效。
func TestClipboardMenuSettings(t *testing.T) {
	a, _, _ := clipRakko(t)
	a.setClipboardLimit(100)
	if a.settings.ClipboardLimit != 100 {
		t.Fatal("limit not saved")
	}
	prefs, err := settings.Load(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if prefs.ClipboardLimit != 100 {
		t.Fatalf("settings.json kept %d, want 100", prefs.ClipboardLimit)
	}
	a.settingsBroken = true
	a.setClipboardLimit(300)
	if a.settings.ClipboardLimit != 100 {
		t.Fatal("a broken settings file must lock the retained count")
	}
}

// 交还焦点只发生在用户明确的收起动作；点外面、拖出成功只忘掉原应用。
func TestShouldRestoreApp(t *testing.T) {
	a := &rakko{focusMode: true}
	if !a.shouldRestoreApp(hideExplicit) {
		t.Fatal("explicit hide in keyboard mode must restore the previous app")
	}
	if a.shouldRestoreApp(hidePassive) {
		t.Fatal("a click outside or drag-out must not steal the user back")
	}
	a.focusMode = false
	if a.shouldRestoreApp(hideExplicit) {
		t.Fatal("a rakko that never took the keyboard restores nothing")
	}
}

// 被动收起也忘掉原应用，且不留下键盘状态。
func TestPassiveHideForgetsPreviousApp(t *testing.T) {
	a, _, _ := clipRakko(t, "x")
	a.focusMode, a.prevAppPID = true, 999999
	a.hide(hidePassive)
	if a.prevAppPID != 0 {
		t.Fatal("passive hide must still forget the remembered app")
	}
}

// 剪贴板页的清空保留置顶项；选中剪到仍在的行，被清掉的缩略图作废。
func TestClearKeepsPinnedItems(t *testing.T) {
	a, view, _ := clipRakko(t, "plain clip", "pinned clip")
	if err := a.store.SetPinned(a.store.Items[1].ID, true); err != nil {
		t.Fatal(err)
	}
	a.changed(nil)
	a.setTab(pageClipboard)
	gone := a.store.Items[0].ID
	a.fileopsFeature().SetThumbnailForTest(gone, &ui.Bitmap{})
	a.selection.Only(gone) // 选中将被清掉的那行
	view.Frame()
	if err := view.Click("清空"); err != nil {
		t.Fatalf("click clear: %v", err)
	}
	view.Frame()
	if len(a.store.Items) != 1 || !a.store.Items[0].Pinned {
		t.Fatalf("clear removed the pinned item: %+v", a.store.Items)
	}
	if a.selection.Count() != 0 {
		t.Fatal("selection kept an item that no longer exists")
	}
	if a.fileopsFeature().ThumbnailForTest(gone) != nil {
		t.Fatal("stale thumbnail survived clear")
	}
	if !view.HasText("pinned clip") || view.HasText("plain clip") {
		t.Fatal("visible list did not refresh after clear")
	}
}

// 写不进剪贴板时面板不收起，让用户看到失败提示。
func TestPasteWriteFailureKeepsRakkoOpen(t *testing.T) {
	a, view, _ := clipRakko(t, "won't paste")
	a.write = failClip{}
	a.tab = pageClipboard
	a.focusMode = true
	a.selection.Only(a.store.Items[0].ID)
	view.Frame()
	a.pasteClipSelection()
	if !a.visible {
		t.Fatal("rakko hid although the copy failed")
	}
	if !strings.Contains(a.status, "录音笔") && a.status == "" {
		t.Fatal("failed copy reported nothing")
	}
}

type failClip struct{}

func (failClip) writeText(string) error  { return errors.New("pasteboard full") }
func (failClip) writeImage([]byte) error { return errors.New("pasteboard full") }

type copyEventReader struct {
	serial  int64
	formats []string
	app     string
	value   string
	png     []byte
}

func (b *copyEventReader) ChangeCount() int64 { return b.serial }
func (b *copyEventReader) SourceApp() string  { return b.app }
func (b *copyEventReader) Types() []string    { return b.formats }
func (b *copyEventReader) Text() string       { return b.value }
func (b *copyEventReader) Image() []byte      { return b.png }

func TestLegacyDisabledClipboardStillRecordsAndDropsOldKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settings.FileName)
	if err := os.WriteFile(path, []byte(`{"clipboardHistory":false,"clipboardLimit":100,"excludedApps":["com.example.Blocked"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prefs, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &rakko{store: mustStore(t), dataDir: dir, settings: prefs}
	board := &copyEventReader{app: "com.example.Source"}
	oldSeams := launchSeams.ClipboardSeams
	launchSeams.ClipboardSeams = func() appclipboard.Seams { return appclipboard.Seams{Reader: board} }
	t.Cleanup(func() { launchSeams.ClipboardSeams = oldSeams })
	a.applyClipboardHistory()
	if a.clip == nil {
		t.Fatal("the legacy false setting prevented clipboard recording from starting")
	}
	copyNow := func() {
		board.serial++
		a.clip.Tick(time.Now())
	}
	board.formats, board.value = []string{"public.utf8-plain-text"}, "Captured despite the legacy false setting"
	copyNow()
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Text == board.value && it.SourceApp == board.app }) {
		t.Fatal("a new text copy was not recorded")
	}
	board.formats, board.png = []string{"public.png"}, testPNGBytes(t)
	copyNow()
	if !slices.ContainsFunc(a.store.Items, func(it store.Item) bool { return it.Kind == store.KindImage && it.SourceApp == board.app }) {
		t.Fatal("a new clipboard image was not recorded")
	}
	board.formats, board.value = []string{"org.nspasteboard.ConcealedType", "public.utf8-plain-text"}, "private fixture"
	copyNow()
	board.formats, board.app = []string{"public.utf8-plain-text"}, "com.example.Blocked"
	copyNow()
	if len(a.store.Items) != 2 {
		t.Fatal("private or excluded-app copies were recorded")
	}
	if err := settings.Save(dir, a.settings); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]json.RawMessage
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if _, exists := saved["clipboardHistory"]; exists {
		t.Fatal("saving settings retained the obsolete clipboardHistory key")
	}
	again, err := settings.Load(dir)
	if err != nil || again.ClipboardLimit != 100 || !slices.Equal(again.ExcludedApps, []string{"com.example.Blocked"}) {
		t.Fatalf("saving dropped retained clipboard preferences: %+v, %v", again, err)
	}
}
