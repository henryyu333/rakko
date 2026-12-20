package shell

// The card pieces the shell itself owns: the surface geometry and the
// conversion bookkeeping. The drawing skeleton lives in internal/app/tools.

import (
	appfileops "rakko/internal/app/fileops"
	apptools "rakko/internal/app/tools"
	"rakko/internal/layout"
)

// cardW is a card's width on a surface: the grid's cell or the desktop
// window's card width (the pin widens the widgets that need it).
func cardW(spec layout.Card, surf apptools.Surface) float32 {
	if surf == apptools.SurfaceDesktop {
		return float32(pinCardWidth(spec.ID, spec.Cols()))
	}
	return apptools.ColW(spec.Cols())
}

// toolCardBusy reports whether this action card's own conversion is running:
// it draws the spinning glyph instead of dimming (v2 §4).
func (a *rakko) toolCardBusy(id string) bool {
	if a.fileops == nil {
		return false
	}
	target, ok := a.fileops.RunningTarget()
	return ok && cardForConvertTarget(target) == id
}

// cardForConvertTarget maps a running conversion to the card that started it
// (the tray's menu and a card share the target).
func cardForConvertTarget(t appfileops.Target) string {
	switch t {
	case appfileops.ToPDF, appfileops.ToMergedPDF:
		return "topdf"
	case appfileops.ToJPEG:
		return "tojpeg"
	case appfileops.ToWord:
		return "toword"
	case appfileops.ToExtract:
		return "extract"
	case appfileops.ToZip:
		return "zip"
	case appfileops.ToFit500, appfileops.ToFit1M, appfileops.ToFit2M, appfileops.ToFit5M:
		return "fit1m"
	case appfileops.ToLarge, appfileops.ToMedium, appfileops.ToSmall:
		return "resize"
	}
	return ""
}
