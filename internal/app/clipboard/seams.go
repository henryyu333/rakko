package clipboard

// The system calls the clipboard feature makes. New fills them with the
// real implementations; a headless test replaces the ones it must fake so no
// pasteboard, activation observer or real key press is touched.

import (
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

// Reader reads one change of the system pasteboard. Tests supply copy events
// without writing private fixtures to the user's pasteboard.
type Reader interface {
	ChangeCount() int64
	SourceApp() string
	Types() []string
	Text() string
	Image() []byte
}

// systemReader is the production pasteboard reader.
type systemReader struct{}

func (systemReader) ChangeCount() int64 { return platform.ClipboardChangeCount() }
func (systemReader) Types() []string    { return platform.ClipboardTypes() }
func (systemReader) Text() string       { return mygo.Clipboard.ReadText() }
func (systemReader) Image() []byte      { return mygo.Clipboard.ReadImage() }

func (systemReader) SourceApp() string {
	bundleID, _ := platform.FrontmostApp()
	return captureSource(platform.FrontmostPID(), platform.OwnPID(), bundleID)
}

// Seams are the OS calls behind the recorder and the paste flow.
type Seams struct {
	Reader           Reader
	ChangeCountFast  func() int64
	PrimeChangeCount func()
	ObserveActiveApp func(func()) func()
	FrontmostApp     func() (appID, name string)
	FrontmostPID     func() int
	OwnPID           func() int
	RunOnMain        func(func())
	Work             func(func())
	Sleep            func(time.Duration)
	CanSendInput     func() bool
	Activate         func(int) bool
	SendPaste        func(int) bool
	// FocusWait bounds the wait for the target app to take the keyboard
	// back, and Poll is the check interval; both are shortened by tests.
	FocusWait time.Duration
	Poll      time.Duration
}

// DefaultSeams is the real OS seam set. The app's headless tests take it and
// replace the calls they must fake.
func DefaultSeams() Seams {
	return Seams{
		Reader:           systemReader{},
		ChangeCountFast:  platform.ClipboardChangeCountFast,
		PrimeChangeCount: platform.PrimeClipboardChangeCount,
		ObserveActiveApp: platform.ObserveActiveApp,
		FrontmostApp:     platform.FrontmostApp,
		FrontmostPID:     platform.FrontmostPID,
		OwnPID:           platform.OwnPID,
		RunOnMain:        mygo.RunOnMain,
		Work:             func(fn func()) { go fn() },
		Sleep:            time.Sleep,
		CanSendInput:     platform.CanSendInput,
		Activate:         platform.ActivateApp,
		SendPaste:        platform.SendPasteShortcut,
		FocusWait:        defaultFocusWait,
		Poll:             defaultPollInterval,
	}
}

// withDefaults fills every seam the caller left zero with the real call, so
// a test replaces only what it must fake.
func (s Seams) withDefaults() Seams {
	d := DefaultSeams()
	if s.Reader == nil {
		s.Reader = d.Reader
	}
	if s.ChangeCountFast == nil {
		s.ChangeCountFast = d.ChangeCountFast
	}
	if s.PrimeChangeCount == nil {
		s.PrimeChangeCount = d.PrimeChangeCount
	}
	if s.ObserveActiveApp == nil {
		s.ObserveActiveApp = d.ObserveActiveApp
	}
	if s.FrontmostApp == nil {
		s.FrontmostApp = d.FrontmostApp
	}
	if s.FrontmostPID == nil {
		s.FrontmostPID = d.FrontmostPID
	}
	if s.OwnPID == nil {
		s.OwnPID = d.OwnPID
	}
	if s.RunOnMain == nil {
		s.RunOnMain = d.RunOnMain
	}
	if s.Work == nil {
		s.Work = d.Work
	}
	if s.Sleep == nil {
		s.Sleep = d.Sleep
	}
	if s.CanSendInput == nil {
		s.CanSendInput = d.CanSendInput
	}
	if s.Activate == nil {
		s.Activate = d.Activate
	}
	if s.SendPaste == nil {
		s.SendPaste = d.SendPaste
	}
	if s.FocusWait <= 0 {
		s.FocusWait = d.FocusWait
	}
	if s.Poll <= 0 {
		s.Poll = d.Poll
	}
	return s
}
