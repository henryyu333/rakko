package selection

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"rakko/internal/store"
)

func listOf(ids ...string) []store.Item {
	items := make([]store.Item, len(ids))
	for i, id := range ids {
		items[i] = store.Item{ID: id}
	}
	return items
}

func chosenIDs(s *Set, items []store.Item) []string {
	var out []string
	for _, it := range s.Chosen(items) {
		out = append(out, it.ID)
	}
	return out
}

func TestPlainClickSelectsOnlyThatItem(t *testing.T) {
	items := listOf("a", "b", "c")
	var s Set
	s.Click(items, "a", ui.Cmd)
	s.Click(items, "b", ui.Cmd)
	s.Click(items, "c", 0)
	if got := chosenIDs(&s, items); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("plain click kept %v selected; want only c", got)
	}
}

func TestCmdClickTogglesWithoutTouchingOthers(t *testing.T) {
	items := listOf("a", "b", "c")
	var s Set
	s.Click(items, "a", 0)
	s.Click(items, "c", ui.Cmd)
	s.Click(items, "a", ui.Cmd)
	if got := chosenIDs(&s, items); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("⌘-click toggling gave %v; want [c]", got)
	}
}

func TestShiftClickSelectsRangeInEitherDirection(t *testing.T) {
	items := listOf("a", "b", "c", "d", "e")
	var s Set
	s.Click(items, "d", 0)
	s.Click(items, "b", ui.Shift)
	if got := chosenIDs(&s, items); !slices.Equal(got, []string{"b", "c", "d"}) {
		t.Fatalf("upward range = %v", got)
	}
	// The anchor stays put: a second ⇧-click re-ranges from d.
	s.Click(items, "e", ui.Shift)
	if got := chosenIDs(&s, items); !slices.Equal(got, []string{"d", "e"}) {
		t.Fatalf("re-range from anchor = %v; want [d e]", got)
	}
}

func TestShiftClickWithoutAnchorSelectsOne(t *testing.T) {
	items := listOf("a", "b")
	var s Set
	s.Click(items, "b", ui.Shift)
	if got := chosenIDs(&s, items); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("⇧-click with nothing selected = %v", got)
	}
}

func TestRemovedItemsLeaveTheSelection(t *testing.T) {
	items := listOf("a", "b", "c")
	var s Set
	s.Click(items, "a", 0)
	s.Click(items, "c", ui.Shift)
	s.KeepExisting(listOf("a", "c"))
	if s.Count() != 2 || s.Has("b") {
		t.Fatalf("removed item still selected: %v", s.IDs())
	}
	// The anchor was kept (a still exists), so ranges still work.
	s.KeepExisting(listOf("c"))
	s.Click(listOf("c", "d"), "d", ui.Shift)
	if got := chosenIDs(&s, listOf("c", "d")); !slices.Equal(got, []string{"d"}) {
		t.Fatalf("range from a removed anchor = %v; want [d]", got)
	}
}
