package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestExtractToolHelper is the fake archive tool the watchdog tests run as
// a child process. It returns at once unless the test asked for a behavior.
func TestExtractToolHelper(t *testing.T) {
	mode := os.Getenv("RAKKO_EXTRACT_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "silent":
		// A plain select{} makes the Go runtime declare a deadlock and
		// exit; a long sleep keeps the tool alive until the watchdog
		// kills it.
		time.Sleep(24 * time.Hour)
	case "tick":
		for end := time.Now().Add(1800 * time.Millisecond); time.Now().Before(end); {
			fmt.Println("progress")
			time.Sleep(20 * time.Millisecond)
		}
	case "stage":
		stage := os.Getenv("RAKKO_EXTRACT_STAGE")
		pad := make([]byte, 1024)
		for end := time.Now().Add(1800 * time.Millisecond); time.Now().Before(end); {
			_ = os.WriteFile(filepath.Join(stage, "part"), pad, 0o600)
			pad = append(pad, 1)
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func withExtractStall(t *testing.T, timeout, probe time.Duration) {
	t.Helper()
	oldTimeout, oldProbe := extractStallTimeout, extractStallProbe
	extractStallTimeout, extractStallProbe = timeout, probe
	t.Cleanup(func() { extractStallTimeout, extractStallProbe = oldTimeout, oldProbe })
}

func runExtractHelper(t *testing.T, mode, stage string) ([]byte, error) {
	t.Helper()
	t.Setenv("RAKKO_EXTRACT_HELPER", mode)
	t.Setenv("RAKKO_EXTRACT_STAGE", stage)
	return extractWithTool(os.Args[0], []string{"-test.run=^TestExtractToolHelper$"}, stage, nil)
}

// TestExtractWatchdogKillsASilentTool: a tool that neither prints nor
// writes is hung; the watchdog kills it and reports the stall.
func TestExtractWatchdogKillsASilentTool(t *testing.T) {
	withExtractStall(t, 250*time.Millisecond, 25*time.Millisecond)
	stage := t.TempDir()
	start := time.Now()
	if _, err := runExtractHelper(t, "silent", stage); !errors.Is(err, errExtractStalled) {
		t.Fatalf("silent tool error = %v, want the stall error", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("the watchdog took %v to end a silent tool", elapsed)
	}
}

// TestExtractWatchdogKeepsATalkingTool: a slow tool that keeps printing is
// working, not hung, even when it runs past the stall timeout.
func TestExtractWatchdogKeepsATalkingTool(t *testing.T) {
	withExtractStall(t, 1200*time.Millisecond, 50*time.Millisecond)
	start := time.Now()
	if _, err := runExtractHelper(t, "tick", ""); err != nil {
		t.Fatalf("a talking tool was killed: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond {
		t.Fatalf("the helper exited after %v, before the timeout was exercised", elapsed)
	}
}

// TestExtractWatchdogKeepsAWritingTool: extraction prints nothing, so a
// tool that keeps writing its staging folder is making progress too.
func TestExtractWatchdogKeepsAWritingTool(t *testing.T) {
	withExtractStall(t, 1200*time.Millisecond, 50*time.Millisecond)
	stage := t.TempDir()
	start := time.Now()
	if _, err := runExtractHelper(t, "stage", stage); err != nil {
		t.Fatalf("a writing tool was killed: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond {
		t.Fatalf("the helper exited after %v, before the timeout was exercised", elapsed)
	}
	if _, err := os.Stat(filepath.Join(stage, "part")); err != nil {
		t.Fatalf("the helper wrote nothing to stage: %v", err)
	}
}
