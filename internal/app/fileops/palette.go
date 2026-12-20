package fileops

// The panel palette the running conversion's chip draws with. internal/theme
// is the one source; this package names the values it uses.

import (
	"fmt"
	"strconv"
	"strings"

	"rakko/internal/theme"
	"rakko/locales"
)

// chipH is the 22pt height of the notch band's activity capsule.
const chipH = 22

var (
	ink    = theme.Ink
	ink2   = theme.Ink2
	fill1  = theme.Fill1
	fill2  = theme.Fill2
	fill3  = theme.Fill3
	danger = theme.Danger
)

// convertProgress is the activity strip's title and step for a running job,
// the words the capsule shows while the panel is closed. The chip draws the
// same lines in its own row.
func convertProgress(l locales.Messages, j *convertJob) (string, bool) {
	if j == nil {
		return "", false
	}
	done, total := int(j.done.Load()), max(int(j.total.Load()), 1)
	title := l.StatusConvertTo(strings.ToUpper(convertExt(j.target)))
	switch j.target {
	case ToJPEG:
		title = l.StatusConvertTo("JPEG")
	case ToWord:
		title = l.StatusConvertTo("Word")
	case ToMergedPDF:
		title = l.StatusConvertMergePDF()
	case ToZip:
		title = l.StatusConvertZip()
	case ToLarge, ToMedium, ToSmall:
		title = l.StatusConvertShrink()
	case ToFit500, ToFit1M, ToFit2M, ToFit5M:
		title = l.StatusConvertCompress()
	case ToExtract:
		title = l.StatusConvertExtract()
	}
	step := fmt.Sprintf("%d/%d", min(done+1, total), total)
	if j.ocr.Load() {
		step = l.StatusConvertOCR(strconv.Itoa(min(done+1, total)), strconv.Itoa(total))
	}
	if j.cancel.Load() {
		step = l.StatusConvertCancel()
	}
	return l.StatusConvertLine(title, step), true
}
