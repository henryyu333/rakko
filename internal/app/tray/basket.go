package tray

// Shake-to-summon basket: while a system file drag is in flight, wiggling
// the pointer left-right summons a small floating card next to the cursor
// that accepts the drop. The shake math lives in the shell; this file owns
// the window, its placement and its lifetime.

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/geometry"
	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/platform"
)

const (
	// BasketWidth and BasketHeight size the card: 设计:200×132 圆角 22 纯黑.
	BasketWidth    = 200
	BasketHeight   = 132
	basketGap      = 18 // 光标与篮子之间留出的安全距离
	basketPad      = 8  // 篮子离可见屏缘的内边距
	basketEdge     = 10 // 卡片四周的透明余量
	basketAfterEnd = 3 * time.Second
	// basketConfirmHold / basketFailHold 是放入成功与失败的展示时长；失败
	// 停留更久，让用户读得清原因。
	basketConfirmHold   = 900 * time.Millisecond
	basketFailHold      = 2500 * time.Millisecond
	basketCloseFallback = 500 * time.Millisecond
)

// basketState is the floating drop card. The window is created lazily on
// the first shake and destroyed on close, so Rakko without a shake costs
// no extra overlay.
//
// Closing goes through closing + a render, never straight to Destroy from
// the monitor tick: mygo acknowledges a native drop and only hands it to
// ui.DropData on the NEXT render, so a tick that destroyed the window on
// pointer-leave could discard a drop that already happened.
type basketState struct {
	win       *mygo.Window
	shown     bool           // logically open (in tests: without a window)
	frame     mygo.Rectangle // last applied screen rect
	closing   bool           // close requested; the next render destroys it
	closedAt  time.Time      // fallback deadline for a stalled render
	dropped   bool           // intake succeeded; showing the confirmation
	failed    bool           // intake failed; showing the reason
	failMsg   string
	endAt     time.Time // the drag session ended at
	leftSince time.Time // pointer left the card after the drag ended
	hideAt    time.Time // display deadline after a drop (success or failure)
}

// basketFrame picks the card's on-screen rect: beside the cursor, clamped
// inside the display's visible frame so it can never sit under the menu
// bar or off-screen. The card prefers down-right of the cursor, flips to
// the left when there is no room, and above when the bottom edge would
// leave the visible area.
func basketFrame(visible mygo.Rectangle, cursor mygo.Point) mygo.Rectangle {
	x := cursor.X + basketGap
	y := cursor.Y + basketGap
	if x+BasketWidth > visible.X+visible.Width-basketPad {
		x = cursor.X - basketGap - BasketWidth
	}
	if y+BasketHeight > visible.Y+visible.Height-basketPad {
		y = cursor.Y - basketGap - BasketHeight
	}
	x = min(max(x, visible.X+basketPad), max(visible.X+basketPad, visible.X+visible.Width-basketPad-BasketWidth))
	y = min(max(y, visible.Y+basketPad), max(visible.Y+basketPad, visible.Y+visible.Height-basketPad-BasketHeight))
	return mygo.Rectangle{X: x, Y: y, Width: BasketWidth, Height: BasketHeight}
}

// ShowBasket summons the card next to the cursor. Repeated calls while it
// is open do nothing. A haptic tick marks the moment it appears, and the
// card rides above other windows like the rakko panel.
func (f *Feature) ShowBasket(p mygo.Point) {
	if f.basket.win != nil || f.basket.shown || f.host.Quitting() {
		return
	}
	d := mygo.Screen.DisplayNearestPoint(p)
	f.basket.frame = basketFrame(d.WorkArea, p)
	f.basket = basketState{shown: true, frame: f.basket.frame}
	w := f.host.NewOverlayWindow(f.host.Loc().WindowBasket(), f.basket.frame, 0, f.BasketView)
	f.basket.win = w
	platform.ConfigureOverlayWindow(w.NativeHandle())
	platform.SetWindowFrame(w.NativeHandle(), f.basket.frame.X, f.basket.frame.Y, f.basket.frame.Width, f.basket.frame.Height)
	w.OnClose(func(e *mygo.CloseEvent) {
		// A system close (Space switch, Exposé tidy-up) dismisses the card.
		f.basket = basketState{}
	})
	w.ShowInactive()
	platform.SetDragElevated(w.NativeHandle(), true)
	platform.HapticTick()
}

// closeBasket tears the card down at once. Idempotent; only reached from
// the render that consumed a pending drop, or the stall fallback.
func (f *Feature) closeBasket() {
	w := f.basket.win
	f.basket = basketState{}
	if w != nil {
		w.Destroy()
	}
}

// requestBasketClose asks for the card to go away. The actual Destroy
// happens in BasketView's next frame, after DropData has been consumed, so
// an acknowledged drop cannot be lost when the pointer leaves quickly.
// The monitor's fallback destroys it anyway if renders stall.
func (f *Feature) requestBasketClose(now time.Time) {
	b := &f.basket
	if !b.shown || b.closing {
		return
	}
	b.closing, b.closedAt = true, now
	if b.win != nil {
		b.win.Invalidate()
	}
}

// BasketTick drives the card's lifetime from the 30 ms monitor: it closes
// once the drag ends (after a short linger while the pointer still rests
// on it), about a second after the pointer leaves a lingering card, and at
// the display deadline after content landed.
func (f *Feature) BasketTick(now time.Time, p mygo.Point) {
	b := &f.basket
	if !b.shown {
		return
	}
	if b.closing {
		// The render that runs the close may itself consume an
		// acknowledged-but-undelivered drop. If it stalls, destroy anyway.
		if now.Sub(b.closedAt) >= basketCloseFallback {
			f.closeBasket()
		}
		return
	}
	if !b.hideAt.IsZero() {
		if !now.Before(b.hideAt) {
			f.closeBasket()
		}
		return
	}
	if f.host.Dragging() {
		b.endAt, b.leftSince = time.Time{}, time.Time{}
		return
	}
	if b.endAt.IsZero() {
		b.endAt = now
	}
	if !geometry.Contains(p, b.frame) {
		if !b.dropped && !b.failed {
			f.requestBasketClose(now)
			return
		}
		if b.leftSince.IsZero() {
			b.leftSince = now
		}
		if now.Sub(b.leftSince) >= time.Second {
			f.requestBasketClose(now)
		}
		return
	}
	b.leftSince = time.Time{}
	if !b.dropped && !b.failed && now.Sub(b.endAt) >= basketAfterEnd {
		f.requestBasketClose(now)
	}
}

// BasketReceive is the card's drop path: the same intake as the notch,
// then a brief confirmation — or, when intake fails, the failure reason
// held a little longer so it can be read. An incoming drop always cancels
// a pending close: the card is still needed.
func (f *Feature) BasketReceive(data transfer.Data) {
	err := f.host.Receive(data)
	b := &f.basket
	b.closing, b.closedAt = false, time.Time{}
	if err != nil {
		b.failed = true
		b.failMsg = err.Error()
		b.hideAt = time.Now().Add(basketFailHold)
	} else {
		b.dropped = true
		b.hideAt = time.Now().Add(basketConfirmHold)
	}
	if b.win != nil {
		b.win.Invalidate()
	}
}

// BasketView draws the card: a dark rounded panel with the rakko icon and
// 放到这里, highlighted while a drag is over it, briefly confirming after
// a drop. The outer padding leaves a transparent margin around the card.
//
// DropData is consumed before the pending close: a drop the system
// delivered between the pointer leaving and this frame must still land.
func (f *Feature) BasketView(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	zone := ui.Column(c.Key("basket")).Fill().Padding(basketEdge).Clip()
	_, over := ui.DataDragOver(zone, DropOptions)
	zone.Children(func() {
		card := ui.Column(c.Key("card")).Fill().Radius(22).Center().Gap(8).Padding(10)
		accent := c.Theme().Accent
		card.Background(surface)
		if f.basket.dropped || over {
			// 拖到上方：2pt accent 描边；空闲无描边。
			card.Border(2, accent)
		}
		card.Children(func() {
			l := l10n.Loc(c)
			label := l.BasketDropHere()
			switch {
			case f.basket.dropped:
				label = l.BasketSaved()
			case f.basket.failed:
				label = l.BasketFailed()
			}
			iconColor := ink
			if f.basket.failed {
				iconColor = ink3
			}
			ui.Icon(c, icons.TrayCollect).Size(28, 28).TextColor(iconColor)
			ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(ink)
			if f.basket.failed && f.basket.failMsg != "" {
				ui.Text(c, f.basket.failMsg).MaxLines(2).TextAlign(ui.Center).FontSize(11).TextColor(ink3)
			}
		})
	})
	if drop, ok := ui.DropData(zone, DropOptions); ok {
		f.BasketReceive(drop.Data)
		return
	}
	// No drop arrived this frame: honour a pending close now that any
	// acknowledged drop has had its chance to land.
	if f.basket.closing {
		f.closeBasket()
	}
}

// BasketShown reports the card logically open.
func (f *Feature) BasketShown() bool { return f.basket.shown }

// BasketFrame is the card's last placed screen rect.
func (f *Feature) BasketFrame() mygo.Rectangle { return f.basket.frame }

// BasketWindowHandle is the card's native handle, 0 while closed.
func (f *Feature) BasketWindowHandle() uintptr {
	if f.basket.win == nil {
		return 0
	}
	return f.basket.win.NativeHandle()
}

// Contains reports the pointer over the card.
func (f *Feature) Contains(p mygo.Point) bool {
	return f.basket.shown && geometry.Contains(p, f.basket.frame)
}

// NextTick is the card's earliest deadline, zero while it has none.
func (f *Feature) NextTick(now time.Time) time.Time {
	b := &f.basket
	if !b.shown {
		return time.Time{}
	}
	switch {
	case b.closing:
		return b.closedAt.Add(basketCloseFallback)
	case !b.hideAt.IsZero():
		return b.hideAt
	case !b.endAt.IsZero() && !b.dropped && !b.failed:
		return b.endAt.Add(basketAfterEnd)
	case !b.leftSince.IsZero():
		return b.leftSince.Add(time.Second)
	}
	return time.Time{}
}
