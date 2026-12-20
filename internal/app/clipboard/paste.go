package clipboard

// 剪贴板页的粘贴：⏎ 与 ⌘1..⌘9 都是「写剪贴板 → 收起面板 → 把键盘交还给
// 打开面板前的应用 → 确认它确实在前台 → 向它发 ⌘V」同一条路径（Issue #4）。
//
// 粘贴失败绝不伪装成成功：写剪贴板失败时面板不收起；没有目标应用、缺少辅助
// 功能权限、目标应用没接回前台时，内容已经在剪贴板上，提示明确说「已复制」并
// 告诉用户按 ⌘V 或开启辅助功能，不自动申请或重置权限。
//
// 焦点确认在后台 goroutine 里等待（UI 线程不 sleep），每次读前台应用和发键都
// 回到主线程（AppKit 状态只能在那里读）。pasteSeq 代号让快速连续选择、关闭、
// 重开取消上一次尝试，按键绝不落到别的应用。

import (
	"errors"
	"strings"
	"time"

	"rakko/internal/l10n"
	"rakko/internal/store"
	"rakko/locales"
)

// defaultFocusWait 是收起面板后等待目标应用拿回键盘的上限，
// defaultPollInterval 是检查间隔。
const (
	defaultFocusWait    = 250 * time.Millisecond
	defaultPollInterval = 15 * time.Millisecond
)

// pasteContent 是一次选择要粘贴的内容：单项原样，多选则按行合并文本（与
// 多选复制一致）；多选里混入非文本项时拒绝，绝不发送用户没看见的组合。
// 纯函数，单元测试覆盖。
func pasteContent(items []store.Item) (joined string, many, ok bool) {
	switch len(items) {
	case 0:
		return "", false, false
	case 1:
		return "", false, true
	}
	var b strings.Builder
	for i, it := range items {
		if it.Kind != store.KindText {
			return "", false, false
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(it.Text)
	}
	return b.String(), true, true
}

// Paste is the unique paste flow: first write the selection to the clipboard,
// then decide whether it can really be pasted. An empty or mixed selection
// never writes nor collapses.
func (f *Feature) Paste(items []store.Item) {
	l := f.host.Loc()
	text, many, ok := pasteContent(items)
	if !ok {
		f.host.Report(errors.New(l.PanelCopyManyFailed()))
		return
	}
	if many {
		if !f.host.CopyText(text) {
			return // 写不进剪贴板：同一提示已经报过，面板留着
		}
	} else if !f.host.CopyItem(items[0]) {
		return
	}
	target := f.pasteTarget()
	// 什么时候都能收起：内容已经在剪贴板上，最坏也只是让用户自己按 ⌘V。
	// 回退提示在收起前写进 status，收起时随胶囊一起出现。
	switch {
	case target <= 0:
		f.manual(l, 4*time.Second)
		f.host.Hide()
		return
	case !f.seams.CanSendInput():
		// 不申请、不重置权限：只说实话并给出两条可行路径。
		f.host.ToastOK(l.ClipPasteNeedsAccessibility(), time.Now().Add(5*time.Second))
		f.host.Hide()
		return
	}
	// 收起会加一代让在途尝试作废；本次尝试在那之后才取得自己的代号。
	f.host.Hide()
	gen := f.pasteSeq.Add(1)
	f.seams.Work(func() { f.finishPaste(target, gen) })
}

// pasteTarget 是粘贴要回到的应用：打开剪贴板面板前拥有键盘的那个。必须在
// hide 清掉 prevAppPID 之前读取。
func (f *Feature) pasteTarget() int {
	pid := f.host.PrevApp()
	if pid <= 0 || pid == f.seams.OwnPID() {
		return 0
	}
	return pid
}

// finishPaste 在后台等待目标应用拿回键盘，然后向它发 ⌘V。代号变了（新的选择、
// 收起、重新打开）就放弃。全部 UI 状态都在主线程改：每次读前台、补激活、发键和
// 失败提示都经 RunOnMain，后台只负责计时。
//
// 用户切去第三个应用时立即放弃——既不发键，也不把焦点抢回原目标。macOS 会忽略
// 间隔极短的激活请求，所以只有在本进程仍然握着键盘（这次交接仍属于我们）时，
// 才在等待窗口过半补请求一次激活；有界、只一次。
func (f *Feature) finishPaste(target int, gen int64) {
	start := time.Now()
	deadline := start.Add(f.seams.FocusWait)
	retried := false
	for {
		if f.pasteSeq.Load() != gen {
			return
		}
		front, ours := 0, 0
		f.seams.RunOnMain(func() { front, ours = f.seams.FrontmostPID(), f.seams.OwnPID() })
		if front == target {
			break
		}
		if front != ours {
			// 别人（用户新选的应用）已经在前台：这一次交接不再属于我们。
			f.failPaste(gen)
			return
		}
		now := time.Now()
		if !retried && now.After(start.Add(f.seams.FocusWait/2)) {
			retried = true
			f.seams.RunOnMain(func() {
				if f.pasteSeq.Load() == gen && f.seams.FrontmostPID() == f.seams.OwnPID() {
					f.seams.Activate(target)
				}
			})
		}
		if now.After(deadline) {
			f.failPaste(gen)
			return
		}
		f.seams.Sleep(f.seams.Poll)
	}
	f.seams.RunOnMain(func() {
		if f.pasteSeq.Load() != gen {
			return
		}
		// 发送前再确认一次：等待期间用户可能已经切去别的应用。
		if f.seams.FrontmostPID() != target || !f.seams.SendPaste(target) {
			f.pasteMissed(gen)
			return
		}
		f.host.ToastOK(f.host.Loc().ItemPasted(), time.Now().Add(2*time.Second))
	})
}

// failPaste 把「只复制了」的提示交回主线程：后台 goroutine 不碰 UI 状态。
func (f *Feature) failPaste(gen int64) {
	f.seams.RunOnMain(func() { f.pasteMissed(gen) })
}

// pasteMissed 说明内容在剪贴板上、但这一次没有粘贴。主线程调用。
func (f *Feature) pasteMissed(gen int64) {
	if f.pasteSeq.Load() != gen {
		return
	}
	f.manual(f.host.Loc(), 4*time.Second)
}

// manual leaves content on the clipboard and says so, with the two ways to
// paste it by hand.
func (f *Feature) manual(l locales.Messages, hold time.Duration) {
	f.host.ToastOK(l10n.OSText(l.ClipPasteManual(), l.ClipPasteManualWin()), time.Now().Add(hold))
}

// CancelPaste 让在途的粘贴尝试作废：面板收起或重新打开时调用。
func (f *Feature) CancelPaste() { f.pasteSeq.Add(1) }
