package shell

// The transfer a row's drag-out carries: text as text, a picture as its
// readable-named copy plus PNG data, and files as file URLs. The drag
// session belongs to the shell; the tray feature asks for the data.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"

	appfileops "rakko/internal/app/fileops"
	"rakko/internal/l10n"
	"rakko/internal/store"
)

// DragData is the transfer for dragging items out of the panel.
func (a *rakko) DragData(items []store.Item) transfer.Data {
	// Sweep the scratch folder once per drag, before any readable name is
	// minted for this session: cleaning inside dragData would let a later
	// item delete the URL just offered to a sibling item, or a receiver
	// read a link a previous drag left fresh.
	if a.dataDir != "" {
		cleanStaleDragOuts(filepath.Join(a.dataDir, dragOutDir), time.Now().Add(-dragOutLife))
	}
	if len(items) == 1 {
		return a.dragData(items[0])
	}
	var all []transfer.Item
	for _, it := range items {
		all = append(all, a.dragData(it).Items()...)
	}
	if len(all) == 0 {
		a.report(errors.New(a.appLoc().ItemUnreadable()))
		return transfer.Data{}
	}
	return transfer.New(all...)
}

func (a *rakko) dragData(item store.Item) transfer.Data {
	if item.Kind == store.KindText {
		return transfer.TextData(item.Text)
	}
	if _, err := os.Stat(item.Path); err != nil {
		a.store.Refresh()
		a.report(errors.New(a.appLoc().StatusFileGone(err.Error())))
		return transfer.Data{}
	}
	path := item.Path
	if item.Kind == store.KindImage {
		// 托管截图以内容哈希命名（<sha>.png）；拖出时用托盘里显示的可读
		// 名字，原文件保持不变。
		path = a.dragOutPath(item)
	}
	files, err := transfer.FileData(path)
	if err != nil {
		a.report(err)
		return transfer.Data{}
	}
	if item.Kind != store.KindImage {
		return files
	}
	// 一个对象的原生文件 URL 和 PNG 双表示：Finder 接受文件，编辑器接受图片。
	png, err := os.ReadFile(item.Path)
	if err != nil {
		a.report(err)
		return transfer.Data{}
	}
	itemReps := files.Items()[0]
	var reps []transfer.Representation
	for _, format := range itemReps.Formats() {
		b, err := itemReps.Read(format)
		if err != nil {
			a.report(err)
			return transfer.Data{}
		}
		reps = append(reps, transfer.Bytes(format, b))
	}
	reps = append(reps, transfer.Bytes(transfer.PNG, png))
	return transfer.New(transfer.NewItem(reps...))
}

// dragOutDir is the scratch folder under the data directory that holds
// readable-name links for dragged-out pictures.
const dragOutDir = "drag-out"

// dragOutLife is how long a drag-out link stays before the next drag
// clears it: long past any receiver's read, short enough not to pile up.
const dragOutLife = time.Hour

// dragOutName is the file name a dragged-out picture is offered under: the
// name the tray shows, with the screenshot time's colons written as dots,
// the way macOS names screenshots (「截图 10-19 20.07.41.png」).
func dragOutName(item store.Item) string {
	name := strings.ReplaceAll(l10n.ItemTitle(item), ":", ".")
	if !strings.HasSuffix(strings.ToLower(name), ".png") {
		name += ".png"
	}
	return name
}

// dragOutPath materialises a readable file name for item in
// <dataDir>/drag-out: a copy with its own inode and mtime — never a hard
// link, which shares the managed file's mtime and would make every link
// older than dragOutLife look stale at once, and a Chtimes fix-up would
// bump the managed original. Files older than dragOutLife are cleared
// once per drag by DragData. Every failure falls back to the managed
// path — a drag must still work.
func (a *rakko) dragOutPath(item store.Item) string {
	if a.dataDir == "" {
		return item.Path
	}
	dir := filepath.Join(a.dataDir, dragOutDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return item.Path
	}
	name := dragOutName(item)
	candidate := filepath.Join(dir, name)
	// Dragging the same picture again reuses its copy instead of piling
	// up " 2" names. Content identity, not inode identity — the copy is a
	// separate file from the managed original.
	if sameBytes(candidate, item.Path) {
		return candidate
	}
	dst := appfileops.UniquePath(dir, strings.TrimSuffix(name, ".png"), "png", map[string]bool{})
	if err := copyFile(item.Path, dst); err != nil {
		return item.Path
	}
	return dst
}

// sameBytes reports whether both paths hold the same bytes: the scratch
// copy of the same screenshot, but never a different one.
func sameBytes(a, b string) bool {
	ab, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	bb, err := os.ReadFile(b)
	return err == nil && bytes.Equal(ab, bb)
}

// cleanStaleDragOuts removes drag-out files last modified before the
// cutoff; anything newer may belong to a drag still in flight.
func cleanStaleDragOuts(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(before) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// copyFile copies src to a new dst with its own inode and a fresh mtime,
// which is exactly what keeps the drag-out cleanup from treating the
// readable name as old. A partial copy is removed so a later drag never
// offers a truncated file.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}
