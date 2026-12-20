//go:build darwin

package usage

// The Codex reset credit's state machine: the confirmation rechecks the
// usage it was opened for, the busy guard outlives a cancelled refresh until
// the post-consume answer returns, and a POST that already left refreshes
// even when its response failed.

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"rakko/internal/aiusage"
	"rakko/internal/settings"
)

func TestCodexResetConfirmRecheckBusyAndInFlightDrop(t *testing.T) {
	mainQ := make(chan func(), 32)
	var work atomic.Int64
	run := func(fn func()) {
		work.Add(1)
		go func() {
			defer work.Add(-1)
			fn()
		}()
	}
	dispatch := func(fn func()) { mainQ <- fn }
	t.Cleanup(func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if work.Load() == 0 && len(mainQ) == 0 {
				break
			}
			select {
			case fn := <-mainQ:
				fn()
			default:
			}
			time.Sleep(time.Millisecond)
		}
	})
	drainMain := func() {
		for {
			select {
			case fn := <-mainQ:
				fn()
			default:
				return
			}
		}
	}

	host := &fixtureHost{settings: settings.Default(), dataDir: t.TempDir(),
		visible: true, level: 2, page: PageID, window: true}

	// 1. Confirmation rechecks whether any window still has UsedPct > 0.
	var consumed atomic.Int32
	f := NewWithSeams(host, Deps{
		Now: time.Now,
		UseCodexReset: func(context.Context) (aiusage.ResetOutcome, error) {
			consumed.Add(1)
			return aiusage.ResetOutcome{Code: "reset", Windows: 2}, nil
		},
		GoWork: run,
	}, testSeams(host, dispatch))
	st := f.quotaState(aiusage.ToolCodex)
	st.latest = aiusage.Quota{
		Tool:         aiusage.ToolCodex,
		Status:       aiusage.QuotaOK,
		FetchedAt:    time.Now(),
		Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 50}},
		ResetCredits: &aiusage.ResetCredits{Count: 2, FirstID: "cr-1"},
	}
	f.requestUseCodexReset()
	if !f.codexResetConfirm {
		t.Fatal("expected confirmation dialog open")
	}
	// Polling clears usage before user confirms.
	st.latest.Windows = []aiusage.Window{{Name: "5 hours", UsedPct: 0}}
	f.confirmUseCodexReset()
	if consumed.Load() != 0 {
		t.Fatalf("consumed=%d when all windows became 0%% before confirm", consumed.Load())
	}

	// 2. Busy stays true until post-consume refresh arrives; in-flight pre-consume result is dropped.
	inFlightGate := make(chan struct{})
	postConsumeGate := make(chan struct{})
	var fetchCalls atomic.Int32
	f2 := NewWithSeams(host, Deps{
		Now: time.Now,
		FetchCodex: func(context.Context) aiusage.Quota {
			n := fetchCalls.Add(1)
			if n == 1 {
				<-inFlightGate
				return aiusage.Quota{
					Tool:         aiusage.ToolCodex,
					Status:       aiusage.QuotaOK,
					FetchedAt:    time.Now(),
					Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 80}},
					ResetCredits: &aiusage.ResetCredits{Count: 2, FirstID: "cr-1"},
				}
			}
			<-postConsumeGate
			return aiusage.Quota{
				Tool:         aiusage.ToolCodex,
				Status:       aiusage.QuotaOK,
				FetchedAt:    time.Now(),
				Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 0}},
				ResetCredits: &aiusage.ResetCredits{Count: 1, FirstID: "cr-2"},
			}
		},
		UseCodexReset: func(context.Context) (aiusage.ResetOutcome, error) {
			return aiusage.ResetOutcome{Code: "reset", Windows: 2}, nil
		},
		GoWork: run,
	}, testSeams(host, dispatch))
	st2 := f2.quotaState(aiusage.ToolCodex)
	st2.latest = aiusage.Quota{
		Tool:         aiusage.ToolCodex,
		Status:       aiusage.QuotaOK,
		FetchedAt:    time.Now(),
		Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 80}},
		ResetCredits: &aiusage.ResetCredits{Count: 2, FirstID: "cr-1"},
	}

	// Start an in-flight Codex fetch before consume.
	f2.startQuota(aiusage.ToolCodex)
	f2.requestUseCodexReset()
	f2.confirmUseCodexReset()
	// Wait for the reset callback to run on main.
	for range 40 {
		if fetchCalls.Load() >= 2 {
			break
		}
		drainMain()
		time.Sleep(10 * time.Millisecond)
	}
	if fetchCalls.Load() < 2 {
		t.Fatalf("expected post-consume Codex fetch to start even while pre-consume fetch was in flight; fetchCalls=%d", fetchCalls.Load())
	}
	if !f2.codexResetBusy {
		t.Fatal("expected codexResetBusy to stay true until post-consume refresh arrives")
	}

	// Release stale pre-consume fetch: must be dropped and keep codexResetBusy=true.
	close(inFlightGate)
	for range 15 {
		drainMain()
		time.Sleep(5 * time.Millisecond)
	}
	if !f2.codexResetBusy {
		t.Fatal("stale pre-consume fetch cleared codexResetBusy")
	}

	// Release post-consume fetch: updates count to 1 and clears codexResetBusy.
	close(postConsumeGate)
	for range 40 {
		if !f2.codexResetBusy {
			break
		}
		drainMain()
		time.Sleep(10 * time.Millisecond)
	}
	if f2.codexResetBusy {
		t.Fatal("codexResetBusy stayed true after post-consume refresh arrived")
	}
	q, _ := f2.QuotaShown(aiusage.ToolCodex)
	if q.ResetCredits == nil || q.ResetCredits.Count != 1 {
		t.Fatalf("after post-consume refresh, ResetCredits = %+v, want Count=1", q.ResetCredits)
	}

	// 3. When POST was sent but response failed, still refresh Codex credits/quota.
	var errRefreshes atomic.Int32
	f3 := NewWithSeams(host, Deps{
		Now: time.Now,
		FetchCodex: func(context.Context) aiusage.Quota {
			errRefreshes.Add(1)
			return aiusage.Quota{
				Tool:         aiusage.ToolCodex,
				Status:       aiusage.QuotaOK,
				FetchedAt:    time.Now(),
				Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 0}},
				ResetCredits: &aiusage.ResetCredits{Count: 1, FirstID: "cr-2"},
			}
		},
		UseCodexReset: func(context.Context) (aiusage.ResetOutcome, error) {
			return aiusage.ResetOutcome{PostSent: true}, context.DeadlineExceeded
		},
		GoWork: run,
	}, testSeams(host, dispatch))
	st3 := f3.quotaState(aiusage.ToolCodex)
	st3.latest = aiusage.Quota{
		Tool:         aiusage.ToolCodex,
		Status:       aiusage.QuotaOK,
		FetchedAt:    time.Now(),
		Windows:      []aiusage.Window{{Name: "5 hours", UsedPct: 60}},
		ResetCredits: &aiusage.ResetCredits{Count: 2, FirstID: "cr-1"},
	}
	f3.requestUseCodexReset()
	f3.confirmUseCodexReset()
	for range 40 {
		if errRefreshes.Load() > 0 && !f3.codexResetBusy {
			break
		}
		drainMain()
		time.Sleep(10 * time.Millisecond)
	}
	if errRefreshes.Load() == 0 || f3.codexResetBusy {
		t.Fatalf("after PostSent error: errRefreshes=%d codexResetBusy=%v", errRefreshes.Load(), f3.codexResetBusy)
	}
}
