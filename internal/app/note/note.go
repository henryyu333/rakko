package note

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	notestore "rakko/internal/note"
	"rakko/internal/platform"
	"rakko/internal/textfit"
	"rakko/internal/theme"
	"rakko/locales"
)

// The 便利贴 card and its window (design §6): one Markdown file edited in
// a floating 320 × 380 window. Typing saves 400 ms after it stops, with a
// temporary file renamed over the note; there is no save button and no
// 已保存 line. The window takes the keyboard to type but stays out of the
// Dock and ⌘Tab (the app is an accessory already), and a change made to
// the file by another editor shows up here when nothing is unsaved.
const (
	saveDelay = 400 * time.Millisecond // 停止输入多久后落盘
	Width     = 320
	Height    = 380
	barH      = 30
	MinWidth  = 240
	MinHeight = 200
	// PreviewLines is the 2 × 1 card's preview line count.
	PreviewLines = 3
	bg           = "#1C1C1E" // theme.SurfaceRaise, the window's fill before the view paints
	// captionReserveWin is the DIP width of the three caption buttons a
	// Windows client area carries at its right (ui.TitleBar.Right). A note
	// narrower than MinWidth plus that reserve squeezes the heading between
	// the traffic-light reserve and the bar's own two buttons.
	captionReserveWin = 138
)

// minWidth is the window's minimum width: the macOS window constrains its
// content directly, while the Windows window constrains the outer frame and
// draws the caption buttons over the client's right edge, so the same usable
// width needs their reserve on top. A note is born at Width, so the reserve
// may not push the minimum past it: a window its own minimum widens lands off
// the spot it was centered on and can hang past the screen edge.
func minWidth(windows bool) int {
	if windows {
		return min(MinWidth+captionReserveWin, Width)
	}
	return MinWidth
}

// Seams are the OS calls the note makes. New fills them with the real
// implementations; a headless test replaces the ones it needs so no window
// server or file watch touches the machine.
type Seams struct {
	Activate    func()
	Reveal      func(string)
	Show        func(*mygo.Window)
	Focus       func(*mygo.Window)
	CloseWindow func(*mygo.Window)
	NewWindow   func(mygo.WindowOptions) *mygo.Window
	WatchFile   func(string, func()) (*notestore.Watch, error)
}

func defaultSeams() Seams {
	return Seams{
		Activate:    platform.ActivateSelf,
		Reveal:      platform.RevealInFileManager,
		Show:        func(w *mygo.Window) { w.Show() },
		Focus:       func(w *mygo.Window) { w.Focus() },
		CloseWindow: func(w *mygo.Window) { w.Close() },
		NewWindow:   func(opts mygo.WindowOptions) *mygo.Window { return mygo.NewWindow(opts) },
		WatchFile:   notestore.WatchFile,
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := defaultSeams()
	if s.Activate == nil {
		s.Activate = d.Activate
	}
	if s.Reveal == nil {
		s.Reveal = d.Reveal
	}
	if s.Show == nil {
		s.Show = d.Show
	}
	if s.Focus == nil {
		s.Focus = d.Focus
	}
	if s.CloseWindow == nil {
		s.CloseWindow = d.CloseWindow
	}
	if s.NewWindow == nil {
		s.NewWindow = d.NewWindow
	}
	if s.WatchFile == nil {
		s.WatchFile = d.WatchFile
	}
	return s
}

// Feature is the note behind the 便利贴 card and, while it is open, its
// window. text is the file as the last read, save or outside change left
// it — what the card draws; draft is the editor's text and equals text
// while nothing is unsaved.
type Feature struct {
	host  Host
	seams Seams
	store *notestore.Store

	win     *mygo.Window
	booted  bool
	top     bool
	prevPID int
	frame   mygo.Rectangle // last frame, so a reopen keeps the spot this launch

	text  string
	draft string
	seen  string    // draft as of the last tick, for the save delay
	since time.Time // when the draft last changed
	// locked is set while the file could not be read: an empty editor over
	// a note nobody has seen would overwrite it, so the window shows the
	// failure instead of an editable copy and nothing is written back.
	locked bool

	watch *notestore.Watch
}

// New opens the note behind the card, with its file and its change watch.
// A host without a data directory, or a folder that cannot be made, returns
// no Feature.
func New(host Host) (*Feature, error) { return NewWithSeams(host, defaultSeams()) }

// DefaultSeams is the real OS seam set. The app's headless tests take it and
// replace the file watch, exactly as the feature's own tests do.
func DefaultSeams() Seams { return defaultSeams() }

// NewWithSeams is New with the OS calls replaced, for a headless test that
// must open a window without a window server or watch a file without an app
// loop.
func NewWithSeams(host Host, seams Seams) (*Feature, error) {
	if host == nil || host.DataDir() == "" {
		return nil, nil
	}
	seams = seams.withDefaults()
	store, err := notestore.Open(host.DataDir())
	if err != nil {
		return nil, err
	}
	n := &Feature{host: host, seams: seams, store: store}
	n.rewatch()
	return n, nil
}

// Toggle opens the note window, or closes it when it is already up.
func (n *Feature) Toggle() bool {
	if n.win != nil {
		n.close()
		return true
	}
	return n.open()
}

// NewNote makes a fresh empty note the one the card edits and opens it.
func (n *Feature) NewNote() error { return n.newNote() }

// ShowFront shows the window and gives it the keyboard; a closed note opens
// first. The home search's 「打开」 uses it.
func (n *Feature) ShowFront() bool { return n.showFront() }

// Open shows the window at its remembered frame, or the frame SetFrame set.
func (n *Feature) Open() bool { return n.open() }

// SetFrame is where the next open places the window, for the app's
// real-window smokes and a future remembered position.
func (n *Feature) SetFrame(r mygo.Rectangle) { n.frame = r }

// Close lands the draft and shuts the window.
func (n *Feature) Close() { n.close() }

// Tick writes the debounced draft when its delay is over.
func (n *Feature) Tick(now time.Time) { n.tick(now) }

// NextTick is the pending autosave's deadline, zero when nothing waits.
func (n *Feature) NextTick(now time.Time) time.Time {
	if n == nil || n.locked || !n.dirty() {
		return time.Time{}
	}
	if n.since.IsZero() {
		return now
	}
	return n.since.Add(saveDelay)
}

// Flush writes the draft now, before a close or the app quitting.
func (n *Feature) Flush() error { return n.flush() }

// View draws the note's window content: the bar and the editor. The app's
// gallery and real-window smokes render it headlessly.
func (n *Feature) View(c *ui.Context) { n.noteView(c) }

// Window is the floating note window, nil while it is closed.
func (n *Feature) Window() *mygo.Window {
	if n == nil {
		return nil
	}
	return n.win
}

// WindowOpen reports whether the note window is up.
func (n *Feature) WindowOpen() bool { return n != nil && n.win != nil }

// Path is the active note file's path.
func (n *Feature) Path() string {
	if n == nil || n.store == nil {
		return ""
	}
	return n.store.Path()
}

// Text is the note as the last read, save or outside change left it — what
// the card draws.
func (n *Feature) Text() string {
	if n == nil {
		return ""
	}
	return n.text
}

// Draft is the editor's current text.
func (n *Feature) Draft() string {
	if n == nil {
		return ""
	}
	return n.draft
}

// SetDraft replaces the editor's text without touching disk; the app's
// real-window smokes use it to type without synthetic keystrokes.
func (n *Feature) SetDraft(text string) { n.draft = text }

// SeedText makes text both the saved text and the draft, without touching
// disk, for a real-window smoke that starts from a written note.
func (n *Feature) SeedText(text string) {
	n.text, n.draft, n.seen = text, text, text
}

// SetTop turns 置顶 on or off; a window built later is told again on open.
func (n *Feature) SetTop(on bool) { n.setTop(on) }

// SelectNote makes another note the one the card edits, writing the current
// draft first.
func (n *Feature) SelectNote(id string) error { return n.selectNote(id) }

// ID is the active note's ID.
func (n *Feature) ID() string {
	if n == nil || n.store == nil {
		return ""
	}
	return n.store.ID()
}

// Dirty reports unsaved text in the editor.
func (n *Feature) Dirty() bool { return n != nil && n.dirty() }

// Invalidate repaints the card, the window and the note's pinned card.
func (n *Feature) Invalidate() { n.invalidate() }

// SetLocked marks the editor unreadable for a gallery or smoke fixture; the
// real lock always comes from a failed read.
func (n *Feature) SetLocked(locked bool) { n.locked = locked }

// Shutdown stops the file watch; the app calls it on quit.
func (n *Feature) Shutdown() {
	if n.watch != nil {
		n.watch.Close()
		n.watch = nil
	}
}

// rewatch stops any prior file watch, loads the active note, and starts
// watching its file so edits made in another editor show up immediately.
func (n *Feature) rewatch() {
	if n.watch != nil {
		n.watch.Close()
		n.watch = nil
	}
	if err := n.load(); err != nil {
		n.host.Report(err)
	}
	if w, err := n.seams.WatchFile(n.store.Path(), func() {
		mygo.RunOnMain(n.noteOutside)
	}); err == nil {
		n.watch = w
	} else {
		n.host.Report(err)
	}
}

// load reads the note into text and draft. A note that cannot be read stays
// locked: text and draft keep whatever they had, and no save may run until a
// read succeeds.
func (n *Feature) load() error {
	text, err := n.store.Read()
	if err != nil {
		n.locked = true
		return err
	}
	n.locked = false
	n.text, n.draft, n.seen = text, text, text
	return nil
}

// selectNote makes another note the one the card edits and reads it in:
// the watch follows the new file, so a change to either still lands. The
// current draft is written first, so a search row never costs a sentence.
// A note that cannot be read keeps the window locked, as load does.
func (n *Feature) selectNote(id string) error {
	if id == n.store.ID() {
		return nil
	}
	if err := n.flush(); err != nil {
		return err
	}
	if err := n.store.Select(id); err != nil {
		return err
	}
	n.rewatch()
	n.invalidate()
	return nil
}

// newNote makes a fresh empty note the one the card edits: the draft is
// written first, so the old note never loses a sentence.
func (n *Feature) newNote() error {
	if err := n.flush(); err != nil {
		return err
	}
	if err := n.store.New(); err != nil {
		return err
	}
	n.rewatch()
	n.host.NoteStale()
	n.invalidate()
	return nil
}

// dirty reports unsaved text in the editor.
func (n *Feature) dirty() bool { return n.draft != n.text }

// tick writes the draft once it has been still for saveDelay and
// reports whether it wrote: the debounce the design asks for, driven by
// the app's own 30 ms tick so no timer of its own runs.
func (n *Feature) tick(now time.Time) bool {
	if n.locked {
		return false
	}
	if !n.dirty() {
		n.since = time.Time{}
		n.seen = n.draft
		return false
	}
	if n.draft != n.seen {
		n.seen, n.since = n.draft, now
	}
	if n.since.IsZero() || now.Sub(n.since) < saveDelay {
		return false
	}
	if err := n.flush(); err != nil {
		n.host.Report(err)
	}
	return true
}

// flush writes the draft now: a close, Esc, the panel folding away or the
// app quitting never drops what was typed.
func (n *Feature) flush() error {
	if n.locked || !n.dirty() {
		return nil
	}
	if err := n.store.Write(n.draft); err != nil {
		return err
	}
	n.text, n.seen, n.since = n.draft, n.draft, time.Time{}
	n.host.NoteStale() // the search's index has older text
	n.invalidate()     // the card's heading and preview follow the file
	return nil
}

// adopt takes a change another program made to the file, unless the
// window holds unsaved input: then the user's text wins until it is
// saved, and the card keeps showing the file's own copy.
func (n *Feature) adopt(text string) bool {
	if n.dirty() || text == n.text {
		return false
	}
	n.text, n.draft, n.seen = text, text, text
	return true
}

// invalidate redraws the card and the window, and the note's pinned card:
// a free pin does not repaint on its own, so its heading and preview would
// keep the old text until something else touched it.
func (n *Feature) invalidate() {
	if n.win != nil {
		n.win.Invalidate()
	}
	n.host.InvalidatePanel()
	n.host.InvalidatePins("note")
}

// noteOutside runs on the main thread when the watch sees the file
// change; our own saves land here too and change nothing.
func (n *Feature) noteOutside() {
	if n.host.Quitting() {
		return
	}
	text, err := n.store.Read()
	if err != nil {
		n.host.Report(err)
		return
	}
	n.host.NoteStale() // another editor wrote; the search's index has older text
	if n.locked {
		// The file is readable again (an editor's save replaced it, or the
		// permissions came back): the window returns to editing it.
		n.locked = false
		n.text, n.draft, n.seen = text, text, text
		n.invalidate()
		return
	}
	if n.adopt(text) {
		n.invalidate()
	}
}

// open shows the window: under the pinned card when the card is on the
// desktop, else under the notch panel, kept inside the work area.
func (n *Feature) open() bool {
	a := n.host
	a.ReleaseKeys()
	if n.locked {
		if err := n.load(); err != nil {
			n.host.Report(err)
		}
	}
	frame := n.frame
	if n.win == nil {
		n.prevPID = 0
		if pid := n.host.PriorAppPID(); pid > 0 {
			n.prevPID = pid
		}
		if frame.Width == 0 || frame.Height == 0 {
			frame = n.freshFrame()
		}
		// Close the panel before opening the note so both platforms keep
		// it out of the way, as Settings and Rename do.
		a.Hide()
		w := n.seams.NewWindow(mygo.WindowOptions{
			Title: n.windowTitle(), Width: frame.Width, Height: frame.Height,
			X: frame.X, Y: frame.Y,
			Hidden: true, BackgroundColor: bg, AlwaysOnTop: n.top,
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 12, Y: 8},
			DisableFullScreen:    true,
			MinWidth:             minWidth(l10n.ForWindows), MinHeight: MinHeight,
			Content: ui.View(n.noteView),
		})
		if w != nil {
			w.OnClose(n.onClose)
			w.OnBlur(n.onBlur)
			w.OnResize(func() {
				if !w.IsMinimized() {
					n.frame = w.Bounds()
				}
			})
			w.OnMove(func() {
				if !w.IsMinimized() {
					n.frame = w.Bounds()
				}
			})
			platform.SetWindowAppearance(w.NativeHandle(), true)
			platform.ConfigureFramedWindow(w.NativeHandle(), true)
			w.SetWindowButtonsTheme(mygo.ThemeDark)
		}
		n.win = w
		n.booted = false
	}
	if n.win != nil {
		n.frame = n.win.Bounds()
	}
	n.seams.Show(n.win)
	n.seams.Activate()
	n.seams.Focus(n.win)
	n.invalidate()
	return true
}

// showFront shows the note's window and gives it the keyboard; a closed
// note opens first. The home search's 「打开」 uses it, so an open note is
// raised and focused, never toggled away the way the card's own tap does.
func (n *Feature) showFront() bool {
	if n.win == nil {
		return n.open()
	}
	n.host.Hide()
	n.seams.Show(n.win)
	n.seams.Activate()
	n.seams.Focus(n.win)
	n.invalidate()
	return true
}

// close lands what was typed and shuts the window: the close button, Esc
// and a second tap on the card all come here.
func (n *Feature) close() {
	if err := n.flush(); err != nil {
		n.host.Report(err)
	}
	if n.win != nil {
		n.seams.CloseWindow(n.win)
	}
}

// onClose is the window going away: flush, forget the window, and give
// the keyboard back to whatever had it before — never hiding this app.
func (n *Feature) onClose(*mygo.CloseEvent) {
	a := n.host
	n.win = nil
	if err := n.flush(); err != nil && a != nil {
		n.host.Report(err)
	}
	if a.Quitting() {
		return
	}
	prev := n.prevPID
	n.prevPID = 0
	a.WindowClosed(prev)
}

// onBlur lands the draft when the window gives up the keyboard: clicking
// the panel or another app is never a reason to lose a sentence.
func (n *Feature) onBlur() { n.flush() }

// freshFrame is where a note window without a remembered place opens:
// under the pinned note card when it is on the desktop, else under the
// notch panel, centred on it and kept inside the work area.
func (n *Feature) freshFrame() mygo.Rectangle {
	anchor := n.host.PanelFrame()
	if frame, ok := n.host.PinnedFrame("note"); ok {
		anchor = frame
	}
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{
		X: anchor.X + anchor.Width/2,
		Y: anchor.Y + anchor.Height/2,
	}).WorkArea
	if anchor.Width == 0 || anchor.Height == 0 {
		return geometry.Center(Width, Height, area)
	}
	frame := noteFrameUnder(anchor, area)
	return n.host.ClearShell(frame, area)
}

// FrameUnder is where a note window opens for an anchor and a work area:
// centred under the anchor, above it when there is no room below, kept
// inside the area. Pure; unit-tested.
func FrameUnder(anchor, area mygo.Rectangle) mygo.Rectangle { return noteFrameUnder(anchor, area) }

// noteFrameUnder is where a note window opens for an anchor and a work
// area: centred under the anchor, above it when there is no room below,
// and kept inside the area. Pure; unit-tested.
func noteFrameUnder(anchor, area mygo.Rectangle) mygo.Rectangle {
	const gap = 8
	x := anchor.X + (anchor.Width-Width)/2
	y := anchor.Y + anchor.Height + gap
	if y+Height > area.Y+area.Height {
		y = anchor.Y - Height - gap
	}
	x = max(area.X, min(x, area.X+max(0, area.Width-Width)))
	y = max(area.Y, min(y, area.Y+max(0, area.Height-Height)))
	return mygo.Rectangle{X: x, Y: y, Width: Width, Height: Height}
}

// windowTitle is the window's title: the note's heading, or 便利贴.
func (n *Feature) windowTitle() string {
	if title := notestore.Title(n.text); title != "" {
		return title
	}
	return n.host.Loc().CardNote()
}

// noteView is the window: the 30pt bar with the heading and the three
// buttons, and the note's Markdown under it.
func (n *Feature) noteView(c *ui.Context) {
	l := l10n.Loc(c)
	c.Root().Background(theme.SurfaceRaise)
	ui.Column(c.Key("note")).Fill().Children(func() {
		n.noteBar(c, l)
		// The hairline separates the bar from the sheet without a frame, so
		// the note reads as one surface.
		ui.Box(c.Key("note-sep")).FillWidth().Height(0.5).Shrink(0).IgnoreInput(true).
			Background(ui.RGBA(255, 255, 255, 0.06))
		n.noteArea(c, l)
	})
}

// noteBar is the window's top row: the heading, then 在访达中显示, 置顶 and
// 关闭. The bar drags the window; the name lives in each button's tip and
// accessible label only. The heading follows the editor, so it changes as
// the first line is typed.
func (n *Feature) noteBar(c *ui.Context, l locales.Messages) {
	bar := c.TitleBar()
	title := notestore.Title(n.draft)
	if title == "" {
		title = l.CardNote()
	}
	winW, _ := c.Size()
	if winW <= 0 {
		winW = Width
	}
	const barBtns = 22 + 2 + 22 + 2 + 6 // two 22pt buttons, gaps, and 6pt title right margin
	avail := max(40, winW-(bar.Left+10)-(bar.Right+8)-barBtns)
	size := textfit.FitSize(c, title, 600, "", 11.5, 8.5, avail)
	barRow := ui.Row(c.Key("note-bar")).Height(max(barH, bar.Height)).Shrink(0).FillWidth().
		AlignItems(ui.Center).Padding(0, bar.Right+8, 0, bar.Left+10).Gap(2).DragWindow()
	hovered := barRow.Hovered()
	barRow.Children(func() {
		textfit.FitText(c.Key("note-title"), title, size, 600, avail).TextColor(theme.Ink2).Margin(0, 6, 0, 0).Grow(1).MinWidth(0)
		n.noteButton(c, "note-reveal", icons.Reveal, nil, l10n.OSText(l.NoteReveal(), l.NoteRevealWin()), false, !hovered, func() {
			if n.win != nil {
				n.frame = n.win.Bounds()
			}
			n.seams.Reveal(n.store.Path())
		})
		n.noteButton(c, "note-top", icons.Pin, icons.PinFilled, l.NoteKeepOnTop(), n.top, !hovered, func() {
			n.setTop(!n.top)
		})
	})
}

// setTop turns 置顶 on or off. The state lives on the note because the
// window is rebuilt on every reopen: a rebuilt one is told again (open), and
// the bar keeps drawing the flag from here.
func (n *Feature) setTop(on bool) {
	n.top = on
	if n.win != nil {
		n.win.SetAlwaysOnTop(on)
	}
}

// noteButton is one 22pt bar button: an theme.Accent tint and a solid icon while
// it is on (置顶), a quiet fill under the pointer, and the label in the tip
// only. An off button fades to 45% while the bar is left alone, so the
// resting sheet has one quiet affordance, not three competing glyphs;
// onIcon is the solid variant of a toggle's glyph.
func (n *Feature) noteButton(c *ui.Context, key string, icon, onIcon *ui.SVG, label string, on, faded bool, act func()) {
	b := ui.Row(c.Key(key)).Size(22, 22).Radius(6).Center().Label(label).Tooltip(label)
	glyph, col := icon, theme.Ink2
	switch {
	case on:
		if onIcon != nil {
			glyph = onIcon
		}
		col = theme.Accent
		b.Background(theme.Accent24)
	case b.Hovered():
		b.Background(theme.Fill2)
	}
	if !on && faded {
		b.Opacity(0.45)
	}
	b.Children(func() {
		ui.Icon(c, glyph).Size(13, 13).TextColor(col)
	})
	if b.Clicked() && act != nil {
		act()
	}
}

// noteArea is the note itself: Markdown source at 13pt, 1.55 line
// height, the caret in it on the window's first draw. Esc closes.
func (n *Feature) noteArea(c *ui.Context, l locales.Messages) {
	if n.locked {
		ui.Column(c.Key("note-locked")).Fill().Grow(1).MinHeight(0).Center().Padding(0, 12, 12, 12).
			Children(func() {
				textfit.PanelLines(c, l.NoteUnreadable(), 11.5, 0).TextAlign(ui.Center).TextColor(theme.Ink3)
			})
		return
	}
	area := ui.TextAreaBase(c.Key("note-area"), &n.draft).Fill().Grow(1).MinHeight(0).
		FontSize(theme.TypeBody).LineHeight(1.55).TextColor(theme.Ink).
		Padding(8, 14, 14, 14).Label(l.CardNote())
	if !n.booted {
		area.Focus()
		n.booted = true
	}
	area.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape {
			n.close()
			return true
		}
		return false
	})
}
