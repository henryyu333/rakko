package shell

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	apptray "rakko/internal/app/tray"
	"rakko/internal/l10n"
	"rakko/internal/paint"
)

// panelStage is what the root zone draws under its backdrop: nothing (the
// resting notch or idle island capsule), the closed peek content, or the
// expanded panel. Only a real change of content remounts a stage; geometry,
// opacity, hit-test and text changes stay in bindings inside it.
type panelStage int

const (
	panelStageNone panelStage = iota
	panelStagePeek
	panelStageExpanded
)

func (a *rakko) panelStageOf(g panelGeom) panelStage {
	if g.expanded {
		return panelStageExpanded
	}
	if g.closing || !g.peeked {
		return panelStageNone
	}
	return panelStagePeek
}

func (a *rakko) view() { a.panelView() }

// panelView is the mounted panel root. It runs once; all later changes come
// from the signal bindings and the official animated values below.
func (a *rakko) panelView() {
	c := ui.Current()
	c.SetTheme(panelTheme)
	c.Root().Style(s.Background(s.Transparent))
	a.ensurePanelRuntime()
	a.panelD = panelDerived{over: a.panelOver, warmShown: a.warmShown}
	a.panelCh = a.newPanelChannels()

	var geom *ui.Memo[panelGeom]

	zone := ui.Column().Key("panel-root").Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Overflow(s.Clip))
	zone.Draw(func(p *ui.Painter, r ui.Rect) {
		a.drawPanelRoot(p, r, geom.Peek())
	})
	zone.OnDataDrop(apptray.DropOptions, func(drop transfer.Drop) {
		a.panelOver = false
		a.panelDragOffer = transfer.Offer{}
		if a.ownDrag {
			a.invalidatePanelView()
			return
		}
		a.trayFeature().MarkDropConsumed()
		if !a.HomeTakesNoDrop() {
			a.trayFeature().AcceptDrop(drop.Data)
		}
		if !a.visible {
			a.show(false)
		}
		a.invalidatePanelView()
	})
	zone.OnDataDragOver(func(o transfer.Offer, ov bool) {
		a.panelOver = ov && !a.ownDrag
		if a.panelOver {
			a.panelDragOffer = o
		} else {
			a.panelDragOffer = transfer.Offer{}
		}
		a.invalidatePanelView()
	})
	// Esc and ⌘Q live on the retained root for its whole life. Page-local
	// shortcuts (⏎/⌘1..9 on the clipboard page, ⌘C on the tray page) are
	// registered only while their page is current, as before.
	ui.Shortcut(0, ui.KeyEscape, func() { a.escape() })
	ui.Shortcut(ui.Cmd, ui.KeyQ, func() { mygo.App.Quit() })

	// The frame clock runs the shell's state step only while something is
	// actually moving or settling, and stops at rest.
	a.panelLoop = ui.OnFrame(func(f ui.Frame) bool {
		a.stepPanel(f.Now)
		a.bumpPanelEpoch()
		return a.panelBusy(f.Now)
	})

	// Every Handler/Host notification bumps panelRev and runs one step here
	// (in the window's context, before the next frame lays out). It never
	// rebuilds the root; it only updates fields and channels and publishes
	// the epoch binding.
	ui.Watch(func() int { return a.panelRev.Get() }, func(_, _ int) {
		a.stepPanel(c.Now())
		a.bumpPanelEpoch()
		if a.panelBusy(c.Now()) {
			a.panelLoop.Start()
		}
	})

	geom = ui.NewMemo(func() panelGeom { return a.computePanelGeom(c) })

	c.Root().Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		if g.blank {
			return s.Opacity(0)
		}
		return s.Opacity(1)
	}))

	ui.AfterFrame(func() {
		a.commitPanelFrame(geom.Peek(), c, zone)
		a.observePageBlocks(geom.Peek())
	})
	ui.Effect(func() {
		_ = geom.Get()
		zone.Repaint()
	})

	zone.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			if !a.visible {
				return "hidden"
			}
			switch a.tab {
			case pageClipboard:
				return "clip"
			case pageTray:
				return "tray"
			default:
				return "other"
			}
		}, func(scope string) {
			switch scope {
			case "clip":
				ui.Shortcut(0, ui.KeyEnter, func() {
					if a.visible && a.tab == pageClipboard {
						a.pasteClipSelection()
					}
				})
				for i, key := range clipShortcutKeys {
					n, key := i+1, key
					ui.Shortcut(ui.Cmd, key, func() {
						if a.visible && a.tab == pageClipboard {
							a.pasteClipIndex(n)
						}
					})
				}
			case "tray":
				ui.Shortcut(ui.Cmd, ui.KeyC, func() {
					if a.visible && a.tab == pageTray {
						a.copyTrayImage()
					}
				})
			}
		})
		ui.DynamicOn(func() panelStage { return a.panelStageOf(geom.Get()) }, func(st panelStage) {
			switch st {
			case panelStageExpanded:
				a.buildPanelExpanded(geom)
			case panelStagePeek:
				a.buildPanelPeek(geom)
			}
		})
	})
}

// drawPanelRoot paints the shell shape for the geometry of this frame.
func (a *rakko) drawPanelRoot(p *ui.Painter, r ui.Rect, g panelGeom) {
	if g.nativeShell {
		return
	}
	shellW, shellH, top, corner, shift, shake := g.shellW, g.shellH, g.top, g.corner, g.shift, g.shakeX
	x0 := (r.W-shellW)/2 + shift + a.appSwitchOffset()
	x1 := x0 + shellW
	y0, y1 := top, top+shellH
	var path ui.Path
	if a.island {
		islandPath(&path, x0+shake, y0, x1+shake, y1, min(shellH/2, corner))
		p.FillPath(&path, surface)
		if (g.expanded || g.openK > 0.3) && !a.reduceTrans {
			radius := min(shellH/2, corner)
			paint.GlassPane(p, ui.Rect{X: x0 + shake, Y: y0, W: shellW, H: shellH}, radius, [4]float32{radius, radius, radius, radius})
		}
		return
	}
	ear := float32(earR)
	if g.askUp {
		ear = 9
	}
	botR := min(shellH/2, corner)
	path.MoveTo(x0-ear+shake, y0)
	path.QuadTo(x0+shake, y0, x0+shake, y0+ear)
	glassy := g.expanded || g.openK > 0.3
	path.LineTo(x0+shake, y1-botR)
	path.QuadTo(x0+shake, y1, x0+shake+botR, y1)
	path.LineTo(x1-botR+shake, y1)
	path.QuadTo(x1+shake, y1, x1+shake, y1-botR)
	path.LineTo(x1+shake, y0+ear)
	path.QuadTo(x1+shake, y0, x1+ear+shake, y0)
	path.Close()
	a.panelFill(p, &path, ui.Rect{X: x0 + shake, Y: y0, W: shellW, H: shellH}, botR, glassy)
}

// buildPanelExpanded mounts the expanded shell's stable chrome: the clipped
// content block and the hanging results/nav row. The clip, frame, home wrap,
// page host and hang stay mounted across animation frames and state updates.
func (a *rakko) buildPanelExpanded(geom *ui.Memo[panelGeom]) {
	clip := ui.Column().Key("panel-clip").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		botR := min(g.shellH/2, g.corner)
		attrs := []s.Attr{s.Width(g.shellW), s.Height(g.shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(g.top, 0, 0, 0), s.Translate(g.shift, 0)}
		if g.island {
			attrs = append(attrs, s.Radius(botR))
		} else {
			attrs = append(attrs, s.Radius(0, 0, botR, botR))
		}
		return s.Of(attrs...)
	}))
	clip.Children(func() {
		outer := ui.Column().Key("panel-frame").Style(s.Dynamic(func() s.Attr {
			g := geom.Get()
			attrs := []s.Attr{s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(g.contentH), s.Align(s.Center), s.Opacity(g.reveal)}
			if g.up {
				attrs = append(attrs, s.Bottom(0))
			} else {
				attrs = append(attrs, s.Top(0))
			}
			return s.Of(attrs...)
		}))
		outer.Children(func() {
			ui.DynamicOn(func() bool { _ = a.panelEpoch.Get(); return a.snap.panel || a.snap.drawn }, func(snap bool) {
				if snap {
					ui.Column().Key("panel").Style(s.Width(snapW), s.Height(snapH)).Children(func() { a.snapView() })
					return
				}
				// Home bar: present while the level is the search bar or its
				// spring is still fading it out.
				ui.Show(func() bool {
					g := geom.Get()
					_ = a.panelEpoch.Get()
					return g.homeOp > 0.001 || a.currentLevel() == 1
				}, func() {
					home := ui.Column().Key("home-wrap").Style(s.Dynamic(func() s.Attr {
						g := geom.Get()
						return s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Align(s.Center), s.Opacity(max(g.homeOp, 0)))
					})).IgnoreInput(func() bool { return geom.Get().homeOp < 0.5 })
					home.Children(func() { a.buildHomeBar(geom) })
				})
				// Page content: mounted while level 2 is the target or the
				// departing level spring still has it on screen.
				ui.Show(func() bool {
					g := geom.Get()
					_ = a.panelEpoch.Get()
					return a.currentLevel() == 2 || g.levelK > 0.001
				}, func() {
					inner := ui.Column().Key("panel").Style(s.Dynamic(func() s.Attr {
						g := geom.Get()
						attrs := []s.Attr{s.Width(a.pageShellW()), s.Height(a.pageShellH()), s.Opacity(g.levelK)}
						if g.up {
							attrs = append(attrs, s.NoShrink(true))
						}
						if !a.panelReduce() && g.scale != 1 {
							originY := float32(0)
							if g.up {
								originY = g.contentH / a.pageShellH()
							}
							attrs = append(attrs, s.Origin(0.5, originY), s.Scale(g.scale))
						}
						return s.Of(attrs...)
					})).IgnoreInput(func() bool { return geom.Get().levelK < 0.5 })
					inner.Children(func() {
						a.buildBandRow()
						a.buildTabBody(geom)
						ui.DynamicOn(func() pageID {
							_ = a.panelEpoch.Get()
							return a.currentPage().id()
						}, func(pageID) {
							if o, ok := a.currentPage().(pageOverlay); ok {
								o.overlay(true)
							}
						})
					})
				})
			})
		})
	})
	// Hang: results sheet and page capsule hang under the shell on its axis,
	// outside the shell's clip so they stay visible and reachable.
	hang := ui.Column().Key("hang").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		return s.Of(s.Position(s.Absolute), s.Top(g.top), s.Left(0), s.Right(0), s.Align(s.Center))
	})).PassThrough(true)
	hang.Children(func() {
		box := ui.Box().Key("hang-box").Style(s.Dynamic(func() s.Attr {
			g := geom.Get()
			return s.Of(s.Width(g.shellW), s.Height(g.nav.Y+g.nav.H), s.Translate(g.shift, 0))
		})).PassThrough(true)
		box.Children(func() {
			ui.Show(func() bool {
				g := geom.Get()
				return g.results.H > 0.5 && g.hasQuery
			}, func() { a.buildResultsView(geom) })
			ui.Show(func() bool { return geom.Get().navK > 0.01 }, func() { a.buildNavView(geom) })
		})
	})
}

func (a *rakko) panelReduce() bool {
	if c := ui.Current(); c != nil {
		return c.Preferences().ReduceMotion
	}
	return false
}

// buildTabBody is the area under the band: the drop zone / OCR card replace
// the page whole as transient content, otherwise the page switch lives in a
// retained host.
func (a *rakko) buildTabBody(geom *ui.Memo[panelGeom]) {
	body := ui.Column().Key("sheet-body").Style(s.Dynamic(func() s.Attr {
		_ = a.panelEpoch.Get()
		return s.Of(s.Width(a.pageShellW()), s.Height(a.pageShellH()-bandH), s.Padding(0, sheetPadX, sheetPadBottom, sheetPadX))
	}))
	body.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			_ = a.trayFeature().DropContentRev()
			switch {
			case a.trayFeature().ZoneOn() && len(a.trayFeature().DropFiles()) > 0:
				return "zone"
			case a.ocrSheetUp():
				return "ocr"
			case a.trayFeature().AwaitingHoverOffer(time.Now()):
				return "wait"
			}
			return "page"
		}, func(mode string) {
			switch mode {
			case "zone":
				a.dropFrame(a.trayFeature().DropFiles(), a.trayFeature().DropClass())
			case "ocr":
				a.sheetFrame(func() { a.dropBar(l10n.Loc().DropOcrTitle(), "", "") },
					func() { a.capture.SheetStage() })
			case "wait":
				c := ui.Current()
				wait := a.trayFeature().HoverWaitUntil().Sub(c.Now())
				if wait < time.Millisecond {
					wait = time.Millisecond
				}
				c.After(wait, func() { a.invalidatePanelView() })
				ui.Box()
			default:
				a.buildPageStack(geom)
			}
		})
		a.buildToastLayer(geom)
	})
}

// buildPageStack keeps the outgoing picture, the incoming page and the warm
// layer as separate keyed slots; a switch replaces only the slots whose page
// identity changed.
func (a *rakko) buildPageStack(geom *ui.Memo[panelGeom]) {
	box := ui.Column().Key("page-switch").Style(s.Dynamic(func() s.Attr {
		_ = a.panelEpoch.Get()
		p := a.currentPage()
		return s.Of(s.Width(pageBoxW(p)), s.Height(pageBodyHeight(p)))
	}))
	box.Children(func() {
		// Warm layer: drawn faintly under the visible content and never
		// taking input; one frame at a time.
		ui.Show(func() bool {
			g := geom.Get()
			_ = a.panelEpoch.Get()
			return a.warmLayerID() != "" && !g.snap
		}, func() {
			ui.DynamicOn(func() pageID { _ = a.panelEpoch.Get(); return a.warmLayerID() }, func(id pageID) {
				p := a.page(id)
				if p == nil || !p.enabled() {
					return
				}
				top, h := float32(pageActionH+pageActionsGap), pageContentHeight(p)
				if pageBleeds(p) {
					top, h = 0, pageBodyHeight(p)
				}
				warm := ui.Column().Key("warm-"+string(id)).Style(s.Position(s.Absolute), s.Left(0), s.Top(top), s.Width(pageBoxW(p)), s.Height(h), s.Opacity(pageWarmOpacity)).IgnoreInput(true).AccessHidden(true)
				warm.Children(func() { p.body(false, false) })
			})
		})

		// Outgoing page picture during the first half of a switch.
		ui.Show(func() bool {
			g := geom.Get()
			_ = a.panelEpoch.Get()
			return g.tabPhase < 1 && a.tabFrom != "" && a.tabFrom != a.tab && !g.snap
		}, func() {
			ui.DynamicOn(func() pageID { _ = a.panelEpoch.Get(); return a.tabFrom }, func(id pageID) {
				p := a.page(id)
				if p == nil || !p.enabled() {
					return
				}
				frame := ui.Column().Key("frame-out").Style(s.Dynamic(func() s.Attr {
					g := geom.Get()
					t := g.tabPhase
					outK, _ := switchOpacities(t)
					op := a.tabOutK * outK
					left := a.tabOutShift * (1 - min(t/tabOutShare, 1))
					return s.Of(s.Position(s.Absolute), s.Top(0), s.Left(left), s.Width(pageBoxW(p)), s.Height(pageBodyHeight(p)), s.Opacity(op))
				})).IgnoreInput(true).AccessHidden(true)
				frame.Children(func() { a.buildPageBlock(p, false, opRef(geom, p)) })
			})
		})

		// Current page: one keyed slot; its internal controls stay mounted
		// across geometry, hover, press, selection and data updates.
		ui.DynamicOn(func() pageID { _ = a.panelEpoch.Get(); return a.currentPage().id() }, func(id pageID) {
			p := a.currentPage()
			if p == nil {
				return
			}
			frame := ui.Column().Key("frame").Style(s.Dynamic(func() s.Attr {
				g := geom.Get()
				t := g.tabPhase
				_, inK := switchOpacities(t)
				dir := g.tabDir
				if dir == 0 {
					dir = 1
				}
				op := inK
				if t < tabInShare {
					op = max(op, pageWarmOpacity*(1-t/tabInShare))
				}
				shift := tabShift * dir * (1 - inK)
				return s.Of(s.Position(s.Absolute), s.Top(0), s.Left(shift), s.Width(pageBoxW(p)), s.Height(pageBodyHeight(p)), s.Opacity(op))
			}))
			frame.Children(func() { a.buildPageBlock(p, true, opRef(geom, p)) })
		})
		// A plain box takes the hit chain in the switch's first phase so the
		// unseen outgoing/incoming pictures cannot take clicks.
		ui.Show(func() bool {
			g := geom.Get()
			_ = a.panelEpoch.Get()
			return g.tabPhase < tabInShare && a.tabAt != time.Time{} && !g.snap
		}, func() {
			ui.Box().Key("page-shield").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).OnClick(func() {})
		})
	})
}

func (a *rakko) warmLayerID() pageID {
	if a.warming != "" {
		return a.warming
	}
	return a.warmShown
}

// observePageBlocks fires the frame-observation seams with what the page
// switch drew this frame, mirroring the old per-frame view. Seams are nil in
// production.
func (a *rakko) observePageBlocks(g panelGeom) {
	onSwitch, onBlock := a.seam().OnPageSwitch, a.seam().OnPageBlock
	if onSwitch == nil && onBlock == nil {
		return
	}
	if !g.expanded || g.snap || a.trayFeature().ZoneOn() && len(a.trayFeature().DropFiles()) > 0 || a.ocrSheetUp() || a.trayFeature().AwaitingHoverOffer(time.Now()) {
		return
	}
	if onSwitch != nil {
		onSwitch(a)
	}
	if onBlock == nil {
		return
	}
	if g.tabPhase < 1 && a.tabFrom != "" && a.tabFrom != a.tab {
		if p := a.page(a.tabFrom); p != nil && p.enabled() {
			outK, _ := switchOpacities(g.tabPhase)
			op := a.tabOutK * outK
			left := a.tabOutShift * (1 - min(g.tabPhase/tabOutShare, 1))
			if op > 0.001 {
				onBlock(a, p.id(), false, op, left)
			}
		}
	}
	cur := a.currentPage()
	if cur != nil {
		_, inK := switchOpacities(g.tabPhase)
		op := inK
		if g.tabPhase < tabInShare {
			op = max(op, pageWarmOpacity*(1-g.tabPhase/tabInShare))
		}
		dir := g.tabDir
		if dir == 0 {
			dir = 1
		}
		shift := tabShift * dir * (1 - inK)
		onBlock(a, cur.id(), true, op, shift)
	}
}

type opRefFn func() (opacity, left float32)

func opRef(geom *ui.Memo[panelGeom], p panelPage) opRefFn {
	return func() (float32, float32) {
		g := geom.Get()
		if g.tabPhase >= 1 {
			return 1, 0
		}
		_, inK := switchOpacities(g.tabPhase)
		dir := g.tabDir
		if dir == 0 {
			dir = 1
		}
		return inK, tabShift * dir * (1 - inK)
	}
}

type pageContentKey interface {
	contentKey() string
}

// mountPageBody runs a page's body, keyed by its own semantic content for
// pages whose visible arrangement changes outside a page switch.
func (a *rakko) mountPageBody(p panelPage, live bool) {
	if ck, ok := p.(pageContentKey); ok {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			return ck.contentKey()
		}, func(string) {
			p.body(false, live)
		})
		return
	}
	p.body(false, live)
}

func (a *rakko) buildPageBlock(p panelPage, live bool, op opRefFn) {
	_ = op
	block := ui.Column().Key("block").Style(s.Dynamic(func() s.Attr {
		_ = a.panelEpoch.Get()
		return s.Of(s.Width(pageBoxW(p)), s.Height(pageBodyHeight(p)))
	}))
	block.Children(func() {
		if pageBleeds(p) {
			ui.Column().Key("page-content").Style(s.Dynamic(func() s.Attr {
				_ = a.panelEpoch.Get()
				return s.Of(s.Width(pageBoxW(p)), s.Height(pageBodyHeight(p)), s.Overflow(s.Clip))
			})).Children(func() {
				a.mountPageBody(p, live)
			})
			return
		}
		a.buildPageActions(p, live)
		ui.Box().Key("page-gap").Style(s.Height(pageActionsGap))
		ui.Column().Key("page-content").Style(s.Dynamic(func() s.Attr {
			_ = a.panelEpoch.Get()
			return s.Of(s.Width(pageBoxW(p)), s.Height(pageContentHeight(p)), s.Overflow(s.Clip))
		})).Children(func() {
			a.mountPageBody(p, live)
		})
	})
}

func (a *rakko) buildPageActions(p panelPage, live bool) {
	row := ui.Row().Key("page-actions-row").Style(s.Height(pageActionH), s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.Justify(s.End))
	row.Children(func() {
		now := ui.Row().Key("page-actions").Style(s.Height(pageActionH), s.Gap(4), s.Align(s.Center))
		now.Children(func() {
			for _, e := range p.actions() {
				_ = e
			}
		})
	})
}

// buildBandRow paints the 32pt band: live activity chips and the running
// clock. The chip set is rebuilt only when the set of activities changes;
// its measurements are committed after layout as before.
func (a *rakko) buildBandRow() {
	if a.bandBuilt() {
		// The band is only mounted once per expanded stage.
	}
	row := ui.Row().Key("band").Style(s.Height(bandH), s.Width(s.Fill), s.Padding(0, sheetPadX, 0, sheetPadX), s.Align(s.Center))
	var hits []ui.Element
	addHit := func(e ui.Element) { hits = append(hits, e) }
	addChip := func(i int, act liveActivity) {
		slot := ui.Column().Key(fmt.Sprintf("band-chip-%d-%T", i, act)).Style(s.Align(s.Center), s.NoShrink(true))
		slot.Children(func() {
			ui.DynamicOn(func() string {
				_ = a.panelEpoch.Get()
				return a.activityChipSignature(act)
			}, func(string) { act.chip() })
		})
		addHit(slot)
	}
	row.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.panelEpoch.Get()
			return a.bandSignature()
		}, func(string) {
			hits = hits[:0]
			acts := a.liveActivities()
			leftIdx, _ := a.clockBandSplit(acts)
			left := ui.Row().Key("band-left").Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Center))
			left.Children(func() {
				switch {
				case leftIdx >= 0:
					addChip(leftIdx, acts[leftIdx])
				case a.tab == pageHome && a.playerWidget() != nil && a.playerWidget().HasTrack():
					ui.Text(func() string {
						_ = a.panelEpoch.Get()
						return homeClockText(l10n.TLoc(), time.Now())
					}).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(ink2))
				}
			})
			if a.notchW > 0 && !a.island {
				ui.Box().Key("band-housing").Style(s.Width(float32(a.notchW+2*6)), s.NoShrink(true))
			}
			ui.Row().Key("band-right").Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				for i, act := range acts {
					if i == leftIdx {
						continue
					}
					addChip(i, act)
				}
			})
		})
	})
	ui.AfterFrame(func() { a.bandMeasure(row.Bounds(), hits) })
}

func (a *rakko) bandBuilt() bool { return false }

func (a *rakko) bandSignature() string {
	acts := a.liveActivities()
	sig := fmt.Sprintf("%s", a.tab)
	for _, act := range acts {
		sig += "|" + fmt.Sprintf("%T", act) + fmt.Sprintf("%v", act.live())
	}
	return sig
}

// activityChipSignature names one activity chip's visible snapshot. The
// band keeps every slot mounted; only a chip whose own snapshot changed is
// rebuilt when the panel epoch publishes new state.
func (a *rakko) activityChipSignature(act liveActivity) string {
	switch m := act.(type) {
	case nowPlayingModule:
		if st, ok := m.m.Track(); ok {
			return fmt.Sprintf("np|%s|%s|%v", st.Title, st.Artist, st.Playing)
		}
		return "np|none"
	case downloadsModule:
		p := m.m.Progress()
		return fmt.Sprintf("dl|%s|%d|%d|%v|%d", p.File.Name, p.File.Done, p.File.Total, p.File.Rate, p.Count)
	case timerChip:
		return "timer|" + m.m.TimerChipKey()
	case stopwatchChip:
		return "watch|" + m.m.WatchChipKey()
	case fileopsModule:
		// Fileops' chip owns a signal and updates its contents in place.
		return "conv"
	}
	return fmt.Sprintf("%T|%v", act, act.live())
}

// buildToasts is the retained transient pill stack.
func (a *rakko) buildToastLayer(geom *ui.Memo[panelGeom]) {
	stack := ui.Column().Key("toasts").Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(10), s.Align(s.Center), s.Gap(6)).PassThrough(true)
	stack.Children(func() {
		ui.Show(func() bool {
			_ = a.panelEpoch.Get()
			_ = geom.Get()
			return a.statusVisible()
		}, func() { a.buildStatusToast(geom) })
		if a.updateF != nil {
			ui.DynamicOn(func() string { _ = a.panelEpoch.Get(); return a.updateF.Status() }, func(note string) {
				if note != "" {
					a.updatePill(note)
				}
			})
		}
		if a.fileops != nil {
			a.fileops.RenameUndoPill()
		}
		ui.Show(func() bool {
			g := geom.Get()
			_ = a.panelEpoch.Get()
			over := a.panelOver
			return (over || (a.dragging && !a.ownDrag)) && !a.trayFeature().ZoneOn() &&
				!a.trayFeature().AwaitingHoverOffer(time.Now()) && a.tab != pageTools && !a.HomeTakesNoDrop() && !g.snap
		}, func() {
			a.pill("drop", l10n.Loc().DropRelease(), false)
		})
	})
}

func (a *rakko) buildHomeBar(geom *ui.Memo[panelGeom]) {
	// Width is bound to the drawn bar width so the search bar widens and
	// narrows with its spring without remounting the text input.
	a.homeBarLive(geom)
}

// buildResultsView is replaced by the retained results builder below.
func (a *rakko) buildResultsView(geom *ui.Memo[panelGeom]) {
	a.resultsViewLive(geom)
}

func (a *rakko) buildNavView(geom *ui.Memo[panelGeom]) {
	a.navViewLive(geom)
}

// buildPanelPeek mounts the closed peek layer. The content kind switches
// only when the kind actually changes; the shell clip and fade follow the
// geometry bindings.
func (a *rakko) buildPanelPeek(geom *ui.Memo[panelGeom]) {
	keyFn := func() string {
		g := geom.Get()
		_ = a.panelEpoch.Get()
		d := &a.panelD
		switch g.peekKind {
		case peekLiveWings, peekLiveCapsule:
			ev := d.liveEv
			if d.liveOK || g.peekKind == peekLiveCapsule {
				card, size := "", ""
				if ev.card != nil {
					card = fmt.Sprintf("%p", ev.card)
					w, h := ev.card.Size()
					size = fmt.Sprintf("%.1fx%.1f", w, h)
				}
				return fmt.Sprintf("%d|%d|%s|%d|%v|%v|%s|%s", g.peekKind, ev.kind, ev.label, ev.pct, ev.levels, ev.paths, card, size)
			}
		case peekWings:
			if np := a.playerWidget(); np != nil {
				if st, ok := np.Track(); ok {
					return fmt.Sprintf("wings|%s|%s|%v", st.Title, st.Artist, st.Playing)
				}
			}
		case peekApps:
			return fmt.Sprintf("apps|%v|%v", a.appsOn(), a.appSwitch().DrawOffset())
		}
		return fmt.Sprintf("%d|%v", g.peekKind, a.fb.text) // capsule follows its words
	}
	ui.DynamicOn(keyFn, func(string) {
		g := geom.Peek()
		if a.fb.retracting && !a.peeking && !(a.dragging && !a.ownDrag) {
			return
		}
		a.buildPeekKind(geom, g.peekKind)
	})
}

// buildPeekKind builds one peek content variant; its outer clip follows the
// animated shell size and fade every frame through bindings.
func (a *rakko) buildPeekKind(geom *ui.Memo[panelGeom], kind peekKind) {
	g := geom.Peek()
	now := ui.Current().Now()
	_ = a.panelOver
	folding := a.panelD.peekFolding
	_ = g
	switch kind {
	case peekCapsule:
		a.buildCapsuleView(geom)
		return
	case peekLiveWings:
		if !a.panelD.liveOK {
			return
		}
		pw, ph := a.liveShape(a.panelD.liveEv)
		a.peekClip(geom, "live-clip", true, func() { a.liveView(pw, ph, 1, a.panelD.liveEv) })
		return
	case peekLiveCapsule:
		if !a.panelD.liveOK {
			return
		}
		ev := a.panelD.liveEv
		w, h := a.liveShape(ev)
		if ev.card != nil && (ev.kind == liveAgentAsk || ev.kind == liveAgentDone) {
			// The card lays itself out in the full shell at its final size.
			// Do not put it in the bottom-justified clip used for one-line
			// capsules: on Windows that drew only the shell, with the card
			// content missing. The centered peek clip draws it correctly.
			a.peekClip(geom, "live-capsule", true, func() { a.liveRetainedView(w, h, ev) })
			return
		}
		justify := s.End
		if a.island {
			justify = s.Center
		}
		if ev.kind == liveAgentAsk {
			justify = s.Start
		}
		a.liveClip(geom, justify, func() { a.liveRetainedView(w, h, ev) })
		return
	case peekAlarm:
		if !a.clockAlarmUp(now) {
			return
		}
		pw, ph := a.timerAlarmSize()
		a.peekClip(geom, "alarm-clip", true, func() { a.timerAlarmView(pw, ph, 1) })
		return
	case peekTimerWings:
		if !a.timerWingsShown() {
			return
		}
		pw, ph := a.timerWingsSize()
		a.peekClip(geom, "timer-clip", true, func() { a.timerWings(pw, ph, 1) })
		return
	case peekSysmonWings:
		if !a.sysmonWingsUp() {
			return
		}
		pw, ph := a.sysmonWingsSize()
		a.peekClip(geom, "sysmon-clip", true, func() { a.sysmonWings(pw, ph, 1) })
		return
	case peekDownload:
		if !a.downloadWingsUp() {
			return
		}
		pw, ph := a.downloadShape()
		a.peekClip(geom, "dl-clip", true, func() { a.downloadWings(pw, ph, 1, a.downloadsWidget().Progress()) })
		return
	case peekApps:
		pw, ph := a.appSwitch().Size()
		a.peekClip(geom, "apps-clip", false, func() { a.appSwitch().Draw(pw, ph, 1) })
		a.appSwitch().Popover(ph)
		return
	case peekWings:
		if np := a.playerWidget(); np != nil {
			pw, ph := a.wingsSize()
			a.peekClip(geom, "peek-clip", true, func() { np.PeekWings(pw, ph, 1) })
		}
		return
	case peekHint:
		return
	}
	// peekChevron / peekDrop / peekReturn / peekPetStow
	baseW, notchH := a.anchorSize()
	pw, ph := a.peekSize()
	if folding {
		pw, ph = g.shellW, g.shellH
	} else if kind == peekDrop || kind == peekReturn || kind == peekPetStow {
		pw = max(pw, baseW+dropPillExtraW)
		ph = max(ph, notchH+dropPillBody)
	}
	l := l10n.Loc()
	pill := ui.Column().Key("peek").Style(s.Dynamic(func() s.Attr {
		gg := geom.Get()
		top := gg.top
		attrs := []s.Attr{s.Width(gg.shellW), s.Height(gg.shellH), s.Overflow(s.Clip), s.Align(s.Center), s.Margin(top, 0, 0, 0)}
		return s.Of(attrs...)
	})).Label(l.PanelExpand())
	pill.Children(func() {
		body := ui.Column().Key("peek-body").Style(s.Dynamic(func() s.Attr {
			gg := geom.Get()
			_ = a.panelEpoch.Get()
			if a.panelD.peekFolding {
				return s.Of(s.Width(gg.shellW), s.Height(gg.shellH))
			}
			return s.Of(s.Width(pw), s.Height(ph))
		}), ui.LiveOpacity(func() float32 {
			return min(max(geom.Get().peekK, 0), 1)
		}))
		body.Children(func() {
			ui.Box().Key("peek-notch").Style(s.Height(notchH))
			band := ui.Row().Key("peek-band").Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Gap(6))
			band.Children(func() {
				switch kind {
				case peekDrop:
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l.DropRelease(), 12, 600).Style(s.TextColor(ink))
				case peekReturn:
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l.DropReturn(), 12, 600).Style(s.TextColor(ink))
				case peekPetStow:
					ui.Icon(rakkoSymbol).Style(s.Width(14), s.Height(14), s.TextColor(ink))
					panelLabel(nil, l10n.OSText(l.DropStowPet(), l.DropStowPetWin()), 12, 600).Style(s.TextColor(ink))
				default:
					ui.Icon(chevronDownSym).Style(s.Width(12), s.Height(12), s.TextColor(ink2))
				}
			})
		})
	})
	pill.OnClick(func() { a.show(false) })
}

func (a *rakko) peekClip(geom *ui.Memo[panelGeom], key string, center bool, children func()) {
	wrap := ui.Column().Key(key + "-wrap").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		attrs := []s.Attr{s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(g.top), s.Height(g.shellH), s.Align(s.Center)}
		if !center {
			attrs = append(attrs, s.Translate(a.appSwitchOffset(), 0))
		}
		return s.Of(attrs...)
	})).PassThrough(true)
	wrap.Children(func() {
		clip := ui.Column().Key(key).Style(s.Dynamic(func() s.Attr {
			g := geom.Get()
			return s.Of(s.Width(g.shellW), s.Height(g.shellH), s.Overflow(s.Clip), s.Align(s.Center))
		}))
		clip.Children(children)
	})
}

// buildCapsuleView is the completion capsule: words and dot inside the shell
// clip, fading and breathing through bindings, with the error shake bound to
// the committed geometry channel.
func (a *rakko) buildCapsuleView(geom *ui.Memo[panelGeom]) {
	c := ui.Current()
	f := &a.fb
	_ = c
	f.arm(c.Now())
	cw, ch := a.capsuleSize()
	col := f.color()
	textW := cw - fbDot - fbGap - 2*fbPadX
	box := ui.Column().Key("fb-capsule").Style(s.Dynamic(func() s.Attr {
		g := geom.Get()
		attrs := []s.Attr{s.Width(g.shellW), s.Height(g.shellH), s.Align(s.Center), s.Margin(g.top, 0, 0, 0)}
		if g.shakeX != 0 {
			attrs = append(attrs, s.Translate(g.shakeX, 0))
		}
		return s.Of(attrs...)
	}))
	box.Label(l10n.Loc().PanelExpandText(f.text))
	box.Children(func() {
		clip := ui.Column().Key("fb-clip").Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(func() float32 { return geom.Get().shellW }), s.Height(func() float32 { return geom.Get().shellH }), s.Overflow(s.Clip), s.Justify(s.End), s.Align(s.Center)).PassThrough(true)
		clip.Children(func() {
			rowH, justify := float32(fbBody), s.End
			if a.island {
				rowH, justify = ch, s.Center
			}
			body := ui.Column().Key("fb-body").Style(s.Width(cw), s.Height(ch), s.Justify(justify))
			bodyChildren := func() {}
			_ = bodyChildren
			body.Children(func() {
				row := ui.Row().Key("fb-msg").Style(s.Height(rowH), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(fbGap))
				row.Children(func() {
					dot := ui.Row().Key("fb-dot").Style(s.Width(fbDot), s.Height(fbDot), s.Radius(fbDot/2), s.Background(col), s.Align(s.Center), s.Justify(s.Center))
					if f.live {
						dot.Style(ui.LiveOpacity(func() float32 {
							_ = a.panelEpoch.Get()
							return f.accent(ui.Current().Now(), ui.Current().Preferences().ReduceMotion)
						}))
					}
					if g := f.glyph(); g != "" {
						dot.Children(func() { ui.Text(g).Style(s.FontSize(10), s.FontWeight(800), s.TextColor(surface)) })
					}
					ui.Text(func() string {
						_ = a.panelEpoch.Get()
						return f.text
					}).Key("fb-text").Style(s.SingleLine(true), s.FontSize(12), s.FontWeight(600), s.TextColor(ink), s.MaxWidth(textW))
				})
			})
		})
	})
	box.OnClick(func() { a.show(false) })
}

// buildPeekBodyOpacity is a small helper for peek opacity bindings.
func peekKFn(geom *ui.Memo[panelGeom]) func() float32 {
	return func() float32 {
		return min(max(geom.Get().peekK, 0), 1)
	}
}

// schedulePanelStatusWake arms one wake for the status pill's fade/expiry.
func (a *rakko) schedulePanelStatusWake(now time.Time) {
	if a.status == "" || !a.visible {
		return
	}
	rem := a.statusRemaining(now)
	if rem <= 0 {
		return
	}
	at := now.Add(rem)
	if rem > toastFade {
		at = now.Add(rem - toastFade)
	}
	if at.Equal(a.panelStatusWake) {
		return
	}
	a.panelStatusWake = at
	c := ui.Current()
	c.After(max(at.Sub(now), 0), func() {
		if !a.panelStatusWake.Equal(at) {
			return
		}
		a.panelStatusWake = time.Time{}
		a.invalidatePanelView()
	})
}
