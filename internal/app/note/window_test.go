package note

import (
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/textfit"
	"rakko/locales"
)

func TestNoteWindowOptionsAndRedCloseSaves(t *testing.T) {
	_, n := noteTestRakko(t)
	var gotOpts *mygo.WindowOptions
	n.seams.NewWindow = func(opts mygo.WindowOptions) *mygo.Window {
		copyOpts := opts
		gotOpts = &copyOpts
		return nil
	}
	n.seams.Show = func(*mygo.Window) {}
	n.seams.Activate = func() {}
	n.seams.Focus = func(*mygo.Window) {}

	n.SetFrame(mygo.Rectangle{X: 100, Y: 100, Width: Width, Height: Height})
	if !n.Open() {
		t.Fatal("n.open() returned false")
	}
	if gotOpts == nil {
		t.Fatal("the window seam was not called")
	}
	if gotOpts.TitleBarStyle != mygo.TitleBarHidden || gotOpts.HideWindowButtons {
		t.Fatalf("unexpected note title bar options: style=%v hide=%v", gotOpts.TitleBarStyle, gotOpts.HideWindowButtons)
	}
	if gotOpts.TrafficLightPosition == nil || gotOpts.TrafficLightPosition.X <= 0 || gotOpts.TrafficLightPosition.Y <= 0 {
		t.Fatalf("expected non-zero TrafficLightPosition, got %+v", gotOpts.TrafficLightPosition)
	}
	if !gotOpts.DisableFullScreen {
		t.Fatal("note window must disable full screen")
	}

	// Simulate window open + unsaved edit + system red close button (OnClose).
	n.win = &mygo.Window{}
	want := "# 红色按钮关窗\n保存这一句\n"
	n.SetDraft(want)
	n.onClose(nil)
	if n.win != nil {
		t.Fatal("n.win not cleared by onClose")
	}
	got, err := os.ReadFile(n.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("onClose saved %q, want %q", string(got), want)
	}
}

func TestNoteTitleBarClearance(t *testing.T) {
	l := locales.In("zh-Hans")

	t.Run("note", func(t *testing.T) {
		_, n := noteTestRakko(t)
		n.text.Set("# 便利贴标题\n正文\n")
		n.draft.Set(n.text.Peek())
		cases := []struct {
			name string
			w, h int
			bar  ui.TitleBar
		}{
			{"mac-windowed", Width, Height, ui.TitleBar{Height: 30, Left: 72, Bottom: 22}},
			{"windows-windowed", Width, Height, ui.TitleBar{Height: 32, Right: 138, Bottom: 32}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				v := ui.NewTester(n.noteView, float32(tc.w), float32(tc.h))
				v.SetLocale("zh-Hans")
				v.SetTitleBar(tc.bar)
				v.Frame()

				if _, ok := v.Find(l.NoteClose()); ok {
					t.Fatal("self-drawn note close button still exists")
				}
				titleRect, ok := v.Find("便利贴标题")
				if !ok {
					t.Fatal("note title missing")
				}
				if titleRect.X < tc.bar.Left {
					t.Fatalf("note title X=%.1f overlaps mac traffic lights Left=%.1f", titleRect.X, tc.bar.Left)
				}
				topRect, ok := v.Find(l.NoteKeepOnTop())
				if !ok {
					t.Fatal("note keep-on-top button missing")
				}
				if tc.bar.Right > 0 && topRect.X+topRect.W > float32(tc.w)-tc.bar.Right {
					t.Fatalf("note top button right=%.1f overlaps windows caption buttons left=%.1f",
						topRect.X+topRect.W, float32(tc.w)-tc.bar.Right)
				}
			})
		}
	})
}

func TestWindowsNoteLongTitleNotTruncated(t *testing.T) {
	oldFit := textfit.Issue
	var issues []string
	textfit.Issue = func(msg string) { issues = append(issues, msg) }
	t.Cleanup(func() { textfit.Issue = oldFit })

	_, n := noteTestRakko(t)
	title := "Windows 便利贴实测"
	n.text.Set("# " + title + "\n这是 Windows 320px 窗口长标题完整显示测试。\n")
	n.draft.Set(n.text.Peek())
	l := locales.In("zh-Hans")

	for _, tc := range []struct {
		name string
		bar  ui.TitleBar
	}{
		{"mac", ui.TitleBar{Height: 30, Left: 72, Bottom: 22}},
		{"windows", ui.TitleBar{Height: 32, Right: 138, Bottom: 32}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issues = nil
			v := ui.NewTester(n.noteView, Width, Height)
			v.SetLocale("zh-Hans")
			v.SetTitleBar(tc.bar)
			v.Frame()
			v.Frame()

			titleRect, ok := v.Find(title)
			if !ok {
				t.Fatalf("title %q missing; texts=%v", title, v.Texts())
			}
			revealRect, ok := v.Find(l10n.OSText(l.NoteReveal(), l.NoteRevealWin()))
			if !ok {
				t.Fatal("note reveal button missing")
			}
			if gap := revealRect.X - (titleRect.X + titleRect.W); gap < 6-0.5 {
				t.Fatalf("%s title touches reveal button: titleRight=%.1f revealX=%.1f gap=%.1f",
					tc.name, titleRect.X+titleRect.W, revealRect.X, gap)
			}
			if len(issues) > 0 {
				t.Fatalf("%s note title overflowed/truncated: %v", tc.name, issues)
			}
			saveTestShot(t, "seg2", "note-title-"+tc.name+".png", v.Image())
		})
	}
}

// TestNoteMinimumWidthKeepsItsHeading: Windows constrains the outer frame
// while drawing the caption buttons over the client, so the minimum adds
// their reserve — up to Width, the width a new note opens at. At that
// minimum the heading keeps room instead of being squeezed against the
// bar's own two buttons.
func TestNoteMinimumWidthKeepsItsHeading(t *testing.T) {
	if got := minWidth(false); got != MinWidth {
		t.Fatalf("macOS minimum = %d, want %d", got, MinWidth)
	}
	// A note is born at Width, so its minimum may not be wider than that:
	// the window would land wider than the frame it was centered in.
	if got := minWidth(true); got != Width {
		t.Fatalf("Windows minimum = %d, want %d", got, Width)
	}
	_, n := noteTestRakko(t)
	title := "Windows 便利贴最小宽度"
	n.text.Set("# " + title + "\n正文\n")
	n.draft.Set(n.text.Peek())
	v := ui.NewTester(n.noteView, float32(minWidth(true)), Height)
	v.SetLocale("zh-Hans")
	v.SetTitleBar(ui.TitleBar{Height: 32, Right: 138, Bottom: 32})
	v.Frame()
	v.Frame()
	rect, ok := v.Find(title)
	if !ok {
		t.Fatalf("title %q missing; texts=%v", title, v.Texts())
	}
	// The caption reserve and the bar's own two buttons leave the heading
	// 110pt of the 320pt window: enough for the fitted title to stay
	// legible, which is what makes the reserve affordable here.
	if rect.W < 110 {
		t.Fatalf("heading is %.1fpt wide at the Windows minimum, want at least 110", rect.W)
	}
}
