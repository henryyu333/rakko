package board

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/internal/board/geo"
	"rakko/internal/icons"
	"rakko/locales"
)

func (b *Feature) boardPageSwitcherButton(l locales.Messages) {
	b.liveShow(func() bool { return b.renamingPage }, func() {
		b.boardPageRenameInput(l)
	}, func() {
		b.liveShow(func() bool {
			if b.ed == nil {
				return false
			}
			pg := b.ed.ActivePageInfo()
			return pg != nil && b.pageTitle(l, pg) != ""
		}, func() {
			curName := func() string {
				if b.ed == nil {
					return ""
				}
				pg := b.ed.ActivePageInfo()
				if pg == nil {
					return ""
				}
				return b.pageTitle(l, pg)
			}
			btn := ui.Row().Key("board-page-btn").Label(func() string {
				_ = b.uiRev.Get()
				return curName()
			}).Tooltip(func() string {
				_ = b.uiRev.Get()
				if b.ed == nil {
					return ""
				}
				return l.BoardPageCount(len(b.ed.Pages()))
			})
			btn.Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				bg := s.Transparent
				if b.menuPage.Peek() {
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
					return curName()
				}).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Ink3))
				}))
				ui.Icon(boardChevronSymbol).Style(s.Width(9), s.Height(9), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Ink3))
				}))
			})
			btn.PopoverMenuButton(func(m *ui.Menu) {
				if b.ed == nil {
					return
				}
				pages := b.ed.Pages()
				for _, pg := range pages {
					pg := pg
					cnt := b.ed.PageItemCount(pg.ID)
					it := m.Item(b.pageTitle(l, pg)).Checked(pg.ID == b.ed.Page).Trailing(boardCountText(l, cnt))
					it.OnClick(func() {
						b.ed.SwitchPage(pg.ID)
						b.invalidate()
					})
				}
				m.Separator()
				m.Item(l.BoardPageAdd()).Disabled(b.locked).OnClick(func() {
					b.ed.AddPage(b.nextPageName(l))
					b.invalidate()
				})
				m.Item(l.BoardPageRename()).Disabled(b.locked).OnClick(func() {
					b.startPageRename()
				})
				m.Item(l.BoardPageDelete()).Disabled(b.locked || len(pages) <= 1).Danger().OnClick(func() {
					b.confirmPageDelete = true
					b.invalidate()
				})
			}, b.boardPopoverMenuOpts(ui.SideBottom, s.Start, b.menuPage, 4))
		})
	})
}

func (b *Feature) boardPageRenameInput(l locales.Messages) {
	draft := ui.NewSignal(b.renamePageDraft)
	in := ui.TextInputBase(draft)
	in.OnChange(func() {
		b.renamePageDraft = draft.Peek()
	})
	in.OnTextKey(func(k ui.TextKey) bool {
		switch k.Key {
		case ui.KeyEnter:
			b.renamePageDraft = k.Text()
			b.commitPageRename()
			return true
		case ui.KeyEscape:
			b.cancelPageRename()
			return true
		}
		return false
	})
	in.Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		return s.Of(
			s.Width(130), s.Height(22), s.Padding(2, 6, 2, 6), s.Radius(6),
			s.Background(boardColor(p.BarActive)), s.FontSize(11), s.TextColor(boardColor(p.Ink)), s.CaretColor(boardColor(p.Accent)),
		)
	}))
	in.Key("board-page-rename").AutoFocus().Label(l.BoardPageRename())
}

func (b *Feature) boardBackPill(l locales.Messages) {
	b.liveShow(func() bool { return b.ed != nil && !b.ed.ContentVisible() }, func() {
		wrap := ui.Row().Key("board-back-wrap").Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			bottom := b.boardToolbarBottom() + m.barH + 12
			if b.ed.Tool == editor.ToolDraw || b.ed.Tool == editor.ToolEraser {
				bottom += 42
			}
			return s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(bottom), s.Justify(s.Center))
		})).PassThrough(true)
		wrap.Children(func() {
			pill := ui.Row().Key("board-back-pill").Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				return s.Of(
					s.Height(32), s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(16), s.Align(s.Center),
					s.Background(boardColor(p.AccentFill)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Accent.Alpha(0.5))),
					s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)}),
				)
			})).Label(l.BoardBackToContent())
			pill.Children(func() {
				ui.Icon(boardFitSymbol).Style(s.Width(13), s.Height(13), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Accent))
				}))
				ui.Text(l.BoardBackToContent()).Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(500), b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Accent))
				}))
			})
			pill.OnClick(func() {
				b.ed.ZoomToFit()
				b.invalidate()
			})
		})
	})
}

func (b *Feature) boardFocusExitPill(l locales.Messages) {
	c := ui.Current()
	barRead := c.TitleBar()
	pill := ui.Row().Key("board-focus-exit").Style(
		b.live(func() s.Attr {
			p := b.ed.Palette()
			bar := barRead.Get()
			return s.Of(
				s.Position(s.Absolute), s.Top(14), s.Right(16+bar.Right), s.Height(30),
				s.Padding(0, 12, 0, 12), s.Gap(6), s.Radius(15), s.Align(s.Center),
				s.Background(boardColor(p.Bar)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)}),
				s.Hover(s.Background(boardColor(p.BarHover))),
			)
		}),
	).Label(l.BoardFocusExit())
	pill.Children(func() {
		ui.Icon(boardFocusSymbol).Style(s.Width(13), s.Height(13), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink2))
		}))
		ui.Text(l.BoardFocusExit()).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(500), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink2))
		}))
	})
	pill.OnClick(func() {
		b.toggleFocusMode()
	})
}

type miniTransform struct {
	ox, oy, scale float64
}

func (b *Feature) miniMapTransform() (miniTransform, geo.Box, bool) {
	const (
		w   = 180.0
		h   = 120.0
		pad = 8.0
	)
	vb := b.ed.ViewBox()
	u, ok := b.ed.PageContentBox(b.ed.Page)
	if ok {
		u = u.Union(vb)
	} else {
		u = vb
	}
	spanW := math.Max(u.W, 1)
	spanH := math.Max(u.H, 1)
	sc := math.Min((w-pad*2)/spanW, (h-pad*2)/spanH)
	return miniTransform{
		ox:    u.X - (w/sc-u.W)/2,
		oy:    u.Y - (h/sc-u.H)/2,
		scale: sc,
	}, vb, ok
}

func (m miniTransform) toWorld(x, y float64) geo.Vec {
	return geo.V(m.ox+x/m.scale, m.oy+y/m.scale)
}

func (b *Feature) boardMinimap(l locales.Messages) {
	b.liveShow(func() bool { return b.minimap }, func() {
		const (
			mw = float32(180)
			mh = float32(120)
		)
		mini := ui.Box().Key("board-minimap").Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			m := b.boardChromeLayout()
			miniBottom := 16 + m.navH + 8
			if m.stacked {
				miniBottom = b.boardToolbarBottom() + m.barH + 8
				if b.ed.Tool == editor.ToolDraw || b.ed.Tool == editor.ToolEraser {
					miniBottom += 42
				}
			}
			return s.Of(
				s.Position(s.Absolute), s.Left(m.navLeft), s.Bottom(miniBottom), s.Width(mw), s.Height(mh),
				s.Radius(10), s.Overflow(s.Clip), s.Background(boardColor(p.Bar)),
				s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.30)}),
			)
		})).Label(l.BoardMinimapLabel())

		mini.Draw(func(p *ui.Painter, r ui.Rect) {
			pal := b.ed.Palette()
			p.Fill(r, boardColor(pal.Bar), 10)
			tf, vb, _ := b.miniMapTransform()
			var walk func(parent doc.ID)
			walk = func(parent doc.ID) {
				for _, id := range b.ed.Children(parent) {
					sh := b.ed.Doc.Shapes[id]
					if sh == nil {
						continue
					}
					if sh.Type == doc.TypeGroup || sh.Type == doc.TypeFrame {
						walk(id)
						if sh.Type == doc.TypeGroup {
							continue
						}
					}
					box := b.ed.PageBounds(id)
					rx := float32((box.X-tf.ox)*tf.scale) + r.X
					ry := float32((box.Y-tf.oy)*tf.scale) + r.Y
					rw := max(float32(box.W*tf.scale), 2)
					rh := max(float32(box.H*tf.scale), 2)
					col := pal.Ink3.Alpha(0.38)
					if b.ed.IsSelected(id) {
						col = pal.Accent.Alpha(0.55)
					}
					p.Fill(ui.Rect{X: rx, Y: ry, W: rw, H: rh}, boardColor(col), 1)
				}
			}
			walk(b.ed.Page)

			vx := float32((vb.X-tf.ox)*tf.scale) + r.X
			vy := float32((vb.Y-tf.oy)*tf.scale) + r.Y
			vw := max(float32(vb.W*tf.scale), 6)
			vh := max(float32(vb.H*tf.scale), 6)
			p.Border(ui.Rect{X: vx, Y: vy, W: vw, H: vh}, boardColor(pal.Accent), 1.5, 2)
		})
		ui.Effect(func() {
			_ = b.uiRev.Get()
			mini.Repaint()
		})
		mini.OnPointer(func(ev ui.PointerEvent) {
			tf, _, _ := b.miniMapTransform()
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					b.miniDrag = true
					b.ed.CenterOn(tf.toWorld(float64(ev.X), float64(ev.Y)))
					b.invalidate()
				}
			case ui.PointerMove:
				if b.miniDrag {
					b.ed.CenterOn(tf.toWorld(float64(ev.X), float64(ev.Y)))
					b.invalidate()
				}
			case ui.PointerRelease:
				if b.miniDrag {
					b.miniDrag = false
					b.ed.CenterOn(tf.toWorld(float64(ev.X), float64(ev.Y)))
					b.invalidate()
				}
			case ui.PointerCancel:
				b.miniDrag = false
			}
		})
	})
}

func (b *Feature) openRadialPalette(at geo.Vec) {
	if b.ed == nil {
		return
	}
	w := float64(b.stageRect.W)
	if w <= 0 {
		w = b.ed.VW
	}
	h := float64(b.stageRect.H)
	if h <= 0 {
		h = b.ed.VH
	}
	if at.X <= 0 && at.Y <= 0 {
		at = geo.V(w/2, h/2)
	}
	at.X = geo.Clamp(at.X, 112, math.Max(112, w-112))
	at.Y = geo.Clamp(at.Y, 112, math.Max(112, h-112))
	b.radialPt = at
	b.radialOn = true
	b.invalidate()
}

func (b *Feature) boardRadialPalette(l locales.Messages) {
	b.liveShow(func() bool { return b.radialOn && b.ed != nil }, func() {
		const size = float32(204)
		cx, cy := float32(102), float32(102)
		ringR := 72.0
		wheel := ui.Box().Key("board-radial-palette").Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			return s.Of(
				s.Position(s.Absolute), s.Left(float32(b.radialPt.X)-cx), s.Top(float32(b.radialPt.Y)-cy),
				s.Width(size), s.Height(size), s.Radius(cx), s.Overflow(s.Clip),
				s.Background(boardColor(p.Bar)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: s.RGBA(0, 0, 0, 0.42)}),
			)
		})).Label(l.BoardRadialPalette())

		wheel.Children(func() {
			for i, hex := range editor.Swatches {
				hex := hex
				ang := -math.Pi/2 + 2*math.Pi*float64(i)/float64(len(editor.Swatches))
				sx := float32(float64(cx)+math.Cos(ang)*ringR) - 12
				sy := float32(float64(cy)+math.Sin(ang)*ringR) - 12
				cell := ui.Row().Key("radial-sw-" + hex).Style(b.live(func() s.Attr {
					p := b.ed.Palette()
					bw, hw := float32(0), float32(1.5)
					bc, hc := s.Transparent, boardColor(p.Ink2)
					if hex == b.ed.PanelState().Color {
						bw, bc = 2, boardColor(p.Accent)
						hw, hc = 2, boardColor(p.Accent)
					}
					return s.Of(
						s.Position(s.Absolute), s.Left(sx), s.Top(sy), s.Width(24), s.Height(24), s.Radius(12),
						s.Align(s.Center), s.Justify(s.Center),
						s.BorderWidth(bw), s.BorderColor(bc),
						s.Hover(s.BorderWidth(hw), s.BorderColor(hc)),
					)
				})).Label(l.BoardRadialPalette() + " " + hex).Tooltip(hex)
				cell.Children(func() {
					ui.Box().Style(
						s.Width(17), s.Height(17), s.Radius(9),
						b.live(func() s.Attr {
							p := b.ed.Palette()
							col := editor.ResolveColor(hex, p.Dark, doc.LookClean)
							if !p.Dark && hex == "#E8E8EA" {
								return s.Of(s.Background(boardColor(col)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)))
							}
							return s.Background(boardColor(col))
						}),
					)
				})
				cell.OnClick(func() {
					b.ed.SetPropStroke(hex)
					b.radialOn = false
					b.canvasFocus = false
					b.invalidate()
				})
			}

			// Center live preview dot showing active color; clicking closes wheel.
			centerBtn := ui.Row().Key("radial-center").Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				return s.Of(
					s.Position(s.Absolute), s.Left(cx-24), s.Top(cy-24), s.Width(48), s.Height(48), s.Radius(24),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(boardColor(p.Background.Alpha(0.45))),
					s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				)
			})).Label(l.BoardRadialPalette())
			centerBtn.Children(func() {
				ui.Box().Style(b.live(func() s.Attr {
					p := b.ed.Palette()
					curCol := editor.ResolveColor(b.ed.PanelState().Color, p.Dark, b.ed.Look())
					return s.Of(s.Width(22), s.Height(22), s.Radius(11), s.Background(boardColor(curCol)))
				}))
			})
			centerBtn.OnClick(func() {
				b.radialOn = false
				b.canvasFocus = false
				b.invalidate()
			})
		})
	})
}

func (b *Feature) boardNavBar(l locales.Messages) {
	nav := ui.Row().Key("board-nav").Style(b.live(func() s.Attr {
		m := b.boardChromeLayout()
		p := b.ed.Palette()
		return s.Of(
			s.Position(s.Absolute), s.Left(m.navLeft), s.Bottom(16), s.Height(m.navH),
			s.Padding(0, m.navPad, 0, m.navPad), s.Gap(m.navGap), s.Radius(m.navRad), s.Overflow(s.Clip),
			s.Align(s.Center), s.Background(boardColor(p.Bar)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
			s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)}),
		)
	}))
	nav.Children(func() {
		undoBtn := b.boardNavIconBtn("board-undo", icons.ShotUndo, l.BoardUndo(), func() bool { return false })
		undoBtn.Disabled(func() bool {
			_ = b.uiRev.Get()
			return b.ed == nil || !b.ed.CanUndo()
		})
		undoBtn.Style(b.live(func() s.Attr {
			if b.ed == nil || !b.ed.CanUndo() {
				return s.Opacity(0.35)
			}
			return s.Opacity(1)
		}))
		undoBtn.OnClick(func() {
			if b.ed != nil && b.ed.CanUndo() {
				b.ed.Undo()
				b.invalidate()
			}
		})

		redoBtn := b.boardNavIconBtn("board-redo", icons.ShotRedo, l.BoardRedo(), func() bool { return false })
		redoBtn.Disabled(func() bool {
			_ = b.uiRev.Get()
			return b.ed == nil || !b.ed.CanRedo()
		})
		redoBtn.Style(b.live(func() s.Attr {
			if b.ed == nil || !b.ed.CanRedo() {
				return s.Opacity(0.35)
			}
			return s.Opacity(1)
		}))
		redoBtn.OnClick(func() {
			if b.ed != nil && b.ed.CanRedo() {
				b.ed.Redo()
				b.invalidate()
			}
		})

		ui.Box().Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			p := b.ed.Palette()
			return s.Of(
				s.Width(1), s.Height(m.sepH), s.Margin(0, m.sepMar, 0, m.sepMar),
				s.Background(boardColor(p.Sep)),
			)
		}))

		zout := b.boardNavIconBtn("board-zout", icons.Minus, l.BoardZoomOut(), func() bool { return false })
		zout.OnClick(func() {
			b.ed.ZoomOut()
			b.invalidate()
		})

		zbtn := ui.Row().Key("board-zoom-pct").Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			p := b.ed.Palette()
			bg := s.Transparent
			if b.menuZoom.Peek() {
				bg = boardColor(p.BarHover)
			}
			return s.Of(
				s.Height(m.zoomH), s.MinWidth(m.zoomMin), s.Padding(0, 4, 0, 4), s.Radius(m.navRad-4),
				s.Align(s.Center), s.Justify(s.Center), s.Background(bg),
				s.Hover(s.Background(boardColor(p.BarHover))),
			)
		})).Label(l.BoardZoomLabel()).Tooltip(l.BoardZoomLabel())
		zbtn.Children(func() {
			ui.Text(func() string {
				_ = b.uiRev.Get()
				if b.ed == nil {
					return ""
				}
				return fmt.Sprintf("%d%%", int(math.Round(b.ed.Cam().Z*100)))
			}).Style(
				s.SingleLine(true), s.FontWeight(500),
				s.FontSize(func() float32 {
					_ = b.uiRev.Get()
					return b.boardChromeLayout().zoomFs
				}),
				b.live(func() s.Attr {
					return s.TextColor(boardColor(b.ed.Palette().Ink2))
				}),
			)
		})
		zbtn.PopoverMenuButton(func(m *ui.Menu) {
			m.Item(l.BoardZoomIn()).Shortcut(ui.Cmd, ui.KeyEqual).OnClick(func() {
				b.ed.ZoomIn()
				b.invalidate()
			})
			m.Item(l.BoardZoomOut()).Shortcut(ui.Cmd, ui.KeyMinus).OnClick(func() {
				b.ed.ZoomOut()
				b.invalidate()
			})
			m.Separator()
			m.Item(l.BoardZoomReset()).Shortcut(ui.Shift, ui.Key0).OnClick(func() {
				b.ed.ResetZoom()
				b.invalidate()
			})
			m.Item(l.BoardZoomFit()).Shortcut(ui.Shift, ui.Key1).OnClick(func() {
				b.ed.ZoomToFit()
				b.invalidate()
			})
			m.Item(l.BoardZoomFitSel()).Shortcut(ui.Shift, ui.Key2).Disabled(len(b.ed.Selection()) == 0).OnClick(func() {
				b.ed.ZoomToSelection()
				b.invalidate()
			})
			m.Separator()
			miniLabel := l.BoardMinimapShow()
			if b.minimap {
				miniLabel = l.BoardMinimapHide()
			}
			m.Item(miniLabel).Checked(b.minimap).OnClick(func() {
				b.minimap = !b.minimap
				b.invalidate()
			})
		}, b.boardPopoverMenuOpts(ui.SideTop, s.Start, b.menuZoom, 4))

		zin := b.boardNavIconBtn("board-zin", icons.Plus, l.BoardZoomIn(), func() bool { return false })
		zin.OnClick(func() {
			b.ed.ZoomIn()
			b.invalidate()
		})

		fitBtn := b.boardNavIconBtn("board-fit", boardFitSymbol, l.BoardZoomFit(), func() bool { return false })
		fitBtn.OnClick(func() {
			b.ed.ZoomToFit()
			b.invalidate()
		})

		miniBtn := b.boardNavIconBtn("board-mini", boardMinimapSymbol, l.BoardMinimapLabel(), func() bool { return b.minimap })
		miniBtn.OnClick(func() {
			b.minimap = !b.minimap
			b.invalidate()
		})

		ui.Box().Style(b.live(func() s.Attr {
			m := b.boardChromeLayout()
			p := b.ed.Palette()
			return s.Of(
				s.Width(1), s.Height(m.sepH), s.Margin(0, m.sepMar, 0, m.sepMar),
				s.Background(boardColor(p.Sep)),
			)
		}))

		more := b.boardNavIconBtn("board-more", boardMoreSymbol, l.BoardMore(), func() bool { return b.menuMore.Peek() })
		more.PopoverMenuButton(func(m *ui.Menu) {
			m.Item(l.BoardToolImage()).Shortcut(ui.Cmd, ui.KeyU).Disabled(b.locked).OnClick(func() {
				b.pickImage()
			})
			m.Separator()
			curPaper := b.ed.Paper()
			papers := []struct {
				id    string
				label string
			}{
				{doc.PaperDots, l.BoardPaperDots()},
				{doc.PaperGrid, l.BoardPaperGrid()},
				{doc.PaperLines, l.BoardPaperLines()},
				{doc.PaperBlank, l.BoardPaperBlank()},
			}
			for _, p := range papers {
				p := p
				m.Item(l.BoardPaperSection() + " · " + p.label).Checked(curPaper == p.id).OnClick(func() {
					b.ed.SetPaper(p.id)
					b.invalidate()
				})
			}
			m.Separator()
			curLook := b.ed.Look()
			looks := []struct {
				id    string
				label string
			}{
				{doc.LookSketch, l.BoardLookSketch()},
				{doc.LookClean, l.BoardLookClean()},
				{doc.LookMono, l.BoardLookMono()},
			}
			for _, lk := range looks {
				lk := lk
				m.Item(l.BoardLookSection() + " · " + lk.label).Checked(curLook == lk.id).OnClick(func() {
					b.ed.SetLook(lk.id)
					b.invalidate()
				})
			}
			m.Separator()
			dark := b.ed.DarkMode()
			m.Item(l.BoardThemeSection() + " · " + l.BoardThemeDark()).Checked(dark).OnClick(func() {
				b.setDarkMode(true)
			})
			m.Item(l.BoardThemeSection() + " · " + l.BoardThemeLight()).Checked(!dark).OnClick(func() {
				b.setDarkMode(false)
			})
			m.Separator()
			m.Item(l.BoardFocusMode()).Shortcut(ui.Cmd, ui.KeyPeriod).Checked(b.focusMode).OnClick(func() {
				b.toggleFocusMode()
			})
			m.Item(l.BoardKeepTool()).Shortcut(0, ui.KeyQ).Checked(b.ed.ToolLocked).OnClick(func() {
				b.ed.ToggleToolLock()
				b.invalidate()
			})
			m.Separator()
			m.Item(l.BoardSnapAlways()).Checked(b.ed.Snap).OnClick(func() {
				b.ed.ToggleSnap()
				b.invalidate()
			})
			m.Item(l.BoardSnapGrid()).Checked(b.ed.Grid).Shortcut(ui.Cmd, ui.KeyQuote).OnClick(func() {
				b.ed.ToggleGrid()
				b.invalidate()
			})
			m.Separator()
			m.Item(l.BoardRadialPalette()).Shortcut(0, ui.KeyC).Checked(b.radialOn).OnClick(func() {
				b.openRadialPalette(b.hoverScreenPt)
			})
			m.Separator()
			m.Item(l.BoardExportPNG()).OnClick(func() {
				b.exportPNGFile(nil)
			})
			m.Item(l.BoardExportSVG()).OnClick(func() {
				b.exportSVGFile(nil)
			})
			m.Item(l.BoardExportBoard()).OnClick(func() {
				b.exportBoardFile()
			})
			m.Item(l.BoardImportBoard()).Disabled(b.locked).OnClick(func() {
				b.importBoardFile()
			})
		}, b.boardPopoverMenuOpts(ui.SideTop, s.Start, b.menuMore, 4))
	})
}

func (b *Feature) boardNavIconBtn(key string, icon *ui.SVG, label string, active func() bool) ui.Element {
	btn := ui.Row().Key(key).Style(b.live(func() s.Attr {
		m := b.boardChromeLayout()
		sz := m.navBtn
		rad := m.navRad - 4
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
	btn.Children(func() {
		ui.Icon(icon).Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			col := p.Ink2
			if active() {
				col = p.Accent
			}
			return s.Of(s.Width(15), s.Height(15), s.TextColor(boardColor(col)))
		}))
	})
	return btn
}

func (b *Feature) buildContextMenu(l locales.Messages, m *ui.Menu) {
	if b.ed == nil {
		return
	}
	// The secondary press opens the menu before the canvas pointer handler
	// runs; the hover position already tracks where it was pressed.
	b.ctxPt = b.hoverScreenPt
	if !b.locked {
		b.ed.RightClickAt(b.ctxPt)
		if c := ui.Current(); c != nil {
			c.Post(b.invalidate)
		}
	}
	if b.locked {
		return
	}
	sel := b.ed.Selection()
	if len(sel) == 0 {
		m.Item(l.BoardCtxPaste()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!b.canPaste()).OnClick(func() {
			pt := b.ed.ToPage(b.ctxPt)
			b.pasteFromClipboard(&pt)
		})
		m.Separator()
		m.Submenu(l.BoardCtxCopyAs(), func(sm *ui.Menu) {
			sm.Item("PNG").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() {
				_ = b.copyAsPNG(nil, false)
			})
			sm.Item("SVG").OnClick(func() {
				_ = b.copyAsSVG(nil, false)
			})
		})
		m.Submenu(l.BoardCtxExportAs(), func(sm *ui.Menu) {
			sm.Item(l.BoardExportPNG()).OnClick(func() {
				b.exportPNGFile(nil)
			})
			sm.Item(l.BoardExportSVG()).OnClick(func() {
				b.exportSVGFile(nil)
			})
		})
		m.Separator()
		m.Item(l.BoardCtxSelectAll()).Shortcut(ui.Cmd, ui.KeyA).OnClick(func() {
			b.ed.SelectAll()
			b.invalidate()
		})
		m.Item(l.BoardZoomFit()).Shortcut(ui.Shift, ui.Key1).OnClick(func() {
			b.ed.ZoomToFit()
			b.invalidate()
		})
		m.Item(l.BoardCtxUnlockAll()).Disabled(!b.ed.HasLockedOnPage()).OnClick(func() {
			b.ed.UnlockAll()
			b.invalidate()
		})
		m.Separator()
		m.Item(l.BoardFocusMode()).Shortcut(ui.Cmd, ui.KeyPeriod).Checked(b.focusMode).OnClick(func() {
			b.toggleFocusMode()
		})
		return
	}

	n := len(sel)
	m.Item(l.BoardCtxCut()).Shortcut(ui.Cmd, ui.KeyX).OnClick(func() {
		b.cutSelection()
		b.invalidate()
	})
	m.Item(l.BoardCtxCopy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
		b.copySelection()
		b.invalidate()
	})
	m.Item(l.BoardCtxPaste()).Shortcut(ui.Cmd, ui.KeyV).Disabled(!b.canPaste()).OnClick(func() {
		pt := b.ed.ToPage(b.ctxPt)
		b.pasteFromClipboard(&pt)
	})
	m.Item(l.BoardCtxDuplicate()).Shortcut(ui.Cmd, ui.KeyD).OnClick(func() {
		b.ed.Duplicate()
		b.invalidate()
	})
	m.Item(l.BoardCtxDelete()).Danger().OnClick(func() {
		b.ed.DeleteSelected()
		b.invalidate()
	})
	m.Separator()

	m.Item(l.BoardCtxCopyStyle()).Shortcut(ui.Cmd|ui.Alt, ui.KeyC).OnClick(func() {
		b.ed.CopyStyle()
		b.invalidate()
	})
	m.Item(l.BoardCtxPasteStyle()).Shortcut(ui.Cmd|ui.Alt, ui.KeyV).Disabled(!b.ed.HasStyleClip()).OnClick(func() {
		b.ed.PasteStyle()
		b.invalidate()
	})
	m.Separator()

	m.Submenu(l.BoardCtxArrange(), func(sm *ui.Menu) {
		sm.Item(l.BoardCtxAlignLeft()).Shortcut(ui.Alt, ui.KeyA).OnClick(func() {
			b.ed.AlignSelected("left")
			b.invalidate()
		})
		sm.Item(l.BoardCtxAlignCenter()).Shortcut(ui.Alt, ui.KeyH).OnClick(func() {
			b.ed.AlignSelected("center")
			b.invalidate()
		})
		sm.Item(l.BoardCtxAlignRight()).Shortcut(ui.Alt, ui.KeyD).OnClick(func() {
			b.ed.AlignSelected("right")
			b.invalidate()
		})
		sm.Separator()
		sm.Item(l.BoardCtxAlignTop()).Shortcut(ui.Alt, ui.KeyW).OnClick(func() {
			b.ed.AlignSelected("top")
			b.invalidate()
		})
		sm.Item(l.BoardCtxAlignMiddle()).Shortcut(ui.Alt, ui.KeyV).OnClick(func() {
			b.ed.AlignSelected("middle")
			b.invalidate()
		})
		sm.Item(l.BoardCtxAlignBottom()).Shortcut(ui.Alt, ui.KeyS).OnClick(func() {
			b.ed.AlignSelected("bottom")
			b.invalidate()
		})
		sm.Separator()
		sm.Item(l.BoardCtxDistH()).Shortcut(ui.Alt|ui.Shift, ui.KeyH).Disabled(n < 3).OnClick(func() {
			b.ed.DistributeSelected("x")
			b.invalidate()
		})
		sm.Item(l.BoardCtxDistV()).Shortcut(ui.Alt|ui.Shift, ui.KeyV).Disabled(n < 3).OnClick(func() {
			b.ed.DistributeSelected("y")
			b.invalidate()
		})
		sm.Separator()
		sm.Item(l.BoardCtxStackH()).OnClick(func() {
			b.ed.StackSelected("x")
			b.invalidate()
		})
		sm.Item(l.BoardCtxStackV()).OnClick(func() {
			b.ed.StackSelected("y")
			b.invalidate()
		})
		sm.Item(l.BoardCtxPack()).OnClick(func() {
			b.ed.PackSelected()
			b.invalidate()
		})
		sm.Separator()
		sm.Item(l.BoardCtxStretchW()).OnClick(func() {
			b.ed.StretchSelected("w")
			b.invalidate()
		})
		sm.Item(l.BoardCtxStretchH()).OnClick(func() {
			b.ed.StretchSelected("h")
			b.invalidate()
		})
	}).Disabled(n < 2)

	m.Submenu(l.BoardCtxOrder(), func(sm *ui.Menu) {
		sm.Item(l.BoardCtxBringFront()).Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight).OnClick(func() {
			b.ed.BringToFront()
			b.invalidate()
		})
		sm.Item(l.BoardCtxBringForward()).Shortcut(ui.Cmd, ui.KeyBracketRight).OnClick(func() {
			b.ed.BringForward()
			b.invalidate()
		})
		sm.Item(l.BoardCtxSendBackward()).Shortcut(ui.Cmd, ui.KeyBracketLeft).OnClick(func() {
			b.ed.SendBackward()
			b.invalidate()
		})
		sm.Item(l.BoardCtxSendBack()).Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft).OnClick(func() {
			b.ed.SendToBack()
			b.invalidate()
		})
	})

	m.Submenu(l.BoardCtxTransform(), func(sm *ui.Menu) {
		sm.Item(l.BoardCtxRotateCW()).Shortcut(ui.Shift, ui.KeyPeriod).OnClick(func() {
			b.ed.RotateSelected90(1)
			b.invalidate()
		})
		sm.Item(l.BoardCtxRotateCCW()).Shortcut(ui.Shift, ui.KeyComma).OnClick(func() {
			b.ed.RotateSelected90(-1)
			b.invalidate()
		})
		sm.Separator()
		sm.Item(l.BoardCtxFlipH()).Shortcut(ui.Shift, ui.KeyH).OnClick(func() {
			b.ed.FlipSelected("x")
			b.invalidate()
		})
		sm.Item(l.BoardCtxFlipV()).Shortcut(ui.Shift, ui.KeyV).OnClick(func() {
			b.ed.FlipSelected("y")
			b.invalidate()
		})
	}).Disabled(!b.ed.HasTransformableSelected())

	if pages := b.ed.Pages(); len(pages) > 1 {
		m.Submenu(l.BoardPageMoveTo(), func(sm *ui.Menu) {
			for _, pg := range pages {
				pg := pg
				if pg.ID == b.ed.Page {
					continue
				}
				sm.Item(b.pageTitle(l, pg)).OnClick(func() {
					b.ed.MoveSelectedToPage(pg.ID)
					b.invalidate()
				})
			}
		})
	}

	if b.ed.HasGroupedSelected() {
		m.Item(l.BoardCtxUngroup()).Shortcut(ui.Cmd|ui.Shift, ui.KeyG).OnClick(func() {
			b.ed.UngroupSelected()
			b.invalidate()
		})
	} else {
		m.Item(l.BoardCtxGroup()).Shortcut(ui.Cmd, ui.KeyG).Disabled(n < 2).OnClick(func() {
			b.ed.GroupSelected()
			b.invalidate()
		})
	}

	single := b.ed.Doc.Shapes[sel[0]]
	canEditText := n == 1 && single != nil && single.Type != doc.TypeImage && single.Type != doc.TypeDraw && single.Type != doc.TypeHighlight
	m.Item(l.BoardCtxEditText()).Shortcut(0, ui.KeyEnter).Disabled(!canEditText).OnClick(func() {
		b.ed.StartEditing(sel[0])
		b.invalidate()
	})
	isImage := n == 1 && single != nil && single.Type == doc.TypeImage
	if isImage {
		m.Item(l.BoardCtxCropImage()).OnClick(func() {
			b.ed.EnterCrop(sel[0])
			b.invalidate()
		})
		if b.ed.CanResetCrop() {
			m.Item(l.BoardCtxResetCrop()).OnClick(func() {
				b.ed.ResetCrop(sel[0])
				b.invalidate()
			})
		}
	}
	lockLabel := l.BoardCtxLock()
	if b.ed.AllSelectionLocked() {
		lockLabel = l.BoardCtxUnlock()
	}
	m.Item(lockLabel).Shortcut(ui.Cmd|ui.Shift, ui.KeyL).OnClick(func() {
		b.ed.ToggleLockSelected()
		b.invalidate()
	})
	m.Separator()
	m.Submenu(l.BoardCtxCopyAs(), func(sm *ui.Menu) {
		sm.Item("PNG").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() {
			_ = b.copyAsPNG(sel, false)
		})
		sm.Item("SVG").OnClick(func() {
			_ = b.copyAsSVG(sel, false)
		})
	})
	m.Submenu(l.BoardCtxExportAs(), func(sm *ui.Menu) {
		sm.Item(l.BoardExportPNG()).OnClick(func() {
			b.exportPNGFile(sel)
		})
		sm.Item(l.BoardExportSVG()).OnClick(func() {
			b.exportSVGFile(sel)
		})
	})
	m.Separator()

	m.Item(l.BoardZoomFitSel()).Shortcut(ui.Shift, ui.Key2).OnClick(func() {
		b.ed.ZoomToSelection()
		b.invalidate()
	})
	m.Item(l.BoardCtxSelectAll()).Shortcut(ui.Cmd, ui.KeyA).OnClick(func() {
		b.ed.SelectAll()
		b.invalidate()
	})
}
