//go:build darwin

package shell

// A now-playing helper made of pipes, for the shell tests that draw the
// player cards and wings without perl or MediaRemote.

import (
	"bufio"
	"context"
	"io"
	"testing"
	"time"

	apptools "rakko/internal/app/tools"
	"rakko/internal/platform"
)

type stubNowPlaying struct {
	mod   *apptools.NowPlaying
	lines io.WriteCloser
	cmds  chan string
}

func newStubNowPlaying(t *testing.T) *stubNowPlaying {
	t.Helper()
	cmdR, cmdW := io.Pipe()
	lineR, lineW := io.Pipe()
	s := &stubNowPlaying{lines: lineW, cmds: make(chan string, 8)}
	go func() {
		sc := bufio.NewScanner(cmdR)
		for sc.Scan() {
			s.cmds <- sc.Text()
		}
		close(s.cmds)
	}()
	host := platform.NewNowPlayingHostWithSource(func(ctx context.Context) (io.WriteCloser, io.ReadCloser, func() error, error) {
		wait := func() error { lineR.Close(); return nil }
		return cmdW, lineR, wait, nil
	})
	prev := launchSeams.ToolsSeams
	launchSeams.ToolsSeams = func() apptools.Seams {
		s := apptools.DefaultSeams()
		s.NowPlaying.NewHost = func() *platform.NowPlayingHost { return host }
		return s
	}
	t.Cleanup(func() {
		launchSeams.ToolsSeams = prev
		host.Stop()
		lineW.Close()
		cmdW.Close()
	})
	return s
}

// attach builds the shell's feature around the stub and ticks once so the
// helper starts.
func (s *stubNowPlaying) attach(a *rakko) {
	s.mod = a.playerFeature().Player()
	s.mod.Tick(time.Now())
}

func (s *stubNowPlaying) feed(t *testing.T, line string) platform.NowPlayingState {
	t.Helper()
	s.mod.Refresh(time.Now())
	before := s.mod.Snapshot()
	if _, err := io.WriteString(s.lines, line+"\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mod.Refresh(time.Now())
		if s.mod.Snapshot() != before {
			st, _ := s.mod.Track()
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("line %s did not change the module state", line)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (s *stubNowPlaying) expectCommand(t *testing.T, want string) {
	t.Helper()
	select {
	case got, ok := <-s.cmds:
		if !ok {
			t.Fatalf("the command pipe closed before %q arrived", want)
		}
		if got != want {
			t.Fatalf("the module sent %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no %q command arrived", want)
	}
}
