package search

// The home search's 便利贴 group: the notes' text lives in memory, so the
// group appears with the clipboard's on the first keystroke instead of
// after a file read. The index is rebuilt when the notes themselves
// change — a save, a change another editor made, a search field that just
// took the keyboard — and never while typing.

import (
	"rakko/internal/note"
)

// noteIndex is the notes' text as the last scan read it.
type noteIndex struct {
	docs  []note.Doc
	built bool // a scan ran; stale says another has to
	stale bool
}

// NoteStale asks for the next search to scan the notes again: a save, an
// outside change and a search field taking the keyboard all call it.
func (f *Feature) NoteStale() { f.notes.stale = true }

// noteDocs returns the notes the group searches, scanning the folder only
// when something invalidated the index.
func (f *Feature) noteDocs() []note.Doc {
	if f.host.DataDir() == "" {
		return nil
	}
	if f.notes.built && !f.notes.stale {
		return f.notes.docs
	}
	docs, err := f.host.NoteDocs()
	if err != nil {
		f.host.Report(err)
		docs = f.notes.docs // the notes the last good scan found
	}
	f.notes = noteIndex{docs: docs, built: true}
	return docs
}

// noteHits are the group's note matches for q: a heading hit before a body
// hit and the newest first — exactly the note.Search order.
func noteHits(docs []note.Doc, q string) []note.Hit {
	return note.Search(docs, q)
}
