//go:build darwin

package shell

// Settings → AI 用量 key rows: a saved key and a locally found key can both
// be replaced through the shared key editor, and a broken settings.json
// hides the row's buttons.

import (
	"testing"

	"rakko/internal/aiusage"
	appusage "rakko/internal/app/usage"
)

func TestSettingsAIReplaceSavedKey(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	var saved []string
	srcs := map[aiusage.Tool]aiusage.QuotaSource{
		aiusage.ToolDeepSeek: {Kind: aiusage.SourceSavedKey},
	}
	a, view := newSettingsRakko(t)
	a.settings.Language = "zh-Hans"
	a.settings.AIUsage.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		DetectSource: func(tool aiusage.Tool) aiusage.QuotaSource { return srcs[tool] },
		SaveSecret: func(tool aiusage.Tool, key string) error {
			if tool == aiusage.ToolDeepSeek {
				saved = append(saved, key)
			}
			return nil
		},
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	a.usage.RefreshSources(true)
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.Frame()
	view.Frame()
	if !view.HasText("更换") {
		t.Fatalf("saved-key row lacks the replace button: %v", view.Texts())
	}
	if !view.HasText("清除") {
		t.Fatalf("saved-key row lacks the clear button: %v", view.Texts())
	}
	clickVisible(t, view, "更换")
	view.Frame()
	if got := a.quotaEditor().EditTool; got != string(aiusage.ToolDeepSeek) {
		t.Fatalf("replace did not open the editor for deepseek (tool=%q)", got)
	}
	if !view.HasText("保存") {
		t.Fatalf("key editor missing after replace: %v", view.Texts())
	}
	a.quotaEditor().KeyInput = "sk-new-key"
	view.Frame()
	clickVisible(t, view, "保存")
	view.Frame()
	if len(saved) != 1 || saved[0] != "sk-new-key" {
		t.Fatalf("saved keys = %v, want [sk-new-key] (only once)", saved)
	}
	if got := a.quotaEditor().EditTool; got != "" {
		t.Fatalf("editor stayed open after save: %q", got)
	}
	// Locked settings hide both buttons.
	a.settingsBroken = true
	a.prefsFeature().Repaint()
	view.Frame()
	view.Frame()
	if view.HasText("更换") || view.HasText("清除") {
		t.Fatalf("locked settings still show key buttons: %v", view.Texts())
	}
}

func TestSettingsAILocalKeyReplace(t *testing.T) {
	stubSettingsSeams(t, false, nil, nil)
	var saved []string
	srcs := map[aiusage.Tool]aiusage.QuotaSource{
		aiusage.ToolDeepSeek: {Kind: aiusage.SourceLocalKey},
	}
	a, view := newSettingsRakko(t)
	a.settings.Language = "zh-Hans"
	a.settings.AIUsage.Enabled = true
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		DetectSource: func(tool aiusage.Tool) aiusage.QuotaSource { return srcs[tool] },
		SaveSecret: func(tool aiusage.Tool, key string) error {
			if tool == aiusage.ToolDeepSeek {
				saved = append(saved, key)
			}
			return nil
		},
		GoWork: func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
	a.usage.RefreshSources(true)
	openSettingsPage(t, view, "AI")
	a.prefsFeature().SetScrollForTest(120)
	view.Frame()
	view.Frame()
	if !view.HasText("已找到 Key") {
		t.Fatalf("local-key row lacks the found-key label: %v", view.Texts())
	}
	if !view.HasText("更换") {
		t.Fatalf("local-key row lacks the replace button: %v", view.Texts())
	}
	if view.HasText("清除") {
		t.Fatalf("local-key row must not offer clear before a key is saved: %v", view.Texts())
	}
	clickVisible(t, view, "更换")
	view.Frame()
	if got := a.quotaEditor().EditTool; got != string(aiusage.ToolDeepSeek) {
		t.Fatalf("replace did not open the editor for deepseek (tool=%q)", got)
	}
	if !view.HasText("保存") {
		t.Fatalf("key editor missing after replace: %v", view.Texts())
	}
	a.quotaEditor().KeyInput = "sk-local-replaced"
	view.Frame()
	clickVisible(t, view, "保存")
	view.Frame()
	if len(saved) != 1 || saved[0] != "sk-local-replaced" {
		t.Fatalf("saved keys = %v, want [sk-local-replaced] (only once)", saved)
	}
	if got := a.quotaEditor().EditTool; got != "" {
		t.Fatalf("editor stayed open after save: %q", got)
	}
	// Locked settings hide the replace button.
	a.settingsBroken = true
	a.prefsFeature().Repaint()
	view.Frame()
	view.Frame()
	if view.HasText("更换") {
		t.Fatalf("locked settings still show the replace button: %v", view.Texts())
	}
}
