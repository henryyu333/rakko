package tray

// The item menu is the right-click menu of a tray tile or a clipboard row.
// Its items depend only on the targets, so the menu is built the same way
// when it opens and when an item is chosen.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/l10n"
	"rakko/internal/store"
)

// ItemMenu builds the row's right-click menu.
func (f *Feature) ItemMenu(m *ui.Menu, item store.Item) {
	l := f.host.Loc()
	items := f.targets(item)
	paths, texts := Usable(items)
	files := len(paths) > 0
	// 复制图片只支持单张：截图/剪贴板图片或磁盘上的图片文件。
	image := len(items) == 1 && filekind.Convertible(items[0])
	m.Item(l.ItemOpen()).Disabled(!files).OnClick(func() {
		f.host.OpenPaths(paths)
	})
	m.Item(l10n.OSText(l.ItemShowInFinder(), l.ItemShowInFinderWin())).Disabled(!files).OnClick(func() {
		f.host.ShowInFinder(paths)
	})
	m.Item(l10n.OSText(l.ItemQuickLook(), l.ItemQuickLookWin())).Disabled(!files).OnClick(func() {
		f.host.Preview(paths)
	})
	if AirDrop {
		m.Item(l.ItemAirDrop()).Disabled(!files && len(texts) == 0).OnClick(func() {
			if err := f.host.Share(paths, texts); err != nil {
				f.host.Report(err)
			}
		})
	}
	f.host.FileMenu(m, items)
	// 批量改名：全部目标都还存在于磁盘上的真实文件/文件夹时可用
	//（Rakko 自己管的截图、剪贴板图片、文字项和转换产物不可改名）。
	allRenameable := len(items) > 0
	for _, it := range items {
		if !f.host.Renameable(it) {
			allRenameable = false
			break
		}
	}
	renameLabel := l.ItemRename()
	if len(items) > 1 {
		renameLabel = l.ItemRenameMany(len(items))
	}
	m.Item(renameLabel).Disabled(!allRenameable).OnClick(func() {
		f.host.OpenRename(items)
	})
	m.Separator()
	copyLabel := l.ItemCopyText()
	if files {
		copyLabel = l.ItemCopyPath()
	}
	m.Item(copyLabel).Disabled(!files && len(texts) == 0).OnClick(func() {
		lines := texts
		if files {
			lines = paths
		}
		f.host.CopyText(strings.Join(lines, "\n"))
	})
	// 图片多一种复制方式：把图片数据放进剪贴板，而不是路径。
	m.Item(l.ItemCopyImage()).Disabled(!image).OnClick(func() {
		f.host.CopyItem(items[0])
	})
	// 单张图片（截图或图片文件）：复用已识别的结果或当场识别。
	if image {
		m.Item(l.ItemRecognizeText()).Disabled(f.host.CaptureTextBusy(items[0])).OnClick(func() {
			f.host.CopyRecognizedText(items[0])
		})
	}
	// 置顶：作用于右键的行（或多选的全部）；全部已置顶时改为取消置顶。
	pinned := len(items) > 0
	for _, it := range items {
		if !it.Pinned {
			pinned = false
			break
		}
	}
	pinLabel := l.ItemPin()
	if pinned {
		pinLabel = l.ItemUnpin()
	}
	m.Item(pinLabel).OnClick(func() {
		f.host.SetPinned(items, !pinned)
	})
	// 剪贴板来源：一键把这个应用加入不再记录列表。Rakko 自己识别出的
	// 文字没有可排除的应用（store.SourceOCR 不是 bundle id）。
	if item.Source == store.SourceClipboard && item.SourceApp != "" && item.SourceApp != store.SourceOCR && item.SourceApp != store.SourceShot {
		m.Item(l.ItemExcludeApp(f.host.AppName(item.SourceApp))).Disabled(f.host.SettingsBroken()).OnClick(func() {
			f.host.ExcludeClipboardApp(item.SourceApp)
		})
	}
	m.Separator()
	removeLabel := l.ItemRemove()
	if len(items) > 1 {
		removeLabel = l.ItemRemoveMany(len(items))
	}
	m.Item(removeLabel).OnClick(func() {
		f.host.Remove(items)
	})
}

// targets is what an action on item applies to: the whole selection when
// item is part of a multi-item selection, otherwise item alone, which then
// becomes the selection, as in Finder. While a native menu is still open
// (notably on Windows, whose modal loop keeps repainting the owner behind
// the menu), items keep drawing the pre-menu selection so the accent ring
// appears only after the menu closes, matching macOS.
func (f *Feature) targets(item store.Item) []store.Item {
	sel := f.host.Selection()
	if sel.Has(item.ID) && sel.Count() > 1 {
		return sel.Chosen(f.host.VisibleItems())
	}
	if !f.menuHoldSet {
		f.HoldSelection(sel.IDs())
	}
	sel.Only(item.ID)
	f.bumpTraySelection()
	return []store.Item{item}
}

// Usable splits items into the paths of files and images that still exist
// and the texts; moved files are left out.
func Usable(items []store.Item) (paths, texts []string) {
	for _, it := range items {
		switch {
		case it.Kind == store.KindText:
			texts = append(texts, it.Text)
		case !it.Missing:
			paths = append(paths, it.Path)
		}
	}
	return paths, texts
}
