//go:build darwin

package prefs

// Where the bundle runs, how it moves into Applications, and the guide's
// step order: the platform's own pieces, tested without a shell.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunLocationNamesTheFourCases(t *testing.T) {
	const home = "/Users/me"
	for _, tt := range []struct {
		name, exe string
		want      RunOrigin
	}{
		{"applications", "/Applications/Rakko.app/Contents/MacOS/rakko", OriginInstalled},
		{"a folder of apps", "/Users/me/Applications/Rakko.app/Contents/MacOS/rakko", OriginInstalled},
		{"downloads", "/Users/me/Downloads/Rakko.app/Contents/MacOS/rakko", OriginDownloads},
		{"downloads subfolder", "/Users/me/Downloads/build/Rakko.app/Contents/MacOS/rakko", OriginDownloads},
		{"disk image", "/Volumes/Rakko 1.13/Rakko.app/Contents/MacOS/rakko", OriginDiskImage},
		{"translocated", "/private/var/folders/x/T/AppTranslocation/9B1C-77/d/Rakko.app/Contents/MacOS/rakko", OriginTranslocated},
		{"not a bundle", "/tmp/go-build/rakko", OriginInstalled},
	} {
		if got := RunLocation(tt.exe, home); got != tt.want {
			t.Errorf("%s: RunLocation = %v, want %v", tt.name, got, tt.want)
		}
	}
	// Another user's Downloads is not ours.
	if got := RunLocation("/Users/other/Downloads/Rakko.app/Contents/MacOS/rakko", home); got != OriginInstalled {
		t.Errorf("another user's Downloads read as %v", got)
	}
}

func moveBundle(t *testing.T, bundle, apps string, edit func(*Seams)) (string, error) {
	t.Helper()
	seams := DefaultSeams()
	if edit != nil {
		edit(&seams)
	}
	return MoveBundleToApplications(bundle, apps, "Rakko", seams)
}

func TestMoveBundleSettlesItInApplications(t *testing.T) {
	tmp := t.TempDir()
	apps := filepath.Join(tmp, "Applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(tmp, "Downloads", "Rakko.app")
	if err := os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(src, "Contents", "MacOS", "rakko")
	if err := os.WriteFile(marker, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	dest, err := moveBundle(t, src, apps, nil)
	if err != nil {
		t.Fatalf("move: %v", err)
	}
	if want := filepath.Join(apps, NewBundleName); dest != want {
		t.Fatalf("dest = %q, want %q", dest, want)
	}
	if _, err := os.Stat(filepath.Join(dest, "Contents", "MacOS", "rakko")); err != nil {
		t.Fatalf("the bundle did not land whole: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("the source stayed behind: %v", err)
	}

	// A different bundle in Downloads, with an older Rakko.app already in
	// /Applications: the old one goes to the Trash, never overwritten.
	again := filepath.Join(tmp, "Downloads2", "Rakko.app")
	if err := os.MkdirAll(again, 0o755); err != nil {
		t.Fatal(err)
	}
	trashed := ""
	stash := func(path string) (string, error) {
		trashed = path
		return "", os.RemoveAll(path)
	}
	if _, err := moveBundle(t, again, apps, func(s *Seams) { s.MoveTrash = stash }); err != nil {
		t.Fatalf("second move: %v", err)
	}
	if want := filepath.Join(apps, NewBundleName); trashed != want {
		t.Fatalf("the existing app was not trashed: trashed %q, want %q", trashed, want)
	}

	// A Trash that refuses leaves the destination alone and reports why.
	third := filepath.Join(tmp, "Downloads3", "Rakko.app")
	if err := os.MkdirAll(third, 0o755); err != nil {
		t.Fatal(err)
	}
	refuse := func(string) (string, error) { return "", os.ErrPermission }
	if _, err := moveBundle(t, third, apps, func(s *Seams) { s.MoveTrash = refuse }); err == nil {
		t.Fatal("a failed Trash was reported as a successful move")
	}
	if _, err := os.Stat(third); err != nil {
		t.Fatalf("the failed move lost the source bundle: %v", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("the failed Trash lost the installed app: %v", err)
	}

	// A copy that fails leaves the installed app untouched: the old one is
	// neither trashed nor overwritten, and no staging copy is left behind.
	fourth := filepath.Join(tmp, "Downloads4", "Rakko.app")
	if err := os.MkdirAll(filepath.Join(fourth, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fourth, "Contents", "MacOS", "rakko"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	trashed = ""
	recordTrash := func(path string) (string, error) { trashed = path; return "", os.RemoveAll(path) }
	failingCopy := func(s *Seams) {
		s.MoveCopyOnly = func(string) bool { return true }
		s.MoveCopyBundle = func(string, string, func(string) (string, error)) error {
			return errors.New("disk full")
		}
		s.MoveTrash = recordTrash
	}
	if _, err := moveBundle(t, fourth, apps, failingCopy); err == nil {
		t.Fatal("a failed copy was reported as a successful move")
	}
	if trashed != "" {
		t.Fatalf("the old app was trashed before the new one was whole: %q", trashed)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("the failed copy lost the installed app: %v", err)
	}
	entries, err := os.ReadDir(apps)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("a staging copy was left behind: %s", e.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(fourth, "Contents", "MacOS", "rakko")); err != nil {
		t.Fatalf("the failed move lost the source bundle: %v", err)
	}

	// A read-only source is copied: the copy lands under a staging name
	// beside the destination, the old app goes to the Trash only after it
	// is whole, and the source (a disk image) stays where it is.
	fifth := filepath.Join(tmp, "Volumes", NewBundleName)
	if err := os.MkdirAll(filepath.Join(fifth, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fifth, "Contents", "MacOS", "new"), []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldMarker := filepath.Join(dest, "Contents", "MacOS", "rakko")
	if err := os.MkdirAll(filepath.Dir(oldMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldMarker, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	trashCalls, stagedBesideDest := 0, false
	stagedCopy := func(src, stage string, strip func(string) (string, error)) error {
		if filepath.Dir(stage) != apps {
			t.Errorf("the copy was staged at %s, not beside the destination", stage)
		}
		if trashCalls != 0 {
			t.Error("the old app was trashed before the copy was whole")
		}
		stagedBesideDest = true
		return CopyBundle(src, stage, strip)
	}
	countTrash := func(path string) (string, error) { trashCalls++; return "", os.RemoveAll(path) }
	if _, err := moveBundle(t, fifth, apps, func(s *Seams) {
		s.MoveCopyOnly = func(string) bool { return true }
		s.MoveCopyBundle = stagedCopy
		s.MoveTrash = countTrash
	}); err != nil {
		t.Fatalf("copy move: %v", err)
	}
	if !stagedBesideDest || trashCalls != 1 {
		t.Fatalf("the order was not stage-then-trash: staged=%v trash=%d", stagedBesideDest, trashCalls)
	}
	if _, err := os.Stat(filepath.Join(dest, "Contents", "MacOS", "new")); err != nil {
		t.Fatalf("the new bundle did not land: %v", err)
	}
	if _, err := os.Stat(oldMarker); !os.IsNotExist(err) {
		t.Fatalf("the old app is still in place: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fifth, "Contents", "MacOS", "new")); err != nil {
		t.Fatalf("a read-only source was removed: %v", err)
	}
}
func TestMoveBundleLeavesARenamedCopyAlone(t *testing.T) {
	tmp := t.TempDir()
	apps := filepath.Join(tmp, "Applications")
	for _, dir := range []string{
		filepath.Join(apps, "Rakko.app", "Contents", "MacOS"),
		filepath.Join(apps, "Rakko Backup.app", "Contents", "MacOS"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	renamedMarker := filepath.Join(apps, "Rakko Backup.app", "Contents", "MacOS", "rakko")
	if err := os.WriteFile(renamedMarker, []byte("backup"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(tmp, "Downloads", NewBundleName)
	if err := os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	newMarker := filepath.Join(src, "Contents", "MacOS", "rakko")
	if err := os.WriteFile(newMarker, []byte("incoming"), 0o755); err != nil {
		t.Fatal(err)
	}
	trashed := ""
	stash := func(path string) (string, error) {
		trashed = path
		return "", os.RemoveAll(path)
	}

	dest, err := moveBundle(t, src, apps, func(s *Seams) { s.MoveTrash = stash })
	if err != nil {
		t.Fatalf("move: %v", err)
	}
	if want := filepath.Join(apps, NewBundleName); dest != want {
		t.Fatalf("dest = %q, want %q", dest, want)
	}
	if want := filepath.Join(apps, NewBundleName); trashed != want {
		t.Fatalf("trashed %q, want only the same-named bundle %q", trashed, want)
	}
	if data, err := os.ReadFile(renamedMarker); err != nil || string(data) != "backup" {
		t.Fatalf("the renamed copy changed: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "Contents", "MacOS", "rakko")); err != nil || string(data) != "incoming" {
		t.Fatalf("the new bundle did not land: %q, %v", data, err)
	}
}

func TestCopyBundleKeepsTheSourceAndStripsQuarantine(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "Rakko.app")
	if err := os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Contents", "MacOS", "rakko"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(tmp, "out", "Rakko.app")
	xattr := ""
	strip := func(bundle string) (string, error) { xattr = bundle; return "", nil }
	// copyBundle probes the destination's parent, so create it.
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CopyBundle(src, dest, strip); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Contents", "MacOS", "rakko")); err != nil {
		t.Fatalf("the copy is incomplete: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("a copy removed the source: %v", err)
	}
	if xattr != dest {
		t.Fatalf("quarantine strip ran on %q, want %q", xattr, dest)
	}
}

func TestOnboardingStepsFollowTheRunLocation(t *testing.T) {
	for _, tt := range []struct {
		origin RunOrigin
		want   []string
	}{
		{OriginInstalled, []string{OnbStepIntro, OnbStepPerms}},
		{OriginDownloads, []string{OnbStepIntro, OnbStepMove, OnbStepPerms}},
		{OriginDiskImage, []string{OnbStepIntro, OnbStepMove, OnbStepPerms}},
		{OriginTranslocated, []string{OnbStepIntro, OnbStepMove, OnbStepPerms}},
	} {
		o := &Onboarding{Origin: tt.origin}
		got := o.Steps()
		if strings.Join(got, ",") != strings.Join(tt.want, ",") {
			t.Errorf("origin %v: steps = %v, want %v", tt.origin, got, tt.want)
		}
		// The permissions are the last step in both flows.
		o.Step = len(got) - 1
		if !o.Last() || o.Current() != OnbStepPerms {
			t.Errorf("origin %v: last step = %q (last=%v), want %q", tt.origin, o.Current(), o.Last(), OnbStepPerms)
		}
	}
}

func TestOnboardingIsOwedOnlyForAFreshInstall(t *testing.T) {
	const broken = "settings.json is not valid JSON"
	for _, tt := range []struct {
		name        string
		fresh, save bool
		err         error
		want        bool
	}{
		{"a fresh install", true, false, nil, true},
		{"an upgraded install", false, false, nil, false},
		{"a relaunch mid-guide", false, true, nil, true},
		{"a fresh install whose file could not be made", true, false, errors.New(broken), false},
		{"an upgraded install with a broken file", false, false, errors.New(broken), false},
		{"a mid-guide file that cannot be read", false, true, errors.New(broken), false},
	} {
		if got := OnboardingOwed(tt.fresh, tt.err, tt.save); got != tt.want {
			t.Errorf("%s: OnboardingOwed = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A linked home (or macOS's own /var -> /private/var) must not hide the
// Downloads rule: the resolved bundle and the resolved home are compared.
func TestRunLocationFollowsALinkedHome(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	bundle := filepath.Join(real, "Downloads", "Rakko.app")
	if err := os.MkdirAll(filepath.Join(bundle, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bundle, "Contents", "MacOS", "rakko")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "linked-home")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got := RunLocation(exe, link); got != OriginDownloads {
		t.Fatalf("a linked home read as %v, want Downloads", got)
	}
}

// ⏎ / → on the move step runs the move itself — the primary button's
// action — and the app reopens from the new bundle at the permissions.

// The move's copy path takes the quarantine strip from the seam, so a test
// never runs xattr and can see the copy that was stripped.
func TestMoveBundleUsesTheQuarantineSeam(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "Volumes", NewBundleName)
	if err := os.MkdirAll(filepath.Join(src, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Contents", "MacOS", "rakko"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	apps := filepath.Join(tmp, "Applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	stripped := ""
	if _, err := moveBundle(t, src, apps, func(s *Seams) {
		s.MoveCopyOnly = func(string) bool { return true }
		s.MoveStripQuarantine = func(bundle string) (string, error) {
			stripped = bundle
			return "", nil
		}
	}); err != nil {
		t.Fatalf("copy move: %v", err)
	}
	want := filepath.Join(apps, "."+NewBundleName+".new")
	if stripped != want {
		t.Fatalf("quarantine stripped %q, want the staged copy %q", stripped, want)
	}
}
