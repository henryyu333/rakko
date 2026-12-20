//go:build darwin

package shell

// Stage 2 card components: the timer's select-then-start flow, the +1
// minute action, the drag count badge in place of the old subtitle, the
// busy spinner, and the per-digit value roll.

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	appfileops "rakko/internal/app/fileops"
	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	"rakko/internal/layout"
	"rakko/internal/settings"
)

func stage2Rakko(t *testing.T, cards []layout.Card) (*rakko, *apptools.Clock, time.Time) {
	t.Helper()
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), level: 2, visible: true, tab: pageTools,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: cards}
	now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	m.SetSounds(func() {}, func() {})
	return a, m, now
}

// TestTimerPresetThenStart drives the v3 §5 flow on the real page: a
// preset only selects the length — the chip turns accent and the hero
// rolls to it — and the ▶ in the action row starts it.
func TestTimerPresetThenStart(t *testing.T) {
	a, m, now := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	l := a.appLoc()
	r, ok := view.Find("10")
	if !ok {
		t.Fatalf("the 10-minute preset is missing; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	view.Frame()
	if m.Phase() != apptools.TimerIdle || m.Duration() != 10*time.Minute {
		t.Fatalf("choosing 10 minutes = phase %v dur %v, want still idle", m.Phase(), m.Duration())
	}
	if _, ok := view.Find("10:00"); !ok {
		t.Fatalf("the reading did not follow the preset; texts %v", view.Texts())
	}
	start, ok := view.Find(l.TimerStart())
	if !ok {
		t.Fatalf("▶ is missing from the idle card; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: start.X + start.W/2, Y: start.Y + start.H/2})
	view.Frame()
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(10*time.Minute)) {
		t.Fatalf("▶ started phase %v end %v, want 10 minutes from now", m.Phase(), m.EndsAt())
	}
}

// TestTimerPlusOneMinute: the running card's secondary pill extends the
// countdown by a minute; the old card had no such control.
func TestTimerPlusOneMinute(t *testing.T) {
	a, m, now := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	m.StartTimer(now, 5*time.Minute)
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	l := a.appLoc()
	r, ok := view.Find(l.TimerPlusOne())
	if !ok {
		t.Fatalf("the +1 分钟 pill is missing; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	view.Frame()
	if !m.EndsAt().Equal(now.Add(6 * time.Minute)) {
		t.Fatalf("+1 minute ended at %v, want %v", m.EndsAt(), now.Add(6*time.Minute))
	}
	if m.Duration() < 6*time.Minute {
		t.Fatalf("the card's length is %v, want at least 6 minutes", m.Duration())
	}
}

// TestToolActionCountBadge: while files an action card accepts are over
// the page, the card shows the accent treatment and an 18pt count badge
// in the corner — the old subtitle is gone.
func TestToolActionCountBadge(t *testing.T) {
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), tab: pageTools, level: 2, visible: true,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "zip"}}}
	a.trayFeature().SetZoneForTest([]string{"a.png", "b.png"}, apptray.ClassImages, true)
	a.dragging, a.dragOpenTools = true, true
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	r, ok := view.Find("2")
	if !ok {
		t.Fatalf("the count badge is missing; texts %v", view.Texts())
	}
	if r.H > 18.5 || r.W < 17.5 {
		t.Fatalf("the count badge is %+v, want an 18pt capsule", r)
	}
	card, ok := view.Find(a.appLoc().CardZip())
	if !ok {
		t.Fatalf("the action card is missing")
	}
	if r.X < card.X+card.W/2 || r.Y > card.Y+card.H/2 {
		t.Fatalf("the badge at %+v is not in the card's top right", r)
	}
}

// TestToolBusyCardSpins: the card whose conversion runs draws the
// spinner and stays legible; it is not faded like the old busy page.
func TestToolBusyCardSpins(t *testing.T) {
	a := &rakko{
		dataDir: t.TempDir(), settings: settings.Default(), tab: pageTools, level: 2, visible: true,
		appNames: map[string]string{},
	}
	a.ensurePages()
	a.toolsLay = &layout.Layout{Version: layout.Version, Cards: []layout.Card{{ID: "tojpeg"}}}
	a.fileopsFeature().StartJobForTest(appfileops.ToJPEG, time.Now(), "", 0, 1, false)
	if !a.toolCardBusy("tojpeg") || a.toolCardBusy("zip") {
		t.Fatalf("busy mapping: tojpeg=%v zip=%v", a.toolCardBusy("tojpeg"), a.toolCardBusy("zip"))
	}
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	name := a.appLoc().CardToJPEG()
	r, ok := view.Find(name)
	if !ok {
		t.Fatalf("the busy card lost its name; texts %v", view.Texts())
	}
	img := view.Image()
	bright := 0
	for y := int(r.Y + 2); y < int(r.Y+r.H-2); y++ {
		for x := int(r.X + 2); x < int(r.X+r.W-2); x++ {
			pr, pg, pb, _ := img.At(x, y).RGBA()
			if pr>>8 > 150 && pg>>8 > 150 && pb>>8 > 150 {
				bright++
			}
		}
	}
	if bright == 0 {
		t.Fatalf("the busy card's name is faded out (no bright pixels in %+v)", r)
	}
}

// TestCardRollDirection: the roll's direction comes from the reading, not
// its length; non-numeric or equal values do not roll.
func TestCardRollDirection(t *testing.T) {
	cases := []struct {
		old, new string
		want     int
	}{
		{"4:12", "4:11", -1},
		{"4:11", "4:12", 1},
		{"1:02:03", "59:59", -1},
		{"∞", "42:00", 0},
		{"42:00", "42:00", 0},
	}
	for _, tc := range cases {
		if got := apptools.CardRollDirection(tc.old, tc.new); got != tc.want {
			t.Errorf("%q -> %q direction = %d, want %d", tc.old, tc.new, got, tc.want)
		}
	}
}

// TestTimerHeroRollsChangedDigits: a rising reading keeps the old digit
// on screen while the new one comes in, so the roll is per digit; after
// the 280 ms it shows only the new reading.
func TestTimerHeroRollsChangedDigits(t *testing.T) {
	a, m, now := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	m.StartTimer(now, 5*time.Minute)
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	if _, ok := view.Find("5:00"); !ok {
		t.Fatalf("the running reading is missing; texts %v", view.Texts())
	}
	m.AddMinute(now)
	view.Advance(16 * time.Millisecond)
	view.Frame()
	texts := view.Texts()
	has := func(s string) bool {
		for _, x := range texts {
			if x == s {
				return true
			}
		}
		return false
	}
	if !has("5") || !has("6") {
		t.Fatalf("the changed digit did not roll (old 5 / new 6); texts %v", texts)
	}
	view.Advance(400 * time.Millisecond)
	view.Frame()
	if _, ok := view.Find("6:00"); !ok {
		t.Fatalf("the roll did not land on 6:00; texts %v", view.Texts())
	}
}

// TestTimerEditCardStartsFromPlay: entering the custom length editor keeps
// the new skeleton — glyph + three fields on the header, presets and the
// warning ▶ in the action row — and ▶ starts the typed length with the
// mouse. Before this, the edit state had no start control at all.
func TestTimerEditCardStartsFromPlay(t *testing.T) {
	a, m, now := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	hero, ok := view.Find("5:00")
	if !ok {
		t.Fatalf("the idle reading is missing; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: hero.X + hero.W/2, Y: hero.Y + hero.H/2})
	view.Frame()
	if !m.HasEdit() {
		t.Fatalf("the reading did not open the editor; texts %v", view.Texts())
	}
	preset, ok := view.Find("10")
	if !ok {
		t.Fatalf("the edit state lost its presets; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: preset.X + preset.W/2, Y: preset.Y + preset.H/2})
	view.Frame()
	if !m.HasEdit() {
		t.Fatal("choosing a preset closed the editor")
	}
	if got := m.EditValue(); got != 10*time.Minute {
		t.Fatalf("the preset set %v in the editor, want 10 minutes", got)
	}
	start, ok := view.Find(a.appLoc().TimerStart())
	if !ok {
		t.Fatalf("the edit state has no ▶; texts %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: start.X + start.W/2, Y: start.Y + start.H/2})
	view.Frame()
	if m.Phase() != apptools.TimerRunning || !m.EndsAt().Equal(now.Add(10*time.Minute)) {
		t.Fatalf("▶ started phase %v end %v, want 10 minutes from now", m.Phase(), m.EndsAt())
	}
	if m.HasEdit() {
		t.Fatal("starting from the editor left it open")
	}
}

// TestCardHeroRollRequestsFrames: a changed hero value keeps asking for
// frames until the 150–280 ms roll/fade lands, and stops afterwards. A
// preset click has no other animation to carry the repaint, so without
// this the digits freeze mid-flight.
func TestCardHeroRollRequestsFrames(t *testing.T) {
	a, m, _ := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	if view.Animating() {
		t.Fatal("a settled card still asks for a frame")
	}
	m.SetDuration(10 * time.Minute)
	m.Refresh()
	view.Frame()
	if !view.Animating() {
		t.Fatal("the hero change did not ask for the next frame")
	}
	view.Advance(100 * time.Millisecond)
	view.Frame()
	if !view.Animating() {
		t.Fatal("the roll stopped asking for frames mid-flight")
	}
	view.Advance(300 * time.Millisecond)
	view.Frame()
	if view.Animating() {
		t.Fatal("the settled hero still asks for frames")
	}
}

// brightIn returns how many pixels in r read as ink (luminance > 120).
func brightIn(img *image.RGBA, r ui.Rect) int {
	n := 0
	x0, y0 := int(r.X), int(r.Y)
	x1, y1 := int(r.X+r.W), int(r.Y+r.H)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if x < img.Bounds().Min.X || x >= img.Bounds().Max.X ||
				y < img.Bounds().Min.Y || y >= img.Bounds().Max.Y {
				continue
			}
			c := img.RGBAAt(x, y)
			if (int(c.R)+int(c.G)+int(c.B))/3 > 120 {
				n++
			}
		}
	}
	return n
}

// TestTimerActionRowFadesOnPhaseChange: starting the countdown swaps the
// idle row for pause/plus/cancel. The rebuilt row must fade in and lift
// over 240ms (v2 §7), not appear at full strength in one frame.
func TestTimerActionRowFadesOnPhaseChange(t *testing.T) {
	a, m, now := stage2Rakko(t, []layout.Card{{ID: "timer", Span: 2, Rows: 1}})
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	l := a.appLoc()
	start, ok := view.Find(l.TimerStart())
	if !ok {
		t.Fatalf("▶ is missing: %v", view.Texts())
	}
	view.ClickAt(ui.Point{X: start.X + start.W/2, Y: start.Y + start.H/2})
	view.Frame()
	if m.Phase() != apptools.TimerRunning {
		t.Fatalf("▶ did not start the timer: %v", m.Phase())
	}
	pause, ok := view.Find(l.TimerPause())
	if !ok {
		t.Fatalf("the running row has no pause: %v", view.Texts())
	}
	early := brightIn(view.Image(), pause)
	view.Advance(300 * time.Millisecond)
	view.Frame()
	settled := brightIn(view.Image(), pause)
	_ = now
	if settled == 0 {
		t.Fatalf("the pause label never drew: %+v", pause)
	}
	if early*2 >= settled {
		t.Fatalf("the new action row appeared at once: early=%d settled=%d", early, settled)
	}
}

// TestAwakeRingSettlesBetweenWholeSeconds: a running timed hold's ring
// must use a whole-second target like the countdown and stopwatch, so the
// 450ms interpolation lands and a visible card stops requesting frames.
func TestAwakeRingSettlesBetweenWholeSeconds(t *testing.T) {
	a, _, _ := stage2Rakko(t, []layout.Card{{ID: "awake"}})
	base := time.Date(2026, 11, 13, 9, 0, 0, 0, time.Local)
	now := base
	mountAwake(a, apptools.NewAwakeForTest(a))
	a.awakeWidget().SetState(1, false, time.Hour, base.Add(42*time.Minute+990*time.Millisecond))
	a.awakeWidget().SetNow(func() time.Time { return now })
	view := toolsTester(a)
	view.Frame()
	view.Frame()
	// Stay between the rounded second (42:01) and the whole-second ring
	// target while the 450ms interpolation lands.
	view.Advance(470 * time.Millisecond)
	now = base.Add(470 * time.Millisecond)
	view.Frame()
	if view.Animating() {
		t.Fatal("the awake ring still asks for frames between whole seconds")
	}
}
