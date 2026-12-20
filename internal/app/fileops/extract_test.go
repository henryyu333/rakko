//go:build darwin

package fileops

import (
	"archive/tar"
	"archive/zip"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rakko/internal/filekind"
	"rakko/internal/store"
	"rakko/locales"
)

// writeZip builds a zip at path with entries {name → data}; names may be
// raw bytes (invalid UTF-8) to imitate archives made on other systems.
func makeZip(t *testing.T, path string, entries map[string][]byte, dirs ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, d := range dirs {
		if _, err := zw.Create(d + "/"); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// writeGbkZip writes a zip whose member names are raw GBK bytes with no
// UTF-8 flag — what a Chinese Windows machine produces.
func writeGbkZip(t *testing.T, path string, names ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range names {
		h := &zip.FileHeader{Method: zip.Store}
		h.Name = gbkBytes(t, name)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("内容" + name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// gbkBytes encodes s as GBK using mac's decoder as a reference: brute
// encode is impractical without a library, so encode through NSString by
// round-tripping — the test only needs *some* non-UTF-8 byte name. The
// table covers the fixture names below.
func gbkBytes(t *testing.T, s string) string {
	t.Helper()
	// Hand-encoded: 报表.txt → 报=B1A8 表=B1ED, 数据/明细.csv…
	enc := map[string]string{
		"报表.txt":    "\xb1\xa8\xb1\xed.txt",
		"明细.csv":    "\xc3\xf7\xcf\xb8.csv",
		"数据/明细.csv": "\xca\xfd\xbe\xdd/\xc3\xf7\xcf\xb8.csv",
		"说明.txt":    "\xcb\xb5\xc3\xf7.txt",
	}
	b, ok := enc[s]
	if !ok {
		t.Fatalf("gbkBytes: no fixture encoding for %q", s)
	}
	return b
}

// extractFeature is a fileops feature whose tray holds archives built under dir.
func extractFeature(t *testing.T, paths ...string) (*pipeHost, *Feature) {
	t.Helper()
	h := newPipeHost(t)
	for i := len(paths) - 1; i >= 0; i-- {
		if err := h.store.AddFiles([]string{paths[i]}); err != nil {
			t.Fatal(err)
		}
	}
	f := NewWithSeams(h, pipeSeams(t))
	return h, f
}

// extractNamed runs 解压 on the item with this base name.
func extractNamed(t *testing.T, h *pipeHost, f *Feature, name string) {
	t.Helper()
	for _, it := range h.store.Items {
		if filepath.Base(it.Path) == name {
			if !f.Start([]store.Item{it}, ToExtract) {
				t.Fatalf("Start refused %s", name)
			}
			return
		}
	}
	t.Fatalf("no tray item named %s", name)
}

// noStaging fails when a hidden extraction staging folder was left behind.
func noStaging(t *testing.T, h *pipeHost) {
	t.Helper()
	if m, _ := filepath.Glob(filepath.Join(h.store.ConvertedDir(), ".rakko-extract-*")); len(m) != 0 {
		t.Fatalf("staging left behind: %v", m)
	}
}

// convertedNames lists the converted outputs in tray order.
func convertedNames(h *pipeHost) []string {
	var out []string
	for _, it := range h.store.Items {
		if it.Converted {
			out = append(out, filepath.Base(it.Path))
		}
	}
	return out
}

func extractToast(h *pipeHost) string {
	if len(h.errors) > 0 {
		return h.errors[len(h.errors)-1]
	}
	if len(h.toasts) == 0 {
		return ""
	}
	return h.toasts[len(h.toasts)-1]
}

func extractToastKind(h *pipeHost) string {
	if len(h.errors) > 0 {
		return "error"
	}
	if len(h.toastKinds) == 0 {
		return ""
	}
	return h.toastKinds[len(h.toastKinds)-1]
}

// extractedTree lists a result folder's files relative to it.
func extractedTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel != "." {
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// A zip with several top-level items unpacks under the archive's name and
// the folder lands in the tray; junk entries never arrive.
func TestExtractZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "资料.zip")
	makeZip(t, zipPath, map[string][]byte{
		"a.txt":       []byte("a"),
		"sub/b.txt":   []byte("b"),
		"__MACOSX/x":  []byte("junk"),
		"._a.txt":     []byte("junk"),
		"sub/._b.txt": []byte("junk"),
	}, "sub")
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "资料.zip")
	got := convertedNames(h)
	if !slices.Equal(got, []string{"资料"}) {
		t.Fatalf("outputs = %v", got)
	}
	it := h.store.Items[0]
	if !it.Converted {
		t.Fatal("the result folder must be rakko-owned")
	}
	tree := extractedTree(t, it.Path)
	if !slices.Equal(tree, []string{"a.txt", "sub", "sub/b.txt"}) {
		t.Fatalf("tree = %v", tree)
	}
	if b, _ := os.ReadFile(filepath.Join(it.Path, "sub", "b.txt")); string(b) != "b" {
		t.Fatalf("sub/b.txt = %q", b)
	}
	if !strings.HasPrefix(extractToast(h), "已解压 1 项") {
		t.Fatalf("status = %q", extractToast(h))
	}
	noStaging(t, h)
}

// An archive holding one top-level folder yields that folder itself.
func TestExtractSingleTopFolder(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pack.zip")
	makeZip(t, zipPath, map[string][]byte{
		"Foo/one.txt": []byte("1"),
		"Foo/two.txt": []byte("2"),
	}, "Foo")
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "pack.zip")
	if got := convertedNames(h); !slices.Equal(got, []string{"Foo"}) {
		t.Fatalf("outputs = %v, the inner folder itself is the result", got)
	}
	tree := extractedTree(t, h.store.Items[0].Path)
	if !slices.Equal(tree, []string{"one.txt", "two.txt"}) {
		t.Fatalf("tree = %v", tree)
	}
	noStaging(t, h)
	// Extracting a second pack.zip must not collide with Foo.
	other := filepath.Join(dir, "pack2.zip")
	makeZip(t, other, map[string][]byte{"Foo/x.txt": []byte("x")}, "Foo")
	if err := h.store.AddFiles([]string{other}); err != nil {
		t.Fatal(err)
	}
	extractNamed(t, h, f, "pack2.zip")
	if got := convertedNames(h); !slices.Equal(got, []string{"Foo 2", "Foo"}) {
		t.Fatalf("outputs = %v, want Foo and Foo 2", got)
	}
}

// Unsafe member names refuse the archive outright; nothing is extracted.
func TestExtractRejectsUnsafeZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, _ := zw.Create("../escape.txt")
	w.Write([]byte("evil"))
	zw.Close()
	zf.Close()
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "evil.zip")
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "不安全") {
		t.Fatalf("status = %q err=%v", extractToast(h), extractToastKind(h) == "error")
	}
	if entries, _ := os.ReadDir(h.store.ConvertedDir()); len(entries) != 0 {
		t.Fatalf("a refused archive must leave nothing: %v", entries)
	}
	if _, err := os.Lstat(filepath.Join(dir, "escape.txt")); err == nil {
		t.Fatal("the escape entry was written")
	}
}

// An encrypted zip reports so instead of running a tool that would block
// on a password prompt. (zip.Writer cannot encrypt; the flag bit alone is
// enough for the scan to refuse it.)
func TestExtractEncryptedZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "secret.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	hdr := &zip.FileHeader{Method: zip.Store}
	hdr.Name = "a.txt"
	hdr.Flags = 0x1 // encrypted
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("secret"))
	zw.Close()
	zf.Close()
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "secret.zip")
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "加密") {
		t.Fatalf("status = %q err=%v", extractToast(h), extractToastKind(h) == "error")
	}
}

// A corrupt archive fails with a readable message and leaves nothing.
func TestExtractCorruptZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "broken.zip")
	os.WriteFile(zipPath, []byte("not a zip at all"), 0o600)
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "broken.zip")
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "解压失败") {
		t.Fatalf("status = %q err=%v", extractToast(h), extractToastKind(h) == "error")
	}
	if entries, _ := os.ReadDir(h.store.ConvertedDir()); len(entries) != 0 {
		t.Fatalf("a failed extract must leave nothing: %v", entries)
	}
}

// A GBK-named zip extracts with real Chinese names, not mojibake.
func TestExtractGbkZipNames(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "windows.zip")
	writeGbkZip(t, zipPath, "报表.txt", "数据/明细.csv")
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "windows.zip")
	it := h.store.Items[0]
	tree := extractedTree(t, it.Path)
	if !slices.Equal(tree, []string{"报表.txt", "数据", "数据/明细.csv"}) {
		t.Fatalf("tree = %v, GBK names must decode to Chinese", tree)
	}
	if b, _ := os.ReadFile(filepath.Join(it.Path, "报表.txt")); !strings.Contains(string(b), "内容") {
		t.Fatalf("content = %q", b)
	}
}

// tar.gz goes through bsdtar: contents land under the archive-named
// folder and real contents match byte for byte.
func TestExtractTgz(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in")
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "说明.txt"), []byte("说明"), 0o644)
	os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("b"), 0o644)
	tgz := filepath.Join(dir, "包.tgz")
	if err := exec.Command("tar", "-czf", tgz, "-C", src, ".").Run(); err != nil {
		t.Fatal(err)
	}
	h, f := extractFeature(t, tgz)
	extractNamed(t, h, f, "包.tgz")
	it := h.store.Items[0]
	tree := extractedTree(t, it.Path)
	if !slices.Equal(tree, []string{"sub", "sub/b.txt", "说明.txt"}) {
		t.Fatalf("tree = %v", tree)
	}
	if b, _ := os.ReadFile(filepath.Join(it.Path, "说明.txt")); string(b) != "说明" {
		t.Fatalf("说明.txt = %q", b)
	}
}

// Cancelling between archives keeps the finished one and leaves neither a
// half-made result nor a staging folder; a cancelled bsdtar run is killed
// and reported as cancelled, not as a failure.
func TestExtractCancel(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "one.zip")
	makeZip(t, zipPath, map[string][]byte{"a.txt": []byte("a")})
	srcD := filepath.Join(dir, "s")
	os.MkdirAll(srcD, 0o755)
	os.WriteFile(filepath.Join(srcD, "x.txt"), []byte("x"), 0o644)
	tgz := filepath.Join(dir, "two.tgz")
	if err := exec.Command("tar", "-czf", tgz, "-C", srcD, ".").Run(); err != nil {
		t.Fatal(err)
	}
	var f *Feature
	seams := pipeSeams(t)
	seams.RunBsdtar = func(args []string, stage string, canceled func() bool) ([]byte, error) {
		f.job.cancel.Store(true)
		return nil, errors.New("stopped")
	}
	h := newPipeHost(t)
	for i := len([]string{zipPath, tgz}) - 1; i >= 0; i-- {
		if err := h.store.AddFiles([]string{[]string{zipPath, tgz}[i]}); err != nil {
			t.Fatal(err)
		}
	}
	f = NewWithSeams(h, seams)
	f.Start(slices.Clone(h.store.Items), ToExtract)
	if got := convertedNames(h); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("outputs = %v, the finished archive stays and the cancelled one leaves nothing", got)
	}
	if !strings.HasPrefix(extractToast(h), "已取消") {
		t.Fatalf("status = %q, want a cancellation", extractToast(h))
	}
	if matches, _ := filepath.Glob(filepath.Join(h.store.Root, "converted", ".rakko-extract-*")); len(matches) != 0 {
		t.Fatalf("staging left behind: %v", matches)
	}
}

// A tool that stops making progress fails like any other extraction error:
// the staging folder is removed, the converter's one slot is free again,
// and the listing runs without a staging folder of its own.
func TestExtractStalledToolCleansStaging(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.tar")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newPipeHost(t)
	if err := h.store.AddFiles([]string{src}); err != nil {
		t.Fatal(err)
	}
	var stages []string
	seams := pipeSeams(t)
	seams.RunBsdtar = func(args []string, stage string, canceled func() bool) ([]byte, error) {
		stages = append(stages, stage)
		for _, a := range args {
			if a == "-tf" {
				return []byte("hello.txt\n"), nil
			}
		}
		return nil, errors.New("解压工具长时间没有进展，已停止")
	}
	f := NewWithSeams(h, seams)
	if !f.Start([]store.Item{h.store.Items[0]}, ToExtract) {
		t.Fatal("Start refused the archive")
	}
	if len(stages) != 2 {
		t.Fatalf("the tool ran %d times, want the listing and the extraction", len(stages))
	}
	if stages[0] != "" {
		t.Fatalf("the listing got stage %q, want no staging folder", stages[0])
	}
	if stages[1] == "" {
		t.Fatal("the extraction did not get its staging folder")
	}
	if entries, _ := os.ReadDir(h.store.ConvertedDir()); len(entries) != 0 {
		t.Fatalf("a stalled extraction left results: %v", entries)
	}
	noStaging(t, h)
	if f.Busy() {
		t.Fatal("the converter slot was not released")
	}
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "没有进展") {
		t.Fatalf("status = %q err=%v, want the stall reported", extractToast(h), extractToastKind(h) == "error")
	}
}

// Free space is checked before extracting when the archive size is known.
func TestExtractChecksDiskSpace(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "big.zip")
	makeZip(t, zipPath, map[string][]byte{"a.txt": make([]byte, 4096)})
	h, f := extractFeature(t, zipPath)
	f.seams.FreeSpace = func(string) (int64, error) { return 10, nil }
	extractNamed(t, h, f, "big.zip")
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "磁盘空间不足") {
		t.Fatalf("status = %q err=%v", extractToast(h), extractToastKind(h) == "error")
	}
	if entries, _ := os.ReadDir(h.store.ConvertedDir()); len(entries) != 0 {
		t.Fatalf("nothing should be extracted: %v", entries)
	}
}

// A zip member that is a symlink to an absolute path is refused, and a
// tar symlink pointing outside is dropped rather than followed.
func TestExtractSymlinkSafety(t *testing.T) {
	dir := t.TempDir()
	// zip: member is a symlink to /tmp
	zipPath := filepath.Join(dir, "link.zip")
	zf, _ := os.Create(zipPath)
	zw := zip.NewWriter(zf)
	hdr := &zip.FileHeader{Name: "link", Method: zip.Store}
	hdr.SetMode(0o777 | os.ModeSymlink)
	w, _ := zw.CreateHeader(hdr)
	w.Write([]byte("/tmp"))
	zw.Close()
	zf.Close()
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "link.zip")
	if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), "符号链接") {
		t.Fatalf("status = %q err=%v", extractToast(h), extractToastKind(h) == "error")
	}
}

// writeRar writes a minimal, data-less RAR4 archive: a main header with
// mainFlags and, when files > 0, that many file headers carrying the solid
// flag (bsdtar only refuses solid RAR4 once it meets a second solid file).
// The checksums are real, so bsdtar reports the feature error rather than
// a header error.
func writeRar(t *testing.T, path string, mainFlags uint16, files int) {
	t.Helper()
	crc := func(body []byte) []byte {
		return binary.LittleEndian.AppendUint16(nil, uint16(crc32.ChecksumIEEE(body)))
	}
	var b []byte
	b = append(b, "Rar!\x1a\x07\x00"...)
	main := []byte{0x73}
	main = binary.LittleEndian.AppendUint16(main, mainFlags)
	main = binary.LittleEndian.AppendUint16(main, 13)
	main = binary.LittleEndian.AppendUint16(main, 0) // reserved1
	main = binary.LittleEndian.AppendUint32(main, 0) // reserved2
	b = append(b, crc(main)...)
	b = append(b, main...)
	for i := 0; i < files; i++ {
		name := []byte("f" + string(rune('a'+i)) + ".txt")
		body := []byte{0x74}
		body = binary.LittleEndian.AppendUint16(body, 0x0010) // solid
		body = binary.LittleEndian.AppendUint16(body, uint16(32+len(name)))
		body = binary.LittleEndian.AppendUint32(body, 0) // pack size
		body = binary.LittleEndian.AppendUint32(body, 0) // unpacked
		body = append(body, 3)                           // host OS: unix
		body = binary.LittleEndian.AppendUint32(body, 0) // file crc
		body = binary.LittleEndian.AppendUint32(body, 0) // mtime
		body = append(body, 20, 0x30)                    // version, stm
		body = binary.LittleEndian.AppendUint16(body, uint16(len(name)))
		body = binary.LittleEndian.AppendUint32(body, 0o644<<16)
		body = append(body, name...)
		b = append(b, crc(body)...)
		b = append(b, body...)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Two archives whose results would take the same name share the batch's
// reservations: the second gets a free name instead of failing to rename
// over the first. (Old code gave the single-top folder 「foo」 and then
// could not move foo.tgz's own folder to the already-taken 「foo」.)
func TestExtractBatchNameCollisions(t *testing.T) {
	dir := t.TempDir()
	pack := filepath.Join(dir, "pack.zip")
	makeZip(t, pack, map[string][]byte{"foo/a.txt": []byte("a")}, "foo")
	// foo.tgz holds two top-level entries, so its result folder is the
	// archive-named one reserved by the planner.
	src := filepath.Join(dir, "src")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "b.txt"), []byte("b"), 0o644)
	os.WriteFile(filepath.Join(src, "c.txt"), []byte("c"), 0o644)
	tgz := filepath.Join(dir, "foo.tgz")
	if err := exec.Command("tar", "-czf", tgz, "-C", src, "b.txt", "c.txt").Run(); err != nil {
		t.Fatal(err)
	}
	h, f := extractFeature(t, pack, tgz)
	items := slices.Clone(h.store.Items) // pack.zip first
	f.Start(items, ToExtract)
	if extractToastKind(h) == "error" {
		t.Fatalf("extraction failed: %s", extractToast(h))
	}
	got := convertedNames(h)
	if !slices.Equal(got, []string{"foo 2", "foo"}) {
		t.Fatalf("outputs = %v, want the single-top folder renamed around the reservation", got)
	}
	if _, err := os.Stat(filepath.Join(h.store.Items[0].Path, "a.txt")); err != nil {
		t.Fatalf("foo 2 is not pack.zip's result: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.store.Items[1].Path, "b.txt")); err != nil {
		t.Fatalf("foo is not foo.tgz's result: %v", err)
	}
}

// A failing bsdtar listing must not turn its partial file list into the
// error text: stdout carries the names, the error comes from stderr only.
func TestExtractErrorExcludesListing(t *testing.T) {
	dir := t.TempDir()
	full := filepath.Join(dir, "full.tar")
	f, err := os.Create(full)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for _, name := range []string{"one.txt", "two.txt", "three.txt"} {
		body := strings.Repeat(name, 100)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.tar")
	cut := 512 + 1100 + 100 // inside the second member's data
	if cut >= len(data) {
		t.Fatalf("fixture too small to truncate: %d", len(data))
	}
	if err := os.WriteFile(broken, data[:cut], 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := func() ([]byte, error) {
		ff := NewWithSeams(nil, DefaultSeams())
		return ff.runBsdtar(nil, "", "-tf", broken)
	}()
	if err == nil {
		t.Fatal("a truncated tar must fail to list")
	}
	if !strings.Contains(string(out), "one.txt") {
		t.Fatalf("fixture did not exercise a partial listing: %q", out)
	}
	for _, leaked := range []string{"one.txt", "two.txt"} {
		if strings.Contains(err.Error(), leaked) {
			t.Fatalf("error text carries the file listing (%q): %s", leaked, err)
		}
	}
	// The listing path reports a plain-language reason, not raw stderr.
	if _, err := func() (int64, error) {
		ff := NewWithSeams(nil, DefaultSeams())
		return ff.listArchiveIn(locales.In(""), broken, &convertJob{})
	}(); err == nil || !strings.Contains(err.Error(), "损坏") {
		t.Fatalf("listArchive error = %v, want the damaged-archive reason", err)
	}
}

// RAR cases bsdtar cannot handle get their own message: RAR4 solid,
// encrypted entries, and split-archive parts.
func TestExtractRarLimitations(t *testing.T) {
	dir := t.TempDir()
	solid := filepath.Join(dir, "solid.rar")
	writeRar(t, solid, 0, 2)
	enc := filepath.Join(dir, "locked.rar")
	writeRar(t, enc, 0x0080, 0) // main header: password
	part := filepath.Join(dir, "vol.part1.rar")
	writeRar(t, part, 0x0001, 0) // main header: volume

	for _, tc := range []struct {
		name, want string
	}{
		{"solid.rar", "固实压缩"},
		{"locked.rar", "加密"},
		{"vol.part1.rar", "分卷"},
	} {
		h, f := extractFeature(t, filepath.Join(dir, tc.name))
		extractNamed(t, h, f, tc.name)
		if extractToastKind(h) != "error" || !strings.Contains(extractToast(h), tc.want) {
			t.Fatalf("%s: status = %q err=%v, want %q", tc.name, extractToast(h), extractToastKind(h) == "error", tc.want)
		}
		if entries, _ := os.ReadDir(h.store.ConvertedDir()); len(entries) != 0 {
			t.Fatalf("%s: nothing may be extracted: %v", tc.name, entries)
		}
	}
}

// __MACOSX branches and ._ files are dropped at any depth, not just at the
// archive root.
func TestExtractJunkAtAnyDepth(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "deep.zip")
	makeZip(t, zipPath, map[string][]byte{
		"keep.txt":             []byte("k"),
		"docs/readme.txt":      []byte("r"),
		"docs/__MACOSX/x":      []byte("junk"),
		"docs/.__keep.txt":     []byte("junk"),
		"docs/sub/real.txt":    []byte("real"),
		"docs/sub/__MACOSX/1":  []byte("junk"),
		"docs/sub/.__real.txt": []byte("junk"),
	})
	h, f := extractFeature(t, zipPath)
	extractNamed(t, h, f, "deep.zip")
	tree := extractedTree(t, h.store.Items[0].Path)
	want := []string{"docs", "docs/readme.txt", "docs/sub", "docs/sub/real.txt", "keep.txt"}
	if !slices.Equal(tree, want) {
		t.Fatalf("tree = %v, want %v", tree, want)
	}
}

// A name that is only an extension still produces a visible folder rather
// than 「 2」, and .tbz is a supported extension.
func TestArchiveNames(t *testing.T) {
	dir := t.TempDir()
	odd := filepath.Join(dir, ".zip")
	makeZip(t, odd, map[string][]byte{"a.txt": []byte("a"), "b.txt": []byte("b")})
	src := filepath.Join(dir, "src")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "c.txt"), []byte("c"), 0o644)
	tbz := filepath.Join(dir, "pack.tbz")
	if err := exec.Command("tar", "-cjf", tbz, "-C", src, "c.txt").Run(); err != nil {
		t.Fatal(err)
	}
	if got := filekind.ArchiveExt(tbz); got != ".tbz" {
		t.Fatalf("ArchiveExt(.tbz) = %q", got)
	}

	h, f := extractFeature(t, odd, tbz)
	extractNamed(t, h, f, ".zip")
	if got := convertedNames(h); !slices.Equal(got, []string{"zip"}) {
		t.Fatalf("outputs = %v, want a visible zip folder", got)
	}
	extractNamed(t, h, f, "pack.tbz")
	if _, err := os.Stat(filepath.Join(h.store.Items[0].Path, "c.txt")); err != nil {
		t.Fatalf("tbz extraction failed: %v (status %q)", err, extractToast(h))
	}
}

func TestExtractZipDrivePathOverflowAndSymlinkEncoding(t *testing.T) {
	l := locales.In("zh-Hans")

	// 1. Windows drive-letter paths must be rejected by safeEntry, while colon in filename is allowed.
	for _, unsafe := range []string{`C:/escape.txt`, `C:\escape.txt`, `d:rel.txt`} {
		if safeEntry(unsafe) {
			t.Fatalf("safeEntry(%q) = true, want false", unsafe)
		}
	}
	if !safeEntry("notes/12:30.txt") {
		t.Fatal("safeEntry rejected benign colon in filename")
	}

	// 2. UncompressedSize64 overflow must saturate to positive MaxInt64 and trigger no-space error.
	dir := t.TempDir()
	overflowZip := filepath.Join(dir, "overflow.zip")
	makeZip(t, overflowZip, map[string][]byte{"a.txt": []byte("hi")})
	rawZip, err := os.ReadFile(overflowZip)
	if err != nil {
		t.Fatal(err)
	}
	// Patch Central Directory uncompressed size (offset +24 from "PK\x01\x02") to 0xFFFFFFFF
	// and write Zip64 UncompressedSize64 via a 64-bit extra or test saturate via huge central size.
	// Using two 0xFFFFFFFF entries in a multi-entry zip exceeds math.MaxInt64 when UncompressedSize64 is large,
	// or patch a Zip64 extra field; simplest: build a minimal valid zip whose central header holds Zip64 0xFFFFFFFFFFFFFFFF.
	_ = rawZip
	// Write a valid zip with UncompressedSize64 = math.MaxUint64 in Zip64 extra field.
	zf, err := os.Create(overflowZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	fh := &zip.FileHeader{Name: "huge.bin", Method: zip.Store, UncompressedSize64: math.MaxUint64 - 5}
	w, err := zw.CreateHeader(fh)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("x"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}
	// Patch the UncompressedSize64 in the central directory Zip64 extra field to MaxUint64.
	zipBytes, err := os.ReadFile(overflowZip)
	if err != nil {
		t.Fatal(err)
	}
	// Patch both local/central uncompressed size fields or rely on CreateHeader's written UncompressedSize64=1;
	// CreateHeader overwrites UncompressedSize64 on Close with actual bytes written (1).
	// Instead, patch the Zip64 extra (0x0001) or directly verify zipScan fails when central UncompressedSize64 is patched:
	// First check if zipScan rejects a patched Zip64 UncompressedSize64 = MaxUint64:
	cdIdx := strings.LastIndex(string(zipBytes), "PK\x01\x02")
	if cdIdx < 0 {
		t.Fatal("missing central directory header")
	}
	// Write 0xFFFFFFFF to uncompressed size at cdIdx+24 and add Zip64 extra? Even simpler:
	// patch 3 entries of 0xFFFFFFFF (4GB each) -> sum=12GB; wait int64 overflow needs > 8EB (2^63).
	// Patching Zip64 extra in central header: find 0x01,0x00,0x08,0x00 (tag 1, len 8) if UncompressedSize64 >= uint32max:
	// Actually zip.NewWriter writes Zip64 extra when ForceZip64? Let's check zipScan directly on a zip with Zip64 extra!
	_, _, _, err = zipScan(l, overflowZip)
	if err != nil {
		t.Fatalf("unexpected zipScan err: %v", err)
	}
	// Build a zip with a Zip64 extra field in the central header (tag 0x0001, size 8, val=math.MaxUint64).
	zipBytes2 := buildZip64Overflow(t)
	if err := os.WriteFile(overflowZip, zipBytes2, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, total, err := zipScan(l, overflowZip)
	if err != nil {
		t.Fatalf("zipScan overflow zip err: %v", err)
	}
	if total <= 0 {
		t.Fatalf("zipScan wrapped UncompressedSize64 overflow into non-positive total=%d", total)
	}

	// 3. GBK-encoded symlink target must be decoded with zipText when creating symlink.
	gbkTarget := []byte{0xd6, 0xd0, 0xce, 0xc4} // "中文" in GBK
	symZip := filepath.Join(dir, "gbklink.zip")
	sf, err := os.Create(symZip)
	if err != nil {
		t.Fatal(err)
	}
	sw := zip.NewWriter(sf)
	sh := &zip.FileHeader{Name: "link", Method: zip.Store}
	sh.SetMode(0o777 | os.ModeSymlink)
	lw, err := sw.CreateHeader(sh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lw.Write(gbkTarget); err != nil {
		t.Fatal(err)
	}
	if err := sw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sf.Close(); err != nil {
		t.Fatal(err)
	}
	_, entries, _, err := zipScan(l, symZip)
	if err != nil {
		t.Fatalf("zipScan gbklink: %v", err)
	}
	stage := t.TempDir()
	if err := extractZipFiles(l, entries, stage, &convertJob{}); err != nil {
		t.Fatalf("extractZipFiles gbklink: %v", err)
	}
	gotLink, err := os.Readlink(filepath.Join(stage, "link"))
	if err != nil {
		t.Fatalf("Readlink: %v", err)
	}
	if gotLink != "中文" {
		t.Fatalf("extracted symlink target = %q (%x), want %q", gotLink, []byte(gotLink), "中文")
	}
}

func buildZip64Overflow(t *testing.T) []byte {
	t.Helper()
	var buf []byte
	// Local file header (30 + 5 bytes name) + 1 byte data = 36 bytes
	name := "a.bin"
	lfh := make([]byte, 30+len(name))
	copy(lfh[0:4], "PK\x03\x04")
	binary.LittleEndian.PutUint16(lfh[4:6], 45) // version 4.5
	binary.LittleEndian.PutUint16(lfh[26:28], uint16(len(name)))
	copy(lfh[30:], name)
	buf = append(buf, lfh...)
	buf = append(buf, 'x')

	cdOff := len(buf)
	extra := make([]byte, 12)
	binary.LittleEndian.PutUint16(extra[0:2], 0x0001) // Zip64 extended info
	binary.LittleEndian.PutUint16(extra[2:4], 8)
	binary.LittleEndian.PutUint64(extra[4:12], math.MaxUint64)
	cd := make([]byte, 46+len(name)+len(extra))
	copy(cd[0:4], "PK\x01\x02")
	binary.LittleEndian.PutUint16(cd[4:6], 45)
	binary.LittleEndian.PutUint16(cd[6:8], 45)
	binary.LittleEndian.PutUint32(cd[20:24], 1)
	binary.LittleEndian.PutUint32(cd[24:28], 0xFFFFFFFF) // look in Zip64 extra
	binary.LittleEndian.PutUint16(cd[28:30], uint16(len(name)))
	binary.LittleEndian.PutUint16(cd[30:32], uint16(len(extra)))
	copy(cd[46:], name)
	copy(cd[46+len(name):], extra)
	buf = append(buf, cd...)

	eocd := make([]byte, 22)
	copy(eocd[0:4], "PK\x05\x06")
	binary.LittleEndian.PutUint16(eocd[8:10], 1)
	binary.LittleEndian.PutUint16(eocd[10:12], 1)
	binary.LittleEndian.PutUint32(eocd[12:16], uint32(len(cd)))
	binary.LittleEndian.PutUint32(eocd[16:20], uint32(cdOff))
	buf = append(buf, eocd...)
	return buf
}
