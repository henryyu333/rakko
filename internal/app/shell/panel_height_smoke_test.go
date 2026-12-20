//go:build darwin

package shell

// Real-window proof for the panel-height fix (run with RAKKO_BASKET_SMOKE=1):
// a track playing and the AI 用量 page full (two quota cards, the local
// summary's chart) must fit the expanded panel in one screen — no scrolling
// inside the stage. The shot lands in /tmp/rakko-fix-height.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/platform"
	"rakko/internal/settings"
)

func sheetHShotDir(t *testing.T) string { return smokeShotDir(t, "fix-height") }

// smokeUsageScanner is a local scanner with a fixed week of usage, so the
// page draws its chart instead of the scan card.
type smokeUsageScanner struct{ now time.Time }

func (s *smokeUsageScanner) Scan(context.Context, func(done, total int64)) error { return nil }

func (s *smokeUsageScanner) UnreadableTools() []aiusage.Tool { return nil }

func (s *smokeUsageScanner) Summary(r aiusage.Range, now time.Time) aiusage.Summary {
	buckets := make([]aiusage.Bucket, 0, 7)
	for i := 6; i >= 0; i-- {
		buckets = append(buckets, aiusage.Bucket{
			Start: now.AddDate(0, 0, -i),
			Tokens: map[aiusage.Tool]int64{
				aiusage.ToolClaude: 1_200_000,
				aiusage.ToolCodex:  640_000,
			},
		})
	}
	return aiusage.Summary{
		Range: r,
		Total: aiusage.Totals{Input: 8_400_000, Output: 1_100_000, CacheRead: 5_200_000,
			Requests: 412, Cost: 3.72},
		ByTool: map[aiusage.Tool]aiusage.Totals{
			aiusage.ToolClaude: {Input: 5_400_000, Output: 700_000, Requests: 260, Cost: 2.40},
			aiusage.ToolCodex:  {Input: 3_000_000, Output: 400_000, Requests: 152, Cost: 1.32},
		},
		Buckets: buckets,
	}
}

// shotPanelHeight screenshots the notch window to
// /tmp/rakko-fix-height/name.png.
func shotPanelHeight(t *testing.T, a *rakko, name string) string {
	t.Helper()
	if a.win == nil {
		t.Fatal("no notch window")
	}
	var num int
	onMain(func() { num = platform.WindowNumber(a.win.NativeHandle()) })
	if num == 0 {
		t.Fatalf("%s: window has no CGWindowID", name)
	}
	if err := os.MkdirAll(sheetHShotDir(t), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // settle the height animation
	shot := filepath.Join(sheetHShotDir(t), name+".png")
	out, err := exec.Command("screencapture", "-x", "-o", fmt.Sprintf("-l%d", num), shot).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: screencapture failed (%v): %s", name, err, out)
	}
	t.Logf("shot %s -> %s", name, shot)
	return shot
}

// TestSmokePanelHeightFitsMusicAndUsage opens the real panel on a playing
// track with the AI 用量 page's full content and proves the native window
// is exactly the sheet's box (420 × 250 plus ears), then screenshots it.
func TestSmokePanelHeightFitsMusicAndUsage(t *testing.T) {
	if os.Getenv("RAKKO_BASKET_SMOKE") != "1" {
		t.Skip("set RAKKO_BASKET_SMOKE=1 to run the native window smoke test")
	}
	a := redesignRakko(t)
	now := time.Now()
	var f *appusage.Feature
	onMain(func() {
		fakeTrack(a, true)
		a.modules = []module{nowPlayingModule{a.playerWidget()}}
		f = appusage.NewWithSeams(a, appusage.Deps{
			FetchCodex:  func(context.Context) aiusage.Quota { return okQuota(aiusage.ToolCodex, "Plus", now) },
			FetchClaude: func(context.Context) aiusage.Quota { return okQuota(aiusage.ToolClaude, "Pro", now) },
			Pace:        aiusage.Pace,
			NewScanner:  func() appusage.Scanner { return &smokeUsageScanner{now: now} },
			Now:         func() time.Time { return now },
			GoWork:      launchSeams.GoWork,
		}, usageSeams(&launchSeams))
		a.settings.AIUsage = settings.AIUsageSettings{Enabled: true, QuotaCodex: true, QuotaClaude: true}
		a.registerPage(newUsagePage(f))
	})
	expandRakko(t, a)
	onMain(func() {
		a.setLevel(2)
		a.focusMode = true // put the window below the menu bar for a clean shot
		a.progress, a.animationFrom = 1, 1
		a.animationStart = time.Time{}
		a.syncWindowFrame()
	})
	onMain(func() { f.Tick(now) }) // quota answers + the local summary, inline fakes
	time.Sleep(700 * time.Millisecond)

	var h, w, frameH int
	onMain(func() {
		h, w = a.panelH(), sheetW
		frameH = a.win.Bounds().Height
	})
	t.Logf("panel=%d×%d frame=%d design=%d×%d", w, h, frameH, sheetW, sheetH)
	if h != sheetH || w != sheetW {
		t.Errorf("panel %d×%d, want the fixed sheet %d×%d", w, h, sheetW, sheetH)
	}
	// The window carries the page capsule hung under the sheet. The open
	// panel keeps its whole session envelope (typing, other pages), so the
	// frame is at least this box; the exact box returns after the close.
	if want := sheetH + a.sheetTop() + navGap + navH + 2; frameH < want {
		t.Errorf("native frame %d cuts the sheet and its capsule %d", frameH, want)
	}
	shotPanelHeight(t, a, "music-usage")

	onMain(func() {
		f.StopWork()
		a.focusMode = false
		a.hide(hidePassive)
		a.usage = nil
		a.modules = nil
		mountPlayer(a, nil)
		a.settings.AIUsage.Enabled = false
		a.setTab(pageTray)
	})
}
