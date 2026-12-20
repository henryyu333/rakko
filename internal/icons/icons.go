// Package icons holds the 24 × 24 line glyphs the panel's features share.
// Symbol builds a stroked glyph, FillSymbol a solid one; the values below are
// the glyphs that more than one feature draws, so a feature never carries its
// own copy of another's icon.
package icons

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Symbol is the panel's 1.7pt line glyph.
func Symbol(paths string) *ui.SVG {
	return SymbolWidth(paths, 1.7)
}

// SymbolWidth is Symbol with a custom stroke width (the peek chevron uses
// the mock's heavier 2.2).
func SymbolWidth(paths string, w float64) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg" fill="none" stroke="currentColor" stroke-width="` + fmt.Sprintf("%g", w) + `" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

// FillSymbol is Symbol for solid glyphs (pin badge, transport controls): the
// path fills with currentColor instead of stroking it.
func FillSymbol(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg" fill="currentColor" stroke="none">` + paths + `</svg>`))
}

// The glyphs panel features share.
var (
	// Pin is the outline pin: keep-on-top, the grid's pin badge and the
	// list row's trailing mark.
	Pin = Symbol(`<path d="M12 17v5M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16h14v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1v3.76z"/>`)
	// PinFilled is Pin solid, drawn while an item is kept on top.
	PinFilled = FillSymbol(`<path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16h14v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7h1a2 2 0 0 0 0-4H8a2 2 0 0 0 0 4h1v3.76z"/><path d="M12 17v5" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"/>`)
	// Board is the whiteboard: a framed canvas with handles.
	Board = Symbol(`<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8M12 17v4M7 10.5l3-2.5 3 2.5 4-3.5"/>`)
	// Text is the text tool's T.
	Text = Symbol(`<path d="M5 5h14M12 5v14M8 19h8"/>`)
	// OCR is 框选文字: the four crop corners with text lines inside.
	OCR = Symbol(`<path d="M4 8V5a1 1 0 0 1 1-1h3M16 4h3a1 1 0 0 1 1 1v3M20 16v3a1 1 0 0 1-1 1h-3M8 20H5a1 1 0 0 1-1-1v-3"/><path d="M8 10h8M8 14h5"/>`)
	// Screenshot is the capture frame: crop corners with a window inside.
	Screenshot = Symbol(`<path d="M4 8V5a1 1 0 0 1 1-1h3M16 4h3a1 1 0 0 1 1 1v3M20 16v3a1 1 0 0 1-1 1h-3M8 20H5a1 1 0 0 1-1-1v-3"/><rect x="7" y="9" width="10" height="6" rx="1"/>`)
	// Note is the sticky note: a sheet with a curled corner.
	Note = Symbol(`<path d="M12 3.9H5.7a1.8 1.8 0 0 0-1.8 1.8v12.6a1.8 1.8 0 0 0 1.8 1.8h12.6a1.8 1.8 0 0 0 1.8-1.8v-6.3"/><path d="M17.7375 3.5625a0.9 0.9 0 0 1 2.7 2.7l-8.1117 8.1126a1.8 1.8 0 0 1-.7677.4545l-2.5857.756a0.45 0.45 0 0 1-.558-.558l.756-2.5857a1.8 1.8 0 0 1 .4554-.7668z"/>`)
	// Reveal is the folder that shows an item in Finder / Explorer.
	Reveal = Symbol(`<path d="M3.5 6.5A1.5 1.5 0 0 1 5 5h3.8L11 7h8a1.5 1.5 0 0 1 1.5 1.5v9.5A1.5 1.5 0 0 1 19 19.5H5a1.5 1.5 0 0 1-1.5-1.5z"/>`)
	// Image is the picture tool: a framed landscape.
	Image = Symbol(`<rect x="3" y="5" width="18" height="14" rx="2"/><circle cx="9" cy="10" r="1.6"/><path d="M21 16l-5-5-8 8"/>`)
	// Cup is the keep-awake mark: a steaming mug.
	Cup = Symbol(`<path d="M5 9h11v5a5 5 0 0 1-5 5h-1a5 5 0 0 1-5-5z"/><path d="M16 11h1.5a2.5 2.5 0 0 1 0 5H16M8 3v3M11 3v3M14 3v3"/>`)
	// Warn is the quiet alert mark on report notes.
	Warn = Symbol(`<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5v5.5M12 16.5v.1"/>`)
	// AppGlyph fills an app row when the app has no icon on disk.
	AppGlyph = Symbol(`<rect x="5" y="5" width="14" height="14" rx="3.5"/>`)
	// Convert is the report's file-conversion count.
	Convert = Symbol(`<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5M9 13h6M9 17h4"/>`)
	// TrayNav is the tray's own page mark.
	TrayNav = Symbol(`<path d="M4 13h4.5l1.5 2.5h4l1.5-2.5H20"/><path d="M5.5 6h13L20 13v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-5z"/>`)
	// Bolt is the charging mark on a battery badge; its 11 × 14 box keeps
	// the narrow glyph the badge was drawn for.
	Bolt = ui.MustParseSVG([]byte(`<svg viewBox="0 0 11 14" xmlns="http://www.w3.org/2000/svg"><path d="M6.5 0 0 8h4.5L3.8 14 11 5.5H6.3z" fill="currentColor"/></svg>`))
	// Minus and Plus zoom a canvas.
	Minus = Symbol(`<path d="M5 12h14"/>`)
	Plus  = Symbol(`<path d="M12 5v14M5 12h14"/>`)
	// Pencil is the freehand pen.
	Pencil = Symbol(`<path d="M4 20h4L19 9l-4-4L4 16z"/><path d="M13 7l4 4"/>`)
	// ShotRect, ShotUndo and ShotRedo are the capture and whiteboard
	// annotation controls.
	ShotRect = Symbol(`<rect x="4" y="5" width="16" height="14" rx="2"/>`)
	ShotUndo = Symbol(`<path d="M9 7L4 12l5 5"/><path d="M4 12h9a5 5 0 0 1 0 10h-2"/>`)
	ShotRedo = Symbol(`<path d="M15 7l5 5-5 5"/><path d="M20 12h-9a5 5 0 0 0 0 10h2"/>`)
	// Refresh is the retry arrow on the AI usage page and the app list.
	Refresh = Symbol(`<path d="M20 12a8 8 0 1 1-2.34-5.66M20 3.5v4.5h-4.5"/>`)
	// Gauge is the empty AI usage page's fallback mark.
	Gauge = Symbol(`<path d="M4 17a8 8 0 1 1 16 0"/><path d="M12 17l4.5-5"/><circle cx="12" cy="17" r="1.6"/>`)
	// File is a document: the generic file row and thumbnail fallback.
	File = Symbol(`<path d="M14 3H6v18h12V7zM14 3v5h4M9 12h6M9 16h6"/>`)
	// Close is the × that clears a temporary tray tile.
	Close = Symbol(`<path d="m6 6 12 12M18 6 6 18"/>`)
	// Trash is the remove/clear control.
	Trash = Symbol(`<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13"/>`)
	// TrayCollect is 收进托盘: the U-shaped tray with a down arrow.
	TrayCollect = Symbol(`<path d="M4.5 11v4.5A4.5 4.5 0 0 0 9 20h6a4.5 4.5 0 0 0 4.5-4.5V11"/><path d="M12 3.5v10m-3.5-3.5 3.5 3.5 3.5-3.5"/>`)
	// Shrink is 压缩: two corner arrows pulling in.
	Shrink = Symbol(`<path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7"/>`)
	// PDF is the 转成 PDF and Word cards' page glyph.
	PDF = Symbol(`<path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z"/><path d="M14 3v5h5"/>`)
	// Doc is a page with a W: 转成 Word.
	Doc = Symbol(`<path d="M14 3v4a1 1 0 0 0 1 1h4"/><path d="M17 21h-10a2 2 0 0 1 -2 -2v-14a2 2 0 0 1 2 -2h7l5 5v11a2 2 0 0 1 -2 2"/><path d="M9 12l1.333 5l1.667 -4l1.667 4l1.333 -5"/>`)
	// Unzip and Zip are the archive actions.
	Unzip = Symbol(`<path d="M4 7h16v13H4z"/><path d="M4 7l2-3h12l2 3M12 10v6M9.5 13.5L12 16l2.5-2.5"/>`)
	Zip   = Symbol(`<path d="M4 7h16v13H4z"/><path d="M4 7l2-3h12l2 3M11 10h2M11 13h2M11 16h2"/>`)
	// Share is the AirDrop mark.
	Share = Symbol(`<path d="M5.6 15.5a8 8 0 1 1 12.8 0"/><path d="M8.5 13a4.5 4.5 0 1 1 7 0"/><path d="M12 14l-4 6h8z"/>`)
)

// The glyphs the closed shell and the app switcher share.
var (
	// Apps is the app switcher's nine dots.
	Apps = FillSymbol(`<circle cx="6" cy="6" r="1.9"/><circle cx="12" cy="6" r="1.9"/><circle cx="18" cy="6" r="1.9"/><circle cx="6" cy="12" r="1.9"/><circle cx="12" cy="12" r="1.9"/><circle cx="18" cy="12" r="1.9"/><circle cx="6" cy="18" r="1.9"/><circle cx="12" cy="18" r="1.9"/><circle cx="18" cy="18" r="1.9"/>`)
	// More is the overflow's three dots.
	More = FillSymbol(`<circle cx="5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="19" cy="12" r="1.8"/>`)
	// ChevronUp and ChevronDown are the peek family's fold arrows; the down
	// one carries the mock's heavier stroke.
	ChevronUp   = Symbol(`<path d="M6 15l6-6 6 6"/>`)
	ChevronDown = SymbolWidth(`<path d="M6 9l6 6 6-6"/>`, 2.2)
)
