package platform

// Position is shared by every platform: the anchors, paused state, clamping,
// streams without a duration and the default rate all run on both.

import (
	"testing"
	"time"
)

func TestNowPlayingPosition(t *testing.T) {
	base := time.Unix(1000, 0)
	other := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name string
		st   NowPlayingState
		now  time.Time
		want float64
	}{
		{
			name: "received anchor while playing",
			st:   NowPlayingState{Playing: true, Elapsed: 10, Rate: 1, Duration: 300, Received: base},
			now:  base.Add(2500 * time.Millisecond),
			want: 12.5,
		},
		{
			name: "info anchor while playing",
			st:   NowPlayingState{Playing: true, Elapsed: 30, Rate: 1, InfoAt: other, Duration: 200},
			now:  other.Add(5 * time.Second),
			want: 35,
		},
		{
			name: "paused stays frozen",
			st:   NowPlayingState{Playing: false, Elapsed: 10, Rate: 1, Duration: 300, Received: base},
			now:  base.Add(time.Hour),
			want: 10,
		},
		{
			name: "paused with zero rate stays frozen",
			st:   NowPlayingState{Playing: false, Rate: 0, Elapsed: 30, InfoAt: other, Duration: 200},
			now:  other.Add(5 * time.Second),
			want: 30,
		},
		{
			name: "clamped to duration",
			st:   NowPlayingState{Playing: true, Elapsed: 299, Rate: 1, Duration: 300, Received: base},
			now:  base.Add(time.Minute),
			want: 300,
		},
		{
			name: "clamped to duration with info anchor",
			st:   NowPlayingState{Playing: true, Rate: 1, Elapsed: 30, InfoAt: other, Duration: 200},
			now:  other.Add(time.Hour),
			want: 200,
		},
		{
			name: "negative elapsed clamps to zero",
			st:   NowPlayingState{Playing: false, Elapsed: -5, Received: base},
			now:  base,
			want: 0,
		},
		{
			name: "negative live elapsed clamps to zero",
			st:   NowPlayingState{Playing: true, Rate: 1, Elapsed: -5, InfoAt: other},
			now:  other,
			want: 0,
		},
		{
			name: "stream without duration advances",
			st:   NowPlayingState{Playing: true, Elapsed: 1, Rate: 1, Received: base},
			now:  base.Add(4 * time.Second),
			want: 5,
		},
		{
			name: "playing without a rate defaults to 1x",
			st:   NowPlayingState{Playing: true, Elapsed: 10, InfoAt: other},
			now:  other.Add(2 * time.Second),
			want: 12,
		},
	}
	for _, c := range cases {
		if got := c.st.Position(c.now); got != c.want {
			t.Errorf("%s: Position(%v) = %v, want %v", c.name, c.now, got, c.want)
		}
	}
}
