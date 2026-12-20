package update

// The headless shell the update tests build their feature on, and the probe
// that replaces the feature's outside calls. The probe counts checks,
// installs and relaunches, answers whatever the test wants, and queues
// main-thread dispatches on drain for the test to run itself.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"rakko/internal/settings"
	"rakko/locales"
)

// updateHost is the smallest shell the feature can draw and persist on.
type updateHost struct {
	settings settings.Settings
	dir      string // when set, UpdateSettings writes settings.json here
	broken   bool

	repaints    int
	invalidates int
	toasts      []string
	focused     int
	activated   int
	tookKeys    int
	releasedKey int

	quitting, dragging, recording, permission, rename bool
}

func (h *updateHost) Settings() settings.Settings { return h.settings }

func (h *updateHost) UpdateSettings(mutate func(*settings.Settings)) bool {
	if h.broken {
		return false
	}
	next := h.settings
	mutate(&next)
	if h.dir != "" {
		if err := settings.Save(h.dir, next); err != nil {
			return false
		}
	}
	h.settings = next
	h.repaints++
	return true
}

func (h *updateHost) SettingsBroken() bool                  { return h.broken }
func (h *updateHost) Loc() locales.Messages                 { return locales.In("zh-Hans") }
func (h *updateHost) InvalidatePanel()                      { h.invalidates++ }
func (h *updateHost) RepaintPrefs()                         { h.repaints++ }
func (h *updateHost) ToastProgress(msg string, _ time.Time) { h.toasts = append(h.toasts, msg) }
func (h *updateHost) ToastOK(msg string, _ time.Time)       { h.toasts = append(h.toasts, msg) }
func (h *updateHost) ToastError(msg string, _ time.Time)    { h.toasts = append(h.toasts, msg) }
func (h *updateHost) TakeKeyboard()                         { h.tookKeys++ }
func (h *updateHost) ReleaseKeyboard()                      { h.releasedKey++ }
func (h *updateHost) ActivateSelf()                         { h.activated++ }
func (h *updateHost) FocusPrefs() bool {
	h.focused++
	return true
}
func (h *updateHost) Quitting() bool          { return h.quitting }
func (h *updateHost) Dragging() bool          { return h.dragging }
func (h *updateHost) RecordingShortcut() bool { return h.recording }
func (h *updateHost) PermissionBusy() bool    { return h.permission }
func (h *updateHost) RenameOpen() bool        { return h.rename }

// updateProbe replaces the update seams: checks answer what checkFn says,
// installs run runFn, background work runs inline by default, and
// main-thread dispatches are queued on drain for the test to run itself
// (the state they mutate is main-thread owned, so settle() runs it on the
// test goroutine and keeps happens-before).
type updateProbe struct {
	mu       sync.Mutex
	checks   int
	runs     int
	relaunch int
	checkFn  func(context.Context) (*mygo.Update, error)
	runFn    func(context.Context, *mygo.Update, func(int64, int64)) error
	drain    chan func()
	enabled  bool

	host *updateHost
	f    *Feature
}

func newProbe() *updateProbe {
	return &updateProbe{drain: make(chan func(), 64), enabled: true}
}

func (p *updateProbe) seams() Seams {
	return Seams{
		Enabled: func() bool { return p.enabled },
		Check: func(ctx context.Context) (*mygo.Update, error) {
			p.mu.Lock()
			p.checks++
			p.mu.Unlock()
			if p.checkFn == nil {
				return nil, nil
			}
			return p.checkFn(ctx)
		},
		Install: func(ctx context.Context, up *mygo.Update, progress func(int64, int64)) error {
			p.mu.Lock()
			p.runs++
			p.mu.Unlock()
			if p.runFn == nil {
				return nil
			}
			return p.runFn(ctx, up, progress)
		},
		DispatchMain:   func(fn func()) { p.drain <- fn },
		GoWork:         func(fn func()) { fn() },
		RelaunchApp:    func() { p.mu.Lock(); p.relaunch++; p.mu.Unlock() },
		OpenExternal:   func(string) error { return nil },
		AppVersion:     func() string { return "dev" },
		AppIcon:        func() *ui.Bitmap { return nil },
		MakeWindow:     func() *mygo.Window { return nil },
		Schedule:       func(fn func()) { fn() },
		CheckTimeout:   30 * time.Second,
		InstallTimeout: 60 * time.Minute,
	}
}

// newFeature builds the feature on a fresh headless host.
func (p *updateProbe) newFeature() *Feature {
	p.host = &updateHost{settings: settings.Default()}
	p.f = NewWithSeams(p.host, p.seams())
	return p.f
}

func stubUpdater(t *testing.T) *updateProbe {
	t.Helper()
	return newProbe()
}

func updateRakko() *Feature { return newProbe().newFeature() }

// settle runs every queued main-thread callback, the state transitions a
// finished check or install posts.
func (p *updateProbe) settle() {
	for {
		select {
		case fn := <-p.drain:
			fn()
		default:
			return
		}
	}
}

// waitCallback runs the next queued main-thread callback, waiting for a
// worker to post one when nothing is queued yet.
func (p *updateProbe) waitCallback(t *testing.T) {
	t.Helper()
	select {
	case fn := <-p.drain:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("no main-thread callback arrived")
	}
}

func (p *updateProbe) checkCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.checks
}

func (p *updateProbe) runCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runs
}

func (p *updateProbe) relaunches() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.relaunch
}

// th is the concrete headless host behind a fixture feature.
func (f *Feature) th() *updateHost { return f.host.(*updateHost) }
