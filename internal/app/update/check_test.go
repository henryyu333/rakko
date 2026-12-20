package update

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
)

func TestUpdateAutoInstallCheckRenderDarkAndLight(t *testing.T) {
	shotDir := os.Getenv("RAKKO_UPDATE_SHOT_DIR")
	cases := []struct {
		name string
		dark bool
	}{
		{"dark", true},
		{"light", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := updateRakko()
			f.th().settings = settings.Settings{Language: "zh-Hans", UpdateAutoInstall: true}
			f.SetFixtureForTest(Fixture{
				Stage: StageFound,
				Offer: "1.18.4",
				Notes: "### 新增\n- 支持自定义活跃显示器与顶边阻挡。\n- 修复若干界面细节。",
			})
			w, h := f.SizeForTest()
			tester := ui.NewTester(f.ViewForTest, float32(w), float32(h))
			tester.SetLocale("zh-Hans")
			tester.SetScale(2)
			tester.SetDark(tc.dark)
			tester.Frame()
			tester.Frame()

			img := tester.Image()
			if img == nil {
				t.Fatal("rendered image is nil")
			}

			// Verify white checkmark pixels span the 16x16 blue box cleanly
			// in both dark and light appearances (not cropped to top-left corner).
			box, ok := tester.Find(f.host.Loc().UpdateAutoInstallRow())
			if !ok {
				t.Fatal("auto-install checkbox element not found")
			}
			whiteCount := 0
			minX, maxX := img.Bounds().Dx(), 0
			minY, maxY := img.Bounds().Dy(), 0
			x0 := max(0, int(box.X*2))
			y0 := max(0, int(box.Y*2))
			x1 := min(img.Bounds().Dx(), int((box.X+20)*2))
			y1 := min(img.Bounds().Dy(), int((box.Y+box.H)*2))
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					c := img.RGBAAt(x, y)
					if c.R > 240 && c.G > 240 && c.B > 240 {
						whiteCount++
						if x < minX {
							minX = x
						}
						if x > maxX {
							maxX = x
						}
						if y < minY {
							minY = y
						}
						if y > maxY {
							maxY = y
						}
					}
				}
			}
			if whiteCount < 40 || (maxX-minX) < 12 || (maxY-minY) < 10 {
				t.Fatalf("%s white checkmark pixels=%d span=(%d x %d); want full 16x16 checkmark", tc.name, whiteCount, maxX-minX, maxY-minY)
			}

			if shotDir != "" {
				if err := os.MkdirAll(shotDir, 0o755); err != nil {
					t.Fatal(err)
				}
				out := filepath.Join(shotDir, "update-check-"+tc.name+".png")
				f, err := os.Create(out)
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, img); err != nil {
					_ = f.Close()
					t.Fatal(err)
				}
				_ = f.Close()
			}
		})
	}
}

// A release-notes heading keeps the body line box (12pt × 1.6 = 19.2pt)
// while its run draws at the heading size, so the notes below it keep
// their height and baseline.
func TestUpdateNotesHeadingsKeepTheBodyLineBox(t *testing.T) {
	f := updateRakko()
	f.th().settings = settings.Settings{Language: "zh-Hans"}
	f.SetFixtureForTest(Fixture{Stage: StageFound, Offer: "1.14.0", Notes: "### Heading row\n\nBody row"})
	w, h := f.SizeForTest()
	tester := ui.NewTester(f.ViewForTest, float32(w), float32(h))
	tester.SetLocale("zh-Hans")
	tester.Frame()
	tester.Frame()
	head, ok := tester.Find("Heading row")
	if !ok {
		t.Fatalf("heading missing; texts=%v", tester.Texts())
	}
	if math.Abs(float64(head.H)-19.2) > 0.05 {
		t.Fatalf("heading row height = %.2fpt, want the body line box 19.2pt", head.H)
	}
	body, ok := tester.Find("Body row")
	if !ok {
		t.Fatalf("body missing; texts=%v", tester.Texts())
	}
	// Heading bottom spacing is 0.4em = 4.8pt after its 19.2pt row.
	if got := body.Y - head.Y; math.Abs(float64(got)-24.0) > 0.25 {
		t.Fatalf("body starts %.2fpt below the heading, want 24pt (19.2 line + 4.8 gap)", got)
	}
}
