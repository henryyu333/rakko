package search

// Result data for the home sheet: the tray, clipboard and note sources the
// shell hands in, the index hits the query collected, and the grouping and
// ranking the sheet's sections follow.

import (
	"path/filepath"
	"slices"
	"strings"

	"rakko/internal/note"
	"rakko/internal/platform"
	"rakko/internal/store"
)

// Find matches q against every source the sheet shows, in the sheet's group
// order: tray, clipboard, 便利贴, then the index's apps, folders and files.
// Each group keeps its first GroupMax rows. A mode narrows the groups: 应用
// is the apps alone, 文件 is everything else but the apps.
func (f *Feature) Find(q string, scope platform.SearchScope) []Result {
	q = strings.ToLower(trimmed(q))
	if q == "" {
		return nil
	}
	var tray, clip, notes, apps, folders, files []Result
	var docs []note.Doc
	if scope != platform.ScopeApps {
		for _, it := range f.host.TrayItems() {
			if !f.matches(it, q) {
				continue
			}
			tray = append(tray, Result{Kind: Tray, Item: it})
		}
		for _, it := range f.host.ClipboardItems() {
			if !f.matches(it, q) {
				continue
			}
			clip = append(clip, Result{Kind: Clipboard, Item: it})
		}
		// The notes' text is indexed in memory: no file is read while typing.
		docs = f.noteDocs()
		for _, h := range note.Search(docs, q) {
			notes = append(notes, Result{Kind: Note, Note: h})
		}
	}
	// The index repeats what the tray already shows: those rows stay in the
	// tray group only — and a note file never shows twice, once as a
	// 便利贴 row and once as a Spotlight file.
	shown := map[string]bool{}
	for i, r := range tray {
		if i == GroupMax {
			break
		}
		shown[r.Item.Path] = true
	}
	for _, d := range docs {
		shown[filepath.Join(f.host.DataDir(), note.DirName, d.ID+note.FileExt)] = true
	}
	if items := f.Hits(q, scope); len(items) > 0 {
		ag, fg, fh := groupHits(q, items, shown)
		if scope != platform.ScopeFiles {
			for _, hit := range ag {
				apps = append(apps, Result{Kind: App, Hit: hit})
			}
		}
		if scope != platform.ScopeApps {
			for _, hit := range fg {
				folders = append(folders, Result{Kind: Folder, Hit: hit})
			}
			for _, hit := range fh {
				files = append(files, Result{Kind: File, Hit: hit})
			}
		}
	}
	var out []Result
	for _, g := range [][]Result{tray, clip, notes, apps, folders, files} {
		out = append(out, g[:min(len(g), GroupMax)]...)
	}
	return out
}

// matches reports whether item's title and searchable text contain q, which
// is already lower case and trimmed. A screenshot's name on screen counts
// too: typing what the user sees must find it; the stored compact form stays
// in the haystack for the way it was searched before.
func (f *Feature) matches(it store.Item, q string) bool {
	hay := strings.ToLower(f.host.ItemTitle(it) + " " + it.Text + " " + it.OCRText)
	if it.Kind == store.KindImage {
		hay += " " + strings.ToLower(f.host.ScreenshotTitle(it))
	}
	return strings.Contains(hay, q)
}

// groupHits splits the index's hits into the sheet's three Spotlight groups
// and orders each: rank, then the most recently used, then name. Paths
// already shown (the tray's rows) are skipped.
func groupHits(q string, items []platform.SearchHit, shown map[string]bool) (apps, folders, files []platform.SearchHit) {
	seen := make(map[string]bool, len(items))
	for _, hit := range items {
		if hit.Path == "" || seen[hit.Path] || shown[hit.Path] {
			continue
		}
		seen[hit.Path] = true
		switch {
		case hit.App:
			apps = append(apps, hit)
		case hit.Folder:
			folders = append(folders, hit)
		default:
			files = append(files, hit)
		}
	}
	for _, g := range [][]platform.SearchHit{apps, folders, files} {
		sortGroup(g, q)
	}
	return apps, folders, files
}

// sortGroup orders one Spotlight group: rank, then most recently used, then
// name. The rank and the lower-cased name are computed once per hit, not once
// per comparison: a large index result sorts in milliseconds instead of
// lower-casing every name on every comparison.
func sortGroup(g []platform.SearchHit, q string) {
	if len(g) < 2 {
		return
	}
	type ranked struct {
		hit  platform.SearchHit
		rank int
	}
	rs := make([]ranked, len(g))
	for i, h := range g {
		rs[i] = ranked{hit: h, rank: rank(h.Name, q)}
	}
	slices.SortStableFunc(rs, func(a, b ranked) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if !a.hit.LastUsed.Equal(b.hit.LastUsed) {
			if a.hit.LastUsed.After(b.hit.LastUsed) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.hit.Name, b.hit.Name)
	})
	for i := range g {
		g[i] = rs[i].hit
	}
}

// rank orders one group: a name that starts with the query first, then a name
// that contains it, then a hit only its text matched. q is lower case and
// trimmed.
func rank(name, q string) int {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, q):
		return 0
	case strings.Contains(n, q):
		return 1
	default:
		return 2
	}
}
