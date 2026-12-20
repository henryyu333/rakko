package tools

import (
	"testing"
	"time"
)

func TestClockEditNudgesAndLimits(t *testing.T) {
	e := &timerEdit{h: 23, m: 59, s: 59, field: 1}
	e.nudge(1)
	if e.m != 0 {
		t.Fatalf("minute wrap = %d", e.m)
	}
	e.field = 0
	e.nudge(1)
	if e.h != 0 {
		t.Fatalf("hour wrap = %d", e.h)
	}
	e.field = 2
	e.raw = "7"
	e.typeDigits()
	if e.s != 7 {
		t.Fatalf("typed seconds = %d", e.s)
	}
	e.raw = "99"
	e.typeDigits()
	if e.s != 9 {
		t.Fatalf("out-of-range digit = %d", e.s)
	}
	e.raw = "123"
	e.typeDigits()
	if e.raw != "23" || e.s != 23 {
		t.Fatalf("third digit = raw %q value %d", e.raw, e.s)
	}
}

func TestClockTextFormats(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00"},
		{9 * time.Second, "0:09"},
		{59 * time.Second, "0:59"},
		{time.Minute, "1:00"},
		{59*time.Minute + 59*time.Second, "59:59"},
		{time.Hour, "1:00:00"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
		{23*time.Hour + 59*time.Minute + 59*time.Second, "23:59:59"},
	}
	for _, c := range cases {
		if got := ClockText(c.d); got != c.want {
			t.Errorf("ClockText(%v) = %q, want %q", c.d, got, c.want)
		}
	}
	// The countdown rounds a partial second up, so it starts on its whole
	// length and reaches 0:00 only at the deadline.
	if got := ClockTextCeil(4*time.Minute + 59*time.Second + 500*time.Millisecond); got != "5:00" {
		t.Errorf("ceil = %q, want 5:00", got)
	}
	if got := ClockTextCeil(500 * time.Millisecond); got != "0:01" {
		t.Errorf("ceil under a second = %q, want 0:01", got)
	}
}
