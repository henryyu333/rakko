//go:build darwin

package shell

// Desktop-pin regressions for the unified tools grid: 放回刘海 returning a
// card to its place after a restart, and a pinned widget's content never
// being clipped by a narrow pin window.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
	"rakko/internal/settings"
	"rakko/internal/store"
)

// pinCanvasDrag stubs the seams a grid drag-out needs: the display set,
// the window opener, and a release point on the desktop, clear of the
// panel and of both snap edges.
func pinCanvasDrag(t *testing.T) {
	t.Helper()
	withPinDisplays(t, pinTestDisplays)
	oldOpen, oldCursor := launchSeams.PinOpenWindow, launchSeams.CursorPoint
	launchSeams.PinOpenWindow = func(*pinItem) {}
	launchSeams.CursorPoint = func() mygo.Point { return mygo.Point{X: 1400, Y: 500} }
	t.Cleanup(func() { launchSeams.PinOpenWindow, launchSeams.CursorPoint = oldOpen, oldCursor })
}

// pinFixture fills the tray and clipboard the widget cards read.
func pinFixture(t *testing.T, a *rakko) {
	t.Helper()
	a.store.Items = append(a.store.Items,
		store.Item{ID: "r1", Kind: store.KindFile, Path: filepath.Join(t.TempDir(), "alpha.png")},
		store.Item{ID: "r2", Kind: store.KindFile, Path: filepath.Join(t.TempDir(), "bravo.pdf")},
		store.Item{ID: "r3", Kind: store.KindFile, Path: filepath.Join(t.TempDir(), "charlie.txt")},
		store.Item{ID: "c1", Kind: store.KindText, Text: "剪贴板里的一段很长的文字", Source: store.SourceClipboard},
	)
}

// dropPin drags one card out of the panel and returns the rakko and the pin
// it created. The release point is on the desktop, outside the panel box.
func dropPin(t *testing.T, id string, size ...int) (*rakko, *pinItem) {
	t.Helper()
	a, _ := musicRakko(t)
	pinFixture(t, a)
	a.x, a.y = 400, 0
	a.frame = mygo.Rectangle{X: a.x, Y: a.y, Width: sheetW, Height: sheetH}
	a.setTab(pageTools)
	if len(size) == 2 {
		// The card may be catalogue-only in a fresh layout (the default
		// grid keeps five cards): add it at the size under test.
		a.mutateTools(func(l *layout.Layout) {
			l.AddCardSize(id, size[0], size[1])
			l.SetCardSize(id, size[0], size[1])
		})
	}
	p := a.toolsPage()
	p.EditingMode = true
	d := &apptools.Press{ID: id, Dragging: true, GrabDX: 10, GrabDY: 10, PX: 60, PY: 1200}
	p.DropAt(d, mygo.Point{X: 60, Y: 1200}, time.Time{})
	if len(a.pins) != 1 || a.pins[0].cardID != id {
		t.Fatalf("drag-out did not pin %s: %+v", id, a.pins)
	}
	return a, a.pins[0]
}

// TestPinKeepsCardAcrossRestart: the pinned card leaves the grid and goes
// back to it after a restart, with its own size.
func TestPinKeepsCardAcrossRestart(t *testing.T) {
	pinCanvasDrag(t)
	a, _ := dropPin(t, "playing")
	if _, ok := cardByID(a.toolsLayout().Cards, "playing"); ok {
		t.Fatal("the pinned card stayed in the grid")
	}
	raw, err := os.ReadFile(filepath.Join(a.dataDir, layout.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"id": "playing"`) {
		t.Fatalf("layout.json does not record the pin:\n%s", raw)
	}

	b := &rakko{dataDir: a.dataDir, settings: a.settings}
	b.pinRestore()
	if len(b.pins) != 1 {
		t.Fatalf("restore lost the pin: %+v", b.pins)
	}
	if !b.unpin(b.pins[0], true) {
		t.Fatal("放回刘海 failed after the restart")
	}
	got, ok := cardByID(b.toolsLayout().Cards, "playing")
	if !ok || got.Cols() != 2 || got.Height() != 2 {
		t.Fatalf("放回刘海 restored %+v, want playing 2×2", got)
	}
}

// TestPinWithoutSlotReturnsToTheGrid: a pin saved without a slot goes back
// to the end of the grid at the card's own size.
func TestPinWithoutSlotReturnsToTheGrid(t *testing.T) {
	pinCanvasDrag(t)
	a := &rakko{dataDir: t.TempDir()}
	a.mutateTools(func(l *layout.Layout) {
		l.Cards = []layout.Card{{ID: "playing", Span: 2, Rows: 2}}
		l.AddPin(layout.Pin{ID: "note", Span: 2, Rows: 1, Display: "1"})
	})
	a.pinRestore()
	if len(a.pins) != 1 {
		t.Fatalf("restore lost the pin: %+v", a.pins)
	}
	if !a.unpin(a.pins[0], true) {
		t.Fatal("放回刘海 failed")
	}
	got, ok := cardByID(a.toolsLayout().Cards, "note")
	if !ok || got.Cols() != 2 || got.Height() != 1 {
		t.Fatalf("note returned as %+v, want 2×1", got)
	}
}

// pinLine is one word a pinned card draws: the font it uses, or a minimum
// box for a control whose label is not drawn.
type pinLine struct {
	text   string
	size   float32
	weight int
	min    float32
}

// pinLines lists what each widget's desktop card must show whole. The
// 1 × 1 AI 用量 card is the ring alone, so the only string it carries is
// its accessible name — which is also its hover tip.
func pinLines(a *rakko, id string, span int) []pinLine {
	switch id {
	case "playing":
		lines := []pinLine{{text: "座右铭", size: 12, weight: 600},
			{text: "上一首", min: 15}, {text: "播放", min: 15}, {text: "下一首", min: 15}}
		if st, ok := a.playerWidget().Track(); ok {
			if meta := a.playerWidget().CardMeta(st); meta != "" {
				lines = append(lines, pinLine{text: meta, size: 10})
			}
		}
		return lines
	case "awake":
		if span < 2 {
			// The 1 × 1 widget carries no name (v2 §2): the ring and the
			// main value are the whole card, and the name lives in the
			// accessible label.
			return []pinLine{{text: "关", min: 1}}
		}
		return []pinLine{{text: "保持唤醒", size: 12, weight: 600}, {text: "关", min: 1}}
	case "usage":
		if span < 2 {
			return []pinLine{{text: "AI 用量 · 暂无数据", min: 1}}
		}
		return []pinLine{{text: "AI 用量", size: 12, weight: 600}, {text: "暂无数据", size: 10}}
	}
	return nil
}

// measureCardText is the natural width of one line at its font.
func measureCardText(t *testing.T, text string, size float32, weight int) float32 {
	t.Helper()
	var w float32
	view := newRealTester(func() {
		c := ui.Current()
		w = c.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(s.Weight(weight))), 0).Width
	}, 400, 100)
	view.Frame()
	return w
}

// pinClipped renders the card body a pin window shows at width w and
// returns what does not fit whole.
func pinClipped(t *testing.T, a *rakko, id string, span int, w float32) []string {
	t.Helper()
	view := newRealTester(func() {
		a.toolsPage().Card(layout.Card{ID: id, Span: span}, apptools.SurfaceDesktop).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(int(w)), float32(pinCardH))
	var bad []string
	for _, line := range pinLines(a, id, span) {
		r, ok := view.Find(line.text)
		if !ok {
			bad = append(bad, fmt.Sprintf("%q is not drawn", line.text))
			continue
		}
		need := line.min
		if need == 0 {
			need = measureCardText(t, line.text, line.size, line.weight)
		}
		if r.W+0.5 < need {
			bad = append(bad, fmt.Sprintf("%q is %.1fpt of %.1fpt", line.text, r.W, need))
		}
	}
	return bad
}

// TestPinnedWidgetContentIsWhole: a widget pinned from the grid draws its
// whole body inside the pin window at every size it can have.
func TestPinnedWidgetContentIsWhole(t *testing.T) {
	pinCanvasDrag(t)
	for _, id := range []string{"playing", "awake", "usage"} {
		for _, size := range testCardSizes(id) {
			name := fmt.Sprintf("%s %dx%d", id, size[0], size[1])
			t.Run(name, func(t *testing.T) {
				// The card is really set to this size in the grid: its
				// desktop window follows the widget's rule, not the grid
				// column count.
				a, it := dropPin(t, id, size[0], size[1])
				span := it.span
				if want := pinCardWidth(id, size[0]); it.cardW != want {
					t.Fatalf("%s at %dx%d pins %dpt wide, want %d", id, size[0], size[1], it.cardW, want)
				}
				if bad := pinClipped(t, a, id, span, float32(it.cardW)); len(bad) > 0 {
					t.Fatalf("the %dpt pinned card cuts its content: %s", it.cardW, strings.Join(bad, "; "))
				}
			})
		}
	}

	// The wide widgets keep their wide pin windows (DESIGN.md 桌面固定);
	// their two-column form must stay whole.
	a, _ := musicRakko(t)
	pinFixture(t, a)
	for _, id := range []string{"playing"} {
		if bad := pinClipped(t, a, id, 2, pinCardW2); len(bad) > 0 {
			t.Errorf("%s is cut in a two-column pin: %s", id, strings.Join(bad, "; "))
		}
	}
	for _, id := range []string{"awake", "usage"} {
		if bad := pinClipped(t, a, id, 1, pinCardW); len(bad) > 0 {
			t.Errorf("%s does not fit a one-column pin: %s", id, strings.Join(bad, "; "))
		}
	}
}

// TestRetiredRecentAndClipDropOnLoadAndPinRestore verifies that an upgraded
// layout.json containing retired recent/clip cards or pins loads with no error,
// leaves no blank grid hole, and creates no desktop pin windows for them.
func TestRetiredRecentAndClipDropOnLoadAndPinRestore(t *testing.T) {
	pinCanvasDrag(t)
	dir := t.TempDir()
	old := `{
  "version": 2,
  "cards": [
    {"id": "playing", "span": 2, "rows": 2},
    {"id": "recent", "span": 2, "rows": 1},
    {"id": "awake", "span": 1, "rows": 1},
    {"id": "clip", "span": 2, "rows": 1},
    {"id": "ocr", "span": 1, "rows": 1},
    {"id": "zip", "span": 1, "rows": 1}
  ],
  "pins": [
    {"id": "recent", "span": 2, "rows": 1, "display": "1"},
    {"id": "clip", "span": 2, "rows": 1, "display": "1"},
    {"id": "note", "span": 2, "rows": 1, "display": "1"}
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, layout.FileName), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	a := &rakko{dataDir: dir}
	a.settings = settings.Default()
	l := a.toolsLayout()
	if a.toolsLayBroken {
		t.Fatal("layout load marked toolsLayBroken on retired recent/clip entries")
	}
	var gotCards []string
	for _, c := range l.Cards {
		gotCards = append(gotCards, c.ID)
	}
	if !slices.Equal(gotCards, []string{"playing", "awake", "ocr", "zip"}) {
		t.Fatalf("loaded cards = %v, want [playing awake ocr zip]", gotCards)
	}
	g := apptools.GridFor(l.Cards, a.inactiveWidget, 0)
	if len(g.Cells) != 4 {
		t.Fatalf("grid cells = %d, want 4 without holes", len(g.Cells))
	}
	if g.Cells[0].ID != "playing" || g.Cells[1].ID != "awake" || g.Cells[2].ID != "ocr" || g.Cells[3].ID != "zip" {
		t.Fatalf("unexpected packed cells: %+v", g.Cells)
	}

	a.pinRestore()
	if len(a.pins) != 1 || a.pins[0].cardID != "note" {
		t.Fatalf("restored pins = %+v, want only note", a.pins)
	}
	if testToolCard("recent") != nil || testToolCard("clip") != nil {
		t.Fatal("retired recent/clip cards still in catalog")
	}
}
