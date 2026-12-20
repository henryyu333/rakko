package fileops

// The system calls the file operations make. New fills them with the real
// implementations; a headless test replaces the ones it must fake so no
// ImageIO, PDF, OCR, archive tool or user file is touched.

import (
	"image"

	"github.com/egoist/mygo"

	"rakko/internal/docx"
	"rakko/internal/platform"
)

// Seams are the OS calls behind conversion, extraction, thumbnails and the
// rename window.
type Seams struct {
	ConvertImage  func(src, dst string, format platform.ImageFormat) error
	ResizeImage   func(src, dst string, format platform.ImageFormat, px int) error
	ImagesToPDF   func(srcs []string, dst string) error
	RecognizeText func(src string) ([]string, error)
	ImageSize     func(src string) (int, int, error)

	PDFPageCount  func(src string) (int, error)
	PDFText       func(src string) ([][]string, error)
	RenderPDFPage func(src string, page int, dst string, format platform.ImageFormat) error

	WriteDocx      func(dst string, paragraphs []string, pic *docx.Picture) error
	WriteDocxPages func(dst string, pages [][]string) error

	FitImage   func(src, dst string, format platform.ImageFormat, limit int64) (bool, error)
	ImageAlpha func(src string) (bool, error)

	Work     func(func())
	Dispatch func(func())

	FreeSpace func(dir string) (int64, error)
	// RunBsdtar runs the platform's archive tool; stage is the folder the
	// extraction writes into ("" for a listing), whose growth counts as
	// progress, and canceled reports the user cancel and stops the tool.
	RunBsdtar func(args []string, stage string, canceled func() bool) ([]byte, error)

	FileIcon  func(path string, size int) []byte
	Thumbnail func(path string, px int) (*image.RGBA, error)

	// Rename window calls.
	NewWindow func(opts mygo.WindowOptions) *mygo.Window
	Show      func(*mygo.Window)
	Focus     func(*mygo.Window)
	Activate  func()
	NoReplace func(src, dst string) error
}

// DefaultSeams is the real OS seam set. The app's headless tests take it and
// replace the calls they must fake.
func DefaultSeams() Seams {
	return Seams{
		ConvertImage:   platform.ConvertImage,
		ResizeImage:    platform.ResizeImage,
		ImagesToPDF:    platform.ImagesToPDF,
		RecognizeText:  platform.RecognizeText,
		ImageSize:      platform.ImageSize,
		PDFPageCount:   platform.PDFPageCount,
		PDFText:        platform.PDFText,
		RenderPDFPage:  platform.RenderPDFPage,
		WriteDocx:      docx.Write,
		WriteDocxPages: docx.WritePages,
		FitImage:       platform.FitImage,
		ImageAlpha:     platform.ImageAlpha,
		Work:           func(fn func()) { go fn() },
		Dispatch:       mygo.RunOnMain,
		FreeSpace:      platform.FreeSpace,
		RunBsdtar: func(args []string, stage string, canceled func() bool) ([]byte, error) {
			return platform.ExtractWithSystemTool(args, stage, canceled)
		},
		FileIcon:  platform.FileIcon,
		Thumbnail: platform.Thumbnail,
		NewWindow: func(opts mygo.WindowOptions) *mygo.Window { return mygo.NewWindow(opts) },
		Show:      func(w *mygo.Window) { w.Show() },
		Focus:     func(w *mygo.Window) { w.Focus() },
		Activate:  platform.ActivateSelf,
		NoReplace: platform.RenameNoReplace,
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.ConvertImage == nil {
		s.ConvertImage = d.ConvertImage
	}
	if s.ResizeImage == nil {
		s.ResizeImage = d.ResizeImage
	}
	if s.ImagesToPDF == nil {
		s.ImagesToPDF = d.ImagesToPDF
	}
	if s.RecognizeText == nil {
		s.RecognizeText = d.RecognizeText
	}
	if s.ImageSize == nil {
		s.ImageSize = d.ImageSize
	}
	if s.PDFPageCount == nil {
		s.PDFPageCount = d.PDFPageCount
	}
	if s.PDFText == nil {
		s.PDFText = d.PDFText
	}
	if s.RenderPDFPage == nil {
		s.RenderPDFPage = d.RenderPDFPage
	}
	if s.WriteDocx == nil {
		s.WriteDocx = d.WriteDocx
	}
	if s.WriteDocxPages == nil {
		s.WriteDocxPages = d.WriteDocxPages
	}
	if s.FitImage == nil {
		s.FitImage = d.FitImage
	}
	if s.ImageAlpha == nil {
		s.ImageAlpha = d.ImageAlpha
	}
	if s.Work == nil {
		s.Work = d.Work
	}
	if s.Dispatch == nil {
		s.Dispatch = d.Dispatch
	}
	if s.FreeSpace == nil {
		s.FreeSpace = d.FreeSpace
	}
	if s.RunBsdtar == nil {
		s.RunBsdtar = d.RunBsdtar
	}
	if s.FileIcon == nil {
		s.FileIcon = d.FileIcon
	}
	if s.Thumbnail == nil {
		s.Thumbnail = d.Thumbnail
	}
	if s.NewWindow == nil {
		s.NewWindow = d.NewWindow
	}
	if s.Show == nil {
		s.Show = d.Show
	}
	if s.Focus == nil {
		s.Focus = d.Focus
	}
	if s.Activate == nil {
		s.Activate = d.Activate
	}
	if s.NoReplace == nil {
		s.NoReplace = d.NoReplace
	}
	return s
}
