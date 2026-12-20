package shell

// The tool page's shell-side glue: the lazily built page, the panel's page
// adapter, the layout/metrics host methods and the desktop-pin adapter the
// page's drag-out talks to.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	"rakko/internal/geometry"
	"rakko/internal/layout"
)

// toolsPage is the page, built on first use with the shell's card
// providers.
func (a *rakko) toolsPage() *apptools.Page {
	if a.toolsPageF == nil {
		a.toolsPageF = apptools.NewPage(a, a.playerFeature(), a.toolCardProviders()...)
	}
	return a.toolsPageF
}

// toolsPanelPage is the panel's adapter: the page ids and the panelPage
// interface stay in the shell.
type toolsPanelPage struct{ host *rakko }

func (p *toolsPanelPage) feature() *apptools.Page { return p.host.toolsPage() }

func (p *toolsPanelPage) id() pageID    { return pageTools }
func (p *toolsPanelPage) label() string { return p.feature().Title() }
func (p *toolsPanelPage) enabled() bool { return true }
func (p *toolsPanelPage) icon(c *ui.Context, active bool) ui.Element {
	return p.feature().Icon(c, active)
}
func (p *toolsPanelPage) title() string                      { return p.feature().Title() }
func (p *toolsPanelPage) actions(c *ui.Context) []ui.Element { return p.feature().Actions(c) }
func (p *toolsPanelPage) width() float32                     { return p.feature().Width() }
func (p *toolsPanelPage) height() float32                    { return p.feature().Height() }
func (p *toolsPanelPage) maxSize() (float32, float32)        { return p.feature().MaxSize() }
func (p *toolsPanelPage) maxSizeWithin(limit float32) (float32, float32) {
	return p.feature().MaxSizeWithin(limit)
}
func (p *toolsPanelPage) body(c *ui.Context, over, live bool) ui.Element {
	return p.feature().Body(c, over, live)
}
func (p *toolsPanelPage) overlay(c *ui.Context, live bool) { p.feature().Overlay(c, live) }

// The page host.

// PageShellW is the panel's drawn width for the current page.
func (a *rakko) PageShellW() float32 { return a.pageShellW() }

// PageShellH is the panel's drawn height for the current page.
func (a *rakko) PageShellH() float32 { return a.pageShellH() }

// PageContentHeight is a page's content box below the action row.
func (a *rakko) PageContentHeight() float32 { return pageContentHeight(a.currentPage()) }

// HasNativeWindow reports whether the panel window exists yet.
func (a *rakko) HasNativeWindow() bool { return a.winH != 0 }

// toolPageMetrics are the panel measurements the tool page lays itself
// out in.
var toolPageMetrics = apptools.PageMetrics{
	BandH:          bandH,
	PanelBodyGap:   bodyGap,
	PageActionH:    pageActionH,
	ActionsGap:     actionsGap,
	PanelPadBottom: padBottom,
	SheetPadX:      sheetPadX,
	SheetRadius:    sheetRadius,
}

// Metrics are the panel measurements the tool page lays itself out in.
func (a *rakko) Metrics() apptools.PageMetrics { return toolPageMetrics }

// ToolsLayout is the persisted arrangement, loaded.
func (a *rakko) ToolsLayout() layout.Layout { return a.toolsLayout() }

// ToolsLayoutNow is the arrangement for sizing, never loading the file.
func (a *rakko) ToolsLayoutNow() layout.Layout { return a.toolsLayoutNow() }

// MutateToolsChanged writes one layout change; false when nothing changed
// or the write failed.
func (a *rakko) MutateToolsChanged(fn func(*layout.Layout) bool) bool {
	return a.mutateToolsChanged(fn)
}

// MutateToolsInteractive writes one gesture's change off the drop frame.
func (a *rakko) MutateToolsInteractive(fn func(*layout.Layout) bool) bool {
	return a.mutateToolsInteractive(fn)
}

// InactiveWidget reports a layout id that takes no cell now.
func (a *rakko) InactiveWidget(id string) bool { return a.inactiveWidget(id) }

// IsPinned reports a card pinned to the desktop.
func (a *rakko) IsPinned(id string) bool {
	for _, it := range a.pins {
		if it.cardID == id {
			return true
		}
	}
	return false
}

// BandEarNeed is the width the band's live chips need on one side.
func (a *rakko) BandEarNeed() float32 { return a.bandEarNeed() }

// BandEarWidth is one ear's width inside a panel that wide.
func (a *rakko) BandEarWidth(panelW float32) float32 { return a.bandEarW(panelW) }

// DisplayID is the display the panel is on.
func (a *rakko) DisplayID() int64 { return a.dispID }

// DropSnapshot is the live file drag's count, class and flight state.
func (a *rakko) DropSnapshot() (count int, class apptools.DropClass, live bool) {
	n := len(a.trayFeature().DropFiles())
	switch a.trayFeature().DropClass() {
	case apptray.ClassImages:
		class = apptools.DropImages
	case apptray.ClassPDFs:
		class = apptools.DropPDFs
	case apptray.ClassArchives:
		class = apptools.DropArchives
	default:
		class = apptools.DropMixed
	}
	return n, class, a.dragging && !a.ownDrag && n > 0
}

// DropOptions narrows a card's drop target to file drags.
func (a *rakko) DropOptions() transfer.DropOptions { return apptray.FileDropOptions }

// CardTapFeedback shows the card's 没有可执行项 hint.
func (a *rakko) CardTapFeedback() { a.toolCardTapFeedback() }

// RunSysMonTap is the 系统监控 card's tap for the rectangle it fills.
func (a *rakko) RunSysMonTap(span int) { a.runSysMonTap(span) }

// OpenHomePage opens the home page, the music card's whole-card tap.
func (a *rakko) OpenHomePage() { a.openHomePage() }

// ToolCardBusy reports whether the card's own conversion is running.
func (a *rakko) ToolCardBusy(id string) bool { return a.toolCardBusy(id) }

// Pins is the desktop-card geometry and window contract.
func (a *rakko) Pins() apptools.Pins { return shellPins{host: a} }

// shellPins adapts the desktop pins to the page's drag-out contract.
type shellPins struct{ host *rakko }

func (p shellPins) CardWidth(id string, span int) int { return pinCardWidth(id, span) }
func (p shellPins) CardHeight() int                   { return pinCardH }
func (p shellPins) Area(display int64) mygo.Rectangle {
	return pinArea(display, p.host.pinDisplays())
}
func (p shellPins) DisplayAt(cursor mygo.Point) int64 {
	return displayIDAt(cursor, 0, p.host.pinDisplays())
}
func (p shellPins) ReleaseEdge(cursor mygo.Point, area mygo.Rectangle) apptools.Edge {
	return apptools.Edge(pinReleaseEdge(cursor, area))
}
func (p shellPins) StripFrame(edge apptools.Edge, area mygo.Rectangle, cy int) mygo.Rectangle {
	return pinStripFrame(pinEdge(edge), area, cy)
}
func (p shellPins) PanelDropRect() mygo.Rectangle { return p.host.panelDropRect() }
func (p shellPins) PointerInPanel(cursor mygo.Point, pad float32) bool {
	return p.host.pointerInPanelForDrag(cursor, pad)
}
func (p shellPins) NearShellEdge(cursor mygo.Point, dist float32) bool {
	return p.host.nearShellEdge(cursor, dist)
}
func (p shellPins) WarmDistance() float32 { return dragPreviewWarmDist }
func (p shellPins) Hysteresis() float32   { return dragPreviewOutHysteresis }

func (p shellPins) NewPreview(state apptools.PreviewState, visible bool) apptools.PreviewItem {
	it := &pinItem{
		owner: p.host, cardID: state.CardID, span: state.Span, rowsSpan: state.Rows,
		cardW: state.CardW, display: state.Display, edge: pinFree, expanded: true,
		preview: true, tilt: state.Tilt, frame: state.Frame,
		srcW: state.SrcW, srcH: state.SrcH, grabDX: state.GrabDX, grabDY: state.GrabDY,
		morphFrom: state.MorphFrom, morphTo: state.MorphTo, morphAt: state.MorphAt,
		liftK: state.LiftK, reduceMotion: state.ReduceMotion,
		padL: state.PadL, padT: state.PadT, subX: state.SubX, subY: state.SubY,
		cursor: state.Cursor, hasCursor: state.HasCursor,
	}
	if visible {
		p.host.seam().PinOpenPreview(it)
	} else {
		p.host.seam().PinOpenPreviewInvisible(it)
	}
	return shellPreview{it: it}
}

func (p shellPins) CommitPreview(item apptools.PreviewItem, id string, span int, display int64, edge apptools.Edge, frame mygo.Rectangle, expanded bool) bool {
	it := item.(shellPreview).it
	it.display, it.edge, it.expanded, it.frame = display, pinEdge(edge), expanded, frame
	return p.host.commitPin(it)
}

func (p shellPins) AddPin(id string, span int, display int64, edge apptools.Edge, frame mygo.Rectangle) bool {
	return p.host.addPin(id, span, display, pinEdge(edge), false, frame) != nil
}

// shellPreview is one preview window as the page sees it.
type shellPreview struct{ it *pinItem }

func (v shellPreview) Sync(state apptools.PreviewState) {
	it := v.it
	prevFrame, prevTilt := it.frame, it.tilt
	prevSubX, prevSubY := it.subX, it.subY
	it.display, it.frame, it.tilt = state.Display, state.Frame, state.Tilt
	it.cardW, it.span = state.CardW, state.Span
	it.rowsSpan = state.Rows
	it.srcW, it.srcH = state.SrcW, state.SrcH
	it.grabDX, it.grabDY = state.GrabDX, state.GrabDY
	it.morphFrom, it.morphTo, it.morphAt = state.MorphFrom, state.MorphTo, state.MorphAt
	it.liftK, it.reduceMotion = state.LiftK, state.ReduceMotion
	it.padL, it.padT, it.subX, it.subY = state.PadL, state.PadT, state.SubX, state.SubY
	it.cursor, it.hasCursor = state.Cursor, state.HasCursor
	if it.frame != prevFrame {
		it.applyFrame()
	}
	if it.tilt != prevTilt || it.subX != prevSubX || it.subY != prevSubY || it.morphActive(state.Now) {
		it.invalidate()
	}
}

func (v shellPreview) MorphAt(now time.Time) float32 { return v.it.morphVal(now) }
func (v shellPreview) Frame() (mygo.Rectangle, int, int, float32, float32) {
	it := v.it
	return it.frame, it.padL, it.padT, it.subX, it.subY
}
func (v shellPreview) SetOpacity(opacity float64) {
	if v.it.win != nil {
		v.it.win.SetOpacity(opacity)
	}
}
func (v shellPreview) Close() {
	if v.it.win != nil {
		v.it.win.Hide()
		v.it.win.Destroy()
		v.it.win = nil
	}
}
func (v shellPreview) Take() {
	v.it.preview, v.it.tilt = false, 0
	v.it.padL, v.it.padT, v.it.subX, v.it.subY = 0, 0, 0, 0
}
func (v shellPreview) DropPaddingNow() { v.it.dropPreviewPaddingNow() }

// toolCardTapFeedback is shared by tools-page and desktop-card taps.
func (a *rakko) toolCardTapFeedback() {
	if a.fileops != nil && a.fileops.Busy() {
		a.toastStatus(a.appLoc().OneJobAtATime(), time.Now().Add(2*time.Second), statusInfo)
		return
	}
	a.toastStatus(a.appLoc().DropFilesHere(), time.Now().Add(2*time.Second), statusInfo)
}

// The pin preview's morph and padding helpers: the pose math lives in the
// page so the handoff frame matches; the window fields live here.

func (it *pinItem) morphVal(now time.Time) float32 {
	if it.srcW <= 0 {
		return 1
	}
	return apptools.DragMorphValue(it.morphFrom, it.morphTo, it.morphAt, now, it.reduceMotion)
}

func (it *pinItem) morphActive(now time.Time) bool {
	if it.srcW <= 0 {
		return false
	}
	return apptools.DragMorphActive(it.morphFrom, it.morphTo, it.morphAt, now, it.reduceMotion)
}

func (it *pinItem) dropPreviewPaddingNow() {
	if it.padL == 0 && it.padT == 0 {
		return
	}
	area := pinArea(it.display, it.owner.pinDisplays())
	var cardRect mygo.Rectangle
	if it.hasCursor && it.srcW > 0 {
		cardRect = apptools.PinFrameUnder(it.cursor, it.grabDX, it.grabDY, it.srcW, it.srcH, it.cardW)
	} else {
		cardRect = mygo.Rectangle{
			X:      it.frame.X + it.padL,
			Y:      it.frame.Y + it.padT,
			Width:  it.cardW,
			Height: pinCardH,
		}
	}
	it.padL, it.padT, it.subX, it.subY = 0, 0, 0, 0
	it.frame = geometry.Clamp(cardRect, area)
	it.applyFrame()
	it.invalidate()
}
