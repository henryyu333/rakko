//go:build darwin

package shell

// Regression: recognized text was copied to the system clipboard but never
// recorded, because every copy went through copyText (which skips the
// clipboard watcher so re-copying a row does not duplicate it). Recognized
// text is new content: it must land at the front of the clipboard page with
// 「框选文字」 as its source. Each of the three OCR entries is driven here
// through its own seam; no screen capture runs.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	appcapture "rakko/internal/app/capture"
	"rakko/internal/store"
)

// ocrRakko builds a clipboard-page rakko with a capture feature whose
// recognition runs inline against a real temporary store.
func ocrRakko(t *testing.T, mutate func(*appcapture.Seams)) (*rakko, *appcapture.Feature, *recordClip) {
	t.Helper()
	a, _, rec := clipRakko(t)
	f := captureTestFeature(t, a, mutate)
	return a, f, rec
}

// addClipImage records a valid clipboard image and returns the row.
func addClipImage(t *testing.T, a *rakko) store.Item {
	t.Helper()
	if err := a.store.AddClipImage(testPNG(t), "com.example.Shot"); err != nil {
		t.Fatal(err)
	}
	return a.store.Items[0]
}

// ocrRow asserts the newest store item is the recognized text, captured
// from Rakko's own recognition.
func ocrRow(t *testing.T, a *rakko, want string) store.Item {
	t.Helper()
	if len(a.store.Items) == 0 {
		t.Fatal("no item recorded for the recognized text")
	}
	it := a.store.Items[0]
	if it.Kind != store.KindText || it.Text != want {
		t.Fatalf("newest item = %q (%v), want the recognized text", it.Text, it.Kind)
	}
	if it.Source != store.SourceClipboard {
		t.Fatalf("recognized text source = %q, want the clipboard page's %q", it.Source, store.SourceClipboard)
	}
	if it.SourceApp != store.SourceOCR {
		t.Fatalf("recognized text source app = %q, want the recognition marker %q", it.SourceApp, store.SourceOCR)
	}
	return it
}

// ocrRowShown asserts the clipboard page draws the row with 「框选文字」 as
// its source, never a raw bundle id.
func ocrRowShown(t *testing.T, a *rakko, want string) {
	t.Helper()
	a.setTab(pageClipboard)
	view := ui.NewTester(a.view, sheetW, panelTestH)
	view.Frame()
	if !view.HasText("框选文字") {
		t.Fatalf("clipboard page does not name the source 框选文字; texts=%v", view.Texts())
	}
	if want != "" && !view.HasText(firstLine(want)) {
		t.Fatalf("recognized row %q missing from the clipboard page; texts=%v", want, view.Texts())
	}
	for _, text := range view.Texts() {
		if text == store.SourceOCR {
			t.Fatalf("clipboard page shows the raw source marker %q", store.SourceOCR)
		}
	}
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

// ⌃⌥O / 菜单 / 工具页卡片 all end in finishScreenOCR: the recognized text
// goes on the clipboard and into the clipboard page.
func TestScreenOCRRecordsRecognizedText(t *testing.T) {
	a, f, rec := ocrRakko(t, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) { return []string{"会议纪要", "第二阶段"}, nil }
	})
	f.StartScreenOCR()
	want := "会议纪要\n第二阶段"
	if rec.text != want {
		t.Fatalf("clipboard got %q", rec.text)
	}
	if a.status != "已复制识别出的文字 · 9 字" {
		t.Fatalf("status = %q", a.status)
	}
	ocrRow(t, a, want)
	ocrRowShown(t, a, want)
}

// Dragging an image onto the 框选文字 card runs copyDroppedText.
func TestDroppedImageOCRRecordsRecognizedText(t *testing.T) {
	a, f, rec := ocrRakko(t, func(s *appcapture.Seams) {
		s.OCRRecognize = func(string) ([]string, error) { return []string{"截图里的字"}, nil }
	})
	img := filepath.Join(t.TempDir(), "shot.png")
	writePixelPNG(t, img)
	f.CopyDroppedText([]string{img})
	if rec.text != "截图里的字" {
		t.Fatalf("clipboard got %q", rec.text)
	}
	if f.Scanning() {
		t.Fatal("batch still marked busy")
	}
	ocrRow(t, a, "截图里的字")
	ocrRowShown(t, a, "截图里的字")
}

// 右键图片「识别文字并复制」 runs copyRecognizedText.
func TestRecognizeAndCopyRecordsRecognizedText(t *testing.T) {
	lines := []string{"发票号码", "A-1024"}
	a, f, rec := ocrRakko(t, func(s *appcapture.Seams) {
		s.OCRRecognize = func(string) ([]string, error) { return lines, nil }
	})
	item := addClipImage(t, a)
	f.CopyRecognizedText(item)
	want := "发票号码\nA-1024"
	if rec.text != want {
		t.Fatalf("clipboard got %q", rec.text)
	}
	if a.status != "已复制识别出的文字 · 11 字" {
		t.Fatalf("status = %q", a.status)
	}
	ocrRow(t, a, want)
	ocrRowShown(t, a, want)
}

// Copying an existing row still records nothing: the recognized row's own
// 复制 goes through copyText, so the list neither grows nor reorders.
func TestCopyingAnExistingRowAddsNoRecord(t *testing.T) {
	a, _, rec := ocrRakko(t, nil)
	if _, err := a.CopyOCRText("已有的识别结果"); err != nil {
		t.Fatal(err)
	}
	it := ocrRow(t, a, "已有的识别结果")
	before := len(a.store.Items)
	if !a.copyItem(it) {
		t.Fatal("copying the recorded row failed")
	}
	if rec.text != it.Text {
		t.Fatalf("clipboard got %q, want %q", rec.text, it.Text)
	}
	if after := len(a.store.Items); after != before {
		t.Fatalf("re-copying a row recorded it again: %d -> %d items", before, after)
	}
	if got := a.store.Items[0].ID; got != it.ID {
		t.Fatal("re-copying a row reordered the list")
	}
}

// Recognizing the same text again follows AddClipText's rule: one row,
// moved to the front.
func TestRecognizedTextDedupsLikeAClipboardCapture(t *testing.T) {
	a, _, _ := ocrRakko(t, nil)
	if err := a.store.AddClipText("另一条", "com.example.App"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CopyOCRText("重复的识别结果"); err != nil {
		t.Fatal(err)
	}
	if err := a.store.AddClipText("另一条", "com.example.App"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CopyOCRText("重复的识别结果"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range a.store.Items {
		if it.Kind == store.KindText && it.Text == "重复的识别结果" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("recognized text stored %d times, want the one deduped row", n)
	}
	if got := a.store.Items[0].Text; got != "重复的识别结果" {
		t.Fatalf("newest row = %q, want the re-recognized text moved to the front", got)
	}
	if got := a.store.Items[0].SourceApp; got != store.SourceOCR {
		t.Fatalf("deduped row source app = %q, want %q", got, store.SourceOCR)
	}
}

// breakStoreSave makes the store's Save fail for the rest of the test: the
// data directory goes read-only, so a new row cannot be persisted. The
// directory is writable again before the test's own cleanups run.
func breakStoreSave(t *testing.T, a *rakko) {
	t.Helper()
	if err := os.Chmod(a.dataDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(a.dataDir, 0o755); err != nil {
			t.Errorf("restore %s: %v", a.dataDir, err)
		}
	})
}

// assertOCRRecordFailure asserts the user is told the copy worked and the
// clipboard-page record did not — with the error dot — instead of the
// success line, and that no half-written row was kept.
func assertOCRRecordFailure(t *testing.T, a *rakko) {
	t.Helper()
	const want = "已复制，但没能记进剪贴板页："
	if !strings.Contains(a.status, want) {
		t.Fatalf("status = %q, want the record-failure line %q", a.status, want)
	}
	if a.statusKind != statusErr {
		t.Fatalf("status kind = %d, want the error kind (%d)", a.statusKind, statusErr)
	}
	for _, it := range a.store.Items {
		if it.SourceApp == store.SourceOCR {
			t.Fatalf("a row whose record failed was kept: %+v", it)
		}
	}
}

// A record that cannot be saved must not be reported as success: the
// success line 「已复制识别出的文字 · N 字」 covered the failure, so the
// user believed the text was in the clipboard page when it was not.
func TestScreenOCRRecordFailureIsReported(t *testing.T) {
	a, f, rec := ocrRakko(t, func(s *appcapture.Seams) {
		s.OCRPreflight = func() bool { return true }
		s.OCRCapture = func(path string) error { writePixelPNG(t, path); return nil }
		s.OCRRecognize = func(string) ([]string, error) { return []string{"会议纪要"}, nil }
	})
	breakStoreSave(t, a)
	f.StartScreenOCR()
	if rec.text != "会议纪要" {
		t.Fatalf("the clipboard write was skipped: got %q", rec.text)
	}
	assertOCRRecordFailure(t, a)
}

// Same for a batch dropped on the 框选文字 card.
func TestDroppedImageRecordFailureIsReported(t *testing.T) {
	a, f, rec := ocrRakko(t, func(s *appcapture.Seams) {
		s.OCRRecognize = func(string) ([]string, error) { return []string{"截图里的字"}, nil }
	})
	img := filepath.Join(t.TempDir(), "shot.png")
	writePixelPNG(t, img)
	breakStoreSave(t, a)
	f.CopyDroppedText([]string{img})
	if rec.text != "截图里的字" {
		t.Fatalf("the clipboard write was skipped: got %q", rec.text)
	}
	assertOCRRecordFailure(t, a)
}

// And for 右键「识别文字并复制」 on an image row. The item's result is
// already stored (the common repeat case), so the failure here can only
// be the clipboard-page record — a first-time recognition would fail on
// its own result write before the copy is reached.
func TestRecognizeAndCopyRecordFailureIsReported(t *testing.T) {
	a, f, rec := ocrRakko(t, nil)
	item := addClipImage(t, a)
	if err := a.store.SetOCR(item.ID, "发票号码"); err != nil {
		t.Fatal(err)
	}
	item = a.store.Items[0]
	breakStoreSave(t, a)
	f.CopyRecognizedText(item)
	if rec.text != "发票号码" {
		t.Fatalf("the clipboard write was skipped: got %q", rec.text)
	}
	assertOCRRecordFailure(t, a)
}

// The two clipboard source markers are written into state.json; they may
// never drift.
func TestClipboardSourceMarkersStayStable(t *testing.T) {
	if store.SourceOCR != "shelf:ocr" {
		t.Fatalf("OCR marker = %q, want shelf:ocr", store.SourceOCR)
	}
	if store.SourceShot != "shelf:shot" {
		t.Fatalf("screenshot marker = %q, want shelf:shot", store.SourceShot)
	}
}

// A copied screenshot records Rakko's own marker, which the clipboard row
// depends on.
func TestScreenshotRecordUsesStableSource(t *testing.T) {
	a, _, _ := ocrRakko(t, nil)
	a.RecordClipImage(testPNG(t))
	if len(a.store.Items) == 0 {
		t.Fatal("no screenshot row recorded")
	}
	it := a.store.Items[0]
	if it.Kind != store.KindImage || it.Source != store.SourceClipboard {
		t.Fatalf("screenshot row = %+v", it)
	}
	if it.SourceApp != "shelf:shot" {
		t.Fatalf("screenshot source app = %q, want the stable shelf:shot", it.SourceApp)
	}
}
