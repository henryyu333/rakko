//go:build darwin

package shell

// The clipboard page's OCR reading: search hits, the hit snippet, and the
// 「识别文字并复制」 menu entry.

import (
	"strings"
	"testing"

	"rakko/internal/store"
)

// TestClipboardSearchHitsOCRText is the search side: an image whose
// recognized text contains the query is listed, before and after.
func TestClipboardSearchHitsOCRText(t *testing.T) {
	a, _, _ := ocrRakko(t, nil)
	it := addClipImage(t, a)
	p := &clipboardPage{host: a}
	a.search = "退货"
	if got := p.items(); len(got) != 0 {
		t.Fatalf("unrecognized image must not match: %v", got)
	}
	if err := a.store.SetOCR(it.ID, "请支持七天无理由退货 policy ABC"); err != nil {
		t.Fatal(err)
	}
	if got := p.items(); len(got) != 1 || got[0].ID != it.ID {
		t.Fatalf("OCR text must match the search: %v", got)
	}
	a.search = "POLICY" // case-insensitive on the stored text
	if got := p.items(); len(got) != 1 {
		t.Fatalf("matching is case-insensitive: %v", got)
	}
}

// TestRecognizeCopyMenuItem: the entry exists only for a single image,
// copies stored results without recognizing, and reports the rune count.
func TestRecognizeCopyMenuItem(t *testing.T) {
	a, f, rec := ocrRakko(t, nil)
	it := addClipImage(t, a)
	if err := a.store.SetOCR(it.ID, "已识别的文字"); err != nil {
		t.Fatal(err)
	}
	a.setTab(pageClipboard)
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	view.Frame()
	if err := view.RightClick(shownItemTitle(it)); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range view.Menu() {
		if l == "识别文字并复制" {
			found = true
		}
	}
	if !found {
		t.Fatalf("image row lacks the item: %v", view.Menu())
	}
	if err := view.ChooseMenuItem("识别文字并复制"); err != nil {
		t.Fatal(err)
	}
	if rec.text != "已识别的文字" {
		t.Fatalf("stored text should be copied, got %q", rec.text)
	}
	if !strings.Contains(a.status, "已复制识别出的文字 · 6 字") {
		t.Fatalf("toast: %q", a.status)
	}
	if f.Busy(it) {
		t.Fatal("a stored result must not start a worker")
	}
}

// TestRecognizeCopyMenuOnlyForImages: text rows do not offer the entry.
func TestRecognizeCopyMenuOnlyForImages(t *testing.T) {
	a, _, _ := ocrRakko(t, nil)
	if err := a.store.AddClipText("只是文字", "com.example.App"); err != nil {
		t.Fatal(err)
	}
	a.setTab(pageClipboard)
	view := newRealTester(a.view, float32(sheetW), float32(panelTestH))
	if err := view.RightClick("只是文字"); err != nil {
		t.Fatal(err)
	}
	for _, l := range view.Menu() {
		if l == "识别文字并复制" {
			t.Fatalf("a text row must not offer it: %v", view.Menu())
		}
	}
}

// TestOCRSearchMatchesFoldedText: the matcher and the snippet share one
// normalization, so a query with extra spaces hits the folded text and a
// snippet is always produced for a listed row.
func TestOCRSearchMatchesFoldedText(t *testing.T) {
	text := "货架 图片    文字"
	query := "图片    文字" // consecutive spaces in the query
	if !clipboardItemMatches(store.Item{Kind: store.KindImage, OCRDone: true, OCRText: text},
		strings.ToLower(query)) {
		t.Fatal("the matcher must fold whitespace like the snippet does")
	}
	// Extra spaces in the text fold to the query's single space too.
	if !clipboardItemMatches(store.Item{Kind: store.KindImage, OCRDone: true, OCRText: "货架 图片    文字"},
		"图片 文字") {
		t.Fatal("extra spaces in the recognized text must not break a plain query")
	}
	if clipboardItemMatches(store.Item{Kind: store.KindImage, OCRDone: true, OCRText: text},
		"不存在的内容") {
		t.Fatal("a miss must stay a miss")
	}
}

// TestOCRSearchFoldsNewlines: a stored newline or tab inside the recognized
// text folds to the single space a typed query uses, and a query with a
// newline or tab folds the same way.
func TestOCRSearchFoldsNewlines(t *testing.T) {
	text := "第一行\n第二行\t目标  文字"
	item := store.Item{Kind: store.KindImage, OCRDone: true, OCRText: text}
	for _, query := range []string{
		"第二行 目标 文字",
		"第二行\n目标  文字",
		"第一行 第二行\t目标",
	} {
		if !clipboardItemMatches(item, strings.ToLower(query)) {
			t.Fatalf("query %q did not match newline-folded OCR text", query)
		}
	}
	if clipboardItemMatches(item, "第一行 第三行") {
		t.Fatal("a newline fold must not join unrelated rows into a match")
	}
}

// TestOCRSearchMatchesPast180Runes: the matcher folds the whole recognized
// text; a hit after the first 180 runes is still listed. The notification
// oneLine truncation must never be used here.
func TestOCRSearchMatchesPast180Runes(t *testing.T) {
	text := strings.Repeat("前", 220) + "\n结尾关键词出现"
	item := store.Item{Kind: store.KindImage, OCRDone: true, OCRText: text}
	if !clipboardItemMatches(item, "结尾关键词") {
		t.Fatal("a match past the first 180 runes was cut off")
	}
	// A long query is folded in full too, not truncated at 180 runes.
	longQuery := strings.Repeat("前", 220) + "\n  结尾关键词"
	if !clipboardItemMatches(item, strings.ToLower(longQuery)) {
		t.Fatal("a long query past 180 runes did not match")
	}
	if clipboardItemMatches(item, strings.Repeat("前", 221)) {
		t.Fatal("a query longer than the matched run must not match")
	}
}
