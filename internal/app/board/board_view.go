package board

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/textfit"
	"rakko/internal/theme"
	"rakko/locales"
)

// boardPasteTextMax caps a pasted text shape: a whole book would make every
// layout pass measure megabytes and freeze the canvas.
const boardPasteTextMax = 20_000

func boardColor(c editor.Color) s.Color {
	return s.RGBA(c.R, c.G, c.B, float32(c.A))
}

// ensureViewSignals creates the signals the board view binds to. NewWithSeams
// calls it before any view exists so methods driven by tests work too.
func (b *Feature) ensureViewSignals() {
	if b.uiRev == nil {
		b.uiRev = ui.NewSignal(0)
	}
	if b.menuTitle == nil {
		b.menuTitle = ui.NewSignal(false)
		b.menuPage = ui.NewSignal(false)
		b.menuZoom = ui.NewSignal(false)
		b.menuMore = ui.NewSignal(false)
		b.menuShape = ui.NewSignal(false)
		b.menuTool = ui.NewSignal(false)
		b.menuPropGeo = ui.NewSignal(false)
		b.menuHeadFrom = ui.NewSignal(false)
		b.menuHeadTo = ui.NewSignal(false)
	}
	if b.propScroll == nil {
		b.propScroll = ui.NewScrollState()
	}
}

// live turns a style computed from the feature's current fields into a style
// binding: every invalidate updates it without remounting the element.
func (b *Feature) live(fn func() s.Attr) s.Attr {
	return s.Dynamic(func() s.Attr {
		_ = b.uiRev.Get()
		return fn()
	})
}

// liveShow shows then while cond holds, following invalidations.
func (b *Feature) liveShow(cond func() bool, then func(), otherwise ...func()) {
	ui.Show(func() bool {
		_ = b.uiRev.Get()
		return cond()
	}, then, otherwise...)
}

func (b *Feature) bumpUI() {
	b.ensureViewSignals()
	b.uiRev.Set(b.uiRev.Peek() + 1)
}

func (b *Feature) recalcStageRect() {
	if b.viewW <= 0 || b.viewH <= 0 {
		return
	}
	var barH float32
	if !b.focusMode {
		barH = max(boardBarH, b.titleBar.Height)
	}
	b.stageRect = ui.Rect{X: 0, Y: 0, W: b.viewW, H: max(0, b.viewH-barH)}
}

func (b *Feature) setMenu(plain *bool, sig *ui.Signal[bool], on bool) {
	b.ensureViewSignals()
	*plain = on
	sig.Set(on)
}

func (b *Feature) toggleMenu(plain *bool, sig *ui.Signal[bool]) {
	b.setMenu(plain, sig, !*plain)
}

func (b *Feature) closeAllMenus() {
	b.ensureViewSignals()
	b.titleMenu, b.pageMenu, b.zoomMenu, b.moreMenu = false, false, false, false
	b.shapeMenu, b.toolMenu, b.propGeoMenu = false, false, false
	b.propHeadStartMenu, b.propHeadEndMenu = false, false
	b.menuTitle.Set(false)
	b.menuPage.Set(false)
	b.menuZoom.Set(false)
	b.menuMore.Set(false)
	b.menuShape.Set(false)
	b.menuTool.Set(false)
	b.menuPropGeo.Set(false)
	b.menuHeadFrom.Set(false)
	b.menuHeadTo.Set(false)
}

func (b *Feature) boardView() {
	c := ui.Current()
	if b == nil || b.ed == nil {
		return
	}
	b.ensureViewSignals()

	// Follow the window's content size and title-bar room. The initial run
	// seeds stageRect before the view builds; later runs restyle the chrome.
	sizeRead := c.Size()
	barRead := c.TitleBar()
	metricsStarted := false
	ui.Watch(func() boardWindowMetrics {
		return boardWindowMetrics{Size: sizeRead.Get(), Bar: barRead.Get()}
	}, func(m, _ boardWindowMetrics) {
		b.viewW, b.viewH, b.titleBar = m.Size.Width, m.Size.Height, m.Bar
		b.recalcStageRect()
		if metricsStarted {
			b.bumpUI()
		} else {
			metricsStarted = true
		}
	})

	// Mirror popover signals back into the plain open flags the rest of the
	// feature reads, and return focus to the canvas when the last menu closes.
	menuStarted := false
	ui.Watch(func() [9]bool {
		return [9]bool{
			b.menuTitle.Get(), b.menuPage.Get(), b.menuZoom.Get(), b.menuMore.Get(),
			b.menuShape.Get(), b.menuTool.Get(), b.menuPropGeo.Get(), b.menuHeadFrom.Get(), b.menuHeadTo.Get(),
		}
	}, func(v, _ [9]bool) {
		if !menuStarted {
			menuStarted = true
			return
		}
		wasOpen := b.anyMenuOpen()
		b.titleMenu, b.pageMenu, b.zoomMenu, b.moreMenu = v[0], v[1], v[2], v[3]
		b.shapeMenu, b.toolMenu, b.propGeoMenu = v[4], v[5], v[6]
		b.propHeadStartMenu, b.propHeadEndMenu = v[7], v[8]
		if wasOpen && !b.anyMenuOpen() {
			b.canvasFocus = false
		}
		b.bumpUI()
	})

	// Board dark mode drives the mygo theme for native widgets and menus;
	// the board's own palette is read live by the style bindings below.
	ui.Watch(func() bool {
		_ = b.uiRev.Get()
		return b.ed != nil && b.ed.DarkMode()
	}, func(dark, _ bool) {
		if dark {
			c.SetTheme(ui.DarkTheme())
		} else {
			c.SetTheme(ui.LightTheme())
		}
	})
	c.SetMenuPresentation(ui.PopoverMenus)
	ui.Shortcut(ui.Cmd, ui.KeyPeriod, b.toggleFocusMode)
	ui.Shortcut(ui.Ctrl, ui.KeyPeriod, b.toggleFocusMode)

	l := l10n.Loc()
	shell := ui.Box().Key("board-root").Style(s.Width(s.Fill), s.Height(s.Fill), b.live(func() s.Attr {
		return s.Background(boardColor(b.ed.Palette().Background))
	}))
	shell.Children(func() {
		ui.Column().Key("board-column").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			b.liveShow(func() bool { return !b.focusMode }, func() {
				b.boardBar(l)
			})
			b.boardStage(l)
		})
		b.liveShow(func() bool { return b.confirmDelete }, func() {
			b.boardDeleteModal(l)
		})
		b.liveShow(func() bool { return b.confirmPageDelete }, func() {
			b.boardPageDeleteModal(l)
		})
	})
	ui.Effect(func() {
		_ = b.uiRev.Get()
		shell.Repaint()
	})
}

type boardWindowMetrics struct {
	Size ui.Size
	Bar  ui.TitleBar
}

func (b *Feature) boardRenameInput(l locales.Messages) {
	draft := ui.NewSignal(b.renameDraft)
	in := ui.TextInputBase(draft)
	in.OnChange(func() {
		b.renameDraft = draft.Peek()
	})
	in.OnTextKey(func(k ui.TextKey) bool {
		switch k.Key {
		case ui.KeyEnter:
			b.renameDraft = k.Text()
			b.commitRename()
			return true
		case ui.KeyEscape:
			b.cancelRename()
			return true
		}
		return false
	})
	in.Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		return s.Of(
			s.Width(180), s.Height(22), s.Padding(2, 6, 2, 6), s.Radius(6),
			s.Background(boardColor(p.BarActive)), s.FontSize(11.5), s.TextColor(boardColor(p.Ink)), s.CaretColor(boardColor(p.Accent)),
		)
	}))
	in.Key("board-rename").AutoFocus().Label(l.BoardRename())
}

func (b *Feature) boardBar(l locales.Messages) {
	c := ui.Current()
	barRead := c.TitleBar()
	ui.Row().Key("board-bar").DragWindow().Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		bar := barRead.Get()
		return s.Of(
			s.Height(max(boardBarH, bar.Height)), s.NoShrink(true), s.Width(s.Fill),
			s.Background(boardColor(p.TopBar)), s.Align(s.Center),
			s.Padding(0, bar.Right+8, 0, bar.Left+10), s.Gap(4),
		)
	})).Children(func() {
		b.liveShow(func() bool { return b.renaming }, func() {
			b.boardRenameInput(l)
		}, func() {
			b.boardSwitcherButton(l)
		})
		b.boardPageSwitcherButton(l)
		ui.Box().Style(s.Grow(1), s.Height(s.Fill)).DragWindow()
		b.liveShow(func() bool { return b.ed != nil && b.ed.ItemCount() > 0 }, func() {
			dragBtn := b.boardBarButton("board-drag-png", boardExportSymbol, l.BoardDragPNG(), func() bool { return false }, func() {
				b.exportPNGFile(b.ed.Selection())
			})
			dragBtn.DragDataFrom(func() transfer.Data {
				_, td, err := b.writeDragPNGTemp(b.ed.Selection(), "")
				if err != nil {
					return transfer.Data{}
				}
				return td
			}, transfer.DragOptions{Operations: transfer.Copy})
		}, func() {
			b.boardBarButton("board-drag-png", boardExportSymbol, l.BoardDragPNG(), func() bool { return false }, func() {
				b.exportPNGFile(b.ed.Selection())
			})
		})
		b.boardBarButton("board-reveal", icons.Reveal, l10n.OSText(l.BoardReveal(), l.BoardRevealWin()), func() bool { return false }, func() {
			if b.win != nil {
				b.frame = b.win.Bounds()
			}
			b.seams.Reveal(b.store.Path())
		})
		b.boardBarButton("board-top", icons.Pin, l.BoardKeepOnTop(), func() bool { return b.top }, func() {
			b.setTop(!b.top)
		})
	})
}

func (b *Feature) boardSwitcherButton(l locales.Messages) {
	title := func() string {
		return b.currentTitle(l)
	}
	btn := ui.Row().Key("board-title-btn").Label(func() string {
		_ = b.uiRev.Get()
		return title()
	}).Tooltip(func() string {
		_ = b.uiRev.Get()
		return title()
	})
	btn.Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		bg := s.Transparent
		if b.menuTitle.Peek() {
			bg = boardColor(p.BarHover)
		}
		return s.Of(
			s.Height(22), s.Padding(0, 7, 0, 7), s.Radius(6), s.Align(s.Center), s.Gap(4),
			s.Background(bg), s.Hover(s.Background(boardColor(p.BarHover))),
		)
	}))
	btn.Children(func() {
		ui.Text(func() string {
			_ = b.uiRev.Get()
			return title()
		}).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(600), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink2))
		}))
		ui.Icon(boardChevronSymbol).Style(s.Width(10), s.Height(10), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink2))
		}))
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		b.refreshBoards()
		curID := ""
		if b.store != nil {
			curID = b.store.ID()
		}
		for _, info := range b.boards {
			info := info
			it := m.Item(info.Name).Checked(info.ID == curID).Trailing(boardCountText(l, info.ItemCount))
			it.OnClick(func() {
				if err := b.selectBoard(info.ID); err != nil {
					b.host.Report(err)
				}
			})
		}
		m.Separator()
		m.Item(l.BoardNew()).Shortcut(ui.Cmd, ui.KeyN).OnClick(func() {
			if err := b.newBoardDoc(); err != nil {
				b.host.Report(err)
			}
		})
		m.Item(l.BoardRename()).Disabled(b.locked).OnClick(func() {
			b.startRename()
		})
		m.Item(l.BoardDelete(title())).Disabled(len(b.boards) < 2).OnClick(func() {
			b.confirmDelete = true
			b.invalidate()
		})
	}, b.boardPopoverMenuOpts(ui.SideBottom, s.Start, b.menuTitle, 4))
}

func (b *Feature) boardBarButton(key string, icon *ui.SVG, label string, on func() bool, act func()) ui.Element {
	btn := ui.Row().Key(key).Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		bg := s.Transparent
		hover := boardColor(p.BarHover)
		if on() {
			bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
		}
		return s.Of(
			s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.Hover(s.Background(hover)),
		)
	})).Label(label).Tooltip(label)
	btn.OnClick(func() {
		if act != nil {
			act()
		}
	})
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
			_ = b.uiRev.Get()
			p := b.ed.Palette()
			if on() {
				return boardColor(p.Accent)
			}
			return boardColor(p.Ink2)
		}))
	})
	return btn
}

func (b *Feature) boardStage(l locales.Messages) {
	b.liveShow(func() bool { return b.locked }, func() {
		ui.Column().Key("board-locked").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 24, 24, 24)).
			Children(func() {
				lines := textfit.PanelLines(l.BoardUnreadable(), 12, 0)
				lines.Style(s.TextAlign(s.Center), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Ink3))
				}))
			})
	}, func() {
		b.boardStageContent(l)
	})
}

func (b *Feature) canvasCursorShape() s.CursorShape {
	switch b.ed.CursorNow() {
	case editor.CursorGrabbing:
		return s.CursorGrabbing
	case editor.CursorGrab:
		return s.CursorGrab
	case editor.CursorCross:
		return s.CursorCrosshair
	case editor.CursorText:
		return s.CursorText
	case editor.CursorMove, editor.CursorRotate:
		return s.CursorMove
	case editor.CursorPointer:
		return s.CursorPointer
	case editor.CursorEW:
		return s.CursorResizeEW
	case editor.CursorNS:
		return s.CursorResizeNS
	case editor.CursorNESW:
		return s.CursorResizeNESW
	case editor.CursorNWSE:
		return s.CursorResizeNWSE
	default:
		return s.CursorDefault
	}
}

func (b *Feature) boardStageContent(l locales.Messages) {
	stage := ui.Box().Key("board-stage").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip))
	stage.Children(func() {
		canvas := ui.Box().Key("board-canvas").Style(
			s.Width(s.Fill), s.Height(s.Fill),
			b.live(func() s.Attr { return s.Cursor(b.canvasCursorShape()) }),
		).Focusable().FocusRing(false).Label(func() string {
			_ = b.uiRev.Get()
			return b.currentTitle(l)
		})
		canvas.OnFileDrop(func(files []string) {
			if b.locked || len(files) == 0 {
				return
			}
			at := b.ed.ToPage(geo.V(b.ed.VW/2, b.ed.VH/2))
			for i, path := range files {
				offset := float64(i * 24)
				b.insertImageFile(path, geo.V(at.X+offset, at.Y+offset))
			}
		})
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			b.stageRect = r
			now := b.seconds(time.Now())
			if b.ed.InGesture() && b.ed.Tool == editor.ToolDraw {
				b.ed.CheckDwell(now)
				p.RepaintNext()
			}
			if len(b.ed.Trails) > 0 && b.ed.AgeTrails(now) {
				p.RepaintNext()
			}
			b.paintStage(p, r)
		})
		canvas.OnPointer(b.handleBoardPointer)
		canvas.OnPointerMove(b.handleBoardHover)
		canvas.OnScroll(func(ev ui.ScrollEvent) bool { return b.handleBoardScroll(ev) })
		canvas.OnPinch(func(ev ui.Pinch) { b.handleBoardPinch(ev) })
		canvas.OnKey(func(ev ui.KeyEvent) bool { return b.handleBoardKey(ev) })
		canvas.OnKeyUp(func(ev ui.KeyEvent) bool { return b.handleBoardKeyUp(ev) })
		canvas.ContextMenu(func(m *ui.Menu) {
			b.buildContextMenu(l, m)
		})
		ui.Effect(func() {
			_ = b.uiRev.Get()
			canvas.Repaint()
			if !b.canvasFocus && !b.renaming && !b.renamingPage && !b.confirmDelete && !b.confirmPageDelete && b.ed != nil && b.ed.Editing == "" && !b.anyMenuOpen() {
				canvas.Focus()
				b.canvasFocus = true
			}
		})

		b.boardTextEditor()

		b.liveShow(func() bool {
			return b.ed.ItemCount() == 0 && !b.focusMode
		}, func() {
			ui.Column().Key("board-hint").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
				ui.Text(l10n.OSText(l.BoardHint(), l.BoardHintWin())).Style(s.FontSize(13), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Ink3))
				}))
			})
		})

		b.liveShow(func() bool { return b.focusMode }, func() {
			b.boardFocusExitPill(l)
		}, func() {
			b.boardNavBar(l)
			b.boardMinimap(l)
			b.boardBackPill(l)
			b.boardSubBar(l)
			b.boardToolbar(l)
			b.boardPropPanel(l)
			b.boardRadialPalette(l)
		})
	})
}

type boardEditLayout struct {
	ok                       bool
	left, top, w, h, fs, deg float32
	font, align              string
	bold, italic, underline  bool
	col                      editor.Color
}

func (b *Feature) boardEditLayout() boardEditLayout {
	box, size, font, align, bold, italic, underline, col, ok := b.ed.EditBox()
	out := boardEditLayout{font: font, align: align, bold: bold, italic: italic, underline: underline, col: col}
	if !ok || size <= 0 {
		return out
	}
	cam := b.ed.Cam()
	m := b.ed.PageMat(b.ed.Editing)
	sh := b.ed.Doc.Shapes[b.ed.Editing]
	if sh != nil && sh.Type == doc.TypeText && sh.AutoSize {
		switch align {
		case "center", "middle":
			box.X -= size / 2
		case "right", "end":
			box.X -= size
		}
		box.W += size
	}
	box.H += 4 / cam.Z
	center := b.ed.ToScreen(m.Apply(box.Center()))
	sw, shPx := max(box.W*cam.Z, 40), max(box.H*cam.Z, size*cam.Z*1.4)
	out.ok = true
	out.left = float32(center.X - sw/2)
	out.top = float32(center.Y - shPx/2)
	out.w = float32(sw)
	out.h = float32(shPx)
	out.fs = float32(size * cam.Z)
	out.deg = float32(m.Rotation() * 180 / math.Pi)
	return out
}

func (b *Feature) boardTextEditor() {
	ui.DynamicOn(func() doc.ID {
		_ = b.uiRev.Get()
		if b.ed == nil {
			return ""
		}
		return b.ed.Editing
	}, func(id doc.ID) {
		if id == "" || b.ed == nil {
			return
		}
		draft := ui.NewSignal(b.ed.EditText)
		in := ui.TextAreaBase(draft)
		n := utf8.RuneCountInString(b.ed.EditText)
		in.SetTextSelection(n, n)
		in.OnChange(func() {
			b.ed.EditText = draft.Peek()
			b.ed.EditChanged()
			b.invalidate()
		})
		in.OnTextKey(func(k ui.TextKey) bool {
			sh := b.ed.Doc.Shapes[id]
			isFrame := sh != nil && sh.Type == doc.TypeFrame
			if k.Key == ui.KeyEscape || (k.Key == ui.KeyEnter && (isFrame || k.Mods&(ui.Cmd|ui.Ctrl) != 0)) {
				b.ed.EditText = k.Text()
				b.ed.EditChanged()
				b.ed.StopEditing()
				b.canvasFocus = false
				b.invalidate()
				return true
			}
			return false
		})
		in.Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			q := b.boardEditLayout()
			weight := 400
			if q.bold {
				weight = 700
			}
			align := s.Start
			switch q.align {
			case "center", "middle":
				align = s.Center
			case "right", "end":
				align = s.End
			}
			fs := q.fs
			if !q.ok {
				fs = 12
			}
			return s.Of(
				s.Position(s.Absolute), s.Left(q.left), s.Top(q.top), s.Width(q.w), s.Height(q.h),
				s.Font(boardFontFamily(q.font)), s.FontSize(fs), s.LineHeight(1.3),
				s.TextColor(boardColor(q.col)), s.Background(s.Transparent), s.Padding(0),
				s.BorderWidth(1), s.BorderColor(boardColor(p.Accent.Alpha(0.55))), s.Radius(3),
				s.FontWeight(s.Weight(weight)), s.Italic(q.italic), s.TextAlign(align), s.Rotate(q.deg), s.CaretColor(boardColor(p.Accent)),
			)
		}))
		in.Key("board-edit-" + string(id)).AutoFocus().Label("Text")
	})
}

type boardChromeLayout struct {
	compact  bool
	stacked  bool
	alignEnd bool
	fullTern bool

	barH    float32
	barPad  float32
	barGap  float32
	barRad  float32
	toolBtn float32
	toolIco float32

	navLeft float32
	navH    float32
	navPad  float32
	navGap  float32
	navRad  float32
	navBtn  float32
	sepH    float32
	sepMar  float32
	zoomH   float32
	zoomMin float32
	zoomFs  float32
}

// boardChromeLayout picks the Tern spec dimensions (48/34 toolbar, 40/28 nav)
// only when the centered full toolbar clears the nav without overlapping,
// preserving the centered compact 1040 layout and falling back further below.
func (b *Feature) boardChromeLayout() boardChromeLayout {
	w := b.stageRect.W
	full := boardChromeLayout{
		fullTern: true,
		barH:     48, barPad: 8, barGap: 2, barRad: 14, toolBtn: 34, toolIco: 16,
		navLeft: 16, navH: 40, navPad: 6, navGap: 2, navRad: 12, navBtn: 28,
		sepH: 20, sepMar: 3, zoomH: 28, zoomMin: 46, zoomFs: 11.5,
	}
	slim := boardChromeLayout{
		barH: 44, barPad: 5, barGap: 1, barRad: 13, toolBtn: 30, toolIco: 17,
		navLeft: 12, navH: 38, navPad: 5, navGap: 1, navRad: 11, navBtn: 25,
		sepH: 18, sepMar: 2, zoomH: 26, zoomMin: 38, zoomFs: 11,
	}
	switch {
	case w <= 0 || w >= 1220:
		return full
	case w >= 1030:
		return slim
	case w >= 800:
		slim.alignEnd = true
		return slim
	case w >= 640:
		slim.compact = true
		slim.alignEnd = true
		slim.toolBtn = 26
		slim.toolIco = 15
		return slim
	default:
		slim.compact = true
		slim.stacked = true
		slim.toolBtn = 26
		slim.toolIco = 15
		return slim
	}
}

func (b *Feature) boardToolbarHeight() float32 {
	return b.boardChromeLayout().barH
}

// boardChrome decides how the bottom chrome shares the stage width: the
// toolbar is compact when the full one and the nav cannot sit side by side,
// stacked above the nav when even the compact one cannot, and centred only
// when a full toolbar has room on both sides of the nav.
func (b *Feature) boardChrome() (compact, stacked, alignEnd bool) {
	m := b.boardChromeLayout()
	return m.compact, m.stacked, m.alignEnd
}

// boardToolbarBottom is the toolbar's bottom inset, raised when it is stacked.
func (b *Feature) boardToolbarBottom() float32 {
	m := b.boardChromeLayout()
	if m.stacked {
		// Leave >= 8px clear above the 38px nav capsule anchored at bottom=16 (top=54).
		return 16 + m.navH + 10
	}
	return 16
}

func (b *Feature) boardPopoverMenuOpts(side ui.Side, align s.Alignment, open *ui.Signal[bool], gap float32) ui.PopoverMenuButtonOptions {
	light, dark := editor.LightPalette, editor.DarkPalette
	panel := s.Of(
		s.Background(s.LightDark(boardColor(light.Bar), boardColor(dark.Bar))),
		s.Radius(10), s.BorderWidth(0.5),
		s.BorderColor(s.LightDark(boardColor(light.Edge), boardColor(dark.Edge))),
		s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: s.RGBA(0, 0, 0, 0.38)}),
	)
	return ui.PopoverMenuButtonOptions{
		Placement: ui.Placement{Side: side, Align: align, Offset: gap},
		Open:      open,
		Panel:     panel,
		Item:      s.Radius(6),
	}
}

func (b *Feature) boardDeleteModal(l locales.Messages) {
	title := b.currentTitle(l)
	b.boardConfirmModal(l, "board-del",
		l10n.OSText(l.BoardDeleteConfirm(title), l.BoardDeleteConfirmWin(title)),
		l10n.OSText(l.BoardMoveToTrash(), l.BoardMoveToTrashWin()),
		func() {
			if err := b.trashCurrent(); err != nil {
				b.host.Report(err)
			}
		},
		func() {
			b.confirmDelete = false
			b.invalidate()
		})
}

func (b *Feature) boardPageDeleteModal(l locales.Messages) {
	name := ""
	if b.ed != nil {
		if pg := b.ed.ActivePageInfo(); pg != nil {
			name = b.pageTitle(l, pg)
		}
	}
	b.boardConfirmModal(l, "board-page-del",
		l.BoardPageDeleteConfirm(name), l.BoardDeleteAction(),
		func() {
			if err := b.ed.DeletePage(b.ed.Page); err != nil {
				b.host.Report(err)
			}
			b.confirmPageDelete = false
			b.invalidate()
		},
		func() {
			b.confirmPageDelete = false
			b.invalidate()
		})
}

func (b *Feature) boardConfirmModal(l locales.Messages, key, body, okLabel string, ok, cancel func()) {
	backdrop := ui.Box().Key(key+"-modal").Modal().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGBA(0, 0, 0, 0.45)), s.Align(s.Center), s.Justify(s.Center))
	backdrop.Children(func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			if cancel != nil {
				cancel()
			}
		})
		card := ui.Column().Key(key + "-card").Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			return s.Of(
				s.Width(320), s.Padding(16, 16, 14, 16), s.Gap(14), s.Radius(12), s.Overflow(s.Clip),
				s.Background(boardColor(p.Bar)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 16, Blur: 40, Spread: 0, Color: s.RGBA(0, 0, 0, 0.45)}),
			)
		}))
		card.Children(func() {
			ui.Text(body).Style(s.FontSize(13), s.LineHeight(1.45), b.live(func() s.Attr {
				return s.TextColor(boardColor(b.ed.Palette().Ink))
			}))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				btn := ui.Row().Key(key + "-cancel").Style(
					b.live(func() s.Attr {
						p := b.ed.Palette()
						return s.Of(
							s.Height(28), s.Padding(0, 12, 0, 12), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
							s.Background(boardColor(p.BarActive)), s.Hover(s.Background(boardColor(p.BarHover))),
						)
					}),
				).Label(l.BoardCancel())
				btn.Children(func() {
					ui.Text(l.BoardCancel()).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(500), b.live(func() s.Attr {
						return s.TextColor(boardColor(b.ed.Palette().Ink))
					}))
				})
				btn.OnClick(func() {
					if cancel != nil {
						cancel()
					}
				})

				del := ui.Row().Key(key+"-ok").Style(s.Height(28), s.Padding(0, 12, 0, 12), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.Background(theme.Danger)).Label(okLabel)
				del.Children(func() {
					ui.Text(okLabel).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Hex("#FFFFFF")))
				})
				del.OnClick(func() {
					if ok != nil {
						ok()
					}
				})
			})
		})
	})
}

func (b *Feature) paintPaper(p *ui.Painter, r ui.Rect, pal *editor.Palette) {
	paper := b.ed.Paper()
	if paper == doc.PaperBlank {
		return
	}
	cam := b.ed.Cam()
	step := b.ed.GridStep() * cam.Z
	if step <= 0 {
		return
	}
	for step < 12 {
		step *= 2
	}
	step = math.Round(step)
	ox := math.Round(math.Mod(cam.X*cam.Z, step))
	if ox < 0 {
		ox += step
	}
	if ox >= step {
		ox -= step
	}
	oy := math.Round(math.Mod(cam.Y*cam.Z, step))
	if oy < 0 {
		oy += step
	}
	if oy >= step {
		oy -= step
	}
	startX := math.Round(float64(r.X)) + ox
	startY := math.Round(float64(r.Y)) + oy
	endX := float64(r.X + r.W)
	endY := float64(r.Y + r.H)

	switch paper {
	case doc.PaperDots:
		dotCol := boardColor(pal.PaperDot)
		const dotSize = float32(2)
		for iy := 0; ; iy++ {
			y := startY + float64(iy)*step
			if y >= endY {
				break
			}
			for ix := 0; ; ix++ {
				x := startX + float64(ix)*step
				if x >= endX {
					break
				}
				p.Fill(ui.Rect{X: float32(x) - dotSize/2, Y: float32(y) - dotSize/2, W: dotSize, H: dotSize}, dotCol, dotSize/2)
			}
		}
	case doc.PaperGrid:
		lineCol := boardColor(pal.PaperLine)
		for ix := 0; ; ix++ {
			x := startX + float64(ix)*step
			if x >= endX {
				break
			}
			sx := float32(x) + 0.5
			p.Line(sx, r.Y, sx, r.Y+r.H, 1, lineCol)
		}
		for iy := 0; ; iy++ {
			y := startY + float64(iy)*step
			if y >= endY {
				break
			}
			sy := float32(y) + 0.5
			p.Line(r.X, sy, r.X+r.W, sy, 1, lineCol)
		}
	case doc.PaperLines:
		lineCol := boardColor(pal.PaperLine)
		for iy := 0; ; iy++ {
			y := startY + float64(iy)*step
			if y >= endY {
				break
			}
			sy := float32(y) + 0.5
			p.Line(r.X, sy, r.X+r.W, sy, 1, lineCol)
		}
	}
}

func (b *Feature) boardSubBar(l locales.Messages) {
	b.liveShow(func() bool {
		return b.ed.Tool == editor.ToolDraw || b.ed.Tool == editor.ToolEraser
	}, func() {
		wrap := ui.Row().Key("board-subbar-wrap").Style(b.live(func() s.Attr {
			return s.Of(
				s.Position(s.Absolute), s.Left(0), s.Right(0),
				s.Bottom(b.boardToolbarBottom()+b.boardToolbarHeight()+8), s.Justify(s.Center),
			)
		})).PassThrough(true)
		wrap.Children(func() {
			sub := ui.Row().Key("board-subbar").Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				return s.Of(
					s.Height(34), s.Padding(0, 6, 0, 6), s.Gap(2), s.Radius(10), s.Overflow(s.Clip), s.Align(s.Center),
					s.Background(boardColor(p.Bar)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
					s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, 0.24)}),
				)
			}))
			sub.Children(func() {
				b.liveShow(func() bool { return b.ed.Tool == editor.ToolDraw }, func() {
					pens := []struct {
						id    string
						label string
					}{
						{"normal", l.BoardPenNormal()},
						{"pen", l.BoardPenFountain()},
						{"marker", l.BoardPenMarker()},
					}
					for _, pk := range pens {
						pk := pk
						btn := b.boardPillTab("board-pen-"+pk.id, pk.label, func() bool { return b.ed.Next.PenKind == pk.id })
						btn.OnClick(func() {
							b.ed.SetPenKind(pk.id)
							b.invalidate()
						})
					}
				}, func() {
					modes := []struct {
						mode  editor.EraserMode
						label string
					}{
						{editor.EraserObject, l.BoardEraserObject()},
						{editor.EraserPartial, l.BoardEraserPartial()},
					}
					for _, em := range modes {
						em := em
						btn := b.boardPillTab("board-eraser-"+string(em.mode), em.label, func() bool { return b.ed.Next.EraserMode == em.mode })
						btn.OnClick(func() {
							b.ed.SetEraserMode(em.mode)
							b.invalidate()
						})
					}
				})
			})
		})
	})
}

func (b *Feature) boardPillTab(key, label string, active func() bool) ui.Element {
	btn := ui.Row().Key(key).Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		bg := s.Transparent
		hover := boardColor(p.BarHover)
		if active() {
			bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
		}
		return s.Of(
			s.Height(24), s.Padding(0, 9, 0, 9), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.Hover(s.Background(hover)),
		)
	})).Label(label)
	btn.Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(500), s.TextColor(func() s.Color {
			_ = b.uiRev.Get()
			p := b.ed.Palette()
			if active() {
				return boardColor(p.Accent)
			}
			return boardColor(p.Ink2)
		}))
	})
	return btn
}

func (b *Feature) chooseTool(t editor.Tool) {
	b.ed.SetTool(t)
	b.canvasFocus = false
	b.invalidate()
}

func (b *Feature) boardToolbar(l locales.Messages) {
	wrap := ui.Row().Key("board-tools-wrap").Style(b.live(func() s.Attr {
		m := b.boardChromeLayout()
		attrs := []s.Attr{s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(b.boardToolbarBottom())}
		switch {
		case m.stacked:
			attrs = append(attrs, s.Justify(s.Center))
		case m.alignEnd:
			attrs = append(attrs, s.Justify(s.End), s.Padding(0, m.navLeft, 0, 0))
		default:
			attrs = append(attrs, s.Justify(s.Center))
		}
		return s.Of(attrs...)
	})).PassThrough(true)
	wrap.Children(func() {
		bar := ui.Row().Key("board-tools").Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			p := b.ed.Palette()
			return s.Of(
				s.Height(m.barH), s.Padding(0, m.barPad, 0, m.barPad), s.Gap(m.barGap), s.Radius(m.barRad),
				s.Overflow(s.Clip), s.Align(s.Center), s.Background(boardColor(p.Bar)),
				s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)}),
			)
		}))
		bar.Children(func() {
			b.boardToolBtn("tool-select", boardSelectSymbol, l.BoardToolSelect(), func() bool {
				return b.ed.Tool == editor.ToolSelect
			}).OnClick(func() { b.chooseTool(editor.ToolSelect) })
			b.liveShow(func() bool { return !b.boardChromeLayout().compact }, func() {
				b.boardToolBtn("tool-lasso", boardLassoSymbol, l.BoardToolLasso(), func() bool {
					return b.ed.Tool == editor.ToolLasso
				}).OnClick(func() { b.chooseTool(editor.ToolLasso) })
			})
			b.boardToolBtn("tool-hand", boardHandSymbol, l.BoardToolHand(), func() bool {
				return b.ed.Tool == editor.ToolHand
			}).OnClick(func() { b.chooseTool(editor.ToolHand) })
			ui.Box().Style(s.Width(1), s.Height(22), s.Margin(0, 3, 0, 3), b.live(func() s.Attr {
				return s.Background(boardColor(b.ed.Palette().Sep))
			}))
			b.boardToolBtn("tool-draw", icons.Pencil, l.BoardToolDraw(), func() bool {
				return b.ed.Tool == editor.ToolDraw
			}).OnClick(func() { b.chooseTool(editor.ToolDraw) })
			b.boardToolBtn("tool-hilite", boardHiliteSymbol, l.BoardToolHighlight(), func() bool {
				return b.ed.Tool == editor.ToolHighlight
			}).OnClick(func() { b.chooseTool(editor.ToolHighlight) })
			b.boardToolBtn("tool-eraser", boardEraserSymbol, l.BoardToolEraser(), func() bool {
				return b.ed.Tool == editor.ToolEraser
			}).OnClick(func() { b.chooseTool(editor.ToolEraser) })
			b.boardToolBtn("tool-laser", boardLaserSymbol, l.BoardToolLaser(), func() bool {
				return b.ed.Tool == editor.ToolLaser
			}).OnClick(func() { b.chooseTool(editor.ToolLaser) })
			ui.Box().Style(s.Width(1), s.Height(22), s.Margin(0, 3, 0, 3), b.live(func() s.Attr {
				return s.Background(boardColor(b.ed.Palette().Sep))
			}))
			shapeBtn := b.boardToolBtn("tool-shape", icons.ShotRect, l.BoardToolShape(), func() bool {
				return b.ed.Tool == editor.ToolGeo || b.shapeMenu
			})
			shapeBtn.OnClick(func() {
				b.toggleMenu(&b.shapeMenu, b.menuShape)
			})
			ui.PopoverBase(shapeBtn, b.menuShape, func(panel ui.Element) {
				panel.Style(b.live(func() s.Attr {
					p := b.ed.Palette()
					return s.Of(
						s.Padding(10), s.Radius(12), s.Overflow(s.Clip), s.Background(boardColor(p.Bar)),
						s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
						s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: s.RGBA(0, 0, 0, 0.38)}),
					)
				}))
				panel.Children(func() {
					const cols = 4
					ui.Column().Key("shape-grid").Style(s.Gap(4)).Children(func() {
						for row := 0; row < len(editor.GeoKinds); row += cols {
							end := min(row+cols, len(editor.GeoKinds))
							ui.Row().Style(s.Gap(4)).Children(func() {
								for _, kind := range editor.GeoKinds[row:end] {
									kind := kind
									label := boardShapeName(l, kind)
									active := func() bool {
										return b.ed.Tool == editor.ToolGeo && b.ed.Next.Geo == kind
									}
									cell := ui.Row().Key("shape-" + kind).Style(b.live(func() s.Attr {
										p := b.ed.Palette()
										bg := s.Transparent
										hover := boardColor(p.BarHover)
										if active() {
											bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
										}
										return s.Of(
											s.Width(112), s.Height(28), s.Padding(0, 8, 0, 8), s.Radius(7), s.Align(s.Center),
											s.Background(bg), s.Hover(s.Background(hover)),
										)
									})).Label(label).Tooltip(label)
									cell.Children(func() {
										ui.Text(label).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(500), s.TextColor(func() s.Color {
											_ = b.uiRev.Get()
											p := b.ed.Palette()
											if active() {
												return boardColor(p.Accent)
											}
											return boardColor(p.Ink2)
										}))
									})
									cell.OnClick(func() {
										b.ed.SetGeoTool(kind)
										b.setMenu(&b.shapeMenu, b.menuShape, false)
										b.canvasFocus = false
										b.invalidate()
									})
								}
							})
						}
					})
				})
			}, ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 8})

			b.boardToolBtn("tool-arrow", boardArrowSymbol, l.BoardToolArrow(), func() bool {
				return b.ed.Tool == editor.ToolArrow
			}).OnClick(func() { b.chooseTool(editor.ToolArrow) })
			b.liveShow(func() bool { return !b.boardChromeLayout().compact }, func() {
				b.boardToolBtn("tool-line", boardLineSymbol, l.BoardToolLine(), func() bool {
					return b.ed.Tool == editor.ToolLine
				}).OnClick(func() { b.chooseTool(editor.ToolLine) })
				b.boardToolBtn("tool-frame", boardFrameSymbol, l.BoardToolFrame(), func() bool {
					return b.ed.Tool == editor.ToolFrame
				}).OnClick(func() { b.chooseTool(editor.ToolFrame) })
			})
			b.boardToolBtn("tool-text", icons.Text, l.BoardToolText(), func() bool {
				return b.ed.Tool == editor.ToolText
			}).OnClick(func() { b.chooseTool(editor.ToolText) })
			b.liveShow(func() bool { return !b.boardChromeLayout().compact }, func() {
				b.boardToolBtn("tool-note", icons.Note, l.BoardToolNote(), func() bool {
					return b.ed.Tool == editor.ToolNote
				}).OnClick(func() { b.chooseTool(editor.ToolNote) })
			})
			b.boardToolBtn("tool-image", icons.Image, l.BoardToolImage(), func() bool { return false }).OnClick(func() {
				b.pickImage()
			})

			b.liveShow(func() bool { return b.boardChromeLayout().compact }, func() {
				tools := b.boardToolBtn("tool-more", boardMoreSymbol, l.BoardMoreTools(), func() bool {
					if b.toolMenu {
						return true
					}
					return b.ed.ToolLocked || b.ed.Tool == editor.ToolLasso || b.ed.Tool == editor.ToolLine ||
						b.ed.Tool == editor.ToolFrame || b.ed.Tool == editor.ToolNote
				})
				tools.OnClick(func() {
					b.toggleMenu(&b.toolMenu, b.menuTool)
				})
				ui.PopoverBase(tools, b.menuTool, func(panel ui.Element) {
					panel.Style(b.live(func() s.Attr {
						p := b.ed.Palette()
						return s.Of(
							s.Padding(6), s.Radius(12), s.Overflow(s.Clip), s.Background(boardColor(p.Bar)),
							s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
							s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: s.RGBA(0, 0, 0, 0.38)}),
						)
					}))
					panel.Children(func() {
						rows := []struct {
							id       string
							label    string
							icon     *ui.SVG
							shortcut string
							on       func() bool
							act      func()
						}{
							{"lasso", l.BoardToolLasso(), boardLassoSymbol, "S", func() bool { return b.ed.Tool == editor.ToolLasso },
								func() { b.chooseTool(editor.ToolLasso) }},
							{"line", l.BoardToolLine(), boardLineSymbol, "L", func() bool { return b.ed.Tool == editor.ToolLine },
								func() { b.chooseTool(editor.ToolLine) }},
							{"frame", l.BoardToolFrame(), boardFrameSymbol, "F", func() bool { return b.ed.Tool == editor.ToolFrame },
								func() { b.chooseTool(editor.ToolFrame) }},
							{"note", l.BoardToolNote(), icons.Note, "N", func() bool { return b.ed.Tool == editor.ToolNote },
								func() { b.chooseTool(editor.ToolNote) }},
							{"lock", l.BoardKeepTool(), boardToolLockSymbol, "Q", func() bool { return b.ed.ToolLocked },
								func() { b.ed.ToggleToolLock(); b.invalidate() }},
						}
						for _, row := range rows {
							row := row
							item := ui.Row().Key("tool-more-" + row.id).Style(b.live(func() s.Attr {
								p := b.ed.Palette()
								bg := s.Transparent
								hover := boardColor(p.BarHover)
								if row.on() {
									bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
								}
								return s.Of(
									s.Width(170), s.Height(28), s.Radius(7), s.Padding(0, 8, 0, 8), s.Gap(8), s.Align(s.Center),
									s.Background(bg), s.Hover(s.Background(hover)),
								)
							})).Label(row.label).Tooltip(row.label)
							item.Children(func() {
								col := func() s.Color {
									_ = b.uiRev.Get()
									p := b.ed.Palette()
									if row.on() {
										return boardColor(p.Accent)
									}
									return boardColor(p.Ink2)
								}
								ui.Icon(row.icon).Style(s.Width(14), s.Height(14), s.TextColor(col))
								ui.Text(row.label).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(500), s.TextColor(col), s.Grow(1))
								ui.Text(row.shortcut).Style(s.SingleLine(true), s.FontSize(10.5), b.live(func() s.Attr {
									return s.TextColor(boardColor(b.ed.Palette().Ink3))
								}))
							})
							item.OnClick(func() {
								row.act()
								b.setMenu(&b.toolMenu, b.menuTool, false)
								b.canvasFocus = false
								b.invalidate()
							})
						}
					})
				}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 8})
			}, func() {
				if b.toolMenu {
					b.setMenu(&b.toolMenu, b.menuTool, false)
				}
			})

			b.liveShow(func() bool { return !b.boardChromeLayout().compact }, func() {
				ui.Box().Style(s.Width(1), s.Height(22), s.Margin(0, 3, 0, 3), b.live(func() s.Attr {
					return s.Background(boardColor(b.ed.Palette().Sep))
				}))
				b.boardToolBtn("tool-lock", boardToolLockSymbol, l.BoardKeepTool(), func() bool {
					return b.ed.ToolLocked
				}).OnClick(func() {
					b.ed.ToggleToolLock()
					b.invalidate()
				})
			})
		})
	})
}

func (b *Feature) boardToolBtn(key string, icon *ui.SVG, label string, active func() bool) ui.Element {
	btn := ui.Row().Key(key).Style(b.live(func() s.Attr {
		m := b.boardChromeLayout()
		sz, rad := m.toolBtn, float32(7)
		if m.fullTern {
			rad = 10
		}
		p := b.ed.Palette()
		bg := s.Transparent
		hover := boardColor(p.BarHover)
		if active() {
			bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
		}
		return s.Of(
			s.Width(sz), s.Height(sz), s.Radius(rad), s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.Hover(s.Background(hover)),
		)
	})).Label(label).Tooltip(label)
	btn.OnClick(func() {})
	btn.Children(func() {
		ui.Icon(icon).Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			p := b.ed.Palette()
			col := p.Ink2
			if active() {
				col = p.Accent
			}
			return s.Of(s.Width(m.toolIco), s.Height(m.toolIco), s.TextColor(boardColor(col)))
		}))
	})
	return btn
}

func boardShapeName(l locales.Messages, kind string) string {
	switch kind {
	case "rectangle":
		return l.BoardShapeRectangle()
	case "rounded-rect":
		return l.BoardShapeRoundedRect()
	case "ellipse":
		return l.BoardShapeEllipse()
	case "diamond":
		return l.BoardShapeDiamond()
	case "triangle":
		return l.BoardShapeTriangle()
	case "pentagon":
		return l.BoardShapePentagon()
	case "hexagon":
		return l.BoardShapeHexagon()
	case "octagon":
		return l.BoardShapeOctagon()
	case "parallelogram":
		return l.BoardShapeParallelogram()
	case "parallelogram-2":
		return l.BoardShapeParallelogram2()
	case "trapezoid":
		return l.BoardShapeTrapezoid()
	case "star":
		return l.BoardShapeStar()
	case "cylinder":
		return l.BoardShapeCylinder()
	case "pill":
		return l.BoardShapePill()
	case "bracket":
		return l.BoardShapeBracket()
	case "brace":
		return l.BoardShapeBrace()
	case "arrow-right":
		return l.BoardShapeArrowRight()
	case "arrow-left":
		return l.BoardShapeArrowLeft()
	case "arrow-up":
		return l.BoardShapeArrowUp()
	case "arrow-down":
		return l.BoardShapeArrowDown()
	case "x-box":
		return l.BoardShapeXBox()
	case "check-box":
		return l.BoardShapeCheckBox()
	case "cloud":
		return l.BoardShapeCloud()
	case "heart":
		return l.BoardShapeHeart()
	case "callout":
		return l.BoardShapeCallout()
	case "polygon":
		return l.BoardShapePolygon()
	case "curve":
		return l.BoardShapeCurve()
	}
	return kind
}

func boardMods(m ui.Modifiers) editor.Mods {
	return editor.Mods{
		Shift: m&ui.Shift != 0,
		Alt:   m&ui.Alt != 0,
		Cmd:   m&ui.Cmd != 0,
		Ctrl:  m&ui.Ctrl != 0,
	}
}

func (b *Feature) canPaste() bool {
	c := ui.Current()
	if b.locked || b.ed == nil {
		return false
	}
	if b.ed.HasClipboard() {
		return true
	}
	return c != nil && len(c.Clipboard().Formats()) > 0
}

func (b *Feature) pasteFromClipboard(pagePt *geo.Vec) bool {
	c := ui.Current()
	if b.locked || b.ed == nil {
		return false
	}
	if c != nil && b.internalClipboardCurrent() && b.ed.Paste() {
		b.invalidate()
		return true
	}
	if c != nil {
		formats := c.Clipboard().Formats()
		if boardClipboardHasText(formats) {
			return b.pasteTextAt(pagePt)
		}
		if b.pasteImageAt(formats, pagePt) {
			return true
		}
	}
	if b.ed.Paste() {
		b.invalidate()
		return true
	}
	return false
}

// pasteText turns clipboard text into one selected TypeText shape at the
// pointer, or at the viewport center when the pointer has not been in the
// canvas. It reports whether the paste was handled.
func (b *Feature) pasteText() bool {
	return b.pasteTextAt(nil)
}

func (b *Feature) pasteTextAt(pagePt *geo.Vec) bool {
	c := ui.Current()
	if b.locked || b.ed == nil || c == nil {
		return true
	}
	data := c.Clipboard().Data(transfer.Text)
	raw, err := data.Read(transfer.Text)
	if err != nil {
		return true
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", "\n"))
	if text == "" {
		return true
	}
	if r := []rune(text); len(r) > boardPasteTextMax {
		text = string(r[:boardPasteTextMax])
	}
	var at geo.Vec
	if pagePt != nil {
		at = *pagePt
	} else {
		pt := b.hoverScreenPt
		inside := b.stageRect.W > 0 && b.stageRect.Contains(ui.Point{X: float32(pt.X), Y: float32(pt.Y)})
		if !inside {
			pt = geo.V(float64(b.stageRect.X+b.stageRect.W/2), float64(b.stageRect.Y+b.stageRect.H/2))
			if b.stageRect.W <= 0 {
				pt = geo.V(b.ed.VW/2, b.ed.VH/2)
			}
		}
		at = b.ed.ToPage(pt)
	}
	b.ed.CreateText(at, text)
	b.invalidate()
	return true
}

func (b *Feature) pointerSeconds() float64 {
	return time.Since(b.t0).Seconds()
}

func (b *Feature) handleBoardPointer(ev ui.PointerEvent) {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		pt := geo.V(float64(ev.X), float64(ev.Y))
		if b.radialOn && ev.Button == 0 {
			b.radialOn = false
			b.invalidate()
		}
		if ev.Button == 1 {
			b.ctxPt = pt
			if !b.locked {
				b.ed.RightClickAt(pt)
				b.invalidate()
			}
			return
		}
		if !b.locked || ev.Button == 2 || b.ed.SpaceHeld() || b.ed.Tool == editor.ToolHand {
			b.ed.PointerDownPressure(float64(ev.X), float64(ev.Y), ev.Button, ev.Clicks, float64(ev.Pressure), ev.Pointer == ui.PointerPen, boardMods(ev.Mods), b.pointerSeconds())
			if b.ed.Editing == "" {
				b.canvasFocus = false
			}
			b.invalidate()
		}
	case ui.PointerMove:
		b.hoverScreenPt = geo.V(float64(ev.X), float64(ev.Y))
		b.ed.PointerMovePressure(float64(ev.X), float64(ev.Y), float64(ev.Pressure), ev.Pointer == ui.PointerPen, boardMods(ev.Mods), b.pointerSeconds())
		b.invalidate()
	case ui.PointerRelease:
		if ev.Button == 1 {
			return
		}
		b.ed.PointerUp(float64(ev.X), float64(ev.Y), boardMods(ev.Mods), b.pointerSeconds())
		b.invalidate()
	case ui.PointerCancel:
		b.ed.Cancel()
		b.invalidate()
	}
}

func (b *Feature) handleBoardHover(x, y float32) {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return
	}
	b.hoverScreenPt = geo.V(float64(x), float64(y))
	var mods ui.Modifiers
	if c := ui.Current(); c != nil {
		mods = c.Modifiers()
	}
	b.ed.PointerMovePressure(float64(x), float64(y), 0, false, boardMods(mods), b.pointerSeconds())
	b.invalidate()
}

func (b *Feature) handleBoardScroll(ev ui.ScrollEvent) bool {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return false
	}
	pt := geo.V(float64(ev.X), float64(ev.Y))
	if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
		// A discrete wheel (a mouse, or macOS without precise deltas) zooms
		// in steps on both platforms; a trackpad pans with precise deltas.
		if !ev.Precise {
			if ev.DY < 0 {
				b.ed.ZoomAt(pt, 1.2)
			} else if ev.DY > 0 {
				b.ed.ZoomAt(pt, 1/1.2)
			}
		} else {
			b.ed.ZoomAt(pt, math.Exp(-float64(ev.DY)*0.01))
		}
	} else {
		dx, dy := ev.DX, ev.DY
		// Windows sends Shift+wheel as a vertical delta; Mac's system
		// already turns it into DX, so swap only the discrete vertical form.
		if ev.Mods&ui.Shift != 0 && !ev.Precise && dx == 0 {
			dx, dy = dy, 0
		}
		b.ed.Pan(float64(dx), float64(dy))
	}
	b.invalidate()
	return true
}

func (b *Feature) handleBoardPinch(ev ui.Pinch) {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return
	}
	b.ed.ZoomAt(geo.V(float64(ev.X), float64(ev.Y)), float64(ev.Scale))
	b.invalidate()
}

func (b *Feature) handleBoardKeyUp(ev ui.KeyEvent) bool {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return false
	}
	b.ed.ModsChanged(boardMods(ev.Mods))
	if ev.Key == ui.KeySpace {
		b.ed.SetSpace(false)
		b.invalidate()
		return true
	}
	return false
}

func (b *Feature) handleBoardKey(ev ui.KeyEvent) bool {
	if b.ed == nil || b.confirmDelete || b.confirmPageDelete {
		return false
	}
	mods := boardMods(ev.Mods)
	b.ed.ModsChanged(mods)
	if ev.Key == ui.KeySpace {
		b.ed.SetSpace(true)
		b.invalidate()
		return true
	}
	if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 {
		switch ev.Key {
		case ui.KeyZ:
			if !b.locked {
				if ev.Mods&ui.Shift != 0 {
					b.ed.Redo()
				} else {
					b.ed.Undo()
				}
				b.invalidate()
			}
			return true
		case ui.KeyY:
			if !b.locked {
				b.ed.Redo()
				b.invalidate()
			}
			return true
		case ui.KeyA:
			b.ed.SelectAll()
			b.invalidate()
			return true
		case ui.KeyC:
			if ev.Mods&ui.Shift != 0 {
				_ = b.copyAsPNG(b.ed.Selection(), false)
			} else if ev.Mods&ui.Alt != 0 {
				b.ed.CopyStyle()
			} else {
				b.copySelection()
			}
			b.invalidate()
			return true
		case ui.KeyX:
			if !b.locked {
				b.cutSelection()
				b.invalidate()
			}
			return true
		case ui.KeyU:
			b.pickImage()
			return true
		case ui.KeyV:
			if ev.Mods&ui.Alt != 0 {
				if !b.locked {
					b.ed.PasteStyle()
					b.invalidate()
				}
				return true
			}
			if b.pasteFromClipboard(nil) {
				return true
			}
		case ui.KeyD:
			if !b.locked && b.ed.Duplicate() {
				b.invalidate()
				return true
			}
		case ui.KeyG:
			if !b.locked {
				if ev.Mods&ui.Shift != 0 {
					b.ed.UngroupSelected()
				} else {
					b.ed.GroupSelected()
				}
				b.invalidate()
			}
			return true
		case ui.KeyL:
			if !b.locked && ev.Mods&ui.Shift != 0 {
				b.ed.ToggleLockSelected()
				b.invalidate()
				return true
			}
		case ui.KeyBracketRight:
			if !b.locked {
				if ev.Mods&ui.Shift != 0 {
					b.ed.BringToFront()
				} else {
					b.ed.BringForward()
				}
				b.invalidate()
			}
			return true
		case ui.KeyBracketLeft:
			if !b.locked {
				if ev.Mods&ui.Shift != 0 {
					b.ed.SendToBack()
				} else {
					b.ed.SendBackward()
				}
				b.invalidate()
			}
			return true
		case ui.KeyEqual:
			b.ed.ZoomIn()
			b.invalidate()
			return true
		case ui.KeyMinus:
			b.ed.ZoomOut()
			b.invalidate()
			return true
		case ui.Key0:
			b.ed.ResetZoom()
			b.invalidate()
			return true
		case ui.KeyPeriod:
			b.toggleFocusMode()
			return true
		case ui.KeySlash:
			b.setDarkMode(!b.ed.DarkMode())
			return true
		case ui.KeyN:
			if err := b.newBoardDoc(); err != nil {
				b.host.Report(err)
			}
			return true
		case ui.KeyW:
			b.close()
			return true
		case ui.KeyQuote:
			b.ed.ToggleGrid()
			b.invalidate()
			return true
		}
		if !boardEditingKey(ev.Key) {
			return true
		}
	}
	if ev.Mods&ui.Alt != 0 && ev.Mods&(ui.Cmd|ui.Ctrl) == 0 && !b.locked {
		switch ev.Key {
		case ui.KeyA:
			if b.ed.AlignSelected("left") {
				b.invalidate()
				return true
			}
		case ui.KeyH:
			if ev.Mods&ui.Shift != 0 {
				if b.ed.DistributeSelected("x") {
					b.invalidate()
					return true
				}
			} else if b.ed.AlignSelected("center") {
				b.invalidate()
				return true
			}
		case ui.KeyD:
			if b.ed.AlignSelected("right") {
				b.invalidate()
				return true
			}
		case ui.KeyW:
			if b.ed.AlignSelected("top") {
				b.invalidate()
				return true
			}
		case ui.KeyV:
			if ev.Mods&ui.Shift != 0 {
				if b.ed.DistributeSelected("y") {
					b.invalidate()
					return true
				}
			} else if b.ed.AlignSelected("middle") {
				b.invalidate()
				return true
			}
		case ui.KeyS:
			if b.ed.AlignSelected("bottom") {
				b.invalidate()
				return true
			}
		}
	}
	if ev.Mods&ui.Shift != 0 && ev.Mods&(ui.Cmd|ui.Ctrl|ui.Alt) == 0 {
		switch ev.Key {
		case ui.Key0:
			b.ed.ResetZoom()
			b.invalidate()
			return true
		case ui.Key1:
			b.ed.ZoomToFit()
			b.invalidate()
			return true
		case ui.Key2:
			b.ed.ZoomToSelection()
			b.invalidate()
			return true
		case ui.KeyH:
			if !b.locked && b.ed.FlipSelected("x") {
				b.invalidate()
				return true
			}
		case ui.KeyV:
			if !b.locked && b.ed.FlipSelected("y") {
				b.invalidate()
				return true
			}
		case ui.KeyPeriod:
			if !b.locked && b.ed.RotateSelected90(1) {
				b.invalidate()
				return true
			}
		case ui.KeyComma:
			if !b.locked && b.ed.RotateSelected90(-1) {
				b.invalidate()
				return true
			}
		}
	}
	switch ev.Key {
	case ui.KeyEscape:
		if b.radialOn {
			b.radialOn = false
			b.invalidate()
			return true
		}
		hadState := b.ed.InGesture() || len(b.ed.Selection()) > 0 || b.ed.Editing != "" || b.ed.EditingVertices != "" || b.ed.Cropping != ""
		b.ed.Cancel()
		if !hadState && b.focusMode {
			b.focusMode = false
		}
		b.invalidate()
		return true
	case ui.KeyQ:
		b.ed.ToggleToolLock()
		b.invalidate()
		return true
	case ui.KeyC:
		if !b.locked && ev.Mods == 0 {
			if b.radialOn {
				b.radialOn = false
			} else {
				b.openRadialPalette(b.hoverScreenPt)
			}
			b.invalidate()
			return true
		}
	case ui.KeyK:
		b.ed.SetTool(editor.ToolLaser)
		b.invalidate()
		return true
	case ui.KeyEnter:
		if !b.locked && b.ed.EnterEdit() {
			b.invalidate()
			return true
		}
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if !b.locked && len(b.ed.Selection()) > 0 {
			step := 1.0
			if ev.Mods&ui.Shift != 0 {
				step = 10.0
			}
			var dx, dy float64
			switch ev.Key {
			case ui.KeyLeft:
				dx = -step
			case ui.KeyRight:
				dx = step
			case ui.KeyUp:
				dy = -step
			case ui.KeyDown:
				dy = step
			}
			b.ed.Nudge(dx, dy)
			b.invalidate()
			return true
		}
	case ui.KeyBackspace, ui.KeyDelete:
		if !b.locked {
			b.ed.DeleteSelected()
			b.invalidate()
		}
		return true
	case ui.KeyV:
		b.ed.SetTool(editor.ToolSelect)
		b.invalidate()
		return true
	case ui.KeyS:
		b.ed.SetTool(editor.ToolLasso)
		b.invalidate()
		return true
	case ui.KeyH:
		b.ed.SetTool(editor.ToolHand)
		b.invalidate()
		return true
	case ui.KeyD:
		if ev.Mods&ui.Shift != 0 {
			b.ed.SetTool(editor.ToolHighlight)
		} else {
			b.ed.SetTool(editor.ToolDraw)
		}
		b.invalidate()
		return true
	case ui.KeyE:
		b.ed.SetTool(editor.ToolEraser)
		b.invalidate()
		return true
	case ui.KeyR:
		b.ed.SetGeoTool("rectangle")
		b.invalidate()
		return true
	case ui.KeyO:
		b.ed.SetGeoTool("ellipse")
		b.invalidate()
		return true
	case ui.KeyP:
		b.ed.SetGeoTool("polygon")
		b.invalidate()
		return true
	case ui.KeyA:
		b.ed.SetTool(editor.ToolArrow)
		b.invalidate()
		return true
	case ui.KeyL:
		b.ed.SetTool(editor.ToolLine)
		b.invalidate()
		return true
	case ui.KeyF:
		b.ed.SetTool(editor.ToolFrame)
		b.invalidate()
		return true
	case ui.KeyT:
		b.ed.SetTool(editor.ToolText)
		b.invalidate()
		return true
	case ui.KeyN:
		b.ed.SetTool(editor.ToolNote)
		b.invalidate()
		return true
	case ui.Key0:
		if ev.Mods&ui.Shift != 0 {
			b.ed.ResetZoom()
			b.invalidate()
			return true
		}
	}
	return false
}

// boardEditingKey reports whether a Cmd/Ctrl key is one the bare handlers
// own as well: the modifier guard lets these past it so deleting, nudging,
// editing and dismissing keep working with the modifier held, while the
// unbound letters stay swallowed.
func boardEditingKey(key ui.Key) bool {
	switch key {
	case ui.KeyBackspace, ui.KeyDelete, ui.KeyLeft, ui.KeyRight,
		ui.KeyUp, ui.KeyDown, ui.KeyEnter, ui.KeyEscape:
		return true
	}
	return false
}
