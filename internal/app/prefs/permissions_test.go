//go:build darwin

package prefs

// The permission list and the relaunch command: pure answers, no probes.

import (
	"slices"
	"strings"
	"testing"

	"rakko/internal/platform"
)

func TestSystemPermissionsList(t *testing.T) {
	ps := SystemPermissions()
	ids := make([]string, len(ps))
	shorts := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
		shorts[i] = p.Short
		if p.Title == "" || p.Detail == "" || p.Gloss == "" {
			t.Fatalf("permission %q lacks its copy: %+v", p.ID, p)
		}
	}
	if !slices.Equal(ids, []string{FullDiskPermissionID, AccessibilityPermissionID, ScreenCapturePermissionID}) {
		t.Fatalf("permission order = %v", ids)
	}
	if !slices.Equal(shorts, []string{"完整磁盘访问", "辅助功能", "屏幕录制"}) {
		t.Fatalf("short names = %v", shorts)
	}
	if p, ok := PermissionByID(FullDiskPermissionID); !ok || p.Short != "完整磁盘访问" {
		t.Fatalf("permissionByID(fulldisk) = %+v, %v", p, ok)
	}
}

func TestRelaunchPlanUsesLaunchServicesInsideBundle(t *testing.T) {
	plan := RelaunchPlanFor("/Applications/My App.app/Contents/MacOS/Rakko",
		[]string{"--data-dir", "/tmp/a b", "--show"}, 4321)
	if plan.Exec != "/bin/sh" || len(plan.Args) != 2 || plan.Args[0] != "-c" {
		t.Fatalf("relaunch plan is not a shell waiter: %+v", plan)
	}
	script := plan.Args[1]
	for _, want := range []string{
		"kill -0 4321", "sleep 0.1", "sleep 0.3",
		"exec /usr/bin/open -n '/Applications/My App.app'",
		"--args '--data-dir' '/tmp/a b' '--show'",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("relaunch script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "Contents/MacOS") {
		t.Fatalf("a bundled relaunch must not exec the binary directly:\n%s", script)
	}
	// No arguments: open is called without an empty --args.
	noArgs := RelaunchPlanFor("/tmp/My.app/Contents/MacOS/My", nil, 9).Args[1]
	if !strings.Contains(noArgs, "exec /usr/bin/open -n '/tmp/My.app'") || strings.Contains(noArgs, "--args") {
		t.Fatalf("empty argument list produced --args:\n%s", noArgs)
	}
}

func TestRelaunchPlanFallsBackOutsideBundle(t *testing.T) {
	plan := RelaunchPlanFor("/tmp/Rakko", []string{"--data-dir", "/tmp/a b"}, 4321)
	script := plan.Args[1]
	for _, want := range []string{
		"kill -0 4321",
		"exec '/tmp/Rakko' '--data-dir' '/tmp/a b'",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("fallback script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "/usr/bin/open") {
		t.Fatalf("a bare executable must be started directly:\n%s", script)
	}
	// A path that merely looks app-ish but is not Contents/MacOS also falls
	// back rather than opening the wrong bundle.
	odd := RelaunchPlanFor("/tmp/Not.app/tool", nil, 7).Args[1]
	if !strings.Contains(odd, "exec '/tmp/Not.app/tool'") {
		t.Fatalf("odd path was treated as a bundle:\n%s", odd)
	}
	quoted := RelaunchPlanFor("/tmp/it's", nil, 7).Args[1]
	if !strings.Contains(quoted, `exec '/tmp/it'\''s'`) {
		t.Fatalf("single quote was not escaped: %s", quoted)
	}
}

func TestAppBundleForExecutable(t *testing.T) {
	for _, tt := range []struct {
		exe  string
		want string
		ok   bool
	}{
		{"/Applications/Rakko.app/Contents/MacOS/Rakko", "/Applications/Rakko.app", true},
		{"/tmp/a b/My App.app/Contents/MacOS/My App", "/tmp/a b/My App.app", true},
		{"/tmp/Rakko", "", false},
		{"/tmp/Not.app/tool", "", false},
		{"/Contents/MacOS/Rakko", "", false},
		{"", "", false},
	} {
		got, ok := platform.AppBundleForExecutable(tt.exe)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("AppBundleForExecutable(%q) = %q,%v; want %q,%v", tt.exe, got, ok, tt.want, tt.ok)
		}
	}
}
