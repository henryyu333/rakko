package photo

// EXIF orientation is applied to small images and to sub-images of a larger
// decode: the second case used to read before the pixel buffer.

import (
	"image"
	"image/color"
	"testing"
)

// expectedSource is the source pixel a destination pixel shows for EXIF
// orientation o (the standard's definition, not the loop's arithmetic).
func expectedSource(o, dx, dy, w, h int) (int, int) {
	switch o {
	case 2:
		return w - 1 - dx, dy
	case 3:
		return w - 1 - dx, h - 1 - dy
	case 4:
		return dx, h - 1 - dy
	case 5:
		return dy, dx
	case 6:
		return dy, h - 1 - dx
	case 7:
		return w - 1 - dy, h - 1 - dx
	case 8:
		return w - 1 - dy, dx
	}
	return dx, dy
}

func orientationSource() *image.NRGBA {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for y := range 2 {
		for x := range 3 {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(10 + x*40), G: uint8(20 + y*60), B: uint8(30 + x + y*3), A: 255})
		}
	}
	return src
}

func TestOrientAppliesEveryExifDirection(t *testing.T) {
	src := orientationSource()
	for o := 2; o <= 8; o++ {
		out := Orient(src, o)
		w, h := 3, 2
		if o >= 5 {
			w, h = 2, 3
		}
		if out.Bounds().Dx() != w || out.Bounds().Dy() != h {
			t.Fatalf("orientation %d: bounds %v, want %dx%d", o, out.Bounds(), w, h)
		}
		for y := range h {
			for x := range w {
				sx, sy := expectedSource(o, x, y, 3, 2)
				if got, want := out.NRGBAAt(x, y), src.NRGBAAt(sx, sy); got != want {
					t.Fatalf("orientation %d: dest(%d,%d) = %v, want src(%d,%d) = %v", o, x, y, got, sx, sy, want)
				}
			}
		}
	}
	if out := Orient(src, 1); out != src {
		t.Fatal("orientation 1 copied the image instead of returning it")
	}
}

// A sub-image starts at a non-zero point in its parent; the rotation must
// read through that origin instead of before the buffer.
func TestOrientHandlesASubImage(t *testing.T) {
	parent := image.NewNRGBA(image.Rect(0, 0, 5, 5))
	for y := range 5 {
		for x := range 5 {
			parent.SetNRGBA(x, y, color.NRGBA{R: uint8(10 + x*20), G: uint8(10 + y*20), B: 5, A: 255})
		}
	}
	rect := image.Rect(1, 2, 4, 4) // 3×2
	src := parent.SubImage(rect).(*image.NRGBA)
	for o := 2; o <= 8; o++ {
		out := Orient(src, o)
		w, h := 3, 2
		if o >= 5 {
			w, h = 2, 3
		}
		for y := range h {
			for x := range w {
				sx, sy := expectedSource(o, x, y, 3, 2)
				want := parent.NRGBAAt(rect.Min.X+sx, rect.Min.Y+sy)
				if got := out.NRGBAAt(x, y); got != want {
					t.Fatalf("orientation %d: dest(%d,%d) = %v, want %v", o, x, y, got, want)
				}
			}
		}
	}
}
