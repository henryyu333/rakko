package shell

// Geometry both platforms share: noteFrameUnder stays the same, and
// clearShell runs everywhere. A macOS hardware notch sits in the menu bar,
// above the work area, so it leaves the note alone; a simulated notch or an
// island capsule lives inside the work area, so its notes start below it.

import (
	"testing"

	"github.com/egoist/mygo"

	appnote "rakko/internal/app/note"
)

// TestNoteClearShellModes verifies clearShell on both platforms:
//   - A macOS hardware notch sitting inside the menu bar (above area.Y) leaves
//     a top-clamped note untouched.
//   - An Island capsule inside the work area (macOS or Windows) pushes a
//     note placed under it below the capsule.
//   - A simulated Windows notch inside the work area pushes a note below it.
func TestNoteClearShellModes(t *testing.T) {
	// macOS hardware notch in menu bar: work area starts below notch (Y=38).
	macArea := mygo.Rectangle{X: 0, Y: 38, Width: 1470, Height: 918}
	macAnchor := mygo.Rectangle{X: 500, Y: 0, Width: 470, Height: 659}
	macFrame := appnote.FrameUnder(macAnchor, macArea)
	if macFrame.Y != macArea.Y {
		t.Fatalf("mac flipped note Y = %d, want %d", macFrame.Y, macArea.Y)
	}
	macNotch := &rakko{hasNotch: true, notchX: 645, notchY: 0, notchW: 180, notchH: 38}
	if got := macNotch.ClearShell(macFrame, macArea); got != macFrame {
		t.Fatalf("mac hardware notch moved note: got %+v, want %+v", got, macFrame)
	}

	// macOS Island mode: capsule lives inside the work area (a.y=macArea.Y).
	macIsland := &rakko{
		island: true, hasNotch: true,
		x: 735 - sheetW/2, y: macArea.Y, islandTop: 8,
		notchX: 645, notchW: 180, notchH: 32,
	}
	islandWantY := macIsland.islandRect().Y + macIsland.islandRect().Height + 6
	if got := macIsland.ClearShell(macFrame, macArea); got.Y != islandWantY {
		t.Fatalf("mac island clearShell = %+v, want Y=%d", got, islandWantY)
	}

	// Windows simulated notch and Island mode inside Y=0 work area.
	winArea := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	winAnchor := mygo.Rectangle{X: 618, Y: 0, Width: 685, Height: 659}
	winFrame := appnote.FrameUnder(winAnchor, winArea)
	if winFrame.Y != 0 {
		t.Fatalf("win flipped note Y = %d, want 0", winFrame.Y)
	}
	winShell := &rakko{hasNotch: true, notchX: 870, notchY: 0, notchW: 180, notchH: 32}
	if got := winShell.ClearShell(winFrame, winArea); got.Y != 38 {
		t.Fatalf("win notch clearShell = %+v, want Y=38", got)
	}
	winShell.island, winShell.islandTop = true, islandTopGap
	winShell.x = 960 - sheetW/2
	if wantY := winShell.islandRect().Y + winShell.islandRect().Height + 6; winShell.ClearShell(winFrame, winArea).Y != wantY {
		t.Fatalf("win island clearShell want Y=%d", wantY)
	}
}

func TestNoteClearShellVerticalOverlap(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}

	// Island in the lower half, note in the upper half: no vertical overlap, keep note in place.
	lowIsland := &rakko{island: true, hasNotch: true, x: 960 - sheetW/2, islandTop: 800}
	topNote := mygo.Rectangle{X: 800, Y: 50, Width: appnote.Width, Height: appnote.Height}
	if got := lowIsland.ClearShell(topNote, area); got != topNote {
		t.Fatalf("non-overlapping note moved: got %+v, want %+v", got, topNote)
	}

	// Island in the lower half, note overlaps it and cannot fit below: flip above the island.
	overlapLow := mygo.Rectangle{X: 800, Y: 680, Width: appnote.Width, Height: appnote.Height}
	wantAbove := lowIsland.islandRect().Y - 6 - appnote.Height
	if got := lowIsland.ClearShell(overlapLow, area); got.Y != wantAbove {
		t.Fatalf("overlapping note with no room below: got Y=%d, want %d", got.Y, wantAbove)
	}

	// Island in the upper half, note overlaps it and fits below: push below the island.
	highIsland := &rakko{island: true, hasNotch: true, x: 960 - sheetW/2, islandTop: 8}
	overlapHigh := mygo.Rectangle{X: 800, Y: 0, Width: appnote.Width, Height: appnote.Height}
	wantBelow := highIsland.islandRect().Y + highIsland.islandRect().Height + 6
	if got := highIsland.ClearShell(overlapHigh, area); got.Y != wantBelow {
		t.Fatalf("overlapping note under top island: got Y=%d, want %d", got.Y, wantBelow)
	}
}
