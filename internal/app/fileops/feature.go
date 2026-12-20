package fileops

// The file operations behind the tray menu, the tool cards, the drop zone
// and the 重新命名 window: image/PDF/Word conversion, 「压缩到」, archives,
// and the file thumbnails the tray draws. One feature because they share
// the output folder, the name-collision rules and the two-phase rename.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/filekind"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// Target is one kind of output the menu offers.
type Target int

const (
	ToJPEG Target = iota
	ToHEIC
	ToPNG
	ToPDF       // one PDF per image
	ToWord      // recognized text + the picture, one .docx per image
	ToMergedPDF // every image a page of one PDF
	ToZip       // every file and folder in one .zip
	ToLarge     // each image's longer side at most 2560 px
	ToMedium    // … 1600 px
	ToSmall     // … 800 px
	ToFit500    // each image compressed under 500 KB
	ToFit1M     // … 1 MB
	ToFit2M     // … 2 MB
	ToFit5M     // … 5 MB
	ToExtract   // each archive unpacked into its own folder
)

// Feature is the file operations behind the tray and the rename window.
type Feature struct {
	renameTestRev *ui.Signal[int]
	host          Host
	seams         Seams

	job *convertJob
	// cancelOpen reveals 取消 beside the chip's ring after a tap.
	cancelOpen bool

	// Signals publishing the conversion chip and the rename undo pill to
	// retained views. cancelSig lets the shell's band width follow the chip
	// switching from its ring to 取消.
	chipRev   *ui.Signal[int]
	cancelSig *ui.Signal[bool]
	pillRev   *ui.Signal[int]

	rn *renameUI

	thumbnails   map[string]*ui.Bitmap
	thumbPending map[string]bool
	thumbDiscard map[string]bool
	thumbActive  int
	thumbRev     *ui.Signal[int] // published to mounted thumbnails on completion/discard/invalidation
}

// New is the feature with the real OS seams.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with the OS calls replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	f := &Feature{
		host: host, seams: seams.withDefaults(),
		thumbnails: map[string]*ui.Bitmap{}, thumbPending: map[string]bool{},
	}
	f.ensureSignals()
	return f
}

// ensureSignals lazily creates the retained views' state signals. A nil
// Feature is safe to ask, as its other readers are.
func (f *Feature) ensureSignals() {
	if f == nil {
		return
	}
	if f.chipRev == nil {
		f.chipRev = ui.NewSignal(0)
		f.cancelSig = ui.NewSignal(f.cancelOpen)
		f.pillRev = ui.NewSignal(0)
	}
	if f.thumbRev == nil {
		f.thumbRev = ui.NewSignal(0)
	}
}

func (f *Feature) bumpChip() {
	if f == nil {
		return
	}
	f.ensureSignals()
	f.chipRev.Set(f.chipRev.Peek() + 1)
}

func (f *Feature) bumpPill() {
	if f == nil {
		return
	}
	f.ensureSignals()
	f.pillRev.Set(f.pillRev.Peek() + 1)
}

func (f *Feature) setCancelOpen(open bool) {
	if f == nil {
		return
	}
	f.ensureSignals()
	f.cancelOpen = open
	if f.cancelSig.Peek() != open {
		f.cancelSig.Set(open)
	}
	f.bumpChip()
}

// notifyChip asks the shell to apply a worker's progress update on the main
// thread and refresh the chip there.
func (f *Feature) notifyChip() {
	if f == nil {
		return
	}
	f.host.UpdatePanel(f.bumpChip)
}

// Busy reports a running job.
func (f *Feature) Busy() bool {
	if f == nil {
		return false
	}
	f.ensureSignals()
	_ = f.chipRev.Get()
	return f.job != nil
}

// CancelOpen reports the chip is showing 取消 after a tap.
func (f *Feature) CancelOpen() bool {
	if f == nil {
		return false
	}
	f.ensureSignals()
	return f.cancelSig.Get()
}

// RunningTarget is the running job's output kind, if any.
func (f *Feature) RunningTarget() (Target, bool) {
	if f == nil || f.job == nil {
		return 0, false
	}
	f.ensureSignals()
	_ = f.chipRev.Get()
	return f.job.target, true
}

// Live reports a job that has run long enough to show.
func (f *Feature) Live() bool {
	if f == nil || f.job == nil {
		return false
	}
	f.ensureSignals()
	_ = f.chipRev.Get()
	return time.Since(f.job.started) >= convertShowAfter
}

// Tick redraws once a job has run long enough to show, and retires the
// rename window's 撤销 pill when its time is up.
func (f *Feature) Tick(now time.Time) {
	if f.Live() && f.host.HasWindow() {
		f.bumpChip()
		f.host.InvalidatePanel()
	}
	if r := f.rn; r != nil && r.done != nil && !r.undoUntil.IsZero() && now.After(r.undoUntil) {
		r.undoUntil = time.Time{}
		f.bumpPill()
		f.host.InvalidatePanel()
	}
}

// LiveStatus is the activity strip's title and step for the running job,
// the words the capsule shows while the panel is closed. The chip draws the
// same lines in its own row.
func (f *Feature) LiveStatus() (string, any, bool) {
	if f == nil || f.job == nil || !f.Live() {
		return "", nil, false
	}
	text, ok := convertProgress(f.host.Loc(), f.job)
	if !ok {
		return "", nil, false
	}
	return text, f.job, true
}

// Start begins converting items — all images or all PDFs, or for ToZip any
// files, folders and pictures — to target. Everything that touches the
// files, counting PDF pages included, runs on the worker so a large PDF
// never stalls the panel; outputs are named there too, which is safe
// because one job runs at a time.
func (f *Feature) Start(items []store.Item, target Target) bool {
	if f == nil || f.job != nil || len(items) == 0 {
		return false
	}
	s := f.host.Store()
	if s == nil {
		return false
	}
	l := f.host.Loc()
	dir := s.ConvertedDir()
	// Outputs are written straight into converted/; never into whatever a
	// symlink or stray file there points at.
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		f.host.Report(errors.New(l.ConvNoConvertDir(dir)))
		return false
	}
	srcs := make([]string, len(items))
	names := make([]string, len(items))
	exts := make([]string, len(items))
	px := resizePx(target)
	for i, it := range items {
		srcs[i], names[i], exts[i] = it.Path, convertBaseName(l, it), convertExt(target)
		switch {
		case px > 0:
			names[i] = l.ConvResizeName(names[i], px)
			exts[i] = resizeExt(it)
		case fitLimit(target) > 0:
			names[i] = l.ConvCompressedName(names[i])
			exts[i] = "" // compressOutExt decides in planConvert (worker side)
		case target == ToExtract:
			names[i] = archiveStem(l, it.Path)
		}
	}
	var roots []string
	if target == ToZip {
		// Finder-like: 「报告.pdf.zip」, 「my.project 等 3 项.zip」 — a
		// file keeps its extension in the archive's name.
		roots = zipRoots(l, items)
		names[0] = roots[0]
		if len(items) > 1 {
			first := filepath.Base(items[0].Path)
			if items[0].Kind == store.KindImage {
				first = convertBaseName(l, items[0])
			}
			names[0] = l.ConvZipName(first, len(items))
		}
	}
	pdf := filekind.IsPDF(items[0]) && target != ToZip && target != ToExtract
	unit := l.ConvUnitImages()
	switch {
	case target == ToZip:
		unit = l.ConvUnitFiles()
	case target == ToExtract:
		unit = l.ConvUnitItems()
	case pdf && target == ToWord:
		unit = l.ConvUnitItems()
	case pdf:
		unit = l.ConvUnitPages()
	}
	job := &convertJob{target: target, pdf: pdf, unit: unit, started: time.Now()}
	job.total.Store(int32(len(items)))
	f.ensureSignals()
	f.job = job
	f.cancelOpen = false
	f.cancelSig.Set(false)
	f.bumpChip()
	f.seams.Work(func() {
		tasks := planConvert(f, l, dir, srcs, names, exts, pdf, target, job)
		if target != ToZip {
			job.total.Store(int32(len(tasks)))
		}
		f.notifyChip()
		format := platform.FormatPNG
		switch target {
		case ToJPEG:
			format = platform.FormatJPEG
		case ToHEIC:
			format = platform.FormatHEIC
		}
		var outs []convertOut
		for _, t := range tasks {
			if job.cancel.Load() {
				break
			}
			job.ocr.Store(false)
			f.notifyChip()
			out := convertOut{src: t.src, path: t.dst, err: t.err}
			switch {
			case out.err != nil:
			case target == ToZip:
				out.err = writeZipIn(l, t.dst, srcs, roots, job)
			case target == ToMergedPDF:
				out.err = f.seams.ImagesToPDF(srcs, t.dst)
			case t.pdf && target == ToWord:
				out.noText, out.err = f.wordFromPDF(t.src, t.dst, job)
			case t.pdf:
				out.err = f.seams.RenderPDFPage(t.src, t.page, t.dst, format)
			case target == ToPDF:
				out.err = f.seams.ImagesToPDF([]string{t.src}, t.dst)
			case target == ToWord:
				job.ocr.Store(true)
				out.noText, out.err = f.wordFromImage(t.src, t.dst)
			case px > 0:
				out.err = f.seams.ResizeImage(t.src, t.dst, extFormat(strings.TrimPrefix(filepath.Ext(t.dst), ".")), px)
				out.before, out.after = fileSize(t.src), fileSize(t.dst)
			case fitLimit(target) > 0:
				over, ferr := f.seams.FitImage(t.src, t.dst, compressFormat(t.dst), fitLimit(target))
				out.err = ferr
				if over {
					job.over.Add(1)
				}
				out.before, out.after = fileSize(t.src), fileSize(t.dst)
			case target == ToExtract:
				out.path, out.err = f.extractArchive(l, t.src, t.dst, job)
			default:
				out.err = f.seams.ConvertImage(t.src, t.dst, format)
			}
			if errors.Is(out.err, errConvertCanceled) {
				break
			}
			outs = append(outs, out)
			if target != ToZip { // the archive counts its own entries
				job.done.Add(1)
			}
			f.notifyChip()
		}
		f.seams.Dispatch(func() { f.finishConvert(job, outs) })
	})
	return true
}
