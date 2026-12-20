package search

// The home bar's search: the query in flight and the result data the sheet
// groups. The shell owns the field, the debounce's redraws, the icon cache
// and the rows' actions; the feature owns the index query, the notes' text
// index, and the matching of the tray, clipboard and notes sources through
// the narrow interfaces below.

import (
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"rakko/internal/note"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// A Host is everything the search needs from the shell. The shell assembles
// it from the tray state, the clipboard history, the notes and the frame's
// language; the search never imports another feature package.
type Host interface {
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// DataDir is where the notes folder lives; empty in a headless fixture.
	DataDir() string
	// OnUI runs fn where the shell's view state lives.
	OnUI(func())
	// Invalidate repaints the home bar and its results sheet.
	InvalidateHome()

	// TrayItems are the non-text items that may show on the tray page.
	TrayItems() []store.Item
	// ClipboardItems are the text captures that may show on the clipboard
	// page.
	ClipboardItems() []store.Item
	// NoteDocs lists the searchable notes; the feature caches them and asks
	// again when NoteStale reports a change.
	NoteDocs() ([]note.Doc, error)
	// ItemTitle is the item's title in the frame's language, as the tray and
	// clipboard rows draw it.
	ItemTitle(store.Item) string
	// ScreenshotTitle is a screenshot's name in the frame's regional formats
	// and language: typing what is on screen must find it.
	ScreenshotTitle(store.Item) string
}

// Kind says which group a result belongs to.
type Kind uint8

const (
	Tray Kind = iota
	Clipboard
	Note
	App
	Folder
	File
)

// Result is one search hit before the sheet draws it.
type Result struct {
	Kind Kind
	// Item is set for Tray and Clipboard rows.
	Item store.Item
	// Note is set for a 便利贴 row: its id, heading and matching line.
	Note note.Hit
	// Hit is set for an index row.
	Hit platform.SearchHit
}

// GroupMax caps one group's rows; the sheet's 330 pt also caps the total.
const GroupMax = 3

// homeDebounce is how long typing has to pause before the index is asked.
const homeDebounce = 80 * time.Millisecond

// debug logs the index's latency when RAKKO_SPOTLIGHT_DEBUG is set; the
// gate's timing runs read it instead of guessing from a video.
var debug = os.Getenv("RAKKO_SPOTLIGHT_DEBUG") != ""

// State is the query as the sheet last saw it: what text and mode the hits
// answer, and whether the index has finished.
type State struct {
	Query   string
	Scope   platform.SearchScope
	Hits    []platform.SearchHit
	Done    bool
	TypedAt time.Time
}

// Feature runs the bar's Spotlight query and matches the local sources the
// sheet groups.
type Feature struct {
	host  Host
	seams Seams

	query   string
	scope   platform.SearchScope
	items   []platform.SearchHit
	done    bool
	seq     int
	typedAt time.Time // when the field last changed, for the latency log
	painted time.Time // when the first row of this query was drawn
	timer   *time.Timer
	cancel  func()

	notes noteIndex
	warm  sync.Once
}

// New is the search with the real index calls.
func New(host Host) *Feature { return NewWithSeams(host, DefaultSeams()) }

// NewWithSeams is New with the index and timer replaced, for a headless test.
func NewWithSeams(host Host, seams Seams) *Feature {
	return &Feature{host: host, seams: seams.withDefaults()}
}

// Warm pays the index's per-process setup before the user's first keystroke,
// once per launch.
func (f *Feature) Warm() { f.warm.Do(f.seams.Warm) }

// Typed runs after the field's text changed: the previous query stops at
// once, the results it left are cleared, and a new query starts when typing
// pauses.
func (f *Feature) Typed(query string, scope platform.SearchScope) {
	q := trimmed(query)
	f.Cancel()
	f.items, f.done = nil, false
	f.query, f.typedAt = q, time.Now()
	f.painted = time.Time{}
	if q == "" {
		return
	}
	seq := f.seq
	f.timer = f.seams.After(homeDebounce, func() {
		f.host.OnUI(func() {
			if f.seq != seq || f.query != q {
				return
			}
			f.timer = nil
			f.start(q, seq, scope)
		})
	})
}

// Scoped moves the bar to another mode: the rows on screen answer the old
// mode and go at once; a typed term is asked of the new mode without waiting
// for the next keystroke.
func (f *Feature) Scoped(query string, scope platform.SearchScope) {
	q := trimmed(query)
	f.Cancel()
	f.items, f.done = nil, false
	f.query, f.typedAt = q, time.Now()
	f.painted = time.Time{}
	if q != "" {
		f.start(q, f.seq, scope)
	}
}

// Cancel stops the timer and the query in flight; a later batch belongs to a
// dead sequence and is dropped.
func (f *Feature) Cancel() {
	f.seq++
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
}

// Reset retires the query in flight, the hits it left and the mode: closing
// the panel and opening it again starts from the given scope.
func (f *Feature) Reset(scope platform.SearchScope) {
	f.Cancel()
	f.query, f.items, f.done = "", nil, false
	f.scope = scope
}

// Hits are the index's hits that answer query and scope.
func (f *Feature) Hits(query string, scope platform.SearchScope) []platform.SearchHit {
	if len(f.items) == 0 || f.scope != scope {
		return nil
	}
	if !equalFoldTrimmed(f.query, query) {
		return nil
	}
	return f.items
}

// Pending reports whether the bar is still waiting on the index for what it
// now shows: the sheet keeps 「没有找到」 for the end of a query.
func (f *Feature) Pending(query string, scope platform.SearchScope) bool {
	if trimmed(query) == "" {
		return false
	}
	return f.scope != scope || !f.done || !equalFoldTrimmed(f.query, query)
}

// Painted logs, under RAKKO_SPOTLIGHT_DEBUG, how long the current query's
// first row took to reach the screen after the last keystroke: the latency
// the gate's evidence reads. hasPath is true when a row on screen points at a
// file, the rows the log measures.
func (f *Feature) Painted(hasPath bool) {
	if !debug || !f.painted.IsZero() || !hasPath {
		return
	}
	log.Printf("spotlight %q: first row painted %v after the last keystroke",
		f.query, time.Since(f.typedAt).Round(time.Millisecond))
	f.painted = time.Now()
}

// State is the query state for a log line or a test.
func (f *Feature) State() State {
	s := State{Query: f.query, Scope: f.scope, Done: f.done, TypedAt: f.typedAt}
	s.Hits = append([]platform.SearchHit(nil), f.items...)
	return s
}

func (f *Feature) start(q string, seq int, scope platform.SearchScope) {
	started := time.Now()
	if debug {
		log.Printf("spotlight %q: query started %v after the last keystroke",
			q, time.Since(f.typedAt).Round(time.Millisecond))
	}
	f.scope = scope
	f.cancel = f.seams.Start(q, scope, 0, func(batch []platform.SearchHit) {
		if debug {
			log.Printf("spotlight %q: %d hits arrived %v after the query started",
				q, len(batch), time.Since(started).Round(time.Millisecond))
		}
		f.host.OnUI(func() {
			if f.seq != seq {
				return
			}
			if debug && len(f.items) == 0 && len(batch) > 0 {
				log.Printf("spotlight %q: first batch of %d after %v",
					q, len(batch), time.Since(f.typedAt).Round(time.Millisecond))
			}
			f.items = append(f.items, batch...)
			f.host.InvalidateHome()
		})
	}, func() {
		f.host.OnUI(func() {
			if f.seq != seq {
				return
			}
			f.done = true
			if debug {
				log.Printf("spotlight %q: done after %v, %d hits",
					q, time.Since(f.typedAt).Round(time.Millisecond), len(f.items))
			}
			f.host.InvalidateHome()
		})
	})
}

func trimmed(s string) string { return strings.TrimSpace(s) }

func equalFoldTrimmed(a, b string) bool {
	return strings.EqualFold(trimmed(a), trimmed(b))
}
