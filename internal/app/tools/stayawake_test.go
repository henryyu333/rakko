//go:build darwin

package tools

import (
	"errors"
	"testing"
	"time"

	"rakko/internal/platform"
)

// fakePower replaces the IOKit calls: it hands out fresh ids, records the
// released ones and can be told to fail creation.
type fakePower struct {
	live  map[platform.PowerAssertionID]bool
	next  platform.PowerAssertionID
	fail  error // create returns this while set
	kinds []platform.PowerAssertionKind
}

func newFakePower() *fakePower {
	return &fakePower{live: map[platform.PowerAssertionID]bool{}, next: 1}
}

func (f *fakePower) create(kind platform.PowerAssertionKind) (platform.PowerAssertionID, error) {
	if f.fail != nil {
		return 0, f.fail
	}
	f.kinds = append(f.kinds, kind)
	f.next++
	f.live[f.next] = true
	return f.next, nil
}

func (f *fakePower) release(id platform.PowerAssertionID) {
	delete(f.live, id)
}

func (f *fakePower) held() int { return len(f.live) }

func newAwakeStub(p *fakePower) *Awake {
	return NewAwake(newFixtureHost(), &Cards{}, AwakeSeams{
		Create:  p.create,
		Release: p.release,
	})
}

func TestAwakeTimedRelease(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, 30*time.Minute)
	if !m.Active() || p.held() != 1 {
		t.Fatalf("started: active=%v held=%d", m.Active(), p.held())
	}
	m.Tick(now.Add(29 * time.Minute))
	if !m.Active() {
		t.Fatal("released before the deadline")
	}
	m.Tick(now.Add(30 * time.Minute))
	if m.Active() || p.held() != 0 {
		t.Fatalf("deadline passed: active=%v held=%d", m.Active(), p.held())
	}
}

func TestAwakeRepickRearms(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, 30*time.Minute)
	m.Start(now.Add(10*time.Minute), time.Hour)
	// The old hold must still be the only one (same type: no re-create),
	// and the deadline moved to now+70min.
	if p.held() != 1 || len(p.kinds) != 1 {
		t.Fatalf("repick: held=%d creates=%d", p.held(), len(p.kinds))
	}
	m.Tick(now.Add(10*time.Minute + 30*time.Minute))
	if !m.Active() {
		t.Fatal("expired at the old deadline")
	}
	m.Tick(now.Add(10*time.Minute + time.Hour))
	if m.Active() || p.held() != 0 {
		t.Fatalf("new deadline: active=%v held=%d", m.Active(), p.held())
	}
}

func TestAwakeStopAndNeverExpire(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, 0) // 一直
	m.Tick(now.Add(100 * time.Hour))
	if !m.Active() {
		t.Fatal("一直 expired")
	}
	m.Stop(now)
	if m.Active() || p.held() != 0 {
		t.Fatalf("stop: active=%v held=%d", m.Active(), p.held())
	}
	if m.remainText(now) != "" {
		t.Fatalf("stopped module reports %q", m.remainText(now))
	}
}

func TestAwakeDisplaySwitch(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, time.Hour)
	m.SetDisplay(now, true)
	if p.held() != 1 || p.kinds[1] != platform.PowerAssertDisplaySleep {
		t.Fatalf("display on: held=%d kinds=%v", p.held(), p.kinds)
	}
	m.SetDisplay(now, false)
	if p.held() != 1 || p.kinds[2] != platform.PowerAssertSystemSleep {
		t.Fatalf("display off: held=%d kinds=%v", p.held(), p.kinds)
	}
	// Same value is a no-op: no third assertion.
	m.SetDisplay(now, false)
	if len(p.kinds) != 3 {
		t.Fatalf("no-op toggle created %d assertions", len(p.kinds))
	}
	// Toggled while off: the next start uses the display type.
	m.Stop(now)
	m.SetDisplay(now, true)
	m.Start(now, time.Hour)
	if p.kinds[3] != platform.PowerAssertDisplaySleep {
		t.Fatalf("started with kind %v, want display", p.kinds[3])
	}
}

func TestAwakeDisplaySwitchFailure(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, time.Hour)
	old := m.id
	p.fail = errors.New("denied")
	m.SetDisplay(now, true)
	if m.display || m.id != old || p.held() != 1 {
		t.Fatalf("failed switch: display=%v id=%d held=%d", m.display, m.id, p.held())
	}
}

func TestAwakeCreateFailure(t *testing.T) {
	p := newFakePower()
	p.fail = errors.New("denied")
	m := newAwakeStub(p)
	m.Start(time.Now(), time.Hour)
	if m.Active() || p.held() != 0 {
		t.Fatalf("failed create: active=%v held=%d", m.Active(), p.held())
	}
	h := m.host.(*fixtureHost)
	if len(h.toasts) == 0 {
		t.Fatal("failed create reported no toast")
	}
}

// pmset prints an empty `named:` for non-ASCII names, so the hold's name
// must be plain ASCII to stay visible in `pmset -g assertions`.
func TestAwakeAssertionNameIsASCII(t *testing.T) {
	if awakeAssertionName != "Rakko Stay Awake" {
		t.Fatalf("assertion name = %q, want %q", awakeAssertionName, "Rakko Stay Awake")
	}
	for i, r := range awakeAssertionName {
		if r > 127 {
			t.Fatalf("assertion name has non-ASCII %q at byte %d", r, i)
		}
	}
}

func TestAwakeRemainText(t *testing.T) {
	p := newFakePower()
	m := newAwakeStub(p)
	now := time.Now()
	m.Start(now, 90*time.Second)
	if got := m.remainText(now); got != "剩余 1:30" {
		t.Fatalf("remain %q", got)
	}
	m.Start(now, 0)
	if got := m.remainText(now); got != "直到关闭" {
		t.Fatalf("一直 remain %q", got)
	}
}
