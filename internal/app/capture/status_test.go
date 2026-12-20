package capture

// The screen-text round's status timing: the progress capsule waits for the
// quiet window, a silent cancel still repaints, and the progress timer
// dispatches both the repaint and the monitor wake to the main thread.

import (
	"testing"
	"time"
)

func TestOCRLiveStatusWaitsForDelay(t *testing.T) {
	f, h := testFeature(t)
	start := time.Now()
	f.ocrScan, f.ocrBusyAt, f.ocrRunID = true, start, 3
	if _, _, live := f.LiveStatus(start.Add(OCRProgressDelay - time.Millisecond)); live {
		t.Fatal("the capsule showed before the quiet window ended")
	}
	text, token, live := f.LiveStatus(start.Add(OCRProgressDelay))
	if !live || text != h.loc.OcrProgress() || token != 3 {
		t.Fatalf("live status = %q %v %v", text, token, live)
	}
	f.ocrScan = false
	if _, _, live := f.LiveStatus(start.Add(time.Second)); live {
		t.Fatal("a finished round stayed live")
	}
}

func TestOCRCancelRepaints(t *testing.T) {
	f, h := testFeature(t)
	f.finishScreenOCR(time.NewTimer(time.Hour), "", false, nil) // Esc 取消
	if h.invalidates != 1 {
		t.Fatalf("silent finish repainted %d times, want 1", h.invalidates)
	}
}

func TestOCRProgressTimerDispatchesTheWake(t *testing.T) {
	var fire func()
	f, h := testFeature(t)
	f.seams.OCRAfter = func(_ time.Duration, fn func()) *time.Timer {
		fire = fn
		return time.NewTimer(time.Hour)
	}
	f.seams.OCRWork = func(func()) {}
	f.StartScreenOCR()
	if fire == nil {
		t.Fatal("the round armed no progress timer")
	}
	fire()
	if h.invalidates != 1 || h.wakes != 1 {
		t.Fatalf("timer dispatched invalidates=%d wakes=%d, want 1 and 1", h.invalidates, h.wakes)
	}
}
