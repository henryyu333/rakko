package fileops

// Test seams for the shell's integration tests: the shell drives a feature
// through these to place a running job and read the state its assertions
// name. Production code uses the real pipeline.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

// StartJobForTest places a running job with these counts.
func (f *Feature) StartJobForTest(target Target, started time.Time, unit string, done, total int32, ocr bool) {
	j := &convertJob{target: target, started: started, unit: unit}
	j.done.Store(done)
	j.total.Store(total)
	j.ocr.Store(ocr)
	f.job = j
	f.setCancelOpen(false)
	f.bumpChip()
}

// SetJobProgressForTest moves the running job's counters.
func (f *Feature) SetJobProgressForTest(done, total int32) {
	if f.job == nil {
		return
	}
	f.job.done.Store(done)
	f.job.total.Store(total)
	f.bumpChip()
}

// CancelJobForTest flags the running job canceled.
func (f *Feature) CancelJobForTest() {
	if f.job != nil {
		f.job.cancel.Store(true)
		f.bumpChip()
	}
}

// JobCanceledForTest reports the running job's cancel flag.
func (f *Feature) JobCanceledForTest() bool { return f.job != nil && f.job.cancel.Load() }

// SetCancelOpenForTest shows 取消 beside the chip ring.
func (f *Feature) SetCancelOpenForTest(open bool) { f.setCancelOpen(open) }

// ClearJobForTest drops the running job.
func (f *Feature) ClearJobForTest() {
	f.job = nil
	f.setCancelOpen(false)
	f.bumpChip()
}

// FinishCanceledForTest runs the canceled path with no outputs, the state a
// cancel with nothing finished reaches.
func (f *Feature) FinishCanceledForTest() {
	j := &convertJob{target: ToJPEG}
	j.cancel.Store(true)
	f.job = j
	f.finishConvert(j, nil)
}

// SetThumbnailForTest caches a bitmap for id.
func (f *Feature) SetThumbnailForTest(id string, b *ui.Bitmap) {
	f.thumbnails[id] = b
	f.publishThumbnails()
}

// ThumbnailForTest is the cached bitmap for id, nil when absent.
func (f *Feature) ThumbnailForTest(id string) *ui.Bitmap { return f.thumbnails[id] }

// SetThumbPendingForTest marks a decode in flight for id.
func (f *Feature) SetThumbPendingForTest(id string, discard bool) {
	f.thumbPending[id] = true
	if discard {
		if f.thumbDiscard == nil {
			f.thumbDiscard = map[string]bool{}
		}
		f.thumbDiscard[id] = true
	}
}

// ThumbStateForTest reports the decode slots and the pending/discard sets.
func (f *Feature) ThumbStateForTest() (active int, pending, discard map[string]bool) {
	return f.thumbActive, f.thumbPending, f.thumbDiscard
}

// Rename session seams: the shell's window tests drive the real inputs,
// preview and apply without a native window.

// StartRenameForTest starts a session for items.
func (f *Feature) StartRenameForTest(items []store.Item) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		f.rn = &renameUI{f: f, host: f.host, seams: f.seams}
	}
	r := f.rn
	r.items = items
	r.mode, r.find, r.replace = int(ModeReplace), "", ""
	r.addText, r.addSeg = "", 1
	r.fmtName, r.fmtStartText, r.digitsSeg, r.posSeg = "", "1", 0, 1
	r.done, r.undoUntil, r.err, r.booted = nil, time.Time{}, "", false
	r.syncFromFields()
	r.bumpPreview()
	f.bumpPill()
}

// SetRenameModeForTest selects 替换文字 and its two fields.
func (f *Feature) SetRenameModeForTest(mode int, find, replace string) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		return
	}
	f.rn.mode, f.rn.find, f.rn.replace = mode, find, replace
	f.rn.refresh()
}

// SetRenameAddForTest selects 添加文字.
func (f *Feature) SetRenameAddForTest(text string, before bool) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		return
	}
	f.rn.mode, f.rn.addText, f.rn.addSeg = int(ModeAdd), text, 0
	if !before {
		f.rn.addSeg = 1
	}
	f.rn.refresh()
}

// SetRenameFormatForTest selects 名称加序号.
func (f *Feature) SetRenameFormatForTest(name, start string, digits, pos int) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		return
	}
	f.rn.mode, f.rn.fmtName, f.rn.fmtStartText, f.rn.digitsSeg, f.rn.posSeg = int(ModeFormat), name, start, digits, pos
	f.rn.refresh()
}

// RenameConflictsForTest is the preview's blocking-row count.
func (f *Feature) RenameConflictsForTest() int {
	if f.rn == nil {
		return 0
	}
	return f.rn.plan().conflicts
}

// RenameRowNamesForTest is each preview row's new name.
func (f *Feature) RenameRowNamesForTest() []string {
	if f.rn == nil {
		return nil
	}
	pl := f.rn.plan()
	out := make([]string, len(pl.rows))
	for i, row := range pl.rows {
		out[i] = row.newName
	}
	return out
}

// RenameApplyForTest runs the previewed batch.
func (f *Feature) RenameApplyForTest() {
	if f.rn != nil {
		f.rn.apply()
	}
}

// RenameUndoForTest undoes the last batch.
func (f *Feature) RenameUndoForTest() {
	if f.rn != nil {
		f.rn.undo()
	}
}

// RenameDoneForTest is the last batch's size, 0 when undo is closed.
func (f *Feature) RenameDoneForTest() int {
	if f.rn == nil || f.rn.done == nil {
		return 0
	}
	return len(f.rn.done.ops)
}

// RenameErrForTest is the inline failure text.
func (f *Feature) RenameErrForTest() string {
	if f.rn == nil {
		return ""
	}
	return f.rn.err
}

// RenameUndoUntilForTest is the pill's deadline.
func (f *Feature) RenameUndoUntilForTest() time.Time {
	if f.rn == nil {
		return time.Time{}
	}
	return f.rn.undoUntil
}

// SetRenameWindowForTest makes the session look like its window is open.
func (f *Feature) SetRenameWindowForTest(w *mygo.Window) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		f.rn = &renameUI{f: f, host: f.host, seams: f.seams}
	}
	f.rn.win = w
}

func (f *Feature) bumpRenameViewForTest() {
	if f.renameTestRev == nil {
		f.renameTestRev = ui.NewSignal(0)
	}
	f.renameTestRev.Set(f.renameTestRev.Peek() + 1)
}

// RenameViewForTest draws the window's content, as the real window does.
func (f *Feature) RenameViewForTest() {
	if f == nil {
		return
	}
	if f.renameTestRev == nil {
		f.renameTestRev = ui.NewSignal(0)
	}
	rev := f.renameTestRev
	ui.Dynamic(func() {
		_ = rev.Get()
		if f.rn != nil {
			f.rn.view()
		}
	})
}

// SetRenameUndoForTest places a done batch for the pill's own tests.
func (f *Feature) SetRenameUndoForTest(n int, until time.Time) {
	defer f.bumpRenameViewForTest()
	if f.rn == nil {
		f.rn = &renameUI{f: f, host: f.host, seams: f.seams}
	}
	f.rn.done = &renameDone{ops: make([]renameOp, n)}
	f.rn.undoUntil = until
	f.rn.syncFromFields()
	f.bumpPill()
}
