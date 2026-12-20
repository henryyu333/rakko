package companion

// The desktop otter: the brand character as a small transparent window of
// its own, living wherever the user drops it. It is quiet — it stays put,
// never walks about, and changes only its pose (a different picture, never
// a frame-by-frame animation), and it is awake only when something is
// happening: a drag over it, a drag crossing the rakko, a drop, a moment of
// good news, or a long quiet spell.
//
// The window is the artwork's bounding box: AppKit cannot pass a click
// through a picture only where the picture is transparent (measured in
// internal/platform/overlay_hit.go), so the otter's clickable area is its own
// rectangle — the same trade every desktop pet makes. Only the five
// full-body pet_* pictures are drawn here; the panel's busts never appear,
// because a bust where a whole body stands reads as another character.
//
// It reuses the pinned card's window policy (non-activating floating
// panel, every Space, never key) through platform.ConfigurePetWindow, but not
// its full-screen company: over a film the otter steps aside.

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/l10n"
	"rakko/internal/settings"
)

const (
	// The picture heights the 小 / 中 / 大 choice asks for.
	petSmallH  = 72
	petMediumH = 96
	petLargeH  = 128
	// petSnapDist is the release distance that seats the otter on the
	// work area's floor (the Dock's top, or the screen's edge when the
	// Dock is hidden) or flushes it to a side edge. Same 24pt as the
	// desktop cards' own dock distance.
	petSnapDist = 24
	// petDragStart is how far a press must travel to count as a move
	// rather than a tap — the floating island's own 4pt threshold.
	petDragStart = 4
	// petCaughtFor is how long the otter holds what it just caught.
	petCaughtFor = 600 * time.Millisecond
	// petSlide is the move to a landed or snapped spot; petArriveFor is
	// the longer fall of its first appearance.
	petSlide     = 240 * time.Millisecond
	petArriveFor = 720 * time.Millisecond
	// petSettleTrust is how long after showing a window its occlusion
	// state is taken at face value: AppKit answers "covered" for a window
	// it has not placed yet, and the arrival must not be cut short by it.
	petSettleTrust = 500 * time.Millisecond
	// otterSleepyAfter is how long without any use makes the otter sleepy,
	// and otterHappyFor how long good news keeps it cheerful.
	otterSleepyAfter = 10 * time.Minute
	otterHappyFor    = 1600 * time.Millisecond
)

// petWindow is the desktop otter: its place, its press session, and the
// move in flight. frame is the logical place — where the otter is, and
// where a release leaves it; a slide only changes where the window is
// drawn on the way there.
type petWindow struct {
	owner   *Feature
	display int64
	frame   mygo.Rectangle
	// drawn is the pose on screen last; the monitor tick repaints when
	// the moment's pose differs, so the window keeps no clock of its own.
	drawn              string
	caught             time.Time // the drop just caught, held until then
	shownAt            time.Time // when the window appeared, for petSettleTrust
	slideFrom, slideTo mygo.Rectangle
	slideAt            time.Time
	slideDur           time.Duration
	slideScale         float32
	// What the view shows. The view creates the signals when it mounts;
	// the monitor tick and drop handlers set them.
	poseSig   *ui.Signal[string]
	scaleSig  *ui.Signal[float32]
	widthSig  *ui.Signal[float32]
	heightSig *ui.Signal[float32]
	overSig   *ui.Signal[bool]
	// The press: where it landed, and whether it became a move.
	pressed, moving, didMove bool
	grabX, grabY             int
	pressFrame               mygo.Rectangle
	upMisses                 int
	tapReady                 bool // a press that may still be a tap
	// reduceMotion is the desktop's Reduce Motion, read from the view (the
	// only place with a Context) so the tick can honour it too.
	reduceMotion bool
	win          *mygo.Window
}

// petArea is the work area the otter lives in on a display: the same list
// the desktop cards measure against, so a display that goes away re-homes
// both the same way.
func (f *Feature) petArea(display int64) mygo.Rectangle { return f.host.PinArea(display) }

// petPictureH is the saved size choice as the picture's height in points.
func petPictureH(size settings.PetSize) int {
	switch size.Normalized() {
	case settings.PetSizeSmall:
		return petSmallH
	case settings.PetSizeLarge:
		return petLargeH
	}
	return petMediumH
}

// petBox is the window's size for a picture height: the artwork's own
// aspect gives the width, so the window is exactly the otter.
func (f *Feature) petBox(h int) (w, height int) {
	picW, picH := 491, 640
	if b := f.art(); b != nil {
		if bw, bh := b.Size(); bw > 0 && bh > 0 {
			picW, picH = bw, bh
		}
	}
	return int(math.Round(float64(h) * float64(picW) / float64(picH))), h
}

// petSettleFrame is where a released otter comes to rest: inside the work
// area, seated on its floor when it was dropped there (the Dock's top, or
// the screen's own edge), and flush to a side edge when it was dropped
// against one. Everywhere else it stays exactly where it was let go.
func petSettleFrame(r mygo.Rectangle, area mygo.Rectangle) mygo.Rectangle {
	r = geometry.Clamp(r, area)
	if r.Y+r.Height >= area.Y+area.Height-petSnapDist {
		r.Y = area.Y + area.Height - r.Height
	}
	if r.X <= area.X+petSnapDist {
		r.X = area.X
	} else if r.X+r.Width >= area.X+area.Width-petSnapDist {
		r.X = area.X + area.Width - r.Width
	}
	return r
}

// petDefaultSpot is where a display that never held the otter puts it:
// bottom right, standing on the work area's floor — on the Dock's top edge
// when the Dock is up — a hand's width from the side.
func petDefaultSpot(area mygo.Rectangle, w, h int) mygo.Rectangle {
	return geometry.Clamp(mygo.Rectangle{
		X:     area.X + area.Width - w - petSnapDist,
		Y:     area.Y + area.Height - h,
		Width: w, Height: h,
	}, area)
}

// petArrivalFrom is where the first appearance starts: under the middle of
// the display's top edge, so the otter is seen coming down from the notch.
func petArrivalFrom(area mygo.Rectangle, w, h int) mygo.Rectangle {
	return mygo.Rectangle{
		X: area.X + (area.Width-w)/2, Y: area.Y,
		Width: w, Height: h,
	}
}

// petEase is the slide's curve: fast away, slow into place.
func petEase(t float32) float32 {
	t = min(max(t, 0), 1)
	return 1 - (1-t)*(1-t)*(1-t)
}

// petPoseFor picks the picture for the moment, most specific first: what
// it just caught > being carried > something hovering over it > a drag
// crossing the rakko > good news > a long quiet spell > standing about. A
// failure is deliberately not a pose: the panel says what went wrong, and
// the half-body embarrassed bust has no full-body twin.
func (f *Feature) petPoseFor(now time.Time, hover bool) string {
	switch {
	case f.pet != nil && !f.pet.caught.IsZero() && now.Before(f.pet.caught):
		return petCaught
	case f.pet != nil && f.pet.moving:
		return petLifted
	case hover:
		return petReady
	case f.host.Dragging() && !f.host.OwnDrag():
		return petStartled
	case !f.happyUntil.IsZero() && now.Before(f.happyUntil):
		return petHappy
	case !f.lastAct.IsZero() && now.Sub(f.lastAct) > otterSleepyAfter:
		return petSleep
	}
	return petIdle
}

// petHoverAt reports a drag held over the otter's own rectangle.
func (f *Feature) petHoverAt(p mygo.Point) bool {
	return f.pet != nil && f.host.Dragging() && !f.host.OwnDrag() && geometry.Contains(p, f.pet.frame)
}

// petHome picks the display the otter belongs on and where it stood there:
// the display it was last left on, else the primary one — at that display's
// remembered spot, or its default one. A single window, so one place is
// current; the other displays keep their spots for when they come back.
func (f *Feature) petHome() (display int64, spot settings.IslandPos, remembered bool) {
	ds := f.host.Displays()
	var primary int64
	for _, d := range ds {
		if d.Primary || primary == 0 {
			primary = d.ID
		}
	}
	// The last display wins even though other displays still hold older
	// spots: dragging the otter to a second screen must bring it back there,
	// not to whichever display the list happens to start with.
	if key := f.host.Settings().PetDisplay; key != "" {
		for _, d := range ds {
			if f.host.DisplayKey(d.ID) == key {
				pos, ok := f.petSpot(d.ID)
				return d.ID, pos, ok
			}
		}
	}
	if pos, ok := f.petSpot(primary); ok {
		return primary, pos, true
	}
	return primary, settings.IslandPos{}, false
}

// petStart opens the otter's window on its home display, at its remembered
// spot, or — the first time — at the default one, after falling in from the
// notch. It does nothing without the artwork.
func (f *Feature) petStart() {
	if f.pet != nil {
		return
	}
	if f.host.OnboardingPending() {
		// The desk otter waits for the guide to finish or be skipped: the
		// panel's own otter is the one the first launch should meet.
		return
	}
	if f.art() == nil {
		return
	}
	if !f.host.Settings().Pet.Shown {
		return
	}
	w, h := f.petBox(petPictureH(f.host.Settings().Pet.Size))
	display, spot, remembered := f.petHome()
	area := f.petArea(display)
	frame := petDefaultSpot(area, w, h)
	if remembered {
		frame = geometry.Clamp(mygo.Rectangle{X: area.X + spot.X, Y: area.Y + spot.Y, Width: w, Height: h}, area)
	}
	pet := &petWindow{owner: f, display: display, frame: frame}
	f.pet = pet
	f.openPetWindow()
	if !remembered {
		// The arrival: seen coming down from the notch, once.
		pet.slideFrom = petArrivalFrom(area, w, h)
		pet.slideTo = frame
		pet.slideAt = f.seams.Now()
		pet.slideDur = petArriveFor
		pet.placeAt(pet.slideFrom)
		f.savePetSpot()
	}
}

// openPetWindow creates the otter's native window: transparent, frameless,
// a non-activating floating panel that never takes the keyboard.
func (f *Feature) openPetWindow() {
	pet := f.pet
	if pet == nil {
		return
	}
	from := pet.slideFrom
	if pet.slideAt.IsZero() {
		from = pet.frame
	}
	var w *mygo.Window
	if f.seams.NewWindow != nil {
		w = f.seams.NewWindow(f.host.Loc().WindowPet(), from, pet.view)
	} else {
		w = f.host.NewOverlayWindow(f.host.Loc().WindowPet(), from, 0, pet.view)
	}
	if w == nil {
		// Headless: the state machine runs without a window server.
		return
	}
	pet.win = w
	pet.shownAt = f.seams.Now()
	f.seams.ConfigurePetWindow(w.NativeHandle())
	f.seams.SetWindowFrame(w.NativeHandle(), from.X, from.Y, from.Width, from.Height)
	w.ShowInactive()
}

// closePet takes the window down; the placement stays in settings.json so
// the next appearance is where the user left it.
func (f *Feature) closePet() {
	pet := f.pet
	if pet == nil {
		return
	}
	f.pet = nil
	f.petReturning = false
	if pet.win != nil {
		w := pet.win
		pet.win = nil
		w.Destroy()
	}
}

// hidePet is 收进刘海: the otter leaves the desktop and the choice is
// remembered, so it does not come back on the next launch. The tray menu's
// 放出海獭 and the Settings switch bring it back.
func (f *Feature) hidePet() {
	if f.host.Settings().Pet.Shown {
		f.host.UpdateSettings(func(s *settings.Settings) { s.Pet.Shown = false })
	}
	f.closePet()
	f.host.InvalidatePanel()
	f.host.RepaintPrefs()
}

// setPetShown is 显示海獭 from the Settings window or the tray menu.
func (f *Feature) setPetShown(on bool) {
	if f.host.SettingsBroken() {
		return
	}
	if f.host.Settings().Pet.Shown == on {
		return
	}
	if f.art() == nil && on {
		return // no artwork in this build: nothing to show, nothing to say
	}
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.Pet.Shown = on }) {
		return
	}
	if on {
		f.petStart()
	} else {
		f.closePet()
	}
}

// togglePet is the 放出 / 收回海獭 global shortcut: the same switch the
// tray menu's 放出海獭 and the Settings row carry, in both directions.
func (f *Feature) togglePet() {
	f.setPetShown(!f.host.Settings().Pet.Shown)
}

// setPetSize saves 小 / 中 / 大 and reshapes the window around the otter's
// feet: the bottom centre stays put, so a bigger otter stands where the
// smaller one did.
func (f *Feature) setPetSize(size settings.PetSize) {
	if f.host.SettingsBroken() {
		return
	}
	size = size.Normalized()
	if f.host.Settings().Pet.Size == size {
		return
	}
	if !f.host.UpdateSettings(func(s *settings.Settings) { s.Pet.Size = size }) {
		return
	}
	pet := f.pet
	if pet == nil {
		return
	}
	w, h := f.petBox(petPictureH(size))
	pet.frame = mygo.Rectangle{
		X:      pet.frame.X + (pet.frame.Width-w)/2,
		Y:      pet.frame.Y + pet.frame.Height - h,
		Width:  w,
		Height: h,
	}
	pet.frame = petSettleFrame(pet.frame, f.petArea(pet.display))
	pet.slideAt = time.Time{}
	pet.applyFrame()
	f.savePetSpot()
}

// petSpot is the remembered place for a display, as an offset from that
// display's origin.
func (f *Feature) petSpot(display int64) (settings.IslandPos, bool) {
	pos, ok := f.host.Settings().PetPos[f.host.DisplayKey(display)]
	return pos, ok
}

// savePetSpot writes where the otter is standing, by display. A spot that
// has not moved is not rewritten, so a drag that ended where it began
// costs no file write.
func (f *Feature) savePetSpot() {
	pet := f.pet
	if pet == nil {
		return
	}
	area := f.petArea(pet.display)
	pos := settings.IslandPos{X: pet.frame.X - area.X, Y: pet.frame.Y - area.Y}
	key := f.host.DisplayKey(pet.display)
	// The display is remembered even when the spot is the same: two screens
	// can share an offset, and the last one is what the otter returns to.
	if f.host.Settings().PetPos[key] == pos && f.host.Settings().PetDisplay == key {
		return
	}
	f.host.UpdateSettings(func(s *settings.Settings) {
		pos := pos
		next := make(map[string]settings.IslandPos, len(s.PetPos)+1)
		for k, v := range s.PetPos {
			next[k] = v
		}
		next[key] = pos
		s.PetPos, s.PetDisplay = next, key
	})
}

// petDisplaysChanged re-homes an otter whose display went away to the
// primary display's default spot, the rule the desktop cards keep.
func (f *Feature) petDisplaysChanged() {
	pet := f.pet
	if pet == nil {
		return
	}
	for _, d := range f.host.Displays() {
		if d.ID == pet.display {
			return
		}
	}
	var primary int64
	for _, d := range f.host.Displays() {
		if d.Primary || primary == 0 {
			primary = d.ID
		}
	}
	pet.display = primary
	pet.frame = petDefaultSpot(f.petArea(primary), pet.frame.Width, pet.frame.Height)
	pet.slideAt = time.Time{}
	pet.applyFrame()
	f.savePetSpot()
}

// petTick drives the otter from the monitor: the press that follows the
// pointer, the 收进刘海 pill, a slide in flight, and the pose repaint. It
// does no work at all while the otter stands still — a sleeping pet costs
// nothing but the comparisons below.
func (f *Feature) petTick(now time.Time, p mygo.Point, down bool) {
	pet := f.pet
	if pet == nil {
		f.petReturning = false
		return
	}
	returning := false
	if pet.pressed {
		if !down {
			pet.upMisses++
			if pet.upMisses >= 3 {
				pet.upMisses = 0
				pet.pressed, pet.moving, pet.tapReady = false, false, false
				if pet.didMove {
					pet.didMove = false
					f.savePetSpot()
				}
			}
		} else {
			pet.upMisses = 0
			if pet.moving {
				pet.display = f.host.DisplayIDAt(p, pet.display)
				pet.frame = geometry.Clamp(mygo.Rectangle{
					X: p.X - pet.grabX, Y: p.Y - pet.grabY,
					Width: pet.frame.Width, Height: pet.frame.Height,
				}, f.petArea(pet.display))
				pet.slideAt = time.Time{}
				pet.applyFrame()
			}
			returning = pet.moving && petReturnTarget(f, pet.frame)
		}
	}
	// A pet held over the notch grows 松开收进刘海 exactly where a card
	// held there grows 松开放回: the release reads the same zone.
	if f.petReturning != returning {
		f.petReturning = returning
		if returning && !f.host.PanelVisible() {
			f.host.SetPeek(true)
		}
	}
	f.petAdvance(now)
	// One comparison per tick decides whether the view's pose signal
	// changes: a standing otter asks for no frames at all.
	hover := f.petHoverAt(p)
	if !hover && pet.overSig != nil && !f.host.OwnDrag() {
		hover = pet.overSig.Peek()
	}
	if pose := f.petPoseFor(now, hover); pose != pet.drawn {
		pet.drawn = pose
		pet.invalidate()
	}
}

// refreshPetPose applies the current pose outside the monitor pass, as
// when a drop handler changes what the otter just caught or a drag enters
// or leaves its drop zone.
func (f *Feature) refreshPetPose(now time.Time, hover bool) {
	pet := f.pet
	if pet == nil {
		return
	}
	pose := f.petPoseFor(now, hover)
	if pose == pet.drawn {
		return
	}
	pet.drawn = pose
	pet.invalidate()
}

// petAdvance steps a move in flight. With no move there is nothing to do
// and no frame is asked for. While the screen is dark, the window is
// covered, or the user asked for less motion, the move lands at once.
func (f *Feature) petAdvance(now time.Time) {
	pet := f.pet
	if pet == nil || pet.slideAt.IsZero() {
		return
	}
	if !f.petMoves(now) {
		pet.slideAt = time.Time{}
		pet.slideScale = 0
		pet.applyFrame()
		pet.invalidate()
		return
	}
	k := float32(now.Sub(pet.slideAt)) / float32(pet.slideDur)
	if k >= 1 {
		pet.slideAt = time.Time{}
		pet.slideScale = 0
		pet.applyFrame()
		pet.invalidate()
		return
	}
	e := petEase(k)
	pet.placeAt(petLerp(pet.slideFrom, pet.slideTo, e))
	pet.slideScale = 0.98 + 0.02*e // the landing settles up into full size
	pet.invalidate()
}

// petMoves reports whether the otter may animate at all right now: the
// user has not asked for less motion, the display is awake, and the window
// is not covered by something else. Every false simply lands the otter at
// once — the shape never carries information, so nothing is lost.
func (f *Feature) petMoves(now time.Time) bool {
	pet := f.pet
	if pet == nil || pet.reduceMotion {
		return false
	}
	return !f.seams.DisplayAsleep(pet.display) && !f.petCovered(now)
}

// petCovered reports the window hidden behind something else — another
// app's full-screen window, the lock screen, a Space the user is not on.
// The occlusion answer is trusted only after the window has had a moment
// to be placed; before that AppKit reports every new window as covered.
func (f *Feature) petCovered(now time.Time) bool {
	pet := f.pet
	if pet == nil || pet.win == nil {
		return false
	}
	if !pet.shownAt.IsZero() && now.Sub(pet.shownAt) < petSettleTrust {
		return false
	}
	return f.seams.WindowOccluded(pet.win.NativeHandle())
}

// petLerp is one point on the slide.
func petLerp(from, to mygo.Rectangle, t float32) mygo.Rectangle {
	at := func(a, b int) int { return a + int(math.Round(float64(float32(b-a)*t))) }
	return mygo.Rectangle{X: at(from.X, to.X), Y: at(from.Y, to.Y), Width: to.Width, Height: to.Height}
}

// slideAcross starts a move from where the otter stands now to where it
// belongs, and takes it there over dur.
func (pet *petWindow) slideAcross(to mygo.Rectangle, dur time.Duration) {
	pet.slideFrom = pet.frame
	pet.slideTo = to
	pet.frame = to
	pet.slideAt = pet.owner.seams.Now()
	pet.slideDur = dur
}

// placeAt puts the native window at r without touching the logical place.
func (pet *petWindow) placeAt(r mygo.Rectangle) {
	if pet.win != nil {
		pet.owner.seams.SetWindowFrame(pet.win.NativeHandle(), r.X, r.Y, r.Width, r.Height)
	}
}

// applyFrame puts the native window at the logical place, ending any slide.
func (pet *petWindow) applyFrame() {
	pet.placeAt(pet.frame)
	pet.syncSizeSignals()
}

// syncSizeSignals publishes the logical box's size to the view, so a
// resize reaches the picture without the view running again.
func (pet *petWindow) syncSizeSignals() {
	if pet.widthSig != nil {
		pet.widthSig.Set(float32(pet.frame.Width))
	}
	if pet.heightSig != nil {
		pet.heightSig.Set(float32(pet.frame.Height))
	}
}

// invalidate publishes the visual state the view binds to. In 1.0 a
// window repaint does not run the view again; changing these signals does.
func (pet *petWindow) invalidate() {
	if pet.poseSig != nil {
		pet.poseSig.Set(pet.drawn)
	}
	if pet.scaleSig != nil {
		pet.scaleSig.Set(pet.slideScale)
	}
	pet.syncSizeSignals()
}

// pressAt arms a press: the grab point is where it landed, and the
// previous gesture can neither poison this tap nor be seen by it.
func (pet *petWindow) pressAt(px, py float64) {
	pet.grabX, pet.grabY = int(px+0.5), int(py+0.5)
	pet.pressFrame = pet.frame
	pet.upMisses = 0
	pet.pressed, pet.moving, pet.didMove, pet.tapReady = true, false, false, true
	if pet.owner != nil {
		pet.owner.lastAct = pet.owner.seams.Now() // taking hold of the otter is activity
	}
	// A press mid-slide stops the move where the otter is going: the
	// window's drawn place and its logical place must agree before the
	// press measures anything.
	pet.slideAt = time.Time{}
	pet.applyFrame()
}

// lockMove turns the press into a window move once it travels past
// petDragStart, and re-anchors the grab to the top-left so the press does
// not jump.
func (pet *petWindow) lockMove(dx, dy int) {
	if pet.moving || (geometry.Abs(dx) < petDragStart && geometry.Abs(dy) < petDragStart) {
		return
	}
	pet.moving, pet.didMove, pet.tapReady = true, true, false
	pet.grabX, pet.grabY = 0, 0
}

// petReturnTarget reports whether a carried otter counts as put back into
// the shell: its own box reaching the notch's return zone, or overlapping the
// island capsule's zone when the shell is a floating capsule. The release and
// the 松开收进刘海 pill read this one answer, so a hint never promises what
// a release will not do. The open panel is not one of the otter's homes: it
// belongs to the grid, so a card dropped on it returns while the otter stays.
func petReturnTarget(f *Feature, frame mygo.Rectangle) bool {
	if f.host.Island() {
		return f.host.PinTouches(frame, f.host.IslandRect())
	}
	centre := mygo.Point{X: frame.X + frame.Width/2, Y: frame.Y + frame.Height/2}
	return f.host.PinReturnZone(frame, centre)
}

// petRelease settles a moved otter: 收进刘海 when it was carried to the
// notch, otherwise it lands where it let go — seated on the floor, flush
// to a side, or exactly there — sliding the last few points into place.
func (f *Feature) petRelease(p mygo.Point) {
	pet := f.pet
	if pet == nil {
		return
	}
	pet.display = f.host.DisplayIDAt(p, pet.display)
	area := f.petArea(pet.display)
	frame := geometry.Clamp(mygo.Rectangle{
		X: p.X - pet.grabX, Y: p.Y - pet.grabY,
		Width: pet.frame.Width, Height: pet.frame.Height,
	}, area)
	// 收进刘海：归位区是顶部那条带；盒子到达后才收起。
	if petReturnTarget(f, frame) {
		f.hidePet()
		return
	}
	landed := petSettleFrame(frame, area)
	if landed.X == frame.X && landed.Y == frame.Y {
		pet.frame = landed
		pet.slideAt = time.Time{}
		pet.applyFrame()
	} else {
		pet.frame = frame
		pet.slideAcross(landed, petSlide)
	}
	f.savePetSpot()
}

// petReceive is a drop on the otter itself: the files land in the tray
// through the same path the notch uses, and the otter holds them for a
// moment. A drop from our own tray is not an incoming drag — the item is
// already here — so it neither re-adds it at the front nor plays the catch.
func (f *Feature) petReceive(data transfer.Data) {
	pet := f.pet
	if pet == nil || f.host.OwnDrag() {
		return
	}
	if err := f.host.Receive(data); err != nil {
		pet.invalidate()
		return
	}
	now := f.seams.Now()
	pet.caught = now.Add(petCaughtFor)
	f.lastAct = now // catching something is an activity
	f.refreshPetPose(now, false)
}

// view draws the otter: the picture of the moment, scaled a hair while a
// move settles. The element is the whole window, so the drop target and
// the click target are the picture's own rectangle.
func (pet *petWindow) view() {
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	f := pet.owner
	reduce := ui.NewMemo(func() bool { return c.Preferences().ReduceMotion })
	ui.Watch(func() bool { return reduce.Get() }, func(v, _ bool) {
		pet.reduceMotion = v
	})
	// A drag held over the otter is the view's own reading: the drop
	// handlers report entering and leaving, while the monitor's pointer
	// geometry remains the headless fallback.
	over := ui.NewSignal(false)
	pose := f.petPoseFor(c.Now(), false)
	pet.drawn = pose
	poseSig := ui.NewSignal(pose)
	scaleSig := ui.NewSignal(pet.slideScale)
	widthSig := ui.NewSignal(float32(pet.frame.Width))
	heightSig := ui.NewSignal(float32(pet.frame.Height))
	pet.poseSig, pet.scaleSig = poseSig, scaleSig
	pet.widthSig, pet.heightSig = widthSig, heightSig
	pet.overSig = over
	zone := ui.Column().Key("pet").Style(style.Width(style.Fill), style.Height(style.Fill)).Label(f.host.Loc().PetLabel())
	zone.Children(func() {
		ui.Image(func() ui.ImageSource { return f.image(poseSig.Get()) }).
			Fit(ui.Contain).Key("pet-art").
			Style(
				style.Width(widthSig),
				style.Height(heightSig),
				style.Scale(func() float32 {
					s := scaleSig.Get()
					if s > 0 && s < 1 && !reduce.Get() {
						return s
					}
					return 1
				}),
			)
	})
	pet.trackPress(zone, f)
	pet.menu(zone)
	zone.OnDataDrop(f.host.DesktopDropOptions(), func(drop transfer.Drop) {
		over.Set(false)
		f.petReceive(drop.Data)
	})
	zone.OnDataDragOver(func(_ transfer.Offer, in bool) {
		in = in && !f.host.OwnDrag()
		if in == over.Peek() {
			return
		}
		over.Set(in)
		f.refreshPetPose(f.seams.Now(), in)
	})
}

// trackPress wires the otter's pointer session: a primary press arms a
// fresh press, a move past petDragStart carries the window, and the
// release ends it — a tap opens the notch, a move settles the otter down.
// The secondary button is left to the context menu.
func (pet *petWindow) trackPress(e ui.Element, f *Feature) {
	e.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return // the context menu takes the secondary press
			}
			pet.pressAt(float64(ev.X), float64(ev.Y))
		case ui.PointerMove:
			if !pet.pressed {
				return
			}
			pet.lockMove(int(ev.X)-pet.grabX, int(ev.Y)-pet.grabY)
		case ui.PointerRelease:
			if !pet.pressed || ev.Button != 0 {
				return
			}
			// A fast drag's release still locks as a move before it ends.
			pet.lockMove(int(ev.X)-pet.grabX, int(ev.Y)-pet.grabY)
			tap := pet.tapReady
			pet.pressed, pet.moving, pet.tapReady = false, false, false
			if tap {
				f.host.ShowPanel()
				return
			}
			if pet.didMove {
				// The window has not moved since the last poll, so this
				// point is the release in screen coordinates.
				f.petRelease(mygo.Point{X: pet.frame.X + int(ev.X), Y: pet.frame.Y + int(ev.Y)})
			}
		case ui.PointerCancel:
			if !pet.pressed {
				return
			}
			pet.pressed, pet.moving, pet.didMove, pet.tapReady = false, false, false, false
			pet.upMisses = 0
			pet.frame = pet.pressFrame
			pet.applyFrame()
		}
	})
}

// menu is the otter's right-click menu: 打开 Rakko, 收进刘海, 大小 ▸, 设置…
func (pet *petWindow) menu(e ui.Element) {
	f := pet.owner
	l := f.host.Loc()
	e.ContextMenu(func(m *ui.Menu) {
		m.Item(l.PetOpen()).OnClick(func() {
			f.host.ShowPanel()
		})
		m.Item(l10n.OSText(l.PetStow(), l.PetStowWin())).OnClick(func() {
			f.hidePet()
		})
		m.Separator()
		m.Submenu(l.PetSizeRow(), func(sub *ui.Menu) {
			for _, choice := range []struct {
				size  settings.PetSize
				label string
			}{
				{settings.PetSizeSmall, l.PetSizeSmall()},
				{settings.PetSizeMedium, l.PetSizeMedium()},
				{settings.PetSizeLarge, l.PetSizeLarge()},
			} {
				size := choice.size
				sub.Item(choice.label).Checked(f.host.Settings().Pet.Size.Normalized() == size).OnClick(func() {
					f.setPetSize(size)
				})
			}
		})
		m.Item(l.TraySettings()).OnClick(func() {
			f.host.OpenSettings()
		})
	})
}
