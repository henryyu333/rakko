package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	apptools "rakko/internal/app/tools"
	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
)

func TestUsageToolCard2x1MissingWindowCombinations(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		windows   []aiusage.Window
		wantOK    bool
		wantHero  float64
		wantWeek  float64
		wantFive  float64
		wantText  string
		wantLabel []string
	}{
		{
			name:     "no windows",
			windows:  nil,
			wantOK:   false,
			wantText: "暂无数据",
			wantLabel: []string{
				"AI 用量",
				"暂无数据",
			},
		},
		{
			name: "only 5h window",
			windows: []aiusage.Window{
				{Name: "5 hours", UsedPct: 25, Length: 5 * time.Hour, ResetsAt: now.Add(2 * time.Hour)},
			},
			wantOK:    true,
			wantHero:  75,
			wantWeek:  0,
			wantFive:  75,
			wantText:  "75%",
			wantLabel: []string{"5 小时", "75% 剩余"},
		},
		{
			name: "only 7d window",
			windows: []aiusage.Window{
				{Name: "7 days", UsedPct: 40, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
			},
			wantOK:    true,
			wantHero:  60,
			wantWeek:  60,
			wantFive:  0,
			wantText:  "60%",
			wantLabel: []string{"每周", "60% 剩余"},
		},
		{
			name: "both windows tightest wins hero",
			windows: []aiusage.Window{
				{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(2 * time.Hour)},
				{Name: "7 days", UsedPct: 65, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(48 * time.Hour)},
			},
			wantOK:    true,
			wantHero:  35,
			wantWeek:  35,
			wantFive:  80,
			wantText:  "35%",
			wantLabel: []string{"5 小时", "80% 剩余", "每周", "35% 剩余"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := settings.Default()
			cfg.AIUsage.Enabled = true
			a := &rakko{settings: cfg}
			var seed []aiusage.Quota
			if len(tc.windows) > 0 {
				seed = append(seed, aiusage.Quota{
					Tool:      aiusage.ToolCodex,
					Status:    aiusage.QuotaOK,
					FetchedAt: now,
					Windows:   tc.windows,
				})
			}
			f := appusage.NewWithSeams(a, appusage.Deps{
				Now:        func() time.Time { return now },
				FetchCodex: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
				LoadLast:   func() []aiusage.Quota { return seed },
				GoWork:     func(fn func()) { fn() },
			}, usageSeamsWith(func(fn func()) { fn() }))
			a.usage = f

			hero, week, five, ok := a.usageWideShares()
			if ok != tc.wantOK || hero != tc.wantHero || week != tc.wantWeek || five != tc.wantFive {
				t.Fatalf("usageWideShares() = (%.1f, %.1f, %.1f, %v), want (%.1f, %.1f, %.1f, %v)",
					hero, week, five, ok, tc.wantHero, tc.wantWeek, tc.wantFive, tc.wantOK)
			}

			var label string
			view := newRealTester(func() {
				card := ui.Box().Key("card").Style(s.Width(205), s.Height(84))
				a.toolUsageBody(card, 2, apptools.SurfacePanel)
				label = a.usageCardLeftLabel()
			}, 220, 100)
			view.Frame()

			if !view.HasText(tc.wantText) {
				t.Fatalf("missing hero text %q; texts=%v", tc.wantText, view.Texts())
			}
			for _, sub := range tc.wantLabel {
				if !strings.Contains(label, sub) {
					t.Fatalf("label %q missing %q", label, sub)
				}
			}
		})
	}
}

// A three-cycle plan's month is part of the tools card's least-window pick:
// a nearly spent month wins the hero and the ear label names 本月. A
// 2-window plan keeps the old 5-hour pick.
func TestMonthlyShareWinsToolsCard(t *testing.T) {
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, time.Local)
	cfg := settings.Default()
	cfg.AIUsage.Enabled = true
	cfg.AIUsage.QuotaCards = &[]string{"opencode", "codex"}
	a := &rakko{settings: cfg}
	seed := []aiusage.Quota{
		{
			Tool: aiusage.ToolOpencode, Plan: "Go", Status: aiusage.QuotaOK, FetchedAt: now,
			Windows: []aiusage.Window{
				{Name: "5 hours", UsedPct: 22, Length: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
				{Name: "7 days", UsedPct: 68, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(4 * 24 * time.Hour)},
				{Name: "Month", UsedPct: 93, Length: 30 * 24 * time.Hour, ResetsAt: now.Add(18 * 24 * time.Hour)},
			},
		},
		{
			Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
			Windows: []aiusage.Window{
				{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
				{Name: "7 days", UsedPct: 20, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
			},
		},
	}
	makeFeature := func() {
		f := appusage.NewWithSeams(a, appusage.Deps{
			Now:        func() time.Time { return now },
			FetchCodex: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
			FetchMore: map[aiusage.Tool]func(context.Context) aiusage.Quota{
				aiusage.ToolOpencode: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
			},
			LoadLast: func() []aiusage.Quota { return seed },
			GoWork:   func(fn func()) { fn() },
		}, usageSeamsWith(func(fn func()) { fn() }))
		a.usage = f
	}
	makeFeature()
	hero, _, _, have := a.usageWideShares()
	if !have || hero != 7 {
		t.Fatalf("tools card hero = %.0f (have %v), want the month's 7%%", hero, have)
	}
	var label string
	view := newRealTester(func() {
		card := ui.Box().Key("card").Style(s.Width(205), s.Height(84))
		a.toolUsageBody(card, 2, apptools.SurfacePanel)
		label = a.usageCardLeftLabel()
	}, 220, 100)
	view.Frame()
	if !view.HasText("7%") {
		t.Fatalf("hero did not print the month's share; texts=%v", view.Texts())
	}
	if !strings.Contains(label, "本月") {
		t.Fatalf("tools card label %q does not name the month", label)
	}

	// A 2-window plan keeps the old 5-hour pick.
	cfg2 := settings.Default()
	cfg2.AIUsage.Enabled = true
	cfg2.AIUsage.QuotaCards = &[]string{"codex"}
	a2 := &rakko{settings: cfg2}
	a2.usage = appusage.NewWithSeams(a2, appusage.Deps{
		Now:        func() time.Time { return now },
		FetchCodex: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		LoadLast: func() []aiusage.Quota {
			return []aiusage.Quota{{
				Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
				Windows: []aiusage.Window{
					{Name: "5 hours", UsedPct: 20, Length: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
					{Name: "7 days", UsedPct: 90, Length: 7 * 24 * time.Hour, ResetsAt: now.Add(30 * time.Hour)},
				},
			}}
		},
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	if hero, _, _, _ := a2.usageWideShares(); hero != 10 {
		t.Fatalf("2-window hero = %.0f, want the tighter week's 10%%", hero)
	}
}
