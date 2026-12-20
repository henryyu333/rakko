package capture

// 「框选文字」：用户在屏幕上框一块区域，区域里的文字识别后直接进剪贴板，
// 刘海用完成胶囊报结果（设计稿第 5 节）。框选界面是系统 screencapture
// 自己的（十字光标、Esc 取消、空格切窗口模式），识别走全应用同一把锁的
// platform.RecognizeText —— 后台索引正在识别时框选排队，队列加运行超过
// OCRProgressDelay 就在刘海上亮「正在识别…」的进行中胶囊。
//
// 屏幕录制权限只读预检（CGPreflightScreenCaptureAccess）不会弹框：没有
// 权限时先展开面板出说明卡，「打开系统设置」才是用户主动发起的申请。
// 启动时不检查、不申请。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/icons"
	"rakko/internal/l10n"
	"rakko/internal/theme"
)

// OCRProgressDelay 是识别（含在后台索引后排队）能安静跑完的窗口：超过它
// 刘海才长出「正在识别…」的橙点呼吸胶囊（design §5 完成图）。
const OCRProgressDelay = 250 * time.Millisecond

// StartScreenOCR is 「框选文字」's one entry for every trigger: the ⌃⌥O
// shortcut, the tray menu and the tools page's card (runToolCard). The
// whole start runs on the UI thread so the permission sheet and the
// capture flag stay single-owner; the interactive capture and
// recognition run off it.
func (f *Feature) StartScreenOCR() {
	f.seams.OCRDispatch(func() {
		switch {
		case f.ocrScan:
			// One capture at a time.
			return
		case f.ocrSheet:
			// The permission card is up: the key updates it to the capture
			// this attempt asked for instead of being swallowed.
			f.ocrSheetShot = false
			f.ocrSheetGranted = false
			f.bumpSheet()
			if f.host.HasWindow() {
				f.host.InvalidatePanel()
			}
			return
		case !f.seams.OCRPreflight():
			// No prompt from us: the panel opens on the current page's
			// stage with the permission card instead (design §5).
			f.ocrSheet = true
			f.ocrSheetShot = false
			f.bumpSheet()
			if !f.host.PanelVisible() {
				f.host.ShowPanel()
			} else if f.host.HasWindow() {
				f.host.InvalidatePanel()
			}
			return
		}
		f.ocrScan = true
		f.ocrBusyAt = time.Now()
		f.ocrRunID++
		keepPanel := f.host.PanelFullyOpen()
		hideFirst := !keepPanel && f.host.PanelShown()
		f.ocrRestoreKeys = false
		if hideFirst {
			f.host.Hide()
		} else if keepPanel {
			f.ocrRestoreKeys = f.host.CaptureKeys()
		}
		timer := f.seams.OCRAfter(OCRProgressDelay, func() {
			// The timer fires on its own goroutine: the window and the
			// monitor are the main thread's, so both the repaint and the
			// wake are dispatched, never touched here.
			f.seams.OCRDispatch(func() {
				f.host.InvalidatePanel() // wakes the live progress capsule
				f.host.Wake()
			})
		})
		f.seams.OCRWork(func() { f.screenOCRRound(timer, hideFirst) })
	})
}

// screenOCRRound is the worker half: capture, recognize under the app's
// one Vision lock, then hand the verdict to the main thread. Nothing it
// fails to produce (Esc, denial, an unreadable shot) says anything.
func (f *Feature) screenOCRRound(timer *time.Timer, waitPanel bool) {
	if waitPanel && OCRPanelSettle > 0 {
		f.seams.OCRSleep(OCRPanelSettle)
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("rakko-ocr-%d.png", os.Getpid()))
	defer os.Remove(path)
	if err := f.seams.OCRCapture(path); err != nil {
		f.seams.OCRDispatch(func() { f.finishScreenOCR(timer, "", false, nil) })
		return
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		f.seams.OCRDispatch(func() { f.finishScreenOCR(timer, "", false, nil) })
		return
	}
	lines, err := f.seams.OCRRecognize(path)
	text := joinOCRLines(lines)
	f.seams.OCRDispatch(func() { f.finishScreenOCR(timer, text, true, err) })
}

// finishScreenOCR lands the verdict on the UI thread: the progress capsule
// clears with the flag, and the result reuses 「识别文字并复制」's wording —
// success counts runes, nothing found stays a neutral info line.
func (f *Feature) finishScreenOCR(timer *time.Timer, text string, produced bool, err error) {
	timer.Stop()
	f.ocrScan = false
	restoreKeys := f.ocrRestoreKeys
	f.ocrRestoreKeys = false
	if restoreKeys && f.host.PanelVisible() {
		if f.host.FocusMode() {
			f.host.FocusPanel()
		} else {
			f.host.HoldKeys()
		}
	}
	f.host.SyncOnboardingKeys()
	switch {
	case err != nil:
		f.host.Report(err)
	case !produced:
		// Esc 取消与系统拒绝都是安静地结束：设计稿 §5，Esc 不提示。
		// A toast would repaint on its own; the silent end must too, or
		// the live progress capsule breathes one more beat (~400ms).
		f.host.InvalidatePanel()
	case text == "":
		f.host.ToastInfo(f.host.Loc().OcrNoText(), time.Now().Add(3*time.Second))
	default:
		// A capture whose text reached the pasteboard is one completed
		// 框选文字 for the 每周简报; Esc, a refusal, an empty capture and a
		// failed copy never count.
		copied, recordErr := f.host.CopyOCRText(text)
		if copied {
			f.host.ScreenTextCaptured()
		}
		f.toastOCRCopy(text, copied, recordErr)
	}
}

// toastOCRCopy reports how copying recognized text ended. A copy that
// never reached the pasteboard was already reported by the shell, and the
// success line — rune count, green dot — only appears when both the copy
// and its record went through. A lost record keeps the 已复制 part and
// names the failure, with the error dot, so the user knows the words are
// on the pasteboard but not in the clipboard page.
func (f *Feature) toastOCRCopy(text string, copied bool, recordErr error) {
	switch {
	case !copied:
	case recordErr != nil:
		f.host.ToastError(f.host.Loc().ItemOCRCopyRecordFailed(recordErr.Error()), time.Time{})
	default:
		f.host.ToastOK(f.host.Loc().ItemOCRCopied(utf8.RuneCountInString(text)),
			time.Now().Add(3*time.Second))
	}
}

// CopyDroppedText is 识别文字并复制 for files dropped on the 框选文字
// card: the paths never become tray items — each is recognized off the
// main thread under the same Vision lock, and the verdict reuses
// finishScreenOCR's wording. A file that fails is skipped; a batch with
// nothing recognized reports the last error.
func (f *Feature) CopyDroppedText(paths []string) {
	if f.ocrScan {
		// One round at a time, same as StartScreenOCR: a drop landing
		// while a capture (or an earlier batch) is still recognizing
		// must not start a second round — the two would share ocrScan,
		// so the first to finish would kill the other's progress
		// capsule and re-arm a new box early.
		f.host.ToastProgress(f.host.Loc().OcrBusy(), time.Now().Add(3*time.Second))
		return
	}
	f.ocrScan = true
	f.ocrBusyAt = time.Now()
	f.ocrRunID++
	timer := f.seams.OCRAfter(OCRProgressDelay, func() {
		// Same as the capture round: the timer's goroutine dispatches the
		// repaint and the monitor wake to the main thread.
		f.seams.OCRDispatch(func() {
			f.host.InvalidatePanel() // wakes the live progress capsule
			f.host.Wake()
		})
	})
	f.seams.OCRWork(func() {
		var parts []string
		var lastErr error
		for _, p := range paths {
			lines, err := f.seams.OCRRecognize(p)
			if err != nil {
				lastErr = err
				continue
			}
			if text := joinOCRLines(lines); text != "" {
				parts = append(parts, text)
			}
		}
		err := lastErr
		if len(parts) > 0 {
			err = nil
		}
		text := strings.Join(parts, "\n")
		f.seams.OCRDispatch(func() { f.finishScreenOCR(timer, text, true, err) })
	})
}

// LiveStatus is the capsule's running-job line while a screen OCR is
// under way longer than OCRProgressDelay; before that the round usually
// ends before the words would help.
func (f *Feature) LiveStatus(now time.Time) (string, any, bool) {
	if !f.ocrScan || now.Sub(f.ocrBusyAt) < OCRProgressDelay {
		return "", nil, false
	}
	return f.host.Loc().OcrProgress(), f.ocrRunID, true
}

// SheetStage is the permission card that replaces the current page's
// stage while the sheet is up (design §5): icon, title, the privacy line
// (only the picked region, on-device, no screenshot kept) plus the
// relaunch note — a grant only reaches CGPreflightScreenCaptureAccess on
// the next launch — and the two actions.
func (f *Feature) SheetStage() {
	f.ensureSheetSignals()
	ui.Dynamic(func() {
		_ = f.sheetRev.Get()
		l := l10n.Loc()
		title := l.OcrPermissionTitle()
		var glyph *ui.SVG = icons.OCR
		if f.ocrSheetShot {
			title = l.ShotPermissionTitle()
			glyph = icons.Screenshot
		}
		if f.ocrSheetGranted {
			// Second step: the user has opened System Settings; the grant only
			// reaches the cached preflight on the next launch, so the card says
			// so and offers the Settings page's own relaunch button.
			title = l.PermRelaunchStep()
		}
		card := ui.Row().Key("ocr-sheet").Style(s.Margin(0, 0, 6, 0), s.Radius(14), s.Background(theme.Fill1), s.Padding(16, 16, 16, 16), s.Gap(14), s.Align(s.Start))
		card.Children(func() {
			chip := ui.Column().Key("ic").Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(theme.Fill2), s.Align(s.Center), s.Justify(s.Center))
			chip.Children(func() {
				ui.Icon(glyph).Style(s.Width(18), s.Height(18), s.TextColor(theme.Ink))
			})
			ui.Column().Key("txt").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(theme.Ink))
				ui.Row().Key("acts").Style(s.Gap(8), s.Margin(10, 0, 0, 0)).Children(func() {
					primaryLabel := l10n.OSText(l.OcrOpenSettings(), l.OcrOpenSettingsWin())
					if f.ocrSheetGranted {
						primaryLabel = l.PermRelaunchButton()
					}
					primary := ui.ButtonBase().Key("grant").Style(s.Height(24), s.Radius(12), s.Padding(0, 10, 0, 10), s.Background(theme.Accent), s.Align(s.Center), s.Justify(s.Center)).Label(primaryLabel)
					primary.Children(func() {
						ui.Text(primaryLabel).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(600), s.TextColor(theme.Ink))
					})
					primary.OnClick(func() {
						if f.ocrSheetGranted {
							f.host.Relaunch()
						} else {
							f.seams.OCRGrant()
							f.ocrSheetGranted = true
							f.bumpSheet()
							if f.host.HasWindow() {
								f.host.InvalidatePanel()
							}
						}
					})
					cancel := ui.ButtonBase().Key("cancel").Style(
						s.Height(24), s.Radius(12), s.Padding(0, 10, 0, 10),
						s.Background(theme.Fill1), s.Hover(s.Background(theme.Fill2)),
						s.Align(s.Center), s.Justify(s.Center),
					).Label(l.Cancel())
					cancel.Children(func() {
						ui.Text(l.Cancel()).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(600), s.TextColor(theme.Ink))
					})
					cancel.OnClick(func() {
						f.CancelSheet()
						if f.host.HasWindow() {
							f.host.InvalidatePanel()
						}
					})
				})
			})
		})
	})
}
