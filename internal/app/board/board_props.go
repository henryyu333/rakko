package board

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/board/doc"
	"rakko/internal/board/editor"
	"rakko/locales"
)

type propOption struct {
	id    string
	label string
}

func (b *Feature) boardPropPanel(l locales.Messages) {
	// The fill tab is only meaningful while the selection has a fill; when
	// the selection leaves it, forget the tab the way the old view did.
	ui.Watch(func() bool {
		_ = b.uiRev.Get()
		return b.ed != nil && b.ed.PanelState().ShowFillTab
	}, func(show, _ bool) {
		if !show {
			b.propFillTab = false
		}
	})

	b.liveShow(func() bool { return b.ed != nil && b.ed.PanelState().Visible }, func() {
		card := ui.Column().Key("board-prop-panel").Style(b.live(func() s.Attr {
			p := b.ed.Palette()
			_, stacked, _ := b.boardChrome()
			reserve := float32(96)
			if stacked {
				reserve = 136
			}
			maxH := float32(596)
			if b.stageRect.H > 160 {
				maxH = max(float32(b.stageRect.H)-reserve, 220)
			}
			narrow := b.stageRect.W > 0 && b.stageRect.W < 640
			inset := float32(16)
			if narrow {
				inset = 10
			}
			_ = maxH
			return s.Of(
				s.Position(s.Absolute), s.Top(inset), s.Right(inset), s.Width(216), s.MinWidth(216),
				s.Radius(12), s.Overflow(s.Clip), s.Background(boardColor(p.Bar)),
				s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: 0, Color: s.RGBA(0, 0, 0, 0.28)}),
			)
		}))

		card.Children(func() {
			scroll := ui.ScrollView().Key("board-prop-scroll").Style(b.live(func() s.Attr {
				_, stacked, _ := b.boardChrome()
				reserve := float32(96)
				if stacked {
					reserve = 136
				}
				maxH := float32(596)
				if b.stageRect.H > 160 {
					maxH = max(float32(b.stageRect.H)-reserve, 220)
				}
				return s.Of(s.Width(s.Fill), s.MaxHeight(maxH))
			}))
			scroll.TrackScroll(b.propScroll).Children(func() {
				body := ui.Column().Key("board-prop-body").Style(b.live(func() s.Attr {
					narrow := b.stageRect.W > 0 && b.stageRect.W < 640
					gap := float32(8)
					if narrow {
						gap = 6
					}
					return s.Of(s.Width(s.Fill), s.Padding(10, 10, 10, 10), s.Gap(gap))
				}))
				body.Children(func() {
					b.liveShow(func() bool { return b.ed.PanelState().ShowColor }, func() {
						b.boardPropColorSection(l)
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowGeoShape }, func() {
						b.boardPropGeoSection(l)
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowFillStyle }, func() {
						b.boardPropSegmented(l.BoardPropFill(), "fill", []propOption{
							{"none", l.BoardPropFillNone()},
							{"semi", l.BoardPropFillSemi()},
							{"solid", l.BoardPropFillSolid()},
							{"pattern", l.BoardPropFillPattern()},
						}, func() string { return b.ed.PanelState().Fill }, func(v string) {
							b.ed.SetPropFill(v)
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowDrawProps }, func() {
						b.boardPropSegmented(l.BoardPropPen(), "pen", []propOption{
							{"normal", l.BoardPenNormal()},
							{"pen", l.BoardPenFountain()},
							{"marker", l.BoardPenMarker()},
						}, func() string { return b.ed.PanelState().PenKind }, func(v string) {
							b.ed.SetPropPenKind(v)
							b.invalidate()
						})
						penOpts := make([]propOption, len(editor.PenWidths))
						for i, w := range editor.PenWidths {
							sv := fmt.Sprintf("%.4g", w)
							penOpts[i] = propOption{sv, sv}
						}
						b.boardPropSegmented(l.BoardPropPenSize(), "penw", penOpts, func() string {
							return fmt.Sprintf("%.4g", b.ed.PanelState().PenWidth)
						}, func(v string) {
							for _, w := range editor.PenWidths {
								if fmt.Sprintf("%.4g", w) == v {
									b.ed.SetPropPenWidth(w)
									b.invalidate()
									break
								}
							}
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowEraserProps }, func() {
						b.boardPropSegmented(l.BoardPropEraserMode(), "eraser", []propOption{
							{string(editor.EraserObject), l.BoardEraserObject()},
							{string(editor.EraserPartial), l.BoardEraserPartial()},
						}, func() string { return string(b.ed.PanelState().EraserMode) }, func(v string) {
							b.ed.SetEraserMode(editor.EraserMode(v))
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowStrokeSize }, func() {
						b.boardPropSegmented(l.BoardPropWidth(), "size", []propOption{
							{"s", "S"},
							{"m", "M"},
							{"l", "L"},
							{"xl", "XL"},
						}, func() string { return b.ed.PanelState().Size }, func(v string) {
							b.ed.SetPropSize(v)
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowDash }, func() {
						b.boardPropSegmented(l.BoardPropDash(), "dash", []propOption{
							{"solid", l.BoardPropDashSolid()},
							{"dash", l.BoardPropDashDashed()},
							{"dot", l.BoardPropDashDotted()},
						}, func() string { return b.ed.PanelState().Dash }, func(v string) {
							b.ed.SetPropDash(v)
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowArrowProps }, func() {
						b.boardPropSegmented(l.BoardPropRoute(), "route", []propOption{
							{"straight", l.BoardPropRouteStraight()},
							{"curve", l.BoardPropRouteCurve()},
							{"elbow", l.BoardPropRouteElbow()},
						}, func() string { return b.ed.PanelState().ArrowRoute }, func(v string) {
							b.ed.SetPropArrowRoute(v)
							b.invalidate()
						})
						b.boardPropArrowHeadsSection(l)
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowLineSpline }, func() {
						b.boardPropSegmented(l.BoardPropSpline(), "spline", []propOption{
							{"line", l.BoardPropSplineStraight()},
							{"cubic", l.BoardPropSplineCubic()},
						}, func() string { return b.ed.PanelState().Spline }, func(v string) {
							b.ed.SetPropLineSpline(v)
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowFont }, func() {
						b.boardPropFontSection(l)
					})
					b.liveShow(func() bool { return b.ed.CanResetCrop() }, func() {
						btn := ui.Row().Key("prop-reset-crop").Style(b.live(func() s.Attr {
							p := b.ed.Palette()
							return s.Of(
								s.Width(s.Fill), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
								s.Background(boardColor(p.Background.Alpha(0.32))),
								s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
								s.Hover(s.Background(boardColor(p.BarHover))),
							)
						})).Label(l.BoardCtxResetCrop())
						btn.Children(func() {
							ui.Text(l.BoardCtxResetCrop()).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), b.live(func() s.Attr {
								return s.TextColor(boardColor(b.ed.Palette().Ink2))
							}))
						})
						btn.OnClick(func() {
							b.ed.ResetCrop()
							b.canvasFocus = false
							b.invalidate()
						})
					})
					b.liveShow(func() bool { return b.ed.PanelState().ShowOpacity }, func() {
						b.boardPropSegmented(l.BoardPropOpacity(), "op", []propOption{
							{"0.25", "25%"},
							{"0.5", "50%"},
							{"0.75", "75%"},
							{"1", "100%"},
						}, func() string { return boardOpacityID(b.ed.PanelState().Opacity) }, func(v string) {
							for _, op := range editor.Opacities {
								if boardOpacityID(op) == v {
									b.ed.SetPropOpacity(op)
									b.invalidate()
									break
								}
							}
						})
					})
				})
			})
		})
	})
}

func boardOpacityID(op float64) string {
	switch {
	case math.Abs(op-0.25) < 0.05:
		return "0.25"
	case math.Abs(op-0.5) < 0.05:
		return "0.5"
	case math.Abs(op-0.75) < 0.05:
		return "0.75"
	default:
		return "1"
	}
}

func (b *Feature) boardPropLabel(text string) {
	ui.Text(text).Style(s.SingleLine(true), s.FontSize(10.5), s.FontWeight(600), s.TextColor(func() s.Color {
		_ = b.uiRev.Get()
		return boardColor(b.ed.Palette().Ink3)
	}))
}

func (b *Feature) boardPropColorSection(l locales.Messages) {
	ui.Column().Key("prop-color-sec").Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		b.liveShow(func() bool {
			ps := b.ed.PanelState()
			return ps.ShowFillTab
		}, func() {
			ui.Row().Key("prop-color-tabs").Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				return s.Of(
					s.Width(s.Fill), s.Gap(3), s.Padding(2, 2, 2, 2), s.Radius(8),
					s.Background(boardColor(p.Background.Alpha(0.35))),
				)
			})).Children(func() {
				tabs := []struct {
					fill  bool
					label string
				}{
					{false, l.BoardPropStrokeTab()},
					{true, l.BoardPropFillTab()},
				}
				for _, tb := range tabs {
					tb := tb
					active := func() bool {
						ps := b.ed.PanelState()
						return ps.ShowFillTab && b.propFillTab == tb.fill
					}
					btn := ui.Row().Key(fmt.Sprintf("prop-tab-%v", tb.fill)).Style(b.live(func() s.Attr {
						p := b.ed.Palette()
						bg := s.Transparent
						hover := boardColor(p.BarHover)
						if active() {
							bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
						}
						return s.Of(
							s.Grow(1), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
							s.Background(bg), s.Hover(s.Background(hover)),
						)
					})).Label(tb.label)
					btn.Children(func() {
						ui.Text(tb.label).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), s.TextColor(func() s.Color {
							_ = b.uiRev.Get()
							p := b.ed.Palette()
							if active() {
								return boardColor(p.Accent)
							}
							return boardColor(p.Ink2)
						}))
					})
					btn.OnClick(func() {
						b.propFillTab = tb.fill
						b.invalidate()
					})
				}
			})
		}, func() {
			b.boardPropLabel(l.BoardPropColor())
		})

		ui.DynamicOn(func() bool {
			_ = b.uiRev.Get()
			return b.ed.PanelState().HighlightPalette
		}, func(highlight bool) {
			swatches := editor.Swatches
			cols := 8
			if highlight {
				swatches = editor.HighlightSwatches
				cols = 7
			}
			activeHex := func() string {
				ps := b.ed.PanelState()
				hex := ps.Color
				if b.propFillTab && ps.ShowFillTab {
					hex = ps.FillColor
				}
				return strings.ToUpper(hex)
			}
			ui.Column().Key("prop-swatches").Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				for row := 0; len(swatches) > row; row += cols {
					end := min(row+cols, len(swatches))
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
						for _, hex := range swatches[row:end] {
							hex := hex
							active := func() bool { return strings.ToUpper(hex) == activeHex() }
							cell := ui.Row().Key("prop-sw-" + hex).Style(b.live(func() s.Attr {
								p := b.ed.Palette()
								bw, hw := float32(0), float32(1.5)
								bc, hc := s.Transparent, boardColor(p.Ink3)
								if active() {
									bw, bc = 2, boardColor(p.Accent)
									hw, hc = 2, boardColor(p.Accent)
								}
								return s.Of(
									s.Width(21), s.Height(21), s.Radius(11), s.Align(s.Center), s.Justify(s.Center),
									s.BorderWidth(bw), s.BorderColor(bc), s.Hover(s.BorderWidth(hw), s.BorderColor(hc)),
								)
							})).Label(hex)
							cell.Children(func() {
								ui.Box().Style(
									s.Width(15), s.Height(15), s.Radius(8),
									b.live(func() s.Attr {
										p := b.ed.Palette()
										col := editor.ResolveColor(hex, p.Dark, doc.LookClean)
										if !p.Dark && strings.ToUpper(hex) == "#E8E8EA" {
											return s.Of(s.Background(boardColor(col)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)))
										}
										return s.Background(boardColor(col))
									}),
								)
							})
							cell.OnClick(func() {
								ps := b.ed.PanelState()
								if b.propFillTab && ps.ShowFillTab {
									b.ed.SetPropFillColor(hex)
								} else {
									b.ed.SetPropStroke(hex)
								}
								b.canvasFocus = false
								b.invalidate()
							})
						}
					})
				}
			})
		})
	})
}

func (b *Feature) boardPropSegmented(title, keyPrefix string, opts []propOption, active func() string, onPick func(string)) {
	b.boardPropSegmentedFit(title, keyPrefix, opts, active, onPick, 3, 10.5)
}

// boardPropSegmentedFit lets a row whose labels are longer than the equal
// widths permit (the four font names at 480px) keep its text whole.
func (b *Feature) boardPropSegmentedFit(title, keyPrefix string, opts []propOption, active func() string, onPick func(string), pad, size float32) {
	ui.Column().Key("prop-sec-"+keyPrefix).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		b.boardPropLabel(title)
		ui.Row().Key("prop-row-"+keyPrefix).Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			for _, opt := range opts {
				opt := opt
				isOn := func() bool { return opt.id == active() }
				btn := ui.Row().Key("prop-" + keyPrefix + "-" + opt.id).Style(b.live(func() s.Attr {
					p := b.ed.Palette()
					on := isOn()
					bg, hover := boardColor(p.Background.Alpha(0.28)), boardColor(p.BarHover)
					bw, bc := float32(0), s.Transparent
					if on {
						bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
						bw, bc = 0.5, boardColor(p.Accent.Alpha(0.55))
					}
					return s.Of(
						s.Grow(1), s.Height(24), s.Radius(6), s.Padding(0, pad, 0, pad), s.Align(s.Center), s.Justify(s.Center),
						s.Background(bg), s.BorderWidth(bw), s.BorderColor(bc), s.Hover(s.Background(hover)),
					)
				})).Label(opt.label)
				btn.Children(func() {
					ui.Text(opt.label).Style(s.SingleLine(true), s.FontSize(size), s.FontWeight(500), s.TextColor(func() s.Color {
						_ = b.uiRev.Get()
						p := b.ed.Palette()
						if isOn() {
							return boardColor(p.Accent)
						}
						return boardColor(p.Ink2)
					}))
				})
				btn.OnClick(func() {
					b.canvasFocus = false
					if onPick != nil {
						onPick(opt.id)
					}
				})
			}
		})
	})
}

func boardHeadLabel(l locales.Messages, head string) string {
	switch head {
	case "arrow":
		return l.BoardHeadArrow()
	case "triangle":
		return l.BoardHeadTriangle()
	case "square":
		return l.BoardHeadSquare()
	case "dot":
		return l.BoardHeadDot()
	case "diamond":
		return l.BoardHeadDiamond()
	case "inverted":
		return l.BoardHeadInverted()
	case "bar":
		return l.BoardHeadBar()
	default:
		return l.BoardHeadNone()
	}
}

func (b *Feature) boardPropGeoSection(l locales.Messages) {
	ui.Column().Key("prop-sec-geo").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		b.boardPropLabel(l.BoardPropShape())
		curLabel := func() string { return boardShapeName(l, b.ed.PanelState().Geo) }
		trigger := ui.Row().Key("prop-geo-trigger").Style(
			s.Width(s.Fill), s.Height(26), s.Padding(0, 8, 0, 8), s.Radius(7), s.Align(s.Center), s.Justify(s.SpaceBetween),
			b.live(func() s.Attr {
				p := b.ed.Palette()
				bg := p.Background.Alpha(0.32)
				if b.menuPropGeo.Peek() {
					bg = p.BarHover
				}
				return s.Of(
					s.Background(boardColor(bg)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
					s.Hover(s.Background(boardColor(p.BarHover))),
				)
			}),
		).Label(func() string {
			_ = b.uiRev.Get()
			return curLabel()
		})
		trigger.Children(func() {
			ui.Text(func() string {
				_ = b.uiRev.Get()
				return curLabel()
			}).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), b.live(func() s.Attr {
				return s.TextColor(boardColor(b.ed.Palette().Ink))
			}))
			ui.Icon(boardChevronSymbol).Style(s.Width(10), s.Height(10), b.live(func() s.Attr {
				return s.TextColor(boardColor(b.ed.Palette().Ink2))
			}))
		})
		trigger.OnClick(func() {
			b.toggleMenu(&b.propGeoMenu, b.menuPropGeo)
		})
		ui.PopoverBase(trigger, b.menuPropGeo, func(panel ui.Element) {
			panel.Style(b.live(func() s.Attr {
				p := b.ed.Palette()
				return s.Of(
					s.Padding(8), s.Radius(12), s.Overflow(s.Clip), s.Background(boardColor(p.Bar)),
					s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
					s.Shadow(s.BoxShadow{X: 0, Y: 14, Blur: 36, Spread: 0, Color: s.RGBA(0, 0, 0, 0.38)}),
				)
			}))
			panel.Children(func() {
				const cols = 3
				ui.Column().Key("prop-geo-grid").Style(s.Gap(4)).Children(func() {
					for row := 0; row < len(editor.GeoKinds); row += cols {
						end := min(row+cols, len(editor.GeoKinds))
						ui.Row().Style(s.Gap(4)).Children(func() {
							for _, kind := range editor.GeoKinds[row:end] {
								kind := kind
								label := boardShapeName(l, kind)
								active := func() bool { return b.ed.PanelState().Geo == kind }
								cell := ui.Row().Key("prop-geo-" + kind).Style(b.live(func() s.Attr {
									p := b.ed.Palette()
									bg := s.Transparent
									hover := boardColor(p.BarHover)
									if active() {
										bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
									}
									return s.Of(
										s.Width(104), s.Height(26), s.Padding(0, 7, 0, 7), s.Radius(6), s.Align(s.Center),
										s.Background(bg), s.Hover(s.Background(hover)),
									)
								})).Label(label)
								cell.Children(func() {
									ui.Text(label).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(500), s.TextColor(func() s.Color {
										_ = b.uiRev.Get()
										p := b.ed.Palette()
										if active() {
											return boardColor(p.Accent)
										}
										return boardColor(p.Ink2)
									}))
								})
								cell.OnClick(func() {
									b.ed.SetPropGeo(kind)
									b.setMenu(&b.propGeoMenu, b.menuPropGeo, false)
									b.invalidate()
								})
							}
						})
					}
				})
			})
		}, ui.Placement{Side: ui.SideLeft, Align: s.Center, Offset: 8})
	})
}

func (b *Feature) boardPropArrowHeadsSection(l locales.Messages) {
	ui.Column().Key("prop-sec-heads").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		b.boardPropLabel(l.BoardPropHeads())
		ui.Row().Key("prop-heads-row").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			b.boardPropHeadBtn(l, "start", l.BoardPropHeadStart(), b.menuHeadFrom, func(h string) {
				b.ed.SetPropArrowHeads(h, "")
				b.invalidate()
			})
			b.boardPropHeadBtn(l, "end", l.BoardPropHeadEnd(), b.menuHeadTo, func(h string) {
				b.ed.SetPropArrowHeads("", h)
				b.invalidate()
			})
		})
	})
}

func (b *Feature) boardPropHeadBtn(l locales.Messages, which, prefix string, open *ui.Signal[bool], onPick func(string)) {
	curHead := func() string {
		ps := b.ed.PanelState()
		if which == "start" {
			return ps.HeadStart
		}
		return ps.HeadEnd
	}
	text := func() string { return prefix + ": " + boardHeadLabel(l, curHead()) }
	btn := ui.Row().Key("prop-head-"+which).Style(
		s.Grow(1), s.Height(25), s.Padding(0, 6, 0, 6), s.Radius(6), s.Align(s.Center), s.Justify(s.SpaceBetween),
		b.live(func() s.Attr {
			p := b.ed.Palette()
			bg := p.Background.Alpha(0.32)
			if open.Peek() {
				bg = p.BarHover
			}
			return s.Of(
				s.Background(boardColor(bg)), s.BorderWidth(0.5), s.BorderColor(boardColor(p.Edge)),
				s.Hover(s.Background(boardColor(p.BarHover))),
			)
		}),
	).Label(func() string {
		_ = b.uiRev.Get()
		return text()
	})
	btn.Children(func() {
		ui.Text(func() string {
			_ = b.uiRev.Get()
			return text()
		}).Style(s.SingleLine(true), s.FontSize(10.5), s.FontWeight(500), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink2))
		}))
		ui.Icon(boardChevronSymbol).Style(s.Width(9), s.Height(9), b.live(func() s.Attr {
			return s.TextColor(boardColor(b.ed.Palette().Ink3))
		}))
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		head := curHead()
		for _, h := range editor.ArrowHeads {
			h := h
			m.Item(boardHeadLabel(l, h)).Checked(head == h).OnClick(func() {
				onPick(h)
			})
		}
	}, b.boardPopoverMenuOpts(ui.SideLeft, s.Center, open, 4))
}

func (b *Feature) boardPropFontSection(l locales.Messages) {
	b.boardPropSegmentedFit(l.BoardPropFont(), "font", []propOption{
		{"sketch", l.BoardPropFontSketch()},
		{"sans", l.BoardPropFontSans()},
		{"serif", l.BoardPropFontSerif()},
		{"mono", l.BoardPropFontMono()},
	}, func() string { return b.ed.PanelState().Font }, func(v string) {
		b.ed.SetPropFont(v)
		b.invalidate()
	}, 1, 10)

	sizeOpts := make([]propOption, len(editor.FontSizes))
	for i, sz := range editor.FontSizes {
		sv := fmt.Sprintf("%d", sz)
		sizeOpts[i] = propOption{sv, sv}
	}
	b.boardPropSegmented(l.BoardPropFontSize(), "fsize", sizeOpts, func() string {
		return fmt.Sprintf("%d", b.ed.PanelState().FontSize)
	}, func(v string) {
		for _, sz := range editor.FontSizes {
			if fmt.Sprintf("%d", sz) == v {
				b.ed.SetPropFontSize(sz)
				b.invalidate()
				break
			}
		}
	})

	ui.Column().Key("prop-sec-textfmt").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		b.boardPropLabel(l.BoardPropText())
		ui.Row().Key("prop-textfmt-row").Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			toggles := []struct {
				id     string
				label  string
				icon   *ui.SVG
				active func() bool
				act    func()
			}{
				{"b", l.BoardPropBold(), boardBoldSymbol, func() bool { return b.ed.PanelState().Bold }, func() { b.ed.TogglePropBold(); b.invalidate() }},
				{"i", l.BoardPropItalic(), boardItalicSymbol, func() bool { return b.ed.PanelState().Italic }, func() { b.ed.TogglePropItalic(); b.invalidate() }},
				{"u", l.BoardPropUnderline(), boardUnderlineSymbol, func() bool { return b.ed.PanelState().Underline }, func() { b.ed.TogglePropUnderline(); b.invalidate() }},
			}
			for _, tg := range toggles {
				tg := tg
				btn := b.boardPropToggleBtn("prop-fmt-"+tg.id, tg.label, tg.active)
				btn.Children(func() {
					ui.Icon(tg.icon).Style(b.live(func() s.Attr {
						p := b.ed.Palette()
						col := p.Ink2
						if tg.active() {
							col = p.Accent
						}
						return s.Of(s.Width(13), s.Height(13), s.TextColor(boardColor(col)))
					}))
				})
				btn.OnClick(func() {
					b.canvasFocus = false
					tg.act()
				})
			}
			b.liveShow(func() bool { return b.ed.PanelState().ShowAlign }, func() {
				aligns := []struct {
					id    string
					label string
					icon  *ui.SVG
				}{
					{"left", l.BoardPropAlignLeft(), boardAlignLeftSymbol},
					{"center", l.BoardPropAlignCenter(), boardAlignCenterSymbol},
					{"right", l.BoardPropAlignRight(), boardAlignRightSymbol},
				}
				for _, al := range aligns {
					al := al
					isOn := func() bool { return b.ed.PanelState().Align == al.id }
					btn := b.boardPropToggleBtn("prop-align-"+al.id, al.label, isOn)
					btn.Children(func() {
						ui.Icon(al.icon).Style(b.live(func() s.Attr {
							p := b.ed.Palette()
							col := p.Ink2
							if isOn() {
								col = p.Accent
							}
							return s.Of(s.Width(13), s.Height(13), s.TextColor(boardColor(col)))
						}))
					})
					btn.OnClick(func() {
						b.ed.SetPropAlign(al.id)
						b.canvasFocus = false
						b.invalidate()
					})
				}
			})
		})
	})

	b.liveShow(func() bool { return b.ed.PanelState().ShowVAlign }, func() {
		b.boardPropSegmented(l.BoardPropLabelPos(), "valign", []propOption{
			{"top", "T"},
			{"middle", "M"},
			{"bottom", "B"},
		}, func() string { return b.ed.PanelState().VAlign }, func(v string) {
			b.ed.SetPropVAlign(v)
			b.invalidate()
		})
	})
}

func (b *Feature) boardPropToggleBtn(key, label string, active func() bool) ui.Element {
	btn := ui.Row().Key(key).Style(b.live(func() s.Attr {
		p := b.ed.Palette()
		on := active()
		bg, hover := boardColor(p.Background.Alpha(0.28)), boardColor(p.BarHover)
		bw, bc := float32(0), s.Transparent
		if on {
			bg, hover = boardColor(p.AccentFill), boardColor(p.AccentFill)
			bw, bc = 0.5, boardColor(p.Accent.Alpha(0.55))
		}
		return s.Of(
			s.Grow(1), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.BorderWidth(bw), s.BorderColor(bc), s.Hover(s.Background(hover)),
		)
	})).Label(label).Tooltip(label)
	return btn
}
