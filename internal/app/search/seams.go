package search

// The system calls the search makes. New fills them with the real
// implementations; a headless test replaces the ones it must fake so no
// Spotlight query or real timer runs.

import (
	"time"

	"rakko/internal/platform"
)

// Seams are the OS calls behind the query and its debounce.
type Seams struct {
	Start func(term string, scope platform.SearchScope, limit int, emit func([]platform.SearchHit), done func()) func()
	After func(time.Duration, func()) *time.Timer
	Warm  func()
}

// DefaultSeams is the real seam set.
func DefaultSeams() Seams {
	return Seams{
		Start: func(term string, scope platform.SearchScope, limit int, emit func([]platform.SearchHit), done func()) func() {
			return platform.StartSearch(term, scope, limit, emit, done).Cancel
		},
		After: time.AfterFunc,
		Warm:  platform.WarmSearch,
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.Start == nil {
		s.Start = d.Start
	}
	if s.After == nil {
		s.After = d.After
	}
	if s.Warm == nil {
		s.Warm = d.Warm
	}
	return s
}
