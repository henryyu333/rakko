package companion

// The headless shell the companion tests run on: one settings copy with the
// real save path, the pin geometry the otter shares, and a recorded panel.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"rakko/internal/companion"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

type testHost struct {
	*Feature

	settings       settings.Settings
	dir            string
	dataDir        string
	settingsBroken bool

	displays       []mygo.Display
	island         bool
	islandBox      mygo.Rectangle
	hasNotch       bool
	notchX, notchY int
	notchW, notchH int
	visible        bool
	showLevel      int
	ownDrag        bool
	dragging       bool
	appStore       *store.Store
	compStore      *companion.Store
	recvErr        error
	received       []transfer.Data
	reports        []error
	invalidates    int
	repaints       int
	settingsSaved  int
}

func newTestHost() *testHost {
	h := &testHost{
		settings: settings.Default(),
		displays: []mygo.Display{{ID: 1, Primary: true, Bounds: mygo.Rectangle{Width: 2560, Height: 1440},
			WorkArea: mygo.Rectangle{Width: 2560, Height: 1415}}},
	}
	h.Feature = NewWithSeams(h, DefaultSeams())
	h.seams.NewWindow = func(string, mygo.Rectangle, func(*ui.Context)) *mygo.Window { return nil }
	return h
}

func (h *testHost) Loc() locales.Messages       { return locales.In("zh-Hans") }
func (h *testHost) Settings() settings.Settings { return h.settings }
func (h *testHost) SettingsBroken() bool        { return h.settingsBroken }
func (h *testHost) Report(err error)            { h.reports = append(h.reports, err) }
func (h *testHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	if h.settingsBroken {
		return false
	}
	next := h.settings
	mutate(&next)
	if h.dataDir != "" {
		if err := settings.Save(h.dataDir, next); err != nil {
			return false
		}
	}
	h.settings = next
	h.settingsSaved++
	return true
}
func (h *testHost) InvalidatePanel()   { h.invalidates++ }
func (h *testHost) RepaintPrefs()      { h.repaints++ }
func (h *testHost) PanelVisible() bool { return h.visible }
func (h *testHost) ShowPanel()         { h.visible = true; h.showLevel = 1 }
func (h *testHost) SetPeek(bool)       {}
func (h *testHost) Dragging() bool     { return h.dragging }
func (h *testHost) OwnDrag() bool      { return h.ownDrag }
func (h *testHost) DesktopDropOptions() transfer.DropOptions {
	return transfer.DropOptions{Formats: []transfer.Format{transfer.FileList, transfer.URIList, transfer.PNG, transfer.Text}, Operations: transfer.Copy}
}
func (h *testHost) Receive(data transfer.Data) error {
	h.received = append(h.received, data)
	return h.recvErr
}
func (h *testHost) NewOverlayWindow(string, mygo.Rectangle, float64, func(*ui.Context)) *mygo.Window {
	return nil
}
func (h *testHost) CompanionStore() *companion.Store { return h.compStore }
func (h *testHost) OnboardingPending() bool          { return false }
func (h *testHost) OpenSettings()                    {}
func (h *testHost) Displays() []mygo.Display         { return h.displays }
func (h *testHost) DisplayKey(id int64) string {
	return settingsDisplayKey(id)
}
func (h *testHost) PinArea(id int64) mygo.Rectangle {
	for _, d := range h.displays {
		if d.ID == id {
			return d.WorkArea
		}
	}
	return h.displays[0].WorkArea
}
func (h *testHost) PinReturnZone(frame mygo.Rectangle, p mygo.Point) bool {
	if h.island {
		return h.islandBox.Width > 0 && (p.X >= h.islandBox.X-8 && p.X <= h.islandBox.X+h.islandBox.Width+8 &&
			p.Y >= h.islandBox.Y-4 && p.Y <= h.islandBox.Y+h.islandBox.Height+4)
	}
	if p.Y >= h.notchY+4+120 {
		return false
	}
	nx, nw := h.notchX, h.notchW
	if nw <= 0 {
		nw = 200
	}
	half := nw/2 + 8
	return p.X >= nx+nw/2-half && p.X <= nx+nw/2+half
}
func (h *testHost) PinTouches(frame, r mygo.Rectangle) bool {
	return frame.X < r.X+r.Width && frame.X+frame.Width > r.X &&
		frame.Y < r.Y+r.Height && frame.Y+frame.Height > r.Y
}
func (h *testHost) Island() bool               { return h.island }
func (h *testHost) IslandRect() mygo.Rectangle { return h.islandBox }
func (h *testHost) DisplayIDAt(p mygo.Point, keep int64) int64 {
	for _, d := range h.displays {
		if p.X >= d.Bounds.X && p.X < d.Bounds.X+d.Bounds.Width &&
			p.Y >= d.Bounds.Y && p.Y < d.Bounds.Y+d.Bounds.Height {
			return d.ID
		}
	}
	return keep
}

func settingsDisplayKey(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

// testPNGBytes is a tiny valid PNG for the artwork loader tests.
func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var pinTestArea = mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 920}

var pinTestDisplays = []mygo.Display{
	{ID: 1, Primary: true, Bounds: mygo.Rectangle{X: 0, Y: 0, Width: 1512, Height: 982}, WorkArea: pinTestArea},
}

func (h *testHost) islandRectShape() mygo.Rectangle { return h.islandBox }
