// Package selection is the list selection the panel's pages share:
// Finder-style, a click selects one item, ⌘-click adds or removes one,
// ⇧-click selects the range from the last plain or ⌘-clicked item.
package selection

import (
	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

// Set is the selected ids and the anchor a ⇧-click ranges from.
type Set struct {
	ids    map[string]bool
	anchor string
}

func (s *Set) Has(id string) bool { return s.ids[id] }

func (s *Set) Count() int { return len(s.ids) }

// Anchor is the id a ⇧-click ranges from; "" with nothing selected.
func (s *Set) Anchor() string { return s.anchor }

// IDs returns a copy of the selected ids.
func (s *Set) IDs() map[string]bool {
	out := make(map[string]bool, len(s.ids))
	for id := range s.ids {
		out[id] = true
	}
	return out
}

func (s *Set) Clear() {
	s.ids, s.anchor = nil, ""
}

// Only selects id alone.
func (s *Set) Only(id string) {
	s.ids, s.anchor = map[string]bool{id: true}, id
}

// OnlyAll selects exactly ids (a batch of new items), anchored at the
// first; no ids clears the selection.
func (s *Set) OnlyAll(ids []string) {
	if len(ids) == 0 {
		s.Clear()
		return
	}
	s.ids, s.anchor = make(map[string]bool, len(ids)), ids[0]
	for _, id := range ids {
		s.ids[id] = true
	}
}

// Click applies a click on id with mods; items is the list in display order.
func (s *Set) Click(items []store.Item, id string, mods ui.Modifiers) {
	switch {
	case mods&ui.Cmd != 0:
		if s.ids[id] {
			delete(s.ids, id)
		} else {
			if s.ids == nil {
				s.ids = map[string]bool{}
			}
			s.ids[id] = true
		}
		s.anchor = id
	case mods&ui.Shift != 0 && s.anchor != "":
		from, to := Index(items, s.anchor), Index(items, id)
		if from < 0 || to < 0 {
			s.Only(id)
			return
		}
		if from > to {
			from, to = to, from
		}
		s.ids = make(map[string]bool, to-from+1)
		for _, it := range items[from : to+1] {
			s.ids[it.ID] = true
		}
	default:
		s.Only(id)
	}
}

// KeepExisting forgets items that are no longer in the list.
func (s *Set) KeepExisting(items []store.Item) {
	if len(s.ids) == 0 {
		return
	}
	present := make(map[string]bool, len(items))
	for _, it := range items {
		present[it.ID] = true
	}
	for id := range s.ids {
		if !present[id] {
			delete(s.ids, id)
		}
	}
	if !present[s.anchor] {
		s.anchor = ""
	}
}

// Chosen returns the selected items in display order.
func (s *Set) Chosen(items []store.Item) []store.Item {
	var out []store.Item
	for _, it := range items {
		if s.ids[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// Index finds id's row in items, or -1 when it is absent.
func Index(items []store.Item, id string) int {
	for i, it := range items {
		if it.ID == id {
			return i
		}
	}
	return -1
}
