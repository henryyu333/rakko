package note

// The headless host and fixtures the note's tests drive. The feature never
// sees a *rakko: this fake answers the same narrow Host the shell does.

import (
	"testing"

	"github.com/egoist/mygo"

	notestore "rakko/internal/note"
	"rakko/locales"
)

type testHost struct {
	dir      string
	lang     string
	reported []error
	stale    int

	panelFrame mygo.Rectangle
	pins       map[string]mygo.Rectangle

	invalidated     int
	pinsInvalidated []string
	hidden          int
	released        int
	quitting        bool
	priorPID        int
	closedPrev      []int
}

func (h *testHost) Report(err error)      { h.reported = append(h.reported, err) }
func (h *testHost) Loc() locales.Messages { return locales.In(h.lang) }
func (h *testHost) DataDir() string       { return h.dir }
func (h *testHost) Hide()                 { h.hidden++ }
func (h *testHost) ReleaseKeys()          { h.released++ }
func (h *testHost) Quitting() bool        { return h.quitting }
func (h *testHost) InvalidatePanel()      { h.invalidated++ }
func (h *testHost) InvalidatePins(cardIDs ...string) {
	for _, cardID := range cardIDs {
		if _, ok := h.pins[cardID]; ok {
			h.pinsInvalidated = append(h.pinsInvalidated, cardID)
		}
	}
}
func (h *testHost) PanelFrame() mygo.Rectangle { return h.panelFrame }
func (h *testHost) PinnedFrame(cardID string) (mygo.Rectangle, bool) {
	f, ok := h.pins[cardID]
	return f, ok
}
func (h *testHost) ClearShell(frame, area mygo.Rectangle) mygo.Rectangle { return frame }
func (h *testHost) PriorAppPID() int                                     { return h.priorPID }
func (h *testHost) WindowClosed(prevPID int)                             { h.closedPrev = append(h.closedPrev, prevPID) }
func (h *testHost) NoteStale()                                           { h.stale++ }

func watchlessSeams() Seams {
	s := defaultSeams()
	// The watcher's goroutine calls RunOnMain, which waits forever without an
	// app loop, so headless tests start none.
	s.WatchFile = func(string, func()) (*notestore.Watch, error) { return nil, nil }
	return s
}

func noteTestRakko(t *testing.T) (*testHost, *Feature) {
	t.Helper()
	h := &testHost{dir: t.TempDir(), lang: "zh-Hans", pins: map[string]mygo.Rectangle{}}
	n, err := NewWithSeams(h, watchlessSeams())
	if err != nil {
		t.Fatal(err)
	}
	if n == nil {
		t.Fatal("no note session")
	}
	t.Cleanup(n.Shutdown)
	return h, n
}
