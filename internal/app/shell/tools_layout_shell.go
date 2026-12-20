package shell

// The tool page's shell-side storage and band sizing: layout.json's cache
// and write queue, the live chips' width estimate, and the availability
// rule the layout file asks. The page itself lives in internal/app/tools.

import (
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
)

// toolsLayout is the persisted arrangement. It loads lazily from
// layout.json, defaults first so the page never waits on the file. The
// copy carries the runtime answer for which widgets are switched off, so
// their entries take no cell without the file losing them.
func (a *rakko) toolsLayout() layout.Layout {
	if a.toolsLay == nil {
		l := layout.DefaultWith(a.settings.AIUsage.Enabled)
		if a.dataDir != "" {
			got, err := layout.LoadWith(a.dataDir, a.settings.AIUsage.Enabled)
			if err != nil {
				// Like settingsBroken: the page still draws, but the file
				// the user could repair stays untouched until restart.
				a.toolsLayBroken = true
				a.report(err)
			}
			l = got
		}
		a.toolsLay = &l
	}
	a.toolsLay.Inactive = a.inactiveWidget
	return *a.toolsLay
}

// toolsLayoutNow is the arrangement the page packs for sizing. The session
// frame asks every page for its box on every frame, long before the tools
// page is drawn, so this must not create or repair layout.json: it peeks
// at the loaded copy (or the defaults) and lets the page body do the one
// real load when the page is on screen.
func (a *rakko) toolsLayoutNow() layout.Layout {
	if a.toolsLay != nil {
		return *a.toolsLay
	}
	on := a.settings.AIUsage.Enabled
	if a.toolsLayPeek == nil || a.toolsLayPeekOn != on {
		l := layout.DefaultWith(on)
		a.toolsLayPeek, a.toolsLayPeekOn = &l, on
	}
	return *a.toolsLayPeek
}

// inactiveWidget reports widgets that are in layout.json but take no cell
// right now: a widget whose feature is off, or an id this build cannot
// draw. The catalogue answers availability; it never loads the page.
func (a *rakko) inactiveWidget(id string) bool {
	return a.toolsPage().InactiveWidget(id)
}

// mutateTools applies fn to a copy of the layout and saves it, reporting
// whether the change took. The in-memory copy is replaced only after the
// write succeeds, so a failed Write leaves both the file and the shown
// arrangement as they were — and the caller learns the card never moved;
// a load that failed (toolsLayBroken) latches writes off entirely — the
// page mutates for the session, the recoverable file stays put, which
// still counts as taken.
func (a *rakko) mutateTools(fn func(*layout.Layout)) bool {
	return a.mutateToolsChanged(func(l *layout.Layout) bool {
		fn(l)
		return true
	})
}

// mutateToolsChanged is mutateTools for an operation that knows whether it
// changed anything: fn reports it, and a false answer writes nothing — a
// refused gesture (a size that does not fit, a drop on an occupied cell)
// leaves the file untouched instead of rewriting the same layout.
func (a *rakko) mutateToolsChanged(fn func(*layout.Layout) bool) bool {
	return a.mutateToolsWrite(fn, false)
}

// mutateToolsInteractive commits the layout in memory immediately and moves
// durable layout.Write persistence off the drop frame onto the coalescing
// layoutSaveQueue on both platforms.
func (a *rakko) mutateToolsInteractive(fn func(*layout.Layout) bool) bool {
	return a.mutateToolsWrite(fn, true)
}

func (a *rakko) mutateToolsWrite(fn func(*layout.Layout) bool, deferWrite bool) bool {
	l := a.toolsLayout()
	l.Cards = slices.Clone(l.Cards)
	l.Pins = slices.Clone(l.Pins)
	if !fn(&l) {
		return false
	}
	if a.dataDir != "" && !a.toolsLayBroken {
		if deferWrite {
			if a.toolsSave == nil {
				a.toolsSave = &layoutSaveQueue{}
			}
			a.toolsSave.enqueue(a.dataDir, l, func(err error) {
				wrapped := fmt.Errorf("tools layout: %w", err)
				select {
				case <-a.stop:
					// During OnWillQuit, main thread is waiting in flushToolsLayout().
					log.Print(wrapped)
				default:
					go a.seam().RunOnMain(func() { a.report(wrapped) })
				}
			})
		} else {
			a.flushToolsLayout()
			if err := layout.Write(a.dataDir, l); err != nil {
				a.report(fmt.Errorf("tools layout: %w", err))
				return false // keep the pre-change layout and the file as they were
			}
		}
	}
	a.toolsLay = &l
	a.invalidatePanelView()
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.sysmonWidget() != nil && a.sysmonWidget().Needed() {
		a.sysmonWidget().Wake(time.Now())
	}
	return true
}

// flushToolsLayout blocks until any deferred layout.Write has finished.
func (a *rakko) flushToolsLayout() {
	if a.toolsSave != nil {
		a.toolsSave.flush()
	}
}

// layoutSaveQueue serializes durable layout.Write calls off the UI drop frame,
// coalescing rapid consecutive edits so the final arrangement always lands on disk.
type layoutSaveQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	running bool
	hasNext bool
	dir     string
	layout  layout.Layout
	write   func(string, layout.Layout) error
	onErr   func(error)
}

func (q *layoutSaveQueue) enqueue(dir string, l layout.Layout, onErr func(error)) {
	snap := l
	snap.Cards = slices.Clone(l.Cards)
	snap.Pins = slices.Clone(l.Pins)
	q.mu.Lock()
	if q.cond == nil {
		q.cond = sync.NewCond(&q.mu)
	}
	q.dir = dir
	q.layout = snap
	q.hasNext = true
	q.onErr = onErr
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	write := q.write
	if write == nil {
		write = layout.Write
	}
	q.mu.Unlock()

	go func() {
		for {
			q.mu.Lock()
			if !q.hasNext {
				q.running = false
				q.cond.Broadcast()
				q.mu.Unlock()
				return
			}
			dir, snap, errFn := q.dir, q.layout, q.onErr
			q.hasNext = false
			q.mu.Unlock()

			if err := write(dir, snap); err != nil && errFn != nil {
				errFn(err)
			}
		}
	}()
}

func (q *layoutSaveQueue) flush() {
	q.mu.Lock()
	for q.running || q.hasNext {
		if q.cond == nil {
			q.cond = sync.NewCond(&q.mu)
		}
		q.cond.Wait()
	}
	q.mu.Unlock()
}

// bandEarNeed is the width the band's live chips need on one side: the
// wider ear's chips and the gaps between them, as the band splits them now.
func (a *rakko) bandEarNeed() float32 {
	acts := a.liveActivities()
	leftIdx, _ := a.clockBandSplit(acts)
	var leftW, rightW float32
	var leftN, rightN int
	for i, act := range acts {
		w := a.toolChipW(act)
		if w <= 0 {
			continue
		}
		if i == leftIdx {
			leftW, leftN = leftW+w, leftN+1
		} else {
			rightW, rightN = rightW+w, rightN+1
		}
	}
	if leftN > 1 {
		leftW += float32(leftN - 1)
	}
	if rightN > 1 {
		rightW += float32(rightN - 1)
	}
	return max(leftW, rightW)
}

// bandEarW is the width one ear of the band has inside a panel that wide:
// the shell minus its padding, split by the camera housing when the style
// has one. The island's continuous band has no housing.
func (a *rakko) bandEarW(panelW float32) float32 {
	inner := panelW - 2*sheetPadX
	if a.notchW > 0 && !a.island {
		inner -= float32(a.notchW + 2*6)
	}
	return max(inner/2, 0)
}

// toolChipW estimates a live chip's drawn width. The band is laid out
// before the font is measured; this estimate leaves 3pt of slack per chip
// so the width the panel reserves never ellipsizes the real text.
func (a *rakko) toolChipW(act liveActivity) float32 {
	l := a.appLoc()
	switch t := act.(type) {
	case timerChip:
		return t.m.TimerChipWidth(l, liveTextWidth)
	case stopwatchChip:
		return t.m.StopwatchChipWidth(liveTextWidth)
	case fileopsModule:
		if t.host.fileopsFeature().CancelOpen() {
			return 2 + 2 + liveTextWidth(l.ConvCancel(), 9.5) + 3
		}
		return 2 + 2 + 16 + 3
	case downloadsModule:
		f := t.m.Progress().File
		text := apptools.DownloadPercent(f)
		if f.Total <= 0 {
			text = apptools.DownloadMegabytes(f.Done)
		}
		return 3 + 7 + 16 + 4 + liveTextWidth(text, 9.5) + 3
	case nowPlayingModule:
		return 2 + 2 + 16 + 3 + 10 + 3 + 18 + 3
	case awakeModule:
		return chipH
	}
	// An unknown live module draws whatever it wants; reserve a full ear
	// for it rather than clipping it.
	return 112
}

// resetToolsEdit ends editing and any gesture; called on hide and on
// leaving the page so re-entry starts clean.
func (a *rakko) resetToolsEdit() {
	if a.clockWidget() != nil && a.clockWidget().Editing() {
		a.clockWidget().EndEdit()
		if a.visible && a.focusMode {
			a.leaveFocusMode()
		}
	}
	if p := a.toolsPage(); p != nil {
		p.EndEditing()
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
	}
}
