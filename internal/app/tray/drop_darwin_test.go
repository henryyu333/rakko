//go:build darwin

package tray

import (
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
)

// The Mac build reads the drag pasteboard itself; the Windows OLE offer
// cache and its edge-open grace must stay untouched.
func TestDarwinDropZoneIgnoresHoverOfferAndWait(t *testing.T) {
	f, h := dropFeature(t, nil)
	h.dragSerial = 5
	h.dragging = true
	h.edgeOpened = true
	f.NoteHoverOffer(true, transfer.Offer{
		Formats: []transfer.Format{transfer.FileList},
		Files:   []string{"/tmp/other.pdf"},
	})
	if known, count, files := f.HoverOfferForTest(); known || files != nil || count != 0 {
		t.Fatalf("darwin modified Windows hover offer state: known=%v files=%v count=%d", known, files, count)
	}
	f.SetHoverWaitUntilForTest(time.Now().Add(time.Second))
	if f.AwaitingHoverOffer(time.Now()) {
		t.Fatal("darwin should never wait for Windows Offer.Files")
	}
}
