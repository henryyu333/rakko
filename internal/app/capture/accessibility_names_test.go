package capture

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/locales"
)

func TestScreenshotToolbarAccessibleNames(t *testing.T) {
	bounds := mygo.Rectangle{X: 0, Y: 0, Width: 1200, Height: 800}
	sel := mygo.Rectangle{X: 300, Y: 200, Width: 400, Height: 240}
	d := &shotDisplay{shotTarget: shotTarget{ID: 1, Bounds: bounds, Scale: 1}}
	f, _ := testFeature(t)
	s := &shotSession{
		f:        f,
		displays: []*shotDisplay{d},
		hasSel:   true,
		sel:      sel,
		tool:     shotToolRect,
		color:    shotAnnotationColors[0],
		width:    shotAnnotationWidths[0],
		bar:      shotToolbarLayout(sel, bounds, shotToolRect),
	}

	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			l := locales.In(lang)
			view := ui.NewTester(func() {
				s.buildBar(d)
			}, float32(bounds.Width), float32(bounds.Height))
			view.SetLocale(lang)
			view.Frame()
			view.Frame()

			want := []string{
				l.ShotToolRect(), l.ShotToolArrow(), l.ShotToolPen(),
				l.ShotToolMosaic(), l.ShotToolText(), l.ShotToolNumber(),
				l.ShotActionUndo(), l.ShotActionRedo(), l.ShotActionOCR(),
				l.ShotActionPin(), l.ShotActionSave(), l.ShotActionCancel(),
				l.ShotCopyButton(),
				l.ShotColorRed(), l.ShotColorYellow(), l.ShotColorGreen(),
				l.ShotColorBlue(), l.ShotColorWhite(),
				l.ShotWidthThin(), l.ShotWidthMedium(), l.ShotWidthThick(),
			}
			for _, name := range want {
				if _, ok := view.AccessByRole(ui.RoleButton, name); !ok {
					t.Errorf("locale %s: missing screenshot toolbar button with accessible name %q", lang, name)
				}
			}
		})
	}
}
