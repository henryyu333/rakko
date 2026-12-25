package fileops

// Batch rename: the 重新命名 window — Finder's "Rename N Items" for the
// tray's files. The window is a normal titled window like Settings: one
// instance, opened with the app active and the keyboard, and closing
// hands the keyboard back to whoever had it. Logic — name computation,
// conflicts, the safe two-phase move and rollback — lives in renamer.go;
// this file owns the window and its view.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/l10n"
	"rakko/internal/platform"
	"rakko/internal/settingsui"
	"rakko/internal/store"
	"rakko/internal/theme"
	"rakko/locales"
)

// RenameWidth/RenameHeight size the 重新命名 window: a normal titled window
// like Settings, roomy enough for the preview list.
const (
	RenameWidth  = 480
	RenameHeight = 552
)

// Renameable reports whether an item can take part in a rename: only real
// files and folders still on disk. Rakko's own captures (screenshots,
// clipboard images, text) and its converted outputs in the data directory
// are never renamed — their paths are managed, not the user's.
func (f *Feature) Renameable(it store.Item) bool {
	if it.Kind != store.KindFile || it.Missing || it.Converted || it.Path == "" {
		return false
	}
	dir := f.host.DataDir()
	if dir != "" && dataDirHolds(dir, it.Path) {
		return false
	}
	return true
}

// dataDirHolds reports whether p sits inside the data directory. Both the
// path as given and its symlink-resolved spelling are checked: a rename
// must not reach into the data folder through either one.
func dataDirHolds(dir, p string) bool {
	return pathInside(dir, p) || insideDataDir(dir, p)
}

// insideDataDir reports whether p sits inside the data directory;
// symlinked spellings resolve first so a file reached through a link
// still counts as managed.
func insideDataDir(dir, p string) bool {
	rel, err := filepath.Rel(resolvePath(dir), resolvePath(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolvePath resolves the symlinks in p. A path that does not exist yet
// (a rename target, an item whose file moved) resolves through its
// directory, so a link in the middle is still followed.
func resolvePath(p string) string {
	p = filepath.Clean(p)
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	// A missing tail resolves through its nearest existing ancestor, so a
	// link in the middle of the path is still followed.
	return filepath.Join(resolvePath(dir), filepath.Base(p))
}

// renameUI is the window's session state, kept on the rakko as a.rn so
// the module can watch it while the window is up. The plain fields are the
// logic's copy; the signals below publish the same values to the retained
// window, created once and preserved across language changes.
type renameUI struct {
	f            *Feature
	host         Host
	seams        Seams
	win          *mygo.Window
	prevPID      int
	items        []store.Item
	mode         int // segmented index into renameMode
	modeSig      *ui.Signal[int]
	find         string
	replace      string
	addText      string
	fmtName      string
	fmtStartText string
	findSig      *ui.Signal[string]
	replaceSig   *ui.Signal[string]
	addTextSig   *ui.Signal[string]
	fmtNameSig   *ui.Signal[string]
	fmtStartSig  *ui.Signal[string]
	addSeg       int // 0 = 加在名称前, 1 = 名称后
	digitsSeg    int // 0–3 → 1–4 位
	posSeg       int // 0 = 序号在名称前, 1 = 名称后
	addSegSig    *ui.Signal[int]
	digitsSegSig *ui.Signal[int]
	posSegSig    *ui.Signal[int]
	scroll       *ui.ScrollState
	booted       bool        // first frame focused the mode's first field
	done         *renameDone // last applied batch, while undo remains open
	doneSig      *ui.Signal[*renameDone]
	undoUntil    time.Time // the panel's 撤销 pill shows until then
	err          string    // apply/undo failure shown inline
	errSig       *ui.Signal[string]
	previewRev   *ui.Signal[int]
}

// ensureSignals creates the session's signals from its fields the first
// time a view or operation needs them.
func (r *renameUI) ensureSignals() {
	if r.modeSig != nil {
		return
	}
	r.modeSig = ui.NewSignal(r.mode)
	r.findSig = ui.NewSignal(r.find)
	r.replaceSig = ui.NewSignal(r.replace)
	r.addTextSig = ui.NewSignal(r.addText)
	r.fmtNameSig = ui.NewSignal(r.fmtName)
	r.fmtStartSig = ui.NewSignal(r.fmtStartText)
	r.addSegSig = ui.NewSignal(r.addSeg)
	r.digitsSegSig = ui.NewSignal(r.digitsSeg)
	r.posSegSig = ui.NewSignal(r.posSeg)
	r.scroll = ui.NewScrollState()
	r.doneSig = ui.NewSignal(r.done)
	r.errSig = ui.NewSignal(r.err)
	r.previewRev = ui.NewSignal(0)
}

func setSignal[T comparable](sig *ui.Signal[T], v T) {
	if sig.Peek() != v {
		sig.Set(v)
	}
}

// syncFromFields copies the session's plain inputs into its signals. It is
// used after resets and by tests that place the session directly; live
// field edits already update the signals they came from.
func (r *renameUI) syncFromFields() {
	r.ensureSignals()
	setSignal(r.modeSig, r.mode)
	setSignal(r.findSig, r.find)
	setSignal(r.replaceSig, r.replace)
	setSignal(r.addTextSig, r.addText)
	setSignal(r.fmtNameSig, r.fmtName)
	setSignal(r.fmtStartSig, r.fmtStartText)
	setSignal(r.addSegSig, r.addSeg)
	setSignal(r.digitsSegSig, r.digitsSeg)
	setSignal(r.posSegSig, r.posSeg)
	setSignal(r.doneSig, r.done)
	setSignal(r.errSig, r.err)
}

func (r *renameUI) bumpPreview() {
	r.ensureSignals()
	r.previewRev.Set(r.previewRev.Peek() + 1)
}

// refresh republishes direct field edits made by tests and updates the
// live preview, matching one old immediate-mode frame.
func (r *renameUI) refresh() {
	r.syncFromFields()
	r.bumpPreview()
}

// renameUndoLife is how long the panel's completion pill keeps its 撤销
// button after a rename — and again after the window closes.
const renameUndoLife = 10 * time.Second

// renameDone remembers one applied batch for undo: the disk moves (current
// name → original name), every tray path the batch changed — items inside
// a renamed folder included — and the paths to put back if an undo's save
// fails.
type renameDone struct {
	ops   []renameOp
	paths map[string]string // item id → original path
}

// params reads the inputs into the planner's form. An unparsable 起始号
// is -1, which startOK rejects before 改名 is enabled.
func (r *renameUI) params() renameParams {
	p := renameParams{
		mode:       renameMode(r.mode),
		find:       r.find,
		replace:    r.replace,
		addText:    r.addText,
		addBefore:  r.addSeg == 0,
		fmtName:    r.fmtName,
		fmtDigits:  r.digitsSeg + 1,
		fmtNumLast: r.posSeg == 1,
	}
	if n, err := strconv.Atoi(r.fmtStartText); err == nil {
		p.fmtStart = n
	} else {
		p.fmtStart = -1
	}
	return p
}

// startOK reports whether 起始号 parses; the input defaults to "1" and
// any non-number shows as an inline hint and disables 改名.
func (r *renameUI) startOK() bool {
	n, err := strconv.Atoi(r.fmtStartText)
	return err == nil && n >= 0
}

// plan is the live preview of the current inputs over the chosen items.
func (r *renameUI) plan() renamePlan {
	return planRenameIn(r.host.Loc(), r.items, r.params())
}

// blocked reports whether 改名 must stay disabled: a conflicting row, no
// change at all, or an unparsable 起始号. The button and the Enter
// shortcut both consult it, so the keyboard can never start a batch the
// button would refuse.
func (r *renameUI) blocked(pl renamePlan) bool {
	return pl.conflicts > 0 || pl.changed == 0 ||
		(renameMode(r.mode) == ModeFormat && !r.startOK())
}

// setErr shows msg inline and repaints.
func (r *renameUI) setErr(msg string) {
	r.err = msg
	r.repaint()
}

// fail shows msg where the user is looking: inline while the window is
// open, and in the panel's error pill when it is closed — the 撤销 pill's
// own case, where an inline message would be invisible.
func (r *renameUI) fail(msg string) {
	r.err = msg
	r.syncFromFields()
	if r.win != nil {
		r.repaint()
		return
	}
	r.f.bumpPill()
	r.host.ToastError(msg, time.Now().Add(8*time.Second))
}

// undoBlockedName names an original name a batch's undo cannot go back to
// because something else holds it now.
func undoBlockedName(ops []renameOp) string {
	for _, op := range ops {
		st, err := os.Lstat(op.dst)
		if err != nil || sameFile(op.src, st) {
			continue
		}
		return filepath.Base(op.dst)
	}
	return ""
}

// undoErr words a failed undo: a taken original name is named outright,
// everything else keeps the executor's explanation, in the language of l.
func undoErr(l locales.Messages, ops []renameOp, err error) string {
	if name := undoBlockedName(ops); name != "" {
		return l.RenameUndoNameTaken(name)
	}
	return l.RenameUndoFailed(err.Error())
}

// repaint publishes the session's state to the retained views and asks
// the window and panel to draw again.
func (r *renameUI) repaint() {
	r.syncFromFields()
	r.f.bumpPill()
	if r.win != nil {
		r.win.Invalidate()
	}
	r.host.InvalidatePanel()
}

// undoOps returns ops with source and target swapped.
func undoOps(ops []renameOp) []renameOp {
	out := make([]renameOp, len(ops))
	for i, op := range ops {
		out[i] = renameOp{src: op.dst, dst: op.src}
	}
	return out
}

// pathUpdates maps the batch's items — and every tray item inside a
// renamed folder, whose path changes with it — to their new paths, and
// returns the original paths so 撤销 can put both back.
func (r *renameUI) pathUpdates(pl renamePlan) (next, orig map[string]string) {
	next = make(map[string]string, len(pl.ops))
	orig = make(map[string]string, len(pl.ops))
	for _, row := range pl.rows {
		if row.newPath == row.oldPath {
			continue
		}
		next[row.item.ID] = row.newPath
		orig[row.item.ID] = row.oldPath
	}
	for _, it := range r.host.Store().Items {
		if it.Path == "" { // text items have no path to follow
			continue
		}
		if _, done := next[it.ID]; done {
			continue
		}
		for _, row := range pl.rows {
			if row.newPath == row.oldPath || !pathInside(row.oldPath, it.Path) {
				continue
			}
			rel, err := filepath.Rel(row.oldPath, it.Path)
			if err != nil {
				continue
			}
			next[it.ID] = filepath.Join(row.newPath, rel)
			orig[it.ID] = it.Path
			break
		}
	}
	return next, orig
}

// apply runs the previewed batch: disk moves first, then the tray paths.
// A disk failure already rolled back inside execRename; a store failure
// rolls the disk moves back so the tray never points at names that do not
// exist. On success the window shows its done state and the panel gets
// the 撤销 pill.
func (r *renameUI) apply() {
	if r.win == nil || r.done != nil {
		return
	}
	pl := r.plan()
	if r.blocked(pl) {
		return
	}
	l := r.host.Loc()
	if err := execRenameWith(r.seams.NoReplace, l, pl.ops); err != nil {
		r.setErr(err.Error())
		return
	}
	next, orig := r.pathUpdates(pl)
	if _, err := r.host.Store().UpdatePaths(next); err != nil {
		r.setErr(saveErr(l, err, renameRestore(r.seams.NoReplace, l, pl.ops)))
		return
	}
	for id := range next {
		r.f.InvalidateThumbnail(id) // the cached thumb was decoded at the old path
	}
	r.err = ""
	r.done = &renameDone{ops: undoOps(pl.ops), paths: orig}
	r.undoUntil = time.Now().Add(renameUndoLife)
	r.repaint()
}

// renameRestore puts the disk names back after the tray could not record
// the batch, and returns what the failed rollback said in the language of
// l, nil when every name is back.
func renameRestore(noClobber func(src, dst string) error, l locales.Messages, ops []renameOp) error {
	return execRenameWith(noClobber, l, undoOps(ops))
}

// saveErr words a failed tray save: a rollback that could not put every
// name back says so, a clean one says the names were restored.
func saveErr(l locales.Messages, err, restore error) string {
	if restore != nil {
		return l.RenameSaveFailedRestore(err.Error(), restore.Error())
	}
	return l.RenameSaveFailedRestored(err.Error())
}

// undo moves the last batch's files back to their original names — never
// overwriting, so an original name taken since fails instead of losing
// the newer file — and restores the tray paths, nested items included.
// Only the latest batch can be undone; a successful undo consumes it.
func (r *renameUI) undo() {
	d := r.done
	if d == nil {
		return
	}
	l := r.host.Loc()
	if err := execRenameWith(r.seams.NoReplace, l, d.ops); err != nil {
		r.fail(undoErr(l, d.ops, err))
		return
	}
	if _, err := r.host.Store().UpdatePaths(d.paths); err != nil {
		// The names are back but the tray could not record it: rename
		// forward again so tray and disk agree, and keep 撤销 available.
		// fail puts it in the panel's error pill when the window is gone.
		r.fail(saveErr(l, err, renameRestore(r.seams.NoReplace, l, d.ops)))
		return
	}
	for id := range d.paths {
		r.f.InvalidateThumbnail(id)
	}
	n := len(d.ops)
	r.done, r.undoUntil, r.err = nil, time.Time{}, ""
	r.host.ToastOK(l.RenameUndone(n), time.Now().Add(4*time.Second))
	r.repaint()
}

// resetSession resets the rename session fields for items.
func (r *renameUI) resetSession(items []store.Item) {
	r.items = items
	r.mode, r.find, r.replace = int(ModeReplace), "", ""
	r.addText, r.addSeg = "", 1
	r.fmtName, r.fmtStartText, r.digitsSeg, r.posSeg = "", "1", 0, 1
	r.done, r.undoUntil, r.err, r.booted = nil, time.Time{}, "", false
}

// openRename shows the 重新命名 window for items, or re-focuses the one
// already open — a single instance like Settings. The rakko releases its
// global Esc/Space while the window is key (the same handover Settings
// uses) and remembers the app to give the keyboard back to on close; that
// memory is taken only when the window is created, so re-opening an
// existing window never loses it.
func (f *Feature) OpenRename(items []store.Item) {
	if len(items) == 0 || f.host.Store() == nil {
		return
	}
	if f.rn == nil {
		f.rn = &renameUI{f: f, host: f.host, seams: f.seams}
	}
	r := f.rn
	// Close the panel before opening Rename, as Settings and Note do.
	f.host.Hide()
	r.resetSession(items)
	r.syncFromFields()
	r.bumpPreview()
	f.host.ReleaseKeys()
	if r.win != nil {
		r.repaint()
		r.seams.Activate()
		r.seams.Show(r.win)
		r.seams.Focus(r.win)
		return
	}
	r.prevPID = f.host.PriorAppPID()
	frame := geometry.Center(RenameWidth, RenameHeight,
		mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea)
	w := r.seams.NewWindow(mygo.WindowOptions{
		Title: renameTitleIn(f.host.Loc(), len(items)), Width: RenameWidth, Height: RenameHeight,
		X: frame.X, Y: frame.Y,
		Hidden: true, BackgroundColor: "#0B0B0D",
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: 9, Y: 12},
		DisableResize:        true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(r.view),
	})
	// The dark chrome regardless of the system appearance: AppKit's on
	// macOS, DWM's caption on Windows, which also gets the framed look.
	platform.SetWindowAppearance(w.NativeHandle(), true)
	platform.ConfigureFramedWindow(w.NativeHandle(), true)
	w.SetWindowButtonsTheme(mygo.ThemeDark)
	w.SetBounds(frame)
	w.OnClosed(r.onClose)
	r.win = w
	r.seams.Show(w)
	r.seams.Activate()
	r.seams.Focus(w)
}

// RenameOpen reports the 重新命名 window is up.
func (f *Feature) RenameOpen() bool { return f != nil && f.rn != nil && f.rn.win != nil }

// RenameWindow is the open 重新命名 window, nil when it is closed.
func (f *Feature) RenameWindow() *mygo.Window {
	if f == nil || f.rn == nil {
		return nil
	}
	return f.rn.win
}

// RetitleRename names the open window in the language of l after a live
// language switch.
func (f *Feature) RetitleRename(l locales.Messages) {
	if f == nil || f.rn == nil || f.rn.win == nil {
		return
	}
	f.rn.win.SetTitle(renameTitleIn(l, len(f.rn.items)))
}

// RenameNextTick is the 撤销 pill's expiry.
func (f *Feature) RenameNextTick(time.Time) time.Time {
	if f == nil || f.rn == nil {
		return time.Time{}
	}
	return f.rn.undoUntil
}

// RenameTitle names the window and the menu item in the source language;
// renameTitleIn says it in the language of l, and a.renameTitle in the
// language the rakko shows.
func RenameTitle(n int) string { return renameTitleIn(locales.In(""), n) }

// renameTitleIn is renameTitle in the language of l.
func renameTitleIn(l locales.Messages, n int) string {
	if n > 1 {
		return l.RenameTitleMany(n)
	}
	return l.RenameTitle()
}

// onClose is the window going away: forget it, restart the 撤销 pill's
// clock so it stays reachable for a full renameUndoLife, and hand the
// keyboard back the way every feature window does.
func (r *renameUI) onClose() {
	r.win = nil
	if r.done != nil {
		r.undoUntil = time.Now().Add(renameUndoLife)
		r.f.bumpPill()
	}
	if r.host.Quitting() {
		return
	}
	prev := r.prevPID
	r.prevPID = 0
	r.host.WindowClosed(prev)
}

// renameUndoPill is the completion prompt: 「已重新命名 N 项」 with 撤销 in
// the panel's toast stack, so the undo outlives the window. It stays for
// renameUndoLife and disappears on its own after that.
func (f *Feature) RenameUndoPill() {
	if f == nil {
		return
	}
	f.ensureSignals()
	ui.Dynamic(func() {
		_ = f.pillRev.Get()
		c := ui.Current()
		r := f.rn
		if r == nil || r.done == nil || r.undoUntil.IsZero() || c.Now().After(r.undoUntil) {
			return
		}
		l := l10n.Loc()
		p := ui.Row().Key("pill-rename-undo").Style(s.Height(30), s.Padding(0, 8, 0, 14), s.Radius(15), s.Align(s.Center), s.Gap(8), s.Background(fill2))
		p.Children(func() {
			ui.Text(l.RenameDoneCount(len(r.done.ops))).Style(s.SingleLine(true), s.FontSize(11), s.TextColor(ink))
			ui.Button(l.RenameUndo()).Label(l.RenameUndoLabel()).OnClick(func() {
				r.undo()
			})
		})
	})
}

// renameView draws the window: the drawn title bar (centered like the
// Settings mock), the three-way segment, that mode's inputs, the live
// preview, and 取消/改名. The done state replaces the form with the result
// and 撤销/完成.
func (r *renameUI) view() {
	r.ensureSignals()
	c := ui.Current()
	c.SetTheme(theme.SettingsThemeFor(l10n.ForWindows))
	c.Root().Style(s.Background(theme.SettingsBackground))
	if r.win == nil {
		return
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		if r.win != nil {
			r.win.Close()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if r.win != nil {
			r.win.Close()
		}
	})
	applyOrClose := func() {
		if r.done != nil {
			if r.win != nil {
				r.win.Close()
			}
		} else {
			r.apply()
		}
	}
	ui.Shortcut(0, ui.KeyEnter, applyOrClose)
	l := l10n.Loc()
	ui.Column().Key("win").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		bar := c.TitleBar()
		ui.Row().Key("titlebar").Style(
			s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				b := bar.Get()
				return s.Of(
					s.Height(max(float32(b.Height), 38)),
					s.Padding(0, float32(b.Right), 0, float32(b.Left)),
				)
			}),
		).DragWindow().Children(func() {
			settingsui.Text(renameTitleIn(l, len(r.items)), 13).Style(
				s.SingleLine(true), s.FontWeight(s.Weight(700)), s.TextColor(ink2),
			)
		})
		ui.Dynamic(func() {
			_ = r.doneSig.Get()
			if d := r.done; d != nil {
				r.doneView(d)
				return
			}
			r.formView(applyOrClose)
		})
	})
	r.booted = true
}

// formView is the editable part of the window, kept mounted while the
// fields change so typing keeps the editor's focus.
func (r *renameUI) formView(applyOrClose func()) {
	l := l10n.Loc()
	ui.Column().Key("body").Style(s.Padding(0, 16, 12, 16), s.Gap(10), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		sg := settingsui.SegmentedWidth("mode", l.RenameModeLabel(), r.modeSig, true,
			l.RenameModeReplace(), l.RenameModeAdd(), l.RenameModeFormat())
		sg.OnChange(func() {
			r.mode = r.modeSig.Peek()
			r.booted = false
			r.bumpPreview()
		})
		ui.DynamicOn(r.modeSig.Get, func(mode int) {
			r.inputSection(mode)
		})
		ui.Dynamic(func() {
			_ = r.previewRev.Get()
			r.previewSection()
		})
		ui.Show(func() bool { return r.errSig.Get() != "" }, func() {
			ui.Text(func() string { return r.errSig.Get() }).Style(s.FontSize(11), s.TextColor(danger), s.Padding(0, 2, 0, 2))
		})
		ui.Dynamic(func() {
			_ = r.previewRev.Get()
			r.buttons(applyOrClose)
		})
	})
}

// renameFieldRow is one form row in the new Settings row frame: 44pt minimum
// height, 7/14 padding, 13pt regular title, 14pt gap to the control.
func renameFieldRow(key, label string, fn func()) {
	settingsui.RowLine(key).Children(func() {
		settingsui.RowText(label, "")
		fn()
	})
}

// inputSection renders the active mode's card with the new Settings group
// card (12pt corners, #17181B) and 1pt hairlines between its rows.
func (r *renameUI) inputSection(mode int) {
	l := l10n.Loc()
	ui.Column().Key("rename-input-card").Style(s.Radius(12), s.Background(theme.SettingsCardBackground), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
		switch renameMode(mode) {
		case ModeReplace:
			renameFieldRow("rn-find", l.RenameFindRow(), func() {
				r.field("rn-find-in", &r.find, r.findSig, l.RenameFindPlaceholder(), true)
			})
			settingsui.Sep("rn-find")
			renameFieldRow("rn-with", l.RenameWithRow(), func() {
				r.field("rn-with-in", &r.replace, r.replaceSig, l.RenameWithPlaceholder(), false)
			})
		case ModeAdd:
			renameFieldRow("rn-add", l.RenameAddRow(), func() {
				r.field("rn-add-in", &r.addText, r.addTextSig, l.RenameAddPlaceholder(), true)
			})
			settingsui.Sep("rn-add")
			renameFieldRow("rn-addpos", l.RenamePositionRow(), func() {
				sg := settingsui.Segmented("rn-addpos", l.RenameAddPosLabel(), r.addSegSig,
					l.RenameBefore(), l.RenameAfter())
				sg.OnChange(func() {
					r.addSeg = r.addSegSig.Peek()
					r.bumpPreview()
				})
			})
		default: // ModeFormat
			renameFieldRow("rn-name", l.RenameNameRow(), func() {
				r.field("rn-name-in", &r.fmtName, r.fmtNameSig, l.RenameNamePlaceholder(), true)
			})
			settingsui.Sep("rn-name")
			renameFieldRow("rn-start", l.RenameStartRow(), func() {
				r.field("rn-start-in", &r.fmtStartText, r.fmtStartSig, "1", false)
			})
			settingsui.Sep("rn-start")
			renameFieldRow("rn-digits", l.RenameDigitsRow(), func() {
				sg := settingsui.Segmented("rn-digits", l.RenameDigitsLabel(), r.digitsSegSig, "1", "2", "3", "4")
				sg.OnChange(func() {
					r.digitsSeg = r.digitsSegSig.Peek()
					r.bumpPreview()
				})
			})
			settingsui.Sep("rn-digits")
			renameFieldRow("rn-pos", l.RenamePosRow(), func() {
				sg := settingsui.Segmented("rn-pos", l.RenamePosLabel(), r.posSegSig,
					l.RenameBefore(), l.RenameAfter())
				sg.OnChange(func() {
					r.posSeg = r.posSegSig.Peek()
					r.bumpPreview()
				})
			})
		}
	})
}

// field is one right-aligned single-line input inside a settingsRow:
// Enter applies the rename and Escape closes the window, the same keys
// the buttons answer — an input keeps them to itself otherwise.
func (r *renameUI) field(key string, value *string, sig *ui.Signal[string], placeholder string, first bool) {
	c := ui.Current()
	in := ui.TextInputBase(sig)
	in.Placeholder(placeholder)
	in.OnChange(func() {
		*value = sig.Peek()
		r.bumpPreview()
	})
	in.OnTextKey(func(k ui.TextKey) bool {
		switch k.Key {
		case ui.KeyEnter:
			r.apply()
			return true
		case ui.KeyEscape:
			if r.win != nil {
				r.win.Close()
			}
			return true
		}
		return false
	})
	if first && !r.booted {
		in.AutoFocus()
		r.booted = true
	}
	in.Key(key).Style(s.Width(180), s.FontSize(13), s.TextColor(ink), s.CaretColor(func() s.Color { return c.Theme().Accent })).Label(placeholder)
}

// previewSection is the live old → new list: conflicts render in danger
// red with their reason, unchanged rows dim. The list scrolls inside its
// card when the batch is long.
func (r *renameUI) previewSection() {
	l := l10n.Loc()
	pl := r.plan()
	// The preview takes whatever height the mode's card leaves, so the
	// format mode's four rows never push 改名 below the window: the list
	// scrolls inside its card instead.
	ui.Column().Key("sec-preview").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		settingsui.Text(l.RenamePreview(), 12).Style(
			s.SingleLine(true), s.FontWeight(s.Weight(700)),
			s.TextColor(theme.SettingsInkMuted), s.Padding(0, 4, 7, 4),
		)
		ui.Column().Key("card-preview").Style(s.Radius(12), s.Background(theme.SettingsCardBackground), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			ui.ScrollView().Key("rn-preview").Style(s.Width(s.Fill), s.Height(90)).TrackScroll(r.scroll).Children(func() {
				ui.Column().Key("rn-rows").Style(s.Width(s.Fill)).Children(func() {
					for i, row := range pl.rows {
						if i > 0 {
							settingsui.Sep("rn-" + row.item.ID)
						}
						rowEl := ui.Row().Key("rn-row-"+row.item.ID).Style(s.Align(s.Center), s.Gap(8), s.MinHeight(30), s.Padding(0, 14), s.Width(s.Fill))
						rowEl.Children(func() {
							settingsui.Text(row.oldName, 12).Style(s.SingleLine(true), s.TextColor(ink2))
							settingsui.Text("→", 12).Style(s.SingleLine(true), s.TextColor(theme.SettingsInkMuted))
							newColor := ink
							if row.warn != "" {
								newColor = danger
							} else if row.newName == row.oldName {
								newColor = theme.SettingsInkMuted
							}
							settingsui.Text(row.newName, 12).Style(s.SingleLine(true), s.TextColor(newColor))
							ui.Box().Style(s.Grow(1))
							if row.warn != "" {
								settingsui.Text(row.warn, 11).Style(s.SingleLine(true), s.TextColor(danger))
							}
						})
					}
				})
			})
		})
		// The status line under the card: how many rows change, or why
		// 改名 is locked.
		foot := ""
		switch {
		case !r.startOK() && renameMode(r.mode) == ModeFormat:
			foot = l.RenameStartNotNumber()
		case pl.conflicts > 0:
			foot = l.RenameConflicts(pl.conflicts)
		case pl.changed == 0:
			foot = l.RenameNoChange()
		}
		if foot != "" {
			color := theme.SettingsInkMuted
			if pl.conflicts > 0 {
				color = danger
			}
			settingsui.Text(foot, 11.5).Style(s.TextColor(color), s.Padding(4, 14, 0, 14))
		}
	})
}

// buttons is the footer row: 取消 on the left's right side pair as macOS
// dialogs do — 取消 secondary, 改名 the accented default (Enter), greyed
// while anything blocks the batch.
func (r *renameUI) buttons(apply func()) {
	l := l10n.Loc()
	blocked := r.blocked(r.plan())
	ui.Row().Key("rn-buttons").Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.Padding(4, 0, 0, 0)).Children(func() {
		settingsui.Button("cancel", l.RenameCancel(), false, func() { r.win.Close() }).
			Label(l.RenameCancelLabel())
		settingsui.Button("apply", l.RenameApply(), true, apply).
			Disabled(blocked).Label(l.RenameApplyLabel())
	})
}

// doneView replaces the form after a batch applied: the completion line
// with 撤销 (which restores the original names and stays available until
// used or a new batch applies) and 完成 to close. Enter/Esc close here.
func (r *renameUI) doneView(d *renameDone) {
	l := l10n.Loc()
	ui.Column().Key("done").Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Children(func() {
		settingsui.Text(l.RenameDoneCount(len(d.ops)), 15).Style(s.FontWeight(s.Weight(700)), s.TextColor(ink))
		settingsui.Text(l.RenameDoneSynced(), 11.5).Style(s.TextColor(theme.SettingsInkMuted))
		ui.Show(func() bool { return r.errSig.Get() != "" }, func() {
			ui.Text(func() string { return r.errSig.Get() }).Style(
				s.FontSize(11.5), s.FixedLineHeight(settingsui.Line(11.5)),
				s.TextColor(danger), s.Padding(0, 24, 0, 24),
			)
		})
		ui.Row().Key("done-buttons").Style(s.Gap(8)).Children(func() {
			settingsui.Button("undo", l.RenameUndo(), false, r.undo).
				Label(l.RenameUndoThisLabel())
			settingsui.Button("done", l.RenameDoneClose(), true, func() { r.win.Close() }).
				Label(l.RenameDoneCloseLabel())
		})
	})
}
