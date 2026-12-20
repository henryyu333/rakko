package shell

// Whiteboard tests that cross a feature boundary: the tools page card, the
// home action and settings shortcut, and the shell behaviors that read the
// board window. The whiteboard's own tests live in internal/app/board.

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	appboard "rakko/internal/app/board"
	appnote "rakko/internal/app/note"
	appprefs "rakko/internal/app/prefs"
	apptools "rakko/internal/app/tools"
	"rakko/internal/board/doc"
	"rakko/internal/board/geo"
	"rakko/internal/layout"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

func TestBoardRakkoEntriesAndShortcut(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	a := &rakko{
		dataDir:  dir,
		store:    st,
		settings: settings.Default(),
		appNames: map[string]string{},
	}

	// 1. Tool card catalog entry.
	def := testToolCard("board")
	if def == nil {
		t.Fatal("board card missing from toolCatalog")
	}
	if got := def.Title(locales.In("zh-Hans")); got != "白板" {
		t.Fatalf("zh-Hans card name = %q", got)
	}
	if got := def.Title(locales.In("en")); got != "Whiteboard" {
		t.Fatalf("en card name = %q", got)
	}
	if sizes := testCardSizes("board"); !slices.Equal(sizes, [][2]int{{1, 1}, {2, 1}}) {
		t.Fatalf("testCardSizes(board) = %v", sizes)
	}

	// 2. Home search "新建白板" action.
	a.homeQuery = "新建白板"
	hits := a.computeHomeHits()
	foundAction := false
	for _, h := range hits {
		if h.group == a.appLoc().HomeGroupActions() && h.title == a.appLoc().HomeActionNewBoard() {
			foundAction = true
			break
		}
	}
	if !foundAction {
		t.Fatalf("homeHits(%q) missing %q action: %+v", a.homeQuery, a.appLoc().HomeActionNewBoard(), hits)
	}

	// 3. Settings shortcut defaults to empty and maps to Settings.Shortcuts.Board.
	if defAcc := settings.Default().Shortcuts.Board; defAcc != "" {
		t.Fatalf("default Board shortcut = %q, want empty", defAcc)
	}
	if appprefs.ShortcutBoard.Field(&a.settings.Shortcuts) != &a.settings.Shortcuts.Board {
		t.Fatal("appprefs.ShortcutBoard.field mismatch")
	}
	if a.ShortcutAction(appprefs.ShortcutBoard) == nil {
		t.Fatal("appprefs.ShortcutBoard action is nil")
	}

	// 4. Settings Shortcuts page displays the New Board shortcut row.
	a.prefsFeature().SetPage(appprefs.PageShortcuts)
	sv := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
	sv.SetLocale("zh-Hans")
	sv.Frame()
	for range 30 {
		sv.Scroll(ui.Point{X: appprefs.DefaultWidth / 2, Y: float32(appprefs.DefaultHeight) / 2}, 0, 400)
		sv.Frame()
	}
	if !sv.HasText(a.appLoc().SettingsShortcutNewBoard()) {
		t.Fatalf("settings shortcuts page missing %q; texts=%v", a.appLoc().SettingsShortcutNewBoard(), sv.Texts())
	}
}

func TestRakkoHideDoesNotInterruptBoardInlineEdit(t *testing.T) {
	a := &rakko{dataDir: t.TempDir()}
	b := a.boardSession()
	if b == nil {
		t.Fatal("no board session")
	}
	id := b.Editor().CreateNote(geo.V(100, 100), "")
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	b.Editor().StartEditing(id)
	b.Editor().EditText = "刘海收起不能打断"
	b.Editor().EditChanged()
	a.visible = true

	a.hide(hidePassive)

	if b.Editor().Editing != id {
		t.Fatalf("rakko.hide interrupted board inline edit: Editing=%q, want %q", b.Editor().Editing, id)
	}
	if err := b.WaitSaves(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(b.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "刘海收起不能打断") {
		t.Fatal("rakko.hide did not trigger non-interrupting save of inline edit")
	}
}

func TestKeysAreOursWhileBoardOrNoteOpen(t *testing.T) {
	oldReg, oldUnreg := launchSeams.RegisterKey, launchSeams.UnregisterKey
	oldActive, oldActivate := launchSeams.AppIsActive, launchSeams.ActivateApp
	var held map[string]bool
	held = map[string]bool{}
	launchSeams.RegisterKey = func(key string, _ func()) error {
		held[key] = true
		return nil
	}
	launchSeams.UnregisterKey = func(key string) {
		delete(held, key)
	}
	launchSeams.AppIsActive = func() bool { return false }
	launchSeams.ActivateApp = func(int) bool { return false }
	t.Cleanup(func() {
		launchSeams.RegisterKey, launchSeams.UnregisterKey = oldReg, oldUnreg
		launchSeams.AppIsActive, launchSeams.ActivateApp = oldActive, oldActivate
	})

	a := &rakko{dataDir: t.TempDir(), settings: settings.Default()}
	if !a.keysAreOurs() {
		t.Fatal("idle rakko should own keys")
	}
	a.holdKeys()
	if !a.escHeld || !a.spaceHeld {
		t.Fatalf("holdKeys did not grab keys: esc=%v space=%v", a.escHeld, a.spaceHeld)
	}

	// A note window of its own takes Esc and Space.
	n, err := appnote.NewWithSeams(a, launchSeams.NoteSeams())
	if err != nil || n == nil {
		t.Fatalf("note session: %v, %v", n, err)
	}
	t.Cleanup(n.Shutdown)
	a.note = n
	setFeatureWindow(t, n, true)
	if a.keysAreOurs() {
		t.Fatal("an open note window let the shell keep the global keys")
	}
	a.holdKeys()
	if a.escHeld || a.spaceHeld || len(held) != 0 {
		t.Fatalf("an open note window kept the global keys: esc=%v space=%v held=%v", a.escHeld, a.spaceHeld, held)
	}
	setFeatureWindow(t, n, false)
	if !a.keysAreOurs() {
		t.Fatal("closing the note did not return the keys to the shell")
	}

	// The same holds for the whiteboard.
	b, err := appboard.New(a)
	if err != nil || b == nil {
		t.Fatalf("board session: %v, %v", b, err)
	}
	t.Cleanup(func() { _ = b.Shutdown() })
	a.board = b
	setFeatureWindow(t, b, true)
	if a.keysAreOurs() {
		t.Fatal("an open whiteboard window let the shell keep the global keys")
	}
	a.holdKeys()
	if a.escHeld || a.spaceHeld || len(held) != 0 {
		t.Fatalf("an open whiteboard window kept the global keys: esc=%v space=%v held=%v", a.escHeld, a.spaceHeld, held)
	}
	setFeatureWindow(t, b, false)
	if !a.keysAreOurs() {
		t.Fatal("closing the whiteboard did not return the keys to the shell")
	}
}

// setFeatureWindow marks a feature's floating window open or closed without
// a window server: the shell's keysAreOurs reads exactly that field.
func setFeatureWindow(t *testing.T, feature any, open bool) {
	t.Helper()
	v := reflect.ValueOf(feature).Elem().FieldByName("win")
	if !v.IsValid() {
		t.Fatalf("%T has no window field", feature)
	}
	dst := reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	if open {
		dst.Set(reflect.ValueOf(&mygo.Window{}))
	} else {
		dst.Set(reflect.Zero(v.Type()))
	}
}

func saveTestShot(t *testing.T, seg, name string, img image.Image) {
	t.Helper()
	root := os.Getenv("RAKKO_SHOTS")
	if root == "" {
		return
	}
	dir := filepath.Join(root, seg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestBoardCardReadsMetaWithoutOpeningBoard(t *testing.T) {
	dir := t.TempDir()
	st, err := doc.Open(dir, "Board")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := st.Read()
	d.Name = "元数据白板"
	shape := doc.NewShape("shape:a", doc.TypeGeo)
	shape.Parent = d.ActivePage
	d.Shapes[shape.ID] = shape
	if err := st.Write(d); err != nil {
		t.Fatal(err)
	}
	a := &rakko{dataDir: dir, settings: settings.Default(),
		appNames: map[string]string{}}
	view := newRealTester(func() {
		a.toolsPage().Card(layout.Card{ID: "board", Span: 2}, apptools.SurfacePanel)
	}, 320, 240)
	view.SetLocale("zh-Hans")
	view.Frame()
	view.Frame()
	if a.board != nil {
		t.Fatal("rendering toolCard(board) parsed the whole board")
	}
	if _, ok := view.Find("元数据白板"); !ok {
		t.Fatalf("board card title missing from toolCard; texts=%v", view.Texts())
	}

	// The card in every form the design uses, for the screenshot record.
	if os.Getenv("RAKKO_SHOTS") != "" {
		cardView := newRealTester(func() {
			ui.Column().Key("board-cards-demo").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12), s.Background(surface)).Children(func() {
				ui.Row().Style(s.Gap(12)).Children(func() {
					a.toolsPage().Card(layout.Card{ID: "board", Span: 1, Rows: 1}, apptools.SurfacePanel, "p1").Style(s.Width(apptools.ColW(1))).Style(s.Height(84))
					a.toolsPage().Card(layout.Card{ID: "board", Span: 2, Rows: 1}, apptools.SurfacePanel, "p2").Style(s.Width(apptools.ColW(2))).Style(s.Height(84))
				})
				a.toolsPage().Card(layout.Card{ID: "board", Span: 2, Rows: 1}, apptools.SurfaceDesktop, "desk").Style(s.Width(pinCardW2)).Style(s.Height(84))
			})
		}, 420, 230)
		cardView.SetLocale("zh-Hans")
		cardView.Frame()
		cardView.Frame()
		saveTestShot(t, "seg1", "tools-card-board.png", cardView.Image())
	}
}
