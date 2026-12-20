package fileops

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/docx"
	"rakko/internal/filekind"
	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/store"
	"rakko/locales"
)

// Image conversion (DESIGN.md「图片转换」): the item menu offers 转换为 ▸
// JPEG / HEIC / PNG / PDF / Word for images, and 合并为一个 PDF for several.
// A job runs off the main thread; its outputs are written into the store's
// converted/ folder, added to the front of the tray and selected, so one
// drag takes them all. Originals are never touched.

// resizePx is the longer-side cap of a resize target, 0 for the others.
func resizePx(t Target) int {
	switch t {
	case ToLarge:
		return 2560
	case ToMedium:
		return 1600
	case ToSmall:
		return 800
	}
	return 0
}

// convertExt is the output file extension of a target. A resized image
// keeps its format (resizeExt), so resize targets have none here.
func convertExt(t Target) string {
	switch t {
	case ToJPEG:
		return "jpg"
	case ToHEIC:
		return "heic"
	case ToPNG:
		return "png"
	case ToWord:
		return "docx"
	case ToZip:
		return "zip"
	case ToFit500, ToFit1M, ToFit2M, ToFit5M, ToExtract:
		return "" // chosen per source in planConvert
	default:
		return "pdf"
	}
}

// resizeExt is a resized image's extension: JPEG, PNG and HEIC keep
// their format, everything else (WebP, TIFF…, which ImageIO cannot
// always write) becomes JPEG.
func resizeExt(item store.Item) string {
	switch f := imageFormatOf(item); f {
	case "jpg", "png", "heic":
		return f
	}
	return "jpg"
}

// extFormat is the encoder for an output extension.
func extFormat(ext string) platform.ImageFormat {
	switch ext {
	case "jpg":
		return platform.FormatJPEG
	case "heic":
		return platform.FormatHEIC
	}
	return platform.FormatPNG
}

// convertShowAfter keeps instant conversions (a format change takes a few
// milliseconds) from flashing an activity chip into the band.
const convertShowAfter = 250 * time.Millisecond

// imageFormatOf names an image item's format as an output extension
// ("png", "jpg", "heic"), so the menu can grey out 「当前格式」.
func imageFormatOf(item store.Item) string {
	if item.Kind == store.KindImage {
		return "png"
	}
	switch ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(item.Path), ".")); ext {
	case "jpeg":
		return "jpg"
	case "heif":
		return "heic"
	default:
		return ext
	}
}

// itemTitle is the picture's readable name: a screenshot's timestamp or the
// file's own name. Only conversion names need it; the tray draws its own.
func itemTitle(l locales.Messages, item store.Item) string {
	if item.Kind == store.KindImage {
		return l.ClipScreenshot(item.CreatedAt.Local().Format("01-02 15:04:05"))
	}
	return filepath.Base(item.Path)
}

// convertBaseName is the output's file name without extension: the
// item's own name, or the screenshot title with the clock's colons (which
// Finder shows as slashes) turned into dots.
func convertBaseName(l locales.Messages, item store.Item) string {
	if item.Kind == store.KindImage {
		return strings.ReplaceAll(itemTitle(l, item), ":", ".")
	}
	base := filepath.Base(item.Path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// convertJob is one run of the converter. total, done and the step flags
// are written by the worker and read by the main thread's drawing, hence
// atomics; target, pdf and unit never change.
type convertJob struct {
	target  Target
	pdf     bool   // the sources are PDFs: a Word output without text is a blank document
	unit    string // what the step counts, in the language the job started in
	total   atomic.Int32
	done    atomic.Int32
	skipped atomic.Int32    // 「压缩到」sources already under the byte budget
	over    atomic.Int32    // 「压缩到」outputs that still exceed it
	taken   map[string]bool // output names this job reserved (worker only)
	ocr     atomic.Bool     // the current step is text recognition
	cancel  atomic.Bool
	started time.Time
}

// errConvertCanceled stops a multi-page step when the user cancels; its
// output is discarded, not reported as a failure.
var errConvertCanceled = errors.New("canceled")

// chip is the running job's capsule: a 16pt progress ring whose tooltip
// carries 「正在转成 JPEG · 2/3」. Tapping the ring turns it into 取消;
// finished outputs are kept.
func (f *Feature) Chip() ui.Element {
	f.ensureSignals()
	slot := ui.Box().Key("conv-chip-slot")
	slot.Children(func() {
		ui.Dynamic(func() {
			_ = f.chipRev.Get()
			j := f.job
			if j == nil {
				return
			}
			f.buildChip(j)
		})
	})
	return slot
}

// buildChip draws one snapshot of j; chipRev bumps when the job, its
// progress or the revealed 取消 changes.
func (f *Feature) buildChip(j *convertJob) {
	l := l10n.Loc()
	done, total := int(j.done.Load()), max(int(j.total.Load()), 1)
	frac := float32(done) / float32(total)
	title := l.ConvToFormat(strings.ToUpper(convertExt(j.target)))
	switch j.target {
	case ToJPEG:
		title = l.ConvToJPEG()
	case ToWord:
		title = l.ConvToWord()
	case ToMergedPDF:
		title = l.ConvMergingPDF()
	case ToZip:
		title = l.ConvZipping()
	case ToLarge, ToMedium, ToSmall:
		title = l.ConvResizing()
	case ToFit500, ToFit1M, ToFit2M, ToFit5M:
		title = l.ConvCompressing()
	case ToExtract:
		title = l.ConvExtracting()
	}
	step := l.ConvStep(min(done+1, total), total)
	if j.cancel.Load() {
		step = l.ConvCanceling()
	}
	tip := l.ConvChipTooltip(title, step)
	chip := ui.Row().Key("conv-chip").Style(s.Height(chipH), s.Radius(chipH/2), s.Background(fill1), s.Padding(0, 2, 0, 2), s.Gap(3), s.Align(s.Center)).
		Label(title).Tooltip(tip)
	chip.Children(func() {
		if f.cancelOpen {
			b := ui.ButtonBase().Key("conv-chip-cancel").Style(
				s.Height(16), s.Radius(8), s.Padding(0, 5, 0, 5), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(fill2)),
			).Label(l.ConvCancelLabel())
			b.Children(func() {
				ui.Text(l.ConvCancel()).Style(s.SingleLine(true), s.FontSize(9.5), s.TextColor(ink))
			})
			b.OnClick(func() {
				j.cancel.Store(true)
				f.setCancelOpen(false)
			})
			return
		}
		ring := ui.ButtonBase().Key("conv-chip-ring").Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center)).Label(tip)
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, r.W/2-1.5
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 2, fill3)
			if frac > 0 {
				var arc ui.Path
				arc.Circle(cx, cy, rad).Trim(0, frac)
				p.StrokePath(&arc, 2, ink)
			}
		})
		ring.OnClick(func() {
			f.setCancelOpen(true)
		})
	})
}

// convertOut is one finished output (or failure) of a job.
type convertOut struct {
	src, path     string // the source (an archive, for 解压) and the output
	err           error
	noText        bool  // a Word output for which nothing was recognized
	before, after int64 // a resized image's source and output sizes
}

// convertTask is one output of a job: src converted to dst (page > 0:
// render that page of the PDF src); err is a failure found while planning.
type convertTask struct {
	src, dst string
	pdf      bool
	page     int
	err      error
}

// fileSize is p's size in bytes, 0 when it cannot be read.
func fileSize(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// zipRoots names each item at an archive's root: a file or folder by its
// own name, a screenshot by its title as a .png; a name already taken
// becomes 「名 2.ext」.
func zipRoots(l locales.Messages, items []store.Item) []string {
	roots := make([]string, len(items))
	taken := map[string]bool{}
	for i, it := range items {
		name := filepath.Base(it.Path)
		if it.Kind == store.KindImage {
			name = convertBaseName(l, it) + ".png"
		}
		stem, ext := name, filepath.Ext(name)
		if ext != name {
			stem = strings.TrimSuffix(name, ext)
		} else {
			ext = ""
		}
		candidate := name
		for n := 2; taken[strings.ToLower(candidate)]; n++ {
			candidate = fmt.Sprintf("%s %d%s", stem, n, ext)
		}
		taken[strings.ToLower(candidate)] = true
		roots[i] = candidate
	}
	return roots
}

// planConvert lists a job's outputs with their reserved names: one per
// source (named names[i].exts[i]), one merged PDF or archive, or for a
// PDF turned into images one per page (「名 第 2 页.png」, just 「名.png」
// for a one-page PDF). A PDF whose pages cannot be counted becomes a
// failed task. Counting stops when the job is cancelled.
func planConvert(f *Feature, l locales.Messages, dir string, srcs, names, exts []string, pdf bool, target Target, job *convertJob) []convertTask {
	taken := map[string]bool{}
	job.taken = taken
	var tasks []convertTask
	switch {
	case target == ToZip:
		return []convertTask{{dst: UniquePath(dir, names[0], "zip", taken)}}
	case target == ToMergedPDF:
		name := names[0]
		if len(srcs) > 1 {
			name = l.ConvMergedName(name, len(srcs))
		}
		return []convertTask{{dst: UniquePath(dir, name, "pdf", taken)}}
	case target == ToExtract:
		for i, src := range srcs {
			tasks = append(tasks, convertTask{src: src, dst: uniqueDir(dir, names[i], taken)})
		}
	case fitLimit(target) > 0:
		for i, src := range srcs {
			if job.cancel.Load() {
				break
			}
			ext := f.compressOutExt(src)
			if fi, err := os.Stat(src); err != nil {
				tasks = append(tasks, convertTask{src: src, dst: filepath.Join(dir, names[i]+"."+ext), err: err})
			} else if fi.Size() <= fitLimit(target) {
				job.skipped.Add(1) // already under the budget: no output
			} else {
				tasks = append(tasks, convertTask{src: src, dst: UniquePath(dir, names[i], ext, taken)})
			}
		}
	case pdf && target == ToWord:
		for i, src := range srcs {
			tasks = append(tasks, convertTask{src: src, pdf: true, dst: UniquePath(dir, names[i], "docx", taken)})
		}
	case pdf:
		for i, src := range srcs {
			if job.cancel.Load() {
				break
			}
			n, err := f.seams.PDFPageCount(src)
			if err == nil && n < 1 {
				err = errors.New(l.ConvNoPages(filepath.Base(src)))
			}
			if err != nil {
				tasks = append(tasks, convertTask{src: src, pdf: true, dst: filepath.Join(dir, names[i]), err: err})
				continue
			}
			for p := 1; p <= n; p++ {
				name := names[i]
				if n > 1 {
					name = l.ConvPageName(names[i], p)
				}
				tasks = append(tasks, convertTask{src: src, pdf: true, page: p, dst: UniquePath(dir, name, convertExt(target), taken)})
			}
		}
	default:
		for i, src := range srcs {
			tasks = append(tasks, convertTask{src: src, dst: UniquePath(dir, names[i], exts[i], taken)})
		}
	}
	return tasks
}

// wordFromPDF writes dst as a text-only Word document with one page per
// page of the PDF src: the page's own text, or for a scanned page without
// a text layer, the text recognized in its picture. Cancelling stops it
// between pages with errConvertCanceled. It reports whether no page had
// any text.
func (f *Feature) wordFromPDF(src, dst string, job *convertJob) (noText bool, err error) {
	pages, err := f.seams.PDFText(src)
	if err != nil {
		return false, err
	}
	noText = true
	for i, lines := range pages {
		if job.cancel.Load() {
			return false, errConvertCanceled
		}
		if len(lines) == 0 {
			job.ocr.Store(true)
			tmp := filepath.Join(filepath.Dir(dst), fmt.Sprintf(".%s.page%d.png", filepath.Base(dst), i+1))
			err := f.seams.RenderPDFPage(src, i+1, tmp, platform.FormatPNG)
			if err == nil {
				lines, err = f.seams.RecognizeText(tmp)
			}
			os.Remove(tmp)
			job.ocr.Store(false)
			if err != nil {
				return false, err
			}
			pages[i] = platform.NormalizeLines(lines)
		}
		if len(pages[i]) > 0 {
			noText = false
		}
	}
	if job.cancel.Load() {
		return false, errConvertCanceled
	}
	return noText, f.seams.WriteDocxPages(dst, pages)
}

// wordFromImage writes dst as a Word document holding the text recognized
// in src and, below it, the picture itself (upright, as PNG). It reports
// whether no text was found.
func (f *Feature) wordFromImage(src, dst string) (noText bool, err error) {
	lines, err := f.seams.RecognizeText(src)
	if err != nil {
		return false, err
	}
	lines = platform.NormalizeLines(lines)
	w, h, err := f.seams.ImageSize(src)
	if err != nil {
		return false, err
	}
	// The picture goes in as an upright PNG: Word does not reliably honour
	// a JPEG's orientation tag, and HEIC/WebP cannot be embedded at all.
	tmp := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".png")
	defer os.Remove(tmp)
	if err := f.seams.ConvertImage(src, tmp, platform.FormatPNG); err != nil {
		return false, err
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		return false, err
	}
	return len(lines) == 0, f.seams.WriteDocx(dst, lines, &docx.Picture{Data: data, Ext: "png", W: w, H: h})
}

// finishConvert adds a job's outputs to the front of the tray, selects
// them and says how it went.
func (f *Feature) finishConvert(job *convertJob, outs []convertOut) {
	if f.job == job {
		f.job = nil
		f.ensureSignals()
		f.cancelOpen = false
		f.cancelSig.Set(false)
		f.bumpChip()
	}
	if f.host.Quitting() {
		return
	}
	var paths []string
	failed, noText := 0, 0
	var firstErr error
	for _, o := range outs {
		if o.err != nil {
			failed++
			if firstErr == nil {
				firstErr = o.err
			}
			verb, name := "转换失败", filepath.Base(o.path)
			if job.target == ToExtract {
				verb, name = "解压失败", filepath.Base(o.src)
			}
			log.Printf("Rakko: %s %s：%v", verb, name, o.err)
			continue
		}
		if o.noText {
			noText++
		}
		paths = append(paths, o.path)
	}
	if len(paths) > 0 {
		var ids []string
		var err error
		if job.target == ToExtract {
			ids, err = f.host.Store().AddConvertedDirs(paths)
		} else {
			ids, err = f.host.Store().AddConverted(paths)
		}
		if err != nil {
			for _, p := range paths {
				if job.target == ToExtract {
					// Extracted folders are this job's own new results.
					_ = os.RemoveAll(p)
				} else {
					_ = os.Remove(p)
				}
			}
			f.host.Report(err)
			return
		}
		f.host.ShowTrayTab()
		// One completed, uncancelled job with at least one output is one
		// conversion for the 每周简报; a job that failed whole never
		// reaches here, and a cancel is not a completed action.
		if !job.cancel.Load() {
			f.host.RecordConversion()
		}
		f.host.SelectItems(ids)
	}
	l := f.host.Loc()
	switch {
	case len(paths) == 0 && failed > 0:
		f.host.Report(errors.New(ConvertFailText(l, job.target, firstErr)))
	case failed > 0:
		f.host.ToastError(l.ConvPartial(len(paths), failed), time.Now().Add(4*time.Second))
	case job.cancel.Load():
		f.host.ToastInfo(l.ConvCanceledDone(len(paths)), time.Now().Add(3*time.Second))
	case noText > 0 && noText == len(paths) && job.pdf:
		f.host.ToastInfo(l.ConvNoTextPDF(), time.Now().Add(4*time.Second))
	case noText > 0 && noText == len(paths):
		f.host.ToastInfo(l.ConvNoTextImage(), time.Now().Add(4*time.Second))
	case job.target == ToZip:
		f.host.ToastOK(l.ConvZipDone(l10n.FormatBytes(l, fileSize(paths[0]))), time.Now().Add(3*time.Second))
	case job.target == ToExtract:
		f.host.ToastOK(l.ConvExtractDone(len(paths)), time.Now().Add(3*time.Second))
	case fitLimit(job.target) > 0:
		var before, after int64
		for _, o := range outs {
			before, after = before+o.before, after+o.after
		}
		skipped, over := int(job.skipped.Load()), int(job.over.Load())
		sizes := "no"
		if len(paths) > 0 {
			sizes = "yes"
		}
		msg := l.ConvCompressDone(len(paths), skipped, over,
			l10n.FormatBytes(l, fitLimit(job.target)), sizes,
			l10n.FormatBytes(l, before), l10n.FormatBytes(l, after))
		if over > 0 {
			f.host.ToastError(msg, time.Now().Add(5*time.Second))
		} else {
			f.host.ToastOK(msg, time.Now().Add(5*time.Second))
		}
	case resizePx(job.target) > 0:
		var before, after int64
		for _, o := range outs {
			before, after = before+o.before, after+o.after
		}
		f.host.ToastOK(l.ConvResizeDone(len(paths), l10n.FormatBytes(l, before), l10n.FormatBytes(l, after)), time.Now().Add(4*time.Second))
	case len(paths) > 0:
		f.host.ToastOK(l.ConvConverted(len(paths)), time.Now().Add(3*time.Second))
	}
	f.host.SyncWindowFrame()
	f.host.InvalidatePanel()
	f.host.SyncCopyKey()
}

// ImageCodecError words the Windows HEIC codec failures in the language of
// l: opening a HEIC needs the HEIF Image Extensions, and reading or writing
// its pixels needs the HEVC Video Extensions, both from the Microsoft Store.
// Every other error keeps its own text.
func ImageCodecError(l locales.Messages, err error) string {
	switch {
	case errors.Is(err, platform.ErrHEIFExtensionMissing):
		return l.ImageNeedsHEIF()
	case errors.Is(err, platform.ErrHEVCExtensionMissing):
		return l.ImageNeedsHEVC()
	}
	return err.Error()
}

// ConvertFailText words a job that produced nothing, in the language of l:
// the operation the job was doing names the failure.
func ConvertFailText(l locales.Messages, target Target, err error) string {
	reason := ImageCodecError(l, err)
	switch {
	case target == ToExtract:
		return l.ConvFailedExtract(reason)
	case target == ToZip, fitLimit(target) > 0:
		return l.ConvFailedZip(reason)
	}
	return l.ConvFailed(reason)
}

// UniquePath is dir/name.ext, or 「name 2.ext」, 「name 3.ext」… when that
// file exists or another output of the same job took it.
func UniquePath(dir, name, ext string, taken map[string]bool) string {
	for n := 1; ; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s %d", name, n)
		}
		p := filepath.Join(dir, candidate+"."+ext)
		if taken[p] {
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			continue
		}
		taken[p] = true
		return p
	}
}

// convertMenu adds the conversion group to an item menu. Every target an
// image, or every target a PDF — a mixed selection is never half
// converted: images get 「转换为 ▸」 (「转换 N 张为 ▸」) JPEG / HEIC / PNG /
// PDF / Word, the format every target already has greyed as 「当前格式」,
// for several 「合并为一个 PDF」, and 「缩小图片 ▸」 by longer side, a size
// no target exceeds greyed, then 「压缩到 ▸」 by byte budget; PDFs get
// 「转换为 ▸」 (「转换 N 个为 ▸」) Word, PNG, JPEG. Archives get 「解压」,
// and any files, folders and pictures still on disk get 「压缩为 zip」.
// Everything is disabled while a job runs.
func (f *Feature) Menu(m *ui.Menu, items []store.Item) {
	if f.host.Store() == nil || len(items) == 0 {
		return
	}
	l := f.host.Loc()
	allImages, allPDFs, allFiles, allArchives := true, true, true, true
	for _, it := range items {
		allImages = allImages && filekind.Convertible(it)
		allPDFs = allPDFs && filekind.IsPDF(it)
		allFiles = allFiles && !it.Missing && (it.Kind == store.KindFile || it.Kind == store.KindImage)
		allArchives = allArchives && IsArchive(it)
	}
	if !allFiles {
		return
	}
	busy := f.Busy()
	m.Separator()
	switch {
	case allPDFs:
		label := l.ConvMenuConvert()
		if len(items) > 1 {
			label = l.ConvMenuConvertItems(len(items))
		}
		m.Submenu(label, func(sm *ui.Menu) {
			sm.Item(l.ConvMenuPDFWord()).Disabled(busy).OnClick(func() {
				f.Start(items, ToWord)
			})
			sm.Separator()
			sm.Item(l.ConvMenuPDFPNG()).Disabled(busy).OnClick(func() {
				f.Start(items, ToPNG)
			})
			sm.Item(l.ConvMenuPDFJPEG()).Disabled(busy).OnClick(func() {
				f.Start(items, ToJPEG)
			})
		}).Disabled(busy)
	case allImages:
		f.imageConvertMenu(m, items, busy)
	}
	if allArchives {
		label := l.ConvMenuExtract()
		if len(items) > 1 {
			label = l.ConvMenuExtractN(len(items))
		}
		m.Item(label).Disabled(busy).OnClick(func() {
			f.Start(items, ToExtract)
		})
	}
	label := l.ConvMenuZip()
	if len(items) > 1 {
		label = l.ConvMenuZipN(len(items))
	}
	m.Item(label).Disabled(busy).OnClick(func() {
		f.Start(items, ToZip)
	})
}

// imageConvertMenu is convertMenu's group for pictures.
func (f *Feature) imageConvertMenu(m *ui.Menu, items []store.Item, busy bool) {
	l := f.host.Loc()
	current := imageFormatOf(items[0])
	for _, it := range items[1:] {
		if imageFormatOf(it) != current {
			current = ""
		}
	}
	label := l.ConvMenuConvert()
	if len(items) > 1 {
		label = l.ConvMenuConvertImages(len(items))
	}
	m.Submenu(label, func(sm *ui.Menu) {
		for _, cand := range []struct {
			t     Target
			label string
		}{{ToJPEG, "JPEG"}, {ToHEIC, "HEIC"}, {ToPNG, "PNG"}} {
			name, same := cand.label, convertExt(cand.t) == current
			if same {
				name = l.ConvMenuCurrent(name)
			}
			sm.Item(name).Disabled(busy || same).OnClick(func() {
				f.Start(items, cand.t)
			})
		}
		sm.Separator()
		sm.Item("PDF").Disabled(busy).OnClick(func() {
			f.Start(items, ToPDF)
		})
		sm.Item(l.ConvMenuWord()).Disabled(busy).OnClick(func() {
			f.Start(items, ToWord)
		})
	}).Disabled(busy)
	if len(items) > 1 {
		m.Item(l.ConvMenuMergePDF()).Disabled(busy).OnClick(func() {
			f.Start(items, ToMergedPDF)
		})
	}
	// The longest side among the targets: a size it does not exceed would
	// only re-encode, so that choice is greyed.
	longest := 0
	for _, it := range items {
		if w, h, err := f.seams.ImageSize(it.Path); err == nil {
			longest = max(longest, w, h)
		}
	}
	label = l.ConvMenuResize()
	if len(items) > 1 {
		label = l.ConvMenuResizeN(len(items))
	}
	m.Submenu(label, func(sm *ui.Menu) {
		for _, cand := range []struct {
			t     Target
			label string
		}{{ToLarge, l.ConvMenuLarge()}, {ToMedium, l.ConvMenuMedium()}, {ToSmall, l.ConvMenuSmall()}} {
			px := resizePx(cand.t)
			name := l.ConvMenuTier(cand.label, px)
			sm.Item(name).Disabled(busy || longest <= px).OnClick(func() {
				f.Start(items, cand.t)
			})
		}
	}).Disabled(busy || longest <= resizePx(ToSmall))
	f.compressMenu(m, items, busy)
}
