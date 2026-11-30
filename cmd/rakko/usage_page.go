package main

// AI 用量页（原型 variant=B 的 AI 页）：左栏 213 宽、两张 84 高的套餐额度
// 双圈卡（外圈每周、内圈 5 小时，画「剩余」，悬停出 Synara 式明细）；
// 右栏 197 宽、本机 token 用量（分段范围、2 × 2 指标、合计柱图、时间轴）。
// 整页在 416 × 174 里一屏看完，不滚动。取数调度在
// usage_module.go，这里只有绘制和格式化。
//
// 颜色例外：额度圈（每周 #30D158、5 小时 #FF9F0A、低余量 #FF453A）与
// Claude Code / Codex 的套餐卡标志色是 DESIGN.md「唯一强调色」规则的第二个
// 例外，本文件是唯一使用它们的地方；本机用量只有一条合计柱，用普通强调色。

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"rakko/internal/aiusage"
	"rakko/internal/netproxy"
	"rakko/internal/settings"
	"rakko/locales"
)

// Quota ring colours — the DESIGN.md single-accent rule's only other
// exception besides the now-playing cover tint (DESIGN.md「AI 用量」). The
// local usage chart is one series and uses the ordinary accent.
var (
	usageWeekly  = success                      // 外圈：每周；费用数值同色
	usageMonthly = ui.Hex("#5AC8FA")            // 本月：三环最外圈
	usageFive    = warning                      // 内圈：5 小时；节奏告警同色
	usageClaude  = ui.Hex("#D97757")            // Claude Code 的标志色
	usageCodex   = ui.Hex("#B8B8C0")            // Codex 的灰度
	usagePopBG   = surfaceRaise                 // 悬停明细底色
	usagePopEdge = ui.RGBA(255, 255, 255, 0.12) // 悬停明细描边
	usageGrid    = ui.RGBA(255, 255, 255, 0.08) // 柱图网格线
	usageBase    = ui.RGBA(255, 255, 255, 0.12) // 柱图基线
)

// The quota card's metrics from the mock (.qc{height:88}, .quota{gap:6}).
const (
	usageCardH           = 84 // two cards + 6 gap fill the 174 content height
	usageCompactRowH     = 39 // four compact rows + three 6pt gaps fill 174pt
	usageCardGap         = 6
	usageLeftW           = 213 // left column: quota cards
	usageRightW          = 197 // right column: local usage; 213+6+197 = 416
	usageWideSheetW      = 679 // 2*22 + 213 + 6 + 213 + 6 + 197
	usageRingSize        = 50
	usageCompactRingSize = 28
)

// usageLocalSheetW is the sheet with no quota card on: the local panel
// alone, never an empty left column (2×12 padding + 197).
const usageLocalSheetW = usageRightW + 24

// Symbols the page adds to panel.go's set: the refresh button and the ear
// icon's fallback gauge. The two tools' marks inside the ring are the
// official logos: OpenAI's Blossom (white) from the brand-page download
// https://cdn.openai.com/brand/openai-logos.zip (openai.com/brand) and
// Anthropic's Claude Spark (#D97757) from the press kit at
// https://anthropic.com/press-kit — both scaled only, per
// resources/THIRD_PARTY_NOTICES.txt.
var (
	refreshSymbol   = symbol(`<path d="M20 12a8 8 0 1 1-2.34-5.66M20 3.5v4.5h-4.5"/>`)
	gaugeSymbol     = symbol(`<path d="M4 17a8 8 0 1 1 16 0"/><path d="M12 17l4.5-5"/><circle cx="12" cy="17" r="1.6"/>`)
	codexLogo       = ui.MustParseSVG([]byte(`<svg viewBox="0 0 716 716" xmlns="http://www.w3.org/2000/svg"><path fill="white" d="M508.749 317.399C516.777 287.314 508.991 253.884 485.389 230.282C461.788 206.681 428.36 198.895 398.273 206.923C376.231 184.928 343.39 174.956 311.148 183.596C278.906 192.234 255.45 217.292 247.36 247.361C217.291 255.451 192.233 278.91 183.595 311.149C174.957 343.391 184.927 376.232 206.924 398.274C198.896 428.359 206.683 461.789 230.284 485.391C253.885 508.992 287.313 516.779 317.401 508.75C339.442 530.745 372.286 540.717 404.525 532.079C436.767 523.441 460.223 498.384 468.313 468.315C498.383 460.224 523.44 436.766 532.078 404.526C540.716 372.285 530.747 339.443 508.749 317.402V317.399ZM470.899 244.776C486.892 260.77 493.488 282.601 490.687 303.412L415.577 260.046C412.411 258.218 408.509 258.218 405.345 260.046L317.401 310.82V277.526C317.401 275.191 318.652 273.005 320.676 271.837L387.644 233.174C414.178 218.353 448.346 222.223 470.901 244.776H470.899ZM357.837 311.144L398.275 334.491V381.185L357.837 404.532L317.398 381.185V334.491L357.837 311.144ZM264.776 269.693C265.207 239.305 285.644 211.649 316.453 203.393C338.3 197.54 360.505 202.744 377.127 215.573L302.014 258.937C298.848 260.764 296.898 264.144 296.898 267.798V369.346L268.065 352.699C266.043 351.531 264.776 349.353 264.776 347.017V269.691V269.693ZM203.391 316.454C209.244 294.608 224.854 277.978 244.276 269.999V356.73C244.276 360.384 246.226 363.763 249.392 365.591L337.337 416.365L308.503 433.013C306.481 434.181 303.961 434.188 301.939 433.02L234.971 394.357C208.868 378.789 195.138 347.261 203.391 316.454ZM244.775 470.9C228.781 454.906 222.186 433.075 224.986 412.264L300.096 455.63C303.263 457.457 307.164 457.457 310.328 455.63L398.273 404.856V438.149C398.273 440.485 397.022 442.671 394.997 443.839L328.029 482.502C301.495 497.322 267.327 493.452 244.772 470.9H244.775ZM450.897 445.982C450.466 476.371 430.029 504.027 399.22 512.283C377.373 518.136 355.168 512.932 338.547 500.102L413.659 456.738C416.826 454.911 418.775 451.532 418.775 447.877V346.329L447.609 362.977C449.631 364.145 450.897 366.323 450.897 368.659V445.985V445.982ZM512.282 399.221C506.429 421.068 490.819 437.697 471.397 445.676V358.946C471.397 355.292 469.448 351.912 466.281 350.085L378.336 299.311L407.17 282.663C409.192 281.495 411.712 281.487 413.734 282.655L480.702 321.318C506.805 336.887 520.536 368.415 512.282 399.221Z"/></svg>`))
	claudeLogo      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 94 94" xmlns="http://www.w3.org/2000/svg"><path fill="#D97757" d="M18.7657 62.4437L37.1822 52.1167L37.4857 51.2122L37.1822 50.7085H36.2715L33.1852 50.5208L22.6615 50.2391L13.5545 49.8636L4.70044 49.3942L2.47428 48.9248L0.399902 46.1553L0.602281 44.794L2.47428 43.5266L5.15579 43.7613L11.0754 44.1837L19.98 44.794L26.4055 45.1695L35.9679 46.1553H37.4857L37.6881 45.545L37.1822 45.1695L36.7774 44.794L27.5692 38.5508L17.6021 31.9791L12.3908 28.1769L9.60812 26.2524L8.19147 24.4686L7.58433 20.5256L10.1141 17.7091L13.5545 17.9438L14.4146 18.1785L17.9056 20.8542L25.343 26.6279L35.0572 33.7629L36.4739 34.9364L37.0443 34.5514L37.1316 34.2792L36.4739 33.1996L31.212 23.6706L25.596 13.9539L23.0663 9.91695L22.4086 7.52296C22.1538 6.51831 22.0038 5.68714 22.0038 4.65957L24.8877 0.716544L26.5067 0.200195L30.4025 0.716544L32.0215 2.12477L34.4501 7.66379L38.3458 16.3478L44.4172 28.1769L46.188 31.6975L47.1493 34.9364L47.5035 35.9222H48.1106V35.3589L48.6166 28.6933L49.5273 20.5256L50.438 10.0108L50.7415 7.05356L52.2088 3.48605L55.1433 1.56148L57.42 2.64112L59.292 5.31674L59.039 7.05356L57.926 14.2824L55.7504 25.5952L54.3337 33.1996H55.1433L56.1046 32.2138L59.9497 27.1442L66.3752 19.0704L69.2085 15.8784L72.5478 12.3579L74.6728 10.668H78.7203L81.6548 15.0804L80.3394 19.6337L76.1906 24.8911L72.7502 29.3504L67.8172 35.9595L64.7562 41.2734L65.0307 41.7118L65.7681 41.6489L76.8989 39.255L82.9197 38.1753L90.1041 36.9549L93.3422 38.457L93.6963 40.006L92.4315 43.151L84.7411 45.0287L75.7353 46.8594L62.3244 50.0164L62.1759 50.1358L62.3512 50.3958L68.399 50.9432L70.9794 51.084H77.3037L89.0922 51.9759L92.1785 53.9944L93.9999 56.4822L93.6963 58.4068L88.9404 60.8008L82.5655 59.2987L67.6401 55.7312L62.5301 54.4638H61.8217V54.8862L66.0717 59.064L73.9139 66.1051L83.6786 75.2116L84.1845 77.4648L82.9197 79.2485L81.6042 79.0608L73.0032 72.5829L69.6639 69.6726L62.1759 63.3356H61.67V63.9928L63.3902 66.5276L72.5478 80.2812L73.0032 84.5059L72.3454 85.8672L69.9675 86.7121L67.3871 86.2427L61.9735 78.6852L56.4587 70.2359L52.0064 62.6315L51.4687 62.971L48.8189 91.2654L47.6047 92.7206L44.7714 93.8002L42.3934 92.0164L41.1286 89.1061L42.3934 83.3324L43.9113 75.8219L45.1255 69.8604L46.2386 62.4437L46.9184 59.9661L46.8583 59.8003L46.3153 59.8916L40.7238 67.5603L32.2239 79.0608L25.4948 86.2427L23.8758 86.8999L21.0931 85.4447L21.3461 82.863L22.9145 80.5629L32.2239 68.7338L37.8399 61.3641L41.4594 57.1337L41.4242 56.5218L41.2244 56.5048L16.489 72.6299L12.0873 73.1932L10.1647 71.4094L10.4176 68.4991L11.3283 67.5603L18.7657 62.4437Z"/></svg>`))
	glmLogo         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="white" fill-rule="evenodd" d="M11.991 23.503a.24.24 0 00-.244.248.24.24 0 00.244.249.24.24 0 00.245-.249.24.24 0 00-.22-.247l-.025-.001zM9.671 5.365a1.697 1.697 0 011.099 2.132l-.071.172-.016.04-.018.054c-.07.16-.104.32-.104.498-.035.71.47 1.279 1.186 1.314h.366c1.309.053 2.338 1.173 2.286 2.523-.052 1.332-1.152 2.38-2.478 2.327h-.174c-.715.018-1.274.64-1.239 1.368 0 .124.018.23.053.337.209.373.54.658.96.8.75.23 1.517-.125 1.9-.782l.018-.035c.402-.64 1.17-.96 1.92-.711.854.284 1.378 1.226 1.099 2.167a1.661 1.661 0 01-2.077 1.102 1.711 1.711 0 01-.907-.711l-.017-.035c-.2-.323-.463-.58-.851-.711l-.056-.018a1.646 1.646 0 00-1.954.746 1.66 1.66 0 01-1.065.764 1.677 1.677 0 01-1.989-1.279c-.209-.906.332-1.83 1.257-2.043a1.51 1.51 0 01.296-.035h.018c.68-.071 1.151-.622 1.116-1.333a1.307 1.307 0 00-.227-.693 2.515 2.515 0 01-.366-1.403 2.39 2.39 0 01.366-1.208c.14-.195.21-.444.227-.693.018-.71-.506-1.261-1.186-1.332l-.07-.018a1.43 1.43 0 01-.299-.07l-.05-.019a1.7 1.7 0 01-1.047-2.114 1.68 1.68 0 012.094-1.101zm-5.575 10.11c.26-.264.639-.367.994-.27.355.096.633.379.728.74.095.362-.007.748-.267 1.013-.402.41-1.053.41-1.455 0a1.062 1.062 0 010-1.482zm14.845-.294c.359-.09.738.024.992.297.254.274.344.665.237 1.025-.107.36-.396.634-.756.718-.551.128-1.1-.22-1.23-.781a1.05 1.05 0 01.757-1.26zm-.064-4.39c.314.32.49.753.49 1.206 0 .452-.176.886-.49 1.206-.315.32-.74.5-1.185.5-.444 0-.87-.18-1.184-.5a1.727 1.727 0 010-2.412 1.654 1.654 0 012.369 0zm-11.243.163c.364.484.447 1.128.218 1.691a1.665 1.665 0 01-2.188.923c-.855-.36-1.26-1.358-.907-2.228a1.68 1.68 0 011.33-1.038c.593-.08 1.183.169 1.547.652zm11.545-4.221c.368 0 .708.2.892.524.184.324.184.724 0 1.048a1.026 1.026 0 01-.892.524c-.568 0-1.03-.47-1.03-1.048 0-.579.462-1.048 1.03-1.048zm-14.358 0c.368 0 .707.2.891.524.184.324.184.724 0 1.048a1.026 1.026 0 01-.891.524c-.569 0-1.03-.47-1.03-1.048 0-.579.461-1.048 1.03-1.048zm10.031-1.475c.925 0 1.675.764 1.675 1.706s-.75 1.705-1.675 1.705-1.674-.763-1.674-1.705c0-.942.75-1.706 1.674-1.706zm-2.626-.684c.362-.082.653-.356.761-.718a1.062 1.062 0 00-.238-1.028 1.017 1.017 0 00-.996-.294c-.547.14-.881.7-.752 1.257.13.558.675.907 1.225.783zm0 16.876c.359-.087.644-.36.75-.72a1.062 1.062 0 00-.237-1.019 1.018 1.018 0 00-.985-.301 1.037 1.037 0 00-.762.717c-.108.361-.017.754.239 1.028.245.263.606.377.953.305l.043-.01zM17.19 3.5a.631.631 0 00.628-.64c0-.355-.279-.64-.628-.64a.631.631 0 00-.628.64c0 .355.28.64.628.64zm-10.38 0a.631.631 0 00.628-.64c0-.355-.28-.64-.628-.64a.631.631 0 00-.628.64c0 .355.279.64.628.64zm-5.182 7.852a.631.631 0 00-.628.64c0 .354.28.639.628.639a.63.63 0 00.627-.606l.001-.034a.62.62 0 00-.628-.64zm5.182 9.13a.631.631 0 00-.628.64c0 .355.279.64.628.64a.631.631 0 00.628-.64c0-.355-.28-.64-.628-.64zm10.38.018a.631.631 0 00-.628.64c0 .355.28.64.628.64a.631.631 0 00.628-.64c0-.355-.279-.64-.628-.64zm5.182-9.148a.631.631 0 00-.628.64c0 .354.279.639.628.639a.631.631 0 00.628-.64c0-.355-.28-.64-.628-.64zm-.384-4.992a.24.24 0 00.244-.249.24.24 0 00-.244-.249.24.24 0 00-.244.249c0 .142.122.249.244.249zM11.991.497a.24.24 0 00.245-.248A.24.24 0 0011.99 0a.24.24 0 00-.244.249c0 .133.108.236.223.247l.021.001zM2.011 6.36a.24.24 0 00.245-.249.24.24 0 00-.244-.249.24.24 0 00-.244.249.24.24 0 00.244.249zm0 11.263a.24.24 0 00-.243.248.24.24 0 00.244.249.24.24 0 00.244-.249.252.252 0 00-.244-.248zm19.995-.018a.24.24 0 00-.245.248.24.24 0 00.245.25.24.24 0 00.244-.25.252.252 0 00-.244-.248z"/></svg>`))
	kimiLogo        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="white" fill-rule="evenodd" d="M21.846 0a1.923 1.923 0 110 3.846H20.15a.226.226 0 01-.227-.226V1.923C19.923.861 20.784 0 21.846 0z"/><path fill="white" fill-rule="evenodd" d="M11.065 11.199l7.257-7.2c.137-.136.06-.41-.116-.41H14.3a.164.164 0 00-.117.051l-7.82 7.756c-.122.12-.302.013-.302-.179V3.82c0-.127-.083-.23-.185-.23H3.186c-.103 0-.186.103-.186.23V19.77c0 .128.083.23.186.23h2.69c.103 0 .186-.102.186-.23v-3.25c0-.069.025-.135.069-.178l2.424-2.406a.158.158 0 01.205-.023l6.484 4.772a7.677 7.677 0 003.453 1.283c.108.012.2-.095.2-.23v-3.06c0-.117-.07-.212-.164-.227a5.028 5.028 0 01-2.027-.807l-5.613-4.064c-.117-.078-.132-.279-.028-.381z"/></svg>`))
	commandCodeLogo = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="white" fill-rule="evenodd" d="M19.334 0a4.67 4.67 0 0 0-4.666 4.668v2H9.334v-2A4.67 4.67 0 0 0 4.668 0 4.67 4.67 0 0 0 0 4.668a4.67 4.67 0 0 0 4.668 4.665h2v5.334h-2A4.67 4.67 0 0 0 0 19.334 4.67 4.67 0 0 0 4.668 24a4.67 4.67 0 0 0 4.666-4.666v-2h5.334v2A4.67 4.67 0 0 0 19.334 24 4.67 4.67 0 0 0 24 19.334a4.67 4.67 0 0 0-4.666-4.667h-2V9.333h2A4.67 4.67 0 0 0 24 4.668 4.673 4.673 0 0 0 19.334 0m-2 6.666v-2c0-1.107.893-2 2-2s2 .893 2 2-.893 2-2 2zm-12.668 0c-1.107 0-2-.893-2-2s.893-2 2-2 2 .893 2 2v2zm4.666 8V9.334h5.334v5.334zm10.002 6.667c-1.107 0-2-.893-2-2v-2h2c1.107 0 2 .892 2 2 0 1.107-.893 2-2 2m-14.668 0c-1.107 0-2-.893-2-2 0-1.108.893-2 2-2h2v2c0 1.107-.893 2-2 2"/></svg>`))
)

// toolName is a quota card's display name.
func toolName(t aiusage.Tool) string {
	switch t {
	case aiusage.ToolClaude:
		return "Claude Code"
	case aiusage.ToolCodex:
		return "Codex"
	case aiusage.ToolGLM:
		return "GLM"
	case aiusage.ToolDeepSeek:
		return "DeepSeek"
	case aiusage.ToolAntigravity:
		return "Antigravity"
	case aiusage.ToolCursor:
		return "Cursor"
	case aiusage.ToolKimi:
		return "Kimi"
	case aiusage.ToolOpencode:
		return "OpenCode Go"
	case aiusage.ToolCommandCode:
		return "Command Code"
	default:
		return "omp"
	}
}

// toolLogo is the tool's mark inside the double ring in its own colour.
func toolLogo(t aiusage.Tool) (*ui.SVG, ui.Color, float32) {
	switch t {
	case aiusage.ToolClaude:
		return claudeLogo, usageClaude, settingsRowMark
	case aiusage.ToolCodex:
		return codexLogo, ink, 35.2
	case aiusage.ToolGLM:
		return glmLogo, ui.Hex("#7AA7FF"), settingsRowMark
	case aiusage.ToolKimi:
		return kimiLogo, ui.Hex("#5AC8FA"), settingsRowMark
	case aiusage.ToolOpencode:
		return opencodeLogo, ink, settingsRowMark
	case aiusage.ToolCommandCode:
		return commandCodeLogo, ui.Hex("#FBBF24"), settingsRowMark
	case aiusage.ToolDeepSeek:
		return dshLogo, deepseekColor, settingsRowMark
	case aiusage.ToolAntigravity:
		return antigravityLogo, ink, settingsRowMark
	case aiusage.ToolCursor:
		return cursorLogo, ink, settingsRowMark
	default:
		return codexLogo, ink, 35.2
	}
}

// --- panelPage ----------------------------------------------------------

func (f *usageFeature) id() pageID    { return pageUsage }
func (f *usageFeature) label() string { return f.host.appLoc().UsagePageTitle() }
func (f *usageFeature) enabled() bool { return f.host.settings.AIUsage.Enabled }

func (f *usageFeature) enabledQuotaTools() []aiusage.Tool {
	var out []aiusage.Tool
	for _, t := range f.quotaTools() {
		if f.quotaOn(t) {
			out = append(out, t)
		}
	}
	return out
}

// width implements pageWidth: 1–2 cards keep the 440pt sheet, 3–4 cards
// widen to 679pt for the 2×2 card grid beside local usage, and with no
// quota card on the page narrows to the local panel alone — never an
// empty left column.
func (f *usageFeature) width() float32 {
	switch n := len(f.enabledQuotaTools()); {
	case n > 2:
		return usageWideSheetW
	case n == 0 && f.localOn():
		return usageLocalSheetW
	}
	return sheetW
}

func (f *usageFeature) maxSize() (float32, float32) {
	return usageWideSheetW, sheetH
}

func (f *usageFeature) maxSizeWithin(limit float32) (float32, float32) {
	if sheetH > limit {
		return 0, 0
	}
	return usageWideSheetW, sheetH
}

// icon is the left-ear's third icon: a miniature of the quota card's
// rings showing the tool with the least remaining window (outer weekly,
// inner 5h; a three-cycle plan adds the monthly ring outside). Without any
// window data it falls back to a plain gauge. The ear recolours ordinary
// icons for hover, but the rings keep their own colours — the colours are
// the information.
func (f *usageFeature) icon(c *ui.Context, _ bool) ui.Element {
	if five, week, month, _, ok := f.leastWindow(); ok {
		e := ui.Box(c).Size(17, 17)
		e.Draw(func(p *ui.Painter, r ui.Rect) {
			if month != nil {
				lw := r.W * 1.8 / 17
				f.drawWindowRing(p, r, r.W*7.5/17, lw, month, usageMonthly, false, false)
				f.drawWindowRing(p, r, r.W*5.5/17, lw, week, usageWeekly, false, false)
				f.drawWindowRing(p, r, r.W*3.5/17, lw, five, usageFive, false, false)
				return
			}
			lw := r.W * 2 / 17
			outerCol, innerCol := usageWeekly, usageFive
			if week != nil {
				outerCol = windowColor(*week)
			}
			if five != nil {
				innerCol = windowColor(*five)
			}
			f.drawWindowRing(p, r, r.W*7.5/17, lw, week, outerCol, false, false)
			f.drawWindowRing(p, r, r.W*4/17, lw, five, innerCol, false, false)
		})
		return e
	}
	return ui.Icon(c, gaugeSymbol)
}

// leastWindow picks the tool with the least remaining window for the ear
// icon and the tools page's AI 用量 card. A three-cycle plan compares all
// three shares, so a nearly spent month wins; its 5-hour and weekly
// windows ride along on the inner rings. Other plans keep the old
// 5-hour-first rule; with no 5-hour data at all, the least weekly
// remaining shows alone. tool names the card the windows belong to — the
// winner, or the weekly winner in the fallback.
func (f *usageFeature) leastWindow() (five, week, month *aiusage.Window, tool aiusage.Tool, ok bool) {
	best := math.Inf(1)
	for _, t := range f.quotaTools() {
		if !f.quotaOn(t) {
			continue
		}
		q, _ := f.quotaShown(t)
		if fv, wk, mo, three := threeCycleWindows(q.Windows); three {
			low := min(fv.LeftPct(), min(wk.LeftPct(), mo.LeftPct()))
			if low < best {
				best, five, week, month, tool, ok = low, fv, wk, mo, t, true
			}
			continue
		}
		for i := range q.Windows {
			w := &q.Windows[i]
			if w.Length >= 6*24*time.Hour || w.LeftPct() >= best {
				continue
			}
			best, five, week, month, tool, ok = w.LeftPct(), w, weeklyWindow(q.Windows), nil, t, true
		}
	}
	if ok {
		return five, week, month, tool, true
	}
	best = math.Inf(1)
	for _, t := range f.quotaTools() {
		if !f.quotaOn(t) {
			continue
		}
		q, _ := f.quotaShown(t)
		if w := weeklyWindow(q.Windows); w != nil && w.LeftPct() < best {
			best, week, tool, ok = w.LeftPct(), w, t, true
		}
	}
	return nil, week, nil, tool, ok
}

// weeklyWindow picks the window the outer ring draws: the unscoped weekly
// one, else the first weekly one a plan has.
func weeklyWindow(ws []aiusage.Window) *aiusage.Window {
	var fallback *aiusage.Window
	for i := range ws {
		if ws[i].Length < 6*24*time.Hour {
			continue
		}
		if ws[i].Model == "" {
			return &ws[i]
		}
		if fallback == nil {
			fallback = &ws[i]
		}
	}
	return fallback
}

// orderedWindows puts the two meters a card shows first: the 5-hour
// session, the unscoped week, then any model-scoped weeks in the order
// Claude Code printed them.
func orderedWindows(ws []aiusage.Window) []aiusage.Window {
	var five, week, rest []aiusage.Window
	for _, w := range ws {
		switch {
		case w.Model == "" && w.Length < 6*24*time.Hour && len(five) == 0:
			five = append(five, w)
		case w.Model == "" && len(week) == 0:
			week = append(week, w)
		default:
			rest = append(rest, w)
		}
	}
	out := make([]aiusage.Window, 0, len(ws))
	out = append(out, five...)
	out = append(out, week...)
	return append(out, rest...)
}

// windowLabel is a window's card name in the language of l.
func windowLabel(l locales.Messages, w aiusage.Window) string {
	switch w.Name {
	case "Month":
		return l.UsageMonthLabel()
	case "API":
		return l.UsageAPILabel()
	case "5 hours":
		return l.UsageWindowFive()
	case "7 days":
		return l.UsageWindowWeekly()
	}
	if w.Length >= 6*24*time.Hour {
		if _, scope, ok := strings.Cut(w.Name, "·"); ok && w.Model != "" {
			return l.UsageWindowScoped(strings.TrimSpace(scope))
		}
		return l.UsageWindowWeekly()
	}
	if w.Name != "" {
		return w.Name
	}
	return l.UsageWindowFive()
}

// windowLabelTriple names a window on a three-cycle card. The unscoped
// week reads 本周 there, the word the three-row design uses; 2-window cards
// keep their 每周 / Week label.
func windowLabelTriple(l locales.Messages, w aiusage.Window) string {
	if w.Model == "" && w.Length >= 6*24*time.Hour && !monthlyWindow(w) {
		return l.UsageThisWeek()
	}
	return windowLabel(l, w)
}

// windowShown is the share a meter fills: how much is used by default, how
// much is left when the setting asks for it.
func (f *usageFeature) windowShown(w aiusage.Window) float64 {
	used := max(0, min(100, w.UsedPct))
	if f.cfg().QuotaLeft {
		return 100 - used
	}
	return used
}

// windowLeft is the remaining share regardless of the page's used/left
// setting. The tools card's 2 × 1 main value is the tightest remaining
// share by v2 §3, and its rails use the same meaning.
func (f *usageFeature) windowLeft(w aiusage.Window) float64 {
	return 100 - max(0, min(100, w.UsedPct))
}

// quotaPctText prints a share as Magpie does: whole numbers unchanged,
// anything else with one decimal. "41%" and "12.5%".
func quotaPctText(v float64) string {
	v = max(0, min(100, v))
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f%%", v)
	}
	return fmt.Sprintf("%.1f%%", v)
}

// monthlyWindow reports whether a window is a monthly allowance: OpenCode
// Go's Month, Cursor's billing month and API pool, or any unscoped window
// a month long. The scoped weekly windows Claude Code adds stay weekly.
func monthlyWindow(w aiusage.Window) bool {
	if w.Model != "" {
		return false
	}
	if w.Name == "Month" || w.Name == "API" {
		return true
	}
	return w.Length >= 25*24*time.Hour
}

// threeCycleWindows recognizes a plan that shows all three cycles at once:
// the 5-hour session, the unscoped week and a monthly allowance. Only that
// shape gets the third ring and the third card row; 2-window plans keep
// their double ring, and Claude's per-model weeks are not a third cycle.
func threeCycleWindows(ws []aiusage.Window) (five, week, month *aiusage.Window, ok bool) {
	for i := range ws {
		w := &ws[i]
		if w.Model != "" {
			continue
		}
		switch {
		case w.Length < 6*24*time.Hour:
			if five == nil {
				five = w
			}
		case !monthlyWindow(*w):
			if week == nil {
				week = w
			}
		default:
			if month == nil {
				month = w
			}
		}
	}
	if five == nil || week == nil || month == nil {
		return nil, nil, nil, false
	}
	return five, week, month, true
}

// lowestLeft is the tightest remaining share across every window, the
// number the card's 快用完了 tag watches.
func lowestLeft(ws []aiusage.Window) float64 {
	lowest := 101.0
	for _, w := range ws {
		lowest = min(lowest, w.LeftPct())
	}
	return lowest
}

// windowColor is a window's dot and arc colour; a window at or above 90%
// used is red whichever way the number is shown, as Magpie marks it.
func windowColor(w aiusage.Window) ui.Color {
	if max(0, min(100, w.UsedPct)) >= 90 {
		return danger
	}
	if monthlyWindow(w) {
		return usageMonthly
	}
	if w.Length >= 6*24*time.Hour {
		return usageWeekly
	}
	return usageFive
}

// title is the back row's page name; the data stamp is in actions.
func (f *usageFeature) title() string { return f.host.appLoc().UsagePageTitle() }

// stamp is the data age — or progress while any source is busy — shown
// just left of the refresh button; empty before the first answer.
func (f *usageFeature) stamp(c *ui.Context) string {
	l := tloc(c)
	if f.anyQuotaBusy() || f.localBusy {
		return l.UsageUpdating()
	}
	at := f.lastUpdatedAt()
	if at.IsZero() {
		return ""
	}
	ago := usageAgo(l, at, f.deps.now())
	if f.offline() {
		return l.UsageUpdatedAgoOffline(ago)
	}
	return l.UsageUpdatedAgo(ago)
}

// actions is the data stamp and the refresh button; 「刷新」 is the
// button's tooltip and accessible name.
func (f *usageFeature) actions(c *ui.Context) []ui.Element {
	var out []ui.Element
	if s := f.stamp(c); s != "" {
		out = append(out, panelLabel(c, "usage-stamp", s, 10, 600).TextColor(ink3))
	}
	b := f.host.iconButton(c, "usage-refresh", refreshSymbol, tloc(c).UsageRefresh())
	if b.Clicked() && f.host.tab == pageUsage {
		f.requestRefresh()
	}
	return append(out, b)
}

// body is the fixed 416 × 174 two-column layout: quota cards on the left
// (203 wide, two 84-tall cards), local usage on the right (187 wide). No
// part of it scrolls — the user reads every state at once.
func (f *usageFeature) body(c *ui.Context, _ bool, _ bool) ui.Element {
	if !f.anySource() {
		l := tloc(c)
		return f.host.emptyState(c, gaugeSymbol, l.UsageEmptyTitle(), l.UsageEmptyDetail())
	}
	enabled := f.enabledQuotaTools()
	wide := len(enabled) > 2
	quotaW := float32(usageLeftW)
	if wide {
		quotaW = 2*usageLeftW + usageCardGap
	}
	root := ui.Row(c.Key("usage")).FillWidth().FillHeight().Gap(usageCardGap).PassThrough()
	root.Children(func() {
		prevHover := f.hoverTool
		f.hoverTool = "" // rebuilt each frame by the cards below
		if len(enabled) > 0 {
			ui.Column(c.Key("usage-quota")).Width(quotaW).FillHeight().Gap(usageCardGap).Children(func() {
				f.quotaGrid(c, enabled, wide)
			})
		}
		if f.localOn() {
			ui.Column(c.Key("usage-local")).Width(usageRightW).FillHeight().Children(func() {
				f.localPanel(c)
			})
		} else {
			ui.Box(c).Width(usageRightW)
		}
		if f.codexResetConfirm {
			f.lastInteractivePop = false
			f.popHovered = false
			f.codexResetDialog(c)
		} else {
			popTool := f.hoverTool
			popCol := f.hoverCol
			tentativePop := false
			if f.lastInteractivePop && prevHover != "" && (f.popHovered || popTool == "" || popCol != f.lastHoverCol) && popTool != prevHover {
				popTool = prevHover
				popCol = f.lastHoverCol
				tentativePop = true
			}
			if popTool != "" {
				popLeft := float32(0)
				if wide && popCol == 0 {
					popLeft = usageLeftW
				}
				q, popStale := f.quotaShown(popTool)
				interactivePop := popTool == aiusage.ToolCodex && q.ResetCredits != nil && q.ResetCredits.Count > 0
				popTop := float32(6)
				if interactivePop {
					popTop = 0
				}
				pop := ui.Column(c.Key("usage-pop")).Absolute().Left(popLeft).Top(popTop).Width(300).Radius(14).
					Background(usagePopBG).Border(0.5, usagePopEdge).
					Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.55)).
					Padding(12, 14, 12, 14)
				if interactivePop {
					_, _, f.popHovered = pop.PointerPosition()
				} else {
					pop.IgnoreInput(true)
					f.popHovered = false
				}
				pop.Children(func() { f.popoverBody(c, popTool, popStale) })
				if tentativePop && !f.popHovered {
					f.lastInteractivePop = false
				} else {
					f.hoverTool = popTool
					f.lastHoverCol = popCol
					f.lastInteractivePop = interactivePop
				}
			} else {
				f.lastInteractivePop = false
				f.popHovered = false
			}
		}
	})
	return root
}

// anySource reports whether at least one card or the local section shows.
func (f *usageFeature) anySource() bool {
	if len(f.enabledQuotaTools()) > 0 {
		return true
	}
	return f.localOn()
}

// quotaGrid draws 1–2 cards stacked in one column, 3–4 cards in a 2×2 grid,
// or 5–8 cards in a 2×4 compact-row grid.
func (f *usageFeature) quotaGrid(c *ui.Context, tools []aiusage.Tool, wide bool) {
	if !wide {
		for _, t := range tools {
			card := f.quotaCard(c, t, 0)
			if _, _, over := card.PointerPosition(); over {
				f.hoverTool = t
				f.hoverCol = 0
			}
		}
		return
	}
	if len(tools) > 4 {
		for row := 0; row < 4; row++ {
			start := row * 2
			if start >= len(tools) {
				break
			}
			ui.Row(c.Key(fmt.Sprintf("quota-crow-%d", row))).FillWidth().Height(usageCompactRowH).Gap(usageCardGap).Children(func() {
				for col := 0; col < 2; col++ {
					idx := start + col
					if idx < len(tools) {
						t := tools[idx]
						card := f.quotaCompactCard(c, t, usageLeftW)
						if _, _, over := card.PointerPosition(); over {
							f.hoverTool = t
							f.hoverCol = col
						}
					} else {
						ui.Box(c).Width(usageLeftW).Height(usageCompactRowH)
					}
				}
			})
		}
		return
	}
	for row := 0; row < 2; row++ {
		start := row * 2
		if start >= len(tools) {
			break
		}
		ui.Row(c.Key(fmt.Sprintf("quota-row-%d", row))).FillWidth().Height(usageCardH).Gap(usageCardGap).Children(func() {
			for col := 0; col < 2; col++ {
				idx := start + col
				if idx < len(tools) {
					t := tools[idx]
					card := f.quotaCard(c, t, usageLeftW)
					if _, _, over := card.PointerPosition(); over {
						f.hoverTool = t
						f.hoverCol = col
					}
				} else {
					ui.Box(c).Width(usageLeftW).Height(usageCardH)
				}
			}
		})
	}
}

func (f *usageFeature) codexResetDialog(c *ui.Context) {
	l := tloc(c)
	ov := ui.Column(c.Key("codex-reset-confirm")).Absolute().Left(0).Top(0).FillWidth().FillHeight().
		Background(ui.RGBA(0, 0, 0, 0.65)).Center()
	ov.Children(func() {
		box := ui.Column(c.Key("codex-reset-box")).Width(320).Radius(14).
			Background(usagePopBG).Border(0.5, usagePopEdge).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.55)).
			Padding(14, 16, 14, 16).Gap(8)
		box.Children(func() {
			panelLabel(c, nil, l.UsageResetConfirmTitle(), 13, 600).TextColor(ink)
			panelLines(c, l.UsageResetConfirmBody(), 11, 0).TextColor(ink2)
			ui.Row(c.Key("codex-reset-actions")).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				f.quotaButton(c, "codex-reset-cancel", l.UsageResetConfirmCancel(), f.cancelUseCodexReset)
				okBtn := ui.ButtonBase(c.Key("codex-reset-ok")).Height(22).Radius(11).Padding(0, 10, 0, 10).
					AlignItems(ui.Center).Background(accent).Label(l.UsageResetConfirmOK())
				if okBtn.Hovered() {
					okBtn.Background(accent.Alpha(0.85))
				}
				okBtn.Children(func() {
					panelLabel(c, nil, l.UsageResetConfirmOK(), 10.5, 600).TextColor(ui.RGB(255, 255, 255))
				})
				if okBtn.Clicked() {
					f.confirmUseCodexReset()
				}
			})
		})
	})
}

// quotaCard draws one tool's card: the double ring plus name/plan, two
// window lines and a pace line — or a state message when the fetch could
// not produce numbers.
func (f *usageFeature) quotaCard(c *ui.Context, tool aiusage.Tool, width float32) ui.Element {
	st := f.quotaState(tool)
	shown, stale := f.quotaShown(tool)
	card := ui.Row(c.Key("quota-"+string(tool))).Height(usageCardH).MinWidth(0).
		Radius(14).Padding(0, 10, 0, 10).AlignItems(ui.Center).Gap(9)
	if width > 0 {
		card.Width(width)
	}
	if _, _, over := card.PointerPosition(); over {
		card.Background(fill2)
		f.hoverTool = tool
	} else {
		card.Background(fill1)
	}
	card.Children(func() {
		f.quotaRing(c, tool, shown, stale)
		ui.Column(c.Key("info")).Grow(1).MinWidth(0).Children(func() {
			f.quotaInfo(c, tool, st, shown, stale, width)
		})
	})
	return card
}

// quotaCompactCard draws one 39pt compact row for the 5–8 card layout:
// small 28pt double ring + full tool name (shrunk if needed, never truncated) +
// 5h/weekly percentages or balance amount.
func (f *usageFeature) quotaCompactCard(c *ui.Context, tool aiusage.Tool, width float32) ui.Element {
	st := f.quotaState(tool)
	shown, stale := f.quotaShown(tool)
	showNumbers := false
	switch {
	case st.latest.FetchedAt.IsZero():
	case st.latest.Status == aiusage.QuotaOK:
		showNumbers = quotaUsable(shown)
	case st.latest.Status.Transient():
		showNumbers = stale
	}
	name := toolName(tool)
	_, three := compactWindows(shown.Windows)
	gap := float32(7)
	if three {
		gap = 6 // three metrics need the room; the name still prints whole
	}
	card := ui.Row(c.Key("quota-c-"+string(tool))).Width(width).Height(usageCompactRowH).MinWidth(0).
		Radius(10).Padding(0, 8, 0, 8).AlignItems(ui.Center).Gap(gap)
	if _, _, over := card.PointerPosition(); over {
		card.Background(fill2)
		f.hoverTool = tool
	} else {
		card.Background(fill1)
	}
	// Measure right-side metrics width so the full name scales down to fit
	// without wrapping or ellipsis.
	metricsW := f.compactMetricsWidth(c, tool, st, shown, showNumbers)
	availNameW := max(float32(40), width-16-usageCompactRingSize-gap-6-metricsW)
	nameSize := fitTextSize(c, name, availNameW, 600, []float32{11.5, 11, 10.5, 10, 9.5, 9, 8.5})

	card.Children(func() {
		f.quotaRingSized(c, tool, shown, stale, usageCompactRingSize)
		panelLabel(c, nil, name, nameSize, 600).TextColor(ink).Grow(1).MinWidth(0)
		f.compactMetrics(c, tool, st, shown, showNumbers, stale)
	})
	return card
}

func fitTextSize(c *ui.Context, text string, maxW float32, weight int, sizes []float32) float32 {
	for _, sz := range sizes {
		mw, _ := c.MeasureText(0, ui.Span{Text: text, Size: sz, Weight: weight})
		if mw <= maxW {
			return sz
		}
	}
	return sizes[len(sizes)-1]
}

func (f *usageFeature) compactStatusText(c *ui.Context, tool aiusage.Tool, st *usageQuotaState) string {
	l := tloc(c)
	if st.latest.FetchedAt.IsZero() {
		return l.UsageQuerying()
	}
	switch st.latest.Status {
	case aiusage.QuotaNotLoggedIn:
		if tool == aiusage.ToolCodex || tool == aiusage.ToolClaude || tool == aiusage.ToolCursor {
			return l.SettingsAISourceMissing()
		}
		return l.UsagePasteKeyPrompt()
	case aiusage.QuotaExpired:
		// A lapsed key wants a fresh key, not "reopen the app".
		switch tool {
		case aiusage.ToolClaude, aiusage.ToolCodex:
			return l.UsageSignInExpired(toolName(tool))
		case aiusage.ToolCursor:
			return l.SettingsAISourceMissing()
		default:
			return l.UsagePasteKeyPrompt()
		}
	case aiusage.QuotaLimitReached:
		return l.UsageLimitReached()
	case aiusage.QuotaRateLimited:
		return l.UsageRateLimited()
	case aiusage.QuotaNoCLI:
		return l.UsageNoCLI()
	default:
		return l.UsageUnavailable()
	}
}

// compactWindows are the windows a compact row prints, with whether the
// row is the three-cycle shape. Two-window plans keep their old pair;
// three-cycle plans show 5 小时 / 本周 / 本月 instead of dropping the month.
func compactWindows(ws []aiusage.Window) ([]aiusage.Window, bool) {
	if five, week, month, ok := threeCycleWindows(ws); ok {
		return []aiusage.Window{*five, *week, *month}, true
	}
	ordered := orderedWindows(ws)
	if len(ordered) > 2 {
		ordered = ordered[:2]
	}
	return ordered, false
}

func (f *usageFeature) compactMetricsWidth(c *ui.Context, tool aiusage.Tool, st *usageQuotaState, q aiusage.Quota, showNumbers bool) float32 {
	if !showNumbers {
		txt := f.compactStatusText(c, tool, st)
		mw, _ := c.MeasureText(0, ui.Span{Text: txt, Size: 9.5, Weight: 0})
		return mw + 2
	}
	if q.Balance != nil {
		mw, _ := c.MeasureText(0, ui.Span{Text: q.Balance.Text, Size: 11, Weight: 600})
		return mw + 2
	}
	ordered, three := compactWindows(q.Windows)
	size, dot, itemGap, gap := float32(10.5), float32(5), float32(3), float32(6)
	if three {
		size, dot, itemGap, gap = 9.5, 4, 1.5, 3.5
	}
	var total float32
	for i, w := range ordered {
		if i > 0 {
			total += gap
		}
		pct := fmt.Sprintf("%.0f%%", f.windowShown(w))
		mw, _ := c.MeasureText(0, ui.Span{Text: pct, Size: size, Weight: 600})
		total += dot + itemGap + mw
	}
	return total + 2
}

func (f *usageFeature) compactMetrics(c *ui.Context, tool aiusage.Tool, st *usageQuotaState, q aiusage.Quota, showNumbers, stale bool) {
	if !showNumbers {
		txt := f.compactStatusText(c, tool, st)
		panelLabel(c, nil, txt, 9.5, 0).TextColor(ink3)
		return
	}
	if q.Balance != nil {
		col := ink
		if stale {
			col = ink3
		}
		panelLabel(c, nil, q.Balance.Text, 11, 600).TextColor(col)
		return
	}
	ordered, three := compactWindows(q.Windows)
	size, dot, itemGap, gap := float32(10.5), float32(5), float32(3), float32(6)
	if three {
		size, dot, itemGap, gap = 9.5, 4, 1.5, 3.5
	}
	ui.Row(c.Key("cm")).AlignItems(ui.Center).Gap(gap).Shrink(0).Children(func() {
		for _, w := range ordered {
			col := windowColor(w)
			pctCol := ink
			if col == danger {
				pctCol = danger
			}
			if stale {
				col = col.Alpha(0.45)
				pctCol = ink3
			}
			ui.Row(c.Key("cw-" + windowLabel(tloc(c), w))).AlignItems(ui.Center).Gap(itemGap).Children(func() {
				ui.Box(c).Size(dot, dot).Radius(dot / 2).Background(col)
				panelLabel(c, nil, fmt.Sprintf("%.0f%%", f.windowShown(w)), size, 600).TextColor(pctCol)
			})
		}
	})
}

func (f *usageFeature) quotaInfo(c *ui.Context, tool aiusage.Tool, st *usageQuotaState, q aiusage.Quota, stale bool, cardW float32) {
	now := f.deps.now()
	showNumbers := false
	switch {
	case st.latest.FetchedAt.IsZero():
		// First fetch not answered yet.
	case st.latest.Status == aiusage.QuotaOK:
		showNumbers = quotaUsable(q)
	case st.latest.Status.Transient():
		showNumbers = stale // last good numbers stay, dimmed
	}
	five, week, month, three := threeCycleWindows(q.Windows)
	three = three && showNumbers && q.Balance == nil
	if three {
		f.tripleTitle(c, tool, q, stale, lowestLeft(q.Windows) < 10, now, cardW)
	} else {
		f.cardTitle(c, tool, q)
	}
	if showNumbers {
		if q.Balance != nil {
			f.balanceInfo(c, q.Balance, stale)
			return
		}
		if three {
			for _, w := range []aiusage.Window{*five, *week, *month} {
				f.windowLineTriple(c, w, stale, now)
			}
			return
		}
		ordered := orderedWindows(q.Windows)
		if len(ordered) > 2 {
			ordered = ordered[:2] // the rest are in the hover detail
		}
		for _, w := range ordered {
			f.windowLine(c, w, stale, now)
		}
		if tool == aiusage.ToolCodex && q.ResetCredits != nil && q.ResetCredits.Count > 0 {
			f.resetCreditsLine(c, q.ResetCredits, stale, false)
		} else {
			f.paceLine(c, q, stale, now)
		}
		return
	}
	if st.latest.FetchedAt.IsZero() {
		panelLabel(c, nil, tloc(c).UsageQuerying(), 11, 0).TextColor(ink3).Margin(4, 0, 0, 0)
		return
	}
	if tool == aiusage.ToolClaude && st.latest.Status == aiusage.QuotaNotLoggedIn {
		f.claudeSignIn(c)
		return
	}
	f.quotaMessage(c, tool, st.latest, now)
}

// cardTitle is the usual name + plan row.
func (f *usageFeature) cardTitle(c *ui.Context, tool aiusage.Tool, q aiusage.Quota) {
	ui.Row(c.Key("name")).AlignItems(ui.Center).Gap(5).Children(func() {
		panelLabel(c, nil, toolName(tool), 12, 600).TextColor(ink)
		if q.Plan != "" {
			panelLabel(c, nil, q.Plan, 9.5, 600).TextColor(ink2).
				Background(fill2).Radius(5).Padding(1, 5, 1, 5)
		}
	})
}

// tripleTitle is the three-cycle card's first row: name and plan on the
// left, and on the right the 快用完了 warning or the stale age. Normal data
// draws no tag at all — the old 正常 line is gone, the three rows below
// carry the whole story inside 84pt.
func (f *usageFeature) tripleTitle(c *ui.Context, tool aiusage.Tool, q aiusage.Quota, stale, low bool, now time.Time, cardW float32) {
	l := tloc(c)
	name := toolName(tool)
	tag, tagCol, tagWeight := "", ink3, 500
	switch {
	case stale:
		tag = usageAgo(l, q.FetchedAt, now)
	case low:
		tag, tagCol, tagWeight = l.UsageRunningLow(), danger, 600
	}
	plan := q.Plan
	nameSize, planSize, tagSize := float32(12), float32(9.5), float32(9.5)
	measure := func(s string, size float32, weight int) float32 {
		mw, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: weight})
		return mw
	}
	// The 213pt grid card leaves 134pt for this column (padding 10+10, the
	// 50pt ring, the 9pt gap). The one-card layout has no such bound.
	avail := float32(0)
	if cardW > 0 {
		avail = cardW - 2*10 - usageRingSize - 9
	}
	if avail > 0 {
		width := func() float32 {
			gaps := float32(1) // the trailing spacer always takes a gap
			total := measure(name, nameSize, 600)
			if plan != "" {
				total += measure(plan, planSize, 600) + 10
				gaps++
			}
			if tag != "" {
				total += measure(tag, tagSize, tagWeight)
				gaps++
			}
			return total + gaps*5
		}
		for width() > avail && nameSize > 9.5 {
			nameSize -= 0.5
		}
		for width() > avail && tagSize > 8.5 {
			tagSize -= 0.5
		}
		for width() > avail && planSize > 8.5 {
			planSize -= 0.5
		}
		if width() > avail {
			plan = "" // the redundant pill yields before a label gets cut
		}
	}
	ui.Row(c.Key("name")).AlignItems(ui.Center).Gap(5).Children(func() {
		panelLabel(c, nil, name, nameSize, 600).TextColor(ink).SingleLine()
		if plan != "" {
			panelLabel(c, nil, plan, planSize, 600).TextColor(ink2).
				Background(fill2).Radius(5).Padding(1, 5, 1, 5).SingleLine()
		}
		ui.Box(c).Grow(1)
		if tag != "" {
			panelLabel(c, nil, tag, tagSize, tagWeight).TextColor(tagCol).SingleLine()
		}
	})
}

// windowLineTriple is one of the three-cycle card's rows: colour dot,
// window name, the shown share (used, or left when the setting asks) and
// its reset time, right-aligned.
func (f *usageFeature) windowLineTriple(c *ui.Context, w aiusage.Window, stale bool, now time.Time) {
	l := tloc(c)
	name := windowLabelTriple(l, w)
	col := windowColor(w)
	pctCol := ink
	if col == danger {
		pctCol = danger
	}
	if stale {
		col = col.Alpha(0.45)
		pctCol = ink3
	}
	ui.Row(c.Key("wl-"+name)).FillWidth().AlignItems(ui.Center).Gap(3).Margin(2.5, 0, 0, 0).Children(func() {
		ui.Box(c).Size(4.5, 4.5).Radius(2.25).Background(col).Shrink(0)
		panelLabel(c, nil, name, 10, 0).TextColor(ink2).Width(31)
		panelLabel(c, nil, f.shownShort(l, w), 10, 600).TextColor(pctCol).MinWidth(26)
		ui.Box(c).Grow(1)
		if !w.ResetsAt.IsZero() {
			panelLabel(c, nil, usageResetShort(l, w.ResetsAt, now), 9.5, 0).TextColor(ink3)
		}
	})
}

func (f *usageFeature) balanceInfo(c *ui.Context, bal *aiusage.BalanceInfo, stale bool) {
	l := tloc(c)
	col := ink
	if stale {
		col = ink3
	}
	panelLabel(c, nil, bal.Text, 12, 600).TextColor(col).Margin(4, 0, 0, 0)
	if bal.TopUp != "" && bal.Granted != "" {
		panelLabel(c, nil, l.UsageBalanceSplit(bal.TopUp, bal.Granted), 10, 0).TextColor(ink3).Margin(3, 0, 0, 0)
	}
}

func (f *usageFeature) resetCreditsLine(c *ui.Context, rc *aiusage.ResetCredits, stale, showButton bool) {
	l := tloc(c)
	col := ink2
	if stale {
		col = ink3
	}
	ui.Row(c.Key("reset-credits")).AlignItems(ui.Center).Gap(3).Margin(3, 0, 0, 0).Children(func() {
		panelLabel(c, nil, l.UsageResetCreditsLine(rc.Count), 9.5, 0).TextColor(col)
		if !rc.SoonestAt.IsZero() {
			exp := l.UsageResetCreditsExpires(rc.SoonestAt.Local().Format("01-02"))
			panelLabel(c, nil, exp, 9, 0).TextColor(ink3)
		}
		if !showButton {
			return
		}
		ui.Box(c).Grow(1)
		b := ui.ButtonBase(c.Key("codex-use-reset")).Height(16).Radius(8).Padding(0, 6, 0, 6).
			AlignItems(ui.Center).Label(l.UsageResetUseButton()).Background(fill2)
		if f.codexResetBusy {
			b.Disabled(true)
			b.Children(func() {
				panelLabel(c, nil, l.UsageResetUseButton(), 9, 600).TextColor(ink3)
			})
		} else {
			if b.Hovered() {
				f.popHovered = true
				b.Background(fill3)
			}
			b.Children(func() {
				panelLabel(c, nil, l.UsageResetUseButton(), 9, 600).TextColor(ink)
			})
			if b.Clicked() {
				f.requestUseCodexReset()
			}
		}
	})
}

// claudeSignIn is the Claude card's signed-out state: Rakko's own sign-in
// can start here. The browser flow is one click — Claude Code opens the
// browser and finishes through its own callback — and a sign-in that ended
// without credentials says so and offers another try.
func (f *usageFeature) claudeSignIn(c *ui.Context) {
	l := tloc(c)
	s := &f.claudeLogin
	block := ui.Column(c.Key("claude-signin")).Gap(3).Margin(4, 0, 0, 0)
	block.Children(func() {
		switch {
		case s.busy:
			panelLabel(c, nil, l.UsageClaudeWaiting(), 10.5, 0).TextColor(ink3)
			// 取消 sits on its own line: the waiting line is already the
			// width of the card's info column.
			ui.Row(c.Key("login-cancel")).FillWidth().Height(20).Justify(ui.End).Children(func() {
				f.quotaButton(c, "claude-cancel", l.UsageClaudeCancel(), f.cancelClaudeLogin)
			})
		case s.failed:
			ui.Row(c.Key("login-failed")).Height(20).AlignItems(ui.Center).Gap(6).Children(func() {
				panelLabel(c, nil, l.UsageClaudeLoginFailed(), 10.5, 0).TextColor(danger)
				f.quotaButton(c, "claude-retry", l.UsageClaudeLogin(), f.startClaudeLogin)
			})
		case s.cancelled:
			ui.Row(c.Key("login-cancelled")).Height(20).AlignItems(ui.Center).Gap(6).Children(func() {
				panelLabel(c, nil, l.UsageClaudeLoginCancelled(), 10.5, 0).TextColor(ink3)
				f.quotaButton(c, "claude-retry", l.UsageClaudeLogin(), f.startClaudeLogin)
			})
		default:
			ui.Row(c.Key("login-out")).Height(20).AlignItems(ui.Center).Gap(6).Children(func() {
				panelLabel(c, nil, l.UsageSignedOutClaude(), 10.5, 0).TextColor(ink3)
				f.quotaButton(c, "claude-login", l.UsageClaudeLogin(), f.startClaudeLogin)
			})
		}
	})
}

// quotaButton is the card's 20pt capsule action: 登录, 取消, 重试.
func (f *usageFeature) quotaButton(c *ui.Context, key, label string, fn func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(20).Radius(10).Padding(0, 8, 0, 8).
		AlignItems(ui.Center).Label(label).Tooltip(label)
	b.Background(fill2)
	if b.Hovered() {
		b.Background(fill3)
	}
	b.Children(func() {
		panelLabel(c, nil, label, 10, 600).TextColor(ink)
	})
	if b.Clicked() {
		fn()
	}
	return b
}

// quotaMessage is the card's state text for the answers that produce no
// numbers: 未登录, 已过期, 额度上限, 查询限流, 查不到.
func (f *usageFeature) quotaMessage(c *ui.Context, tool aiusage.Tool, q aiusage.Quota, now time.Time) {
	// Each line must fit the 124pt info column at 10.5pt: a longer line
	// wraps inside the card and the third line falls out of it (the page
	// audit measures every line, so this cannot regress silently).
	l := tloc(c)
	var lines string
	switch q.Status {
	case aiusage.QuotaNotLoggedIn:
		switch tool {
		case aiusage.ToolClaude:
			lines = l.UsageSignedOutClaude()
		case aiusage.ToolCodex:
			lines = l.UsageSignedOutCodex()
		case aiusage.ToolAntigravity, aiusage.ToolCursor:
			lines = l.SettingsAISourceMissing()
		default:
			lines = l.UsagePasteKeyPrompt()
		}
	case aiusage.QuotaExpired:
		// A lapsed key wants a fresh key, not "reopen the app".
		switch tool {
		case aiusage.ToolClaude, aiusage.ToolCodex:
			lines = l.UsageSignInExpired(toolName(tool))
		case aiusage.ToolCursor:
			lines = l.SettingsAISourceMissing()
		default:
			lines = l.UsagePasteKeyPrompt()
		}
	case aiusage.QuotaLimitReached:
		// The vendor said the allowance is used up: say so, and when it
		// comes back if its message named the reset.
		lines = l.UsageLimitReached()
		if !q.LimitResetsAt.IsZero() {
			lines = l.UsageLimitReachedUntil(usageResetIn(l, q.LimitResetsAt, now))
		}
	case aiusage.QuotaRateLimited:
		lines = l.UsageRateLimited()
	case aiusage.QuotaNoCLI:
		lines = l.UsageNoCLI()
	default:
		lines = l.UsageUnavailable()
		if netproxy.ProxyAuthText(q.Err) {
			// The one failure with a cause worth naming: the proxy wants
			// credentials, and no retry of this card will change that.
			lines = l.UsageProxyAuth()
		}
	}
	panelLines(c, lines, 10.5, 0).TextColor(ink3).Margin(4, 0, 0, 0)
}

// windowLine is one card row: coloured dot, window name, the shown share
// (used, or left when the setting asks) and its reset time.
func (f *usageFeature) windowLine(c *ui.Context, w aiusage.Window, stale bool, now time.Time) {
	l := tloc(c)
	name := windowLabel(l, w)
	col := windowColor(w)
	pctCol := ink
	if col == danger {
		pctCol = danger
	}
	if stale {
		col = col.Alpha(0.45)
		pctCol = ink3
	}
	ui.Row(c.Key("wl-"+name)).AlignItems(ui.Center).Gap(4).Margin(3, 0, 0, 0).Children(func() {
		panelLabel(c, nil, name, 10.5, 0).TextColor(ink2).Width(31)
		// The mode rides on the number, as Magpie's 「41% used」 does, so
		// the row states which share it shows without a second label.
		panelLabel(c, nil, f.shownShort(l, w), 10, 600).TextColor(pctCol).MinWidth(26)
		if !w.ResetsAt.IsZero() {
			panelLabel(c, nil, usageResetShort(l, w.ResetsAt, now), 9.5, 0).TextColor(ink3)
		}
	})
}

// paceLine is the card's last row: 「N 分钟前的数据」 for stale numbers,
// red 快用完了 under 10% left, the orange depletion estimate naming the
// window that runs out first, otherwise the quiet 正常 line.
func (f *usageFeature) paceLine(c *ui.Context, q aiusage.Quota, stale bool, now time.Time) {
	l := tloc(c)
	text, col := l.UsagePaceSteady(), ink3
	if stale {
		text = l.UsageStaleData(usageAgo(l, q.FetchedAt, now))
	} else {
		ordered := orderedWindows(q.Windows)
		if len(ordered) > 2 {
			ordered = ordered[:2]
		}
		lowest := 101.0
		for _, w := range ordered {
			if w.LeftPct() < lowest {
				lowest = w.LeftPct()
			}
		}
		runsOut, d := false, time.Duration(0)
		name := ""
		for _, w := range ordered {
			if pi, ok := f.paceOf(&w, now); ok && !pi.LastsUntilReset {
				if !runsOut || pi.RunsOutIn < d {
					d, name = pi.RunsOutIn, windowLabel(l, w)
				}
				runsOut = true
			}
		}
		switch {
		case lowest < 10:
			text, col = l.UsageRunningLow(), danger
		case runsOut:
			text, col = l.UsageWindowRunsOut(name, usageDeplete(l, d)), usageFive
		}
	}
	panelLabel(c, nil, text, 10, 0).TextColor(col).Margin(3, 0, 0, 0)
}

// quotaRing draws the card's 50pt double ring and centres the tool logo on
// the circle centre — the mock's .rg/.logo stack; Center on the ring box
// puts the child's geometric centre over the middle of the inner circle's
// hollow. Without window data it leaves the tracks and dims the logo.
func (f *usageFeature) quotaRing(c *ui.Context, tool aiusage.Tool, q aiusage.Quota, stale bool) {
	f.quotaRingSized(c, tool, q, stale, usageRingSize)
}

func (f *usageFeature) quotaRingSized(c *ui.Context, tool aiusage.Tool, q aiusage.Quota, stale bool, ring float32) {
	if tool == aiusage.ToolDeepSeek || q.Balance != nil {
		logo, col, _ := toolLogo(tool)
		logoSize := 30 * ring / usageRingSize
		ui.Box(c.Key("ring")).Size(ring, ring).Center().Children(func() {
			ui.Icon(c, logo).Size(logoSize, logoSize).TextColor(col)
		})
		return
	}
	k := ring / 64
	e := ui.Box(c.Key("ring")).Size(ring, ring).Center()
	five, week, month, three := quotaRingWindows(q.Windows)
	has := len(q.Windows) > 0
	tick := ring >= 40 // 28pt compact rings have no room for a legible tick
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		if three {
			// Design scheme A: month outside, week between, 5 hours inside.
			const lw = 3.6
			f.drawWindowRing(p, r, 29.5*k, lw*k, month, usageMonthly, stale, tick)
			f.drawWindowRing(p, r, 23.5*k, lw*k, week, usageWeekly, stale, tick)
			f.drawWindowRing(p, r, 17.5*k, lw*k, five, usageFive, stale, tick)
			return
		}
		// The outer arc takes the colour of the window it actually draws:
		// a monthly window is ice blue, a weekly one green.
		outerCol, innerCol := usageWeekly, usageFive
		if week != nil {
			outerCol = windowColor(*week)
		}
		if five != nil {
			innerCol = windowColor(*five)
		}
		f.drawWindowRing(p, r, 28*k, 5*k, week, outerCol, stale, tick)
		f.drawWindowRing(p, r, 20*k, 5*k, five, innerCol, stale, tick)
	})
	e.Children(func() {
		logo, col, size := toolLogo(tool)
		ic := ui.Icon(c, logo).Size(size*k, size*k).TextColor(col)
		if !has {
			ic.Opacity(0.4)
		}
	})
}

// ringWindows picks the two windows the double ring draws: the 5-hour
// session inside, the unscoped week outside.
func ringWindows(ws []aiusage.Window) (five, week *aiusage.Window) {
	for i := range ws {
		w := &ws[i]
		if w.Length < 6*24*time.Hour && five == nil {
			five = w
		}
		if w.Length >= 6*24*time.Hour && w.Model == "" && week == nil {
			week = w
		}
	}
	if week == nil {
		week = weeklyWindow(ws)
	}
	return five, week
}

// quotaRingWindows is what the quota card's rings draw: the three-cycle
// shape when the plan has one, otherwise the old double ring's five/week
// pair. Keeping the fallback here is what makes a 2-window plan render
// its rings and legend at all.
func quotaRingWindows(ws []aiusage.Window) (five, week, month *aiusage.Window, three bool) {
	if f, w, m, ok := threeCycleWindows(ws); ok {
		return f, w, m, true
	}
	five, week = ringWindows(ws)
	return five, week, nil, false
}

// drawWindowRing paints one arc of the double ring inside r: the fill3
// track, the remaining fraction starting at 12 o'clock clockwise (round
// caps via StrokePath), and the white tick at the even-pace position. A
// nil window paints the bare track; dim fades the arc for stale data.
func (f *usageFeature) drawWindowRing(p *ui.Painter, r ui.Rect, rad, lw float32, w *aiusage.Window, col ui.Color, dim, tick bool) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	strokeRingTrack(p, cx, cy, rad, lw)
	if w == nil {
		return
	}
	if w.UsedPct >= 90 {
		col = danger
	}
	if dim {
		col = col.Alpha(0.45)
	}
	strokeRingArc(p, cx, cy, rad, lw, float32(f.windowShown(*w)/100), col)
	if tick {
		if pi, ok := f.paceOf(w, f.deps.now()); ok {
			frac := float32(f.paceTickFraction(pi))
			if lw <= 3.7 {
				// The three-cycle rings are thin and close together: a
				// full-width mark would run into its neighbours.
				strokeRingTickTight(p, cx, cy, rad, lw, frac)
			} else {
				strokeRingTick(p, cx, cy, rad, lw, frac)
			}
		}
	}
}

// strokeRingTrack paints a ring's bare fill3 track: what an arc rides on
// before any window fills it.
func strokeRingTrack(p *ui.Painter, cx, cy, rad, lw float32) {
	var track ui.Path
	track.Circle(cx, cy, rad)
	p.StrokePath(&track, lw, fill3)
}

// paceTickFraction is where the even-pace tick sits on the 0–1 scale the
// meters fill, so the tick and the arc share one mode: the expected used
// share when the page shows 已用, the expected left share when it shows
// 剩余. The detail bar draws its tick from the same number.
func (f *usageFeature) paceTickFraction(pi aiusage.PaceInfo) float64 {
	expected := pi.ExpectedLeftPct
	if !f.cfg().QuotaLeft {
		expected = 100 - expected
	}
	return max(0, min(100, expected)) / 100
}

// strokeRingArc strokes the arc that is the fraction frac of a circle,
// starting at 12 o'clock clockwise (the Circle path starts at 3 o'clock
// and winds down, so 0.75 is the top). frac ≤ 0.25 stays inside the last
// quarter of the path; a larger fraction wraps around to its beginning.
func strokeRingArc(p *ui.Painter, cx, cy, rad, lw, frac float32, col ui.Color) {
	if frac <= 0 {
		return
	}
	var head ui.Path
	head.Circle(cx, cy, rad).Trim(0.75, min(1, 0.75+frac))
	p.StrokePath(&head, lw, col)
	if frac > 0.25 {
		var tail ui.Path
		tail.Circle(cx, cy, rad).Trim(0, frac-0.25)
		p.StrokePath(&tail, lw, col)
	}
}

// strokeRingTick draws the small white marker across the ring at the
// even-pace-remaining fraction (same clock as strokeRingArc).
func strokeRingTick(p *ui.Painter, cx, cy, rad, lw, frac float32) {
	a := float64(frac)*2*math.Pi - math.Pi/2
	ca, sa := float32(math.Cos(a)), float32(math.Sin(a))
	var tick ui.Path
	tick.MoveTo(cx+(rad-lw/2-1)*ca, cy+(rad-lw/2-1)*sa)
	tick.LineTo(cx+(rad+lw/2+1)*ca, cy+(rad+lw/2+1)*sa)
	p.StrokePath(&tick, 1.5, ui.RGB(255, 255, 255))
}

// strokeRingTickTight is the three-cycle ring's mark: it stays inside its
// own stroke band, so three close rings keep three separate ticks.
func strokeRingTickTight(p *ui.Painter, cx, cy, rad, lw, frac float32) {
	a := float64(frac)*2*math.Pi - math.Pi/2
	ca, sa := float32(math.Cos(a)), float32(math.Sin(a))
	var tick ui.Path
	tick.MoveTo(cx+(rad-lw/2)*ca, cy+(rad-lw/2)*sa)
	tick.LineTo(cx+(rad+lw/2)*ca, cy+(rad+lw/2)*sa)
	p.StrokePath(&tick, 1, ui.RGB(255, 255, 255))
}

// --- hover detail --------------------------------------------------------

// popoverBody fills the Synara-style detail card: tool + plan, a legend,
// and per window a track bar with the even-pace tick and the pace delta.
func (f *usageFeature) popoverBody(c *ui.Context, tool aiusage.Tool, stale bool) {
	q, _ := f.quotaShown(tool)
	now := f.deps.now()
	ui.Row(c.Key("ph")).AlignItems(ui.End).Children(func() {
		panelLabel(c, nil, toolName(tool), 14, 600).TextColor(ink)
		ui.Box(c).Grow(1)
		if q.Plan != "" {
			panelLabel(c, nil, q.Plan, 12, 500).TextColor(ink2)
		}
	})
	five, week, month, three := quotaRingWindows(q.Windows)
	ui.Row(c.Key("leg")).Gap(14).Margin(6, 0, 0, 0).Children(func() {
		if three {
			popLegend(c, usageMonthly, tloc(c).UsageMonthLabel())
			popLegend(c, usageWeekly, tloc(c).UsageThisWeek())
			popLegend(c, usageFive, tloc(c).UsageWindowFive())
			return
		}
		if week != nil {
			col, label := windowColor(*week), tloc(c).UsageLegendWeekly()
			if monthlyWindow(*week) {
				label = tloc(c).UsageMonthLabel()
			}
			popLegend(c, col, label)
		}
		if five != nil {
			popLegend(c, windowColor(*five), tloc(c).UsageLegendFive())
		}
	})
	ordered := orderedWindows(q.Windows)
	if three {
		ordered = []aiusage.Window{*five, *week, *month}
	}
	if len(ordered) == 0 {
		if q.Balance != nil {
			f.balanceInfo(c, q.Balance, false)
			return
		}
		// No numbers to detail: the newest answer says why (a limit, a
		// lapsed sign-in, a query that did not get through).
		if st := f.quotaState(tool); !st.latest.FetchedAt.IsZero() {
			f.quotaMessage(c, tool, st.latest, now)
		}
		return
	}
	hasReset := tool == aiusage.ToolCodex && q.ResetCredits != nil && q.ResetCredits.Count > 0
	if len(ordered) > 2 || hasReset {
		// More windows than the card holds (a plan with per-model weeks), or
		// Codex with reset credits: compact meters keep the popover within 174pt.
		for _, w := range ordered {
			f.popCompact(c, w, now, stale, three)
		}
	} else {
		for _, w := range ordered {
			f.popWindow(c, w, now, stale)
		}
	}
	if hasReset {
		ui.Box(c).Height(6)
		f.resetCreditsLine(c, q.ResetCredits, stale, true)
	}
	if stale {
		// The card dims its numbers and says how old they are; the detail
		// must say the same, not dress them as fresh.
		panelLabel(c, nil, tloc(c).UsageStaleData(usageAgo(tloc(c), q.FetchedAt, now)), 10, 0).
			TextColor(ink3).Margin(6, 0, 0, 0)
	}
}

func popLegend(c *ui.Context, col ui.Color, s string) {
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(col).Margin(0, 5, 0, 0)
		panelLabel(c, nil, s, 11, 0).TextColor(ink2)
	})
}

// popWindow is one detail block: name, the shown share and the long reset
// over the track (fill3 bar, coloured share, white/red even-pace tick),
// then the pace delta and the depletion estimate.
func (f *usageFeature) popWindow(c *ui.Context, w aiusage.Window, now time.Time, stale bool) {
	l := tloc(c)
	name := windowLabel(l, w)
	shown := f.windowShown(w)
	col := windowColor(w)
	numCol := ink2
	if stale {
		col = col.Alpha(0.45)
		numCol = ink3
	}
	pi, hasPace := f.paceOf(&w, now)
	ui.Row(c.Key("pw-"+name)).AlignItems(ui.End).Margin(12, 0, 0, 0).Children(func() {
		panelLabel(c, nil, name, 13, 600).TextColor(ink)
		panelLabel(c, nil, f.shownLabel(l, shown), 11, 600).TextColor(numCol).Margin(0, 0, 0, 6)
		ui.Box(c).Grow(1)
		panelLabel(c, nil, usageResetLong(l, w.ResetsAt, now), 11, 0).TextColor(ink3)
	})
	bar := ui.Box(c.Key("trk-"+name)).FillWidth().Height(5).Radius(3).Margin(6, 0, 0, 0)
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, fill3, r.H/2)
		if wf := float32(shown) / 100; wf > 0 {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * wf, H: r.H}, col, r.H/2)
		}
		if hasPace {
			tick := ui.RGB(255, 255, 255)
			if !pi.LastsUntilReset {
				tick = danger
			}
			x := r.X + r.W*float32(f.paceTickFraction(pi))
			p.Fill(ui.Rect{X: x - 1, Y: r.Y - 3, W: 2, H: 11}, tick, 1)
		}
	})
	ui.Row(c.Key("pf-"+name)).AlignItems(ui.End).Margin(5, 0, 0, 0).Children(func() {
		delta, dcol := "", ink3
		if hasPace {
			if pi.AheadPct > 0 {
				delta, dcol = l.UsageAhead(fmt.Sprintf("%.0f", pi.AheadPct)), col
			} else {
				delta = l.UsageBehind(fmt.Sprintf("%.0f", -pi.AheadPct))
			}
		}
		if delta != "" {
			panelLabel(c, nil, delta, 10.5, 0).TextColor(dcol)
		}
		ui.Box(c).Grow(1)
		right := l.UsageLastsToReset()
		if hasPace && !pi.LastsUntilReset {
			right = l.UsageAtRate(usageDeplete(l, pi.RunsOutIn))
		}
		panelLabel(c, nil, right, 10.5, 0).TextColor(ink3)
	})
}

// popCompact is one line plus a thin meter: the shape a plan with more
// than two windows uses so every window stays visible in the sheet.
func (f *usageFeature) popCompact(c *ui.Context, w aiusage.Window, now time.Time, stale bool, triple bool) {
	l := tloc(c)
	name := windowLabel(l, w)
	if triple {
		name = windowLabelTriple(l, w)
	}
	shown := f.windowShown(w)
	col := windowColor(w)
	numCol := ink2
	if stale {
		col = col.Alpha(0.45)
		numCol = ink3
	}
	ui.Row(c.Key("pc-"+name)).AlignItems(ui.Center).Margin(4, 0, 0, 0).Gap(6).Children(func() {
		panelLabel(c, nil, name, 12, 600).TextColor(ink)
		ui.Box(c).Grow(1)
		panelLabel(c, nil, f.shownLabel(l, shown), 11, 600).TextColor(numCol)
		if !w.ResetsAt.IsZero() {
			panelLabel(c, nil, usageResetShort(l, w.ResetsAt, now), 10.5, 0).TextColor(ink3)
		}
	})
	ui.Box(c.Key("tk-"+name)).FillWidth().Height(3).Radius(2).Margin(3, 12, 1, 0).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, fill3, r.H/2)
		if wf := float32(shown) / 100; wf > 0 {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * wf, H: r.H}, col, r.H/2)
		}
		if pi, ok := f.paceOf(&w, now); ok {
			tick := ui.RGB(255, 255, 255)
			if !pi.LastsUntilReset {
				tick = danger
			}
			x := r.X + r.W*float32(f.paceTickFraction(pi))
			p.Fill(ui.Rect{X: x - 1, Y: r.Y - 2, W: 2, H: 7}, tick, 1)
		}
	})
}

// shownShort is the card row's share and mode: 「41% 已用」 or 「59%
// 剩余」 at 11pt, sized to fit beside the window name.
func (f *usageFeature) shownShort(l locales.Messages, w aiusage.Window) string {
	v := quotaPctText(f.windowShown(w))
	if f.cfg().QuotaLeft {
		return l.UsageShownLeft(v)
	}
	return l.UsageShownUsed(v)
}

// shownLabel names the share the meters fill: 「41% 已用」 or 「59% 剩余」.
func (f *usageFeature) shownLabel(l locales.Messages, v float64) string {
	if f.cfg().QuotaLeft {
		return l.UsageShownLeft(quotaPctText(v))
	}
	return l.UsageShownUsed(quotaPctText(v))
}

// --- local usage ---------------------------------------------------------

// localPanel is 本机用量: header with range segments, 2 × 2 metrics, the
// summed chart filling the rest and the axis — or the scan/progress card
// while there is no summary yet. Everything fits 197 × 174.
func (f *usageFeature) localPanel(c *ui.Context) {
	card := ui.Column(c.Key("local-card")).FillWidth().FillHeight().Radius(14).Background(fill1).
		Padding(8, 10, 7, 10).Gap(4)
	card.Children(func() {
		ui.Row(c.Key("uh")).Height(15).AlignItems(ui.Center).Children(func() {
			panelLabel(c, nil, osText(tloc(c).UsageLocalTitle(), tloc(c).UsageLocalTitleWin()), 10.5, 600).TextColor(ink2)
			ui.Box(c).Grow(1)
			f.usageSeg(c)
		})
		if !f.hasSummary || f.summary.Range != f.rangeSel {
			f.scanCard(c)
			return
		}
		s := f.summary
		f.kpiGrid(c, s)
		f.usageChart(c, s)
		if len(f.unreadable) > 0 {
			line := tloc(c).UsageUnreadableTools(joinUsageToolNames(f.unreadable))
			panelLabel(c, nil, line, 9, 0).TextColor(ink3).Tooltip(line)
		}
	})
}

// usageSeg is the 今天/7 天/30 天/全部 picker: a fill1 track of small
// buttons; the active segment gets the fill2 capsule and ink text.
func (f *usageFeature) usageSeg(c *ui.Context) {
	l := tloc(c)
	labels := []string{l.UsageRangeToday(), l.UsageRange7d(), l.UsageRange30d(), l.UsageRangeAll()}
	ranges := []aiusage.Range{aiusage.RangeToday, aiusage.Range7d, aiusage.Range30d, aiusage.RangeAll}
	ui.Row(c.Key("seg")).Background(fill1).Radius(6).Padding(1, 1, 1, 1).Gap(1).Children(func() {
		for i, s := range labels {
			r := ranges[i]
			b := ui.ButtonBase(c.Key("seg-"+s)).Radius(4).Padding(1, 4, 1, 4).Label(s)
			on := f.rangeSel == r
			if on {
				b.Background(fill2)
			}
			b.Children(func() {
				tc := ink3
				if on {
					tc = ink
				}
				panelLabel(c, nil, s, 9.5, 600).TextColor(tc)
			})
			if b.Clicked() && f.rangeSel != r {
				f.rangeSel = r
				if f.localOn() && !f.localBusy {
					f.startLocal(f.deps.now())
				}
				f.invalidate()
			}
		}
	})
}

// scanCard fills the local section while there is no summary to show: the
// first scan's progress, the pre-scan 「正在统计…」, or a read error.
func (f *usageFeature) scanCard(c *ui.Context) {
	l := tloc(c)
	ui.Column(c.Key("scan")).Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
		switch {
		case f.localErr != nil && !f.localBusy:
			panelLines(c, l.UsageScanFailed(), 10.5, 0).TextAlign(ui.Center).TextColor(ink2)
		case f.localBusy:
			done, total := f.scanDone.Load(), f.scanTotal.Load()
			text := l.UsageScanFirst()
			var frac float32
			if total > 0 {
				n := min(100, done*100/total)
				text = l.UsageScanFirstPct(int(n))
				frac = float32(n) / 100
			}
			panelLabel(c, nil, text, 10.5, 0).TextColor(ink2)
			ui.Box(c.Key("sbar")).Width(130).Height(3).Radius(2).Background(fill3).Draw(func(p *ui.Painter, r ui.Rect) {
				if frac > 0 {
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, progress, 2)
				}
			})
		default:
			panelLabel(c, nil, l.UsageScanCounting(), 10.5, 0).TextColor(ink2)
		}
	})
}

// kpiGrid is the 2 × 2 metric block: Token, requests, cost and cache-hit
// rate, each a 9pt label over a 12pt value. The two cells whose number is
// a sum take a hover tip: the Token total splits into input, output and
// cache, and the cost line says how much of it is priced.
func (f *usageFeature) kpiGrid(c *ui.Context, s aiusage.Summary) {
	tot := s.Total
	l := tloc(c)
	ui.Grid(c.Key("kpi")).ColumnTracks(ui.Fr(1), ui.Fr(1)).GapY(1).GapX(8).FillWidth().
		Children(func() {
			f.kpi(c, "Token", usageTokens(totalTokens(tot)), false, usageTokenSub(l, tot))
			f.kpi(c, l.UsageKpiRequests(), fmt.Sprintf("%d", tot.Requests), false, "")
			f.kpi(c, l.UsageKpiCost(), usageCost(tot), true, usageCostSub(l, tot))
			f.kpi(c, l.UsageKpiCacheHit(), usageHitRate(tot), false, "")
		})
}

// kpi is one metric cell: label over value. money turns the value green
// only while a real price shows. tip, when not empty, explains the value
// on hover — the 2 × 2 grid is too tight to spell the parts out inline.
func (f *usageFeature) kpi(c *ui.Context, k, v string, money bool, tip string) {
	cell := ui.Column(c.Key("kpi-" + k)).Height(25).MinWidth(0)
	if tip != "" {
		cell.Tooltip(tip)
	}
	cell.Children(func() {
		panelLabel(c, nil, k, 9, 0).TextColor(ink3)
		col := ink
		if money && v != "—" {
			col = usageWeekly
		}
		panelLabel(c, nil, v, 11.5, 600).TextColor(col)
	})
}

// usageTokenSub splits the Token KPI into the parts it adds up: input,
// output and cache (read plus write) — the same three the local scan
// records separately.
func usageTokenSub(l locales.Messages, t aiusage.Totals) string {
	return l.UsageTokenBreakdown(
		usageTokens(t.Input),
		usageTokens(t.Output),
		usageTokens(t.CacheRead+t.CacheWrite))
}

// usageChart is the local usage chart: one bar per bucket, each bar the sum
// of every reader's tokens. The page asks only how much this Mac used, so
// there is no per-tool stack, colour or legend.
func (f *usageFeature) usageChart(c *ui.Context, s aiusage.Summary) {
	buckets := s.Buckets
	totals := make([]int64, len(buckets))
	var maxTokens int64 = 1
	for i, b := range buckets {
		var v int64
		for _, n := range b.Tokens {
			v += n
		}
		totals[i] = v
		if v > maxTokens {
			maxTokens = v
		}
	}
	ui.Box(c.Key("chart")).FillWidth().Grow(1).MinHeight(0).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Line(r.X, r.Y+0.25, r.X+r.W, r.Y+0.25, 0.5, usageGrid)
		p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 0.5, usageGrid)
		p.Line(r.X, r.Y+r.H-0.25, r.X+r.W, r.Y+r.H-0.25, 0.5, usageBase)
		n := len(totals)
		if n == 0 {
			return
		}
		slot := r.W / float32(n)
		gap := float32(3)
		if n > 40 {
			gap = 1
		}
		w := max(1, slot-gap)
		for i, tot := range totals {
			if tot == 0 {
				continue
			}
			sh := max(0, float32(tot)/float32(maxTokens)*(r.H-1))
			x0 := r.X + float32(i)*slot + (slot-w)/2
			var path ui.Path
			topRoundedRect(&path, x0, r.Y+r.H-sh, w, sh, 2)
			p.FillPath(&path, accent)
		}
	})
	ui.Row(c.Key("xl")).Justify(ui.SpaceBetween).Padding(0, 2, 0, 2).Children(func() {
		labels := f.xLabels(tloc(c), buckets)
		for _, i := range []int{0, 2, 4} {
			if i < len(labels) {
				panelLabel(c, nil, labels[i], 9, 0).TextColor(ink3)
			}
		}
	})
}

// topRoundedRect draws a bar-top path: a rectangle with only its top
// corners rounded.
func topRoundedRect(path *ui.Path, x, y, w, h, r float32) {
	r = min(r, min(w, h)/2)
	path.MoveTo(x, y+h)
	path.LineTo(x, y+r)
	path.QuadTo(x, y, x+r, y)
	path.LineTo(x+w-r, y)
	path.QuadTo(x+w, y, x+w, y+r)
	path.LineTo(x+w, y+h)
	path.Close()
}

// xLabels is the axis under the chart: clock marks for today, dates for
// the other ranges. The clock marks stay 24-hour numerals: five ticks
// share 167pt, which a 12-hour form with AM/PM cannot fit.
func (f *usageFeature) xLabels(l locales.Messages, buckets []aiusage.Bucket) []string {
	if f.rangeSel == aiusage.RangeToday {
		return []string{"00:00", "06:00", "12:00", "18:00", "24:00"}
	}
	labels := []string{"", "", "", "", ""}
	if len(buckets) == 0 {
		// No data in the range yet: the axis still names its span.
		now := f.deps.now()
		switch f.rangeSel {
		case aiusage.Range7d:
			return []string{l.UsageDayMonth(now.AddDate(0, 0, -6)), l.UsageDayMonth(now.AddDate(0, 0, -3)), l.UsageRangeToday()}
		case aiusage.Range30d:
			return []string{l.UsageDayMonth(now.AddDate(0, 0, -29)), l.UsageDayMonth(now.AddDate(0, 0, -14)), l.UsageRangeToday()}
		default:
			return []string{l.UsageMonth(now.AddDate(0, -12, 0)), l.UsageMonth(now.AddDate(0, -6, 0)), l.UsageRangeToday()}
		}
	}
	for i, frac := range []float64{0, 0.25, 0.5, 0.75, 1} {
		b := buckets[min(len(buckets)-1, int(frac*float64(len(buckets)-1)+0.5))]
		labels[i] = l.UsageDayMonth(b.Start)
	}
	return labels
}

// --- formatting ------------------------------------------------------------

// totalTokens is a range total's full token count (input + output + both
// cache kinds), matching Bucket.Tokens' definition.
func totalTokens(t aiusage.Totals) int64 {
	return t.Input + t.Output + t.CacheRead + t.CacheWrite
}

func joinUsageToolNames(tools []aiusage.Tool) string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name()
	}
	return strings.Join(names, ", ")
}

// usageTokens compacts a token count with at most 3 significant digits:
// one decimal under 100 of the unit (4.7M / 39.3K), none at ≥100 (291M /
// 117K) — real-scale KPI lines must stay short enough to fit their cell.
func usageTokens(n int64) string {
	switch {
	case n <= 0:
		return "0"
	case n < 1_000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return compact(float64(n)/1e3, "K")
	case n < 1_000_000_000:
		return compact(float64(n)/1e6, "M")
	default:
		return compact(float64(n)/1e9, "B")
	}
}

// compact renders v with one decimal when v < 100 (dropping a trailing
// .0), none at ≥100: 2.5M and 4.7M keep the digit, 164M and 291M don't.
func compact(v float64, unit string) string {
	if v >= 100 {
		return fmt.Sprintf("%.0f%s", v, unit)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + unit
}

// usageCost is the KPI's money line: ≈$42.96, + appended when some records
// had no price; — when nothing was priced at all.
func usageCost(t aiusage.Totals) string {
	if t.Cost <= 0 {
		return "—"
	}
	s := fmt.Sprintf("≈$%.2f", t.Cost)
	if t.Unpriced > 0 {
		s += "+"
	}
	return s
}

// usageCostSub explains the money line: only the tools' own prices count,
// and how many records carried none.
func usageCostSub(l locales.Messages, t aiusage.Totals) string {
	if t.Unpriced > 0 {
		return l.UsageCostUnpriced(int(t.Unpriced))
	}
	return l.UsageCostBuiltIn()
}

// usageHitRate is the cache-read share of everything read (input + cache).
func usageHitRate(t aiusage.Totals) string {
	den := t.Input + t.CacheRead
	if den <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", float64(t.CacheRead)/float64(den)*100)
}

// usageAgo renders the age of data in the language of l for the update
// stamp and the stale-data line: 刚刚 / N 分钟前 / N 小时前 / N 天前 (the
// caller's message adds 更新 or 的数据).
func usageAgo(l locales.Messages, t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return l.UsageAgoNow()
	case d < time.Hour:
		return l.UsageAgoMinutes(int(d.Minutes()))
	case d < 24*time.Hour:
		return l.UsageAgoHours(int(d.Hours()))
	default:
		return l.UsageAgoDays(int(d.Hours() / 24))
	}
}

// usageWait renders how long a held-back refresh must wait: whole seconds
// under a minute, whole minutes (rounded up) above it.
func usageWait(l locales.Messages, d time.Duration) string {
	if d < time.Minute {
		return l.UsageWaitSeconds(max(1, int(math.Ceil(d.Seconds()))))
	}
	return l.UsageWaitMinutes(int(math.Ceil(d.Minutes())))
}

// usageClockText writes a span under a day as hours and zero-padded
// minutes, 「1:24」, whichever language reads it: both countdown forms
// stay numeric so they fit the card.
func usageClockText(d time.Duration) string {
	return fmt.Sprintf("%d:%02d", int(d.Hours()), int(d.Minutes())%60)
}

// usageResetShort is the quota card's compact reset: 「1:24 后」 under a
// day, the weekday otherwise — the 203-wide card cannot hold the long
// form beside the numbers.
func usageResetShort(l locales.Messages, at, now time.Time) string {
	d := at.Sub(now)
	if d <= 0 {
		return l.UsageResetsSoon()
	}
	if d < 24*time.Hour {
		return l.UsageResetsInShort(usageClockText(d))
	}
	if d >= 7*24*time.Hour {
		// A month away would name a weekday that collides with the week's
		// own reset; the date is unambiguous.
		return at.Local().Format("01-02")
	}
	return l.UsageWeekday(at.Local())
}

// usageReset is usageResetIn in the source language, for the tests that
// pin the Chinese wording.
func usageReset(at, now time.Time) string {
	return usageResetIn(locales.In(""), at, now)
}

// usageResetIn is the card's reset time in the language of l: 「4:25
// 后重置」 under a day, else 「周六 02:00 重置」.
func usageResetIn(l locales.Messages, at, now time.Time) string {
	d := at.Sub(now)
	if d <= 0 {
		return l.UsageResetsSoon()
	}
	if d < 24*time.Hour {
		return l.UsageResetsClock(usageClockText(d))
	}
	local := at.Local()
	return l.UsageResetsAt(l.UsageWeekday(local), l.UsageClock(local))
}

// usageResetLong is the popover's reset time: 「3 小时 13 分后重置」 under
// a day (minutes under an hour), else 「4 天 18 小时后重置」.
func usageResetLong(l locales.Messages, at, now time.Time) string {
	d := at.Sub(now)
	if d <= 0 {
		return l.UsageResetsSoon()
	}
	if d >= 24*time.Hour {
		return l.UsageResetsInDH(int(d.Hours()/24), int(d.Hours())%24)
	}
	if d >= time.Hour {
		return l.UsageResetsInHM(int(d.Hours()), int(d.Minutes())%60)
	}
	return l.UsageResetsInMin(max(1, int(d.Minutes())))
}

// usageDeplete formats the depletion estimate as a clause the pace lines
// complete: 「1:42 后」 under a day, else 「3 天 2 小时后」.
func usageDeplete(l locales.Messages, d time.Duration) string {
	if d <= 0 {
		return l.UsageRunsOutNow()
	}
	if d >= 24*time.Hour {
		return l.UsageRunsOutDays(int(d.Hours()/24), int(d.Hours())%24)
	}
	return l.UsageRunsOutClock(usageClockText(d))
}

// --- settings ------------------------------------------------------------

// setAIUsage saves an aiUsage mutation through applySettings (the single
// path); the page reads the settings every frame and
// tick, so a change applies without a restart.
func (a *shelf) setAIUsage(mutate func(*settings.Settings)) {
	wasOn := a.settings.AIUsage.Enabled
	next := a.settings
	mutate(&next)
	if !a.applySettings(next) {
		return
	}
	// Switching the feature off retires its in-flight work right away; the
	// next monitor tick must not find quota requests or scans still running.
	if wasOn && !next.AIUsage.Enabled && a.usage != nil {
		a.usage.stopWork()
	}
}
