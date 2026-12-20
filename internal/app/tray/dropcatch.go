package tray

// The otter in the drop zone. When a file drag opens the 放入托盘 row, the
// otter under the row's bottom edge pokes its head out; while the files
// hover the row it lifts its paws; when they land it hugs the file — the
// file shrinking into its arms — and after a moment it sinks back under
// the edge. The row clips it, so only the part above the edge shows, the
// way design/explore/otter-catch.html (A) draws it.
//
// The poses are the desktop otter's own — the shell hands them over as its
// artwork — so the panel and the desk pet show one character. A build
// without the artwork draws the row exactly as before: no otter, no slot
// kept for it, and no clip.

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
)

// OtterPose is one picture of the brand otter the drop zone asks the shell
// for.
type OtterPose int

const (
	// OtterIdle is the base picture a build falls back to.
	OtterIdle OtterPose = iota
	// OtterWait peeks from under the row's edge.
	OtterWait
	// OtterReady stands with its paws up while files hover.
	OtterReady
	// OtterCaught holds the file that just landed.
	OtterCaught
)

const (
	// The panel's otter is 60pt wide; the height follows the artwork's
	// aspect (60 × 640/491 ≈ 78).
	dropOtterW = 60
	// The row's bottom edge cuts the picture. These are how much of it
	// hangs below that edge to peek (head to the eyes), to stand up (the
	// raised paws), and to be out of sight — the design's own numbers.
	dropOtterPeek = -46
	dropOtterUp   = -20
	// dropOtterMargin is the gap between the picture and the row's right
	// edge, its own padding, and dropOtterSlot the room the row keeps
	// clear for it: the picture, the margin, and a gap from the text.
	dropOtterMargin = 16
	dropOtterSlot   = dropOtterMargin + dropOtterW + 8
	// The catch, in the design's timing: the file shrinks into the arms,
	// the otter holds it, then it sinks under the edge and the zone
	// collapses as usual.
	dropCatchFly     = 300 * time.Millisecond
	dropCatchHold    = 600 * time.Millisecond
	dropCatchRetract = 350 * time.Millisecond
	dropCatchFor     = dropCatchFly + dropCatchHold + dropCatchRetract
	// dropCatchIcon is the file in flight: the tray stack's 26pt square.
	dropCatchIcon = 26
)

// dropOtterBase is the picture the zone falls back to: the shell's own
// ladder decides what a build ships, so a build with only the resting pose
// still draws the otter. nil when there is no art.
func (f *Feature) dropOtterBase() *ui.Bitmap {
	return f.host.Otter(OtterIdle)
}

// dropOtterBox is the picture's size in the row.
func (f *Feature) dropOtterBox() (w, h float32) {
	w = dropOtterW
	h = w * 640 / 491 // the artwork's own aspect, before it decodes
	if b := f.dropOtterBase(); b != nil {
		if bw, bh := b.Size(); bw > 0 && bh > 0 {
			h = w * float32(bh) / float32(bw)
		}
	}
	return w, h
}

// dropRowBox is the tray row's inner box, the one its Absolute children
// place against: the content width less the 1pt border.
func (f *Feature) dropRowBox() (pw, ph float32) {
	return f.host.PanelContentWidth() - 2, dropTrayH - 2
}

// dropOtterPose is the picture for the moment, most specific first: the
// file it just caught > something hovering the row > waiting under it.
func (f *Feature) dropOtterPose(hot bool) OtterPose {
	switch {
	case !f.drop.catchAt.IsZero():
		return OtterCaught
	case hot:
		return OtterReady
	}
	return OtterWait
}

// dropOtterAt is where the picture's bottom sits now: under the edge
// (peek), standing up, or halfway through the catch's retract.
func (f *Feature) dropOtterAt(now time.Time, hot bool) float32 {
	_, h := f.dropOtterBox()
	switch {
	case !f.drop.catchAt.IsZero():
		if now.Sub(f.drop.catchAt) >= dropCatchFly+dropCatchHold {
			return -h - 2 // sunk back under the edge: the zone goes with it
		}
		return float32(dropOtterUp)
	case hot:
		return float32(dropOtterUp)
	}
	return float32(dropOtterPeek)
}

// dropViewState is the mounted row's drop/catch signals: hover of the row
// or an action cell, the catch's phase and flight, and thumbnails decoded
// after the row mounted.
type dropViewState struct {
	ctx         *ui.Context
	catch       *ui.Signal[time.Time]
	phase       *ui.Signal[int]
	flying      *ui.Signal[bool]
	fly         *ui.Animated
	thumbs      *ui.Signal[int]
	cancelFly   func()
	cancelPhase func()
}

func (f *Feature) newDropViewState() *dropViewState {
	catchAt := f.drop.catchAt
	phase := 0
	flying := false
	if !catchAt.IsZero() {
		elapsed := time.Since(catchAt)
		if elapsed >= dropCatchFly+dropCatchHold {
			phase = 2
		} else {
			phase = 1
		}
		flying = elapsed < dropCatchFly
	}
	return &dropViewState{
		ctx:    ui.Current(),
		catch:  ui.NewSignal(catchAt),
		phase:  ui.NewSignal(phase),
		flying: ui.NewSignal(flying),
		thumbs: ui.NewSignal(0),
	}
}

// dropOtter draws the otter as an Absolute child of the tray row: the
// picture pinned to the row's bottom edge, its rise animated with the
// design's spring. A headless render shows it at its place at once; the
// spring itself honours Reduce Motion by jumping to its target.
func (f *Feature) dropOtter(hot *ui.Signal[bool], st *dropViewState) {
	w, h := f.dropOtterBox()
	if f.dropOtterBase() == nil {
		return
	}
	target := func() float32 {
		if !st.catch.Get().IsZero() {
			if st.phase.Get() == 2 {
				return -h - 2
			}
			return float32(dropOtterUp)
		}
		if hot.Get() {
			return float32(dropOtterUp)
		}
		return float32(dropOtterPeek)
	}
	pose := func() OtterPose {
		if !st.catch.Get().IsZero() {
			return OtterCaught
		}
		if hot.Get() {
			return OtterReady
		}
		return OtterWait
	}
	attrs := []s.Attr{
		s.Attach(s.AnchorBottomRight, s.AnchorBottomRight),
		s.Right(dropOtterMargin),
		s.Width(w), s.Height(h),
	}
	if f.host.HasWindow() {
		rise := ui.Spring(target, ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.3})
		attrs = append(attrs, s.Bottom(func() float32 { return rise.Get() }))
	} else {
		attrs = append(attrs, s.Bottom(target))
	}
	art := ui.Box().Key("drop-otter").Style(attrs...)
	art.Children(func() {
		ui.Image(func() ui.ImageSource {
			b := f.host.Otter(pose())
			if b == nil {
				b = f.dropOtterBase()
			}
			return b
		}).Fit(ui.Contain).Key("art").Style(s.Width(w), s.Height(h))
	})
}

// startDropCatch begins the catch a release on the tray row earns: the
// otter keeps the file a moment, then sinks back. The release point comes
// from the last pointer move the row saw, so the file is seen falling from
// where it was let go; a drop that answered no pointer point starts it just
// left of the otter instead. Nothing starts without the artwork.
func (f *Feature) startDropCatch(st *dropViewState) {
	if f.dropOtterBase() == nil {
		return
	}
	f.catchDrop(f.drop.pointerX, f.drop.pointerY)
	if st == nil {
		return
	}
	if st.cancelFly != nil {
		st.cancelFly()
	}
	if st.cancelPhase != nil {
		st.cancelPhase()
	}
	st.catch.Set(f.drop.catchAt)
	st.phase.Set(1)
	st.flying.Set(true)
	if st.fly != nil {
		st.fly.Jump(0)
		st.fly.Set(1)
	}
	if st.ctx != nil {
		st.cancelFly = st.ctx.After(dropCatchFly, func() { st.flying.Set(false) })
		st.cancelPhase = st.ctx.After(dropCatchFly+dropCatchHold, func() { st.phase.Set(2) })
	}
}

// catchDrop begins the catch at (x, y) in the row's own box.
func (f *Feature) catchDrop(x, y float32) {
	d := &f.drop
	d.catchAt = time.Now()
	pw, _ := f.dropRowBox()
	if x < 8 || y < 4 || x > pw-8 || y > dropTrayH-4 {
		d.catchX, d.catchY = -1, -1 // no usable point: just left of the otter
		return
	}
	d.catchX, d.catchY = int(x), int(y)
}

// dropCatchFile draws the file the otter just caught: the drag's own
// thumbnail, left where the release happened, shrinking into the otter's
// arms as it fades. It lives only for the flight; Reduce Motion skips it,
// and so does a headless render.
func (f *Feature) dropCatchFile(paths []string, st *dropViewState) {
	c := ui.Current()
	if !f.host.HasWindow() || ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) {
		return
	}
	fly := ui.NewAnimated(0, ui.Animation{Duration: dropCatchFly})
	st.fly = fly
	if st.flying.Peek() {
		fly.Jump(0)
		fly.Set(1)
	}
	pw, ph := f.dropRowBox()
	chestX := pw - dropOtterMargin - dropOtterW/2
	chestY := ph - 18 // the arms' own line, a hand's width above the edge
	sizeAt := func(k float32) float32 { return dropCatchIcon * (1 - 0.5*k) }
	ui.Show(func() bool { return st.flying.Get() }, func() {
		fromX, fromY := float32(pw-dropOtterSlot), ph/2
		if f.drop.catchX >= 0 {
			fromX, fromY = float32(f.drop.catchX), float32(f.drop.catchY)
		}
		cell := ui.Box().Key("drop-fly").Style(
			s.Attach(s.AnchorTopLeft, s.AnchorTopLeft),
			s.Left(func() float32 {
				k := fly.Get()
				return fromX + (chestX-fromX)*k - sizeAt(k)/2
			}),
			s.Top(func() float32 {
				k := fly.Get()
				return fromY + (chestY-fromY)*k - sizeAt(k)/2
			}),
			s.Width(func() float32 { return sizeAt(fly.Get()) }),
			s.Height(func() float32 { return sizeAt(fly.Get()) }),
			s.Radius(6), s.Overflow(s.Clip),
			s.Opacity(func() float32 {
				k := fly.Get()
				return 1 - max(0, (k-0.6)/0.4)
			}),
		)
		cell.Children(func() {
			thumb := func() *ui.Bitmap {
				st.thumbs.Get()
				if len(paths) == 0 {
					return nil
				}
				return f.dropThumbCache[paths[0]]
			}
			ui.Show(func() bool { return thumb() != nil }, func() {
				ui.Image(func() ui.ImageSource { return thumb() }).Fit(ui.Cover).Key("bmp").Style(
					s.Width(func() float32 { return sizeAt(fly.Get()) }),
					s.Height(func() float32 { return sizeAt(fly.Get()) }),
				)
			}, func() {
				ui.Icon(icons.File).Style(
					s.Width(func() float32 { return sizeAt(fly.Get()) * 0.6 }),
					s.Height(func() float32 { return sizeAt(fly.Get()) * 0.6 }),
					s.TextColor(ink2),
				)
			})
		})
	})
}
