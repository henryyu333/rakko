// Package filekind names the file kinds Rakko recognises by extension:
// the pictures its converter reads, the archives its extractor takes, and
// whether a stored item is one of them. The tray, the file operations, the
// tool cards, the home page and search all decide the same way.
package filekind

import (
	"path/filepath"
	"strings"

	"rakko/internal/store"
)

// ImageExts are the file extensions the converter accepts as images:
// what ImageIO reads on every supported macOS.
var ImageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".heic": true, ".heif": true,
	".webp": true, ".tif": true, ".tiff": true, ".gif": true, ".bmp": true, ".avif": true,
}

// IsImagePath reports a path with an image extension the converter reads.
func IsImagePath(path string) bool { return ImageExts[strings.ToLower(filepath.Ext(path))] }

// Convertible reports whether item is an image the converter can read: a
// screenshot or clipboard image, or an image file that is still there.
func Convertible(item store.Item) bool {
	switch {
	case item.Missing:
		return false
	case item.Kind == store.KindImage:
		return true
	case item.Kind == store.KindFile:
		return IsImagePath(item.Path)
	}
	return false
}

// IsPDF reports whether item is a PDF file that is still there; PDFs
// convert to Word (their text) and to images (one per page).
func IsPDF(item store.Item) bool {
	return item.Kind == store.KindFile && !item.Missing && strings.EqualFold(filepath.Ext(item.Path), ".pdf")
}

// ArchiveExt recognizes the archive filename extensions extraction
// supports: zips, the tar family, and 7z / rar (Finder's own archiver
// reads none of the last two).
func ArchiveExt(path string) string {
	lower := strings.ToLower(filepath.Base(path))
	for _, ext := range []string{".tar.gz", ".tar.bz2", ".tar.xz"} {
		if strings.HasSuffix(lower, ext) {
			return ext
		}
	}
	switch filepath.Ext(lower) {
	case ".zip", ".tar", ".tgz", ".tbz", ".tbz2", ".txz", ".7z", ".rar":
		return filepath.Ext(lower)
	}
	return ""
}
