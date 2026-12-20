//go:build darwin

package fileops

// The 重新命名 window's session, view, plan, apply and undo on real files in
// temporary directories. The shell's menu, panel pill and key ownership are
// tested in internal/app/shell; everything the feature itself decides lives here.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/store"
)

func startRename(f *Feature, items []store.Item) *renameUI {
	if f.rn == nil {
		f.rn = &renameUI{f: f, host: f.host, seams: f.seams}
	}
	r := f.rn
	r.items = items
	r.mode, r.find, r.replace = int(ModeReplace), "", ""
	r.addText, r.addSeg = "", 1
	r.fmtName, r.fmtStartText, r.digitsSeg, r.posSeg = "", "1", 0, 1
	r.done, r.undoUntil, r.err, r.booted = nil, time.Time{}, "", false
	r.win = &mygo.Window{}
	return r
}

func renameFixture(t *testing.T, names ...string) (*pipeHost, *Feature, *renameUI, *ui.Tester, string) {
	t.Helper()
	h := newPipeHost(t)
	h.dataDir = h.store.Root
	dir := t.TempDir()
	for i := len(names) - 1; i >= 0; i-- {
		p := filepath.Join(dir, names[i])
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := h.store.AddFiles([]string{p}); err != nil {
			t.Fatal(err)
		}
	}
	f := NewWithSeams(h, pipeSeams(t))
	r := startRename(f, slices.Clone(h.store.Items))
	view := ui.NewTester(r.view, RenameWidth, RenameHeight)
	return h, f, r, view, dir
}

// Only plain on-disk files qualify: screenshots, clipboard images, text
// and converted outputs are Rakko-managed.
func TestRenameableExcludesManagedItems(t *testing.T) {
	h, f, _, _, dir := renameFixture(t, "keep.txt")
	if !f.Renameable(h.store.Items[0]) {
		t.Fatal("a real file must be renameable")
	}
	shot := store.Item{Kind: store.KindImage, Path: filepath.Join(h.dataDir, "images", "x.png")}
	if f.Renameable(shot) {
		t.Fatal("a managed screenshot must not be renameable")
	}
	if f.Renameable(store.Item{Kind: store.KindText, Text: "hi"}) {
		t.Fatal("text must not be renameable")
	}
	conv := store.Item{Kind: store.KindFile, Path: filepath.Join(h.dataDir, "converted", "x.jpg"), Converted: true}
	if f.Renameable(conv) {
		t.Fatal("a converted output must not be renameable")
	}
	inside := store.Item{Kind: store.KindFile, Path: filepath.Join(h.dataDir, "state.json")}
	if f.Renameable(inside) {
		t.Fatal("a file inside the data directory must not be renameable")
	}
	if f.Renameable(store.Item{Kind: store.KindFile, Path: filepath.Join(h.dataDir, "a.txt"), Missing: true}) {
		t.Fatal("a missing file must not be renameable")
	}
	_ = dir
}

// The preview updates live from the inputs and the same controls apply
// the batch: replace text, then the tray paths follow the disk.
func TestRenameViewReplaceApplies(t *testing.T) {
	h, _, r, view, dir := renameFixture(t, "IMG 1.jpg", "IMG 2.jpg")
	view.Frame()
	if !view.HasText("IMG 1.jpg") || !view.HasText("IMG 2.jpg") {
		t.Fatalf("preview lacks the old names: %v", view.Texts())
	}
	if !view.HasText("名字没有变化") {
		t.Fatalf("an empty find must report no change: %v", view.Texts())
	}
	if err := view.Click("要替换的文字"); err != nil {
		t.Fatal(err)
	}
	view.Type("IMG")
	view.Frame()
	if err := view.Click("替换后的文字"); err != nil {
		t.Fatal(err)
	}
	view.Type("照片")
	view.Frame()
	if !view.HasText("照片 1.jpg") {
		t.Fatalf("live preview did not update: %v", view.Texts())
	}
	if err := view.Click("应用改名"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"照片 1.jpg", "照片 2.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("disk lacks %s: %v", n, err)
		}
	}
	got := []string{h.store.Items[1].Path, h.store.Items[0].Path}
	want := []string{filepath.Join(dir, "照片 2.jpg"), filepath.Join(dir, "照片 1.jpg")}
	if !slices.Equal(got, want) {
		t.Fatalf("tray paths = %v, want %v", got, want)
	}
	view.Frame()
	if !view.HasText("已重新命名 2 项") || !view.HasText("撤销") {
		t.Fatalf("done view missing: %v", view.Texts())
	}
	if err := view.Click("撤销这次改名"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"IMG 1.jpg", "IMG 2.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("undo lost %s: %v", n, err)
		}
	}
	if data, _ := os.ReadFile(h.store.Items[0].Path); string(data) != "x" || !strings.HasSuffix(h.store.Items[0].Path, "IMG 1.jpg") {
		t.Fatalf("undo did not restore the tray path: %q", h.store.Items[0].Path)
	}
	_ = r
}

// Mode 添加文字 adds on the chosen side; 名称加序号 numbers with the
// requested start and padding. Extensions never enter the name math.
func TestRenameViewAddAndFormat(t *testing.T) {
	_, _, r, view, dir := renameFixture(t, "a.txt", "b.txt")
	view.Frame()
	if err := view.Click("添加文字"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("要添加的文字"); err != nil {
		t.Fatal(err)
	}
	view.Type("新-")
	r.addSeg = 0 // 名称前
	r.refresh()
	view.Frame()
	if !view.HasText("新-a.txt") {
		t.Fatalf("add-before preview: %v", view.Texts())
	}
	r.addSeg = 1 // 名称后
	r.refresh()
	view.Frame()
	if !view.HasText("a新-.txt") {
		t.Fatalf("add-after preview: %v", view.Texts())
	}
	if err := view.Click("名称加序号"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("自定名称（可留空）"); err != nil {
		t.Fatal(err)
	}
	view.Type("旅行")
	if err := view.Click("1"); err != nil { // the start input's placeholder
		t.Fatal(err)
	}
	view.Command("selectAll")
	view.Type("7")
	if err := view.Click("2"); err != nil { // two digits
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("旅行 07.txt") || !view.HasText("旅行 08.txt") {
		t.Fatalf("format preview: %v", view.Texts())
	}
	if err := view.Click("应用改名"); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(dir)
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	for _, n := range []string{"旅行 07.txt", "旅行 08.txt"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Fatalf("disk lacks %s: %v (have %v, err=%q)", n, err, got, r.err)
		}
	}
}

// A conflict shows its reason in the preview, 改名 stays disabled and
// nothing on disk moves.
func TestRenameViewConflictBlocksApply(t *testing.T) {
	_, _, r, view, dir := renameFixture(t, "a.txt")
	view.Frame()
	if err := os.WriteFile(filepath.Join(dir, "taken.txt"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.find, r.replace = "a", "taken"
	r.refresh()
	view.Frame()
	if !view.HasText("已存在同名文件") || !view.HasText("有 1 项冲突") {
		t.Fatalf("conflict row missing: %v", view.Texts())
	}
	if err := view.Click("应用改名"); err == nil {
		if r.done != nil {
			t.Fatal("apply must be disabled while a row conflicts")
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "x" {
		t.Fatal("a blocked apply moved a file")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "taken.txt")); string(data) != "y" {
		t.Fatal("a blocked apply touched the occupied target")
	}
	r.replace = "renamed"
	r.refresh()
	view.Frame()
	if r.blocked(r.plan()) {
		t.Fatal("resolved conflict must re-enable apply")
	}
}

// Undo refuses to overwrite a name taken since the rename, and says so.
func TestRenameUndoOccupied(t *testing.T) {
	_, _, r, view, dir := renameFixture(t, "a.txt")
	r.find, r.replace = "a", "b"
	view.Frame()
	r.apply()
	if r.done == nil {
		t.Fatalf("apply failed: %s", r.err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	r.undo()
	if r.done == nil {
		t.Fatal("a failed undo must keep the batch undoable")
	}
	if !strings.Contains(r.err, "已被别的文件占用") || !strings.Contains(r.err, "a.txt") {
		t.Fatalf("undo error = %q", r.err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "new" {
		t.Fatal("undo overwrote the newer file")
	}
}

// Cancel and Enter are the window's keys; the view registers them on the
// window's shortcut scope (proven through the headless shortcuts).
func TestRenameTitleAndFrame(t *testing.T) {
	if got := RenameTitle(1); got != "重新命名" {
		t.Fatalf("single title = %q", got)
	}
	if got := RenameTitle(3); got != "重新命名 3 项" {
		t.Fatalf("plural title = %q", got)
	}
	work := mygo.Rectangle{Width: 1440, Height: 900}
	f := geometry.Center(RenameWidth, RenameHeight, work)
	if f.Width != RenameWidth || f.Height != RenameHeight ||
		f.X != (1440-RenameWidth)/2 || f.Y != (900-RenameHeight)/2 {
		t.Fatalf("frame = %+v", f)
	}
	small := geometry.Center(RenameWidth, RenameHeight, mygo.Rectangle{Width: 300, Height: 200})
	if small.X != 0 || small.Y != 0 {
		t.Fatalf("small frame = %+v", small)
	}
}

// Renaming a folder carries the tray paths of items inside it, so a later
// refresh never flags them missing; undo puts both back, and the cached
// thumbnails are dropped so they decode at the new path.
func TestRenameNestedItemsFollowFolder(t *testing.T) {
	h := newPipeHost(t)
	h.dataDir = h.store.Root
	root := t.TempDir()
	folder := filepath.Join(root, "资料 夹")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(folder, "里面.txt")
	if err := os.WriteFile(inner, []byte("in"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.store.AddFiles([]string{inner, folder}); err != nil {
		t.Fatal(err)
	}
	f := NewWithSeams(h, pipeSeams(t))
	var folderItem, innerItem store.Item
	for _, it := range h.store.Items {
		if filepath.Base(it.Path) == "资料 夹" {
			folderItem = it
		} else {
			innerItem = it
		}
	}
	r := startRename(f, []store.Item{folderItem})
	view := ui.NewTester(r.view, RenameWidth, RenameHeight)
	r.find, r.replace = "资料", "资料A"
	view.Frame()
	f.thumbnails[innerItem.ID] = &ui.Bitmap{}
	r.apply()
	if r.done == nil {
		t.Fatalf("apply failed: %s", r.err)
	}
	folderNew := filepath.Join(root, "资料A 夹")
	innerNew := filepath.Join(folderNew, "里面.txt")
	if _, err := os.Stat(innerNew); err != nil {
		t.Fatalf("nested file did not follow the folder: %v", err)
	}
	var gotFolder, gotInner string
	for _, it := range h.store.Items {
		switch it.ID {
		case folderItem.ID:
			gotFolder = it.Path
		case innerItem.ID:
			gotInner = it.Path
		}
	}
	if gotFolder != folderNew || gotInner != innerNew {
		t.Fatalf("tray paths = %q, %q; want %q, %q", gotFolder, gotInner, folderNew, innerNew)
	}
	if f.thumbnails[innerItem.ID] != nil {
		t.Fatal("the nested item's cached thumbnail must be dropped")
	}
	r.undo()
	if _, err := os.Stat(inner); err != nil {
		t.Fatalf("undo did not restore the nested file: %v", err)
	}
	for _, it := range h.store.Items {
		if it.ID == innerItem.ID && it.Path != inner {
			t.Fatalf("undo left the nested tray path at %q", it.Path)
		}
	}
}

// Enter goes through apply, which refuses exactly what the button
// refuses: an unparsable 起始号 must not start a batch.
func TestRenameApplyGuardBadStart(t *testing.T) {
	_, _, r, view, dir := renameFixture(t, "a.txt")
	r.mode, r.fmtStartText = int(ModeFormat), "abc"
	r.refresh()
	view.Frame()
	if !view.HasText("起始号需要是数字") {
		t.Fatalf("bad start must show a hint: %v", view.Texts())
	}
	r.apply()
	if r.done != nil {
		t.Fatal("apply must refuse an unparsable start")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatalf("a refused apply moved a file: %v", err)
	}
}

// The completion pill keeps 撤销 after the window closes and still undoes
// the batch.
func TestRenameUndoPillOutlivesWindow(t *testing.T) {
	h, _, r, _, dir := renameFixture(t, "a.txt")
	r.find, r.replace = "a", "b"
	r.apply()
	if r.done == nil {
		t.Fatalf("apply failed: %s", r.err)
	}
	r.onClose()
	if r.win != nil {
		t.Fatal("closing must drop the window pointer")
	}
	if r.undoUntil.Before(time.Now().Add(9 * time.Second)) {
		t.Fatalf("closing must restart the pill's clock: %v", r.undoUntil)
	}
	panel := ui.NewTester(func() { r.f.RenameUndoPill() }, 440, 250)
	panel.Frame()
	if !panel.HasText("已重新命名 1 项") || !panel.HasText("撤销重新命名") {
		t.Fatalf("panel lacks the undo pill: %v", panel.Texts())
	}
	if err := panel.Click("撤销重新命名"); err != nil {
		t.Fatal(err)
	}
	panel.Frame()
	if r.done != nil {
		t.Fatal("undo must consume the batch")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatalf("undo did not restore the file: %v", err)
	}
	if panel.HasText("撤销重新命名") {
		t.Fatal("the pill must go once it was used")
	}
	_ = h
}

// The pill retires itself after renameUndoLife.
func TestRenameUndoPillExpires(t *testing.T) {
	h := newPipeHost(t)
	f := NewWithSeams(h, pipeSeams(t))
	f.rn = &renameUI{f: f, host: h, seams: f.seams,
		done: &renameDone{ops: []renameOp{{src: "x", dst: "y"}}}, undoUntil: time.Now().Add(-time.Second)}
	f.Tick(time.Now())
	if !f.rn.undoUntil.IsZero() {
		t.Fatalf("expired pill deadline = %v, want zero", f.rn.undoUntil)
	}
}

// Re-opening an existing window must not forget the app the keyboard goes
// back to on close.
func TestOpenRenameKeepsRememberedApp(t *testing.T) {
	h, f, r, _, _ := renameFixture(t, "a.txt")
	r.seams.Show = func(*mygo.Window) {}
	r.seams.Focus = func(*mygo.Window) {}
	r.seams.Activate = func() {}
	r.prevPID = 4242
	f.OpenRename(h.store.Items)
	if r.prevPID != 4242 {
		t.Fatalf("re-opening lost the remembered app: %d", r.prevPID)
	}
	if h.hidden != 1 {
		t.Fatalf("panel hide calls = %d", h.hidden)
	}
}

// The data directory check looks at the path as given, not only at its
// symlink-resolved spelling.
func TestRenameableDataDirSpellings(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(t.TempDir(), "data-link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	h := newPipeHost(t)
	h.dataDir = root
	f := NewWithSeams(h, pipeSeams(t))
	cases := []struct {
		name string
		p    string
		want bool
	}{
		{"direct", filepath.Join(root, "state.json"), false},
		{"unresolved dot-dot", filepath.Join(root, "sub", "..", "state.json"), false},
		{"through symlink", filepath.Join(link, "images", "x.png"), false},
		{"outside", filepath.Join(outside, "keep.txt"), true},
	}
	for _, c := range cases {
		it := store.Item{Kind: store.KindFile, Path: c.p}
		if got := f.Renameable(it); got != c.want {
			t.Fatalf("%s: renameable(%q) = %v, want %v", c.name, c.p, got, c.want)
		}
	}
}

// 撤销 from the pill can fail after the window closed (an original name
// was taken since). The failure reaches the host's error surface, and the
// file holding the name stays untouched.
func TestRenameUndoPillReportsTakenName(t *testing.T) {
	h, _, r, _, dir := renameFixture(t, "a.txt")
	r.find, r.replace = "a", "b"
	r.apply()
	if r.done == nil {
		t.Fatalf("apply failed: %s", r.err)
	}
	r.onClose()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.undo()
	if len(h.toastKinds) == 0 || h.toastKinds[len(h.toastKinds)-1] != "error" {
		t.Fatalf("toast kinds = %v, want an error", h.toastKinds)
	}
	last := h.toasts[len(h.toasts)-1]
	if !strings.Contains(last, "已被别的文件占用") || !strings.Contains(last, "a.txt") {
		t.Fatalf("toast = %q, want the taken name", last)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "new" {
		t.Fatal("the failed undo overwrote the file that holds the original name")
	}
	if r.done == nil {
		t.Fatal("a failed undo must keep the batch undoable")
	}
}

// 撤销 from the panel pill can fail after the window closed even when the
// names are back: the tray could not record them. The panel's error pill
// must say so instead of leaving the 撤销 capsule silently behind.
func TestRenameUndoPillReportsSaveFailure(t *testing.T) {
	h, _, r, _, dir := renameFixture(t, "a.txt")
	r.find, r.replace = "a", "b"
	r.apply()
	if r.done == nil {
		t.Fatalf("apply failed: %s", r.err)
	}
	r.onClose() // the pill is the only surface left
	if err := os.Chmod(h.dataDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(h.dataDir, 0o700) })
	r.undo()
	if len(h.toastKinds) == 0 || h.toastKinds[len(h.toastKinds)-1] != "error" {
		t.Fatalf("toast kinds = %v, want an error", h.toastKinds)
	}
	last := h.toasts[len(h.toasts)-1]
	if !strings.Contains(last, "无法保存托盘记录") {
		t.Fatalf("toast = %q, want the tray save failure", last)
	}
	if r.err == "" {
		t.Fatal("the inline error stayed empty")
	}
	if r.done == nil {
		t.Fatal("a failed save must keep the batch undoable")
	}
	// The rollback renames forward again so disk and tray agree on b.txt.
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatalf("disk and tray disagree after the failed save: %v", err)
	}
}
