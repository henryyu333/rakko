package tools

// Browser downloads in ~/Downloads: Safari's `.download` bundles (their
// Info.plist carries the bytes received and the total), and Chrome/Edge/
// Brave `.crdownload` and Firefox `.part` files (their size is what has
// arrived; the total is not published). A running download holds the notch
// wings; when the temporary file disappears and the final file exists, the
// completion capsule names it and a click puts it into the tray.
//
// Reading the folder needs Full Disk Access. The probe runs before the
// first directory read, so an ungranted app never touches ~/Downloads and
// therefore never triggers the system's folder prompt: downloads simply
// do nothing.

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/l10n"
	"rakko/internal/paint"
	"rakko/internal/platform"
	"rakko/locales"
)

const (
	downloadPollInterval = time.Second
	// fullDiskProbeInterval is how often the Full Disk Access probe (which
	// opens the TCC database) is repeated. Granting it in System Settings
	// starts the watcher within half a minute.
	fullDiskProbeInterval = 30 * time.Second
	// downloadScanFailureLimit is how many consecutive read errors of an
	// unknown kind are tolerated before the wings are paused. A missing or
	// non-directory Downloads folder pauses at once.
	downloadScanFailureLimit = 3
	// downloadPauseMax bounds how long a pause may keep its baseline: a
	// folder that was unreadable that long may have seen dozens of
	// unrelated completions, so the first scan re-baselines in silence
	// instead of naming files the user finished minutes ago.
	downloadPauseMax = 2 * time.Minute
	// downloadStaleAfter is how long a partial may go untouched before it
	// counts as abandoned. A browser that crashed or quit mid-download
	// never removes its `.crdownload`/`.part`/`.download` file, and a
	// 0-byte one would otherwise hold the wings on "0 B" forever. A
	// download that resumes writes to the file again, so its modification
	// time moves forward and it is shown again.
	downloadStaleAfter = 24 * time.Hour
	// downloadIdleAfter is how long a partial may stop growing and still count
	// as a download in flight. A browser that pauses or loses the network
	// keeps its .crdownload/.part/.download untouched; past this it no longer
	// holds the wings or the panel chip. The scan still tracks it, so a
	// resumed download shows again and a finished one still gets its notice.
	downloadIdleAfter = 60 * time.Second
	// downloadClockSkew is how far a partial's modification time may sit
	// ahead of the scan's clock and still count as a write. The browser and
	// the scan read the same clock, so a stamp can only lead by the moment
	// between the scan's clock read and the file's write; a larger lead
	// means the clock moved backwards (or the file came from another
	// machine), and that stamp proves nothing about a writer.
	downloadClockSkew = time.Minute
)

// DownloadFile is one browser download that is still in flight.
type DownloadFile struct {
	Temp   string // the temporary file/bundle
	Name   string // final file name
	Target string // final path
	Done   int64
	Total  int64 // 0 when the browser does not say
	Mod    time.Time
	Rate   float64 // bytes per second, smoothed; 0 until two scans have seen it grow
}

// DownloadProgress is the persistent activity's snapshot.
type DownloadProgress struct {
	File  DownloadFile
	Count int // further downloads beyond the newest
}

// DownloadPercent is the wings' right side for a known total.
func DownloadPercent(f DownloadFile) string {
	if f.Total <= 0 {
		return ""
	}
	return strconv.Itoa(int(math.Floor(float64(f.Done)*100/float64(f.Total)+0.5))) + "%"
}

// DownloadMegabytes renders the bytes received when the total is unknown.
func DownloadMegabytes(done int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	if done < kb {
		return fmt.Sprintf("%d B", done)
	}
	if done < mb {
		return fmt.Sprintf("%.0f KB", float64(done)/kb)
	}
	return fmt.Sprintf("%.1f MB", float64(done)/mb)
}

// DownloadLabel is the accessible description of the wings.
func DownloadLabel(l locales.Messages, dl DownloadProgress) string {
	if dl.File.Total > 0 {
		return l.DownloadWings(dl.File.Name, DownloadPercent(dl.File))
	}
	return l.DownloadWings(dl.File.Name, DownloadMegabytes(dl.File.Done))
}

// DownloadsSeams are the folder, the scanner and the Full Disk Access probe;
// tests feed a temporary folder and never probe TCC.
type DownloadsSeams struct {
	Dir        func() (string, error)
	Scan       func(string, time.Time) ([]DownloadFile, error)
	Allowed    func() bool
	FileExists func(string) bool
}

func (s DownloadsSeams) withDefaults() DownloadsSeams {
	if s.Dir == nil {
		s.Dir = platform.DownloadsDir
	}
	if s.Scan == nil {
		s.Scan = scanDownloadDir
	}
	if s.Allowed == nil {
		s.Allowed = platform.CanReadDownloads
	}
	if s.FileExists == nil {
		s.FileExists = func(path string) bool {
			st, err := os.Stat(path)
			return err == nil && st.Mode().IsRegular()
		}
	}
	return s
}

// Downloads watches one folder and projects it onto the notch.
type Downloads struct {
	host  Host
	seams DownloadsSeams
	next  time.Time

	probeAt time.Time
	canRead bool

	items     []DownloadFile
	prev      map[string]DownloadFile
	grewAt    map[string]time.Time
	scannedAt time.Time
	seeded    bool
	failures  int
	// pausedAt is when the current string of failed scans began. The wings
	// are cleared but the baseline is kept, so a completion that happened
	// while the folder was unreadable still gets its notice.
	pausedAt time.Time
}

// NewDownloads wires the download watcher into the shell.
func NewDownloads(host Host, seams DownloadsSeams) *Downloads {
	return &Downloads{host: host, seams: seams.withDefaults(), prev: map[string]DownloadFile{}, grewAt: map[string]time.Time{}}
}

func (m *Downloads) Tick(now time.Time) {
	if now.Before(m.next) {
		return
	}
	m.next = now.Add(downloadPollInterval)
	if !m.host.Settings().LiveActivities.Downloads {
		m.reset()
		return
	}
	// Probe first, read second: a missing grant must stop every directory
	// access, not merely suppress what it finds.
	if m.probeAt.IsZero() || now.Sub(m.probeAt) >= fullDiskProbeInterval {
		m.probeAt = now
		m.canRead = m.seams.Allowed()
	}
	if !m.canRead {
		m.pause(now)
		return
	}
	dir, err := m.seams.Dir()
	if err != nil || dir == "" {
		m.pause(now)
		return
	}
	files, err := m.seams.Scan(dir, now)
	if err != nil {
		// One transient error may pass; a folder that stays unreadable must
		// not leave the wings frozen on an old download forever.
		if m.pausedAt.IsZero() {
			m.pausedAt = now
		}
		m.failures++
		if errors.Is(err, fs.ErrNotExist) || platform.IsNotDirectory(err) ||
			m.failures >= downloadScanFailureLimit {
			m.pause(now)
		}
		return // never diff against a failed scan: no false 已下载
	}
	m.failures = 0
	files = sortDownloads(files)
	if m.grewAt == nil {
		m.grewAt = map[string]time.Time{}
	}
	for i := range files {
		f := &files[i]
		old, seen := m.prev[f.Temp]
		switch {
		case !seen:
			if f.Mod.IsZero() {
				m.grewAt[f.Temp] = now
			} else {
				m.grewAt[f.Temp] = f.Mod
			}
			f.Rate = 0
		case f.Done > old.Done:
			m.grewAt[f.Temp] = now
			inst := 0.0
			if elapsed := now.Sub(m.scannedAt).Seconds(); elapsed > 0 {
				inst = float64(f.Done-old.Done) / elapsed
			}
			if old.Rate == 0 {
				f.Rate = inst
			} else {
				f.Rate = 0.5*old.Rate + 0.5*inst
			}
		default:
			f.Rate = 0.5 * old.Rate
		}
	}
	cur := make(map[string]DownloadFile, len(files))
	for _, f := range files {
		cur[f.Temp] = f
	}
	for temp := range m.grewAt {
		if _, still := cur[temp]; !still {
			delete(m.grewAt, temp)
		}
	}
	if m.seeded {
		// The pause's first good scan diffs against the kept baseline:
		// files that finished while the folder was unreadable are results
		// the user has not seen yet. A pause longer than downloadPauseMax
		// re-baselines silently instead — those completions are old news.
		if paused := m.pausedAt; paused.IsZero() || now.Sub(paused) <= downloadPauseMax {
			// Collected first and ordered by completion time (then target),
			// so one scan's completions form one notice in a stable order.
			var done []DownloadFile
			for temp, old := range m.prev {
				if _, still := cur[temp]; still {
					continue
				}
				if old.Target == "" || !m.seams.FileExists(old.Target) {
					continue
				}
				done = append(done, old)
			}
			sort.SliceStable(done, func(i, j int) bool {
				if !done[i].Mod.Equal(done[j].Mod) {
					return done[i].Mod.Before(done[j].Mod)
				}
				return done[i].Target < done[j].Target
			})
			if len(done) > 0 {
				paths := make([]string, 0, len(done))
				for _, old := range done {
					paths = append(paths, old.Target)
				}
				m.host.LiveDownloaded(paths, now)
			}
		}
	}
	m.pausedAt = time.Time{}
	m.seeded = true
	m.prev = cur
	m.scannedAt = now
	var visible []DownloadFile
	for _, f := range files {
		if downloadIdleAfter >= now.Sub(m.grewAt[f.Temp]) {
			visible = append(visible, f)
		}
	}
	changed := !sameDownloads(m.items, visible)
	m.items = visible
	if changed && m.host.HasWindow() {
		m.host.InvalidatePanel()
	}
}

// pause stops showing the in-flight downloads but keeps what the next scan
// must be compared with: the folder may be unreadable for a while, and a
// download that finished inside that window is still a result worth
// announcing. Only the switch going off forgets the baseline (reset).
func (m *Downloads) pause(now time.Time) {
	if m.pausedAt.IsZero() {
		m.pausedAt = now
	}
	if len(m.items) == 0 {
		return
	}
	m.items = nil
	if m.host.HasWindow() {
		m.host.InvalidatePanel()
	}
}

// reset forgets everything in flight: used when the switch is off, so
// re-enabling starts from a fresh baseline without firing completions for
// downloads that ran meanwhile.
func (m *Downloads) reset() {
	if len(m.items) > 0 && m.host.HasWindow() {
		m.host.InvalidatePanel()
	}
	m.items, m.prev, m.seeded = nil, map[string]DownloadFile{}, false
	m.grewAt = map[string]time.Time{}
	m.scannedAt = time.Time{}
	m.failures = 0
	m.pausedAt = time.Time{}
}

// active reports whether a download currently owns the wings.
func (m *Downloads) Active() bool {
	return len(m.items) > 0 && m.host.Settings().LiveActivities.Downloads
}

// progress is the newest download and how many others run behind it.
func (m *Downloads) Progress() DownloadProgress {
	if len(m.items) == 0 {
		return DownloadProgress{}
	}
	return DownloadProgress{File: m.items[0], Count: len(m.items) - 1}
}

// live is the panel's left-ear chip while a download runs.
func (m *Downloads) Live() bool { return m.Active() }

// chip draws the same 22pt capsule as a conversion job: the progress ring
// and its number.
func (m *Downloads) Chip() ui.Element {
	dl := m.Progress()
	f := dl.File
	text := DownloadPercent(f)
	if f.Total <= 0 {
		text = DownloadMegabytes(f.Done)
	}
	label := l10n.Loc().DownloadChip(f.Name, text)
	chip := ui.Row().Key("dl-chip").Style(style.Height(chipH), style.Radius(chipH/2), style.Background(fill1), style.Padding(0, 3, 0, 7), style.Gap(4), style.Align(style.Center)).Label(label).Tooltip(label)
	chip.Children(func() {
		ring := ui.Box().Key("dl-chip-ring").Style(style.Width(16), style.Height(16))
		var spin *ui.Animated
		if f.Total <= 0 && !reduceMotion() {
			spin = ui.Loop(time.Second, ui.Linear)
		}
		ring.Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, float32(6)
			var track ui.Path
			track.Circle(cx, cy, rad)
			p.StrokePath(&track, 2, fill3)
			if f.Total > 0 {
				frac := min(max(float32(f.Done)/float32(f.Total), 0), 1)
				paint.ArcAt(p, cx, cy, rad, 0.75, frac, 2, accent)
			} else {
				k := float32(0)
				if spin != nil {
					k = spin.Peek()
				}
				paint.ArcAt(p, cx, cy, rad, k, 0.28, 2, accent)
				if spin != nil {
					p.RepaintNext()
				}
			}
		})
		ui.Text(text).Style(style.SingleLine(true), style.FontSize(9.5), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(ink))
	})
	return chip
}

// sortDownloads puts the newest first; the ties follow the name so the
// choice never flickers between frames.
func sortDownloads(files []DownloadFile) []DownloadFile {
	sort.SliceStable(files, func(i, j int) bool {
		if !files[i].Mod.Equal(files[j].Mod) {
			return files[i].Mod.After(files[j].Mod)
		}
		return files[i].Name < files[j].Name
	})
	return files
}

func sameDownloads(a, b []DownloadFile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Temp != b[i].Temp || a[i].Done != b[i].Done || a[i].Total != b[i].Total {
			return false
		}
	}
	return true
}

// scanDownloadDir lists the downloads in flight. Partials older than
// downloadStaleAfter are not in flight any more: they are the leftovers of
// a browser that quit, and drawing them keeps a dead progress bar on the
// rakko. Their modification time is the whole test, so a resumed download
// reappears on the scan after the browser writes to it.
func scanDownloadDir(dir string, now time.Time) ([]DownloadFile, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []DownloadFile
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		var f DownloadFile
		var ok bool
		switch {
		case strings.HasSuffix(name, ".download") && e.IsDir():
			f, ok = safariDownload(path)
		case strings.HasSuffix(name, ".crdownload") || strings.HasSuffix(name, ".part"):
			if e.IsDir() {
				continue
			}
			// Stat the file itself rather than trusting the directory
			// entry: on Windows the entry for a file another process is
			// writing keeps the size and modification time from
			// creation (measured on the test machine 2026-12-12: still
			// 0 bytes while megabytes landed), so only a fresh stat
			// sees the growth. The HFS+/APFS entry is exact, so this
			// is right on both platforms.
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			suffix := ".crdownload"
			if strings.HasSuffix(name, ".part") {
				suffix = ".part"
			}
			target := filepath.Join(dir, strings.TrimSuffix(name, suffix))
			f, ok = DownloadFile{
				Temp: path, Name: filepath.Base(target), Target: target,
				Done: info.Size(), Mod: info.ModTime(),
			}, true
		}
		if ok && partialInFlight(f.Mod, now) {
			out = append(out, f)
		}
	}
	return out, nil
}

// partialInFlight reports whether a partial file is still being written. A
// zero modification time means the platform could not say how old it is, and
// hiding a live download over a missing timestamp would be a guess. A
// timestamp far ahead of now is not a write either: see downloadClockSkew.
func partialInFlight(mod, now time.Time) bool {
	if mod.IsZero() {
		return true
	}
	age := now.Sub(mod)
	return age >= -downloadClockSkew && age <= downloadStaleAfter
}

// nextTick is the next folder scan.
func (m *Downloads) NextTick(now time.Time) time.Time {
	if m.next.IsZero() {
		return now
	}
	return m.next
}

// ScanDownloadDir lists the downloads in flight; the shell's tests and the
// Windows scanner both drive the same function.
func ScanDownloadDir(dir string, now time.Time) ([]DownloadFile, error) {
	return scanDownloadDir(dir, now)
}
