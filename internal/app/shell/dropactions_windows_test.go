//go:build windows

package shell

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"

	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	"rakko/internal/settings"
	"rakko/internal/store"
)

func windowsDropRakko(t *testing.T) *rakko {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a := &rakko{
		store:    s,
		settings: settings.Default(),
		notchX:   870,
		notchY:   0,
		notchW:   180,
		notchH:   32,
		hasNotch: true,
		appNames: map[string]string{},
	}
	a.fileopsFeature()
	return a
}

const winDropTestH = sheetH + navGap + navH + 2

func TestWindowsDropZoneUsesHoverOfferFiles(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "sample.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := windowsDropRakko(t)
	a.dragging = true
	a.dragSerial = 1

	// Before any Offer arrives, Windows dragFiles stays nil.
	if got := a.trayFeature().DragFilesForTest(); got != nil {
		t.Fatalf("initial dragFiles = %#v; want nil", got)
	}

	// ui.DataDragOver delivers Offer.Files; mutating caller slice cannot corrupt rakko state.
	paths := []string{pdf}
	a.trayFeature().NoteHoverOffer(true, transfer.Offer{
		Formats: []transfer.Format{transfer.FileList},
		Files:   paths,
	})
	paths[0] = "mutated"
	if got := a.trayFeature().DragFilesForTest(); !slices.Equal(got, []string{pdf}) {
		t.Fatalf("dragFiles after Offer = %#v; want [%q]", got, pdf)
	}
	if known, count, files := a.trayFeature().HoverOfferForTest(); !known || count != 1 || !slices.Equal(files, []string{pdf}) {
		t.Fatalf("offer state: known=%v count=%d files=%v; want true, 1, [%q]", known, count, files, pdf)
	}

	// Render panel: shows PDF drop zone with 3 action cells and no nearby-share entry.
	a.visible = true
	view := newRealTester(a.view, float32(sheetW), float32(winDropTestH))
	for _, want := range []string{"投放", "1 个 PDF", "放入托盘", "转 Word", "每页存成图片", "打成 zip"} {
		if !view.HasText(want) {
			t.Fatalf("Windows PDF drop zone missing %q; texts=%v", want, view.Texts())
		}
	}
	for _, forbid := range []string{"附近共享", "隔空投送"} {
		if view.HasText(forbid) {
			t.Fatalf("Windows PDF drop zone must not show %q; texts=%v", forbid, view.Texts())
		}
	}

	// Hovering over child action cells causes root zone's over to become false;
	// cached Offer.Files must stay intact without incrementing hoverOfferCount.
	a.trayFeature().NoteHoverOffer(false, transfer.Offer{})
	if got := a.trayFeature().DragFilesForTest(); !slices.Equal(got, []string{pdf}) {
		t.Fatalf("after !over: files=%#v; want [%q]", got, pdf)
	}
	if _, count, _ := a.trayFeature().HoverOfferForTest(); count != 1 {
		t.Fatalf("after !over: count=%d; want 1", count)
	}

	// Tools page accepts the same offer paths to highlight matching action cards.
	a.dragOpenTools = true
	a.trayFeature().Snap(true)
	if a.trayFeature().ZoneOn() {
		t.Fatal("drop zone must stay hidden when dragOpenTools is true")
	}
	if n, class, live := a.DropSnapshot(); !live || n != 1 || class != apptools.DropPDFs {
		t.Fatalf("DropSnapshot = (%v, %d, %v); want (%v, 1, true)", class, n, live, apptray.ClassPDFs)
	}

	// New drag serial clears the previous drag's Offer.Files.
	a.dragSerial = 2
	a.trayFeature().NoteHoverOffer(false, transfer.Offer{})
	if known, count, _ := a.trayFeature().HoverOfferForTest(); known || a.trayFeature().DragFilesForTest() != nil || count != 0 {
		t.Fatalf("new dragSerial did not clear Offer state: known=%v files=%#v count=%d",
			known, a.trayFeature().DragFilesForTest(), count)
	}
}

func TestWindowsEdgeOpenDoesNotFlashTrayBeforeOffer(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := windowsDropRakko(t)
	a.dragging = true
	a.dragSerial = 4
	a.show(true) // edge-open before OLE DragEnter has delivered Offer.Files

	if !a.trayFeature().AwaitingHoverOffer(time.Now()) {
		t.Fatal("expected edge-open before Offer to wait briefly before drawing Tray")
	}
	view := newRealTester(a.view, float32(sheetW), float32(winDropTestH))
	if view.HasText("把文件拖到这里") || view.HasText("松开放入") || view.HasText("投放") {
		t.Fatalf("edge-open before Offer flashed unexpected UI: %v", view.Texts())
	}

	// Once OLE DragEnter delivers Offer.Files, the drop zone appears immediately.
	a.trayFeature().NoteHoverOffer(true, transfer.Offer{
		Formats: []transfer.Format{transfer.FileList},
		Files:   []string{pdf},
	})
	view.Frame()
	if !view.HasText("投放") || !view.HasText("1 个 PDF") {
		t.Fatalf("drop zone did not appear after Offer.Files arrived: %v", view.Texts())
	}
	if view.HasText("把文件拖到这里") {
		t.Fatalf("tray empty state lingered alongside drop zone: %v", view.Texts())
	}
}

func TestWindowsNonFileOfferAndTimeoutFallbackToTray(t *testing.T) {
	// Non-file OLE drag (Offer.Files == nil) resolves immediately to normal Tray page.
	a := windowsDropRakko(t)
	a.dragging = true
	a.dragSerial = 9
	a.show(true)
	a.trayFeature().NoteHoverOffer(true, transfer.Offer{Formats: []transfer.Format{transfer.Text}})
	if a.trayFeature().AwaitingHoverOffer(time.Now()) {
		t.Fatal("settled non-file offer should not keep waiting")
	}
	view := newRealTester(a.view, float32(sheetW), float32(winDropTestH))
	if view.HasText("投放") || !view.HasText("把文件拖到这里") {
		t.Fatalf("non-file offer did not fall back to tray: %v", view.Texts())
	}

	// If no OLE Offer arrives within dropOfferWaitGrace, fallback draws Tray cleanly.
	a2 := windowsDropRakko(t)
	a2.dragging = true
	a2.dragSerial = 10
	a2.show(true)
	a2.trayFeature().SetHoverWaitUntilForTest(time.Now().Add(-time.Millisecond))
	view2 := newRealTester(a2.view, float32(sheetW), float32(winDropTestH))
	if view2.HasText("投放") || !view2.HasText("把文件拖到这里") {
		t.Fatalf("expired offer wait did not fall back to tray: %v", view2.Texts())
	}
}
