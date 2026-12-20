//go:build darwin

package shell

// The AI usage page's design screenshots, gated like the other evidence
// runs. The page itself lives in internal/app/usage; this file only wires
// the real shell around it.

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
)

// TestUsagePageScreenshot writes design/screens/usage-*.png with the same
// fake data the design mock uses, so the layout can be compared with
// design/usage-v1.png. Gated by RAKKO_USAGE_SHOT=1 (headless PNGs from
// ui.Tester, no app loop needed); with RAKKO_BASKET_SMOKE=1 — which boots
// the real app — the native notch window is screenshotted instead.
func TestUsagePageScreenshot(t *testing.T) {
	headless := os.Getenv("RAKKO_USAGE_SHOT") == "1"
	native := os.Getenv("RAKKO_BASKET_SMOKE") == "1"
	if !headless && !native {
		t.Skip("set RAKKO_USAGE_SHOT=1 (headless) or RAKKO_BASKET_SMOKE=1 (native window) to write the shots")
	}
	dir := "design/screens" // shots land next to the existing design screenshots
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("design/screens not found: %v", err)
	}
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)

	if native {
		a := redesignRakko(t)
		var curCodex, curClaude aiusage.Quota
		nowVar := now
		onMain(func() {
			curCodex = windowUsed(okQuota(aiusage.ToolCodex, "Plus", now), 0, 53)
			curClaude = okQuota(aiusage.ToolClaude, "Pro", now)
			good := okQuota(aiusage.ToolCodex, "Plus", now)
			good.FetchedAt = now.Add(-12 * time.Minute)
			a.settings.AIUsage = settings.AIUsageSettings{Enabled: true, QuotaCodex: true, QuotaClaude: true}
			a.usage = appusage.NewWithSeams(a, appusage.Deps{
				FetchCodex:  func(context.Context) aiusage.Quota { return curCodex },
				FetchClaude: func(context.Context) aiusage.Quota { return curClaude },
				Pace:        aiusage.Pace,
				NewScanner: func() appusage.Scanner {
					return &shellUsageScanner{summaries: usageShotSummaries(now)}
				},
				Now:      func() time.Time { return nowVar },
				LoadLast: func() []aiusage.Quota { return []aiusage.Quota{good} },
				GoWork:   launchSeams.GoWork,
			}, usageSeams(&launchSeams))
			a.registerPage(newUsagePage(a.usage))
			a.modules = append(a.modules, usageModule{host: a})
			a.setTab(pageUsage)
		})
		expandRakko(t, a)
		time.Sleep(500 * time.Millisecond) // let the fake fetches publish
		shotNotch(t, a, "usage-main")
		onMain(func() {
			nowVar = now.Add(5 * time.Minute)
			curCodex = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaFailed, FetchedAt: nowVar}
			curClaude = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaExpired, FetchedAt: nowVar}
			a.usage.Tick(nowVar)
			a.win.Invalidate()
		})
		time.Sleep(400 * time.Millisecond)
		shotNotch(t, a, "usage-states")
		peekRestore(t, a)
		return
	}

	// Headless: the page alone, at the mock's size.
	write := func(name string, view *ui.Tester) {
		out := filepath.Join(dir, name+".png")
		file, err := os.Create(out)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer file.Close()
		if err := png.Encode(file, view.Image()); err != nil {
			t.Fatalf("%s encode: %v", name, err)
		}
		t.Logf("wrote %s", out)
	}
	fx := newUsageShell(t, true)
	fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", now)
	fx.claude.q = windowUsed(okQuota(aiusage.ToolClaude, "Pro", now), 0, 53)
	fx.scan.summaries = usageShotSummaries(now)
	fx.open()
	fx.view.Frame()
	fx.view.Frame()
	write("usage-main", fx.view)

	// The stale/expired state: a failure after a good reading.
	s2 := newUsageShellWith(t, true, func(d *appusage.Deps) {
		d.LoadLast = func() []aiusage.Quota {
			good := okQuota(aiusage.ToolCodex, "Plus", now)
			good.FetchedAt = now.Add(-12 * time.Minute)
			return []aiusage.Quota{good}
		}
	})
	s2.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaFailed, FetchedAt: now}
	s2.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaExpired, FetchedAt: now}
	s2.open()
	s2.view.Frame()
	s2.view.Frame()
	write("usage-states", s2.view)

	// The first scan's progress card, with the other card states.
	s3 := newUsageShell(t, true)
	s3.scan.summaries = nil
	s3.queuedWork()
	s3.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaNotLoggedIn, FetchedAt: now}
	low := windowUsed(okQuota(aiusage.ToolClaude, "Pro", now), 0, 94)
	s3.claude.q = low
	s3.open()
	s3.view.Frame()
	s3.view.Frame()
	write("usage-scan", s3.view)
}
