//go:build darwin

package shell

// TestUIGallery renders Rakko's headlessly drawable interfaces and their key
// states to PNGs — one per language — for the local 界面总览 page. It runs
// only with RAKKO_GALLERY=<output dir> and writes <ID>-zh.png / <ID>-en.png
// plus items.json describing the set. Nothing here asserts behaviour; the
// only checks are that every entry rendered and that no file was empty.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"rakko/internal/agentnotify"
	"rakko/internal/aiusage"
	appswitch "rakko/internal/app/appswitch"
	appcapture "rakko/internal/app/capture"
	appcompanion "rakko/internal/app/companion"
	appfileops "rakko/internal/app/fileops"
	appnote "rakko/internal/app/note"
	appprefs "rakko/internal/app/prefs"
	apptools "rakko/internal/app/tools"
	apptray "rakko/internal/app/tray"
	appupdate "rakko/internal/app/update"
	appusage "rakko/internal/app/usage"
	"rakko/internal/filekind"
	"rakko/internal/layout"
	"rakko/internal/lyrics"
	"rakko/internal/note"
	"rakko/internal/photo"
	"rakko/internal/platform"
	"rakko/internal/settings"
	"rakko/internal/store"
	"rakko/locales"
)

// The gallery's backdrop: the light desktop the island smoke shots use, and
// a dark menu-bar strip above a notch shell so the ears stay readable.
var (
	galleryDesktop = color.RGBA{0xEC, 0xED, 0xEF, 0xFF}
	galleryMenuBar = color.RGBA{0x28, 0x28, 0x2B, 0xFF}
	galleryMenuH   = 32 // points of menu bar above a notch shell
)

const galleryScale = 2

// galleryExtra is an intermediate animation frame of an entry: the suffix
// goes into its file name (ID-t1-zh.png) and the picture is the tester's
// image at that moment.
type galleryExtra struct {
	suffix string
	img    *image.RGBA
}

// galleryRender is what one entry's build produces: the settled tester that
// becomes the entry's picture, plus any frozen intermediate frames.
type galleryRender struct {
	view   *ui.Tester
	extras []galleryExtra
}

// galleryItem is one row of the gallery: a stable id, its group and Chinese
// heading, a short state line, and the build.
type galleryItem struct {
	ID     string
	Group  string
	Title  string
	State  string
	Wide   bool // the picture is at least 600pt wide
	Notch  bool // composite under a menu bar strip
	Art    bool // needs the otter artwork; skipped (and marked) without it
	Build  func(t *testing.T, lang string) galleryRender
	frames []string // extra-frame suffixes, filled while rendering
}

type galleryMeta struct {
	ID      string            `json:"id"`
	Group   string            `json:"group"`
	Title   string            `json:"title"`
	State   string            `json:"state"`
	Files   map[string]string `json:"files,omitempty"`
	Frames  []string          `json:"frames"`
	Wide    bool              `json:"wide"`
	Missing string            `json:"missing"`
}

type galleryManifest struct {
	Items []*galleryMeta `json:"items"`
}

// TestUIGallery is the whole gallery. RAKKO_GALLERY names the output
// directory; elsewhere it skips so `go test ./internal/app/shell` stays fast.
func TestUIGallery(t *testing.T) {
	out := os.Getenv("RAKKO_GALLERY")
	if out == "" {
		t.Skip("set RAKKO_GALLERY=<dir> to write the UI gallery")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	art := galleryStageOtter(t)
	items := galleryItems()
	metas := make([]*galleryMeta, len(items))
	for i := range items {
		metas[i] = &galleryMeta{
			ID: items[i].ID, Group: items[i].Group, Title: items[i].Title,
			State: items[i].State, Wide: items[i].Wide, Files: map[string]string{},
			Frames: []string{},
		}
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		short := galleryLangShort(lang)
		for i := range items {
			it := &items[i]
			meta := metas[i]
			if it.Art && !art {
				meta.Missing = "otter art"
				continue
			}
			if meta.Missing != "" {
				continue
			}
			render := it.Build(t, lang)
			if render.view == nil {
				t.Fatalf("%s: no view", it.ID)
			}
			name := fmt.Sprintf("%s-%s.png", it.ID, short)
			galleryWrite(t, out, name, render.view.Image(), it.Notch)
			meta.Files[short] = name
			for _, ex := range render.extras {
				frameName := fmt.Sprintf("%s-%s-%s.png", it.ID, ex.suffix, short)
				galleryWrite(t, out, frameName, ex.img, it.Notch)
				meta.Frames = append(meta.Frames, frameName)
			}
		}
	}
	data, err := json.MarshalIndent(galleryManifest{Items: metas}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "items.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("gallery: %d entries in %s", len(items), out)
}

func galleryLangShort(lang string) string {
	if strings.HasPrefix(lang, "zh") {
		return "zh"
	}
	return "en"
}

// galleryStageOtter points the artwork loader at the resources folder the
// build ships, so the otter renders in the panel, drop zone, pet and
// settings. It reports whether a resting pose decoded.
func galleryStageOtter(t *testing.T) bool {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "resources", "otter"))
	if err != nil {
		return false
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) == 0 {
		return false
	}
	old := launchSeams.CompanionSeams
	launchSeams.CompanionSeams = func() appcompanion.Seams {
		seams := old()
		seams.OtterDir = func() string { return dir }
		return seams
	}
	t.Cleanup(func() {
		launchSeams.CompanionSeams = old
	})

	f := appcompanion.NewWithSeams(nil, launchSeams.CompanionSeams())
	return f.ArtAvailable()
}

// galleryWrite composites the transparent tester picture onto the desktop
// (and, for a notch shell, a menu-bar strip) and writes the PNG.
func galleryWrite(t *testing.T, dir, name string, src *image.RGBA, notch bool) {
	t.Helper()
	if src == nil {
		t.Fatalf("%s: nil image", name)
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{galleryDesktop}, image.Point{}, draw.Src)
	if notch {
		band := int(galleryMenuH * galleryScale)
		band = min(band, dst.Bounds().Dy())
		draw.Draw(dst, image.Rect(0, 0, dst.Bounds().Dx(), band),
			&image.Uniform{galleryMenuBar}, image.Point{}, draw.Src)
	}
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, dst); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// galleryView makes a tester for a view, at 2× and in the requested
// language, and settles its first two frames.
func galleryView(t *testing.T, lang string, view func(), w, h int) *ui.Tester {
	t.Helper()
	v := newRealTester(view, float32(w), float32(h))
	v.SetLocale(lang)
	v.SetScale(galleryScale)
	v.Frame()
	v.Frame()
	return v
}

// galleryPanel renders a rakko's own view at 2× in a language and settles
// it. The rakko's app-level locale follows so strings measured outside the
// frame (result rows, notices) match the picture.
func galleryPanel(t *testing.T, lang string, a *rakko, w, h int) *ui.Tester {
	t.Helper()
	return galleryPanelPrepared(t, lang, a, w, h, nil)
}

// galleryPanelPrepared is galleryPanel with a chance to settle fixture state
// against the tester's own clock after it exists. Animations that start from
// the tester's fixed clock (a held approval button) otherwise pick up the few
// microseconds between time.Now and the tester, which is enough to move an
// antialiased edge by one pixel.
func galleryPanelPrepared(t *testing.T, lang string, a *rakko, w, h int, prepare func(v *ui.Tester)) *ui.Tester {
	t.Helper()
	a.locale = lang
	v := newRealTester(a.view, float32(w), float32(h))
	v.SetLocale(lang)
	v.SetScale(galleryScale)
	if prepare != nil {
		prepare(v)
	}
	v.Frame()
	v.Frame()
	return v
}

// gallerySettle advances a tester a few frames so a spring comes to rest.
func gallerySettle(v *ui.Tester) {
	for range 3 {
		v.Advance(400 * time.Millisecond)
		v.Frame()
	}
}

// galleryItems is the whole inventory, in the order the overview page lists
// it: groups A…M.
func galleryItems() []galleryItem {
	items := galleryGroupA()
	items = append(items, galleryGroupB()...)
	items = append(items, galleryGroupC()...)
	items = append(items, galleryGroupD()...)
	items = append(items, galleryGroupE()...)
	items = append(items, galleryGroupF()...)
	items = append(items, galleryGroupG()...)
	items = append(items, galleryGroupH()...)
	items = append(items, galleryGroupI()...)
	items = append(items, galleryGroupJ()...)
	items = append(items, galleryGroupK()...)
	items = append(items, galleryGroupL()...)
	items = append(items, galleryGroupM()...)
	items = append(items, galleryGroupU()...)
	items = append(items, galleryGroupN()...)
	items = append(items, galleryGroupV()...)
	return items
}

// --- V: agent approvals ---

// galleryQuote writes a string as a JSON literal for a fixture payload.
func galleryQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// galleryApproval is one approval card state on one shell. The fixture
// builds a request through the same analysis and queue the app uses.
func galleryApproval(kind string, island bool) func(t *testing.T, lang string) galleryRender {
	return func(t *testing.T, lang string) galleryRender {
		a := liveRakko()
		a.settings.Approval.Enabled = true
		a.island = island
		a.usage = appusage.NewWithSeams(a, appusage.Deps{
			GoWork: func(fn func()) { fn() },
		}, usageSeamsWith(func(fn func()) { fn() }))

		zh := lang != "en"
		desc := map[bool][3]string{
			true:  {"运行测试并生成覆盖率报告", "清理构建产物后重新编译", "清理构建产物"},
			false: {"Run the tests and write a coverage report", "Clean the build and compile the release", "Clean the build directory"},
		}[zh]
		d := func(which int) string { return desc[which] }
		tool, input := "claude", `{"command":"npm test -- --coverage","description":`+galleryQuote(d(0))+`}`
		switch kind {
		case "risky", "hold", "late", "queue":
			tool, input = "claude", `{"command":"rm -rf build && make release","description":`+galleryQuote(d(1))+`}`
		case "expanded":
			desc := "想修改 2 个文件"
			if !zh {
				desc = "Edit 2 files"
			}
			tool, input = "codex", `{"input":"*** Begin Patch\n*** Update File: cmd/rakko/agent_notify.go\n@@\n-old\n+new\n*** Update File: internal/agentnotify/socket.go\n@@\n-a\n+b\n+c\n*** End Patch","description":`+galleryQuote(desc)+`}`
		case "denied":
			tool, input = "claude", `{"command":"git clean -fdx","description":`+galleryQuote(d(2))+`}`
		case "expired":
			tool, input = "codex", `{"command":"npm publish --access public"}`
		}
		ask := agentnotify.Ask{
			V: 2, Kind: "ask", ID: fmt.Sprintf("%032d", 900), Tool: agentnotify.Tool(tool),
			Event: "PermissionRequest", Session: "gallery", Cwd: "/tmp/rakko-demo",
			ToolName: "Bash", Input: json.RawMessage(input),
		}
		now := time.Now()
		ap, ok := appusage.Preview(a.usage, ask, now, kind)
		if !ok {
			t.Fatal("analysis failed")
		}
		if kind == "queue" {
			appusage.PreviewQueue(a.usage, 2)
		}
		a.live.queued = []liveEvent{{kind: liveAgentAsk, card: ap}}
		a.liveNow(now, true)
		a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
		w, h := ap.Size()
		winW := int(max(w+80, 400))
		prepare := func(v *ui.Tester) {
			if kind == "hold" {
				// BeginHold uses the caller's clock; the card draws with the
				// tester's still clock. Start the hold from that clock so the
				// fill is exactly 380 ms of the 600 ms design, every run.
				ap.BeginHold(time.Now().Add(-380 * time.Millisecond))
			}
		}
		return galleryRender{view: galleryPanelPrepared(t, lang, a, winW, int(h)+90, prepare)}
	}
}

func galleryGroupV() []galleryItem {
	const g = "Agent 审批"
	plain := galleryApproval("plain", false)
	return []galleryItem{
		{ID: "V1", Group: g, Title: "审批卡", State: "无风险 · 单击允许", Notch: true, Build: plain},
		{ID: "V2", Group: g, Title: "审批卡", State: "有风险 · 按住允许 63%", Notch: true, Build: galleryApproval("hold", false)},
		{ID: "V3", Group: g, Title: "审批卡", State: "已等 33 秒 · 警示色", Notch: true, Build: galleryApproval("late", false)},
		{ID: "V4", Group: g, Title: "审批卡", State: "已超时 · 交回终端", Notch: true, Build: galleryApproval("expired", false)},
		{ID: "V5", Group: g, Title: "审批卡", State: "已拒绝", Notch: true, Build: galleryApproval("denied", false)},
		{ID: "V6", Group: g, Title: "审批卡", State: "展开 · 文件列表与增删行", Notch: true, Build: galleryApproval("expanded", false)},
		{ID: "V7", Group: g, Title: "审批卡", State: "排队 · +2", Notch: true, Build: galleryApproval("queue", false)},
		{ID: "V8", Group: g, Title: "审批卡", State: "灵动岛 · 无风险", Build: galleryApproval("plain", true)},
		{ID: "V9", Group: g, Title: "审批卡", State: "灵动岛 · 有风险按住", Build: galleryApproval("hold", true)},
		{ID: "V10", Group: g, Title: "审批卡", State: "灵动岛 · 已等 33 秒", Build: galleryApproval("late", true)},
		{ID: "V11", Group: g, Title: "审批卡", State: "灵动岛 · 已超时", Build: galleryApproval("expired", true)},
		{ID: "V12", Group: g, Title: "审批卡", State: "灵动岛 · 已拒绝", Build: galleryApproval("denied", true)},
		{ID: "V13", Group: g, Title: "审批卡", State: "灵动岛 · 展开文件列表", Build: galleryApproval("expanded", true)},
		{ID: "V14", Group: g, Title: "审批卡", State: "灵动岛 · +2 排队", Build: galleryApproval("queue", true)},
	}
}

// --- A: the closed notch ---

func galleryGroupA() []galleryItem {
	const g = "刘海收起态与提示"
	return []galleryItem{
		{ID: "A1", Group: g, Title: "小箭头", State: "悬停 · 没有播放器", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 90)}
		}},
		{ID: "A2", Group: g, Title: "两翼", State: "播放中 · 封面与均衡器", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			fakeTrack(a, true)
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 90)}
		}},
		{ID: "A3", Group: g, Title: "两翼", State: "暂停", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			fakeTrack(a, false)
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 90)}
		}},
		{ID: "A4", Group: g, Title: "松开放入", State: "文件拖到刘海带上", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.dragging, a.dropHot = true, true
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 110)}
		}},
		{ID: "A5", Group: g, Title: "拖拽提示", State: "文件在菜单栏下方经过", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.dragging = true
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 80)}
		}},
		{ID: "A6", Group: g, Title: "松开放回", State: "固定卡片拖到刘海上", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.pinReturning = true
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 110)}
		}},
		{ID: "A7", Group: g, Title: "松开收进刘海", State: "桌宠拖到刘海上", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.companionFeature().SetReturningForTest(true)
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 110)}
		}},
		{ID: "A8", Group: g, Title: "完成胶囊", State: "成功 · 绿色对勾", Notch: true, Build: galleryCapsule("已转换 3 项", "Converted 3 items", statusOK)},
		{ID: "A9", Group: g, Title: "完成胶囊", State: "失败 · 红色感叹号与一次抖动", Notch: true, Build: galleryCapsule("压缩失败 · 磁盘空间不足", "Compression failed · Not enough disk space", statusErr)},
		{ID: "A10", Group: g, Title: "完成胶囊", State: "信息 · 灰色圆点", Notch: true, Build: galleryCapsule("没有识别到文字", "No text found", statusInfo)},
		{ID: "A11", Group: g, Title: "完成胶囊", State: "进行中 · 呼吸的橙点", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionWindow()
			a.settings = settings.Default()
			startLiveJob(a)
			a.visible, a.progress = false, 0
			v := galleryPanel(t, lang, a, sheetW, 90)
			grownCapsule(a, v)
			v.Frame()
			return galleryRender{view: v}
		}},
		{ID: "A12", Group: g, Title: "实时活动", State: "充电 · 80%", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			l := galleryLoc(lang)
			return liveEvent{kind: liveCharging, label: l.LiveCharging(), pct: 80}
		})},
		{ID: "A13", Group: g, Title: "实时活动", State: "充满 · 100%", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			l := galleryLoc(lang)
			return liveEvent{kind: liveCharged, label: l.LiveCharged(), pct: 100}
		})},
		{ID: "A14", Group: g, Title: "实时活动", State: "低电量 · 10%", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			l := galleryLoc(lang)
			return liveEvent{kind: liveLow, label: l.LiveLow(), pct: 10}
		})},
		{ID: "A15", Group: g, Title: "实时活动", State: "下载进度 · 环形进度 42%", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := liveRakko()
			a.settings.LiveActivities.Downloads = true
			mountDownloads(a, apptools.NewDownloadsForTest(a, []apptools.DownloadFile{{Name: "Xcode_16.2.xip", Done: 4200, Total: 10000}}))
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 90)}
		}},
		{ID: "A16", Group: g, Title: "实时活动", State: "下载未知 · 旋转弧与已收字节", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := liveRakko()
			a.settings.LiveActivities.Downloads = true
			mountDownloads(a, apptools.NewDownloadsForTest(a, []apptools.DownloadFile{{Name: "movie.mp4", Done: 84 * 1024 * 1024}}))
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 90)}
		}},
		{ID: "A17", Group: g, Title: "实时活动", State: "耳机 · 左 80% 右 78% 盒 50%", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			return liveEvent{kind: liveHeadset, label: "AirPods Pro",
				levels: []batteryLevel{{part: batteryLeft, pct: 80}, {part: batteryRight, pct: 78}, {part: batteryCase, pct: 50}}}
		})},
		{ID: "A18", Group: g, Title: "实时活动", State: "耳机 · 已连接（没有电量）", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			return liveEvent{kind: liveHeadset, label: "AirPods Pro"}
		})},
		{ID: "A19", Group: g, Title: "实时活动", State: "耳机 · 已断开", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			return liveEvent{kind: liveHeadsetOff, label: "AirPods Pro"}
		})},
		{ID: "A20", Group: g, Title: "实时活动", State: "下载完成 · 文件名中途省略", Notch: true, Build: galleryLive(func(lang string) liveEvent {
			return liveEvent{kind: liveDownloadDone, label: "WWDC-2026-session-notes.pdf",
				paths: []string{"/tmp/WWDC-2026-session-notes.pdf"}}
		})},
		{ID: "A21", Group: g, Title: "Agent 完成卡片", State: "工具 + 任务两行", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := liveRakko()
			a.settings.AgentNotify.Enabled = true
			a.usage = appusage.NewWithSeams(a, appusage.Deps{
				GoWork: func(fn func()) { fn() },
			}, usageSeamsWith(func(fn func()) { fn() }))
			task := "整理发布说明并更新 CHANGELOG"
			if lang == "en" {
				task = "Write the release notes and update the CHANGELOG"
			}
			a.usage.PushAgentDone(agentnotify.ToolCodex, task)
			a.liveNow(time.Now(), true)
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW, 130)}
		}},
		{ID: "A22", Group: g, Title: "应用两翼", State: "固定 4 + 运行中 3 + 更多", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.dataDir = t.TempDir() // SetFixtureForTest saves the pinned list
			a.settings = settings.Default()
			a.appSwitch().SetFixtureForTest(appswitch.Fixture{
				On:     true,
				Sel:    1,
				Pinned: []string{"com.apple.finder", "com.apple.Safari", "com.apple.Terminal", "com.apple.Notes"},
				Running: []platform.RunningApp{
					{AppID: "com.apple.finder", Name: "访达", PID: 101},
					{AppID: "com.apple.Terminal", Name: "终端", PID: 103},
					{AppID: "com.apple.dt.Xcode", Name: "Xcode", PID: 105},
					{AppID: "com.tinyspeck.slackmacgap", Name: "Slack", PID: 106},
					{AppID: "us.zoom.xos", Name: "zoom.us", PID: 107},
				},
				Paths: map[string]string{"com.apple.Safari": "/Safari.app", "com.apple.Notes": "/Notes.app"},
				Names: map[string]string{"com.apple.Safari": "Safari", "com.apple.Notes": "备忘录"},
			})
			a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 2560, Height: 1415}
			a.dispBounds = a.dispWork
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, 800, 110)}
		}},
		{ID: "A23", Group: g, Title: "编辑常用应用", State: "更多浮层 · 管理列表", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionRakko()
			a.dataDir = t.TempDir() // SetFixtureForTest saves the pinned list
			a.settings = settings.Default()
			inst := []mygo.InstalledApp{
				{ID: "com.apple.finder", Name: "访达"},
				{ID: "com.apple.Safari", Name: "Safari"},
				{ID: "com.apple.dt.Xcode", Name: "Xcode"},
				{ID: "com.tinyspeck.slackmacgap", Name: "Slack"},
				{ID: "com.apple.Preview", Name: "预览"},
			}
			a.appSwitch().SetFixtureForTest(appswitch.Fixture{
				On: true, More: true, Manage: true,
				Pinned: []string{"com.apple.finder", "com.apple.Safari"},
				Running: []platform.RunningApp{
					{AppID: "com.apple.finder", Name: "访达", PID: 101},
					{AppID: "com.apple.Terminal", Name: "终端", PID: 103},
					{AppID: "com.apple.dt.Xcode", Name: "Xcode", PID: 105},
					{AppID: "com.tinyspeck.slackmacgap", Name: "Slack", PID: 106},
				},
				Paths:     map[string]string{"com.apple.Safari": "/Safari.app"},
				Names:     map[string]string{"com.apple.Safari": "Safari"},
				Installed: inst,
			})
			a.notchX = 400 // the clamp pulls the popover inside the tester
			a.frame = mygo.Rectangle{X: 0, Y: 0, Width: 800, Height: 560}
			a.dispWork = mygo.Rectangle{X: 0, Y: 0, Width: 750, Height: 1415}
			a.dispBounds = a.dispWork
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, 800, 560)}
		}},
		{ID: "A24", Group: g, Title: "倒计时两翼", State: "进行中 · 左环与剩余时间", Notch: true,
			Build: galleryClockPeek(false, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerRunning, 5*time.Minute, now.Add(252*time.Second), 0, time.Time{}, false)
			})},
		{ID: "A25", Group: g, Title: "倒计时两翼", State: "暂停 · 环与数字变暗", Notch: true,
			Build: galleryClockPeek(false, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerPaused, 5*time.Minute, time.Time{}, 187*time.Second, time.Time{}, false)
			})},
		{ID: "A26", Group: g, Title: "时间到", State: "响铃 · 沙漏摆动 · 重复与停止", Notch: true,
			Build: galleryClockPeek(false, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
			})},
		{ID: "A27", Group: g, Title: "时间到", State: "响满 1 分钟 · 自动静音，卡片仍留", Notch: true,
			Build: galleryClockPeek(false, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now.Add(-apptools.TimerRingFor), false)
			})},
	}
}

// galleryLoc is the message catalog for a gallery language.
func galleryLoc(lang string) locales.Messages { return locales.In(lang) }

// galleryCapsule builds a capsule entry that posts a status, lets it grow on
// the fake clock, and freezes the settled frame.
func galleryCapsule(zh, en string, kind statusKind) func(t *testing.T, lang string) galleryRender {
	return func(t *testing.T, lang string) galleryRender {
		a := motionWindow()
		text := zh
		if lang == "en" {
			text = en
		}
		a.toastStatus(text, time.Now().Add(8*time.Second), kind)
		v := galleryPanel(t, lang, a, sheetW, 100)
		grownCapsule(a, v)
		v.Advance(time.Second)
		v.Frame()
		return galleryRender{view: v}
	}
}

// galleryLive builds a peek entry for one realtime activity.
func galleryLive(makeEvent func(lang string) liveEvent) func(t *testing.T, lang string) galleryRender {
	return func(t *testing.T, lang string) galleryRender {
		a := liveRakko()
		a.pushLive(makeEvent(lang), 5*time.Second, time.Now())
		a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
		return galleryRender{view: galleryPanel(t, lang, a, sheetW, 120)}
	}
}

// galleryClockAt gives a rakko a clock frozen at now: the cards, chips
// and the closed notch read the same second in every frame.
func galleryClockAt(a *rakko, now time.Time) *apptools.Clock {
	a.playerFeature()
	m := a.clockWidget()
	m.SetNow(func() time.Time { return now })
	return m
}

// galleryClockPeek renders the closed notch with a countdown state.
func galleryClockPeek(island bool, setup func(m *apptools.Clock, now time.Time)) func(t *testing.T, lang string) galleryRender {
	return func(t *testing.T, lang string) galleryRender {
		var a *rakko
		if island {
			a = islandRakko(true, settings.ShellStyleIsland)
		} else {
			a = liveRakko()
		}
		now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
		m := galleryClockAt(a, now)
		a.modules = []module{clockModule{host: a}, timerChip{m}, stopwatchChip{m}}
		if setup != nil {
			setup(m, now)
		}
		a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
		w := 500
		if island {
			w = 460
		}
		return galleryRender{view: galleryPanel(t, lang, a, w, 130)}
	}
}

// --- C: the home page ---

func galleryGroupC() []galleryItem {
	const g = "首页"
	home := func(lang string) homeShotContent { return homeShots[galleryLangShort(lang)] }
	player := func(paused, cover bool) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			c := home(lang)
			st := homeTrack()
			st.Title, st.Artist = c.title, c.artist
			st.Playing = !paused
			a, view, _ := homeRakko(t, &st)
			if cover {
				a.playerWidget().SetArtwork(shotArt(), style.Hex("#D86B9E"))
			}
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}
	}
	lyrics := func(state string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			c := home(lang)
			st := homeTrack()
			st.Title, st.Artist, st.Elapsed = c.title, c.artist, 10.2
			a, view, _ := homeRakkoWith(t, &st, homeLyricsW+2*earR, func(a *rakko, p *homePage) {
				a.settings.SetLyrics(true)
				p.key = homeTrackKey(st)
				switch state {
				case "loading":
					p.fetched, p.loading = true, true
				case "none":
					p.fetched, p.none = true, true
				case "failed":
					p.fetched, p.failed, p.failedAt = true, true, time.Now()
				default:
					var b []string
					for i, line := range c.lyrics {
						b = append(b, "["+[]string{"00:00", "00:05", "00:10", "00:15", "00:20"}[i]+".00]"+line)
					}
					p.lines = lyrics.ParseLRC(stJoin(b, "\n"))
					p.fetched = true
				}
			})
			a.playerWidget().SetArtwork(shotArt(), style.Hex("#D86B9E"))
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Resize(homeLyricsW+2*earR, panelTestH)
			view.Frame()
			view.Advance(700 * time.Millisecond)
			view.Frame()
			return galleryRender{view: view}
		}
	}
	return []galleryItem{
		{ID: "C1", Group: g, Title: "播放器", State: "有歌 · 播放中", Build: player(false, true)},
		{ID: "C2", Group: g, Title: "播放器", State: "暂停 · 播放按钮", Build: player(true, true)},
		{ID: "C3", Group: g, Title: "播放器", State: "有歌 · 没有封面", Build: player(true, false)},
		{ID: "C4", Group: g, Title: "歌词栏", State: "滚动中 · 当前行加粗", Wide: true, Build: lyrics("scroll")},
		{ID: "C5", Group: g, Title: "歌词栏", State: "正在找歌词…", Wide: true, Build: lyrics("loading")},
		{ID: "C6", Group: g, Title: "歌词栏", State: "没有找到这首歌的歌词", Wide: true, Build: lyrics("none")},
		{ID: "C7", Group: g, Title: "歌词栏", State: "歌词暂时取不到", Wide: true, Build: lyrics("failed")},
		{ID: "C8", Group: g, Title: "无音乐", State: "海獭站着 + 状态行（Agent 完成）", Art: true, Build: func(t *testing.T, lang string) galleryRender {
			c := home(lang)
			a, view, _ := homeShotAgent(t, c)
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C9", Group: g, Title: "无音乐", State: "海獭睡着 · 十分钟没有动静", Art: true, Build: func(t *testing.T, lang string) galleryRender {
			a, view, _ := homeRakko(t, nil)
			a.companionFeature().SetLastActivityForTest(time.Now().Add(-15 * time.Minute))
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C10", Group: g, Title: "无音乐", State: "大字当前时间 · 日期与星期在第二行", Art: true, Build: func(t *testing.T, lang string) galleryRender {
			a, view, _ := homeRakko(t, nil)
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C13", Group: g, Title: "无音乐", State: "时间大字与日期行 · 本机没有海獭素材", Build: func(t *testing.T, lang string) galleryRender {
			a, view, _ := homeRakko(t, nil)
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C14", Group: g, Title: "无音乐", State: "第 100 天 · 请我喝杯咖啡", Art: true, Build: func(t *testing.T, lang string) galleryRender {
			a, view, _ := homeShotAgent(t, home(lang))
			a.companion = companionFor(t, a.dataDir, 100, false)
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C15", Group: g, Title: "无音乐", State: "第 365 天 · 点过以后只道谢", Art: true, Build: func(t *testing.T, lang string) galleryRender {
			a, view, _ := homeShotAgent(t, home(lang))
			a.companion = companionFor(t, a.dataDir, 365, true)
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C11", Group: g, Title: "播放器", State: "顶栏左耳显示当前时间", Build: func(t *testing.T, lang string) galleryRender {
			st := homeTrack()
			a, view, _ := homeRakko(t, &st)
			a.playerWidget().SetArtwork(shotArt(), style.Hex("#D86B9E"))
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "C12", Group: g, Title: "播放器", State: "灵动岛 · 左耳时间位置相同", Build: func(t *testing.T, lang string) galleryRender {
			st := homeTrack()
			a, view, _ := homeRakko(t, &st)
			a.island = true
			a.playerWidget().SetArtwork(shotArt(), style.Hex("#D86B9E"))
			a.locale = lang
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
	}
}

// --- B: the search bar, results, capsule and pills ---

func galleryGroupB() []galleryItem {
	const g = "搜索条与结果"
	bar := func(query string, focus bool, scope platform.SearchScope) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			st := galleryEmptyStore(t)
			a := galleryRakko(st, t.TempDir())
			a.level, a.visible, a.progress = 1, true, 1
			a.homeQuery, a.focusMode, a.homeScope = query, focus, scope
			a.locale = lang
			w := homeW
			if query != "" {
				w = homeTypingW
			}
			return galleryRender{view: galleryPanel(t, lang, a, w+2*earR, homeShellH+navGap+navH+4)}
		}
	}
	results := func(prep func(t *testing.T, a *rakko, lang string)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := gallerySearchRakko(t, lang)
			if prep != nil {
				prep(t, a, lang)
			}
			a.locale = lang
			hits := a.homeHits()
			h := float32(homeShellH) + resultsGap + resultsHeight(hits) + navGap + navH + 4
			v := newRealTester(a.view, float32(homeTypingW+2*earR), float32(int(h)))
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			v.Frame()
			v.Frame()
			return galleryRender{view: v}
		}
	}
	nav := func(tab pageID, badge bool) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.visible, a.level, a.tab = true, 2, tab
			a.ensurePages()
			if badge {
				dir := t.TempDir()
				st := a.store
				for _, name := range []string{"设计稿-首页.png", "IMG_2043.HEIC", "2026 规划.pdf", "发布说明.md", "素材"} {
					p := filepath.Join(dir, name)
					if strings.Contains(name, ".") {
						os.WriteFile(p, testPNGBytes(t), 0o600)
					} else {
						os.MkdirAll(p, 0o755)
					}
					st.AddFiles([]string{p})
				}
			}
			w := int(a.navW())
			return galleryRender{view: galleryView(t, lang, func() {
				a.navView(ui.Rect{X: 4, Y: 4, W: float32(w), H: navH}, 1)
			}, w+8, navH+8)}
		}
	}
	update := func(kind string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.visible, a.level, a.tab, a.progress = true, 2, pageTray, 1
			a.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "1.14.0"})
			switch kind {
			case "installing":
				a.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "1.14.0", Installing: true, Progress: 0.42})
			case "restart":
				a.updateFeature().SetFixtureForTest(appupdate.Fixture{Offer: "1.14.0", Installed: true})
			}
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	toast := func(kind string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.visible, a.level, a.tab, a.progress = true, 2, pageTray, 1
			a.settings.SetLyrics(false)
			now := time.Now()
			switch kind {
			case "ok":
				a.status, a.statusKind = galleryLoc(lang).ItemCopied(), statusOK
				a.statusUntil = now.Add(3 * time.Second)
			case "err":
				a.status, a.statusKind = galleryText(lang, "解压失败 · 文件已损坏", "Couldn't unzip · The archive is damaged"), statusErr
				a.statusUntil = now.Add(3 * time.Second)
			case "running":
				a.status, a.statusKind = galleryText(lang, "正在转成 JPEG · 2/5", "Converting to JPEG · 2/5"), statusInfo
				a.statusUntil = now.Add(3 * time.Second)
			case "undo":
				// count only: the pill says 2 项 below
				a.fileopsFeature().SetRenameUndoForTest(2, now.Add(10*time.Second))
			}
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	return []galleryItem{
		{ID: "B1", Group: g, Title: "搜索条", State: "空 · 占位「搜索」", Notch: true, Build: bar("", false, platform.ScopeAll)},
		{ID: "B2", Group: g, Title: "搜索条", State: "输入中 · 加宽并显示光标", Notch: true, Build: bar("git merge --ff-only", true, platform.ScopeAll)},
		{ID: "B19", Group: g, Title: "搜索条", State: "应用模式 · 空框带 Tab 键帽", Notch: true, Build: bar("", false, platform.ScopeApps)},
		{ID: "B20", Group: g, Title: "搜索条", State: "文件模式 · 有输入无键帽", Notch: true, Build: bar("git merge --ff-only", true, platform.ScopeFiles)},
		{ID: "B21", Group: g, Title: "搜索条", State: "时间到 · 黑色顶栏的停止胶囊", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.level, a.visible, a.progress = 1, true, 1
			now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
			m := galleryClockAt(a, now)
			m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
			a.locale = lang
			return galleryRender{view: galleryPanel(t, lang, a, homeW+2*earR, homeShellH+navGap+navH+4)}
		}},
		{ID: "B3", Group: g, Title: "结果表", State: "各分组都有命中 · 选中一行", Build: results(func(t *testing.T, a *rakko, lang string) { a.homeSel = 1 })},
		{ID: "B4", Group: g, Title: "结果表", State: "悬停一行", Build: func(t *testing.T, lang string) galleryRender {
			r := results(nil)(t, lang)
			hits := r.view.Texts()
			_ = hits
			if rect, ok := r.view.Find(galleryText(lang, "设置页的间距改成 12pt", "Set the settings sheet padding to 12pt")); ok {
				r.view.MoveTo(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
			}
			r.view.Frame()
			return r
		}},
		{ID: "B5", Group: g, Title: "结果表", State: "没有找到", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.level, a.visible, a.progress = 1, true, 1
			setSpotResults(t, a, galleryText(lang, "没有这个", "nothing-here"), platform.ScopeAll, nil, true)
			a.locale = lang
			h := float32(homeShellH) + resultsGap + resultsHeight(nil) + navGap + navH + 4
			return galleryRender{view: galleryPanel(t, lang, a, homeTypingW+2*earR, int(h))}
		}},
		{ID: "B6", Group: g, Title: "结果表", State: "只有便利贴命中", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			q := galleryText(lang, "发版", "release")
			setSpotResults(t, a, q, platform.ScopeAll, nil, true)
			writeGalleryNote(t, a, galleryText(lang,
				"# 发版清单\n– 改 README\n– 跑一遍回归测试\n",
				"# Release checklist\n– Update the README\n– Run the regression suite\n"))
			a.level, a.visible, a.progress = 1, true, 1
			a.locale = lang
			h := float32(homeShellH) + resultsGap + resultsHeight(a.homeHits()) + navGap + navH + 4
			return galleryRender{view: galleryPanel(t, lang, a, homeTypingW+2*earR, int(h))}
		}},
		{ID: "B7", Group: g, Title: "页面胶囊", State: "首页选中", Build: nav(pageHome, false)},
		{ID: "B8", Group: g, Title: "页面胶囊", State: "托盘选中 · 角标 5", Build: nav(pageTray, true)},
		{ID: "B9", Group: g, Title: "页面胶囊", State: "剪贴板选中", Build: nav(pageClipboard, false)},
		{ID: "B10", Group: g, Title: "页面胶囊", State: "工具选中", Build: nav(pageTools, false)},
		{ID: "B11", Group: g, Title: "页面胶囊", State: "AI 用量选中（功能已开启）", Build: func(t *testing.T, lang string) galleryRender {
			fx := newUsageShell(t, true)
			a := fx.a
			a.visible, a.level, a.tab = true, 2, pageUsage
			a.locale = lang
			w := int(a.navW())
			return galleryRender{view: galleryView(t, lang, func() {
				a.navView(ui.Rect{X: 4, Y: 4, W: float32(w), H: navH}, 1)
			}, w+8, navH+8)}
		}},
		{ID: "B12", Group: g, Title: "更新提示条", State: "可更新 · v1.14.0", Build: update("available")},
		{ID: "B13", Group: g, Title: "更新提示条", State: "安装中 · 42%", Build: update("installing")},
		{ID: "B14", Group: g, Title: "更新提示条", State: "重启", Build: update("restart")},
		{ID: "B15", Group: g, Title: "底部提示条", State: "成功", Build: toast("ok")},
		{ID: "B16", Group: g, Title: "底部提示条", State: "出错 · 红点", Build: toast("err")},
		{ID: "B17", Group: g, Title: "底部提示条", State: "进行中", Build: toast("running")},
		{ID: "B18", Group: g, Title: "底部提示条", State: "改名撤销", Build: toast("undo")},
	}
}

// --- D: the tray page ---

func galleryGroupD() []galleryItem {
	const g = "托盘"
	page := func(n int, prep func(t *testing.T, a *rakko, lang string)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			st := galleryEmptyStore(t)
			dir := t.TempDir()
			for i := range n {
				name := galleryTrayName(lang, i)
				p := filepath.Join(dir, name)
				col := color.RGBA{uint8(70 + i*17), uint8(120 + (i%4)*24), uint8(190 - i*5), 255}
				if strings.Contains(name, ".") && !strings.HasSuffix(name, "/") {
					os.WriteFile(p, gallerySolidPNG(col), 0o600)
				} else {
					os.MkdirAll(p, 0o755)
				}
				if err := st.AddFiles([]string{p}); err != nil {
					t.Fatal(err)
				}
			}
			a := galleryRakko(st, t.TempDir())
			a.tab, a.visible, a.level, a.progress = pageTray, true, 2, 1
			galleryFillThumbs(t, a, st)
			if prep != nil {
				prep(t, a, lang)
			}
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	return []galleryItem{
		{ID: "D1", Group: g, Title: "托盘", State: "空", Build: page(0, nil)},
		{ID: "D2", Group: g, Title: "托盘", State: "少量 · 图片、PDF、文件夹", Build: page(4, nil)},
		{ID: "D3", Group: g, Title: "托盘", State: "满一屏 · 二十项", Build: page(20, nil)},
		{ID: "D4", Group: g, Title: "托盘", State: "带置顶 · 置顶项排在最前", Build: page(9, func(t *testing.T, a *rakko, lang string) {
			ids := []string{a.visibleItems()[2].ID}
			for _, it := range ids {
				if err := a.store.SetPinned(it, true); err != nil {
					t.Fatal(err)
				}
			}
		})},
		{ID: "D5", Group: g, Title: "托盘", State: "文件已移动 · 变暗并标「已移动」", Build: page(5, func(t *testing.T, a *rakko, lang string) {
			for i := range a.store.Items {
				if i == 1 {
					os.Remove(a.store.Items[i].Path)
				}
			}
			a.store.Refresh()
		})},
		{ID: "D6", Group: g, Title: "托盘", State: "转换格式角标 · JPG", Build: page(4, func(t *testing.T, a *rakko, lang string) {
			var it *store.Item
			for i := range a.store.Items {
				if strings.EqualFold(filepath.Ext(a.store.Items[i].Path), ".png") {
					it = &a.store.Items[i]
					break
				}
			}
			if it == nil {
				t.Fatal("no image item to mark as converted")
			}
			old := it.Path
			it.Path = strings.TrimSuffix(old, filepath.Ext(old)) + ".JPG"
			it.Converted = true
			if err := os.Rename(old, it.Path); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(it.Path); err == nil {
				if b, err := ui.DecodeBitmap(data); err == nil {
					a.fileopsFeature().SetThumbnailForTest(it.ID, b)
				}
			}
		})},
		{ID: "D7", Group: g, Title: "托盘", State: "文字预览格", Build: func(t *testing.T, lang string) galleryRender {
			st := galleryEmptyStore(t)
			text := galleryText(lang,
				"周五发版前先跑一遍回归测试，再把 README 的截图换掉。",
				"Run the regression suite before Friday's release, then replace the README screenshots.")
			if err := st.AddText(text); err != nil {
				t.Fatal(err)
			}
			a := galleryRakko(st, t.TempDir())
			a.tab, a.visible, a.level, a.progress = pageTray, true, 2, 1
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}},
		{ID: "D8", Group: g, Title: "托盘", State: "多选 · 已选 3 项与清空按钮", Build: page(8, func(t *testing.T, a *rakko, lang string) {
			var ids []string
			for i, it := range a.visibleItems() {
				if i < 3 {
					ids = append(ids, it.ID)
				}
			}
			a.selection.OnlyAll(ids)
		})},
		{ID: "D9", Group: g, Title: "托盘", State: "滚动到第三行", Build: func(t *testing.T, lang string) galleryRender {
			r := page(20, nil)(t, lang)
			r.view.Scroll(ui.Point{X: sheetW / 2, Y: 140}, 0, 400)
			for range 4 {
				r.view.Advance(120 * time.Millisecond)
				r.view.Frame()
			}
			return r
		}},
	}
}

// --- E: the clipboard page ---

func galleryGroupE() []galleryItem {
	const g = "剪贴板"
	page := func(prep func(t *testing.T, st *store.Store, a *rakko, lang string), state string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			st := galleryEmptyStore(t)
			a := galleryRakko(st, t.TempDir())
			a.appNames = map[string]string{
				"com.apple.Terminal": "Terminal", "com.tinyspeck.slackmacgap": "Slack",
				"com.apple.Safari": "Safari", "com.googlecode.iterm2": "iTerm2",
				"com.apple.Notes": "Notes",
			}
			if prep != nil {
				prep(t, st, a, lang)
			}
			// Dates that read like a real history rather than one instant.
			base := galleryTodayAt(0, 0).AddDate(0, 0, -1)
			for i := range st.Items {
				st.Items[i].CreatedAt = base
			}
			a.tab, a.visible, a.level, a.progress = pageClipboard, true, 2, 1
			a.locale = lang
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	rows := func(t *testing.T, st *store.Store, a *rakko, lang string) {
		lines := []struct{ text, app string }{
			{galleryText(lang, "git rebase --onto fix f868c80", "git rebase --onto fix f868c80"), "com.apple.Terminal"},
			{galleryText(lang, "把首页卡片的间距改成 4pt，别动侧栏。", "Change the home cards' gap to 4pt, leave the sidebar alone."), "com.tinyspeck.slackmacgap"},
			{galleryText(lang, "https://github.com/egoist/rakko/releases/tag/v1.13.1", "https://github.com/egoist/rakko/releases/tag/v1.13.1"), "com.apple.Safari"},
			{galleryText(lang, "export PATH=\"$HOME/.local/bin:$PATH\"", "export PATH=\"$HOME/.local/bin:$PATH\""), "com.googlecode.iterm2"},
			{galleryText(lang, "设计评审：周三 15:00，会议室 A", "Design review: Wednesday 3pm, room A"), "com.apple.Notes"},
		}
		for i := len(lines) - 1; i >= 0; i-- {
			if err := st.AddClipText(lines[i].text, lines[i].app); err != nil {
				t.Fatal(err)
			}
		}
		// One screenshot and one 框选文字 capture, both older.
		if err := st.AddClipImage(gallerySolidPNG(color.RGBA{80, 160, 120, 255}), "com.apple.Safari"); err != nil {
			t.Fatal(err)
		}
		for _, item := range st.Items {
			if item.Kind == store.KindImage {
				if img := photo.DecodeThumb(item.Path); img != nil {
					a.fileopsFeature().SetThumbnailForTest(item.ID, ui.NewBitmap(img))
				}
			}
		}
		if err := st.AddClipText(galleryText(lang, "识别出来的两行字", "Two recognized lines"), store.SourceOCR); err != nil {
			t.Fatal(err)
		}
	}
	filtered := func(query string, focus bool) func(t *testing.T, lang string) galleryRender {
		return page(func(t *testing.T, st *store.Store, a *rakko, lang string) {
			rows(t, st, a, lang)
			a.tab = pageClipboard
			a.setClipSearch(query)
			a.focusMode = focus
		}, "")
	}
	return []galleryItem{
		{ID: "E1", Group: g, Title: "剪贴板", State: "空", Build: page(nil, "")},
		{ID: "E2", Group: g, Title: "剪贴板", State: "多行 · 截图与框选文字来源", Build: page(rows, "")},
		{ID: "E3", Group: g, Title: "剪贴板", State: "置顶在前", Build: page(func(t *testing.T, st *store.Store, a *rakko, lang string) {
			rows(t, st, a, lang)
			if err := st.SetPinned(st.Items[len(st.Items)-3].ID, true); err != nil {
				t.Fatal(err)
			}
		}, "")},
		{ID: "E4", Group: g, Title: "剪贴板", State: "搜索中 · 命中并选中", Build: filtered("git", true)},
		{ID: "E5", Group: g, Title: "剪贴板", State: "搜索无结果", Build: filtered("没有这段文字", true)},
		{ID: "E6", Group: g, Title: "剪贴板", State: "键盘提示条 · ↑↓ 选择 ⏎ 粘贴", Build: func(t *testing.T, lang string) galleryRender {
			r := filtered(galleryText(lang, "改成", "Change"), true)(t, lang)
			if len(r.view.Texts()) > 0 {
				r.view.Frame()
			}
			return r
		}},
	}
}

// --- shared fixtures ---

func galleryText(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}

// galleryTodayAt is a stable today-time for the update rows.
func galleryTodayAt(h, m int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
}

func galleryEmptyStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// galleryRakko is a bare rakko with the bookkeeping the panel expects.
func galleryRakko(st *store.Store, dataDir string) *rakko {
	return &rakko{
		store: st, dataDir: dataDir, settings: settings.Default(),
		appNames: map[string]string{},
	}
}

// gallerySolidPNG is a small opaque PNG in one colour, for thumbnails.
func gallerySolidPNG(col color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = col.R, col.G, col.B, 0xFF
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// galleryFillThumbs decodes the stored image files into the rakko's
// thumbnail cache, as the live app's background loader would.
func galleryFillThumbs(t *testing.T, a *rakko, st *store.Store) {
	t.Helper()
	for _, it := range st.Items {
		if it.Kind != store.KindImage && !filekind.ImageExts[strings.ToLower(filepath.Ext(it.Path))] {
			continue
		}
		data, err := os.ReadFile(it.Path)
		if err != nil {
			continue
		}
		if b, err := ui.DecodeBitmap(data); err == nil {
			a.fileopsFeature().SetThumbnailForTest(it.ID, b)
		}
	}
}

// galleryTrayName is the nth file's realistic name.
func galleryTrayName(lang string, i int) string {
	zh := []string{
		"设计稿-首页.png", "2026 规划.pdf", "发布说明.md", "素材",
		"IMG_2043.HEIC", "截图 2026-11-03 09.12.45.png", "合同扫描件.pdf",
		"旅行照片 01.jpg", "会议记录.txt", "账单-十月.pdf", "产品原型.fig",
		"屏幕录制 2026-10-30.mov", "图标导出", "logo-深色.png", "定价表.xlsx",
		"周报-第 45 周.pdf", "参考图 02.png", "录音 14.32.m4a", "简历.pdf", "旧版备份",
	}
	en := []string{
		"design-home.png", "2026-plan.pdf", "release-notes.md", "Assets",
		"IMG_2043.HEIC", "Screenshot 2026-11-03 at 09.12.45.png", "contract-scan.pdf",
		"trip-01.jpg", "meeting-notes.txt", "invoice-october.pdf", "product.fig",
		"screen-recording-2026-10-30.mov", "icon-export", "logo-dark.png", "pricing.xlsx",
		"weekly-report-45.pdf", "reference-02.png", "recording-14.32.m4a", "resume.pdf", "old-backup",
	}
	names := zh
	if lang == "en" {
		names = en
	}
	return names[i%len(names)]
}

// writeGalleryNote writes one note file into the rakko's notes folder.
func writeGalleryNote(t *testing.T, a *rakko, text string) {
	t.Helper()
	dir := filepath.Join(a.dataDir, note.DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	if err := os.WriteFile(filepath.Join(dir, id+note.FileExt), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// gallerySearchRakko is the home search with every group hit by one query.
func gallerySearchRakko(t *testing.T, lang string) *rakko {
	t.Helper()
	st := galleryEmptyStore(t)
	dataDir := t.TempDir()
	dir := t.TempDir()
	names := []string{"设计稿-首页.png", "设计方案-v3.pdf"}
	query := "设"
	if lang == "en" {
		names = []string{"settings-export.png", "setup-notes.md"}
		query = "set"
	}
	for i, name := range names {
		p := filepath.Join(dir, name)
		os.WriteFile(p, gallerySolidPNG(color.RGBA{uint8(90 + i*60), 120, 190, 255}), 0o600)
		if err := st.AddFiles([]string{p}); err != nil {
			t.Fatal(err)
		}
	}
	clip := galleryText(lang, "设置页的间距改成 12pt", "Set the settings sheet padding to 12pt")
	if err := st.AddClipText(clip, "com.apple.Terminal"); err != nil {
		t.Fatal(err)
	}
	a := galleryRakko(st, dataDir)
	a.level, a.visible, a.progress = 1, true, 1
	a.homeQuery = query
	a.appNames["com.apple.Terminal"] = "Terminal"
	writeGalleryNote(t, a, galleryText(lang, "# 设计评审\n– 首页卡片对齐 4pt 网格\n", "# Settings review\n– Align the cards to the 4pt grid\n"))
	app, folder, file := "设计工具", "设计素材", "设计规范.pdf"
	if lang == "en" {
		app, folder, file = "Setapp", "Settings Backup", "setup-notes.md"
	}
	setSpotResults(t, a, query, platform.ScopeAll, []platform.SearchHit{
		{Path: "/Applications/" + app + ".app", Name: app, App: true},
		{Path: "/Users/x/Documents/" + folder, Name: folder, Folder: true},
		{Path: "/Users/x/Documents/" + file, Name: file},
	}, true)
	base := galleryTodayAt(0, 0).AddDate(0, 0, -1)
	for i := range st.Items {
		st.Items[i].CreatedAt = base
	}
	galleryFillThumbs(t, a, st)
	a.spotIcons = make(map[string]*ui.Bitmap)
	for _, item := range st.Items {
		if filekind.ImageExts[strings.ToLower(filepath.Ext(item.Path))] {
			a.spotIcons[item.Path] = a.fileopsFeature().ThumbnailForTest(item.ID)
		}
	}
	return a
}

func galleryOtterView(pose string, h int) func(t *testing.T, lang string) galleryRender {
	return func(t *testing.T, lang string) galleryRender {
		a := &rakko{}
		b := a.companionFeature().Image(pose)
		if b == nil {
			t.Fatalf("no otter art for %s", pose)
		}
		bw, bh := b.Size()
		w := h * bw / bh
		if w < 1 {
			w = h
		}
		return galleryRender{view: galleryView(t, lang, func() {
			c := ui.Current()
			c.Root().Style(style.Background(style.Transparent))
			ui.Row().Key("pet-art").Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				// TODO(mygo 1.0): .Size(float32(w)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Image(b).Fit(ui.Contain).Key("art").Style(style.Width(float32(w)), style.Height(float32(h)))
			})
		}, w+16, h+16)}
	}
}

// --- F: the tools page ---

func galleryGroupF() []galleryItem {
	const g = "工具页"
	card := func(id string, span, rows int) []layout.Card {
		return []layout.Card{{ID: id, Span: span, Rows: rows}}
	}
	tools := func(cards []layout.Card, tweak func(t *testing.T, a *rakko, p *apptools.Page, lang string)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			st := galleryEmptyStore(t)
			dir := t.TempDir()
			// Recent files and clipboard history for the cards that show them.
			for i, name := range []string{galleryTrayName(lang, 0), galleryTrayName(lang, 1), galleryTrayName(lang, 3)} {
				p := filepath.Join(dir, name)
				if strings.Contains(name, ".") {
					os.WriteFile(p, gallerySolidPNG(color.RGBA{uint8(80 + i*50), 130, 200, 255}), 0o600)
				} else {
					os.MkdirAll(p, 0o755)
				}
				if err := st.AddFiles([]string{p}); err != nil {
					t.Fatal(err)
				}
			}
			for _, s := range []string{
				galleryText(lang, "git rebase --onto fix f868c80", "git rebase --onto fix f868c80"),
				galleryText(lang, "把首页卡片的间距改成 4pt", "Change the home cards' gap to 4pt"),
			} {
				if err := st.AddClipText(s, "com.apple.Terminal"); err != nil {
					t.Fatal(err)
				}
			}
			a := galleryRakko(st, dir)
			galleryFillThumbs(t, a, st)
			a.settings.AIUsage.Enabled = true
			a.tab, a.visible, a.level, a.progress = pageTools, true, 2, 1
			a.toolsLay = &layout.Layout{Version: layout.Version, Cards: cards}
			fakeTrack(a, true)
			now := time.Now()
			aw := seededAwake(a, time.Hour, now.Add(42*time.Minute))
			aw.SetNow(func() time.Time { return now })
			attachGalleryUsage(a, now)
			noteText := galleryText(lang,
				"# 周五发版前\n– 改 README\n– 跑回归\n", "# Before Friday's release\n– Update the README\n– Run the regression suite\n")
			writeGalleryNote(t, a, noteText)
			if n := a.noteSession(); n != nil {
				n.SeedText(noteText)
			}
			a.ensurePages()
			if tweak != nil {
				tweak(t, a, a.toolsPage(), lang)
			}
			// The tools page hugs its cards: size the picture after the
			// tweak, at the shell the page asks for plus the ears and the
			// nav capsule hung under it.
			w := int(math.Ceil(float64(a.pageShellW()))) + 2*earR
			h := int(math.Ceil(float64(a.pageShellH()))) + navGap + navH + 2
			view := galleryPanel(t, lang, a, w, h)
			gallerySettle(view) // the editing chrome's 220 ms pop and the springs
			return galleryRender{view: view}
		}
	}
	busy := func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
		startLiveJob(a)
	}
	drag := func(class apptray.DropClass, names ...string) func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
		return func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			dir := t.TempDir()
			var paths []string
			for _, name := range names {
				path := filepath.Join(dir, name)
				os.WriteFile(path, gallerySolidPNG(color.RGBA{120, 160, 90, 255}), 0o600)
				paths = append(paths, path)
			}
			a.dragging, a.dragOpenTools = true, true
			a.trayFeature().SetZoneForTest(paths, class, true)
		}
	}
	clock := func(fill func(m *apptools.Clock, now time.Time)) func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
		return func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
			m := galleryClockAt(a, now)
			a.modules = []module{clockModule{host: a}, timerChip{m}, stopwatchChip{m}}
			if fill != nil {
				fill(m, now)
			}
		}
	}
	hover := func(build func(t *testing.T, lang string) galleryRender) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			r := build(t, lang)
			r.view.MoveTo(ui.Point{X: 60, Y: 100})
			r.view.Frame()
			r.view.Frame()
			return r
		}
	}
	timerRun := clock(func(m *apptools.Clock, now time.Time) {
		m.SetVisualState(apptools.TimerRunning, 5*time.Minute, now.Add(252*time.Second), 0, time.Time{}, false)
	})
	timerPaused := clock(func(m *apptools.Clock, now time.Time) {
		m.SetVisualState(apptools.TimerPaused, 5*time.Minute, time.Time{}, 187*time.Second, time.Time{}, false)
	})
	timerLong := clock(func(m *apptools.Clock, now time.Time) {
		m.SetVisualState(apptools.TimerRunning, 64*time.Minute, now.Add(3723*time.Second), 0, time.Time{}, false)
	})
	timerEdit := clock(func(m *apptools.Clock, now time.Time) {
		m.SetEditForTest(0, 25, 0, 1)
	})
	watchRun := clock(func(m *apptools.Clock, now time.Time) {
		m.SetWatchState(true, now.Add(-754*time.Second), 0)
	})
	watchPaused := clock(func(m *apptools.Clock, now time.Time) {
		m.SetWatchState(false, time.Time{}, 754*time.Second)
	})
	timerDoneState := clock(func(m *apptools.Clock, now time.Time) {
		m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
	})
	longClock := func() func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
		return func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
			m := galleryClockAt(a, now)
			m.SetVisualState(apptools.TimerRunning, 24*time.Hour, now.Add(23*time.Hour+59*time.Minute+59*time.Second), 0, time.Time{}, false)
			m.SetWatchState(false, time.Time{}, 23*time.Hour+59*time.Minute+58*time.Second)
		}
	}
	def := layout.DefaultWith(true).Cards
	return []galleryItem{
		{ID: "F1", Group: g, Title: "工具页", State: "默认网格", Build: tools(def, nil)},
		{ID: "F2", Group: g, Title: "音乐卡片", State: "2×2 · 完整播放器", Build: tools(card("playing", 2, 2), nil)},
		{ID: "F3", Group: g, Title: "音乐卡片", State: "2×1 · 横向条", Build: tools(card("playing", 2, 1), nil)},
		{ID: "F4", Group: g, Title: "音乐卡片", State: "1×1 · 封面与状态", Build: tools(card("playing", 1, 1), nil)},
		{ID: "F5", Group: g, Title: "保持唤醒", State: "1×1 · 剩余 42 分钟", Build: tools(card("awake", 1, 1), nil)},
		{ID: "F8", Group: g, Title: "便利贴", State: "2×1 · 预览三行", Build: tools(card("note", 2, 1), nil)},
		{ID: "F9", Group: g, Title: "便利贴", State: "1×1 · 图标与名称", Build: tools(card("note", 1, 1), nil)},
		{ID: "F10", Group: g, Title: "AI 用量", State: "1×1", Build: tools(card("usage", 1, 1), nil)},
		{ID: "F11", Group: g, Title: "AI 用量", State: "2×1 · 双环与剩余额度", Build: tools(card("usage", 2, 1), nil)},
		{ID: "F12", Group: g, Title: "工具页", State: "编辑模式 · 左上图形、左下名称、⊖ 与尺寸手柄", Build: tools(func() []layout.Card {
			var out []layout.Card
			for _, c := range def {
				if c.ID != "zip" {
					out = append(out, c)
				}
			}
			return out
		}(), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
		})},
		{ID: "F13", Group: g, Title: "工具页", State: "编辑 · 底部卡片库（横向滚动）", Build: tools([]layout.Card{
			{ID: "ocr"}, {ID: "zip"},
		}, func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
		})},
		{ID: "F14", Group: g, Title: "工具页", State: "拖入时 · 动作格高亮可接受", Build: tools(def, drag(apptray.ClassImages, "封面.png", "照片 02.png"))},
		{ID: "F15", Group: g, Title: "工具页", State: "拖入时 · 不接受的动作格变暗", Build: tools(def, drag(apptray.ClassArchives, "素材备份.zip"))},
		{ID: "F16", Group: g, Title: "工具页", State: "转换中 · 对应卡片转圈，点击被拒", Build: tools([]layout.Card{
			{ID: "tojpeg"}, {ID: "zip"}, {ID: "awake"}, {ID: "ocr"},
		}, busy)},
		{ID: "F17", Group: g, Title: "倒计时", State: "2×1 · 空闲 5:00 与预设", Build: tools(card("timer", 2, 1), clock(nil))},
		{ID: "F18", Group: g, Title: "倒计时", State: "2×1 · 自定义时长编辑", Build: tools(card("timer", 2, 1), timerEdit)},
		{ID: "F19", Group: g, Title: "倒计时", State: "2×1 · 进行中 4:12", Build: tools(card("timer", 2, 1), timerRun)},
		{ID: "F20", Group: g, Title: "倒计时", State: "2×1 · 暂停 3:07", Build: tools(card("timer", 2, 1), timerPaused)},
		{ID: "F21", Group: g, Title: "倒计时", State: "2×1 · 超过 1 小时 1:02:03", Build: tools(card("timer", 2, 1), timerLong)},
		{ID: "F22", Group: g, Title: "倒计时", State: "1×1 · 空闲 5 分钟", Build: tools(card("timer", 1, 1), clock(nil))},
		{ID: "F23", Group: g, Title: "倒计时", State: "1×1 · 进行中", Build: hover(tools(card("timer", 1, 1), timerRun))},
		{ID: "F24", Group: g, Title: "倒计时", State: "1×1 · 暂停", Build: tools(card("timer", 1, 1), timerPaused)},
		{ID: "F25", Group: g, Title: "倒计时", State: "编辑模式 · 图形与名称", Build: tools(card("timer", 2, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
		})},
		{ID: "F26", Group: g, Title: "秒表", State: "2×1 · 空闲 0:00", Build: tools(card("stopwatch", 2, 1), clock(nil))},
		{ID: "F27", Group: g, Title: "秒表", State: "2×1 · 进行中 12:34", Build: tools(card("stopwatch", 2, 1), watchRun)},
		{ID: "F28", Group: g, Title: "秒表", State: "2×1 · 暂停 · 归零", Build: tools(card("stopwatch", 2, 1), watchPaused)},
		{ID: "F29", Group: g, Title: "秒表", State: "1×1 · 空闲", Build: tools(card("stopwatch", 1, 1), clock(nil))},
		{ID: "F30", Group: g, Title: "秒表", State: "1×1 · 进行中", Build: tools(card("stopwatch", 1, 1), watchRun)},
		{ID: "F31", Group: g, Title: "秒表", State: "1×1 · 暂停 · 归零角标", Build: tools(card("stopwatch", 1, 1), watchPaused)},
		{ID: "F32", Group: g, Title: "顶栏胶囊", State: "倒计时与秒表（面板打开）", Build: tools(card("timer", 2, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
			m := galleryClockAt(a, now)
			a.modules = []module{timerChip{m}, stopwatchChip{m}}
			m.SetVisualState(apptools.TimerRunning, 5*time.Minute, now.Add(252*time.Second), 0, time.Time{}, false)
			m.SetWatchState(true, now.Add(-754*time.Second), 0)
		})},
		{ID: "F33", Group: g, Title: "顶栏胶囊", State: "时间到 · 橙色停止", Build: tools(card("timer", 2, 1), timerDoneState)},
		{ID: "F35", Group: g, Title: "长读数", State: "2×1 · 23:59:59 与 23:59:58", Build: tools([]layout.Card{
			{ID: "timer", Span: 2, Rows: 1}, {ID: "stopwatch", Span: 2, Rows: 1},
		}, longClock())},
		{ID: "F36", Group: g, Title: "长读数", State: "1×1 · 23:59:59 与 23:59:58", Build: tools([]layout.Card{
			{ID: "timer", Span: 1, Rows: 1}, {ID: "stopwatch", Span: 1, Rows: 1},
		}, longClock())},
		// The size ladder of tools-v3 §2: each rung's own box.
		{ID: "F37", Group: g, Title: "面板尺寸", State: "3×1 · 两张动作卡 · 334.5 × 160", Build: tools([]layout.Card{
			{ID: "ocr"}, {ID: "zip"},
		}, nil)},
		{ID: "F38", Group: g, Title: "面板尺寸", State: "4×1 · 四张 1×1 · 440 × 160", Build: tools([]layout.Card{
			{ID: "ocr"}, {ID: "zip"}, {ID: "awake"}, {ID: "airdrop"},
		}, nil)},
		{ID: "F39", Group: g, Title: "面板尺寸", State: "4×2 · 默认 5 张 · 440 × 250", Build: tools(def, nil)},
		{ID: "F40", Group: g, Title: "面板尺寸", State: "5×2 · 加 2×1 倒计时 · 545.5 × 250", Build: tools(append(
			append([]layout.Card{}, def...), layout.Card{ID: "timer", Span: 2, Rows: 1},
		), nil)},
		{ID: "F41", Group: g, Title: "面板尺寸", State: "6×3 · 9 张 · 651 × 340", Build: tools([]layout.Card{
			{ID: "playing", Span: 2, Rows: 2}, {ID: "awake"}, {ID: "usage"}, {ID: "ocr"}, {ID: "zip"},
			{ID: "timer", Span: 2, Rows: 1}, {ID: "stopwatch"}, {ID: "note", Span: 2, Rows: 1}, {ID: "airdrop"},
		}, nil)},
		{ID: "F42", Group: g, Title: "面板尺寸", State: "6×3 · 15 张 · 651 × 340 · 页内滚动", Build: tools([]layout.Card{
			{ID: "playing", Span: 2, Rows: 2}, {ID: "awake"}, {ID: "usage"}, {ID: "ocr"}, {ID: "zip"},
			{ID: "timer", Span: 2, Rows: 1}, {ID: "stopwatch"}, {ID: "board", Span: 2, Rows: 1}, {ID: "airdrop"},
			{ID: "sysmon", Span: 2, Rows: 1}, {ID: "note", Span: 2, Rows: 1}, {ID: "topdf"}, {ID: "fit1m"},
			{ID: "shot"}, {ID: "extract"}, {ID: "resize"},
		}, nil)},
		// The rest of the component × size × state matrix (v2 §3).
		{ID: "F43", Group: g, Title: "保持唤醒", State: "2×1 · 进行中 · 42:00 与时长胶囊", Build: tools(card("awake", 2, 1), nil)},
		{ID: "F44", Group: g, Title: "保持唤醒", State: "2×2 · 大数字与 24 格刻度", Build: tools(card("awake", 2, 2), nil)},
		{ID: "F45", Group: g, Title: "保持唤醒", State: "1×1 · 关闭", Build: tools(card("awake", 1, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			mountAwake(a, nil)
		})},
		{ID: "F46", Group: g, Title: "保持唤醒", State: "2×1 · 一直", Build: tools(card("awake", 2, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			a.awakeWidget().SetState(platform.PowerAssertionID(1), false, 0, time.Time{})
		})},
		{ID: "F47", Group: g, Title: "倒计时", State: "2×1 · 时间到 · 实心停止与 +1 分钟", Build: tools(card("timer", 2, 1), clock(func(m *apptools.Clock, now time.Time) {
			m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
		}))},
		{ID: "F48", Group: g, Title: "倒计时", State: "1×1 · 时间到", Build: tools(card("timer", 1, 1), clock(func(m *apptools.Clock, now time.Time) {
			m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
		}))},
		{ID: "F49", Group: g, Title: "工具页", State: "拖入可接受 · 蓝底、蓝图形、数量角标", Build: tools(def, drag(apptray.ClassImages, "封面.png", "照片 02.png"))},
		{ID: "F52", Group: g, Title: "动作卡", State: "转换中 · 图形 14 与蓝色转圈", Build: tools([]layout.Card{
			{ID: "tojpeg"}, {ID: "zip"},
		}, busy)},
		{ID: "F53", Group: g, Title: "编辑交互", State: "右键菜单 · 尺寸形状与页面动作", Build: tools(card("awake", 1, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.Menu = &apptools.Menu{ID: "awake", X: 28, Y: 10}
		})},
		{ID: "F55", Group: g, Title: "工具页", State: "3 列 · 编辑 · 满宽卡片库", Build: tools([]layout.Card{
			{ID: "ocr"}, {ID: "zip"},
		}, func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
		})},
		{ID: "F56", Group: g, Title: "工具页", State: "6 列 · 编辑 · 满宽卡片库", Build: tools([]layout.Card{
			{ID: "playing", Span: 2, Rows: 2}, {ID: "awake"}, {ID: "usage"}, {ID: "ocr"}, {ID: "zip"},
			{ID: "timer", Span: 2, Rows: 1}, {ID: "stopwatch"}, {ID: "note", Span: 2, Rows: 1}, {ID: "airdrop"},
		}, func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
		})},
		{ID: "F54", Group: g, Title: "编辑交互", State: "弧形把手拖动 · 蓝色橡皮筋与吸附中的卡片", Build: tools(card("awake", 1, 1), func(t *testing.T, a *rakko, p *apptools.Page, lang string) {
			p.EditingMode = true
			p.RS = &apptools.Resize{ID: "awake", Orig: layout.Card{ID: "awake", Span: 1, Rows: 1},
				Cur: [2]int{2, 1}, CellX: 0, CellY: 0, BandW: 190, BandH: 90}
		})},
		{ID: "F34", Group: g, Title: "顶栏胶囊", State: "刘海 180 · 倒计时左耳、秒表右耳", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.notchW, a.notchH = 180, 32
			a.level, a.visible, a.progress = 2, true, 1
			a.tab = pageTray
			a.ensurePages()
			now := time.Date(2026, 11, 11, 9, 41, 0, 0, time.Local)
			m := galleryClockAt(a, now)
			a.modules = []module{clockModule{host: a}, timerChip{m}, stopwatchChip{m}}
			m.SetNow(func() time.Time { return now })
			m.SetSounds(func() {}, func() {})
			m.StartTimer(now, 5*time.Minute)
			m.SetWatchState(true, now.Add(-754*time.Second), 0)
			a.locale = lang
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}},
	}
}

// attachGalleryUsage gives a rakko a working AI 用量 card with two quota
// answers, without registering the page.
func attachGalleryUsage(a *rakko, now time.Time) {
	codex := okQuota(aiusage.ToolCodex, "Plus", now)
	claude := windowUsed(okQuota(aiusage.ToolClaude, "Pro", now), 0, 38)
	a.usage = appusage.NewWithSeams(a, appusage.Deps{
		Now:         func() time.Time { return now },
		FetchCodex:  func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		FetchClaude: func(context.Context) aiusage.Quota { return aiusage.Quota{} },
		LoadLast:    func() []aiusage.Quota { return []aiusage.Quota{codex, claude} },
		GoWork:      func(fn func()) { fn() },
	}, usageSeamsWith(func(fn func()) { fn() }))
}

// --- G: the AI usage page ---

func galleryGroupG() []galleryItem {
	const g = "AI 用量页"
	page := func(tweak func(*appusage.Deps), setup func(t *testing.T, fx *usageShellFixture)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			fx := newUsageShellWith(t, true, tweak)
			fx.a.locale = lang
			fx.view.SetLocale(lang)
			fx.view.SetScale(galleryScale)
			fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", *fx.now)
			fx.claude.q = okQuota(aiusage.ToolClaude, "Pro", *fx.now)
			fx.scan.summaries = usageShotSummaries(*fx.now)
			if setup != nil {
				setup(t, fx)
			}
			fx.a.tab = pageUsage
			fx.f.Tick(*fx.now)
			fx.view.Frame()
			fx.view.Frame()
			return galleryRender{view: fx.view}
		}
	}
	return []galleryItem{
		{ID: "G1", Group: g, Title: "AI 用量", State: "正常 · 两张额度卡与本机统计", Build: page(nil, nil)},
		{ID: "G2", Group: g, Title: "AI 用量", State: "过期变暗 · 网络不通", Build: func(t *testing.T, lang string) galleryRender {
			fx := newUsageShell(t, true)
			fx.a.locale = lang
			fx.view.SetLocale(lang)
			fx.view.SetScale(galleryScale)
			fx.scan.summaries = usageShotSummaries(*fx.now)
			fx.codex.qs = []aiusage.Quota{
				okQuota(aiusage.ToolCodex, "Plus", *fx.now),
				{Tool: aiusage.ToolCodex, Status: aiusage.QuotaFailed, FetchedAt: fx.now.Add(5 * time.Minute)},
			}
			fx.claude.q = okQuota(aiusage.ToolClaude, "Pro", *fx.now)
			fx.a.tab = pageUsage
			fx.f.Tick(*fx.now)
			*fx.now = fx.now.Add(5 * time.Minute)
			fx.f.Tick(*fx.now)
			fx.view.Frame()
			fx.view.Frame()
			return galleryRender{view: fx.view}
		}},
		{ID: "G3", Group: g, Title: "AI 用量", State: "额度紧张变红 · 5 小时已用 94%", Build: page(nil, func(t *testing.T, fx *usageShellFixture) {
			fx.claude.q = windowUsed(okQuota(aiusage.ToolClaude, "Pro", *fx.now), 0, 94)
		})},
		{ID: "G4", Group: g, Title: "AI 用量", State: "节奏预警 · 1:42 后用完", Build: page(func(d *appusage.Deps) {
			d.Pace = func(w aiusage.Window, now time.Time) aiusage.PaceInfo {
				return aiusage.PaceInfo{ExpectedLeftPct: 60, AheadPct: 17, RunsOutIn: time.Hour + 42*time.Minute, LastsUntilReset: false}
			}
		}, nil)},
		{ID: "G5", Group: g, Title: "AI 用量", State: "错误文案 · 未登录 / 登录已过期", Build: page(nil, func(t *testing.T, fx *usageShellFixture) {
			fx.codex.q = aiusage.Quota{Tool: aiusage.ToolCodex, Status: aiusage.QuotaNotLoggedIn, FetchedAt: *fx.now}
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaExpired, FetchedAt: *fx.now}
		})},
		{ID: "G6", Group: g, Title: "AI 用量", State: "首次统计进度", Build: page(nil, func(t *testing.T, fx *usageShellFixture) {
			fx.queuedWork()
		})},
		{ID: "G7", Group: g, Title: "AI 用量", State: "本机记录读取出错", Build: page(nil, func(t *testing.T, fx *usageShellFixture) {
			fx.scan.err = errors.New("permission denied")
		})},
		{ID: "G8", Group: g, Title: "AI 用量", State: "悬停详情 · 计划与各窗口", Build: func(t *testing.T, lang string) galleryRender {
			r := page(nil, func(t *testing.T, fx *usageShellFixture) {
				q := okQuota(aiusage.ToolClaude, "Pro", *fx.now)
				q.Windows = append(q.Windows,
					aiusage.Window{Name: "7 days · Opus", Model: "opus", UsedPct: 37, Length: 7 * 24 * time.Hour},
					aiusage.Window{Name: "7 days · Sonnet", Model: "sonnet", UsedPct: 2, Length: 7 * 24 * time.Hour})
				fx.claude.q = q
			})(t, lang)
			card, _ := r.view.Find("Claude Code")
			r.view.MoveTo(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
			r.view.Frame()
			r.view.Frame()
			return r
		}},
		{ID: "G9", Group: g, Title: "AI 用量", State: "Claude 未登录 · 登录按钮", Build: page(nil, func(t *testing.T, fx *usageShellFixture) {
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn,
				FetchedAt: *fx.now}
		})},
		{ID: "G10", Group: g, Title: "AI 用量", State: "Claude 登录中 · 在浏览器中完成登录", Build: func(t *testing.T, lang string) galleryRender {
			fx := newUsageShellWith(t, true, func(d *appusage.Deps) {
				d.LoginClaude = func(ctx context.Context) error { return nil }
			})
			fx.a.locale = lang
			fx.view.SetLocale(lang)
			fx.view.SetScale(galleryScale)
			fx.codex.q = okQuota(aiusage.ToolCodex, "Plus", *fx.now)
			fx.claude.q = aiusage.Quota{Tool: aiusage.ToolClaude, Status: aiusage.QuotaNotLoggedIn,
				FetchedAt: *fx.now}
			fx.scan.summaries = usageShotSummaries(*fx.now)
			fx.a.tab = pageUsage
			fx.f.Tick(*fx.now)
			fx.view.Frame()
			fx.view.Frame()
			fx.queuedWork()
			if err := fx.view.Click(locales.In(lang).UsageClaudeLogin()); err != nil {
				t.Fatalf("sign-in button: %v", err)
			}
			fx.view.Frame()
			fx.view.Frame()
			// The card's hover detail must not cover the page in the shot.
			fx.view.MoveTo(ui.Point{X: sheetW - 4, Y: sheetH - 4})
			fx.view.Frame()
			return galleryRender{view: fx.view}
		}},
	}
}

// --- H: the drop zone and the catching otter ---

func galleryGroupH() []galleryItem {
	const g = "投放与接住"
	files := func(t *testing.T, names ...string) []string {
		dir := t.TempDir()
		var out []string
		for _, name := range names {
			p := filepath.Join(dir, name)
			switch {
			case strings.HasSuffix(name, ".pdf"):
				os.WriteFile(p, []byte("%PDF-1.7\n% fake\n"), 0o600)
			case strings.HasSuffix(name, ".zip"):
				os.WriteFile(p, []byte("PK\x03\x04 fake archive"), 0o600)
			case strings.HasSuffix(name, ".txt"):
				os.WriteFile(p, []byte("notes"), 0o600)
			default:
				os.WriteFile(p, gallerySolidPNG(color.RGBA{110, 160, 210, 255}), 0o600)
			}
			out = append(out, p)
		}
		return out
	}
	zone := func(prep func(t *testing.T, a *rakko), paths func(t *testing.T, lang string) []string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a, _, _ := dropViewRakko(t, paths(t, lang))
			a.settings = settings.Default()
			if prep != nil {
				prep(t, a)
			}
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	otter := func(hot, caught bool) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a, _, _ := dropViewRakko(t, files(t, galleryText(lang, "封面.png", "cover.png")))
			a.settings = settings.Default()
			a.dropHot = hot
			if caught {
				a.dragging = false
				a.win = &mygo.Window{}
				a.trayFeature().SetCatchNowForTest()
				a.trayFeature().SetZoneForTest(files(t, galleryText(lang, "封面.png", "cover.png")), apptray.ClassImages, true)
			}
			a.locale = lang
			v := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			v.Frame()
			r := galleryRender{view: v}
			if caught {
				for i, d := range []time.Duration{70 * time.Millisecond, 80 * time.Millisecond, 220 * time.Millisecond} {
					v.Advance(d)
					v.Frame()
					r.extras = append(r.extras, galleryExtra{suffix: fmt.Sprintf("t%d", i+1), img: v.Image()})
				}
			}
			return r
		}
	}
	return []galleryItem{
		{ID: "H1", Group: g, Title: "投放区", State: "图片 · 压缩到 1 MB / 合成 PDF / 转 JPEG", Build: zone(nil, func(t *testing.T, lang string) []string {
			return files(t, galleryText(lang, "封面.png", "cover.png"), galleryText(lang, "照片 02.png", "photo-02.png"), galleryText(lang, "截图.png", "screenshot.png"))
		})},
		{ID: "H2", Group: g, Title: "投放区", State: "PDF · 转 Word / 页面转图片 / 打成 zip", Build: zone(nil, func(t *testing.T, lang string) []string {
			return files(t, galleryText(lang, "合同.pdf", "contract.pdf"), galleryText(lang, "报价单.pdf", "quote.pdf"))
		})},
		{ID: "H3", Group: g, Title: "投放区", State: "压缩包 · 解压", Build: zone(nil, func(t *testing.T, lang string) []string {
			return files(t, galleryText(lang, "素材备份.zip", "assets-backup.zip"))
		})},
		{ID: "H4", Group: g, Title: "投放区", State: "混合 · 打成 zip 与隔空投送", Build: zone(nil, func(t *testing.T, lang string) []string {
			return files(t, galleryText(lang, "封面.png", "cover.png"), galleryText(lang, "说明.pdf", "readme.pdf"), galleryText(lang, "素材.zip", "assets.zip"))
		})},
		{ID: "H5", Group: g, Title: "投放区", State: "转换忙碌 · 动作格变灰", Build: zone(func(t *testing.T, a *rakko) {
			startLiveJob(a)
		}, func(t *testing.T, lang string) []string {
			return files(t, galleryText(lang, "封面.png", "cover.png"))
		})},
		{ID: "H6", Group: g, Title: "接住", State: "海獭等待 · 从行下探头", Art: true, Build: otter(false, false)},
		{ID: "H7", Group: g, Title: "接住", State: "海獭接住 · 文件飞入怀里（含中间帧）", Art: true, Build: otter(false, true)},
	}
}

// --- I: other panels ---

func galleryGroupI() []galleryItem {
	const g = "其他面板"
	return []galleryItem{
		{ID: "I1", Group: g, Title: "框选文字权限卡", State: "没有屏幕录制权限", Build: func(t *testing.T, lang string) galleryRender {
			oldSeams := launchSeams.CaptureSeams
			launchSeams.CaptureSeams = func() appcapture.Seams {
				s := appcapture.DefaultSeams()
				s.Preflight = func() bool { return false }
				s.OCRPreflight = func() bool { return false }
				s.Dispatch = func(fn func()) { fn() }
				s.Work = func(fn func()) { fn() }
				s.OCRDispatch = func(fn func()) { fn() }
				s.OCRWork = func(fn func()) { fn() }
				return s
			}
			t.Cleanup(func() { launchSeams.CaptureSeams = oldSeams })
			a := galleryRakko(nil, t.TempDir())
			a.startScreenOCR()
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}},
		{ID: "I2", Group: g, Title: "排列窗口", State: "有辅助功能权限 · 六个区域", Build: func(t *testing.T, lang string) galleryRender {
			a := snapTestRakko()
			a.visible, a.snap.panel, a.snap.drawn, a.snap.trusted = true, true, true, true
			a.snap.hot = -1
			return galleryRender{view: galleryPanel(t, lang, a, snapW, snapH)}
		}},
		{ID: "I3", Group: g, Title: "排列窗口", State: "没有辅助功能权限 · 区域变淡与开启", Build: func(t *testing.T, lang string) galleryRender {
			a := snapTestRakko()
			a.visible, a.snap.panel, a.snap.drawn, a.snap.trusted = true, true, true, false
			a.snap.hot = -1
			return galleryRender{view: galleryPanel(t, lang, a, snapW, snapH)}
		}},
		{ID: "I4", Group: g, Title: "排列预览框", State: "目标区域 · 16% 填充与 2pt 描边", Build: func(t *testing.T, lang string) galleryRender {
			return galleryRender{view: galleryView(t, lang, snapGhostView, 320, 190)}
		}},
	}
}

// --- J: desktop things ---

func galleryGroupJ() []galleryItem {
	const g = "桌面上的东西"
	pin := func(id string, span, rows, w int) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			a.settings = settings.Default()
			fakeTrack(a, true)
			switch id {
			case "note":
				if n := a.noteSession(); n != nil {
					n.SeedText(galleryText(lang, "# 周五发版前\n– 改 README\n– 跑一遍回归", "# Before Friday\n– Update the README\n– Run the regression suite"))
				}
			}
			it := a.pinRegister(&pinItem{
				cardID: id, span: span, rows: rows, cardW: w, display: 1, edge: pinFree, expanded: true,
				frame: mygo.Rectangle{Width: w, Height: pinCardH},
			})
			return galleryRender{view: galleryView(t, lang, func() { it.view() }, w, pinCardH)}
		}
	}
	note := func(zh, en string, locked bool) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			n := a.noteSession()
			if n == nil {
				t.Fatal("no note session")
			}
			t.Cleanup(n.Shutdown)
			text := galleryText(lang, zh, en)
			n.SeedText(text)
			n.SetLocked(locked)
			return galleryRender{view: galleryView(t, lang, a.note.View, appnote.Width, appnote.Height)}
		}
	}
	basket := func(state string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			f := a.trayFeature()
			switch state {
			case "dropped":
				f.SetBasketForTest(true, true, false, "")
			case "failed":
				f.SetBasketForTest(true, false, true, galleryText(lang, "磁盘空间不足", "Not enough disk space"))
			default:
				f.SetBasketForTest(true, false, false, "")
			}
			return galleryRender{view: galleryView(t, lang, f.BasketView, apptray.BasketWidth, apptray.BasketHeight)}
		}
	}
	rename := func(mode int, a1, a2 string) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			a, view, _ := renameRakko(t, galleryText(lang, "IMG_2043.png", "IMG_2043.png"),
				galleryText(lang, "IMG_2044.png", "IMG_2044.png"), galleryText(lang, "IMG_2045.png", "IMG_2045.png"))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			a.locale = lang
			r := openHeadlessRename(t, a)
			r.SetRenameWindowForTest(&mygo.Window{})
			selectAllTray(t, a)
			switch mode {
			case int(appfileops.ModeReplace):
				r.SetRenameModeForTest(mode, a1, a2)
			case int(appfileops.ModeAdd):
				r.SetRenameAddForTest(a1, false)
			case int(appfileops.ModeFormat):
				r.SetRenameFormatForTest(a1, "1", 0, 1)
			}
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}
	}
	conflict := func(t *testing.T, lang string) galleryRender {
		stubSettingsSeams(t, false, nil, nil)
		a, view, _ := renameRakko(t, "a.txt", "b.txt")
		view.SetLocale(lang)
		view.SetScale(galleryScale)
		a.locale = lang
		r := openHeadlessRename(t, a)
		r.SetRenameWindowForTest(&mygo.Window{})
		selectAllTray(t, a)
		r.SetRenameModeForTest(int(appfileops.ModeReplace), "a", "b")
		view.Frame()
		view.Frame()
		return galleryRender{view: view}
	}
	return []galleryItem{
		{ID: "J1", Group: g, Title: "固定卡片", State: "136 · 打成 zip", Build: pin("zip", 1, 1, pinCardW)},
		{ID: "J2", Group: g, Title: "固定卡片", State: "278 · 音乐播放器", Build: pin("playing", 2, 2, pinCardW2)},
		{ID: "J3", Group: g, Title: "固定卡片", State: "278 · 便利贴预览", Build: pin("note", 2, 1, pinCardW2)},
		{ID: "J4", Group: g, Title: "固定卡片", State: "边条收起 · 8 × 56", Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			it := a.pinRegister(&pinItem{cardID: "zip", span: 1, rows: 1, cardW: pinCardW, display: 1, edge: pinLeft,
				expanded: false, frame: mygo.Rectangle{Width: pinStripW, Height: pinStripH}})
			return galleryRender{view: galleryView(t, lang, it.view, pinStripW, pinStripH)}
		}},
		{ID: "JP1", Group: g, Title: "固定卡片", State: "278 · 保持唤醒 2×2 · 84pt 紧凑布局", Build: func(t *testing.T, lang string) galleryRender {
			a := galleryRakko(galleryEmptyStore(t), t.TempDir())
			fixed := time.Date(2026, 11, 12, 9, 0, 0, 0, time.Local)
			aw := seededAwake(a, time.Hour, fixed.Add(42*time.Minute))
			aw.SetNow(func() time.Time { return fixed })
			it := a.pinRegister(&pinItem{cardID: "awake", span: 2, rows: 2, cardW: pinCardW2,
				display: 1, edge: pinFree, expanded: true,
				frame: mygo.Rectangle{Width: pinCardW2, Height: pinCardH}})
			return galleryRender{view: galleryView(t, lang, func() { it.view() }, pinCardW2, pinCardH)}
		}},
		{ID: "J5", Group: g, Title: "便利贴窗口", State: "空", Build: note("", "", false)},
		{ID: "J6", Group: g, Title: "便利贴窗口", State: "有内容", Build: note(
			"# 周五发版前\n– 改 README\n– 跑一遍回归测试\n– 更新截图\n\n发版后在群里说一声。",
			"# Before Friday's release\n– Update the README\n– Run the regression suite\n– Replace the screenshots\n\nSay something in the channel afterwards.", false)},
		{ID: "J7", Group: g, Title: "便利贴窗口", State: "锁定 · 文件读不出来", Build: note("# 周五发版前", "# Before Friday", true)},
		{ID: "J8", Group: g, Title: "桌宠", State: "站立 · 中号 96pt", Art: true, Build: galleryOtterView(appcompanion.PetIdle, 96)},
		{ID: "J9", Group: g, Title: "桌宠", State: "小号 72pt", Art: true, Build: galleryOtterView(appcompanion.PetIdle, 72)},
		{ID: "J10", Group: g, Title: "桌宠", State: "大号 128pt", Art: true, Build: galleryOtterView(appcompanion.PetIdle, 128)},
		{ID: "J11", Group: g, Title: "桌宠", State: "睡着 · 十分钟没有动静", Art: true, Build: galleryOtterView(appcompanion.PetSleep, 96)},
		{ID: "J12", Group: g, Title: "桌宠", State: "开心 · 刚接住东西", Art: true, Build: galleryOtterView(appcompanion.PetHappy, 96)},
		{ID: "J13", Group: g, Title: "桌宠", State: "受惊 · 有拖拽经过", Art: true, Build: galleryOtterView(appcompanion.PetStartled, 96)},
		{ID: "J14", Group: g, Title: "桌宠", State: "被拿起", Art: true, Build: galleryOtterView(appcompanion.PetLifted, 96)},
		{ID: "J15", Group: g, Title: "桌宠", State: "等待 · 投放区下方", Art: true, Build: galleryOtterView(appcompanion.PetWait, 96)},
		{ID: "J16", Group: g, Title: "桌宠", State: "准备 · 举起前爪", Art: true, Build: galleryOtterView(appcompanion.PetReady, 96)},
		{ID: "J17", Group: g, Title: "桌宠", State: "接住 · 抱着文件", Art: true, Build: galleryOtterView(appcompanion.PetCaught, 96)},
		{ID: "J18", Group: g, Title: "篮子", State: "空 · 放到这里", Build: basket("idle")},
		{ID: "J19", Group: g, Title: "篮子", State: "已放入 Rakko", Build: basket("dropped")},
		{ID: "J20", Group: g, Title: "篮子", State: "失败 · 磁盘空间不足", Build: basket("failed")},
		{ID: "J21", Group: g, Title: "改名窗口", State: "替换", Wide: false, Build: rename(int(appfileops.ModeReplace), "IMG_", "DSC_")},
		{ID: "J22", Group: g, Title: "改名窗口", State: "添加 · 名称后", Build: rename(int(appfileops.ModeAdd), "-2026", "")},
		{ID: "J23", Group: g, Title: "改名窗口", State: "格式 · 名称 + 序号", Build: rename(int(appfileops.ModeFormat), "Trip", "")},
		{ID: "J24", Group: g, Title: "改名窗口", State: "冲突 · 目标名称已存在", Build: conflict},
	}
}

// --- K: the settings window ---

func galleryGroupK() []galleryItem {
	const g = "设置窗口"
	page := func(p appprefs.Page, tweak func(t *testing.T, a *rakko)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			stubKeyboard(t)
			stubPermissions(t)
			a := &rakko{
				dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
				appNames: map[string]string{},
			}
			a.prefsFeature().SetPage(p)
			if tweak != nil {
				tweak(t, a)
			}
			view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}
	}
	return []galleryItem{
		{ID: "K1", Group: g, Title: "通用", State: "启动、语言、默认搜索模式", Wide: true, Build: page(appprefs.PageGeneral, nil)},
		{ID: "K16", Group: g, Title: "通用", State: "默认搜索模式 · 应用", Wide: true, Build: page(appprefs.PageGeneral, func(t *testing.T, a *rakko) {
			a.settings.SearchMode = settings.SearchModeApps
		})},
		{ID: "K2", Group: g, Title: "外形与提示", State: "刘海、桌宠、实时活动、分屏", Wide: true, Build: page(appprefs.PageNotch, nil)},
		{ID: "K19", Group: g, Title: "外形与提示", State: "选灵动岛 · 灵动岛位置", Wide: true, Build: page(appprefs.PageNotch, func(t *testing.T, a *rakko) {
			a.settings.ShellStyle = settings.ShellStyleIsland
			a.island = true
		})},
		{ID: "K3", Group: g, Title: "托盘", State: "整理 · 保留时长与拖出后移除", Wide: true, Build: page(appprefs.PageTray, nil)},
		{ID: "K4", Group: g, Title: "剪贴板", State: "条数上限与不记录这些应用", Wide: true, Build: page(appprefs.PageClipboard, func(t *testing.T, a *rakko) {
			a.settings.ExcludedApps = []string{"com.apple.Terminal", "com.apple.Safari", "com.apple.Notes"}
			a.appNames = map[string]string{
				"com.apple.Terminal": "Terminal", "com.apple.Safari": "Safari",
				"com.apple.Notes": "Notes",
			}
		})},
		{ID: "K5", Group: g, Title: "AI", State: "额度开关与 Agent 完成提醒", Wide: true, Build: func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			now := time.Now()
			codex := okQuota(aiusage.ToolCodex, "Plus", now)
			claude := windowUsed(okQuota(aiusage.ToolClaude, "Pro", now), 0, 38)
			a, home, _ := newAgentShellWithDeps(t, appusage.Deps{
				Now:      func() time.Time { return now },
				LoadLast: func() []aiusage.Quota { return []aiusage.Quota{codex, claude} },
			})
			t.Cleanup(a.usage.StopAgentNotify)
			agentInstall(t, home, agentnotify.ToolClaude, agentnotify.ToolCodex, agentnotify.ToolGemini)
			a.usage.SetAgentNotify(true)
			a.usage.SetAgentNotifyTool(agentnotify.ToolGemini, false)
			a.settings.AIUsage.Enabled = true
			a.prefsFeature().SetPage(appprefs.PageAIUsage)
			a.locale = lang
			view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			rows := []string{"Claude Code", "Codex", "Gemini CLI"}
			seen := map[string]bool{}
			geminiVisible := false
			record := func() {
				for _, name := range rows {
					if r, ok := view.Find(name); ok && r.W > 0 && r.H > 0 {
						seen[name] = true
					}
				}
				if r, ok := view.Find("Gemini CLI"); ok && r.W > 0 && r.H > 0 &&
					r.Y >= 0 && r.Y+r.H <= float32(appprefs.DefaultHeight) {
					geminiVisible = true
				}
			}
			record()
			for range 20 {
				if geminiVisible {
					break
				}
				view.Scroll(ui.Point{X: appprefs.DefaultWidth / 2, Y: float32(appprefs.DefaultHeight) / 2}, 0, 140)
				view.Frame()
				record()
			}
			view.Frame()
			// All three installed rows must be present: a missing home seam
			// would otherwise silently render the empty state into K5.
			if !geminiVisible {
				t.Fatalf("K5 %s: Gemini CLI row never scrolled into view (detected tools: %v)", lang, a.usage.AgentDetected())
			}
			for _, name := range rows {
				if !seen[name] {
					t.Fatalf("K5 %s: missing agent row %q (detected tools: %v)", lang, name, a.usage.AgentDetected())
				}
			}
			return galleryRender{view: view}
		}},
		{ID: "K6", Group: g, Title: "快捷键", State: "全局组合与面板只读键", Wide: true, Build: page(appprefs.PageShortcuts, nil)},
		{ID: "K7", Group: g, Title: "系统权限", State: "三项权限与一个开关", Wide: true, Build: page(appprefs.PagePermissions, nil)},
		{ID: "K8", Group: g, Title: "关于", State: "海獭、更新、隐私与源码", Wide: true, Build: page(appprefs.PageAbout, func(t *testing.T, a *rakko) {
			a.settings.AutoCheckUpdates = true
			a.updateFeature().SetFixtureForTest(appupdate.Fixture{LastCheck: galleryTodayAt(9, 12), LastResult: "latest"})
		})},
		{ID: "K17", Group: g, Title: "关于", State: "第 128 天 · 请我喝杯咖啡", Wide: true, Build: page(appprefs.PageAbout, func(t *testing.T, a *rakko) {
			a.settings.AutoCheckUpdates = true
			a.updateFeature().SetFixtureForTest(appupdate.Fixture{LastCheck: galleryTodayAt(9, 12), LastResult: "latest"})
			a.companion = companionFor(t, a.dataDir, 128, false)
		})},
		{ID: "K18", Group: g, Title: "关于", State: "第 128 天 · 点过以后道谢", Wide: true, Build: page(appprefs.PageAbout, func(t *testing.T, a *rakko) {
			a.settings.AutoCheckUpdates = true
			a.updateFeature().SetFixtureForTest(appupdate.Fixture{LastCheck: galleryTodayAt(9, 12), LastResult: "latest"})
			a.companion = companionFor(t, a.dataDir, 128, true)
		})},
		{ID: "K9", Group: g, Title: "快捷键", State: "录制中 · 按下新的组合键", Wide: true, Build: page(appprefs.PageShortcuts, func(t *testing.T, a *rakko) {
			a.prefsFeature().SetRecordingForTest(appprefs.ShortcutToggle)
		})},
		{ID: "K10", Group: g, Title: "快捷键", State: "已被占用", Wide: true, Build: page(appprefs.PageShortcuts, func(t *testing.T, a *rakko) {
			a.prefsFeature().SetShortcutBusyForTest(appprefs.ShortcutToggle, true)
		})},
		{ID: "K9b", Group: g, Title: "快捷键", State: "确认 · 单独按键", Wide: true, Build: page(appprefs.PageShortcuts, func(t *testing.T, a *rakko) {
			a.prefsFeature().SetRecordingForTest(appprefs.ShortcutToggle)
			a.prefsFeature().SetConfirmForTest(appprefs.ShortcutToggle, "Q")
		})},
		{ID: "K11", Group: g, Title: "系统权限", State: "缺 2 项 · 还差辅助功能与屏幕录制", Wide: true, Build: func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			st, _ := stubPermissions(t)
			st.fda, st.ax, st.screen = true, false, false
			a := &rakko{
				dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
				appNames: map[string]string{},
			}
			a.prefsFeature().SetPage(appprefs.PagePermissions)
			view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "K12", Group: g, Title: "系统权限", State: "全部开启", Wide: true, Build: func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			st, _ := stubPermissions(t)
			st.fda, st.ax, st.screen = true, true, true
			a := &rakko{
				dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
				appNames: map[string]string{},
			}
			a.prefsFeature().SetPage(appprefs.PagePermissions)
			view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "K13", Group: g, Title: "系统权限", State: "引导第 1 项 · 可停止", Wide: true, Build: func(t *testing.T, lang string) galleryRender {
			stubSettingsSeams(t, false, nil, nil)
			stubKeyboard(t)
			stubPermissions(t)
			a := &rakko{
				dataDir: t.TempDir(), settings: settings.Default(), locale: lang,
				appNames: map[string]string{},
			}
			a.prefsFeature().SetOpenForTest(func() {})
			a.prefsFeature().ShowPermissions()
			view := newRealTester(a.prefsFeature().View, float32(appprefs.DefaultWidth), float32(appprefs.DefaultHeight))
			view.SetLocale(lang)
			view.SetScale(galleryScale)
			view.Frame()
			view.Frame()
			return galleryRender{view: view}
		}},
		{ID: "K14", Group: g, Title: "通用", State: "更新可用 · v1.14.0", Wide: true, Build: page(appprefs.PageGeneral, func(t *testing.T, a *rakko) {
			a.updateFeature().SetFixtureForTest(appupdate.Fixture{
				Offer: "1.14.0", LastCheck: galleryTodayAt(10, 5),
				LastResult: "available", LastVersion: "1.14.0",
			})
		})},
		{ID: "K15", Group: g, Title: "通用", State: "设置文件损坏 · 横幅与锁定", Wide: true, Build: page(appprefs.PageGeneral, func(t *testing.T, a *rakko) {
			a.settingsBroken = true
		})},
	}
}

// --- L: the island shell ---

func galleryGroupL() []galleryItem {
	const g = "灵动岛样式"
	island := func() *rakko { return islandRakko(true, settings.ShellStyleIsland) }
	return []galleryItem{
		{ID: "L1", Group: g, Title: "灵动岛", State: "收起胶囊 · 空闲 120 × 30", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := island()
			a.win = &mygo.Window{}
			a.visible, a.progress = false, 0
			a.locale = lang
			v := newRealTester(a.view, 220, 110)
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			v.Frame()
			gallerySettle(v)
			return galleryRender{view: v}
		}},
		{ID: "L2", Group: g, Title: "灵动岛", State: "两翼 · 顶部胶囊变宽", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := island()
			fakeTrack(a, true)
			a.peeking, a.peekProgress, a.peekFrom = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, 340, 100)}
		}},
		{ID: "L3", Group: g, Title: "灵动岛", State: "搜索条", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := island()
			a.visible, a.level, a.progress = true, 1, 1
			return galleryRender{view: galleryPanel(t, lang, a, homeW+40, 172)}
		}},
		{ID: "L4", Group: g, Title: "灵动岛", State: "页面", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := island()
			a.visible, a.level, a.progress, a.tab = true, 2, 1, pageHome
			st := homeTrack()
			if c, ok := homeShots[galleryLangShort(lang)]; ok {
				st.Title, st.Artist = c.title, c.artist
			}
			mountPlayer(a, seededNowPlaying(a, st))
			a.playerWidget().SetArtwork(shotArt(), style.Hex("#D86B9E"))
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+40, 350)}
		}},
		{ID: "L5", Group: g, Title: "灵动岛", State: "完成胶囊 · 36 高整颗", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := island()
			a.win = &mygo.Window{}
			a.visible, a.progress = false, 0
			text := galleryText(lang, "已转换 3 项", "Converted 3 items")
			a.toastStatus(text, time.Now().Add(8*time.Second), statusOK)
			a.locale = lang
			v := newRealTester(a.view, 460, 120)
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			grownCapsule(a, v)
			v.Frame()
			return galleryRender{view: v}
		}},
		{ID: "L6", Group: g, Title: "灵动岛", State: "其他显示器上的空闲胶囊", Build: func(t *testing.T, lang string) galleryRender {
			return galleryRender{view: galleryView(t, lang, idleIslandView, islandIdleW, islandIdleH)}
		}},
		{ID: "L7", Group: g, Title: "灵动岛", State: "倒计时进行中 · 环与剩余时间", Notch: true,
			Build: galleryClockPeek(true, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerRunning, 5*time.Minute, now.Add(252*time.Second), 0, time.Time{}, false)
			})},
		{ID: "L8", Group: g, Title: "灵动岛", State: "时间到 · 340 × 52 整颗胶囊", Notch: true,
			Build: galleryClockPeek(true, func(m *apptools.Clock, now time.Time) {
				m.SetVisualState(apptools.TimerDone, 5*time.Minute, time.Time{}, 0, now, true)
			})},
	}
}

// --- M: Reduce Motion ---

func galleryGroupM() []galleryItem {
	const g = "减少动态效果"
	return []galleryItem{
		{ID: "M1", Group: g, Title: "减少动态效果", State: "面板打开 · 直接到最终尺寸，无过冲", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionWindow()
			a.settings = settings.Default()
			a.locale = lang
			v := newRealTester(a.view, float32(sheetW+2*earR), float32(panelTestH))
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			v.SetPreferences(ui.Preferences{ReduceMotion: true})
			// Drive the production opening; park the placeholder native
			// window during show() so no window seam is touched.
			win := a.win
			a.win = nil
			a.show(true)
			a.win = win
			v.Frame()
			return galleryRender{view: v}
		}},
		{ID: "M2", Group: g, Title: "减少动态效果", State: "完成胶囊 · 直接出现", Notch: true, Build: func(t *testing.T, lang string) galleryRender {
			a := motionWindow()
			a.settings = settings.Default()
			text := galleryText(lang, "已转换 3 项", "Converted 3 items")
			a.toastStatus(text, time.Now().Add(8*time.Second), statusOK)
			a.locale = lang
			v := newRealTester(a.view, float32(sheetW), 100)
			v.SetLocale(lang)
			v.SetScale(galleryScale)
			v.SetPreferences(ui.Preferences{ReduceMotion: true})
			v.Frame()
			v.Frame()
			return galleryRender{view: v}
		}},
	}
}

// --- U: the update window ---

// galleryUpdateNotes is a release-notes body shaped like the CHANGELOG's:
// ### section names and bulleted items, long enough to scroll.
func galleryUpdateNotes(lang string) string {
	if strings.HasPrefix(lang, "zh") {
		return `### 新增
- 发现新版本时打开更新窗口，说明里写清这一版改了什么
- 托盘菜单直接安装更新，不再跳转浏览器
- 说明可以滚动，长版本也不会被截断

### 改进
- 面板展开的跟手感更好
- 剪贴板搜索支持拼音首字母
- 下载进度按字节显示，不再只给一个百分比

### 修复
- 修复拖动固定卡片时偶尔丢焦点的问题
- 修复浅色模式下分隔线过亮
- 修复更新检查超时后按钮一直不可用`
	}
	return `### New
- An update window shows what changed, with skip and remind later
- Install from the tray menu without opening a browser
- Notes scroll, so a long release is never cut off

### Improved
- The panel follows the pointer more closely
- Clipboard search matches pinyin initials
- The download reports bytes, not just a percentage

### Fixed
- Losing focus while dragging a pinned card
- Separators too bright in light mode
- The check button staying disabled after a timeout`
}

// galleryStageUpdateIcon points the update window's hero image at the
// shipped icon, so the gallery draws what the bundle draws.
func galleryStageUpdateIcon(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "icon.png"))
	if err != nil {
		return
	}
	b, err := ui.DecodeBitmap(data)
	if err != nil {
		return
	}
	// Mark the lazy load done first: bundleIcon would otherwise retry the
	// bundle path and overwrite this with nil.
	appIconOnce.Do(func() {})
	old := appIconBitmap
	appIconBitmap = b
	t.Cleanup(func() { appIconBitmap = old })
}

// galleryUpdateFace renders one face of the update window at its own size,
// in one appearance and language. The feature is assembled on a bare shell
// with the fixture state the face needs.
func galleryUpdateFace(t *testing.T, lang string, dark bool, fx appupdate.Fixture) galleryRender {
	t.Helper()
	galleryStageUpdateIcon(t)
	oldProbe := launchSeams.AppVersion
	launchSeams.AppVersion = func() string { return "1.13.0" }
	oldVer := launchSeams.PrefsSeams
	base := oldVer()
	launchSeams.PrefsSeams = func() appprefs.Seams {
		seams := base
		seams.AppVersion = func() string { return "1.13.0" }
		return seams
	}
	oldSeams := launchSeams.UpdateSeams
	updateBase := oldSeams()
	launchSeams.UpdateSeams = func() appupdate.Seams {
		seams := updateBase
		seams.AppVersion = func() string { return "1.13.0" }
		return seams
	}
	t.Cleanup(func() {
		launchSeams.PrefsSeams = oldVer
		launchSeams.UpdateSeams = oldSeams
		launchSeams.AppVersion = oldProbe
	})
	a := updateRakko()
	a.dataDir = t.TempDir()
	fx.Notes = galleryUpdateNotes(lang)
	fx.LastCheck = galleryTodayAt(10, 5)
	fx.LastResult = "available"
	fx.LastVersion = "1.14.0"
	a.updateFeature().SetFixtureForTest(fx)
	a.locale = lang
	w, h := a.updateFeature().SizeForTest()
	v := newRealTester(a.updateFeature().ViewForTest, float32(w), float32(h))
	v.SetLocale(lang)
	v.SetScale(galleryScale)
	v.SetDark(dark)
	v.Frame()
	v.Frame()
	return galleryRender{view: v}
}

func galleryGroupU() []galleryItem {
	const g = "更新窗口"
	faces := []struct {
		id, title, state string
		fx               appupdate.Fixture
	}{
		{"1", "发现新版本", "说明、复选框与三个动作", appupdate.Fixture{
			Stage: appupdate.StageFound, Offer: "1.14.0",
		}},
		{"2", "正在下载更新", "进度 42% 与字节", appupdate.Fixture{
			Stage: appupdate.StageDownloading, Offer: "1.14.0",
			Progress: 0.42, Bytes: 7_000_000, Total: 11_400_000,
		}},
		{"3", "可以开始安装了", "安装并重启应用", appupdate.Fixture{
			Stage: appupdate.StageReady, Offer: "1.14.0",
		}},
		{"4", "已是最新版本", "版本与检查时间", appupdate.Fixture{
			Stage: appupdate.StageLatest, Offer: "1.14.0",
		}},
		{"5", "检查更新失败", "原因与重试", appupdate.Fixture{
			Stage: appupdate.StageFailed, Offer: "1.14.0",
		}},
	}
	var items []galleryItem
	for _, dark := range []bool{true, false} {
		for _, f := range faces {
			id := "U" + f.id
			state := "深色 · " + f.state
			if !dark {
				id += "L"
				state = "浅色 · " + f.state
			}
			fx := f.fx
			items = append(items, galleryItem{
				ID: id, Group: g, Title: f.title, State: state,
				Build: func(t *testing.T, lang string) galleryRender {
					return galleryUpdateFace(t, lang, dark, fx)
				},
			})
		}
	}
	return items
}

// --- N: the first-launch guide ---

func galleryGroupN() []galleryItem {
	const g = "首次启动引导"
	build := func(origin appprefs.RunOrigin, step int, tweak func(t *testing.T, o *appprefs.Onboarding)) func(t *testing.T, lang string) galleryRender {
		return func(t *testing.T, lang string) galleryRender {
			galleryStageUpdateIcon(t)
			a := motionRakko()
			a.settings = settings.Default()
			a.settings.Onboarding = settings.OnboardingSettings{Pending: true}
			a.visible = true
			o := a.prefsFeature().NewOnboardingForTest(origin)
			o.Step = min(max(step, 0), len(o.Steps())-1)
			if tweak != nil {
				tweak(t, o)
			}
			a.registerPage(newOnboardingPage(o))
			a.tab, a.tabFrom = pageOnboarding, pageOnboarding
			return galleryRender{view: galleryPanel(t, lang, a, sheetW+2*earR, panelTestH)}
		}
	}
	downloads := appprefs.OriginDownloads
	return []galleryItem{
		{ID: "N1", Group: g, Title: "第一步", State: "住在刘海 · 中性水獭与快捷键", Build: build(appprefs.OriginInstalled, 0, nil)},
		{ID: "N2", Group: g, Title: "第二步", State: "从「下载」移入「应用程序」", Build: build(downloads, 1, nil)},
		{ID: "N3", Group: g, Title: "第二步", State: "从磁盘映像移入 · 只读源", Build: build(appprefs.OriginDiskImage, 1, nil)},
		{ID: "N4", Group: g, Title: "第二步", State: "搬移中", Build: build(downloads, 1, func(_ *testing.T, o *appprefs.Onboarding) { o.Moving = true })},
		{ID: "N5", Group: g, Title: "第二步", State: "已到位 · 重新打开", Build: build(downloads, 1, func(_ *testing.T, o *appprefs.Onboarding) { o.Moved = true })},
		{ID: "N6", Group: g, Title: "第二步", State: "搬移失败 · 重试", Build: build(downloads, 1, func(_ *testing.T, o *appprefs.Onboarding) {
			o.MoveErr = errGalleryMove
		})},
		{ID: "N7", Group: g, Title: "第三步", State: "权限 · 三项未开", Build: build(appprefs.OriginInstalled, 1, nil)},
		{ID: "N8", Group: g, Title: "第三步", State: "权限 · 三项已开", Build: build(appprefs.OriginInstalled, 1, func(t *testing.T, o *appprefs.Onboarding) {
			o.SetPermissionsOnForTest()
		})},
		{ID: "N9", Group: g, Title: "跳过", State: "完成胶囊 · 随时点刘海呼出", Notch: true, Build: galleryCapsule("随时点刘海呼出", "Click the notch anytime", statusInfo)},
		{ID: "N10", Group: g, Title: "完成", State: "完成胶囊 · Rakko 已就绪", Notch: true, Build: galleryCapsule("Rakko 已就绪", "Rakko is ready", statusOK)},
	}
}

var errGalleryMove = errors.New("没有写入「应用程序」的权限")
