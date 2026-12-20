package filekind

import (
	"testing"

	"rakko/internal/store"
)

func TestIsImagePath(t *testing.T) {
	for _, tt := range []struct {
		path string
		want bool
	}{
		{"/tmp/a.jpg", true},
		{"/tmp/A.JPEG", true},
		{"/tmp/a.HEIC", true},
		{"/tmp/a.webp", true},
		{"/tmp/a.tiff", true},
		{"/tmp/a.gif", true},
		{"/tmp/a.bmp", true},
		{"/tmp/a.avif", true},
		{"/tmp/a.txt", false},
		{"/tmp/a", false},
		{"/tmp/a.jpg.txt", false},
	} {
		if got := IsImagePath(tt.path); got != tt.want {
			t.Errorf("IsImagePath(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestConvertible(t *testing.T) {
	for _, tt := range []struct {
		name string
		item store.Item
		want bool
	}{
		{"clipboard image", store.Item{Kind: store.KindImage, Path: "/tmp/a.heic"}, true},
		{"missing image", store.Item{Kind: store.KindImage, Missing: true}, false},
		{"image file", store.Item{Kind: store.KindFile, Path: "/tmp/a.PNG"}, true},
		{"other file", store.Item{Kind: store.KindFile, Path: "/tmp/a.txt"}, false},
		{"missing image file", store.Item{Kind: store.KindFile, Path: "/tmp/a.png", Missing: true}, false},
		{"text", store.Item{Kind: store.KindText, Path: "/tmp/a.png"}, false},
	} {
		if got := Convertible(tt.item); got != tt.want {
			t.Errorf("%s: Convertible(%+v) = %v, want %v", tt.name, tt.item, got, tt.want)
		}
	}
}

func TestIsPDF(t *testing.T) {
	for _, tt := range []struct {
		name string
		item store.Item
		want bool
	}{
		{"pdf file", store.Item{Kind: store.KindFile, Path: "/tmp/a.PDF"}, true},
		{"missing pdf", store.Item{Kind: store.KindFile, Path: "/tmp/a.pdf", Missing: true}, false},
		{"image pdf", store.Item{Kind: store.KindImage, Path: "/tmp/a.pdf"}, false},
		{"not a pdf", store.Item{Kind: store.KindFile, Path: "/tmp/a.pdf.txt"}, false},
	} {
		if got := IsPDF(tt.item); got != tt.want {
			t.Errorf("%s: IsPDF(%+v) = %v, want %v", tt.name, tt.item, got, tt.want)
		}
	}
}

func TestArchiveExt(t *testing.T) {
	for _, tt := range []struct {
		path string
		want string
	}{
		{"/tmp/A.ZIP", ".zip"},
		{"/tmp/a.tar", ".tar"},
		{"/tmp/a.TAR.GZ", ".tar.gz"},
		{"/tmp/a.tar.bz2", ".tar.bz2"},
		{"/tmp/a.tar.xz", ".tar.xz"},
		{"/tmp/a.tgz", ".tgz"},
		{"/tmp/a.tbz", ".tbz"},
		{"/tmp/a.tbz2", ".tbz2"},
		{"/tmp/a.txz", ".txz"},
		{"/tmp/a.7z", ".7z"},
		{"/tmp/a.rar", ".rar"},
		{"/tmp/a.gz", ""},
		{"/tmp/a.zip.txt", ""},
		{"/tmp/a", ""},
	} {
		if got := ArchiveExt(tt.path); got != tt.want {
			t.Errorf("ArchiveExt(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
