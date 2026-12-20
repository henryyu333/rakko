package board

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/geo"
	"rakko/locales"
)

func TestBoardWindowOptionsAndRedCloseSaves(t *testing.T) {
	_, b := boardTestRakko(t)
	var gotOpts *mygo.WindowOptions
	b.seams.NewWindow = func(opts mygo.WindowOptions) *mygo.Window {
		copyOpts := opts
		gotOpts = &copyOpts
		return nil
	}
	b.seams.Show = func(*mygo.Window) {}
	b.seams.Activate = func() {}
	b.seams.Focus = func(*mygo.Window) {}

	b.SetFrame(mygo.Rectangle{X: 100, Y: 100, Width: boardW, Height: boardH})
	if !b.Open() {
		t.Fatal("b.Open() returned false")
	}
	if gotOpts == nil {
		t.Fatal("boardNewWindow was not called")
	}
	if gotOpts.TitleBarStyle != mygo.TitleBarHidden || gotOpts.HideWindowButtons {
		t.Fatalf("unexpected board title bar options: style=%v hide=%v", gotOpts.TitleBarStyle, gotOpts.HideWindowButtons)
	}
	if gotOpts.TrafficLightPosition == nil || gotOpts.TrafficLightPosition.X <= 0 || gotOpts.TrafficLightPosition.Y <= 0 {
		t.Fatalf("expected non-zero TrafficLightPosition, got %+v", gotOpts.TrafficLightPosition)
	}
	if gotOpts.DisableFullScreen {
		t.Fatal("board window must allow full screen")
	}

	// Simulate window open + active inline text edit + pending board rename + system red close (OnClose).
	id := b.Editor().CreateText(geo.V(120, 120), "初始")
	b.Editor().StartEditing(id)
	b.Editor().EditText = "红按钮保存"
	b.Editor().EditChanged()
	b.renaming = true
	b.renameDraft = "验收白板"

	b.win = &mygo.Window{}
	b.onClose(nil)
	if b.win != nil {
		t.Fatal("b.win not cleared by onClose")
	}
	if len(b.bitmaps) != 0 {
		t.Fatalf("onClose kept %d bitmaps", len(b.bitmaps))
	}

	reloaded, err := b.Store().Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Name != "验收白板" {
		t.Fatalf("reloaded board name = %q, want 验收白板", reloaded.Name)
	}
	sh := reloaded.Shapes[id]
	if sh == nil || sh.Type != doc.TypeText || sh.Text != "红按钮保存" {
		t.Fatalf("reloaded text shape = %+v, want 红按钮保存", sh)
	}
}
func TestBoardTitleBarClearance(t *testing.T) {
	l := locales.In("zh-Hans")
	t.Run("board", func(t *testing.T) {
		_, b := boardTestRakko(t)
		cases := []struct {
			name string
			w, h int
			bar  ui.TitleBar
		}{
			{"mac-windowed", 1040, 680, ui.TitleBar{Height: 30, Left: 72, Bottom: 22}},
			{"mac-half-tiled", 720, 900, ui.TitleBar{Height: 30, Left: 72, Bottom: 22}},
			{"mac-fullscreen", 1440, 900, ui.TitleBar{}},
			{"windows-windowed", 1040, 680, ui.TitleBar{Height: 32, Right: 138, Bottom: 32}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				v := ui.NewTester(b.boardView, float32(tc.w), float32(tc.h))
				v.SetLocale("zh-Hans")
				v.SetTitleBar(tc.bar)
				v.Frame()

				if _, ok := v.Find("board-close"); ok {
					t.Fatal("self-drawn board close button still exists")
				}
				titleRect, ok := v.Find(b.currentTitle(l))
				if !ok {
					t.Fatal("board title button missing")
				}
				if titleRect.X < tc.bar.Left {
					t.Fatalf("board title X=%.1f overlaps mac traffic lights Left=%.1f", titleRect.X, tc.bar.Left)
				}
				topRect, ok := v.Find(l.BoardKeepOnTop())
				if !ok {
					t.Fatal("board keep-on-top button missing")
				}
				if tc.bar.Right > 0 && topRect.X+topRect.W > float32(tc.w)-tc.bar.Right {
					t.Fatalf("board top button right=%.1f overlaps windows caption buttons left=%.1f",
						topRect.X+topRect.W, float32(tc.w)-tc.bar.Right)
				}
				if b.stageRect.W != float32(tc.w) {
					t.Fatalf("stageRect.W=%.1f, want %d immediately on resize", b.stageRect.W, tc.w)
				}
			})
		}
	})
}

// TestBoardFocusExitClearsWindowsCaption: the Exit Focus pill sits where
// the Windows caption buttons are drawn (the client area's right edge), so
// it must keep to their left; the Mac pill stays at its 16pt margin.
func TestBoardFocusExitClearsWindowsCaption(t *testing.T) {
	l := locales.In("zh-Hans")
	for _, tc := range []struct {
		name string
		w    int
		bar  ui.TitleBar
	}{
		{"mac", 1040, ui.TitleBar{Height: 30, Left: 72, Bottom: 22}},
		{"windows", 1040, ui.TitleBar{Height: 32, Right: 138, Bottom: 32}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, b := boardTestRakko(t)
			b.focusMode = true
			v := ui.NewTester(b.boardView, float32(tc.w), 680)
			v.SetLocale("zh-Hans")
			v.SetTitleBar(tc.bar)
			v.Frame()
			v.Frame()
			rect, ok := v.Find(l.BoardFocusExit())
			if !ok {
				t.Fatalf("exit focus pill missing; texts=%v", v.Texts())
			}
			right := rect.X + rect.W
			if tc.bar.Right > 0 {
				if left := float32(tc.w) - tc.bar.Right; right > left {
					t.Fatalf("pill right=%.1f runs under the caption buttons at %.1f", right, left)
				}
			} else if want := float32(tc.w) - 16; right > want+0.5 {
				t.Fatalf("Mac pill right=%.1f, want %.1f", right, want)
			}
		})
	}
}
