package board

// The headless host and fixtures the whiteboard's tests drive. The feature
// never sees a *rakko: this fake answers the same narrow Host the shell does.

import (
	"testing"

	"github.com/egoist/mygo"

	"rakko/locales"
)

type testHost struct {
	dir      string
	lang     string
	reported []error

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

func newTestBoard(t *testing.T) (*testHost, *Feature) {
	t.Helper()
	return newTestBoardLang(t, "zh-Hans")
}

func newTestBoardLang(t *testing.T, lang string) (*testHost, *Feature) {
	t.Helper()
	h := &testHost{dir: t.TempDir(), lang: lang, pins: map[string]mygo.Rectangle{}}
	b, err := New(h)
	if err != nil {
		t.Fatal(err)
	}
	if b == nil {
		t.Fatal("New returned no board")
	}
	t.Cleanup(func() { _ = b.Shutdown() })
	return h, b
}
