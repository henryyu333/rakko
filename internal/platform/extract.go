package platform

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// extractWithTool runs the system's archive tool (bsdtar / tar.exe) with
// separated stdout/stderr, 50ms cancel polling and a stall watchdog.
//
// Extraction prints nothing: a silent tool is normal and a large archive
// may take minutes. Progress therefore means any new output or a change in
// the staging folder's file count/size. When neither happens for
// extractStallTimeout the tool is treated as hung, killed, and the caller
// gets errExtractStalled through its ordinary failure path (the staging
// folder is removed by the extraction job and the converter's one slot is
// released there).
func extractWithTool(bin string, args []string, stage string, canceled func() bool) ([]byte, error) {
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	activity := &extractActivity{last: time.Now()}
	cmd.Stdout = activityWriter{w: &stdout, activity: activity}
	cmd.Stderr = activityWriter{w: &stderr, activity: activity}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	// Capture the two clocks before the goroutine starts: production never
	// writes them, but tests restore them after the call and the watchdog
	// must not read the globals afterwards.
	timeout, probeEvery := extractStallTimeout, extractStallProbe
	var stalled atomic.Bool
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		cancelTick := time.NewTicker(50 * time.Millisecond)
		defer cancelTick.Stop()
		probe := time.NewTicker(probeEvery)
		defer probe.Stop()
		var lastSig string
		var haveSig bool
		for {
			select {
			case <-done:
				return
			case <-cancelTick.C:
				if canceled != nil && canceled() {
					_ = cmd.Process.Kill()
				}
			case <-probe.C:
				if stage != "" {
					sig := stageSignature(stage)
					if !haveSig || sig != lastSig {
						lastSig, haveSig = sig, true
						activity.touch()
					}
				}
				if activity.idle() > timeout {
					stalled.Store(true)
					_ = cmd.Process.Kill()
				}
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	<-watchDone
	if err != nil && stalled.Load() {
		return stdout.Bytes(), errExtractStalled
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), errors.New(msg)
	}
	return stdout.Bytes(), nil
}

// The watchdog's two clocks are variables so a test can shorten them; the
// defaults leave a genuinely slow archive alone: one that keeps writing
// files refreshes its stage signature long before the timeout.
var (
	extractStallTimeout = 5 * time.Minute
	extractStallProbe   = 5 * time.Second
)

// errExtractStalled is the watchdog's failure: the tool neither printed
// nor wrote anything for the whole timeout.
var errExtractStalled = errors.New("解压工具长时间没有进展，已停止")

// extractActivity is the last time the tool printed or its staging folder
// changed, shared by the two stream writers and the probe.
type extractActivity struct {
	mu   sync.Mutex
	last time.Time
}

func (a *extractActivity) touch() {
	a.mu.Lock()
	a.last = time.Now()
	a.mu.Unlock()
}

func (a *extractActivity) idle() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Since(a.last)
}

// activityWriter marks the tool's output as progress while keeping the
// bytes for the caller.
type activityWriter struct {
	w        io.Writer
	activity *extractActivity
}

func (w activityWriter) Write(p []byte) (int, error) {
	if len(p) != 0 {
		w.activity.touch()
	}
	return w.w.Write(p)
}

// stageSignature is a cheap summary of what the extraction has written so
// far: the file count, their total size, and the newest modification time.
// A large single file growing, or another entry appearing, changes it; a
// hung tool leaves it alone.
func stageSignature(dir string) string {
	var files int
	var size, newest int64
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		files++
		if info, err := d.Info(); err == nil {
			size += info.Size()
			if m := info.ModTime().UnixNano(); m > newest {
				newest = m
			}
		}
		return nil
	})
	return fmt.Sprintf("%d:%d:%d", files, size, newest)
}
