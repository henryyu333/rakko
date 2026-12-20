package tools

// The tool page's contract with the shell. The page owns the grid, the
// gestures, the editing drawer and the cards' drawing; the shell owns the
// panel, the layout file, the tray selection, the file-drop pipeline, the
// desktop pins and every window. The interface is declared here, where it
// is used, so the page never imports the app's main package.
//
// A card another feature puts on the page arrives through CardProvider:
// the provider supplies its title, glyph, size and content, the shell
// assembles the providers at startup, and the page never imports another
// feature package.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/layout"
	"rakko/locales"
)

// PageMetrics are the panel measurements the page lays itself out in. The
// shell owns them; the page reads them, so the two cannot drift.
type PageMetrics struct {
	BandH          float32 // the top band's row
	PanelBodyGap   float32 // the gap under the band
	PageActionH    float32 // a page's action row
	ActionsGap     float32 // the gap under the action row
	PanelPadBottom float32 // the shell's bottom edge
	SheetPadX      float32 // the shell's horizontal padding
	SheetRadius    float32 // the shell's bottom corner
}

// A PageHost is everything the tool page needs from the shell. It embeds
// Host so the page can drive the tool widgets it draws.
type PageHost interface {
	Host

	// PageShellW and PageShellH are the panel's current drawn size.
	PageShellW() float32
	PageShellH() float32
	// PageContentHeight is the content box below a page's action row.
	PageContentHeight() float32
	// PanelFrame is the panel window's frame on screen.
	PanelFrame() mygo.Rectangle
	// HasNativeWindow reports whether the panel window exists yet.
	HasNativeWindow() bool
	// Metrics are the panel measurements the page lays out in.
	Metrics() PageMetrics

	// ToolsLayout is the persisted arrangement, loaded and current.
	ToolsLayout() layout.Layout
	// ToolsLayoutNow is the arrangement for sizing: it never loads or
	// repairs the file.
	ToolsLayoutNow() layout.Layout
	// MutateToolsChanged writes one layout change and reports whether it
	// took.
	MutateToolsChanged(fn func(*layout.Layout) bool) bool
	// MutateToolsInteractive writes one gesture's change off the drop
	// frame.
	MutateToolsInteractive(fn func(*layout.Layout) bool) bool
	// InactiveWidget reports a widget in the file that takes no cell now.
	InactiveWidget(id string) bool
	// IsPinned reports a card pinned to the desktop.
	IsPinned(id string) bool

	// BandEarNeed is the width the band's live chips need on one side.
	BandEarNeed() float32
	// BandEarWidth is one ear's width inside a panel that wide.
	BandEarWidth(panelW float32) float32
	// DisplayID is the display the panel is on.
	DisplayID() int64

	// OpenHomePage opens the home page, the music card's whole-card tap.
	OpenHomePage()

	// IconButton is one 22pt circular icon button for a page's action row.
	IconButton(c *ui.Context, key string, icon *ui.SVG, label string) ui.Element

	// ToolCardBusy reports whether the card's own conversion is running.
	ToolCardBusy(id string) bool
	// DropSnapshot is the files a live drag holds over the panel: their
	// count, their class, and whether the drag is in flight right now.
	DropSnapshot() (count int, class DropClass, live bool)
	// DropOptions narrows a card's drop target to file drags.
	DropOptions() transfer.DropOptions
	// CardTap runs a card's whole-card tap; false means nothing to act on.
	CardTap(id string) bool
	// CardDrop runs a file release on a card.
	CardDrop(id string, data transfer.Data)
	// CardTapFeedback shows the card's 没有可执行项 hint.
	CardTapFeedback()
	// RunSysMonTap is the 系统监控 card's tap for the rectangle it fills.
	RunSysMonTap(span int)

	// Pins is the desktop-card geometry and window contract.
	Pins() Pins
}

// A Pins is the desktop-card side of a drag: the preview window a lifted
// card follows the pointer in, and the pin a release outside the panel
// commits. The shell owns the windows; the page decides when they exist.
type Pins interface {
	// CardWidth is a desktop card's width for the span.
	CardWidth(id string, span int) int
	// CardHeight is a desktop card's height.
	CardHeight() int
	// Area is a display's work area.
	Area(display int64) mygo.Rectangle
	// DisplayAt is the display under the pointer.
	DisplayAt(p mygo.Point) int64
	// ReleaseEdge is the docked edge a release at p means.
	ReleaseEdge(p mygo.Point, area mygo.Rectangle) Edge
	// StripFrame is the collapsed strip's frame on edge.
	StripFrame(edge Edge, area mygo.Rectangle, cy int) mygo.Rectangle
	// PanelDropRect is the panel's drawn drop rectangle.
	PanelDropRect() mygo.Rectangle
	// PointerInPanel reports the pointer over the shell's drawn shape.
	PointerInPanel(p mygo.Point, pad float32) bool
	// NearShellEdge reports the pointer within dist of the shell's edge.
	NearShellEdge(p mygo.Point, dist float32) bool
	// WarmDistance is how far inside the shell the invisible preview
	// follows the pointer before a handoff.
	WarmDistance() float32
	// Hysteresis is how far outside the shell the drawn preview starts.
	Hysteresis() float32

	// NewPreview opens the transient drag window. visible false renders it
	// at zero opacity while the pointer is still inside the shell.
	NewPreview(state PreviewState, visible bool) PreviewItem
	// CommitPreview turns the preview window into the committed pin.
	CommitPreview(it PreviewItem, id string, span int, display int64, edge Edge, frame mygo.Rectangle, expanded bool) bool
	// AddPin pins a card that had no preview window.
	AddPin(id string, span int, display int64, edge Edge, frame mygo.Rectangle) bool
}

// An Edge is a desktop edge a card can dock to; EdgeFree floats.
type Edge int

const (
	EdgeFree Edge = iota
)

// PreviewState is the transient drag window's whole visible state: the
// card it shows, the frame it occupies, and the morph from the panel's
// lifted card to the desktop card.
type PreviewState struct {
	CardID  string
	Span    int
	Rows    int
	CardW   int
	Display int64
	Frame   mygo.Rectangle

	SrcW, SrcH     float32
	GrabDX, GrabDY float32
	MorphFrom      float32
	MorphTo        float32
	MorphAt        time.Time
	LiftK          float32
	ReduceMotion   bool

	PadL, PadT int
	SubX, SubY float32

	Cursor    mygo.Point
	HasCursor bool
	Tilt      float32
	Now       time.Time
}

// A PreviewItem is one shell-owned preview window.
type PreviewItem interface {
	// Sync replaces the item's state; the shell applies the frame when it
	// moved and repaints when the visible pose changed.
	Sync(state PreviewState)
	// MorphAt is the morph value at now.
	MorphAt(now time.Time) float32
	// Frame is the window frame and the drawing padding inside it.
	Frame() (frame mygo.Rectangle, padL, padT int, subX, subY float32)
	// SetOpacity is 0 for the armed window, 1 once it promotes.
	SetOpacity(v float64)
	// Close hides and destroys the window.
	Close()
	// Take hands the window to a committed pin: its preview-only pose ends.
	Take()
	// DropPaddingNow collapses the drawing padding at the end of a morph.
	DropPaddingNow()
}

// A CardProvider supplies the cards another feature puts on the tool page.
// The shell assembles every provider when it builds the page; the page
// keeps the catalogue order from the cards' Order fields.
type CardProvider interface {
	ToolCards() []Card
}

// CardKind separates one-shot actions from widgets with their own state.
type CardKind int

const (
	// CardAction converts or opens something; its tap and drop go to the
	// shell by id.
	CardAction CardKind = iota
	// CardWidget owns live state and draws its own body.
	CardWidget
)

// Card is one tool-page card's definition: the id layout.json stores, the
// title and glyph it draws, its default rectangle, what files it accepts
// and how a widget's body draws. Body is nil for action cards, whose body
// is the shared glyph-and-name form.
type Card struct {
	ID           string
	Order        int // catalogue position; the library lists ascending
	Kind         CardKind
	Span         int
	Rows         int
	VariableSpan bool
	Title        func(locales.Messages) string
	// Label is the accessible name and hover tip when it differs from the
	// title; nil uses Title.
	Label func(c *ui.Context, spec layout.Card) string
	Icon  *ui.SVG
	// Available keeps a card out of the library while its feature is off;
	// nil means always.
	Available func() bool
	// Accepts answers for a dragged file class; nil means the card takes
	// no files.
	Accepts func(class DropClass) bool
	// Body draws a widget card's content. The size and surface are the
	// card's; the card element is already the fill1 shell.
	Body func(c *ui.Context, card ui.Element, span int, surf Surface)
}

// DropClass is what the dragged paths are, as a group. The shell maps its
// richer drop-zone classification onto these four answers.
type DropClass int

const (
	// DropMixed is folders, other files, or a mix.
	DropMixed DropClass = iota
	// DropImages is every path an image.
	DropImages
	// DropPDFs is every path a PDF.
	DropPDFs
	// DropArchives is every path an archive the extractor takes.
	DropArchives
)

// DropCountText is the card's subtitle while files hover it.
func DropCountText(l locales.Messages, count int, class DropClass) string {
	if count == 0 {
		return ""
	}
	switch class {
	case DropImages:
		return l.DropCountImages(count)
	case DropPDFs:
		return l.DropCountPDFs(count)
	case DropArchives:
		return l.DropCountArchives(count)
	}
	return l.DropCountItems(count)
}
