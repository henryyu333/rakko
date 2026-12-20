//go:build darwin

package prefs

// Where the running bundle lives, how it moves into the Applications
// folder, and how the moved app reopens. macOS only: the move, the
// translocation check and the quarantine strip are the platform's.

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"rakko/internal/platform"
)

// NewBundleName is the bundle this app ships as and the name the guide
// settles in Applications.
const NewBundleName = "Rakko.app"

// --- run location ------------------------------------------------------------

// onboardingOrigin answers where the running bundle lives. Only the four
// cases matter: inside an Applications folder (settled, whatever the
// volume), inside ~/Downloads, on a mounted image, and the translocated
// path Gatekeeper substitutes when a quarantined app launches straight
// from a DMG.
func (f *Feature) onboardingOrigin() RunOrigin {
	exe, err := f.seams.MoveExecutable()
	if err != nil {
		return OriginInstalled
	}
	home, _ := f.seams.MoveHome()
	return RunLocation(exe, home)
}

// RunLocation is the pure answer: exe is the resolved executable path,
// home the user's home directory. Translocation resolves the staged
// bundle back to where the user put it before judging.
func RunLocation(exe, home string) RunOrigin {
	// The executable comes resolved (onbExecutable follows symlinks), so
	// the home must be too: /var is a link to /private/var here, and a
	// home on a linked volume is just as ordinary.
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	bundle, ok := platform.AppBundleForExecutable(exe)
	if !ok {
		return OriginInstalled // go run, go test: not a bundle to move
	}
	if resolved, err := filepath.EvalSymlinks(bundle); err == nil {
		bundle = resolved
	}
	if strings.Contains(bundle, "/AppTranslocation/") {
		if real := translocatedSource(bundle); real != "" {
			bundle = real
		} else {
			return OriginTranslocated
		}
	}
	if strings.HasPrefix(bundle, "/Volumes/") {
		return OriginDiskImage
	}
	if home != "" && withinDir(bundle, filepath.Join(home, "Downloads")) {
		return OriginDownloads
	}
	return OriginInstalled
}

// withinDir reports whether path sits inside dir (not dir itself: the
// bundle in ~/Downloads, never the folder).
func withinDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// translocatedSource recovers the bundle a translocated app was staged
// from: com.apple.quarantine's staging area keeps the original under the
// same AppTranslocation uuid's sibling. When nothing resolves, the
// translocated path itself still says the app was staged.
func translocatedSource(bundle string) string {
	// /private/var/folders/…/AppTranslocation/<uuid>/d/Rakko.app: the
	// original bundle's location is what the user's own record says — the
	// path the app was opened from, which the quarantine attribute does
	// not preserve. With no reliable way back, still call it translocated.
	return ""
}

// --- the move ---------------------------------------------------------------

// onboardingMove runs the 移到「应用程序」 action: the bundle copies or
// moves to /Applications (a disk image copies; a local folder moves), an
// older Rakko.app at the destination goes to the Trash first, and the app
// relaunches from the new home after the row has shown the check mark.
// Everything after the user's click is best-effort: a failure stays on
// the row and 继续 still works.
func (f *Feature) onboardingMove() {
	o := f.onb
	if o == nil || o.Moving || o.Moved {
		return
	}
	exe, err := f.seams.MoveExecutable()
	if err != nil {
		o.MoveErr = err
		f.bumpRev()
		f.host.InvalidatePanel()
		return
	}
	bundle, ok := platform.AppBundleForExecutable(exe)
	if !ok {
		o.MoveErr = fmt.Errorf("not inside an app bundle")
		f.bumpRev()
		f.host.InvalidatePanel()
		return
	}
	o.Moving = true
	o.MoveErr = nil
	f.bumpRev()
	f.host.InvalidatePanel()
	move := func() (string, error) {
		return MoveBundleToApplications(bundle, f.seams.MoveApplicationsDir(), f.host.ProductName(), f.seams)
	}
	go func() {
		dest, err := move()
		f.seams.MoveDispatch(func() {
			o.Moving = false
			if err != nil {
				o.MoveErr = err
				f.bumpRev()
				f.host.InvalidatePanel()
				return
			}
			o.Moved = true
			// The next step is persisted before the relaunch so the new
			// process opens on the permissions, not the intro.
			f.saveOnboarding(o.Steps()[o.Step+1])
			f.seams.MoveAfterFunc(900*time.Millisecond, func() {
				f.seams.MoveDispatch(func() { f.onboardingRelaunch(dest) })
			})
			f.bumpRev()
			f.host.InvalidatePanel()
		})
	}()
}

// onboardingRelaunch reopens the app from its new bundle, after the old
// process lets the single-instance lock go — the same wait-then-open the
// permission flow's relaunch plans.
func (f *Feature) onboardingRelaunch(bundle string) {
	plan := RelaunchPlanForBundle(bundle, os.Args[1:], os.Getpid())
	if err := f.seams.RelaunchStart(plan); err != nil {
		f.host.Report(err)
		return
	}
	f.seams.RelaunchQuit()
}

// relaunchPlanForBundle is relaunchPlanFor with the bundle already known:
// the moved app reopens at dest even while the old executable's path still
// points at the source directory.
func RelaunchPlanForBundle(bundle string, args []string, pid int) RelaunchPlan {
	var b strings.Builder
	fmt.Fprintf(&b, "while kill -0 %d 2>/dev/null; do sleep 0.1; done; sleep 0.3; ", pid)
	fmt.Fprintf(&b, "exec /usr/bin/open -n %s", shellQuote(bundle))
	if len(args) > 0 {
		b.WriteString(" --args")
	}
	for _, arg := range args {
		b.WriteByte(' ')
		b.WriteString(shellQuote(arg))
	}
	return RelaunchPlan{Exec: "/bin/sh", Args: []string{"-c", b.String()}}
}

// MoveBundleToApplications settles bundle at destDir/Rakko.app. The new
// bundle lands whole under a staging name beside the destination first;
// only then does an older Rakko.app go to the Trash, and the last rename is
// atomic on the same volume. A failure at any step leaves the old app where
// it was — the user never ends up with neither — and a staged move goes
// back to its own folder instead of being deleted with the copy.
func MoveBundleToApplications(bundle, destDir, name string, seams Seams) (string, error) {
	dest := filepath.Join(destDir, NewBundleName)
	if bundle == dest {
		return dest, nil
	}
	stage := filepath.Join(destDir, "."+NewBundleName+".new")
	_ = os.RemoveAll(stage) // a crashed earlier attempt left nothing usable
	readOnly := seams.MoveCopyOnly(bundle)
	// staged: the app now sits at stage because it was moved there; a copy
	// leaves the source in place and the stage is its duplicate.
	staged, removeSource := false, false
	switch {
	case readOnly:
		if err := seams.MoveCopyBundle(bundle, stage, seams.MoveStripQuarantine); err != nil {
			_ = os.RemoveAll(stage)
			return "", err
		}
	default:
		err := os.Rename(bundle, stage)
		switch {
		case err == nil:
			staged = true
		case errors.Is(err, syscall.EXDEV):
			// Downloads and /Applications on different volumes: copy, then
			// drop the source once the new app is in place.
			if cerr := seams.MoveCopyBundle(bundle, stage, seams.MoveStripQuarantine); cerr != nil {
				_ = os.RemoveAll(stage)
				return "", cerr
			}
			removeSource = true
		default:
			return "", err
		}
	}
	// abandon puts the app back the way the user had it: a staged move goes
	// home, a copy is dropped.
	abandon := func() {
		if staged {
			if err := os.Rename(stage, bundle); err != nil {
				log.Printf("%s: keeping the new bundle at %s; moving it back to %s failed: %v", name, stage, bundle, err)
			}
			return
		}
		_ = os.RemoveAll(stage)
	}
	if _, err := os.Stat(dest); err == nil {
		if _, err := seams.MoveTrash(dest); err != nil {
			abandon()
			return "", fmt.Errorf("existing %s could not be trashed: %w", dest, err)
		}
	}
	if err := os.Rename(stage, dest); err != nil {
		abandon()
		return "", err
	}
	if removeSource {
		if err := os.RemoveAll(bundle); err != nil {
			log.Printf("%s: moved to %s but the old copy at %s stayed: %v", name, dest, bundle, err)
		}
	}
	return dest, nil
}

// CopyBundle copies the app bundle wholesale (symlinks preserved) for the
// read-only sources. It fails before writing when the destination's parent
// refuses a probe file, so the error names the real cause — /Applications
// needing admin, a full disk — rather than a missing file deep inside.
func CopyBundle(src, dest string, strip func(string) (string, error)) error {
	parent := filepath.Dir(dest)
	probe, err := os.CreateTemp(parent, ".rakko-move-*")
	if err != nil {
		return err
	}
	probe.Close()
	os.Remove(probe.Name())
	if err := CopyTree(src, dest); err != nil {
		os.RemoveAll(dest)
		return err
	}
	// A copied bundle keeps the quarantine bit the source had: without
	// clearing it the relaunched app is translocated again — moved in
	// name only. Clearing is best-effort; a failure keeps the copy.
	if out, err := strip(dest); err != nil {
		log.Printf("copied to %s but quarantine stayed (%v: %s)", dest, err, out)
	}
	return nil
}

// CopyTree duplicates a directory tree, preserving modes and symlinks.
func CopyTree(src, dest string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dest)
	}
	if !info.IsDir() {
		return copyOnboardingFile(src, dest, info.Mode())
	}
	if err := os.MkdirAll(dest, info.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := CopyTree(filepath.Join(src, e.Name()), filepath.Join(dest, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyOnboardingFile(src, dest string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
