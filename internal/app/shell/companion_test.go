//go:build darwin

package shell

// The support line in both places: the home page's milestone week and the
// 关于 page's sentence and button. Rendering is headless; the page's clock,
// the data folder and the bookmark are the real ones, only the start date
// is chosen by the test.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	appcompanion "rakko/internal/app/companion"
	appprefs "rakko/internal/app/prefs"
	"rakko/internal/companion"
)

// companionFor seeds a data directory with a start that makes today day.
func companionFor(t *testing.T, dir string, day int, clicked bool) *companion.Store {
	t.Helper()
	s, err := companion.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(time.Now().AddDate(0, 0, -(day - 1))); err != nil {
		t.Fatal(err)
	}
	if clicked {
		if err := s.MarkClicked(); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// homeWithCompanion is the idle home page on one chosen day.
func homeWithCompanion(t *testing.T, day int, clicked bool) (*rakko, *ui.Tester) {
	t.Helper()
	a, view, _ := homeRakko(t, nil)
	a.companion = companionFor(t, a.dataDir, day, clicked)
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	return a, view
}

// TestHomeCompanionWindows checks the seven-day window on both sides of
// every milestone: the line appears on the milestone and its six
// following days and nowhere else.
func TestHomeCompanionWindows(t *testing.T) {
	cases := []struct {
		day       int
		milestone int // 0 when hidden
	}{
		{1, 0}, {29, 0}, {30, 30}, {36, 30}, {37, 0},
		{100, 100}, {106, 100}, {107, 0},
		{365, 365}, {371, 365}, {372, 0},
		{730, 730}, {736, 730}, {737, 0},
	}
	for _, c := range cases {
		_, view := homeWithCompanion(t, c.day, false)
		texts := strings.Join(view.Texts(), " | ")
		if c.milestone == 0 {
			if strings.Contains(texts, "已陪伴你") {
				t.Errorf("day %d shows a support line: %s", c.day, texts)
			}
			continue
		}
		days := fmt.Sprintf("Rakko 已陪伴你 %d 天", c.day)
		if !view.HasText(days) || !view.HasText("请我喝杯咖啡") {
			t.Errorf("day %d lacks %q and the ask; texts %s", c.day, days, texts)
		}
	}
}

// TestHomeCompanionThanksAfterClick says one click ends the asking: the
// line stays for the window but only says thank you.
func TestHomeCompanionThanksAfterClick(t *testing.T) {
	_, view := homeWithCompanion(t, 100, true)
	if !view.HasText("Rakko 已陪伴你 100 天") || !view.HasText("感谢你的支持") {
		t.Fatalf("clicked line lacks the days and thanks; texts %v", view.Texts())
	}
	if view.HasText("请我喝杯咖啡") {
		t.Fatalf("clicked line still asks; texts %v", view.Texts())
	}
}

// TestHomeCompanionClickOpensAndRemembers clicks the line, then reopens the
// file as a later launch would.
func TestHomeCompanionClickOpensAndRemembers(t *testing.T) {
	var opened []string
	oldExternal := launchSeams.OpenExternal
	launchSeams.OpenExternal = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { launchSeams.OpenExternal = oldExternal })

	a, view := homeWithCompanion(t, 100, false)
	label := "Rakko 已陪伴你 100 天 · 请我喝杯咖啡"
	if err := view.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	if len(opened) != 1 || opened[0] != appcompanion.SupportURL {
		t.Fatalf("opened %v, want %q", opened, appcompanion.SupportURL)
	}
	if !a.companion.Clicked() {
		t.Fatal("the click was not remembered in memory")
	}
	again, err := companion.Open(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Clicked() {
		t.Fatal("a later launch would ask again")
	}
	view.Frame()
	view.Frame()
	if view.HasText("请我喝杯咖啡") || !view.HasText("感谢你的支持") {
		t.Fatalf("the line did not switch to thanks; texts %v", view.Texts())
	}
}

// TestHomeCompanionTakesTheLastLine checks the three-line rule: with an
// agent turn, tray files and keep awake already on the page, the support
// line takes keep awake's place.
func TestHomeCompanionTakesTheLastLine(t *testing.T) {
	c := homeShots["zh"]
	a, view, _ := homeShotAgent(t, c)
	// homeShotAgent already has an agent turn and two tray files; add the
	// third resident line, keep awake.
	seededAwake(a, time.Hour, time.Now().Add(42*time.Minute))
	a.companion = companionFor(t, a.dataDir, 30, false)
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	texts := strings.Join(view.Texts(), " | ")
	for _, want := range []string{
		fmt.Sprintf("Codex 正在：%s", c.tasks[0]),
		"托盘里 2 个文件",
		"Rakko 已陪伴你 30 天",
	} {
		if !strings.Contains(texts, want) {
			t.Errorf("the three surviving lines lack %q; texts %s", want, texts)
		}
	}
	if strings.Contains(texts, "保持唤醒") {
		t.Errorf("keep awake was not the line that made room; texts %s", texts)
	}
}

// TestHomeCompanionCorruptShowsNothing says an unreadable companion file is
// silent on the home page rather than guessing a day.
func TestHomeCompanionCorruptShowsNothing(t *testing.T) {
	a, view, _ := homeRakko(t, nil)
	path := filepath.Join(a.dataDir, companion.FileName)
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := companion.Open(a.dataDir)
	if !errors.Is(err, companion.ErrCorrupt) {
		t.Fatalf("open error %v, want ErrCorrupt", err)
	}
	a.companion = s
	a.invalidatePanelView()
	view.Frame()
	view.Frame()
	for _, text := range view.Texts() {
		if strings.Contains(text, "已陪伴你") {
			t.Fatalf("corrupt file still shows %q", text)
		}
	}
}

// TestSettingsAboutCompanion checks the sentence, its thanks form, and the
// button that opens the same page.
func TestSettingsAboutCompanion(t *testing.T) {
	var opened []string
	oldExternal := launchSeams.OpenExternal
	launchSeams.OpenExternal = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	t.Cleanup(func() { launchSeams.OpenExternal = oldExternal })

	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	a.companion = companionFor(t, a.dataDir, 128, false)
	openSettingsPage(t, view, "关于")
	if !view.HasText("已陪伴你 128 天") {
		t.Fatalf("about lacks the day count; texts %v", view.Texts())
	}
	if !view.HasText("请我喝杯咖啡") {
		t.Fatalf("about lacks the support button; texts %v", view.Texts())
	}
	clickVisible(t, view, "请我喝杯咖啡")
	if len(opened) != 1 || opened[0] != appcompanion.SupportURL {
		t.Fatalf("opened %v, want %q", opened, appcompanion.SupportURL)
	}
	again, err := companion.Open(a.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Clicked() {
		t.Fatal("the about button did not remember the click")
	}
	view.Frame()
	view.Frame()
	if !view.HasText("已陪伴你 128 天 · 感谢你的支持") {
		t.Fatalf("about did not switch to thanks; texts %v", view.Texts())
	}
	if !view.HasText("请我喝杯咖啡") {
		t.Fatal("the button should stay after the click")
	}
}

// TestSettingsAboutCompanionCorrupt says a broken file hides the sentence
// but keeps the button.
func TestSettingsAboutCompanionCorrupt(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	path := filepath.Join(a.dataDir, companion.FileName)
	if err := os.WriteFile(path, []byte("{}garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := companion.Open(a.dataDir)
	a.companion = s
	openSettingsPage(t, view, "关于")
	for _, text := range view.Texts() {
		if strings.Contains(text, "已陪伴你") {
			t.Fatalf("corrupt file still shows %q", text)
		}
	}
	if !view.HasText("请我喝杯咖啡") {
		t.Fatalf("the button must stay; texts %v", view.Texts())
	}
}

// TestSettingsAboutButtonsFitNarrowWindow keeps the About button row inside
// the panel's content area at the window's 640pt width in both languages.
func TestSettingsAboutButtonsFitNarrowWindow(t *testing.T) {
	if !galleryStageOtter(t) {
		t.Skip("no otter art")
	}
	cases := []struct {
		width  int
		lang   string
		page   string
		labels []string
	}{
		{appprefs.DefaultWidth, "en", "About", []string{"Check for Updates", "Open Data Folder", "Buy Me a Coffee"}},
		{appprefs.DefaultWidth, "zh-Hans", "关于", []string{"检查更新", "打开数据文件夹", "请我喝杯咖啡"}},
	}
	for _, c := range cases {
		stubSettingsSeams(t, false, nil, nil)
		_, view := newSettingsRakko(t)
		view.Resize(float32(c.width), float32(appprefs.DefaultHeight))
		view.SetLocale(c.lang)
		view.Frame()
		openSettingsPage(t, view, c.page)
		view.Frame()
		contentRight := float32(c.width - appprefs.PagePadX)
		for _, label := range c.labels {
			r, ok := view.Find(label)
			if !ok {
				t.Fatalf("%d/%s: %q is missing; texts %v", c.width, c.lang, label, view.Texts())
			}
			if right := r.X + r.W; right > contentRight {
				t.Errorf("%d/%s: %q ends at %.1f, past the content edge %.1f",
					c.width, c.lang, label, right, contentRight)
			}
		}
	}
}
