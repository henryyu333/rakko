//go:build darwin

package capture

// Headless shots of the screenshot overlay and the pinned picture, for the
// design gallery. Run with RAKKO_SHOTS set to write them.

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

const gallerySeg = "capture"

// galleryShotImage is the wallpaper and a couple of windows the overlay
// screenshots: enough to read the veil, the selection and the highlight.
func galleryShotImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			i := y*img.Stride + x*4
			img.Pix[i] = uint8(32 + 70*x/max(w, 1))
			img.Pix[i+1] = uint8(52 + 50*y/max(h, 1))
			img.Pix[i+2] = uint8(96 + 60*x/max(w, 1))
			img.Pix[i+3] = 0xFF
		}
	}
	win := func(r image.Rectangle, top color.RGBA) {
		draw.Draw(img, r, &image.Uniform{color.RGBA{236, 238, 242, 255}}, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+28), &image.Uniform{top}, image.Point{}, draw.Src)
	}
	win(image.Rect(120, 90, 540, 390), color.RGBA{60, 66, 78, 255})
	win(image.Rect(500, 220, 800, 470), color.RGBA{80, 72, 90, 255})
	return img
}

// gallerySession is an overlay over a synthetic desktop, with no window
// and no real capture.
func gallerySession(t *testing.T, lang string, w, h int) *shotSession {
	t.Helper()
	f := shotSeams(t)
	f.host.(*testHost).loc = locales.In(lang)
	s := shotTestSession(t, f, mygo.Rectangle{Width: w, Height: h}, w, h)
	img := galleryShotImage(w, h)
	s.displays[0].img = img
	s.displays[0].bitmap = ui.NewBitmap(img)
	s.cursorDpy = 0
	return s
}

func TestGalleryScreenshotShots(t *testing.T) {
	if os.Getenv("RAKKO_SHOTS") == "" {
		t.Skip("set RAKKO_SHOTS to write the capture gallery shots")
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			// I5: window highlight and magnifier before a selection.
			s := gallerySession(t, lang, 900, 600)
			s.cursor = mygo.Point{X: 400, Y: 300}
			s.hover = mygo.Rectangle{X: 120, Y: 90, Width: 420, Height: 300}
			s.hoverOK = true
			saveTestShot(t, gallerySeg, "I5-"+lang+".png", galleryRender(s, lang, 900, 600))

			// I6: selection, annotations, property bar and toolbar.
			s = gallerySession(t, lang, 900, 600)
			s.cursor = mygo.Point{X: 520, Y: 350}
			s.hasSel = true
			s.sel = mygo.Rectangle{X: 250, Y: 150, Width: 420, Height: 260}
			s.tool = shotToolRect
			s.color = shotAnnotationColors[0]
			word := "截图说明"
			if lang != "zh-Hans" {
				word = "Screenshot note"
			}
			cells := map[[2]int]shotMosaicCell{}
			var mosaic []shotMosaicCell
			shotMosaicCells(s.displays[0].img, s.displays[0].shotTarget, shotMosaicBlockPixels(4), shotMosaicBrushRadius(4),
				mygo.Point{X: 300, Y: 378}, mygo.Point{X: 600, Y: 402},
				func(col, row int, cell shotMosaicCell) {
					if cells[[2]int{col, row}].rect.Width == 0 {
						cells[[2]int{col, row}] = cell
						mosaic = append(mosaic, cell)
					}
				})
			s.hist.annots = []shotAnnotation{
				{tool: shotToolRect, color: shotAnnotationColors[0], width: 4,
					a: mygo.Point{X: 280, Y: 190}, b: mygo.Point{X: 430, Y: 270}},
				{tool: shotToolArrow, color: shotAnnotationColors[1], width: 4,
					a: mygo.Point{X: 450, Y: 200}, b: mygo.Point{X: 620, Y: 270}},
				{tool: shotToolPen, color: shotAnnotationColors[3], width: 4,
					points: []mygo.Point{{X: 300, Y: 350}, {X: 340, Y: 330}, {X: 380, Y: 360}}},
				{tool: shotToolText, color: shotAnnotationColors[4], width: 4,
					a: mygo.Point{X: 290, Y: 300}, text: word},
				{tool: shotToolMosaic, color: shotAnnotationColors[0], width: 4, cells: mosaic},
				{tool: shotToolNumber, color: shotAnnotationColors[2], width: 2,
					a: mygo.Point{X: 630, Y: 380}, number: 1},
			}
			s.layoutBar()
			saveTestShot(t, gallerySeg, "I6-"+lang+".png", galleryRender(s, lang, 900, 600))

			// I8: text box while editing.
			s = gallerySession(t, lang, 900, 600)
			s.cursor = mygo.Point{X: 520, Y: 300}
			s.hasSel = true
			s.sel = mygo.Rectangle{X: 220, Y: 120, Width: 460, Height: 320}
			s.tool = shotToolText
			s.color = shotAnnotationColors[4]
			s.width = shotAnnotationWidths[1]
			text := "把首页卡片的间距改成 4pt，\n第二行继续折行显示。"
			if lang != "zh-Hans" {
				text = "Change the home cards' gap to 4pt,\nand let this second line wrap too."
			}
			s.text = &shotTextEdit{
				at: mygo.Point{X: 270, Y: 170}, width: 240,
				text: text, color: s.color, stroke: s.width, focus: true,
			}
			s.layoutBar()
			saveTestShot(t, gallerySeg, "I8-"+lang+".png", galleryRender(s, lang, 900, 600))

			// I9: finished text, wrapped, no frame.
			s = gallerySession(t, lang, 900, 600)
			s.cursor = mygo.Point{X: 760, Y: 520}
			s.hasSel = true
			s.sel = mygo.Rectangle{X: 220, Y: 120, Width: 460, Height: 320}
			s.tool = shotToolNone
			text = "截图里的多行文字\n按框宽自动折行，导出后没有边框。"
			if lang != "zh-Hans" {
				text = "Multi-line text in a screenshot\nwraps to its box and exports without a frame."
			}
			s.hist.annots = []shotAnnotation{
				{tool: shotToolText, color: shotAnnotationColors[4], width: 4,
					a: mygo.Point{X: 270, Y: 170}, boxW: 220, text: text},
				{tool: shotToolText, color: shotAnnotationColors[1], width: 7,
					a: mygo.Point{X: 270, Y: 280}, boxW: 260, text: "Second size\n24pt wraps too"},
			}
			s.layoutBar()
			saveTestShot(t, gallerySeg, "I9-"+lang+".png", galleryRender(s, lang, 900, 600))
		})
	}
}

// TestGalleryPinnedShot renders the pinned-picture window.
func TestGalleryPinnedShot(t *testing.T) {
	if os.Getenv("RAKKO_SHOTS") == "" {
		t.Skip("set RAKKO_SHOTS to write the capture gallery shots")
	}
	img := galleryShotImage(360, 240)
	p := &shotPin{bitmap: ui.NewBitmap(img), pixW: 360, pixH: 240}
	v := ui.NewTester(p.view, 360, 240) // dimensions are untyped constants
	v.SetLocale("zh-Hans")
	v.SetScale(2)
	v.Frame()
	v.Frame()
	saveTestShot(t, gallerySeg, "I7.png", v.Image())
}

// galleryRender frames the overlay through the shared gallery sizing.
func galleryRender(s *shotSession, lang string, w, h int) image.Image {
	v := ui.NewTester(func() { s.overlayView(0) }, float32(w), float32(h))
	v.SetLocale(lang)
	v.SetScale(2)
	v.Frame()
	v.Frame()
	return v.Image()
}
