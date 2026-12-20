package tray

// The tray feature's contract with the shell. The feature owns the tray
// page's rows, the item menu, the drop zone, the shake basket and the
// "添加到 Rakko" receiver; the shell owns the store, the panel, the
// selection, the conversion pipeline, the drag session, the status
// surfaces and every window except the basket's own card. The interface is
// declared here, where it is used, so the feature never imports the app's
// main package or another feature.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/selection"
	"rakko/internal/store"
	"rakko/locales"
)

// A Host is everything the tray feature needs from the shell.
type Host interface {
	// Store is the tray history; nil in a headless fixture.
	Store() *store.Store
	// Loc is the language the rows, the menu and the status lines say.
	Loc() locales.Messages
	// Report shows a failure the way the app reports every other one.
	Report(error)

	// Selection is the panel's shared list selection.
	Selection() *selection.Set
	// VisibleItems is the list the current page shows and acts on.
	VisibleItems() []store.Item
	// IsLeaving reports an item dragged out and waiting to be removed.
	IsLeaving(store.Item) bool
	// MenuOpen reports whether a native context menu is up.
	MenuOpen() bool
	// InvalidatePanel repaints the notch panel.
	InvalidatePanel()
	// UpdatePanel runs fn on the panel's main-thread update pass: the same
	// hand-off a thumbnail decode used before the move.
	UpdatePanel(fn func())
	// HasWindow is false in a headless fixture.
	HasWindow() bool
	// WindowReady is true once the panel's native window exists and has a
	// height; a thumbnail decode started before that has nowhere to land.
	WindowReady() bool
	// PanelVisible reports the panel open.
	PanelVisible() bool
	// PointerDrag is true while a pointer drag session is live.
	PointerDrag() bool
	// ShowPanel opens the panel at its resting page.
	ShowPanel()
	// ReleaseKeys gives up the global keys a service flash does not hold.
	ReleaseKeys()
	// Changed tells the shell the store gained a row (repaint and thumbnail).
	Changed(error)
	// ToastOK posts a success status: a green dot.
	ToastOK(msg string, until time.Time)
	// Notice appends a startup problem to the status toast.
	Notice(msg string)
	// TogglePanel opens or collapses the panel, the menu-bar item's click.
	TogglePanel()
	// TrayMenu builds the menu-bar item's right-click menu.
	TrayMenu() *mygo.Menu
	// ProductName names the app when no menu-bar icon is installed.
	ProductName() string
	// ShowTrayTab brings the tray page forward.
	ShowTrayTab()

	// CopyText puts text on the clipboard without recording it again.
	CopyText(text string) bool
	// SetPinned pins or unpins every listed item.
	SetPinned(items []store.Item, pinned bool)
	// RemoveFromTray hides or deletes items as the tray page's 移除 does.
	RemoveFromTray(items []store.Item)
	// RemoveFromClipboard hides or deletes items as the clipboard page's.
	RemoveFromClipboard(items []store.Item)
	// Remove hides or deletes items as the current page's 移除 does.
	Remove(items []store.Item)
	// SettingsBroken is true while settings.json could not be read.
	SettingsBroken() bool

	// AppName resolves a bundle id to the name the rows show.
	AppName(bundle string) string
	// ExcludeClipboardApp stops recording copies from a bundle id.
	ExcludeClipboardApp(bundle string)
	// OpenPaths opens paths with their default app; it reports a failure.
	OpenPaths(paths []string)
	// ShowInFinder reveals paths in the file manager.
	ShowInFinder(paths []string)
	// Preview shows paths in the system's quick-look panel.
	Preview(paths []string)
	// Share offers paths and texts to the system's nearby sheet.
	Share(paths, texts []string) error
	// FileMenu is the file operations' submenu; no-op without a pipeline.
	FileMenu(m *ui.Menu, items []store.Item)
	// Renameable reports an item the 重新命名 window can act on.
	Renameable(store.Item) bool
	// OpenRename opens the 重新命名 window on items.
	OpenRename(items []store.Item)
	// CaptureTextBusy reports a running recognition for the item.
	CaptureTextBusy(store.Item) bool
	// CopyRecognizedText recognizes the picture and copies the text.
	CopyRecognizedText(store.Item)
	// CopyItem puts one item on the clipboard as ⌘C on it would.
	CopyItem(store.Item) bool
	// ClipSearch is the clipboard page's search text.
	ClipSearch() string
	// FocusMode is true while the app owns the keyboard.
	FocusMode() bool
	// FileThumbnail is the cached thumbnail of a stored item, if decoded.
	FileThumbnail(item store.Item) *ui.Bitmap
	// ThumbnailRev publishes thumbnail completion/discard/invalidation so
	// mounted tiles and clipboard rows re-read their own picture.
	ThumbnailRev() int

	// BeginOwnDrag marks the drag now starting as Rakko's own.
	BeginOwnDrag()
	// EndOwnDrag closes that session when the drop completes.
	EndOwnDrag()
	// DragData is the transfer for dragging these items out.
	DragData(items []store.Item) transfer.Data
	// WeeklyTrayTake counts one tray take in the weekly report.
	WeeklyTrayTake()
	// LeaveTray hides dragged-out items now that they landed.
	LeaveTray(ids []string, now time.Time)
	// HidePanel collapses the notch panel after a drag-out lands.
	HidePanel()

	// Receive stores a plain drop through the app's intake path.
	Receive(transfer.Data) error
	// Quitting is true during app shutdown.
	Quitting() bool
	// Dragging is true while a system drag is in flight.
	Dragging() bool
	// OwnDrag is true while Rakko itself is dragging an item out.
	OwnDrag() bool
	// DragOpenTools reports a drag that began over the open tools page.
	DragOpenTools() bool
	// DragSerial identifies the drag session.
	DragSerial() int64
	// EdgeOpened reports a panel opened by a drag reaching the notch.
	EdgeOpened() bool
	// HomeTakesNoDrop reports the home page on screen, which takes no drop.
	HomeTakesNoDrop() bool
	// PanelDropRect is the panel's drop area on screen.
	PanelDropRect() mygo.Rectangle
	// PanelContentWidth is the page content box's width.
	PanelContentWidth() float32
	// ConversionBusy reports a running conversion job.
	ConversionBusy() bool
	// RunDropTarget runs the conversion pipeline for files; false when it
	// could not start (busy, or its own failure was already reported).
	RunDropTarget(files []string, target Target) bool
	// CopyDroppedText recognizes the pictures' text and puts it on the
	// clipboard.
	CopyDroppedText(files []string)
	// PanelLabel is the panel's label text with its measurement seam.
	PanelLabel(key any, text string, size float32, weight int) ui.Element
	// Otter is one picture of the brand otter, nil without the artwork.
	Otter(OtterPose) *ui.Bitmap
	// NewOverlayWindow creates one transparent, frameless, always-on-top
	// overlay with the app's own window policy.
	NewOverlayWindow(title string, frame mygo.Rectangle, opacity float64, view func()) *mygo.Window
}
