package board

// The whiteboard's contract with the shell. The feature owns the board file,
// the editor and its floating window; the shell owns the panel, the desktop
// pins and the keyboard, and reports results the way it does for every
// feature. The interface is defined here, where it is used, so the whiteboard
// never imports the app's main package.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/platform"
	"rakko/locales"
)

// A Host is everything the whiteboard needs from the shell.
type Host interface {
	// Report shows a failure the way the app reports every other one.
	Report(error)
	// Loc is the language the native surfaces and the window titles say.
	Loc() locales.Messages
	// DataDir is where the board store lives; empty means no session.
	DataDir() string
	// Hide collapses the notch panel before a window comes up.
	Hide()
	// ReleaseKeys gives up the app's global Esc/Space while a window is key.
	ReleaseKeys()
	// Quitting is true during app shutdown, when the keyboard is not handed back.
	Quitting() bool
	// InvalidatePanel repaints the notch panel, if there is one.
	InvalidatePanel()
	// InvalidatePins repaints the desktop cards with the given card ID.
	InvalidatePins(cardIDs ...string)
	// PanelFrame is the panel's current frame.
	PanelFrame() mygo.Rectangle
	// PinnedFrame is a desktop card's frame, if that card is pinned.
	PinnedFrame(cardID string) (mygo.Rectangle, bool)
	// ClearShell moves a window out from under the notch or island.
	ClearShell(frame, area mygo.Rectangle) mygo.Rectangle
	// PriorAppPID is the app to give the keyboard back to, 0 for none.
	PriorAppPID() int
	// WindowClosed hands the keyboard back after one of our windows closes.
	WindowClosed(prevPID int)
}

// Seams are the OS calls the whiteboard makes. New fills them with the real
// implementations; a headless test replaces the ones it needs so no window
// server, Trash, dialog or system clipboard is touched.
type Seams struct {
	Activate        func()
	Reveal          func(string)
	Trash           func(string) (string, error)
	Show            func(*mygo.Window)
	Focus           func(*mygo.Window)
	CloseWindow     func(*mygo.Window)
	NewWindow       func(mygo.WindowOptions) *mygo.Window
	ConfigureWindow func(uintptr, bool)
	OpenImageDialog func(*mygo.Window) ([]string, error)
	SaveFileDialog  func(*mygo.Window, string, string, []string) (string, error)
	OpenBoardDialog func(*mygo.Window) ([]string, error)

	ReadClipboardImage   func() []byte
	WriteClipboardData   func(transfer.Data, bool) error
	ClipboardFingerprint func(*ui.Context) string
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
	if s.Trash == nil {
		s.Trash = d.Trash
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
	if s.ConfigureWindow == nil {
		s.ConfigureWindow = d.ConfigureWindow
	}
	if s.OpenImageDialog == nil {
		s.OpenImageDialog = d.OpenImageDialog
	}
	if s.SaveFileDialog == nil {
		s.SaveFileDialog = d.SaveFileDialog
	}
	if s.OpenBoardDialog == nil {
		s.OpenBoardDialog = d.OpenBoardDialog
	}
	if s.ReadClipboardImage == nil {
		s.ReadClipboardImage = d.ReadClipboardImage
	}
	if s.WriteClipboardData == nil {
		s.WriteClipboardData = d.WriteClipboardData
	}
	if s.ClipboardFingerprint == nil {
		s.ClipboardFingerprint = d.ClipboardFingerprint
	}
	return s
}

// DefaultSeams is the real OS seam set. New fills the zero fields with it;
// a test starts from it and replaces the calls it must fake.
func DefaultSeams() Seams { return defaultSeams() }

func defaultSeams() Seams {
	return Seams{
		Activate:        platform.ActivateSelf,
		Reveal:          platform.RevealInFileManager,
		Trash:           platform.TrashFile,
		Show:            func(w *mygo.Window) { w.Show() },
		Focus:           func(w *mygo.Window) { w.Focus() },
		CloseWindow:     func(w *mygo.Window) { w.Close() },
		NewWindow:       func(opts mygo.WindowOptions) *mygo.Window { return mygo.NewWindow(opts) },
		ConfigureWindow: platform.ConfigureFramedWindow,
		OpenImageDialog: func(w *mygo.Window) ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:   w,
				Multiple: true,
				Filters:  []mygo.FileFilter{{Name: "Images", Extensions: boardSupportedImageExts}},
			})
		},
		SaveFileDialog: func(w *mygo.Window, name string, filterName string, exts []string) (string, error) {
			return mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:      w,
				DefaultPath: name,
				Filters:     []mygo.FileFilter{{Name: filterName, Extensions: exts}},
			})
		},
		OpenBoardDialog: func(w *mygo.Window) ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:   w,
				Multiple: false,
				Filters:  []mygo.FileFilter{{Name: "Rakko Board", Extensions: []string{"json", "rakkoboard.json"}}},
			})
		},
		ReadClipboardImage: func() []byte { return mygo.Clipboard.ReadImage() },
		WriteClipboardData: func(d transfer.Data, concealed bool) error {
			return mygo.Clipboard.Write(d, mygo.ClipboardOptions{Concealed: concealed})
		},
		ClipboardFingerprint: clipboardFingerprint,
	}
}
