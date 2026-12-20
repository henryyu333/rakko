package shell

// Note tests that cross a feature boundary: the tools page cards and the
// shell's hide/flush path. The note's own tests live in internal/app/note.

import (
	"os"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	"rakko/locales"
)

// TestNoteCardShape: the card is a widget with the 1 × 1 and 2 × 1 sizes,
// and a pinned note is wide because its body needs two columns.
func TestNoteCardShape(t *testing.T) {
	def := testToolCard("note")
	if def == nil || def.Kind != apptools.CardWidget {
		t.Fatalf("note card = %+v, want a widget", def)
	}
	sizes := testCardSizes("note")
	if len(sizes) != 2 || sizes[0] != [2]int{1, 1} || sizes[1] != [2]int{2, 1} {
		t.Fatalf("sizes = %v, want 1 × 1 then 2 × 1", sizes)
	}
	if !pinWide("note") {
		t.Fatal("the pinned note card is not wide")
	}
	for _, class := range []apptray.DropClass{apptray.ClassImages, apptray.ClassPDFs, apptray.ClassArchives, apptray.ClassMixed} {
		if def.Accepts != nil && def.Accepts(pageDropClass(class)) {
			t.Fatalf("the note card takes %v", class)
		}
	}
}

// TestNoteCardPreviewLines: the 2 × 1 card shows the heading and up to
// three preview lines; a pinned card shows the same shape even at one
// column. The 1 × 1 card is only the glyph and the name.
func TestNoteCardPreviewLines(t *testing.T) {
	a := &rakko{dataDir: t.TempDir()}
	n := a.noteSession()
	if n == nil {
		t.Fatal("no note session")
	}
	t.Cleanup(n.Shutdown)
	n.SeedText("# 周五发版前\n– 改 README 顶栏描述\n– 补 v1.13 截图\n– 问 Codex 额度\n– 第四行不该出现\n")

	draw := func(span int, surf apptools.Surface) *ui.Tester {
		h := float32(apptools.RowH(1))
		if surf == apptools.SurfaceDesktop {
			h = pinCardH
		}
		view := newRealTester(func() {
			card := ui.Column().Key("card").Style(s.Width(apptools.ColW(span)), s.Height(h), s.Radius(14), s.Background(fill1))
			a.noteBody(card, span, surf)
		}, 400, float32(int(h)+20))
		view.Frame()
		view.Frame()
		return view
	}

	wide := draw(2, apptools.SurfacePanel)
	if _, ok := wide.Find("周五发版前"); !ok {
		t.Fatal("the heading is not on the 2 × 1 card")
	}
	for _, line := range []string{"– 改 README 顶栏描述", "– 补 v1.13 截图", "– 问 Codex 额度"} {
		if _, ok := wide.Find(line); !ok {
			t.Fatalf("preview line %q missing", line)
		}
	}
	if _, ok := wide.Find("– 第四行不该出现"); ok {
		t.Fatal("the card shows a fourth preview line")
	}

	pinned := draw(1, apptools.SurfaceDesktop)
	if _, ok := pinned.Find("– 补 v1.13 截图"); !ok {
		t.Fatal("the pinned card does not show the preview")
	}

	narrow := draw(1, apptools.SurfacePanel)
	if _, ok := narrow.Find("– 补 v1.13 截图"); ok {
		t.Fatal("the 1 × 1 card shows preview lines")
	}
	// The card's accessible name is the heading, whatever the size.
	if got := a.noteLabel(locales.In("")); got != "周五发版前" {
		t.Fatalf("accessible name = %q, want the heading", got)
	}
}

// A hide lands the note window's draft even when the panel was already
// folded (opening the note folds it): the second hide must not skip it and
// leave the sentence only in memory.
func TestHideLandsNoteDraftWhenPanelAlreadyFolded(t *testing.T) {
	a := &rakko{dataDir: t.TempDir()}
	n := a.noteSession()
	if n == nil {
		t.Fatal("no note session")
	}
	t.Cleanup(n.Shutdown)
	n.SetDraft("# 面板早已收起，这句要落盘")
	a.hide(hidePassive) // already folded: nothing to fold
	got, err := os.ReadFile(n.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "# 面板早已收起，这句要落盘" {
		t.Fatalf("the folded panel's hide did not land the draft; disk holds %q", got)
	}
}
