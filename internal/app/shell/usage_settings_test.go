//go:build darwin

package shell

// Settings → AI 用量: the page writes through applySettings and the quota
// rows read the feature's answers. The page half lives in
// internal/app/usage; these tests drive the real Settings window.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
	"rakko/internal/settings"
)

func TestUsageSettingsSection(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	openSettingsPage(t, view, "AI")
	for _, want := range []string{
		"AI 用量", "在刘海里显示 AI 用量", "套餐额度",
		"Claude Code", "Codex", "额度显示", "已用", "剩余",
		"本机用量只读本机日志，不联网、不上传。",
	} {
		if !view.HasText(want) {
			t.Fatalf("AI 用量 page missing %q; texts=%v", want, view.Texts())
		}
	}
	for _, gone := range []string{"本机用量 · 自动识别", "omp", "pi", "opencode", "Grok CLI", "已识别", "未发现", "不支持"} {
		if view.HasText(gone) {
			t.Fatalf("AI 用量 page still lists per-agent %q; texts=%v", gone, view.Texts())
		}
	}
	clickVisible(t, view, "在刘海里显示 AI 用量")
	if !a.settings.AIUsage.Enabled {
		t.Fatal("the master switch did not apply")
	}
	loaded, err := settings.Load(a.dataDir)
	if err != nil || !loaded.AIUsage.Enabled {
		t.Fatalf("settings.json lacks the change: %v %+v", err, loaded.AIUsage)
	}
	clickVisible(t, view, "Claude Code 套餐额度")
	if a.settings.AIUsage.QuotaClaude {
		t.Fatal("the Claude quota switch did not turn off")
	}
	// The display mode is a saved preference: used by default, left after
	// one click.
	if a.settings.AIUsage.QuotaLeft {
		t.Fatal("used must be the default")
	}
	clickVisible(t, view, "剩余")
	if !a.settings.AIUsage.QuotaLeft {
		t.Fatal("the 剩余 segment did not apply")
	}
	if saved, err := settings.Load(a.dataDir); err != nil || !saved.AIUsage.QuotaLeft {
		t.Fatalf("settings.json lacks quotaLeft: %v %+v", err, saved.AIUsage)
	}
	// The removed local switches never come back to settings.json.
	data, err := os.ReadFile(filepath.Join(a.dataDir, settings.FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"localOmp", "localClaude", "localCodex"} {
		if strings.Contains(string(data), key) {
			t.Fatalf("settings.json still has %s: %s", key, data)
		}
	}
}

// With the master off the quota switches are locked: clicks flip nothing.
// The local-usage note stays visible because it is not a control.
func TestUsageSettingsQuotaLockedWhileOff(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t) // AIUsage.Enabled defaults to false
	openSettingsPage(t, view, "AI")
	before := a.settings.AIUsage
	clickVisible(t, view, "Codex 套餐额度")
	if !reflect.DeepEqual(a.settings.AIUsage, before) {
		t.Fatalf("locked quota switches answered clicks: %+v", a.settings.AIUsage)
	}
	if !view.HasText("本机用量只读本机日志，不联网、不上传。") {
		t.Fatal("the local-usage note must stay visible")
	}
	clickVisible(t, view, "在刘海里显示 AI 用量")
	if !a.settings.AIUsage.Enabled {
		t.Fatal("master switch must work while the quota switches are locked")
	}
	clickVisible(t, view, "Codex 套餐额度")
	if a.settings.AIUsage.QuotaCodex {
		t.Fatal("unlocked quota switch must answer clicks")
	}
	saved, err := settings.Load(a.dataDir)
	if err != nil || !saved.AIUsage.Enabled || saved.AIUsage.QuotaCodex {
		t.Fatalf("saved state wrong: %v %+v", err, saved.AIUsage)
	}
}

// The quota row's caption is the plan name when the last answer had one.
func TestUsageSettingsQuotaCaption(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	a, view := newSettingsRakko(t)
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.Local)
	q := aiusage.Quota{
		Tool: aiusage.ToolCodex, Plan: "Plus", Status: aiusage.QuotaOK, FetchedAt: now,
		Windows: []aiusage.Window{{Name: "5 hours", UsedPct: 5, Length: 5 * time.Hour}},
	}
	a.usage = newUsageForTest(a, appusage.Deps{
		Now:      func() time.Time { return now },
		LoadLast: func() []aiusage.Quota { return []aiusage.Quota{q} },
	})
	openSettingsPage(t, view, "AI")
	if !view.HasText("Plus") {
		t.Fatalf("plan caption missing; texts=%v", view.Texts())
	}
}
