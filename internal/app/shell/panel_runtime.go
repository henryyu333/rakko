package shell

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	apptray "rakko/internal/app/tray"
	appusage "rakko/internal/app/usage"
	"rakko/internal/platform"
)

// animChan is one official mygo Animated channel with the target it was last
// sent to. Calling set with the target it already has does nothing, so the
// initial velocity a reverse transition asks for is applied only when the
// channel actually turns around, and a settled channel asks for no frames.
type animChan struct {
	a      *ui.Animated
	target float32
	has    bool
}

func (c *animChan) set(target float32, anim ui.Animation) {
	if c.has && c.target == target {
		return
	}
	c.a.Animate(target, anim)
	c.target, c.has = target, true
}

func (c *animChan) jump(target float32) {
	c.a.Jump(target)
	c.target, c.has = target, true
}

func (c *animChan) get() float32      { return c.a.Get() }
func (c *animChan) peek() float32     { return c.a.Peek() }
func (c *animChan) moving() bool      { return !c.a.Settled() }
func (c *animChan) velocity() float32 { return c.a.Velocity() }

// panelChannels are the shell's official animated values, made once when the
// panel view mounts. Animated keeps its velocity across target changes,
// settles at its target, and goes straight to its target under Reduce
// Motion.
type panelChannels struct {
	open, peek, content, focus, level animChan
	peekW, peekH, homeW, resultsH     animChan
	nav, pageW, pageH, flip           animChan
}

// panelDerived is state the panel's active step computes before the retained
// tree renders. It mirrors what the old per-frame view derived just before
// drawing.
type panelDerived struct {
	capsule, liveUp, alarmUp, sysmonUp bool
	liveEv                             liveEvent
	// liveShown tells that liveEv is what the peek layer draws: the active
	// event or the last one kept through the fold.
	liveShown   bool
	over        bool
	peekKind    peekKind
	peekFolding bool
	warmShown   pageID
	warmReady   bool
}

// panelGeom is the retained tree's drawn geometry for one frame. It is a
// comparable value so bindings recompute only when a drawn input changes.
type panelGeom struct {
	idle, blank, expanded, closing, peeked bool
	peek, nativeGlass, nativePanelShell    bool
	nativeShell, up, askUp                 bool
	snap                                   bool
	capsule, liveUp, alarmUp, sysmonUp     bool
	focusMode, visible, island             bool
	over                                   bool
	hasQuery                               bool
	openK, levelK, peekK, contentK         float32
	focusK, reveal, scale, closeK          float32
	peekW, peekH, homeW, resultsH, navK    float32
	pageW, pageH, shellW, shellH           float32
	top, corner, shift, shakeX             float32
	homeOp                                 float32
	contentH                               float32
	resultsTarget                          float32
	results, nav                           ui.Rect
	peekKind                               peekKind
	pageID                                 pageID
	tabFrom                                pageID
	tabPhase                               float32
	tabDir                                 float32
}

func (a *rakko) ensurePanelRuntime() {
	if a.panelRev == nil {
		a.panelRev = ui.NewSignal(0)
	}
	if a.panelEpoch == nil {
		a.panelEpoch = ui.NewSignal(0)
	}
	if a.homeQuerySig == nil {
		a.homeQuerySig = ui.NewSignal(a.homeQuery)
	}
	if a.clipSearchSig == nil {
		a.clipSearchSig = ui.NewSignal(a.search)
	}
}

// setClipSearch is the single production write of the clipboard query: it
// updates the plain field, the retained text input's signal and the panel.
func (a *rakko) setClipSearch(q string) {
	a.search = q
	a.ensurePanelRuntime()
	if a.clipSearchSig.Peek() != q {
		a.clipSearchSig.Set(q)
	}
	a.syncClipSelection()
	a.invalidatePanelView()
}

// syncSearchSignals keeps the plain query fields and the retained text
// inputs on one value after a production write outside the fields.
func (a *rakko) syncSearchSignals() {
	if a.clipSearchSig != nil && a.clipSearchSig.Peek() != a.search {
		a.clipSearchSig.Set(a.search)
	}
	if a.homeQuerySig != nil && a.homeQuerySig.Peek() != a.homeQuery {
		a.homeQuerySig.Set(a.homeQuery)
	}
}

func (a *rakko) bumpPanelEpoch() {
	a.ensurePanelRuntime()
	a.panelEpoch.Set(a.panelEpoch.Peek() + 1)
}

// invalidatePanelView publishes a state change to the mounted tree. It is
// the single production notification path (Host.InvalidatePanel, handlers and
// timers all end here); the retained bindings and local branches follow it,
// and the root and its live controls stay mounted.
func (a *rakko) invalidatePanelView() {
	a.ensurePanelRuntime()
	a.syncSearchSignals()
	if a.toolsPageF != nil {
		a.toolsPageF.NotifyHost()
	}
	a.panelRev.Set(a.panelRev.Peek() + 1)
	if a.panelLoop != nil {
		a.panelLoop.Start()
	}
}

// newPanelChannels makes the animated values at settled initial values for
// the state the view is mounting with, so a first frame does not play an
// animation the user never triggered.
func (a *rakko) newPanelChannels() *panelChannels {
	pch := &panelChannels{}
	newCh := func(v float32, anim ui.Animation) animChan {
		return animChan{a: ui.NewAnimated(v, anim), target: v, has: true}
	}
	openInit := a.progress
	if a.visible && a.progress >= 0.999 {
		openInit = 1
	}
	if a.win == nil && !a.peeking && !(a.peekProgress > 0.01 && a.sysmonWingsUp()) {
		openInit = 1
	}
	contentInit := float32(0)
	if a.win == nil || (a.visible && a.progress >= 0.999) {
		contentInit = 1
	}
	levelInit := float32(0)
	if a.currentLevel() == 2 {
		levelInit = 1
	}
	pw, ph := a.peekSize()
	homeW := a.homeBoxW()
	resultsH := a.resultsTargetH()
	nav := float32(0)
	if a.visible && !(a.snap.panel || a.snap.drawn) && !a.prefsFeature().OnboardingPending() {
		nav = 1
	}
	pageW, pageH := a.pageShellW(), a.pageShellH()
	pch.open = newCh(openInit, panelOpenSpring)
	pch.peek = newCh(a.peekProgress, peekSpring)
	pch.content = newCh(contentInit, contentSpring)
	pch.focus = newCh(0, focusDropAnim)
	pch.level = newCh(levelInit, levelSpring)
	pch.peekW = newCh(pw, peekSpring)
	pch.peekH = newCh(ph, peekSpring)
	pch.homeW = newCh(homeW, levelSpring)
	pch.resultsH = newCh(resultsH, levelSpring)
	pch.nav = newCh(nav, contentSpring)
	pch.pageW = newCh(pageW, levelSpring)
	pch.pageH = newCh(pageH, levelSpring)
	pch.flip = newCh(0, ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.EaseOut})
	return pch
}

// panelCloseFadeK is the closing content fade's multiplier at now, matching
// what the old per-frame view computed.
func (a *rakko) panelCloseFadeK(now time.Time) float32 {
	switch {
	case a.win == nil:
		if a.visible || (!a.peeking && !(a.peekProgress > 0.01 && a.sysmonWingsUp())) {
			return 1
		}
		return 0
	case a.visible:
		return 1
	case !a.closeAt.IsZero():
		if e := now.Sub(a.closeAt); e < closeFade {
			return a.closeFrom * (1 - float32(e)/float32(closeFade))
		}
	}
	return 0
}

func (a *rakko) panelOpenKAt(c *ui.Context) float32 {
	now := c.Now()
	_ = now
	return a.panelCh.open.get()
}

// livePeekKind reports whether kind draws a live activity.
func livePeekKind(kind peekKind) bool {
	return kind == peekLiveWings || kind == peekLiveCapsule
}

// panelPeekKindNow resolves the closed peek's content from the current
// shell state. Called from the active step before drawing; never per node.
func (a *rakko) panelPeekKindNow(now time.Time, folding bool, liveEv liveEvent, liveOK bool, capsule, alarmUp bool) peekKind {
	kind := a.fx.peekKind
	if folding {
		return kind
	}
	switch {
	case a.petReturningNow():
		kind = peekPetStow
	case a.pinReturning:
		kind = peekReturn
	case capsule:
		kind = peekCapsule
	case liveOK && liveEv.kind == liveAgentAsk:
		kind = peekLiveCapsule
	case alarmUp:
		kind = peekAlarm
	case liveOK:
		if liveEv.kind.wings() {
			kind = peekLiveWings
		} else {
			kind = peekLiveCapsule
		}
	case a.dragging && !a.ownDrag:
		if a.dropHot {
			kind = peekDrop
		} else {
			kind = peekHint
		}
	case a.appsOn():
		kind = peekApps
	case a.downloadWingsUp():
		kind = peekDownload
	case a.timerWingsShown():
		kind = peekTimerWings
	case a.sysmonWingsUp() && !a.peeking:
		kind = peekSysmonWings
	case a.playerWidget() != nil && a.playerWidget().ShowsPlayer():
		kind = peekWings
	default:
		kind = peekChevron
	}
	if a.seam().PeekKindTrace != nil {
		a.seam().PeekKindTrace(kind)
	}
	return kind
}

// stepPanel is the shell's event/frame step: it advances the few
// time-driven state machines the old per-frame view ran, and retargets the
// official Animated channels. It writes plain fields and Animated targets
// only; it does not build or remount elements.
func (a *rakko) stepPanel(now time.Time) {
	c := ui.Current()
	a.animate(now)
	if !a.seam().MenuOpen(a) {
		a.trayFeature().ClearMenuHold()
	}
	a.normalizeTab()
	if a.visible && a.currentLevel() == 2 && a.tab == pageTools {
		_ = a.toolsLayout()
	}
	if !a.visible && !a.closeAt.IsZero() && now.Sub(a.closeAt) >= closeFade {
		a.finishClose()
	}
	a.syncSearchSignals()

	// Closed capsule: pause while hovered, follow a running job, measure once.
	f := &a.fb
	if f.text != "" && !f.live {
		yielded := !a.visible && a.progress <= 0.01 && (a.peeking || a.appsOn() || (a.dragging && !a.ownDrag))
		switch {
		case yielded && f.pausedAt.IsZero():
			f.pausedAt = now
		case yielded:
			d := now.Sub(f.pausedAt)
			f.until, f.shownAt, f.pausedAt = f.until.Add(d), f.shownAt.Add(d), now
		case !f.pausedAt.IsZero():
			d := now.Sub(f.pausedAt)
			f.until, f.shownAt = f.until.Add(d), f.shownAt.Add(d)
			f.pausedAt = time.Time{}
		}
	}
	f.follow(a, now)
	if f.text != "" && f.pillW == 0 {
		f.pillW = f.measure()
	}
	capsule := a.capsuleUp(now)
	if capsule {
		a.schedulePanelFeedbackWake(now)
	}

	// Realtime queue: advance at most once per frame time.
	ev, liveOK := a.liveNow(now, a.liveAllow() && !a.clockAlarmFree())
	liveUp := liveOK
	if liveUp {
		a.schedulePanelLiveWake(now)
	}
	alarmUp := a.clockAlarmUp(now)
	sysmonUp := a.sysmonWingsUp()
	d := &a.panelD
	d.capsule, d.liveUp, d.alarmUp, d.sysmonUp = capsule, liveUp, alarmUp, sysmonUp

	// A native file drag whose Offer.Files arrived after the panel opened.
	over := a.panelOver
	if apptray.FilesFromOffer && a.win != nil && over && !a.dragging && !a.ownDrag {
		if active, serial := a.seam().DragState(); active {
			if serial != a.dragSerial {
				a.dragSerial = serial
				a.dragOpenTools = a.visible && a.tab == pageTools
				a.suppressed, a.inBand = false, false
				a.trayFeature().ResetHoverOffer(serial)
			}
			a.dragging, a.pointerDrag = true, true
		}
	}
	a.trayFeature().NoteHoverOffer(over, a.panelDragOffer)
	if a.visible {
		a.trayFeature().Snap(over)
		if a.trayFeature().ZoneOn() && len(a.trayFeature().DropFiles()) > 0 && a.currentLevel() == 1 {
			if a.prefsFeature().OnboardingPending() {
				a.tabFrom, a.tab = pageOnboarding, pageOnboarding
			} else {
				a.tabFrom, a.tab = pageTray, pageTray
			}
			a.setLevel(2)
		}
	} else {
		a.trayFeature().ResetZone()
	}

	openTarget := float32(0)
	if a.visible {
		openTarget = 1
	}
	peekTarget := float32(0)
	if a.peeking || a.appsOn() || capsule || liveUp || alarmUp || sysmonUp {
		peekTarget = 1
	}
	folding := peekTarget == 0
	d.peekFolding = folding
	if !folding {
		// Something claims the peek again: a capsule on its way out must not
		// keep the new content from being built.
		a.fb.retracting = false
	}
	last := a.fx.peekKind
	kind := a.panelPeekKindNow(now, folding, ev, liveOK, capsule, alarmUp)
	// Folding is subtract-only: keep the last live event drawn until the
	// shell finishes shrinking. Clearing it here removed the mounted
	// content while the shell was still full-sized, leaving a black block.
	// With the pointer on the notch the shell shrinks to the hover pill
	// instead, whose lone chevron leaves the same block until it gets there.
	leaving := folding
	if kind == peekChevron && !liveOK && d.liveShown {
		if _, h := a.peekSize(); a.fx.peekH > h+peekBody {
			leaving, kind = true, last
		}
	}
	liveShown := liveOK
	switch {
	case liveOK:
		d.liveEv = ev
	case leaving && !a.visible && d.liveShown && livePeekKind(kind):
		liveShown = true
	default:
		d.liveEv = liveEvent{}
	}
	if !livePeekKind(kind) {
		liveShown = false
	}
	d.liveShown = liveShown
	a.fx.peekKind = kind

	nativeGlass := a.usesNativeNotchGlass()
	nativePanelShell := nativeGlass && !a.snap.panel && !a.snap.drawn
	blank := a.blankFrame
	prepareGlass := nativePanelShell && a.visible && !blank && a.prepareNotchGlass
	if prepareGlass {
		a.prepareNotchGlass = false
		c.After(time.Millisecond, func() { a.invalidatePanelView() })
	}
	closeK := a.panelCloseFadeK(now)
	expanded := closeK > 0
	hasQuery := strings.TrimSpace(a.homeQuery) != ""
	resultsTarget := a.resultsTargetH()
	nativeResults := nativeGlass && expanded && hasQuery && !blank
	prepareResultsGlass := nativeResults && resultsTarget > 0 && !a.fx.resultsGlassPrepared
	if prepareResultsGlass {
		c.After(time.Millisecond, func() { a.invalidatePanelView() })
	}

	if a.status != "" && a.visible {
		a.schedulePanelStatusWake(now)
	}
	if a.visible && a.currentLevel() == 2 && a.tab == pageHome {
		a.schedulePanelMinuteWake(now)
		a.schedulePanelHomeWake(now)
	}

	// Warm page bookkeeping: one drawn frame draws the warm layer, the next
	// step drops it. No rebuild of the shell is involved.
	if a.warming != "" {
		id := a.warming
		if a.tabPhase(now) < 1 {
			// wait for the page switch to rest
		} else if id == a.tab {
			if a.warmed == nil {
				a.warmed = map[pageID]bool{}
			}
			a.warmed[id], a.warming = true, ""
		} else if p := a.page(id); p == nil || !p.enabled() {
			a.warming = ""
		} else {
			if a.warmed == nil {
				a.warmed = map[pageID]bool{}
			}
			a.warmed[id] = true
			a.warming = ""
			a.warmShown = id
			d.warmShown = id
			d.warmReady = false
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	} else if d.warmShown != "" && d.warmReady {
		a.warmShown = ""
		d.warmShown = ""
		d.warmReady = false
	}

	reduce := c.Preferences().ReduceMotion
	if a.panelCh == nil {
		a.panelCh = a.newPanelChannels()
	}
	pch := a.panelCh
	if a.win != nil {
		// Open shell spring: reverse turns around with a fresh inward
		// velocity instead of carrying the old one; official Animated keeps
		// the spring's velocity on any other target change.
		openAnim := panelOpenSpring
		if nativePanelShell {
			openAnim.Spring.Bounce = 0
		}
		if openTarget == 0 {
			openAnim = closeSpring
			if openAnim.Spring.Precision == 0 {
				openAnim.Spring.Precision = 0.00012
			}
			openAnim.Spring.Velocity = -0.5
		} else if pch.open.has && pch.open.target == 0 && pch.open.peek() < 1 && pch.open.velocity() < 0 {
			openAnim.Spring.Velocity = 0.5
		}
		if prepareGlass {
			pch.open.jump(0)
		} else if reduce {
			pch.open.jump(openTarget)
		} else {
			pch.open.set(openTarget, openAnim)
		}

		peekAnim := peekSpring
		sizeAnim := peekSpring
		retracting := false
		switch {
		case capsule:
			peekAnim, sizeAnim = openSpring, openSpring
		case peekTarget == 0 && (a.fb.drawn || a.fb.retracting):
			peekAnim = retractSpring
			a.fb.retracting, retracting = true, true
		}
		if peekTarget == 0 {
			if !retracting {
				peekAnim = closeSpring
			}
			peekAnim.Spring.Velocity = -0.5
		}
		if a.visible {
			if pch.peek.moving() {
				pch.peek.a.Stop()
			}
			pch.peek.target = pch.peek.peek()
		} else if reduce {
			pch.peek.jump(peekTarget)
		} else {
			pch.peek.set(peekTarget, peekAnim)
		}

		if a.visible && !prepareGlass {
			pch.content.set(1, contentSpring)
		} else {
			pch.content.jump(0)
		}

		focusTarget := float32(0)
		if a.focusMode && a.island {
			focusTarget = 1
		}
		switch {
		case reduce:
			pch.focus.jump(focusTarget)
		case blank && focusTarget > 0 && pch.focus.peek() <= 0.002 && pch.open.peek() <= 0.002:
			pch.focus.jump(0)
		default:
			pch.focus.set(focusTarget, focusDropAnim)
		}

		levelTarget := float32(0)
		if a.currentLevel() == 2 {
			levelTarget = 1
		}
		freshOpen := a.fx.openK == 0 && a.fx.levelK == 0 && levelTarget == 1
		if a.jumpLevel || freshOpen {
			pch.level.jump(levelTarget)
			a.jumpLevel = false
		} else if reduce {
			pch.level.jump(levelTarget)
		} else {
			pch.level.set(levelTarget, levelSpring)
		}

		// Hover shape: freezes to the drawn shape while expanded; folds
		// subtract-only when the peek target goes away.
		pw, ph := a.peekSize()
		curOpen := pch.open.peek()
		closing := !a.visible && curOpen > 0
		if expanded {
			if a.fx.peekK > 0 && a.fx.peekW > 0 && a.fx.peekH > 0 {
				pw, ph = a.fx.peekW, a.fx.peekH
			}
			pch.peekW.jump(pw)
			pch.peekH.jump(ph)
		} else {
			switch {
			case closing:
				pch.peekW.set(pw, closeSpring)
				pch.peekH.set(ph, closeSpring)
			case peekTarget == 0 && a.fx.peekW > 0 && a.fx.peekH > 0:
				pch.peekW.jump(a.fx.peekW)
				pch.peekH.jump(a.fx.peekH)
			case a.dragging && !a.ownDrag && !a.dropHot && (a.fx.peekW > pw || a.fx.peekH > ph):
				pch.peekW.jump(pw)
				pch.peekH.jump(ph)
			case reduce:
				pch.peekW.jump(pw)
				pch.peekH.jump(ph)
			case a.fx.peekK <= 0.002 && !a.fx.peek:
				pch.peekW.jump(pw)
				pch.peekH.jump(ph)
			default:
				pch.peekW.set(pw, sizeAnim)
				pch.peekH.set(ph, sizeAnim)
			}
		}

		homeTarget := a.homeBoxW()
		navTarget := float32(0)
		if a.visible && !prepareGlass && !(a.snap.panel || a.snap.drawn) && !a.prefsFeature().OnboardingPending() {
			navTarget = 1
		}
		if reduce || !expanded || a.fx.homeW == 0 {
			pch.homeW.jump(homeTarget)
		} else {
			pch.homeW.set(homeTarget, levelSpring)
		}
		jumpBelow := reduce || curOpen == 0
		if jumpBelow {
			pch.nav.jump(navTarget)
		} else {
			pch.nav.set(navTarget, contentSpring)
		}
		switch {
		case prepareResultsGlass:
			pch.resultsH.jump(0)
		case jumpBelow:
			pch.resultsH.jump(resultsTarget)
		default:
			pch.resultsH.set(resultsTarget, levelSpring)
		}

		pageW, pageH := a.pageShellW(), a.pageShellH()
		if reduce || !expanded || !a.visible || curOpen == 0 || a.fx.pageW <= 0 || a.fx.pageH <= 0 {
			pch.pageW.jump(pageW)
			pch.pageH.jump(pageH)
		} else {
			pch.pageW.set(pageW, levelSpring)
			pch.pageH.set(pageH, levelSpring)
		}
	}
	a.fx.resultsGlassPrepared = nativeResults && (resultsTarget > 0 || pch.resultsH.peek() > 0.5)

	// Flip channel: the official duration curve. Reduce Motion lands at the
	// target side on the next frame (the release that scheduled it keeps its
	// placement committed); an animated flight ends when its curve settles.
	if a.flip.active {
		if reduce {
			pch.flip.jump(1)
			a.flip.k = 1
			if a.flip.start {
				a.flip.start = false
			} else {
				a.finishPanelFlip()
				if a.visible && !a.dragging && !a.pointerDrag && !a.islandDrag {
					a.beginSurfaceHold()
				}
			}
		} else {
			a.flip.start = false
			pch.flip.set(1, ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.EaseOut})
			a.flip.k = pch.flip.peek()
			if pch.flip.a.Settled() {
				a.finishPanelFlip()
				if a.visible && !a.dragging && !a.pointerDrag && !a.islandDrag {
					a.beginSurfaceHold()
				}
			}
		}
	} else if pch.flip.peek() != 0 {
		pch.flip.jump(0)
	}
}

// schedulePanelFeedbackWake arms one wake at the capsule's next change; the
// old view armed it every frame, this keeps the same clock without a
// standing frame request.
func (a *rakko) schedulePanelFeedbackWake(now time.Time) {
	t := a.fb.settle(now)
	if t.IsZero() {
		return
	}
	at := t.Add(10 * time.Millisecond)
	if at.Equal(a.panelFbWake) {
		return
	}
	a.panelFbWake = at
	c := ui.Current()
	wait := max(at.Sub(now), 0)
	c.After(wait, func() {
		if !a.panelFbWake.Equal(at) {
			return
		}
		a.panelFbWake = time.Time{}
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
	})
}

func (a *rakko) schedulePanelLiveWake(now time.Time) {
	at := a.live.until.Add(10 * time.Millisecond)
	if at.Equal(a.panelLiveWake) {
		return
	}
	a.panelLiveWake = at
	c := ui.Current()
	wait := max(at.Sub(now), 0)
	c.After(wait, func() {
		if !a.panelLiveWake.Equal(at) {
			return
		}
		a.panelLiveWake = time.Time{}
		a.invalidatePanelView()
		if a.win != nil {
			a.win.Invalidate()
		}
	})
}

// panelBusy reports whether the panel needs successive display frames: a
// channel is moving, a time-based shell transition is running, or a drag /
// capsule shake is live. A resting visible or hidden shell is not busy, so
// the frame loop stops and asks for no more frames.
func (a *rakko) panelBusy(now time.Time) bool {
	if a.panelCh != nil {
		pch := a.panelCh
		if pch.open.moving() || pch.peek.moving() || pch.content.moving() || pch.focus.moving() ||
			pch.level.moving() || pch.peekW.moving() || pch.peekH.moving() || pch.homeW.moving() ||
			pch.resultsH.moving() || pch.nav.moving() || pch.pageW.moving() || pch.pageH.moving() ||
			pch.flip.moving() {
			return true
		}
	}
	if !a.animationStart.IsZero() || !a.peekAnimStart.IsZero() || !a.closeAt.IsZero() {
		return true
	}
	if a.visible && a.win != nil && !a.tabAt.IsZero() && a.tabPhase(now) < 1 {
		return true
	}
	if a.flip.active {
		return true
	}
	if a.fb.text != "" && a.fb.animating(now, reduceMotion()) {
		return true
	}
	if a.dragging || a.pointerDrag || a.ownDrag || a.islandPress.active {
		return true
	}
	if a.snap.panel || a.snap.drawn {
		return true
	}
	if a.panelD.warmShown != "" {
		return true
	}
	if a.live.shown && a.live.cur.kind == liveAgentAsk && now.Before(a.live.until) {
		if ask, ok := a.live.cur.card.(appusage.LiveAsk); ok && !ask.Active() {
			// An answered or expired approval shows its result for a short
			// hold before the notch folds. Keep stepping frames for that
			// window, so the fold does not depend on the one-shot wake
			// timer alone reaching the window.
			return true
		}
	}
	if a.status != "" && a.visible {
		rem := a.statusRemaining(now)
		if rem > 0 && rem < toastFade {
			return true
		}
	}
	return false
}

// computePanelGeom is pure over the shell's fields and animated channels; it
// is called in bindings/effects so the retained tree's styles and Draw follow
// the state without remounting elements.
func (a *rakko) computePanelGeom(c *ui.Context) panelGeom {
	_, _ = a.panelEpoch.Get(), a.panelRev.Get()
	now := c.Now()
	reduce := c.Preferences().ReduceMotion
	d := &a.panelD
	pch := a.panelCh
	g := panelGeom{
		capsule: d.capsule, liveUp: d.liveUp, alarmUp: d.alarmUp, sysmonUp: d.sysmonUp,
		over: d.over, peekKind: a.fx.peekKind, visible: a.visible, island: a.island,
		focusMode: a.focusMode, pageID: a.currentPage().id(), tabFrom: a.tabFrom,
		resultsTarget: a.resultsTargetH(),
	}
	openTarget := float32(0)
	if a.visible {
		openTarget = 1
	}
	peekTarget := float32(0)
	if a.peeking || a.appsOn() || d.capsule || d.liveUp || d.alarmUp || d.sysmonUp {
		peekTarget = 1
	}
	_ = peekTarget

	nativeGlass := a.usesNativeNotchGlass()
	nativePanelShell := nativeGlass && !a.snap.panel && !a.snap.drawn
	g.nativeGlass, g.nativePanelShell = nativeGlass, nativePanelShell
	g.blank = a.blankFrame
	g.snap = a.snap.panel || a.snap.drawn

	var openK, peekK, contentK, focusK, levelK float32
	if a.win == nil {
		openK = a.progress
		if !a.peeking && !(a.peekProgress > 0.01 && a.sysmonWingsUp()) {
			openK = 1
		}
		peekK = a.peekProgress
		contentK = 1
		focusK = 0
		if a.focusMode && a.island {
			focusK = 1
		}
		if a.currentLevel() == 2 {
			levelK = 1
		}
	} else {
		openK = pch.open.get()
		peekK = pch.peek.get()
		contentK = pch.content.get()
		focusK = min(max(pch.focus.get(), 0), 1)
		levelK = min(max(pch.level.get(), 0), 1)
	}
	if openTarget == 0 && openK > a.fx.openK && a.win != nil {
		openK = a.fx.openK
	}
	if peekTarget == 0 && peekK > a.fx.peekK && a.win != nil {
		peekK = a.fx.peekK
	}
	openK, peekK = max(openK, 0), max(peekK, 0)
	if nativePanelShell {
		openK = min(openK, 1)
	}
	if openK < 0.0002 {
		openK = 0
	}
	if peekK < 0.0002 {
		peekK = 0
	}
	g.openK, g.peekK, g.contentK, g.focusK, g.levelK = openK, peekK, contentK, focusK, levelK

	idle := a.win != nil && !a.visible && a.progress <= 0.01 && openK <= 0.0002 && !a.peeking && !a.appsOn() && peekK <= 0.0002
	g.idle = idle

	closeK := a.panelCloseFadeK(now)
	g.closeK = closeK
	g.expanded = closeK > 0
	g.closing = !a.visible && openK > 0
	g.peeked = a.peeking || peekK > 0.01

	peekW, peekH := a.peekSize()
	if a.win != nil {
		if idle {
			peekW, peekH = 0, 0
		} else {
			peekW, peekH = pch.peekW.get(), pch.peekH.get()
		}
	}
	g.peekW, g.peekH = peekW, peekH

	homeTarget := a.homeBoxW()
	resultsTarget := g.resultsTarget
	hasQuery := strings.TrimSpace(a.homeQuery) != ""
	g.hasQuery = hasQuery
	navTarget := float32(0)
	if a.visible && !(a.snap.panel || a.snap.drawn) && !a.prefsFeature().OnboardingPending() {
		navTarget = 1
	}
	homeWd, resultsH, navK := homeTarget, resultsTarget, navTarget
	if a.win != nil {
		homeWd = pch.homeW.get()
		resultsH = pch.resultsH.get()
		navK = pch.nav.get()
		if reduce || !g.expanded {
			homeWd = homeTarget
		}
		resultsH, navK = max(resultsH, 0), min(max(navK, 0), 1)
		if !a.visible {
			navK = min(navK, closeK)
		}
	}
	g.homeW, g.resultsH, g.navK = homeWd, resultsH, navK

	pageW, pageH := a.pageShellW(), a.pageShellH()
	if a.win != nil && !(reduce || !g.expanded || !a.visible || openK == 0 || a.fx.pageW <= 0 || a.fx.pageH <= 0) {
		pageW, pageH = pch.pageW.get(), pch.pageH.get()
	}
	g.pageW, g.pageH = pageW, pageH

	if idle {
		w, h := a.anchorSize()
		peekW, peekH = 0, 0
		g.peekW, g.peekH = 0, 0
		g.shellW, g.shellH = w, h
		a.fx.levelK = levelK
		// The notch style draws nothing while idle: the canvas is blank.
		if !a.island {
			g.blank = true
		}
	} else {
		// shell size from the drawn values (same interpolation as
		// shellSizeAt, with the drawn bar width local to this frame).
		baseW, baseH := a.anchorSize()
		barW := homeWd
		lvlW := barW + (pageW-barW)*levelK
		lvlH := float32(homeShellH) + (pageH-float32(homeShellH))*levelK
		if a.snap.panel || a.snap.drawn {
			lvlW, lvlH = snapW, snapH
		}
		w0 := baseW + (peekW-baseW)*peekK
		h0 := baseH + (peekH-baseH)*peekK
		g.shellW = w0 + (lvlW-w0)*openK
		g.shellH = h0 + (lvlH-h0)*openK
	}
	g.shellW, g.shellH = max(g.shellW, 0), max(g.shellH, 0)

	// The upward side and its local top row; computed from the drawn openK
	// and local flip value rather than last frame's committed fields.
	flipK := a.flip.k
	if pch != nil && a.flip.active {
		flipK = pch.flip.get()
	}
	g.up = a.shellUpAt(openK, flipK)
	if g.up {
		g.top = float32(a.upShellBottomAt(openK, flipK)-a.frameTopAt(openK, g.shellH, flipK)) - g.shellH
	} else {
		fd := a.focusDropOnScreen()
		drop := int(math.Round(float64(fd) * float64(focusK)))
		top := a.islandTop
		if a.island {
			top += a.y - a.frameTopAt(openK, g.shellH, flipK)
			top += drop
		}
		g.top = float32(top)
	}
	g.corner = float32(homeRadius) + float32(sheetRadius-homeRadius)*levelK
	if a.snap.panel || a.snap.drawn {
		g.corner = snapGhostR * 2
	}
	g.askUp = a.live.shown && a.live.cur.kind == liveAgentAsk && !a.capsuleUp(now) && !a.appsOn()
	if g.askUp {
		g.corner = 22
	}
	centre := a.shellCentreXAt(openK, flipK)
	g.shift = float32(centre - a.stripCenter())
	if d.capsule {
		g.shakeX = a.fb.shake(now, reduce)
	}
	g.nativeShell = nativePanelShell && (g.expanded || g.closing) && openK > 0.015
	up := g.up
	contentH := a.pageShellH()
	if up {
		contentH = a.panelContentH(levelK)
	}
	g.contentH = contentH
	reveal := a.contentFrom + (1-a.contentFrom)*contentK
	if !a.visible && closeK > 0 {
		reveal = closeK
	}
	g.reveal = reveal
	g.scale = 1
	if a.visible && !reduce {
		g.scale = 0.96 + 0.04*reveal
	}
	g.homeOp = 1 - levelK
	results, nav := a.belowBoxes(g.shellW, g.shellH, resultsH)
	g.results, g.nav = results, nav

	// Page switch timeline: the same phase pageMotion answers (the seam
	// first, a real window's clock second; a headless surface rests at 1).
	t, dir := a.pageMotion(now)
	g.tabPhase, g.tabDir = t, dir
	return g
}

// Shell geometry helpers taking the drawn values explicitly so bindings and
// Draw see one frame's shape rather than last committed frame's fields.

func (a *rakko) shellUpAt(openK, flipK float32) bool {
	if !a.island || !(a.visible || a.progress > 0.002 || openK > 0.002) {
		return false
	}
	return a.panelPlacementAt(flipK, a.flip.active).Up
}

func (a *rakko) panelPlacementAt(flipK float32, flipActive bool) panelPlacement {
	p := a.panelPlacement()
	if flipActive {
		k := float64(min(max(flipK, 0), 1))
		p.Y = a.flip.from + int(math.Round(float64(a.flip.to-a.flip.from)*k))
		p.Up = true
	}
	return p
}

func (a *rakko) upShellBottomAt(openK, flipK float32) int {
	bottom := a.anchorScreenTop() + islandIdleH
	if !a.island {
		return bottom
	}
	p := a.panelPlacementAt(flipK, a.flip.active)
	if !a.island {
		return bottom
	}
	t := float64(min(max(openK, 0), 1))
	return bottom + int(math.Round(float64(p.Y+p.H-bottom)*t))
}

func (a *rakko) frameTopAt(openK, shellH, flipK float32) int {
	if !a.shellUpAt(openK, flipK) {
		return a.y
	}
	top := a.panelPlacementAt(flipK, a.flip.active).Y
	h := int(math.Ceil(float64(shellH)))
	if !a.visible && a.fb.up(time.Now()) {
		h = max(h, a.capsuleBodyH())
	}
	if h > 0 {
		top = min(top, a.upShellBottomAt(openK, flipK)-h)
	}
	return top
}

func (a *rakko) shellCentreXAt(openK, flipK float32) int {
	if !a.island {
		return a.stripCenter()
	}
	p := a.panelPlacementAt(flipK, a.flip.active)
	t := float64(min(max(openK, 0), 1))
	return a.stripCenter() + int(math.Round(float64(p.X+p.W/2-a.stripCenter())*t))
}

// commitPanelFrame runs in AfterFrame: the frame has been laid out and
// presented with the geometry computed above, so native glass, window frame,
// hit testing's committed fx fields and the idle capsule are committed to
// exactly what was drawn.
func (a *rakko) commitPanelFrame(g panelGeom, c *ui.Context, zone ui.Element) {
	now := c.Now()
	a.fx.w, a.fx.h = g.shellW, g.shellH
	a.fx.peekW, a.fx.peekH = g.peekW, g.peekH
	a.fx.shakeX = g.shakeX
	a.fx.openK, a.fx.levelK, a.fx.peekK = g.openK, g.levelK, g.peekK
	a.fx.resultsH, a.fx.navK = g.resultsH, g.navK
	a.fx.homeW, a.fx.pageW, a.fx.pageH = g.homeW, g.pageW, g.pageH
	a.fx.revealK, a.fx.focusK = g.reveal, g.focusK
	a.fx.peek = !g.expanded && g.peeked && !g.closing
	if a.panelCh != nil {
		pch := a.panelCh
		a.fx.sizeMoving = a.win != nil && (pch.peekW.moving() || pch.peekH.moving())
		a.fx.openMoving = a.win != nil && (pch.open.moving() || pch.level.moving() ||
			pch.homeW.moving() || pch.resultsH.moving() || pch.nav.moving() ||
			pch.pageW.moving() || pch.pageH.moving())
	}
	a.fb.drawn = g.capsule && !g.expanded && !g.closing && g.peeked
	a.fb.clearExpired(now, g.peekK == 0 && !g.capsule)
	if a.panelD.warmShown != "" {
		a.panelD.warmReady = true
	}

	// Native notch glass, installed once and updated with the committed
	// frame's panes.
	if a.usesNativeNotchGlass() && !a.glassAttached {
		a.glassAttached = platform.InstallNotchGlass(a.winH)
		if !a.glassAttached {
			a.nativeNotchGlass = false
		}
	}
	if a.glassAttached && !a.usesNativeNotchGlass() {
		platform.UpdateNotchGlass(a.winH, nil)
		a.glassAttached = false
		a.prepareNotchGlass = false
		a.fx.resultsGlassPrepared = false
	}
	if a.glassAttached {
		var frame platform.NotchGlassFrame
		if !g.blank {
			frame = a.panelGlassFrame(g, c, zone)
		}
		platform.UpdateNotchGlass(a.winH, &frame)
	}

	if a.seam().FrameTrace != nil && a.win != nil {
		sz := c.Size().Get()
		a.seam().FrameTrace(sz.Width, sz.Height, a.win.Bounds(), g.blank)
	}
	if a.seam().BlankFrameTrace != nil {
		a.seam().BlankFrameTrace(g.blank)
	}
	if !g.blank {
		a.idleIslandDrawn = g.idle && a.island
	}
	if g.blank {
		a.blankReady = true
		a.blankFrame = false
		if a.blankQueued {
			a.blankQueued = false
			if a.win != nil {
				a.win.Update(func() {
					if a.win != nil && !a.win.IsDestroyed() {
						a.syncWindowFrame()
					}
				})
			}
		}
		// Ask for the content frame that follows this transparent one.
		a.bumpPanelEpoch()
	} else {
		a.blankReady = false
	}
	if a.win != nil {
		a.syncMainIdleCapsuleVisibility(g.blank)
	}
	a.syncMousePassThrough()
	a.syncCopyKey()
}

func (a *rakko) panelGlassFrame(g panelGeom, c *ui.Context, zone ui.Element) platform.NotchGlassFrame {
	var frame platform.NotchGlassFrame
	nativeGlass := g.nativeGlass
	canvasWidth := float32(0)
	if b := zone.Bounds(); b.W > 0 {
		canvasWidth = b.W
	} else {
		canvasWidth = c.Size().Get().Width
	}
	shellW, shellH, top, corner, shift := g.shellW, g.shellH, g.top, g.corner, g.shift
	nativePanelShell := g.nativePanelShell
	if nativeGlass {
		frame.Effect = float64(a.settings.LiquidGlass.SelectedEffect())
	}
	if nativePanelShell && (a.visible || g.nativeShell) {
		width, height := a.shellSizeAtFrame(g, 1, g.levelK)
		materialTop := top
		if a.island {
			frame.IslandRadius = float64(corner)
			width, height = max(width, shellW), max(height, shellH)
			if g.up {
				materialTop = top + shellH - height
			}
		}
		frame.ShellMaterial = nativeGlassPane(ui.Rect{X: (canvasWidth-width)/2 + shift + a.appSwitchOffset() + g.shakeX,
			Y: materialTop, W: width, H: height}, 1)
		if a.currentLevel() == 1 {
			frame.Search = 1
		}
	}
	if g.nativeShell {
		frame.Shell = nativeGlassPane(ui.Rect{X: (canvasWidth-shellW)/2 + shift + a.appSwitchOffset() + g.shakeX,
			Y: top, W: shellW, H: shellH}, 1)
		if !a.island {
			frame.NotchHeight = float64(a.notchH)
		}
		frame.Progress = float64(min(max(g.openK, 0), 1))
	}
	if nativeGlass {
		left := (canvasWidth-shellW)/2 + shift
		if g.nativeGlass && g.expanded && g.hasQuery && !g.blank && (g.resultsTarget > 0 || g.results.H > 0.5) {
			box := g.results
			box.X += left
			box.Y += top
			material := ui.Rect{X: box.X + (box.W-g.homeW)/2, Y: box.Y, W: g.homeW, H: g.resultsTarget}
			frame.ResultsMaterial = nativeGlassPane(material, 1)
			if g.results.H > 0.5 {
				frame.Results = nativeGlassPane(box, g.reveal*resultsFade(g.results.H))
			}
		}
		if g.navK > 0.01 {
			box := g.nav
			box.X += left
			box.Y += top
			frame.Navigation = nativeGlassPane(box, g.navK)
		}
	}
	return frame
}

// shellSizeAtFrame is shellSizeAt for one frame's drawn values.
func (a *rakko) shellSizeAtFrame(g panelGeom, openK, levelK float32) (w, h float32) {
	baseW, baseH := a.anchorSize()
	barW := g.homeW
	lvlW := barW + (g.pageW-barW)*levelK
	lvlH := float32(homeShellH) + (g.pageH-float32(homeShellH))*levelK
	if a.snap.panel || a.snap.drawn {
		lvlW, lvlH = snapW, snapH
	}
	w0 := baseW + (g.peekW-baseW)*g.peekK
	h0 := baseH + (g.peekH-baseH)*g.peekK
	return w0 + (lvlW-w0)*openK, h0 + (lvlH-h0)*openK
}

// schedulePanelMinuteWake redraws the home page's clock on the minute and
// keeps the band's time label current; it arms once per minute.
func (a *rakko) schedulePanelMinuteWake(now time.Time) {
	at := now.Truncate(time.Minute).Add(time.Minute)
	if at.Equal(a.panelMinuteWake) {
		return
	}
	a.panelMinuteWake = at
	c := ui.Current()
	c.After(max(at.Sub(now), 0), func() {
		if !a.panelMinuteWake.Equal(at) {
			return
		}
		a.panelMinuteWake = time.Time{}
		a.invalidatePanelView()
	})
}

// schedulePanelHomeWake repaints the home player once per whole second while
// the playing clock or the current lyric line can move; stale timers no-op.
func (a *rakko) schedulePanelHomeWake(now time.Time) {
	if !a.visible || a.currentLevel() != 2 || a.tab != pageHome {
		return
	}
	np := a.playerWidget()
	if np == nil || !np.HasTrack() {
		return
	}
	st, ok := np.Track()
	if !ok || !st.Playing {
		return
	}
	at := now.Truncate(time.Second).Add(time.Second)
	if at.Equal(a.panelHomeWake) {
		return
	}
	a.panelHomeWake = at
	c := ui.Current()
	c.After(max(at.Sub(now), 0), func() {
		if !a.panelHomeWake.Equal(at) {
			return
		}
		a.panelHomeWake = time.Time{}
		if a.visible && a.currentLevel() == 2 && a.tab == pageHome {
			a.invalidatePanelView()
		}
	})
}
