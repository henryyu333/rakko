package platform

// The Word converter and the screen-OCR paths all go through RecognizeText;
// its lock is the one guarantee that two Vision/WinRT jobs never overlap.

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecognizeTextSerializesEveryCaller(t *testing.T) {
	old := recognizeTextFn
	t.Cleanup(func() { recognizeTextFn = old })
	var inFlight atomic.Int32
	var maxSeen atomic.Int32
	release := make(chan struct{})
	recognizeTextFn = func(string) ([]string, error) {
		n := inFlight.Add(1)
		for {
			seen := maxSeen.Load()
			if n <= seen || maxSeen.CompareAndSwap(seen, n) {
				break
			}
		}
		<-release
		inFlight.Add(-1)
		return []string{"字"}, nil
	}

	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			if _, err := RecognizeText("picture"); err != nil {
				t.Errorf("RecognizeText: %v", err)
			}
		}()
	}
	// Give both callers time to reach the lock; the second waits there.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := maxSeen.Load(); got != 1 {
		t.Fatalf("%d recognition jobs ran at once; callers must serialize", got)
	}
}
