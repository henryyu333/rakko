package capture

// What the screenshot session produces: the cropped PNG, the clipboard
// pair of picture and file URL, the saved file, the recognized text and
// the pinned window. The temporary folder belongs to this file too.

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	stdpng "image/png"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/atomicfile"
	"rakko/internal/geometry"
)

// Outputs.

// outputPNG crops the frozen picture to the selection and, when asked,
// composites the annotations at the crop's own pixel size. Mosaic cells and
// strokes are scaled from points, so the export matches the preview.
func (s *shotSession) outputPNG(withAnnotations bool) ([]byte, error) {
	d := s.ownerDisplay()
	if d == nil || !s.hasSel {
		return nil, errors.New("no selection")
	}
	crop := shotCropRect(s.sel, d.shotTarget, d.pixW, d.pixH)
	w, h := crop.Dx(), crop.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("empty selection")
	}
	base := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(base, base.Bounds(), d.img, crop.Min, draw.Src)
	if withAnnotations && len(s.hist.annots) > 0 {
		sx := float64(w) / float64(max(s.sel.Width, 1))
		sy := float64(h) / float64(max(s.sel.Height, 1))
		origin := mygo.Point{X: s.sel.X, Y: s.sel.Y}
		scale := float32((sx + sy) / 2)
		layer := ui.Render(func() {
			c := ui.Current()
			c.Root().Style(style.Background(style.Transparent))
			ui.Box().Key("marks").Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
				for _, an := range s.hist.annots {
					shotDrawAnnotation(p, an, origin, scale)
				}
			})
		}, w, h, 1)
		draw.Draw(base, base.Bounds(), layer, image.Point{}, draw.Over)
	}
	var buf bytes.Buffer
	if err := stdpng.Encode(&buf, base); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// copy puts the annotated crop on the pasteboard as PNG and as a file URL,
// records it in the clipboard page, and leaves the overlay.
func (s *shotSession) copy() {
	s.finishText()
	png, err := s.outputPNG(true)
	if err != nil {
		s.f.host.Report(err)
		return
	}
	if !s.f.copyShotPNG(png) {
		return
	}
	s.close(true)
}

// copyShotPNG is the clipboard half shared by the overlay and a pinned
// screenshot: write the picture and its file URL, record the copy, say so.
func (f *Feature) copyShotPNG(png []byte) bool {
	path, err := f.writeShotTempPNG(png)
	if err != nil {
		f.host.Report(err)
		return false
	}
	if err := f.seams.Clipboard(png, path); err != nil {
		f.host.Report(err)
		return false
	}
	f.host.RecordClipImage(png)
	f.host.ToastOK(f.host.Loc().ShotCopied(), f.seams.Clock().Add(3*time.Second))
	return true
}

// save writes the annotated crop to the system screenshot folder.
func (s *shotSession) save() {
	s.finishText()
	png, err := s.outputPNG(true)
	if err != nil {
		s.f.host.Report(err)
		return
	}
	if _, err := s.f.saveShotPNG(png); err != nil {
		s.f.host.Report(err)
		return
	}
	s.close(true)
	s.f.host.ToastOK(s.f.host.Loc().ShotSaved(), s.f.seams.Clock().Add(3*time.Second))
}

// recognize sends the unannotated selection through the app's one Vision
// path; the result lands on the pasteboard with the 框选文字 wording.
func (s *shotSession) recognize() {
	s.finishText()
	png, err := s.outputPNG(false)
	if err != nil {
		s.f.host.Report(err)
		return
	}
	f := s.f
	if f.ocrScan {
		f.host.ToastInfo(f.host.Loc().OcrBusy(), f.seams.Clock().Add(3*time.Second))
		return
	}
	path, err := f.writeShotTempPNG(png)
	if err != nil {
		f.host.Report(err)
		return
	}
	s.close(true)
	f.ocrScan = true
	f.ocrBusyAt = f.seams.Clock()
	f.ocrRunID++
	runID := f.ocrRunID
	timer := f.seams.After(OCRProgressDelay, func() {
		// The timer fires on its own goroutine: the run ID and the window
		// belong to the main thread, so the check and the repaint go
		// through the same dispatch the capture round's result does.
		f.seams.Dispatch(func() {
			if f.ocrRunID == runID {
				f.host.InvalidatePanel() // wakes the live progress capsule
				f.host.Wake()
			}
		})
	})
	f.seams.Work(func() {
		defer os.Remove(path)
		lines, err := f.seams.OCRRecognize(path)
		text := joinOCRLines(lines)
		f.seams.Dispatch(func() { f.finishScreenOCR(timer, text, true, err) })
	})
}

// pin opens a floating copy of the annotated crop on the desktop.
func (s *shotSession) pin() {
	s.finishText()
	png, err := s.outputPNG(true)
	if err != nil {
		s.f.host.Report(err)
		return
	}
	d := s.ownerDisplay()
	if d == nil {
		return
	}
	frame := s.pinFrame(d)
	s.close(true)
	s.f.seams.OpenPin(s.f, png, frame, d.scale())
}

// scale is the display's backing scale, or 1.
func (d *shotDisplay) scale() float64 {
	if d.Scale <= 0 {
		return 1
	}
	return d.Scale
}

// pinFrame is where a pinned crop first appears: over its selection, kept
// inside the display's work area.
func (s *shotSession) pinFrame(d *shotDisplay) mygo.Rectangle {
	w, h := shotPixelSize(s.sel, d.shotTarget, d.pixW, d.pixH)
	width := int(math.Round(float64(w) / d.scale()))
	height := int(math.Round(float64(h) / d.scale()))
	area := s.f.workAreaOf(d.ID)
	if area.Width == 0 {
		area = d.Bounds
	}
	maxW := int(float64(area.Width) * 0.9)
	maxH := int(float64(area.Height) * 0.9)
	if width > maxW || height > maxH {
		k := min(float64(maxW)/float64(max(width, 1)), float64(maxH)/float64(max(height, 1)))
		width = max(1, int(float64(width)*k))
		height = max(1, int(float64(height)*k))
	}
	f := mygo.Rectangle{X: s.sel.X, Y: s.sel.Y, Width: max(width, 32), Height: max(height, 32)}
	return shotClampRect(f, area)
}

// workAreaOf is the display's visible frame, or the primary's when the
// display is gone (unplugged during the capture).
func (f *Feature) workAreaOf(id int64) mygo.Rectangle {
	return geometry.WorkAreaIn(f.seams.Displays(), id)
}

// writeShotTempPNG puts png in the app's temporary screenshot folder under
// the system-style name and returns the path.
func (f *Feature) writeShotTempPNG(png []byte) (string, error) {
	dir := shotTempDir()
	// A fresh TMPDIR (or one cleaned while the app ran) has no folder yet;
	// the copy has to create it or every screenshot clipboard write fails.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := shotUniqueName(f.shotName(f.seams.Clock()), func(n string) bool {
		_, err := os.Stat(filepath.Join(dir, n))
		return err == nil
	})
	path := filepath.Join(dir, name)
	return path, f.seams.WriteFile(path, png, 0o600)
}

// saveShotPNG saves png into the system screenshot folder.
func (f *Feature) saveShotPNG(png []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := shotSaveDir(f.seams.SaveDir(), home)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		dir = filepath.Join(home, "Desktop")
	}
	name := shotUniqueName(f.shotName(f.seams.Clock()), func(n string) bool {
		_, err := os.Stat(filepath.Join(dir, n))
		return err == nil
	})
	path := filepath.Join(dir, name)
	return path, atomicfile.WriteFile(dir, name, png, 0o644)
}

// shotName is the system screenshot's file name in the app's language.
func (f *Feature) shotName(t time.Time) string {
	l := f.host.Loc()
	return shotFileName(t, l.ShotFileNamePrefix(), l.ShotFileNameAt())
}

// shotTempDir is the folder copy's file URL lives in, under the system
// temporary directory. It is emptied at the start of each screenshot; the
// report and the gallery live beside it, not in it, and are never touched.
func shotTempDir() string {
	return filepath.Join(os.TempDir(), "rakko-shot", "clip")
}

// cleanShotTempDir empties the folder at the start of a session; a pinned
// screenshot keeps its own window and bytes, not a file.
func cleanShotTempDir() {
	dir := shotTempDir()
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	os.MkdirAll(dir, 0o700)
}

// shotClipboardData is what a screenshot copy offers: the picture and the
// file URL as two items, so an app that wants a picture gets one and Finder
// gets a file to paste.
func shotClipboardData(png []byte, path string) (transfer.Data, error) {
	files, err := transfer.FileData(path)
	if err != nil {
		return transfer.Data{}, err
	}
	items := append([]transfer.Item{transfer.NewItem(transfer.Bytes(transfer.PNG, png))}, files.Items()...)
	return transfer.New(items...), nil
}

// writeShotClipboard puts that data on the system pasteboard.
func writeShotClipboard(png []byte, path string) error {
	data, err := shotClipboardData(png, path)
	if err != nil {
		return err
	}
	return mygo.Clipboard.Write(data)
}
