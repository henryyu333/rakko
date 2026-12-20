package tools

// The downloads scanner is shared by the Mac and the Windows app: Chrome,
// Edge and Firefox leave the same `.crdownload`/`.part` files behind on
// both, so these tests drive it against a temporary folder on either
// platform. Safari's `.download` bundle is the darwin-only addition and is
// covered in live_test.go.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rakko/internal/settings"
)

// writePartial creates a browser's temporary file holding n bytes.
func writePartial(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

// touchPartial stamps a temporary file as if the browser had written it at
// the given time, which is the only thing the staleness rule reads.
func touchPartial(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// partialNames indexes a scan by the final file name.
func partialNames(files []DownloadFile) map[string]DownloadFile {
	out := make(map[string]DownloadFile, len(files))
	for _, f := range files {
		out[f.Name] = f
	}
	return out
}

// A download that has just started is in flight before any byte lands:
// Chrome creates the temporary file with its first write, and a slow server
// can leave it empty for several seconds, so the wings must show it.
func TestDownloadScanShowsAPartialThatJustStarted(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	chrome := filepath.Join(dir, "未确认 545995.crdownload")
	writePartial(t, chrome, 0)
	touchPartial(t, chrome, now.Add(-2*time.Second))
	firefox := filepath.Join(dir, "linux.iso.part")
	writePartial(t, firefox, 0)
	touchPartial(t, firefox, now)

	files, err := scanDownloadDir(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	got := partialNames(files)
	if len(got) != 2 {
		t.Fatalf("scan found %d downloads: %+v", len(got), files)
	}
	for name, f := range got {
		if f.Done != 0 {
			t.Fatalf("%q holds %d bytes, want the empty temporary file", name, f.Done)
		}
	}
	if f, ok := got["未确认 545995"]; !ok || DownloadMegabytes(f.Done) != "0 B" {
		t.Fatalf("a running download with no bytes yet reads %q: %+v",
			DownloadMegabytes(f.Done), got)
	}
}

// A browser that is killed mid-download leaves its temporary file behind:
// the 0-byte `.crdownload` from months ago must not hold the wings on "0 B",
// while the file a browser writes right now stays in flight.
func TestDownloadScanDropsTheAbandonedZeroBytePartial(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	stale := now.Add(-120 * 24 * time.Hour)
	abandoned := filepath.Join(dir, "未确认 545995.crdownload")
	writePartial(t, abandoned, 0)
	touchPartial(t, abandoned, stale)
	stalled := filepath.Join(dir, "linux.iso.part")
	writePartial(t, stalled, 512)
	touchPartial(t, stalled, stale)
	running := filepath.Join(dir, "movie.mp4.crdownload")
	writePartial(t, running, 700)
	touchPartial(t, running, now.Add(-time.Second))

	files, err := scanDownloadDir(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "movie.mp4" {
		t.Fatalf("scan kept %+v, want only the running download", files)
	}

	// 继续 in Chrome writes to the same file again: the modification time
	// moves and the download is in flight again.
	touchPartial(t, abandoned, now)
	files, err = scanDownloadDir(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	got := partialNames(files)
	if len(got) != 2 {
		t.Fatalf("the resumed download did not come back: %+v", files)
	}
	if _, ok := got["未确认 545995"]; !ok {
		t.Fatalf("the resumed download is missing: %+v", files)
	}
	if _, ok := got["linux.iso"]; ok {
		t.Fatalf("the untouched Firefox partial came back: %+v", files)
	}
}

// partialInFlight is the whole staleness rule, so its edges are its own
// test: a fresh write, an abandoned one, a timestamp the platform could not
// report, and a stamp ahead of the scan's clock.
func TestPartialInFlightEdges(t *testing.T) {
	now := time.Date(2026, time.November, 17, 20, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		mod  time.Time
		want bool
	}{
		{"written now", now, true},
		{"written a second from now", now.Add(time.Second), true},
		{"written four months ago", now.Add(-120 * 24 * time.Hour), false},
		{"written just inside the window", now.Add(-downloadStaleAfter + time.Minute), true},
		{"written just outside the window", now.Add(-downloadStaleAfter - time.Minute), false},
		{"no timestamp", time.Time{}, true},
		{"stamped two days ahead", now.Add(48 * time.Hour), false},
	}
	for _, tc := range cases {
		if got := partialInFlight(tc.mod, now); got != tc.want {
			t.Errorf("%s: partialInFlight = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The wings, not just the scan: an abandoned temporary file leaves the
// download activity off, and a download that has just started turns it on,
// reading "0 B" until the first bytes land.
func TestDownloadsModuleIgnoresAnAbandonedZeroBytePartial(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	abandoned := filepath.Join(dir, "未确认 545995.crdownload")
	writePartial(t, abandoned, 0)
	touchPartial(t, abandoned, now.Add(-120*24*time.Hour))

	h := newFixtureHost()
	m := NewDownloads(h, DownloadsSeams{
		Dir:     func() (string, error) { return dir, nil },
		Scan:    scanDownloadDir,
		Allowed: func() bool { return true },
	})
	m.Tick(now)
	if m.Active() {
		t.Fatalf("the abandoned partial holds the wings: %+v", m.items)
	}
	if got := m.Progress(); got.File.Name != "" || got.Count != 0 {
		t.Fatalf("progress on an abandoned partial = %+v", got)
	}

	// The user starts a download and Chrome creates the temporary file at
	// once; the scan after it appears owns the wings although it is empty.
	fresh := filepath.Join(dir, "notes.txt.crdownload")
	writePartial(t, fresh, 0)
	touchPartial(t, fresh, now)
	m.next = time.Time{}
	m.Tick(now.Add(2 * time.Second))
	if !m.Active() {
		t.Fatalf("the new download is not active: %+v", m.items)
	}
	f := m.Progress().File
	if f.Name != "notes.txt" || f.Done != 0 {
		t.Fatalf("progress = %+v", f)
	}
	if got := DownloadMegabytes(f.Done); got != "0 B" {
		t.Fatalf("the chip reads %q, want 0 B", got)
	}
}

// A browser holds its .crdownload open and keeps writing to it. On
// Windows the directory entry for such a file keeps the size and
// modification time it had at creation, so a scan that reads the entry
// (the old os.ReadDir Info path) reports the download as still empty
// however much has landed. The scan must stat the file itself. The
// writer is a child process (below) that holds the file open until the
// parent has scanned, so the result cannot pass merely because the
// writer finished and closed the handle.
func TestScanDownloadDirSeesFileWrittenByAnotherProcess(t *testing.T) {
	if os.Getenv("RAKKO_DL_HELPER_PROCESS") == "1" {
		return
	}
	dir := t.TempDir()
	partial := filepath.Join(dir, "x.bin.crdownload")
	release := partial + ".release"
	exe := os.Args[0]
	if !filepath.IsAbs(exe) {
		if wd, err := os.Getwd(); err == nil {
			exe = filepath.Join(wd, exe)
		}
	}
	var out bytes.Buffer
	cmd := exec.Command(exe, "-test.run=^TestDownloadScanWriterHelperProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "RAKKO_DL_HELPER_PROCESS=1", "RAKKO_DL_HELPER_FILE="+partial)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.WriteFile(release, []byte("go"), 0o644)
		_ = cmd.Wait()
	}()

	const target = 1 * 1024 * 1024
	var got int64
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		files, err := scanDownloadDir(dir, time.Now())
		if err == nil {
			for _, f := range files {
				if f.Done > got {
					got = f.Done
				}
			}
		}
		if got >= target {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if target > got {
		t.Fatalf("scan saw %d bytes of a file another process has written past %d bytes; writer output: %s", got, target, out.String())
	}
}

// TestDownloadScanWriterHelperProcess is the child-process writer for
// TestScanDownloadDirSeesFileWrittenByAnotherProcess. Without the env
// marker it does nothing, so ordinary test runs skip it. It writes 2 MiB
// in 64 KiB chunks, then holds the file open until the release file
// appears beside it.
func TestDownloadScanWriterHelperProcess(t *testing.T) {
	if os.Getenv("RAKKO_DL_HELPER_PROCESS") != "1" {
		return
	}
	path := os.Getenv("RAKKO_DL_HELPER_FILE")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	chunk := make([]byte, 64*1024)
	for range 32 {
		if _, err := f.Write(chunk); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path + ".release"); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// recalledDownloads is a fixture host that remembers each completion
// notice's paths.
type recalledDownloads struct {
	*fixtureHost
	notices [][]string
}

func (h *recalledDownloads) LiveDownloaded(paths []string, _ time.Time) {
	h.notices = append(h.notices, append([]string(nil), paths...))
}

func newDownloadTestHost() *recalledDownloads {
	h := &recalledDownloads{fixtureHost: newFixtureHost()}
	h.UpdateSettings(func(s *settings.Settings) { s.LiveActivities.Downloads = true })
	return h
}

// A browser that pauses (or loses the network) stops writing for good
// stretches: after a minute without growth the partial no longer counts
// as a download in flight, however fresh the scan still finds it. When
// it grows again it comes back, and when it finally finishes the
// completion notice still fires: the scan kept tracking it throughout.
func TestDownloadsModuleForgetsAStalledPartialAndStillNoticesItsFinish(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	temp := filepath.Join(dir, "movie.bin.crdownload")
	target := filepath.Join(dir, "movie.bin")
	current := []DownloadFile{{
		Temp: temp, Name: "movie.bin", Target: target, Done: 1024, Mod: now,
	}}
	h := newDownloadTestHost()
	m := NewDownloads(h, DownloadsSeams{
		Dir: func() (string, error) { return dir, nil },
		Scan: func(string, time.Time) ([]DownloadFile, error) {
			out := make([]DownloadFile, len(current))
			copy(out, current)
			return out, nil
		},
		Allowed: func() bool { return true },
	})

	m.Tick(now)
	if !m.Active() || m.Progress().File.Name != "movie.bin" {
		t.Fatalf("a fresh download is not running: items=%+v", m.items)
	}
	m.Tick(now.Add(61 * time.Second))
	if len(m.items) != 0 || m.Active() {
		t.Fatalf("a partial stalled for 61s still runs: items=%+v", m.items)
	}

	current[0].Done = 2048
	m.Tick(now.Add(62 * time.Second))
	if !m.Active() {
		t.Fatalf("the resumed download did not come back: %+v", m.items)
	}

	if err := os.WriteFile(target, []byte("done"), 0o644); err != nil {
		t.Fatal(err)
	}
	current = nil
	m.Tick(now.Add(63 * time.Second))
	found := false
	for _, paths := range h.notices {
		if len(paths) == 1 && paths[0] == target {
			found = true
		}
	}
	if !found {
		t.Fatalf("finishing the stalled download posted no notice: notices=%v", h.notices)
	}
}

// The first scan to see a partial uses the file's own modification time
// as the last-growth moment: a leftover that stopped growing five
// minutes ago (inside the day-long scan window) must not light the
// wings for a minute before being forgotten.
func TestDownloadsModuleIgnoresAPartialThatStoppedGrowingBeforeItWasSeen(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	partial := filepath.Join(dir, "old.bin.crdownload")
	writePartial(t, partial, 4096)
	touchPartial(t, partial, now.Add(-5*time.Minute))

	h := newDownloadTestHost()
	m := NewDownloads(h, DownloadsSeams{
		Dir:     func() (string, error) { return dir, nil },
		Scan:    scanDownloadDir,
		Allowed: func() bool { return true },
	})
	m.Tick(now)
	if len(m.items) != 0 {
		t.Fatalf("a partial idle since before the first scan is shown: %+v", m.items)
	}
}

// The rate is the growth between two scans, smoothed by half against
// the previous rate so a browser's chunked writes do not make it jump:
// 0, then +1 MiB in a second, then +2 MiB in a second reads 1 MiB/s and
// then 1.5 MiB/s.
func TestDownloadsModuleRateIsSmoothedGrowthPerSecond(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	temp := filepath.Join(dir, "movie.bin.crdownload")
	done := int64(0)
	h := newDownloadTestHost()
	m := NewDownloads(h, DownloadsSeams{
		Dir: func() (string, error) { return dir, nil },
		Scan: func(string, time.Time) ([]DownloadFile, error) {
			return []DownloadFile{{
				Temp: temp, Name: "movie.bin", Target: filepath.Join(dir, "movie.bin"),
				Done: done, Mod: now,
			}}, nil
		},
		Allowed: func() bool { return true },
	})

	m.Tick(now)
	if len(m.items) != 1 || m.items[0].Rate != 0 {
		t.Fatalf("first scan rate = %+v, want one item at rate 0", m.items)
	}
	done = 1 * 1024 * 1024
	m.Tick(now.Add(time.Second))
	if len(m.items) != 1 {
		t.Fatalf("second scan items = %+v", m.items)
	}
	if got, want := m.items[0].Rate, float64(1024*1024); got != want {
		t.Fatalf("rate after 1 MiB in 1s = %v, want %v", got, want)
	}
	done = 3 * 1024 * 1024
	m.Tick(now.Add(2 * time.Second))
	if len(m.items) != 1 {
		t.Fatalf("third scan items = %+v", m.items)
	}
	if got, want := m.items[0].Rate, 1.5*1024*1024; got != want {
		t.Fatalf("rate after +2 MiB in 1s = %v, want %v (0.5*1 + 0.5*2 MiB/s)", got, want)
	}
}
